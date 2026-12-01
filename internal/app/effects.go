package app

// 出站副作用录制：本机 HTTP/SMTP sink、--effect-env 注入、--db-reset/--db-dump。
// 语义对齐 rust-anything 的 effects：每个用例启动新的 sink，原始程序或端口
// 通过这些 sink 发出的请求按顺序记录，数据库状态由 dump 命令追加。

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bmatcuk/doublestar/v4"
)

const effectSettle = 2 * time.Second

var effectEnvKinds = []string{"http-url", "smtp-host", "smtp-port", "smtp-url"}

// HTTPResponseRule 是 HTTP sink 的固定响应。
type HTTPResponseRule struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	Status      int    `json:"status"`
	ContentType string `json:"content_type,omitempty"`
	Body        string `json:"body,omitempty"`
	BodyBase64  bool   `json:"body_base64,omitempty"`
}

// EffectsConfig 保存在 golang-anything.json 的 effects 字段。
type EffectsConfig struct {
	HTTP          bool               `json:"http,omitempty"`
	SMTP          bool               `json:"smtp,omitempty"`
	SMTPParts     bool               `json:"smtp_parts,omitempty"`
	Env           map[string]string  `json:"env,omitempty"`
	HTTPResponses []HTTPResponseRule `json:"http_responses,omitempty"`
	DBReset       string             `json:"db_reset,omitempty"`
	DBDump        string             `json:"db_dump,omitempty"`

	// namedKinds 记录本次调用是否给了 --effects；它决定合并时是否替换保存的
	// sink 种类。--effect-env 也会开启 sink，但那是推断出来的。
	namedKinds bool
}

// IsEmpty 表示没有任何 sink 或 dump。
func (c *EffectsConfig) IsEmpty() bool {
	return c == nil || (!c.HTTP && !c.SMTP && c.DBDump == "")
}

// Serial 表示 dump/reset 命令会访问共享状态，用例必须串行运行。
func (c *EffectsConfig) Serial() bool {
	return c != nil && (c.DBReset != "" || c.DBDump != "")
}

// ParseEffects 解析 app record 的 effects 参数；没有任何 effect 时返回 nil。
func ParseEffects(kinds, env, responses []string, repo, dbReset, dbDump string) (*EffectsConfig, error) {
	config := &EffectsConfig{}
	raw := false
	for _, group := range kinds {
		for _, kind := range strings.Split(group, ",") {
			kind = strings.TrimSpace(kind)
			config.namedKinds = config.namedKinds || kind != ""
			switch kind {
			case "":
			case "http":
				config.HTTP = true
			case "smtp":
				config.SMTP = true
			case "smtp-raw":
				config.SMTP = true
				raw = true
			default:
				return nil, fmt.Errorf("未知 effect %q：使用 http、smtp 或 smtp-raw", kind)
			}
		}
	}
	for _, pair := range env {
		varName, kind, ok := strings.Cut(pair, "=")
		// Rust 接受空变量名（`--effect-env =http-url`），这里也接受。
		if !ok {
			return nil, fmt.Errorf("--effect-env %q：请使用 VAR=KIND", pair)
		}
		if !containsString(effectEnvKinds, kind) {
			return nil, fmt.Errorf("--effect-env %q：KIND 是 %s", pair, strings.Join(effectEnvKinds, ", "))
		}
		if strings.HasPrefix(kind, "http") {
			config.HTTP = true
		} else {
			config.SMTP = true
		}
		if config.Env == nil {
			config.Env = map[string]string{}
		}
		config.Env[varName] = kind
	}
	for _, spec := range responses {
		rule, err := parseHTTPResponseRule(spec, repo)
		if err != nil {
			return nil, err
		}
		config.HTTPResponses = append(config.HTTPResponses, rule)
		config.HTTP = true
	}
	config.SMTPParts = config.SMTP && !raw
	config.DBReset = dbReset
	config.DBDump = dbDump
	if config.IsEmpty() && config.DBReset == "" {
		return nil, nil
	}
	return config, nil
}

func parseHTTPResponseRule(spec, repo string) (HTTPResponseRule, error) {
	trimmed := strings.TrimLeftFunc(spec, unicode.IsSpace)
	first, rest := trimmed, ""
	if i := strings.IndexFunc(trimmed, unicode.IsSpace); i >= 0 {
		first, rest = trimmed[:i], strings.TrimLeftFunc(trimmed[i:], unicode.IsSpace)
	}
	method := "*"
	pathAndStatus := first
	if !strings.HasPrefix(first, "/") {
		method = first
		pathAndStatus, rest = rest, ""
		if i := strings.IndexFunc(pathAndStatus, unicode.IsSpace); i >= 0 {
			pathAndStatus, rest = pathAndStatus[:i], strings.TrimLeftFunc(pathAndStatus[i:], unicode.IsSpace)
		}
	}
	if method != "*" && !isHTTPToken(method) {
		return HTTPResponseRule{}, fmt.Errorf("--effect-response %q：无效的 HTTP 方法 %q", spec, method)
	}
	eq := strings.LastIndex(pathAndStatus, "=")
	if eq < 0 {
		return HTTPResponseRule{}, fmt.Errorf("--effect-response %q：请使用 METHOD /path=STATUS [BODY|@FILE]", spec)
	}
	path, statusText := pathAndStatus[:eq], pathAndStatus[eq+1:]
	if !strings.HasPrefix(path, "/") {
		return HTTPResponseRule{}, fmt.Errorf("--effect-response %q：路径 %q 必须以 / 开头", spec, path)
	}
	var status int
	parsedStatus, statusErr := strconv.Atoi(statusText)
	if statusErr != nil || parsedStatus < 200 || parsedStatus > 599 {
		return HTTPResponseRule{}, fmt.Errorf("--effect-response %q：无效状态 %q（200-599）", spec, statusText)
	}
	status = parsedStatus
	rule := HTTPResponseRule{Method: method, Path: path, Status: status}
	switch {
	case rest == "":
		rule.ContentType = ""
	case strings.HasPrefix(rest, "@"):
		rel := strings.TrimSpace(rest[1:])
		if rel == "" {
			return HTTPResponseRule{}, fmt.Errorf("--effect-response %q：@ 后缺少文件", spec)
		}
		file := rel
		if !filepath.IsAbs(file) {
			file = filepath.Join(repo, rel)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return HTTPResponseRule{}, fmt.Errorf("--effect-response %q：无法读取 %s：%w", spec, file, err)
		}
		if text, ok := textFile(raw); ok {
			rule.Body = text
			rule.ContentType = inferContentType(asciiLower(strings.TrimPrefix(filepath.Ext(file), ".")), text)
		} else {
			rule.Body = base64.StdEncoding.EncodeToString(raw)
			rule.BodyBase64 = true
			switch asciiLower(filepath.Ext(file)) {
			case ".json":
				rule.ContentType = "application/json"
			case ".xml":
				rule.ContentType = "application/xml"
			case ".html", ".htm":
				rule.ContentType = "text/html; charset=utf-8"
			default:
				rule.ContentType = "application/octet-stream"
			}
		}
	default:
		rule.Body = rest
		rule.ContentType = inferContentType("", rest)
	}
	return rule, nil
}

func textFile(b []byte) (string, bool) {
	if !utf8Valid(b) {
		return "", false
	}
	return string(b), true
}

func isHTTPToken(s string) bool {
	if s == "" {
		return false
	}
	const extra = "!#$%&'*+-.^_`|~"
	for i := 0; i < len(s); i++ {
		b := s[i]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || strings.ContainsRune(extra, rune(b)) {
			continue
		}
		return false
	}
	return true
}

func inferContentType(ext, text string) string {
	switch ext {
	case "json":
		return "application/json"
	case "xml":
		return "application/xml"
	case "html", "htm":
		return "text/html; charset=utf-8"
	case "txt":
		return "text/plain; charset=utf-8"
	}
	trimmed := strings.TrimLeftFunc(text, unicode.IsSpace)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return "application/json"
	}
	return "text/plain; charset=utf-8"
}

// MergeEffects 按字段合并：显式给出的 --effects 替换 sink 种类，
// --effect-env 逐个添加，response 列表整体替换，DB 命令只在给出时替换。
func MergeEffects(saved, given *EffectsConfig) *EffectsConfig {
	if saved == nil && given == nil {
		return nil
	}
	if saved == nil {
		return given
	}
	if given == nil {
		return saved
	}
	merged := *saved
	if merged.Env != nil {
		env := map[string]string{}
		for k, v := range merged.Env {
			env[k] = v
		}
		merged.Env = env
	}
	if given.namedKinds {
		merged.HTTP = given.HTTP
		merged.SMTP = given.SMTP
		merged.SMTPParts = given.SMTPParts
	} else {
		if given.SMTP && !merged.SMTP {
			merged.SMTPParts = given.SMTPParts
		}
		merged.HTTP = merged.HTTP || given.HTTP
		merged.SMTP = merged.SMTP || given.SMTP
	}
	if len(given.Env) > 0 {
		if merged.Env == nil {
			merged.Env = map[string]string{}
		}
		for k, v := range given.Env {
			merged.Env[k] = v
		}
	}
	if len(given.HTTPResponses) > 0 {
		merged.HTTPResponses = given.HTTPResponses
	}
	if given.DBReset != "" {
		merged.DBReset = given.DBReset
	}
	if given.DBDump != "" {
		merged.DBDump = given.DBDump
	}
	if merged.IsEmpty() && merged.DBReset == "" {
		return nil
	}
	return &merged
}

// SinksForShadow 返回构建侧使用的 effects：两个 sink 都开启，不执行数据库命令，
// 否则构建会碰到原程序的数据库。
func SinksForShadow(saved *EffectsConfig) *EffectsConfig {
	var config EffectsConfig
	if saved != nil {
		config = *saved
	}
	config.HTTP = true
	config.SMTP = true
	if saved == nil || !saved.SMTP {
		config.SMTPParts = true
	}
	config.DBReset = ""
	config.DBDump = ""
	return &config
}

// EventSink 是一组本地副作用 sink。
type EventSink struct {
	config *EffectsConfig
	events []string
	mu     sync.Mutex
	active atomic.Int64
	total  int
	http   *httpSink
	smtp   *net.Listener
	stop   chan struct{}
	once   sync.Once
	wg     sync.WaitGroup
}

type httpSink struct {
	listener net.Listener
	port     int
	rules    []HTTPResponseRule
}

// StartSinks 启动配置要求的 sink。
func StartSinks(config *EffectsConfig) (*EventSink, error) {
	if config == nil {
		return nil, nil
	}
	for _, rule := range config.HTTPResponses {
		if rule.Status < 200 || rule.Status > 599 {
			return nil, fmt.Errorf("保存的 effect response %s %s 状态无效 %d（200-599）", rule.Method, rule.Path, rule.Status)
		}
	}
	s := &EventSink{config: config, stop: make(chan struct{})}
	if config.HTTP {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		port := listener.Addr().(*net.TCPAddr).Port
		s.http = &httpSink{listener: listener, port: port, rules: config.HTTPResponses}
		s.wg.Add(1)
		go s.serveHTTP(listener)
	}
	if config.SMTP {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			s.Close()
			return nil, err
		}
		s.smtp = &listener
		s.wg.Add(1)
		go s.serveSMTP(listener)
	}
	return s, nil
}

// Env 返回要注入给被测程序的变量。
func (s *EventSink) Env() []string {
	if s == nil {
		return nil
	}
	var out []string
	if s.http != nil {
		url := fmt.Sprintf("http://127.0.0.1:%d", s.http.port)
		// 同时给 Rust 与 Go 的 sink 变量，程序按任一前缀都能找到本地 sink。
		// Rust 只设置 HTTP_PROXY/http_proxy；Go 额外给 HTTPS_PROXY/https_proxy，
		// 因为 net/http 对 https URL 只查后者（CONNECT 会记为 https 并回 502），
		// 并给 NO_PROXY/no_proxy 让 127.0.0.1/localhost 的本地调用直连。
		out = append(out,
			"GOLANG_ANYTHING_HTTP_SINK="+url, "RUST_ANYTHING_HTTP_SINK="+url,
			"HTTP_PROXY="+url, "http_proxy="+url,
			"HTTPS_PROXY="+url, "https_proxy="+url,
			"NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost",
		)
	}
	if s.smtp != nil {
		port := fmt.Sprintf("%d", (*s.smtp).Addr().(*net.TCPAddr).Port)
		out = append(out, "SMTP_HOST=127.0.0.1", "SMTP_PORT="+port,
			"GOLANG_ANYTHING_SMTP_SINK=smtp://127.0.0.1:"+port,
			"RUST_ANYTHING_SMTP_SINK=smtp://127.0.0.1:"+port,
		)
	}
	for varName, kind := range s.config.Env {
		var value string
		switch kind {
		case "http-url":
			if s.http == nil {
				continue
			}
			value = fmt.Sprintf("http://127.0.0.1:%d", s.http.port)
		case "smtp-host":
			if s.smtp == nil {
				continue
			}
			value = "127.0.0.1"
		case "smtp-port":
			if s.smtp == nil {
				continue
			}
			value = fmt.Sprintf("%d", (*s.smtp).Addr().(*net.TCPAddr).Port)
		case "smtp-url":
			if s.smtp == nil {
				continue
			}
			value = fmt.Sprintf("smtp://127.0.0.1:%d", (*s.smtp).Addr().(*net.TCPAddr).Port)
		default:
			continue
		}
		out = append(out, varName+"="+value)
	}
	sort.Strings(out)
	return out
}

// Reset 在用例目录运行 --db-reset。
func (s *EventSink) Reset(cwd, repo string) error {
	if s == nil || s.config.DBReset == "" {
		return nil
	}
	out, err := runEffectShell(s.config.DBReset, cwd, repo, s.Env())
	if err != nil {
		return err
	}
	if out.exit != 0 {
		return fmt.Errorf("--db-reset `%s` failed (%s): %s", s.config.DBReset, out.status, strings.TrimSpace(out.stderr))
	}
	return nil
}

// Take 等待在途 sink 请求结束，返回记录的事件；有 --db-dump 时追加其输出。
func (s *EventSink) Take(cwd, repo string) string {
	if s == nil {
		return ""
	}
	deadline := time.Now().Add(effectSettle)
	for s.active.Load() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	text := strings.Join(s.events, "")
	s.events = nil
	s.mu.Unlock()
	if s.config.DBDump != "" {
		text += "db\n"
		out, err := runEffectShell(s.config.DBDump, cwd, repo, s.Env())
		if err != nil {
			text += fmt.Sprintf("(db dump failed: %v)\n", err)
		} else {
			text += dumpText(out.stdout)
			if out.exit != 0 {
				text += fmt.Sprintf("(db dump failed: %s)\n", out.status)
			}
		}
	}
	return text
}

// Count 返回截至目前收到的事件数（shadow 只报告数量）。
func (s *EventSink) Count() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.total
}

// Close 停止 sink。
func (s *EventSink) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		close(s.stop)
		if s.http != nil {
			_ = s.http.listener.Close()
		}
		if s.smtp != nil {
			_ = (*s.smtp).Close()
		}
		s.wg.Wait()
	})
}

func (s *EventSink) push(event string) {
	s.mu.Lock()
	s.events = append(s.events, event)
	s.total++
	s.mu.Unlock()
}

func (s *EventSink) serveHTTP(listener net.Listener) {
	defer s.wg.Done()
	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-s.stop:
				return
			default:
				time.Sleep(5 * time.Millisecond)
				continue
			}
		}
		s.wg.Add(1)
		go func(conn net.Conn) {
			defer s.wg.Done()
			s.active.Add(1)
			defer s.active.Add(-1)
			defer conn.Close()
			s.handleHTTP(conn)
		}(conn)
	}
}

type httpHeader struct {
	name  string
	value string
}

// handleHTTP 按 rust-anything 的原始 HTTP sink 规则应答：请求行/头逐行读取，
// 只记录方法、URL、Content-Type 和正文；固定响应不做 net/http 的额外头部
// （Date、分块编码等），因此 204/205/304 与 HEAD 的字节形状和 Rust 一致。
func (s *EventSink) handleHTTP(conn net.Conn) {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	reader := bufio.NewReader(conn)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return
	}
	fields := strings.Fields(line)
	method, target := "", ""
	if len(fields) > 0 {
		method = fields[0]
	}
	if len(fields) > 1 {
		target = fields[1]
	}
	var headers []httpHeader
	for {
		line, err = reader.ReadString('\n')
		if err != nil && line == "" {
			break
		}
		line = strings.TrimRightFunc(line, unicode.IsSpace)
		if line == "" {
			break
		}
		if name, value, ok := strings.Cut(line, ":"); ok {
			headers = append(headers, httpHeader{strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(value)})
		}
		if err != nil {
			break
		}
	}
	header := func(name string) (string, bool) {
		for _, h := range headers {
			if h.name == name {
				return h.value, true
			}
		}
		return "", false
	}
	if strings.EqualFold(method, "CONNECT") {
		s.push("https CONNECT " + target + "\n")
		s.writeHTTP(conn, []byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
		return
	}
	var body []byte
	if encoding, ok := header("transfer-encoding"); ok && strings.EqualFold(encoding, "chunked") {
		for {
			sizeLine, readErr := reader.ReadString('\n')
			if readErr != nil {
				break
			}
			sizeText := strings.TrimSpace(sizeLine)
			if semicolon := strings.IndexByte(sizeText, ';'); semicolon >= 0 {
				sizeText = sizeText[:semicolon]
			}
			size, parseErr := strconv.ParseUint(sizeText, 16, 64)
			if parseErr != nil || size == 0 {
				break
			}
			chunk := make([]byte, int(size)+2)
			if _, readErr := io.ReadFull(reader, chunk); readErr != nil {
				break
			}
			body = append(body, chunk[:size]...)
		}
	} else if length, ok := header("content-length"); ok {
		if size, parseErr := strconv.Atoi(strings.TrimSpace(length)); parseErr == nil && size >= 0 {
			body = make([]byte, size)
			if _, readErr := io.ReadFull(reader, body); readErr != nil {
				body = nil
			}
		}
	}
	rule := s.http.match(method, target)
	url := target
	if _, ok := stripHTTPScheme(target); !ok {
		host, _ := header("host")
		url = "http://" + host + target
	}
	url = strings.ReplaceAll(url, fmt.Sprintf("127.0.0.1:%d", s.http.port), "sink")
	url = strings.ReplaceAll(url, fmt.Sprintf("localhost:%d", s.http.port), "sink")
	var event strings.Builder
	fmt.Fprintf(&event, "http %s %s\n", method, url)
	if contentType, ok := header("content-type"); ok {
		fmt.Fprintf(&event, "content-type: %s\n", contentType)
	}
	if len(body) > 0 {
		event.WriteByte('\n')
		event.WriteString(bodyText(body))
		if !strings.HasSuffix(event.String(), "\n") {
			event.WriteByte('\n')
		}
	}
	s.push(event.String())
	if rule != nil {
		s.writeHTTP(conn, rule.responseBytes(method))
	} else {
		s.writeHTTP(conn, defaultHTTPResponse(method))
	}
}

func (s *EventSink) writeHTTP(conn net.Conn, raw []byte) {
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, _ = conn.Write(raw)
}

// responseBytes 是规则响应的原始字节，按 RFC 9110：204/205/304 与 HEAD 不带
// 正文，也不带 Content-Type/Content-Length。
func (r *HTTPResponseRule) responseBytes(requestMethod string) []byte {
	body := []byte(r.Body)
	if r.BodyBase64 {
		body = decodeBase64Lenient([]byte(r.Body))
	}
	var out strings.Builder
	fmt.Fprintf(&out, "HTTP/1.1 %d %s\r\n", r.Status, statusReason(r.Status))
	noBodyStatus := r.Status == 204 || r.Status == 205 || r.Status == 304
	isHead := requestMethod == "HEAD"
	if !noBodyStatus && !isHead && r.ContentType != "" {
		fmt.Fprintf(&out, "Content-Type: %s\r\n", r.ContentType)
	}
	if noBodyStatus || isHead {
		out.WriteString("Connection: close\r\n\r\n")
		return []byte(out.String())
	}
	fmt.Fprintf(&out, "Content-Length: %d\r\nConnection: close\r\n\r\n", len(body))
	return append([]byte(out.String()), body...)
}

func defaultHTTPResponse(method string) []byte {
	if method == "HEAD" {
		return []byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\n\r\n")
	}
	return []byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}")
}

func statusReason(status int) string {
	switch status {
	case 200:
		return "OK"
	case 201:
		return "Created"
	case 202:
		return "Accepted"
	case 204:
		return "No Content"
	case 301:
		return "Moved Permanently"
	case 302:
		return "Found"
	case 304:
		return "Not Modified"
	case 400:
		return "Bad Request"
	case 401:
		return "Unauthorized"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 405:
		return "Method Not Allowed"
	case 409:
		return "Conflict"
	case 410:
		return "Gone"
	case 422:
		return "Unprocessable Entity"
	case 429:
		return "Too Many Requests"
	case 500:
		return "Internal Server Error"
	case 502:
		return "Bad Gateway"
	case 503:
		return "Service Unavailable"
	case 504:
		return "Gateway Timeout"
	default:
		return "Status"
	}
}

func stripHTTPScheme(target string) (string, bool) {
	lower := strings.ToLower(target)
	for _, prefix := range []string{"http://", "https://"} {
		if strings.HasPrefix(lower, prefix) {
			return target[len(prefix):], true
		}
	}
	return "", false
}

// decodeBase64Lenient 与 Rust sink/MIME 的 base64 读取一致：忽略字母表外的
// 字节，遇到 `=` 停止，不要求填充。
func decodeBase64Lenient(input []byte) []byte {
	out := make([]byte, 0, len(input)*3/4)
	var buf uint32
	var bits uint8
	for _, b := range input {
		var value uint32
		switch {
		case b >= 'A' && b <= 'Z':
			value = uint32(b - 'A')
		case b >= 'a' && b <= 'z':
			value = uint32(b-'a') + 26
		case b >= '0' && b <= '9':
			value = uint32(b-'0') + 52
		case b == '+':
			value = 62
		case b == '/':
			value = 63
		case b == '=':
			return out
		default:
			continue
		}
		buf = (buf << 6) | value
		bits += 6
		if bits >= 8 {
			bits -= 8
			out = append(out, byte(buf>>bits))
			buf &= (1 << bits) - 1
		}
	}
	return out
}

func (h *httpSink) match(method, target string) *HTTPResponseRule {
	path := requestPath(target)
	for i := range h.rules {
		rule := &h.rules[i]
		if rule.Method != "*" && rule.Method != method {
			continue
		}
		check := path
		if !strings.Contains(rule.Path, "?") {
			check = strings.SplitN(path, "?", 2)[0]
		}
		if globMatch(rule.Path, check) {
			return rule
		}
	}
	return nil
}

func requestPath(target string) string {
	lower := strings.ToLower(target)
	for _, prefix := range []string{"http://", "https://"} {
		if strings.HasPrefix(lower, prefix) {
			rest := target[len(prefix):]
			if i := strings.IndexAny(rest, "/?"); i >= 0 {
				if rest[i] == '/' {
					return rest[i:]
				}
				return "/" + rest[i:]
			}
			return "/"
		}
	}
	if strings.HasPrefix(target, "?") {
		return "/" + target
	}
	return target
}

func globMatch(pattern, text string) bool {
	// Effect rules predate path globs: `*` spans `/`, `?` and every other byte
	// are literal. Map `/` to a byte doublestar does not treat as a separator
	// and escape its metacharacters, so the library keeps those semantics.
	sep := globSeparator(pattern, text)
	if sep < 0 {
		return globMatchLiteral(pattern, text)
	}
	p := encodeGlob(pattern, byte(sep))
	t := strings.ReplaceAll(text, "/", string(byte(sep)))
	ok, err := doublestar.Match(p, t)
	return err == nil && ok
}

// globSeparator picks a byte that is absent from both strings, so it can stand
// in for `/` without colliding with real input. It returns -1 when every
// control byte is in use; that input falls back to the literal matcher.
func globSeparator(pattern, text string) int {
	for b := 0; b < 32; b++ {
		if !strings.ContainsRune(pattern, rune(b)) && !strings.ContainsRune(text, rune(b)) {
			return b
		}
	}
	return -1
}

// encodeGlob escapes every doublestar metacharacter except `*`, and writes the
// separator byte for `/`.
func encodeGlob(pattern string, sep byte) string {
	var b strings.Builder
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '/':
			b.WriteByte(sep)
		case '*':
			b.WriteByte('*')
		case '?', '[', ']', '{', '}', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			if c == sep {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		}
	}
	return b.String()
}

// globMatchLiteral is the byte matcher used only when no separator sentinel is
// available: `*` matches any byte and every other byte is literal.
func globMatchLiteral(pattern, text string) bool {
	p, t := []byte(pattern), []byte(text)
	pi, ti := 0, 0
	star := -1
	match := 0
	for ti < len(t) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star = pi
			match = ti
			pi++
		case pi < len(p) && p[pi] == t[ti]:
			pi++
			ti++
		case star >= 0:
			pi = star + 1
			match++
			ti = match
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

func bodyText(body []byte) string {
	if utf8Valid(body) {
		return string(body)
	}
	return fmt.Sprintf("(%d bytes)", len(body))
}

func (s *EventSink) serveSMTP(listener net.Listener) {
	defer s.wg.Done()
	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-s.stop:
				return
			default:
				time.Sleep(5 * time.Millisecond)
				continue
			}
		}
		s.wg.Add(1)
		go func(conn net.Conn) {
			defer s.wg.Done()
			s.active.Add(1)
			defer s.active.Add(-1)
			defer conn.Close()
			s.handleSMTP(conn)
		}(conn)
	}
}

func (s *EventSink) handleSMTP(conn net.Conn) {
	reader := newLineReader(conn)
	write := func(line string) bool {
		_, err := io.WriteString(conn, line+"\r\n")
		return err == nil
	}
	if !write("220 golang-anything ESMTP") {
		return
	}
	var from string
	var to []string
	for {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, err := reader.ReadLine()
		if err != nil {
			return
		}
		// Rust 用 BufReader::read_line 读 SMTP，非法 UTF-8 会让读取失败并
		// 直接关闭会话；这里保持同样的行为，不把坏字节记成邮件。
		if !utf8.ValidString(line) {
			return
		}
		cmd := strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(cmd)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			if !write("250-golang-anything") || !write("250 AUTH PLAIN LOGIN") {
				return
			}
		case strings.HasPrefix(upper, "HELO"):
			if !write("250 golang-anything") {
				return
			}
		case strings.HasPrefix(upper, "MAIL FROM:"):
			from = strings.TrimSpace(cmd[len("MAIL FROM:"):])
			if !write("250 OK") {
				return
			}
		case strings.HasPrefix(upper, "RCPT TO:"):
			to = append(to, strings.TrimSpace(cmd[len("RCPT TO:"):]))
			if !write("250 OK") {
				return
			}
		case upper == "DATA":
			if !write("354 End data with <CR><LF>.<CR><LF>") {
				return
			}
			var data strings.Builder
			for {
				raw, err := reader.ReadLine()
				if err != nil {
					return
				}
				if !utf8.ValidString(raw) {
					return
				}
				line := strings.TrimRight(raw, "\r\n")
				if line == "." {
					break
				}
				if strings.HasPrefix(line, "..") {
					line = line[1:]
				}
				data.WriteString(line)
				data.WriteByte('\n')
			}
			body := data.String()
			if s.config.SMTPParts {
				body = FormatEmail(body)
			}
			s.push(fmt.Sprintf("smtp from %s to %s\n%s", from, strings.Join(to, ", "), body))
			from, to = "", nil
			if !write("250 OK queued") {
				return
			}
		case strings.HasPrefix(upper, "AUTH"):
			if !write("235 Authentication succeeded") {
				return
			}
		case upper == "RSET":
			from, to = "", nil
			if !write("250 OK") {
				return
			}
		case upper == "QUIT":
			_ = write("221 Bye")
			return
		case strings.HasPrefix(upper, "STARTTLS"):
			if !write("454 TLS not available") {
				return
			}
		default:
			if !write("250 OK") {
				return
			}
		}
	}
}

type lineReader struct {
	conn net.Conn
	buf  []byte
}

func newLineReader(conn net.Conn) *lineReader { return &lineReader{conn: conn} }

func (r *lineReader) ReadLine() (string, error) {
	for {
		if i := bytes.IndexByte(r.buf, '\n'); i >= 0 {
			line := string(r.buf[:i+1])
			r.buf = r.buf[i+1:]
			return line, nil
		}
		chunk := make([]byte, 4096)
		n, err := r.conn.Read(chunk)
		if n > 0 {
			r.buf = append(r.buf, chunk[:n]...)
			continue
		}
		if err != nil {
			if len(r.buf) > 0 {
				line := string(r.buf)
				r.buf = nil
				return line, nil
			}
			return "", err
		}
	}
}

type shellOutput struct {
	stdout string
	stderr string
	exit   int
	// status 是 Rust `ExitStatus` 的 Display 文本（`exit status: 3`、
	// `signal: 15 (SIGTERM)`），让 DB 失败信息与 rust-anything 一致。
	status string
}

// effectShellShown 是 Rust `process::shown` 的命令文本：程序名加参数，用空格连接。
func effectShellShown(command string) string {
	if runtime.GOOS == "windows" {
		return "cmd /S /C " + command
	}
	return "sh -c " + command
}

// shellStartError 让无法启动 shell 时的错误文本与 rust-anything 一致：
// 缺少程序时指名 PATH 和 doctor，其余启动失败带上 Rust 风格的命令和 OS 错误。
func shellStartError(command string, err error) error {
	var execErr *exec.Error
	if errors.As(err, &execErr) && errors.Is(execErr.Err, exec.ErrNotFound) {
		return fmt.Errorf("`%s` not found on PATH; run `golang-anything doctor`", execErr.Name)
	}
	return fmt.Errorf("running `%s`: %s", effectShellShown(command), shellErrorDetail(err))
}

// effectCommandLimit 与 Rust `process::limit(QUICK)` 相同：默认 60 秒，
// `RUST_ANYTHING_COMMAND_TIMEOUT` 给出合法的正秒数时以它为准；非法值
// （非数字、非正、非有限、超出 Duration）回退到默认值。
func effectCommandLimit() time.Duration {
	if raw, ok := os.LookupEnv("RUST_ANYTHING_COMMAND_TIMEOUT"); ok {
		if seconds, err := strconv.ParseFloat(raw, 64); err == nil {
			if limit, ok := effectSeconds(seconds); ok {
				return limit
			}
		}
	}
	return 60 * time.Second
}

func effectSeconds(seconds float64) (time.Duration, bool) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 {
		return 0, false
	}
	// Rust's Duration::try_from_secs_f64 overflows at 2^64 seconds; a value that
	// large falls back to the default. Between Go's ceiling and Rust's, clamp:
	// Rust would wait for far longer than any process lives.
	if seconds >= 18446744073709551616 {
		return 0, false
	}
	const maxSeconds = float64(math.MaxInt64) / float64(time.Second)
	if seconds > maxSeconds {
		return time.Duration(math.MaxInt64), true
	}
	return time.Duration(seconds * float64(time.Second)), true
}

// effectShellTimeout 是 Rust `process::wait` 的超时文本：命令名、整秒限制
// 和允许延长限制的环境变量。
func effectShellTimeout(shown string, limit time.Duration) error {
	return fmt.Errorf(
		"`%s` was still running after %ds and was stopped (set RUST_ANYTHING_COMMAND_TIMEOUT to allow longer; a test runner in watch mode never ends, so run it once, e.g. `vitest run`)",
		shown, int64(limit/time.Second),
	)
}

func runEffectShell(command, cwd, repo string, env []string) (shellOutput, error) {
	command = withRepoScripts(command, repo)
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/S", "/C", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = nil
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	setEffectProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return shellOutput{}, shellStartError(command, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	limit := effectCommandLimit()
	var err error
	select {
	case err = <-done:
	case <-time.After(limit):
		killEffectProcess(cmd)
		<-done
		return shellOutput{stdout: stdout.String(), stderr: stderr.String()},
			effectShellTimeout(effectShellShown(command), limit)
	}
	out := shellOutput{stdout: stdout.String(), stderr: stderr.String()}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			out.exit = exitErr.ExitCode()
			out.status = effectExitStatus(exitErr.ProcessState, out.exit)
			return out, nil
		}
		return out, shellStartError(command, err)
	}
	return out, nil
}

// dumpText 统一 dump 工具的行尾，使 Windows 录制能在其它系统回放。
// 与 Rust 一样先按 UTF-8 lossy 读取，非法字节不原样进入 effects。
func dumpText(stdout string) string {
	return strings.ReplaceAll(utf8Lossy([]byte(stdout)), "\r\n", "\n")
}

// withRepoScripts 把命令中按相对路径引用的脚本指向仓库副本；重定向目标、
// here-document 内容、注释和输出重定向保持原样。
func withRepoScripts(command, repo string) string {
	words := shellWords(command)
	var out strings.Builder
	kept := 0
	skipNext := false
	for _, word := range words {
		if word.op {
			skipNext = strings.Contains(word.text, ">") || strings.HasPrefix(word.text, "<<")
			continue
		}
		if skipNext {
			skipNext = false
			continue
		}
		path := word.text
		ext := asciiLower(strings.TrimPrefix(filepath.Ext(path), "."))
		inRepo := filepath.Join(repo, path)
		if scriptExtensions[ext] && !filepath.IsAbs(path) && isFile(inRepo) {
			out.WriteString(command[kept:word.start])
			out.WriteString(quoteShellPath(inRepo))
			kept = word.end
		}
	}
	out.WriteString(command[kept:])
	return out.String()
}

var scriptExtensions = map[string]bool{
	"py": true, "sh": true, "bash": true, "js": true, "mjs": true, "cjs": true,
	"ts": true, "rb": true, "php": true, "pl": true, "ps1": true, "bat": true,
	"cmd": true, "sql": true,
}

type shellWord struct {
	start int
	end   int
	text  string
	op    bool
}

type heredoc struct {
	delimiter string
	tabs      bool
}

// shellWords 按 shell 的方式拆词：未加引号的空白、`;`、`&`、`|` 分词，
// 未加引号的 `<`/`>` 自成一词，引号只分组不进入文本；here-document 的正文
// 是输入，不给词。sh 用 `\` 续行/转义并跳过 `#` 注释；cmd 用 `^` 转义，
// 并用 `(`...`)` 分组。
func shellWords(command string) []shellWord {
	return shellWordsAs(command, runtime.GOOS != "windows")
}

func shellWordsAs(command string, unix bool) []shellWord {
	var words []shellWord
	var current *shellWord
	var quote byte
	var heredocs []heredoc
	blocks := 0
	escape := byte('^')
	if unix {
		escape = '\\'
	}
	for i := 0; i < len(command); {
		r, size := utf8.DecodeRuneInString(command[i:])
		c := command[i]
		// `\`（sh）或 `^`（cmd）后的换行把两行连起来，不属于任何词。
		if quote == 0 && c == escape {
			rest := command[i+size:]
			if strings.HasPrefix(rest, "\r\n") {
				i += size + 2
				continue
			}
			if strings.HasPrefix(rest, "\n") {
				i += size + 1
				continue
			}
		}
		inOp := current != nil && current.op
		redirect := quote == 0 && (c == '<' || c == '>')
		opens := !unix && quote == 0 && c == '(' && current == nil
		closes := !unix && quote == 0 && c == ')' && blocks > 0
		separator := quote == 0 &&
			(unicode.IsSpace(r) || c == ';' || c == '&' || c == '|' ||
				(unix && (c == '(' || c == ')')) || opens || closes)
		if opens {
			blocks++
		} else if closes {
			blocks--
		}
		opGoesOn := redirect || (c == '-' && current != nil && current.text == "<<")
		if separator || (redirect && !inOp) || (inOp && !opGoesOn) {
			finishShellWord(&words, &heredocs, current)
			current = nil
		}
		// sh：未加引号、位于词首的 `#` 注释到行尾。
		if unix && c == '#' && quote == 0 && current == nil {
			if newline := strings.IndexByte(command[i:], '\n'); newline >= 0 {
				i += newline
			} else {
				i = len(command)
			}
			continue
		}
		if separator {
			i += size
			if c == '\n' && len(heredocs) > 0 {
				i = pastHeredocs(command, i, &heredocs)
			}
			continue
		}
		if current == nil {
			current = &shellWord{start: i, end: i, op: redirect}
		}
		w := current
		switch {
		case quote != 0 && c == quote:
			quote = 0
		// sh：双引号里的 `\` 只转义 `$`、反引号、`"`、`\` 和换行。
		case quote == '"' && unix && c == '\\':
			nextRune, nextSize := rune(0), 0
			if i+size < len(command) {
				nextRune, nextSize = utf8.DecodeRuneInString(command[i+size:])
			}
			if nextSize > 0 && strings.ContainsRune("$`\"\\\n", nextRune) {
				if nextRune != '\n' {
					w.text += string(nextRune)
				}
				i += size + nextSize
				w.end = i
				continue
			}
			w.text += "\\"
		case quote != 0:
			w.text += string(r)
		case c == '"':
			quote = '"'
		case unix && c == '\'':
			quote = '\''
		case c == escape:
			if i+size < len(command) {
				nextRune, nextSize := utf8.DecodeRuneInString(command[i+size:])
				w.text += string(nextRune)
				i += size + nextSize
				w.end = i
				continue
			}
		default:
			w.text += string(r)
		}
		i += size
		w.end = i
	}
	finishShellWord(&words, &heredocs, current)
	return words
}

// finishShellWord 结束一个词；紧跟在 `<<`/`<<-` 后的词是 here-document 的
// 结束标记。
func finishShellWord(words *[]shellWord, heredocs *[]heredoc, word *shellWord) {
	if word == nil || word.end <= word.start {
		return
	}
	if len(*words) > 0 {
		previous := (*words)[len(*words)-1]
		if previous.op && !word.op && (previous.text == "<<" || previous.text == "<<-") {
			*heredocs = append(*heredocs, heredoc{delimiter: word.text, tabs: previous.text == "<<-"})
		}
	}
	*words = append(*words, *word)
}

// pastHeredocs 跳过从 from 开始的挂起 here-document 正文，返回命令继续的位置。
func pastHeredocs(command string, from int, heredocs *[]heredoc) int {
	for _, doc := range *heredocs {
		for from < len(command) {
			end := len(command)
			if newline := strings.IndexByte(command[from:], '\n'); newline >= 0 {
				end = from + newline
			}
			line := strings.TrimSuffix(command[from:end], "\r")
			if doc.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			from = end + 1
			if from > len(command) {
				from = len(command)
			}
			if line == doc.delimiter {
				break
			}
		}
	}
	*heredocs = nil
	return from
}

func quoteShellPath(path string) string {
	if runtime.GOOS == "windows" {
		return `"` + path + `"`
	}
	return `'` + strings.ReplaceAll(path, `'`, `'\''`) + `'`
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
