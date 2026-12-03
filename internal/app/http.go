package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// HTTPConfig 描述一个整应用 HTTP 服务器。
type HTTPConfig struct {
	Port         int      `json:"port,omitempty"`
	Args         []string `json:"args,omitempty"`
	Fresh        []string `json:"fresh,omitempty"`
	PaceMS       int      `json:"pace_ms,omitempty"`
	ReadySecs    int      `json:"ready_secs,omitempty"`
	ReadyRequest string   `json:"ready_request,omitempty"`
}

// HTTPRequest 是一条录制请求。
type HTTPRequest struct {
	Method     string            `json:"method,omitempty"`
	Path       string            `json:"path"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       string            `json:"body,omitempty"`
	BodyBase64 string            `json:"body_base64,omitempty"`
	BodyFile   string            `json:"body_file,omitempty"`
}

// HTTPExpect 是服务器响应。
type HTTPExpect struct {
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       string            `json:"body,omitempty"`
	BodyBase64 string            `json:"body_base64,omitempty"`
	BodyFile   string            `json:"body_file,omitempty"`
}

// HTTPCase 是一条整应用 HTTP 用例。
type HTTPCase struct {
	Name     string      `json:"name"`
	Request  HTTPRequest `json:"request"`
	Expect   HTTPExpect  `json:"expect"`
	Effects  string      `json:"effects,omitempty"`
	Unstable bool        `json:"unstable,omitempty"`
}

// HTTPInput 是 HTTP --inputs JSONL 的一行。
type HTTPInput struct {
	Name string `json:"name,omitempty"`
	HTTPRequest
}

var httpSkipHeaders = map[string]bool{
	"date": true, "host": true, "server": true, "connection": true, "keep-alive": true,
	"transfer-encoding": true, "content-length": true, "x-powered-by": true, "etag": true,
	"last-modified": true, "age": true, "via": true,
}

func readHTTPInputs(path string) ([]HTTPInput, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []HTTPInput
	for i, line := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var input HTTPInput
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&input); err != nil {
			return nil, fmt.Errorf("%s: physical line %d: %w", path, i+1, err)
		}
		if input.Method == "" {
			input.Method = "GET"
		}
		out = append(out, input)
	}
	return out, nil
}

func readHTTPCases(repo string) ([]HTTPCase, error) {
	b, err := os.ReadFile(filepath.Join(CasesPath(repo), "http", "cases.jsonl"))
	if err != nil {
		return nil, err
	}
	var out []HTTPCase
	for i, line := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var c HTTPCase
		if err := json.Unmarshal(line, &c); err != nil {
			return nil, fmt.Errorf("http/cases.jsonl 第 %d 行：%w", i+1, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func writeHTTPCases(repo string, cases []HTTPCase) error {
	dir := filepath.Join(CasesPath(repo), "http")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for _, c := range cases {
		raw, err := json.Marshal(c)
		if err != nil {
			return err
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	return os.WriteFile(filepath.Join(dir, "cases.jsonl"), []byte(b.String()), 0o644)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func replacePort(words []string, port int) []string {
	out := make([]string, len(words))
	for i, word := range words {
		out[i] = strings.ReplaceAll(word, "{port}", fmt.Sprint(port))
	}
	return out
}

func startHTTP(repo string, run []string, conf *HTTPConfig, timeoutSecs int, extraEnv []string, effects *EffectsConfig, sandboxed bool) (*exec.Cmd, int, string, *EventSink, error) {
	port := conf.Port
	if port == 0 {
		var err error
		port, err = freePort()
		if err != nil {
			return nil, 0, "", nil, err
		}
	}
	work := repo
	if len(conf.Fresh) > 0 {
		var err error
		work, err = os.MkdirTemp("", "golang-anything-http-*")
		if err != nil {
			return nil, 0, "", nil, err
		}
		base := filepath.Join(CasesPath(repo), "http", "files")
		if err := CopyTreeAll(base, work); err != nil {
			_ = os.RemoveAll(work)
			return nil, 0, "", nil, err
		}
	}
	sinks, err := StartSinks(effects)
	if err != nil {
		if work != repo {
			_ = os.RemoveAll(work)
		}
		return nil, 0, "", nil, err
	}
	if sinks != nil {
		if err := sinks.Reset(work, repo); err != nil {
			sinks.Close()
			if work != repo {
				_ = os.RemoveAll(work)
			}
			return nil, 0, "", nil, err
		}
	}
	full := append([]string{}, run...)
	full = append(full, conf.Args...)
	full = replacePort(full, port)
	for i := range full {
		full[i] = ResolveWord(repo, full[i])
	}
	args := full[1:]
	cmd := exec.Command(full[0], args...)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), fmt.Sprintf("PORT=%d", port))
	if sinks != nil {
		cmd.Env = append(cmd.Env, sinks.Env()...)
	}
	cmd.Env = append(cmd.Env, extraEnv...)
	var stderr bytes.Buffer
	cmd.Stdout = &stderr
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		if sinks != nil {
			sinks.Close()
		}
		_ = os.RemoveAll(work)
		return nil, 0, "", nil, err
	}
	deadline := time.Now().Add(time.Duration(readySeconds(conf.ReadySecs)) * time.Second)
	var readyErr error
	if conf.ReadyRequest == "" {
		readyErr = waitPort(port, deadline)
	} else {
		readyErr = waitHTTP(port, conf.ReadyRequest, deadline)
	}
	if readyErr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if sinks != nil {
			sinks.Close()
		}
		if work != repo {
			_ = os.RemoveAll(work)
		}
		return nil, 0, "", nil, fmt.Errorf("%w（子进程输出：%s）", readyErr, strings.TrimSpace(stderr.String()))
	}
	if sinks != nil && conf.ReadyRequest != "" {
		// 就绪探针也可能打到 sink；它不属于任何用例。
		_ = sinks.Take(work, repo)
	}
	return cmd, port, work, sinks, nil
}

func readySeconds(n int) int {
	if n <= 0 {
		return 60
	}
	return n
}

func waitPort(port int, deadline time.Time) error {
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
		if err == nil {
			conn.Close()
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("server did not open its port")
}

func stopHTTP(cmd *exec.Cmd, work string, sinks *EventSink) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	if sinks != nil {
		sinks.Close()
	}
	if work != "" && strings.HasPrefix(filepath.Base(work), "golang-anything-http-") {
		_ = os.RemoveAll(work)
	}
}

func waitHTTP(port int, ready string, deadline time.Time) error {
	method, path := "GET", ready
	if strings.Contains(ready, " ") {
		method, path, _ = strings.Cut(ready, " ")
	}
	client := &http.Client{Timeout: 5 * time.Second}
	last := "no answer"
	for time.Now().Before(deadline) {
		req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode < 300 {
				return nil
			}
			last = fmt.Sprintf("status %d", resp.StatusCode)
		} else {
			last = err.Error()
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("server did not become ready: %s", last)
}

func sendHTTP(port int, req HTTPRequest) (HTTPExpect, error) {
	return sendHTTPTo(fmt.Sprintf("http://127.0.0.1:%d", port), req)
}

func sendHTTPTo(base string, req HTTPRequest) (HTTPExpect, error) {
	var body []byte
	if req.BodyBase64 != "" {
		b, err := base64.StdEncoding.DecodeString(req.BodyBase64)
		if err != nil {
			return HTTPExpect{}, err
		}
		body = b
	} else if req.BodyFile != "" {
		b, err := os.ReadFile(req.BodyFile)
		if err != nil {
			return HTTPExpect{}, fmt.Errorf("读取 body_file：%w", err)
		}
		body = b
	} else if req.Body != "" {
		body = []byte(req.Body)
	}
	method := req.Method
	if method == "" {
		method = "GET"
	}
	httpReq, err := http.NewRequest(method, strings.TrimRight(base, "/")+req.Path, bytes.NewReader(body))
	if err != nil {
		return HTTPExpect{}, err
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{DisableCompression: true},
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return HTTPExpect{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return HTTPExpect{}, err
	}
	out := HTTPExpect{Status: resp.StatusCode, Headers: map[string]string{}}
	for k, values := range resp.Header {
		lower := strings.ToLower(k)
		if httpSkipHeaders[lower] {
			continue
		}
		out.Headers[lower] = strings.Join(values, ", ")
	}
	if utf8.Valid(raw) {
		out.Body = string(raw)
	} else {
		out.BodyBase64 = base64.StdEncoding.EncodeToString(raw)
	}
	return out, nil
}

func recordHTTP(repo string, config *Config, opts RecordOptions, effects *EffectsConfig, floatTolerance *float64, floatFiles map[string]string) (RecordResult, error) {
	run := opts.Run
	if len(run) == 0 && config != nil {
		run = config.Run
	}
	if len(run) == 0 {
		return RecordResult{}, errors.New("缺少原始命令：app record <repo> --http -- <command>")
	}
	conf := HTTPConfig{}
	if config != nil && config.HTTP != nil {
		conf = *config.HTTP
	}
	if opts.HTTPPort > 0 {
		conf.Port = opts.HTTPPort
	}
	if len(opts.HTTPArgs) > 0 {
		conf.Args = opts.HTTPArgs
	}
	if opts.PaceMS > 0 {
		conf.PaceMS = opts.PaceMS
	}
	if opts.ReadySecs > 0 {
		conf.ReadySecs = opts.ReadySecs
	}
	if opts.ReadyRequest != "" {
		conf.ReadyRequest = opts.ReadyRequest
	}
	if len(opts.Fresh) > 0 {
		conf.Fresh = opts.Fresh
	}
	if opts.NoFresh {
		conf.Fresh = nil
	}
	if opts.NoArgs {
		conf.Args = nil
	}
	if err := validateFresh(conf.Fresh); err != nil {
		return RecordResult{}, err
	}
	if len(conf.Fresh) > 0 {
		base := filepath.Join(CasesPath(repo), "http", "files")
		_ = os.RemoveAll(base)
		if err := os.MkdirAll(base, 0o755); err != nil {
			return RecordResult{}, err
		}
		for _, item := range conf.Fresh {
			src := item
			if !filepath.IsAbs(src) {
				src = filepath.Join(repo, item)
			}
			dst := filepath.Join(base, filepath.Clean(item))
			if err := CopyTree(src, dst); err != nil {
				return RecordResult{}, err
			}
		}
	}
	var inputs []HTTPInput
	inputCount := 0
	if opts.Inputs != "" {
		var err error
		inputs, err = readHTTPInputs(opts.Inputs)
		if err != nil {
			return RecordResult{}, err
		}
		inputCount = len(inputs)
	}
	examples := 0
	var skippedExamples []string
	if !opts.NoDocs {
		docs, skipped, err := harvestCurlExamples(repo)
		if err != nil {
			return RecordResult{}, err
		}
		examples = len(docs)
		skippedExamples = skipped
		// rust 的顺序是文档示例在前、显式输入在后。
		inputs = append(docs, inputs...)
	}
	if len(inputs) == 0 {
		inputs = []HTTPInput{
			{Name: "root", HTTPRequest: HTTPRequest{Method: "GET", Path: "/"}},
			{Name: "health", HTTPRequest: HTTPRequest{Method: "GET", Path: "/health"}},
		}
	}
	normalize := opts.Normalize
	if len(normalize) == 0 && config != nil {
		normalize = config.Normalize
	}
	custom := map[string]string{}
	if config != nil {
		for k, v := range config.Normalizers {
			custom[k] = v
		}
	}
	var names []string
	for _, item := range normalize {
		if name, pattern, ok := strings.Cut(item, "="); ok {
			name = strings.TrimSpace(name)
			if _, err := regexp.Compile(pattern); err != nil {
				return RecordResult{}, fmt.Errorf("normalizer %s: %w", name, err)
			}
			custom[name] = pattern
			names = append(names, name)
		} else if item == "timestamps" || item == "uuids" || item == "key-order" {
			names = append(names, item)
		} else if _, ok := custom[item]; ok {
			names = append(names, item)
		} else {
			return RecordResult{}, fmt.Errorf("未知 normalizer %q", item)
		}
	}
	first, firstEffects, err := runHTTPPass(repo, run, &conf, inputs, opts.Timeout, effects, opts.Sandbox)
	if err != nil {
		return RecordResult{}, err
	}
	second, secondEffects, err := runHTTPPass(repo, run, &conf, inputs, opts.Timeout, effects, opts.Sandbox)
	if err != nil {
		return RecordResult{}, err
	}
	var cases []HTTPCase
	for i, input := range inputs {
		name := input.Name
		if name == "" {
			name = fmt.Sprintf("%s %s", input.Method, input.Path)
		}
		a := normalizeHTTP(first[i], names, custom)
		b := normalizeHTTP(second[i], names, custom)
		aEffects := ""
		bEffects := ""
		if effects != nil {
			aEffects = NormalizeText(firstEffects[i], names, custom)
			bEffects = NormalizeText(secondEffects[i], names, custom)
		}
		unstable := len(compareHTTP(a, b)) > 0 || aEffects != bEffects
		cases = append(cases, HTTPCase{Name: name, Request: input.HTTPRequest, Expect: a, Effects: aEffects, Unstable: unstable})
	}
	config = configOrNew(config)
	config.HTTP = &conf
	config.Run = run
	config.Normalize = names
	config.Normalizers = custom
	config.FloatTolerance = floatTolerance
	config.FloatFiles = floatFiles
	config.Effects = effects
	config.Recorded = nil
	for _, c := range cases {
		config.Recorded = append(config.Recorded, c.Name)
	}
	if err := writeHTTPCases(repo, cases); err != nil {
		return RecordResult{}, err
	}
	if err := SaveConfig(repo, config); err != nil {
		return RecordResult{}, err
	}
	recorded := make([]string, 0, len(cases))
	for _, c := range cases {
		recorded = append(recorded, c.Name)
	}
	return RecordResult{
		Schema: "golang-anything/app-record@1", Repo: repo, Name: config.Name, Run: run,
		Cases: len(cases), Config: ConfigPath(repo),
		CasesFile: filepath.Join(CasesPath(repo), "http", "cases.jsonl"),
		Dir:       repo, Examples: examples, Inputs: inputCount, Traps: 0,
		TrapsDropped: 0, Noisy: []string{}, Noise: []any{}, TimedOut: []string{},
		Recorded: recorded, Stale: []string{}, Kept: []string{}, Unstable: []string{},
		NoArgs: 0, SkippedExamples: skippedExamples,
	}, nil
}

func configOrNew(config *Config) *Config {
	if config != nil {
		return config
	}
	return &Config{Schema: Schema, Name: "app", TimeoutSecs: 30}
}

func compareHTTP(want HTTPExpect, got HTTPExpect) []string {
	var diff []string
	if want.Status != got.Status {
		diff = append(diff, fmt.Sprintf("status: want %d got %d", want.Status, got.Status))
	}
	for k, v := range want.Headers {
		if got.Headers[strings.ToLower(k)] != v {
			diff = append(diff, fmt.Sprintf("header %s: want %q got %q", k, v, got.Headers[strings.ToLower(k)]))
		}
	}
	// Compare bytes, not the JSON spelling: an expected text body and a got
	// binary body are the same field, and an expected binary body must differ
	// from an empty text body.
	wantBytes, wantOK := expectBodyBytes(want)
	gotBytes, gotOK := expectBodyBytes(got)
	binary := want.BodyBase64 != "" || got.BodyBase64 != ""
	if !wantOK || !gotOK || !bytes.Equal(wantBytes, gotBytes) {
		if binary {
			diff = append(diff, "binary body differs")
		} else {
			diff = append(diff, diffLines("body", want.Body, got.Body, false, 0)...)
		}
	}
	return diff
}

func expectBodyBytes(expect HTTPExpect) ([]byte, bool) {
	if expect.BodyBase64 == "" {
		return []byte(expect.Body), true
	}
	raw, err := base64.StdEncoding.DecodeString(expect.BodyBase64)
	if err != nil {
		return nil, false
	}
	return raw, true
}

func runHTTPPass(repo string, run []string, conf *HTTPConfig, inputs []HTTPInput, timeout int, effects *EffectsConfig, sandboxed bool) ([]HTTPExpect, []string, error) {
	cmd, port, work, sinks, err := startHTTP(repo, run, conf, timeout, nil, effects, sandboxed)
	if err != nil {
		return nil, nil, err
	}
	defer stopHTTP(cmd, work, sinks)
	out := make([]HTTPExpect, 0, len(inputs))
	effectTexts := make([]string, 0, len(inputs))
	for _, input := range inputs {
		expect, err := sendHTTP(port, input.HTTPRequest)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, expect)
		if sinks != nil {
			effectTexts = append(effectTexts, sinks.Take(work, repo))
		}
		if conf.PaceMS > 0 {
			time.Sleep(time.Duration(conf.PaceMS) * time.Millisecond)
		}
	}
	return out, effectTexts, nil
}

func normalizeHTTP(expect HTTPExpect, names []string, custom map[string]string) HTTPExpect {
	expect.Body = NormalizeText(expect.Body, names, custom)
	for k, v := range expect.Headers {
		expect.Headers[k] = NormalizeText(v, names, custom)
	}
	return expect
}

func replayHTTP(repo string, config *Config, opts ReplayOptions) (ReplayResult, error) {
	if config.Pin != nil {
		return ReplayResult{}, errors.New("已保存 --pin-clock 只支持 Python 或 Node/JS/TS CLI 录制；HTTP 录制请重新 app record --no-pin-clock")
	}
	cases, err := readHTTPCases(repo)
	if err != nil {
		return ReplayResult{}, err
	}
	command := opts.Build
	if len(command) == 0 {
		command = config.Run
	}
	if len(command) == 0 {
		return ReplayResult{}, errors.New("没有回放命令；用 --build 指定 Go 构建")
	}
	conf := *config.HTTP
	if opts.Port > 0 {
		conf.Port = opts.Port
	}
	for _, env := range opts.Env {
		if strings.HasPrefix(env, "GOLANG_ANYTHING_NO_FALLBACK=") {
			// 前门在严格模式会拒绝未接线路由，包括就绪探针；直接等端口。
			conf.ReadyRequest = ""
		}
	}
	cmd, port, work, sinks, err := startHTTP(repo, command, &conf, opts.Timeout, opts.Env, config.Effects, false)
	if err != nil {
		return ReplayResult{}, err
	}
	defer stopHTTP(cmd, work, sinks)
	result := ReplayResult{Schema: "golang-anything/app-replay@1", Repo: repo, Command: command}
	for _, c := range cases {
		if opts.OnlyCase != "" && c.Name != opts.OnlyCase {
			continue
		}
		got, err := sendHTTP(port, c.Request)
		got = normalizeHTTP(got, config.Normalize, config.Normalizers)
		gotEffects := ""
		if sinks != nil {
			gotEffects = NormalizeText(sinks.Take(work, repo), config.Normalize, config.Normalizers)
		}
		row := ReplayRow{Name: c.Name, Passed: true, ExitWant: c.Expect.Status, ExitGot: got.Status}
		if err != nil {
			row.Passed = false
			row.Reason = err.Error()
		} else if c.Unstable {
			row.Reason = "HTTP 输出不稳定，已忽略响应比较"
		} else {
			row.Diff = compareHTTP(c.Expect, got)
			if gotEffects != c.Effects {
				row.Diff = append(row.Diff, diffLines("effects", c.Effects, gotEffects, opts.Redact, 0)...)
			}
			if len(row.Diff) > 0 {
				row.Passed = false
				row.Reason = "HTTP 响应不同"
				if opts.Redact {
					row.Diff = []string{"response shape differs"}
				}
			}
		}
		result.Rows = append(result.Rows, row)
		result.Cases++
		if row.Passed {
			result.Passed++
		} else {
			result.Failed++
		}
		if config.HTTP.PaceMS > 0 {
			time.Sleep(time.Duration(config.HTTP.PaceMS) * time.Millisecond)
		}
	}
	result.Report = filepath.Join(CasesPath(repo), "http", ReportFile)
	if err := writeReplayReport(result, opts.Redact); err != nil {
		return result, err
	}
	finalizeReplay(&result)
	return result, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
