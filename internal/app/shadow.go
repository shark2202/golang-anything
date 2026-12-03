package app

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ShadowOptions 配置 HTTP 影子代理。
type ShadowOptions struct {
	Repo     string
	Build    []string
	Listen   int
	Upstream string
	Requests int
	Timeout  int
	Keep     bool
}

// ShadowMismatch 是一条影子差异；只记录形状，不记录值。
type ShadowMismatch struct {
	Method   string   `json:"method"`
	PathHash string   `json:"pathHash"`
	Diff     []string `json:"diff"`
}

// ShadowResult 是影子代理摘要。
type ShadowResult struct {
	Schema       string           `json:"schema"`
	Repo         string           `json:"repo"`
	Listen       int              `json:"listen"`
	Requests     int              `json:"requests"`
	Effects      int              `json:"effects"`
	Mismatches   []ShadowMismatch `json:"mismatches"`
	MismatchFile string           `json:"mismatch_file,omitempty"`

	// rust-anything ShadowOutcome 的同名字段。
	Matched int     `json:"matched"`
	Log     string  `json:"log"`
	Groups  []any   `json:"groups,omitempty"`
	Inputs  *string `json:"inputs,omitempty"`
}

// Shadow 启动原程序和构建，代理请求：客户端收到原程序响应，构建响应只用于比较。
func Shadow(opts ShadowOptions) (ShadowResult, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return ShadowResult{}, err
	}
	if err := ensureRepo(repo); err != nil {
		return ShadowResult{}, err
	}
	config, err := LoadConfig(repo)
	if err != nil {
		return ShadowResult{}, err
	}
	if config == nil || config.HTTP == nil {
		return ShadowResult{}, errors.New("app shadow 需要 HTTP 录制；先运行 app record --http")
	}
	if len(opts.Build) == 0 {
		return ShadowResult{}, errors.New("app shadow 需要 --build")
	}
	// 先占住监听端口再启动上游：freePort 关掉探测 socket 之后、Shadow 真正
	// bind 之前有一段窗口，并行测试可能把同一个临时端口抢走（macOS CI 上
	// 表现为客户端连到别的进程后挂住）。端口一旦被我们 bind，就不会再被抢。
	listen := opts.Listen
	var listener net.Listener
	if listen == 0 {
		listener, err = net.Listen("tcp", "127.0.0.1:0")
	} else {
		listener, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", listen))
	}
	if err != nil {
		return ShadowResult{}, err
	}
	listen = listener.Addr().(*net.TCPAddr).Port

	upstreamAddr := ""
	var originalCmd *exec.Cmd
	var originalWork string
	if opts.Upstream != "" {
		upstreamAddr = bareShadowAddr(opts.Upstream)
	} else {
		origConf := *config.HTTP
		origConf.Fresh = nil // 原程序保持 live；只对构建使用 fresh 快照
		cmd, port, work, _, err := startHTTP(repo, config.Run, &origConf, opts.Timeout, nil, nil, false)
		if err != nil {
			listener.Close()
			return ShadowResult{}, fmt.Errorf("启动原程序：%w", err)
		}
		originalCmd = cmd
		originalWork = work
		upstreamAddr = fmt.Sprintf("127.0.0.1:%d", port)
	}
	if originalCmd != nil {
		defer stopHTTP(originalCmd, originalWork, nil)
	}
	sinks := SinksForShadow(config.Effects)
	buildCmd, buildPort, buildWork, buildSinks, err := startHTTP(repo, opts.Build, config.HTTP, opts.Timeout, nil, sinks, false)
	if err != nil {
		listener.Close()
		return ShadowResult{}, fmt.Errorf("启动构建：%w", err)
	}
	defer stopHTTP(buildCmd, buildWork, buildSinks)
	buildAddr := fmt.Sprintf("127.0.0.1:%d", buildPort)

	result := ShadowResult{Schema: "golang-anything/app-shadow@1", Repo: repo, Listen: listen,
		Log: filepath.Join(CasesPath(repo), "http", "shadow", "mismatches.jsonl")}
	if opts.Keep {
		result.MismatchFile = filepath.Join(CasesPath(repo), "http", "shadow", "inputs.jsonl")
		inputs := result.MismatchFile
		result.Inputs = &inputs
	}
	dir := filepath.Join(CasesPath(repo), "http", "shadow")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		listener.Close()
		return ShadowResult{}, err
	}
	timeoutSecs := opts.Timeout
	if timeoutSecs <= 0 {
		timeoutSecs = config.TimeoutSecs
	}
	if timeoutSecs <= 0 {
		timeoutSecs = 30
	}
	timeout := time.Duration(timeoutSecs) * time.Second
	var mu sync.Mutex
	var count int
	done := make(chan struct{})
	var once sync.Once
	handle := func(client net.Conn) {
		defer client.Close()
		_ = client.SetDeadline(time.Now().Add(timeout))
		parsed, err := readShadowRequest(client)
		if err != nil {
			_, _ = io.WriteString(client, "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			return
		}
		mu.Lock()
		count++
		current := count
		mu.Unlock()
		if opts.Requests > 0 && current >= opts.Requests {
			once.Do(func() { close(done) })
		}
		original, raw, err := shadowExchange(upstreamAddr, parsed, timeout)
		if err != nil {
			_, _ = io.WriteString(client, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			return
		}
		// 原程序的响应按原字节转发（包括 date/server/etag 等比较时跳过的头），
		// 构建只拿同一请求做比较。
		_, _ = client.Write(raw)
		_ = client.Close()
		build, _, buildErr := shadowExchange(buildAddr, parsed, timeout)
		var diff []string
		if buildErr != nil {
			diff = []string{"build error: " + buildErr.Error()}
		} else {
			diff = compareHTTP(original, build)
		}
		if len(diff) == 0 {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		mm := ShadowMismatch{Method: parsed.request.Method, PathHash: shortHash(parsed.request.Path), Diff: redactShadowDiff(diff)}
		result.Mismatches = append(result.Mismatches, mm)
		rawLine, _ := json.Marshal(mm)
		f, _ := os.OpenFile(filepath.Join(dir, "mismatches.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if f != nil {
			_, _ = f.Write(append(rawLine, '\n'))
			f.Close()
		}
		if opts.Keep {
			input, _ := json.Marshal(HTTPInput{Name: fmt.Sprintf("shadow-%d", current), HTTPRequest: parsed.request})
			f, _ := os.OpenFile(result.MismatchFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if f != nil {
				_, _ = f.Write(append(input, '\n'))
				f.Close()
			}
		}
	}
	var wg sync.WaitGroup
	go func() {
		for {
			client, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				handle(client)
			}()
		}
	}()
	if opts.Requests > 0 {
		select {
		case <-done:
		case <-time.After(time.Duration(maxInt(timeoutSecs, 60)) * time.Second):
		}
	} else {
		<-done
	}
	_ = listener.Close()
	wg.Wait()
	result.Requests = count
	result.Effects = buildSinks.Count()
	result.Matched = result.Requests - len(result.Mismatches)
	if result.Matched < 0 {
		result.Matched = 0
	}
	return result, nil
}

// bareShadowAddr 去掉 --upstream 可能带的 scheme 和结尾斜杠。
func bareShadowAddr(value string) string {
	addr := strings.TrimSpace(value)
	if i := strings.Index(addr, "://"); i >= 0 {
		addr = addr[i+3:]
	}
	if i := strings.IndexByte(addr, '/'); i >= 0 {
		addr = addr[:i]
	}
	return addr
}

// shadowClientRequest 是一条已读出的客户端请求：用于转发和比较的请求，
// 客户端原本发送的 Host（影子代理把它转给原程序和构建），以及可行时
// 客户端请求的原始字节（保留请求行、头顺序/大小写和重复头）。
type shadowClientRequest struct {
	request HTTPRequest
	host    string
	raw     []byte
}

// shadowRecorder 保留从客户端读到的每一个字节，包含请求头之后被 bufio
// 预读的部分；原始请求按分帧长度截取，预读到的下一条请求不会混进来。
type shadowRecorder struct {
	r    io.Reader
	seen []byte
}

func (r *shadowRecorder) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.seen = append(r.seen, p[:n]...)
	return n, err
}

// readShadowRequest 读一条请求，保留 Host，并按 Rust 的 HOP_HEADERS 去掉
// connection、keep-alive、transfer-encoding、content-length 和 expect。
// 客户端原始字节（请求行、头顺序/大小写、重复头、Content-Length 或 chunked
// 正文的分帧）都保留；只有分帧无法识别时才退回按 Rust 的形状重建。
func readShadowRequest(conn net.Conn) (shadowClientRequest, error) {
	recorder := &shadowRecorder{r: conn}
	var head []byte
	chunk := make([]byte, 8192)
	for {
		if bytes.Contains(head, []byte("\r\n\r\n")) {
			break
		}
		if len(head) > 1<<20 {
			return shadowClientRequest{}, errors.New("request head too large")
		}
		n, err := recorder.Read(chunk)
		if n > 0 {
			head = append(head, chunk[:n]...)
			continue
		}
		if err != nil {
			return shadowClientRequest{}, err
		}
	}
	headerEnd := bytes.Index(head, []byte("\r\n\r\n"))
	r, err := http.ReadRequest(bufio.NewReader(io.MultiReader(bytes.NewReader(head), recorder)))
	if err != nil {
		return shadowClientRequest{}, err
	}
	defer r.Body.Close()
	if strings.EqualFold(r.Header.Get("Expect"), "100-continue") {
		if _, err := io.WriteString(conn, "HTTP/1.1 100 Continue\r\n\r\n"); err != nil {
			return shadowClientRequest{}, err
		}
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return shadowClientRequest{}, err
	}
	req := HTTPRequest{Method: r.Method, Path: r.URL.RequestURI(), Headers: map[string]string{}}
	for k, values := range r.Header {
		lower := strings.ToLower(k)
		switch lower {
		case "host", "connection", "keep-alive", "transfer-encoding", "content-length", "expect":
			continue
		}
		req.Headers[lower] = strings.Join(values, ", ")
	}
	if req.Method == "" {
		req.Method = "GET"
	}
	if req.Path == "" {
		req.Path = "/"
	}
	if len(body) > 0 {
		if utf8.Valid(body) {
			req.Body = string(body)
		} else {
			req.BodyBase64 = base64.StdEncoding.EncodeToString(body)
		}
	}
	// 客户端原始请求字节：非 chunked 时是请求头原文加正文；chunked 时按
	// chunk-size / trailer 分帧截取，保留每一段分帧字节。分帧损坏时返回 nil，
	// 由调用方按 Rust 的形状重建。
	var raw []byte
	if len(r.TransferEncoding) == 0 {
		raw = make([]byte, 0, headerEnd+4+len(body))
		raw = append(raw, head[:headerEnd+4]...)
		raw = append(raw, body...)
	} else if end := chunkedBodyEnd(recorder.seen, headerEnd+4); end >= 0 {
		raw = recorder.seen[:end]
	}
	return shadowClientRequest{request: req, host: r.Host, raw: raw}, nil
}

// chunkedBodyEnd 返回 raw 中从 start 开始的一条 chunked 正文的结束位置
// （trailer 之后的空行末）。分帧不完整或不合法时返回 -1。
func chunkedBodyEnd(raw []byte, start int) int {
	pos := start
	for {
		lineEnd := bytes.Index(raw[pos:], []byte("\r\n"))
		if lineEnd < 0 {
			return -1
		}
		line := raw[pos : pos+lineEnd]
		if i := bytes.IndexByte(line, ';'); i >= 0 {
			line = line[:i]
		}
		size, err := strconv.ParseUint(strings.TrimSpace(string(line)), 16, 63)
		if err != nil {
			return -1
		}
		pos += lineEnd + 2
		if size == 0 {
			// 最后一个 chunk 之后是 trailer，以空行结束（没有 trailer 时就是一个空行）。
			for {
				if bytes.HasPrefix(raw[pos:], []byte("\r\n")) {
					return pos + 2
				}
				next := bytes.Index(raw[pos:], []byte("\r\n"))
				if next < 0 {
					return -1
				}
				pos += next + 2
			}
		}
		if size > uint64(len(raw)-pos) {
			return -1
		}
		pos += int(size)
		if !bytes.HasPrefix(raw[pos:], []byte("\r\n")) {
			return -1
		}
		pos += 2
	}
}

// shadowBody 把 HTTPRequest 的正文还原成字节。
func shadowBody(req HTTPRequest) ([]byte, error) {
	switch {
	case req.BodyBase64 != "":
		return base64.StdEncoding.DecodeString(req.BodyBase64)
	case req.BodyFile != "":
		return os.ReadFile(req.BodyFile)
	case req.Body != "":
		return []byte(req.Body), nil
	}
	return nil, nil
}

// writeShadowRequest 按 Rust `http::connect` 的形状写请求：保留客户端 Host，
// 固定 HTTP/1.1 与 Connection: close，并重新计算 Content-Length。
func writeShadowRequest(conn net.Conn, req HTTPRequest, host string) error {
	method := req.Method
	if method == "" {
		method = "GET"
	}
	body, err := shadowBody(req)
	if err != nil {
		return err
	}
	var head strings.Builder
	fmt.Fprintf(&head, "%s %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n", method, req.Path, host)
	keys := make([]string, 0, len(req.Headers))
	for k := range req.Headers {
		switch k {
		case "host", "connection", "content-length":
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&head, "%s: %s\r\n", k, req.Headers[k])
	}
	if len(body) > 0 || method == "POST" || method == "PUT" || method == "PATCH" {
		fmt.Fprintf(&head, "Content-Length: %d\r\n", len(body))
	}
	head.WriteString("\r\n")
	if _, err := io.WriteString(conn, head.String()); err != nil {
		return err
	}
	if len(body) > 0 {
		_, err = conn.Write(body)
	}
	return err
}

// shadowExchange 把客户端请求发给 addr，解析响应并保留收到的每一个字节，
// 使影子代理能原样转发原程序的响应。请求有原始字节时原样发送；
// 否则按 Rust `http::connect` 的形状重建。
func shadowExchange(addr string, parsed shadowClientRequest, timeout time.Duration) (HTTPExpect, []byte, error) {
	host := parsed.host
	if host == "" {
		host = addr
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return HTTPExpect{}, nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if len(parsed.raw) > 0 {
		if _, err := conn.Write(parsed.raw); err != nil {
			return HTTPExpect{}, nil, err
		}
	} else if err := writeShadowRequest(conn, parsed.request, host); err != nil {
		return HTTPExpect{}, nil, err
	}
	// 原始请求可能带着 keep-alive；半关闭写端让目标服务器读到请求结束，
	// 既不改动转发的字节，也不会等后续请求。
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.CloseWrite()
	}
	return readShadowResponse(conn, parsed.request.Method)
}

type shadowCapture struct {
	r    io.Reader
	seen []byte
}

func (c *shadowCapture) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.seen = append(c.seen, p[:n]...)
	return n, err
}

// readShadowResponse 读一条响应（跳过 1xx 中间响应），返回解析后的字段和原始字节。
func readShadowResponse(conn net.Conn, method string) (HTTPExpect, []byte, error) {
	if method == "" {
		method = "GET"
	}
	capture := &shadowCapture{r: conn}
	reader := bufio.NewReader(capture)
	var resp *http.Response
	for {
		var err error
		resp, err = http.ReadResponse(reader, &http.Request{Method: method})
		if err != nil {
			return HTTPExpect{}, capture.seen, err
		}
		if resp.StatusCode >= 100 && resp.StatusCode < 200 && resp.StatusCode != 101 {
			resp.Body.Close()
			continue
		}
		break
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return HTTPExpect{}, capture.seen, err
	}
	expect := HTTPExpect{Status: resp.StatusCode, Headers: map[string]string{}}
	for k, values := range resp.Header {
		lower := strings.ToLower(k)
		if httpSkipHeaders[lower] {
			continue
		}
		expect.Headers[lower] = strings.Join(values, ", ")
	}
	if utf8.Valid(body) {
		expect.Body = string(body)
	} else {
		expect.BodyBase64 = base64.StdEncoding.EncodeToString(body)
	}
	return expect, capture.seen, nil
}

func shortHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

func redactShadowDiff(diff []string) []string {
	var out []string
	for _, line := range diff {
		switch {
		case strings.HasPrefix(line, "status:"):
			out = append(out, "status differs")
		case strings.HasPrefix(line, "header "):
			fields := strings.Fields(line)
			if len(fields) > 1 {
				out = append(out, "header "+fields[1]+" differs")
			} else {
				out = append(out, "header differs")
			}
		case strings.HasPrefix(line, "binary body"):
			out = append(out, "binary body differs")
		case strings.HasPrefix(line, "body"):
			out = append(out, "body differs")
		default:
			out = append(out, "response differs")
		}
	}
	return out
}
