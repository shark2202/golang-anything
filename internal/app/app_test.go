package app

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang-anything/internal/proc"
)

func python(t *testing.T) string {
	t.Helper()
	// Windows 的官方 Python 安装通常只有 python.exe，没有 python3.exe。
	path, ok := proc.FindPython()
	if !ok {
		t.Skip("python3/python 不可用")
	}
	return path
}

func node(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node 不可用")
	}
	return path
}

func fixture(t *testing.T) (string, []string) {
	t.Helper()
	repo := t.TempDir()
	script := `import sys
print("hello", *sys.argv[1:])
if sys.stdin.isatty():
    pass
`
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo, []string{python(t), "cli.py"}
}

func TestFloatToleranceAndFloatFiles(t *testing.T) {
	repo := t.TempDir()
	original := `import struct
print(0.30000000000000004)
with open("floats.bin", "wb") as f:
    f.write(struct.pack("<ff", 0.1, 0.2))
`
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	tolerance := 1e-6
	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 10, NoTraps: true, NoFresh: true,
		FloatTolerance: &tolerance, FloatFiles: []string{"floats.bin=f32le"},
	}); err != nil {
		t.Fatal(err)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cases[0].Expect.Files["floats.bin"], "b64:") {
		t.Fatalf("float 文件没有按原始浮点保存：%q", cases[0].Expect.Files["floats.bin"])
	}
	approx := `import struct
print(0.3)
with open("floats.bin", "wb") as f:
    f.write(struct.pack("<ff", float(0.1) + 1e-9, 0.2))
`
	if err := os.WriteFile(filepath.Join(repo, "approx.py"), []byte(approx), 0o644); err != nil {
		t.Fatal(err)
	}
	replayed, err := Replay(ReplayOptions{Repo: repo, Build: []string{python(t), "approx.py"}, Timeout: 10})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Failed != 0 || replayed.Passed != 1 {
		t.Fatalf("容差回放 = %#v", replayed.Rows)
	}
	// 去掉容差后同一构建必须失败，证明容差确实生效。
	config, err := LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	config.FloatTolerance = nil
	if err := SaveConfig(repo, config); err != nil {
		t.Fatal(err)
	}
	strict, err := Replay(ReplayOptions{Repo: repo, Build: []string{python(t), "approx.py"}, Timeout: 10})
	if err != nil {
		t.Fatal(err)
	}
	if strict.Failed == 0 {
		t.Fatal("没有容差时应检测到差异")
	}
}

func TestFrontDoorLibrary(t *testing.T) {
	repo, run := fixture(t)
	if _, err := Record(RecordOptions{Repo: repo, Run: run, Timeout: 30, NoTraps: true}); err != nil {
		t.Fatal(err)
	}
	front, err := FrontDoor(FrontDoorOptions{Repo: repo, Library: true})
	if err != nil {
		t.Fatal(err)
	}
	if front.Binary != "" || front.Replay != nil {
		t.Fatalf("库前门 = %#v", front)
	}
	raw, err := os.ReadFile(front.Main)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"package app", "func Run(", "io.Reader"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("库前门缺少 %q：\n%s", want, raw)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "app", "main.go")); !os.IsNotExist(err) {
		t.Fatal("库模式不应留下 main.go")
	}
	// 切回可执行前门时删掉生成的库文件。
	exe, err := FrontDoor(FrontDoorOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if exe.Binary == "" || exe.Replay == nil || exe.Replay.Failed != 0 {
		t.Fatalf("可执行前门 = %#v", exe)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "app", "frontdoor.go")); !os.IsNotExist(err) {
		t.Fatal("可执行模式不应留下 frontdoor.go")
	}
	if _, err := FrontDoor(FrontDoorOptions{Repo: repo, Library: true}); err == nil {
		t.Fatal("已有 wire 文件时库模式应拒绝")
	}
}

func httpEffectFixture(t *testing.T) (string, []string, string) {
	t.Helper()
	py := python(t)
	repo := t.TempDir()
	server := `import os, urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer
class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self):
        try:
            urllib.request.urlopen(os.environ["HOOK"] + "/hook", timeout=5).read()
        except Exception as e:
            print("hook failed", e, flush=True)
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b'ok')
class Server(HTTPServer):
    def server_bind(self):
        import socketserver
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = host
        self.server_port = port
Server(('127.0.0.1', int(os.environ['PORT'])), H).serve_forever()
`
	if err := os.WriteFile(filepath.Join(repo, "server.py"), []byte(server), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(repo, "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"name":"root","method":"GET","path":"/"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo, []string{py, "server.py"}, inputs
}

func TestHTTPEffectsRecordAndReplay(t *testing.T) {
	repo, run, inputs := httpEffectFixture(t)
	if _, err := Record(RecordOptions{
		Repo: repo, Run: run, Inputs: inputs, HTTP: true, ReadyRequest: "GET /health", Timeout: 10,
		EffectKinds: []string{"http"}, EffectEnv: []string{"HOOK=http-url"},
		EffectResponse: []string{"GET /hook=202 accepted"},
	}); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if config.Effects == nil || !config.Effects.HTTP {
		t.Fatalf("effects = %#v", config.Effects)
	}
	cases, err := readHTTPCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cases[0].Effects, "http GET http://sink/hook") {
		t.Fatalf("HTTP effects = %q", cases[0].Effects)
	}
	replayed, err := Replay(ReplayOptions{Repo: repo, Timeout: 10})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Failed != 0 {
		t.Fatalf("HTTP 回放失败：%#v", replayed.Rows)
	}
}

func TestRecordReplayFrontDoorAndDrift(t *testing.T) {
	repo, run := fixture(t)
	recorded, err := Record(RecordOptions{Repo: repo, Run: run, Timeout: 30})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Cases == 0 {
		t.Fatal("应录制用例")
	}
	if _, err := os.Stat(filepath.Join(CasesPath(repo), "cases.jsonl")); err != nil {
		t.Fatal(err)
	}
	replayed, err := Replay(ReplayOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Failed != 0 || replayed.Passed != replayed.Cases {
		t.Fatalf("原始回放 = %d/%d，失败 %#v", replayed.Passed, replayed.Cases, replayed.Rows)
	}
	front, err := FrontDoor(FrontDoorOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if front.Replay == nil || front.Replay.Failed != 0 {
		t.Fatalf("前门回放 = %#v", front.Replay)
	}
	drift, err := Drift(repo, []string{front.Binary}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if drift.OriginalChanged || drift.BuildFailed {
		t.Fatalf("drift = %#v", drift)
	}
}

// 文档里新增、但没有录制用例覆盖的示例必须出现在 drift 的 new 里（rust 的
// app::unrecorded_examples）；已录制的示例不能重复报告。
func TestDriftReportsUnrecordedDocsExamples(t *testing.T) {
	repo, run := fixture(t)
	readme := filepath.Join(repo, "README.md")
	if err := os.WriteFile(readme, []byte("~~~sh\npython3 cli.py hello\n~~~\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(RecordOptions{Repo: repo, Run: run, Timeout: 30, NoTraps: true}); err != nil {
		t.Fatal(err)
	}
	drift, err := Drift(repo, nil, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift.New) != 0 || drift.Drifted {
		t.Fatalf("已录制的示例不应算漂移：%#v", drift)
	}

	f, err := os.OpenFile(readme, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("~~~sh\npython3 cli.py 'two words'\n~~~\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	drift, err = Drift(repo, nil, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !drift.Drifted || len(drift.New) != 1 {
		t.Fatalf("new = %v, drifted = %v", drift.New, drift.Drifted)
	}
	if !strings.Contains(drift.New[0], "'two words'") {
		t.Fatalf("new = %q，参数应被 shell 引用", drift.New[0])
	}
	report, err := os.ReadFile(drift.Report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(report), "New examples") || !strings.Contains(string(report), "two words") {
		t.Fatalf("报告没有列出新增示例：\n%s", report)
	}
}

func TestReplayDetectsChangedOriginal(t *testing.T) {
	repo, run := fixture(t)
	if _, err := Record(RecordOptions{Repo: repo, Run: run, Timeout: 30, NoTraps: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte("print('changed')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	replayed, err := Replay(ReplayOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Failed == 0 {
		t.Fatal("原程序变化后应回放失败")
	}
	drift, err := Drift(repo, nil, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !drift.OriginalChanged {
		t.Fatalf("drift = %#v", drift)
	}
}

func TestInputsAndNormalize(t *testing.T) {
	repo, run := fixture(t)
	inputs := filepath.Join(repo, "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"name":"arg","args":["world"]}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	recorded, err := Record(RecordOptions{Repo: repo, Run: run, Inputs: inputs, Timeout: 30, NoTraps: true})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Cases != 1 {
		t.Fatalf("cases = %d", recorded.Cases)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if cases[0].Name != "arg" || cases[0].Expect.Stdout != "hello world\n" {
		t.Fatalf("case = %#v", cases[0])
	}
}

func httpFixture(t *testing.T) (string, []string, string) {
	t.Helper()
	py := python(t)
	repo := t.TempDir()
	server := `import os
from http.server import BaseHTTPRequestHandler, HTTPServer
class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self):
        body = b'ok' if self.path == '/health' else b'hello'
        self.send_response(200)
        self.end_headers()
        self.wfile.write(body)
    def do_POST(self):
        n = int(self.headers.get('Content-Length', '0'))
        body = self.rfile.read(n)
        self.send_response(201)
        self.end_headers()
        self.wfile.write(body.upper())
class Server(HTTPServer):
    def server_bind(self):
        import socketserver
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = host
        self.server_port = port
Server(('127.0.0.1', int(os.environ['PORT'])), H).serve_forever()
`
	if err := os.WriteFile(filepath.Join(repo, "server.py"), []byte(server), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(repo, "inputs.jsonl")
	body := `{"name":"root","method":"GET","path":"/"}
{"name":"health","method":"GET","path":"/health"}
{"name":"echo","method":"POST","path":"/echo","body":"hi"}
`
	if err := os.WriteFile(inputs, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo, []string{py, "server.py"}, inputs
}

func TestHTTPRecordReplay(t *testing.T) {
	repo, run, inputs := httpFixture(t)
	recorded, err := Record(RecordOptions{
		Repo: repo, Run: run, Inputs: inputs, HTTP: true, ReadyRequest: "GET /health", Timeout: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Cases != 3 {
		t.Fatalf("cases = %d", recorded.Cases)
	}
	config, err := LoadConfig(repo)
	if err != nil || config.HTTP == nil {
		t.Fatalf("config = %#v, %v", config, err)
	}
	replayed, err := Replay(ReplayOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Failed != 0 || replayed.Passed != 3 {
		t.Fatalf("replay = %#v", replayed)
	}
	built, err := Replay(ReplayOptions{Repo: repo, Build: run})
	if err != nil {
		t.Fatal(err)
	}
	if built.Failed != 0 {
		t.Fatalf("build replay = %#v", built)
	}
	front, err := FrontDoor(FrontDoorOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if front.Replay == nil || front.Replay.Failed != 0 || front.Replay.Passed != 3 {
		t.Fatalf("HTTP 前门 = %#v", front.Replay)
	}
}

func TestHTTPShadow(t *testing.T) {
	repo, run, inputs := httpFixture(t)
	if _, err := Record(RecordOptions{
		Repo: repo, Run: run, Inputs: inputs, HTTP: true, ReadyRequest: "GET /health", Timeout: 30,
	}); err != nil {
		t.Fatal(err)
	}
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var result ShadowResult
	var shadowErr error
	go func() {
		result, shadowErr = Shadow(ShadowOptions{
			Repo: repo, Build: run, Listen: port, Requests: 3, Timeout: 10,
		})
		close(done)
	}()
	// Shadow 在启动原程序/构建之前就 bind 了端口，所以连接会先排进 backlog；
	// 客户端必须带超时，否则 Serve 开始前的那次连接会挂住整个包。
	client := &http.Client{Timeout: 2 * time.Second}
	published := false
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			// Shadow 提前结束：把启动失败的真实原因（含子进程 stderr）带出来。
			if shadowErr != nil {
				t.Fatalf("shadow：%v", shadowErr)
			}
			t.Fatalf("shadow 在收到请求前就结束了：%#v", result)
		default:
		}
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			published = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !published {
		t.Fatal("shadow 的监听端口在期限内没有响应")
	}
	client.Timeout = 15 * time.Second
	for _, req := range []struct{ method, path, body string }{
		{"GET", "/health", ""}, {"POST", "/echo", "hi"},
	} {
		httpReq, _ := http.NewRequest(req.method, fmt.Sprintf("http://127.0.0.1:%d%s", port, req.path), strings.NewReader(req.body))
		resp, err := client.Do(httpReq)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("shadow 未结束")
	}
	if shadowErr != nil {
		t.Fatal(shadowErr)
	}
	if result.Requests != 3 || len(result.Mismatches) != 0 {
		t.Fatalf("shadow = %#v", result)
	}
}

func TestLiftReportsFallbackAndRefusesHTTP(t *testing.T) {
	repo, run := fixture(t)
	if _, err := Record(RecordOptions{Repo: repo, Run: run, Timeout: 30}); err != nil {
		t.Fatal(err)
	}
	front, err := FrontDoor(FrontDoorOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	lift, err := Lift(repo)
	if err != nil {
		t.Fatal(err)
	}
	if lift.Passed != lift.Cases || lift.Fallback == 0 || lift.Pure {
		t.Fatalf("lift = %#v (front=%s)", lift, front.Binary)
	}
	httpRepo, httpRun, inputs := httpFixture(t)
	if _, err := Record(RecordOptions{
		Repo: httpRepo, Run: httpRun, Inputs: inputs, HTTP: true, ReadyRequest: "GET /health", Timeout: 30,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(FrontDoorOptions{Repo: httpRepo}); err != nil {
		t.Fatal(err)
	}
	httpLift, err := Lift(httpRepo)
	if err != nil {
		t.Fatal(err)
	}
	if httpLift.Pure || httpLift.StrictPassed {
		t.Fatalf("HTTP lift = %#v", httpLift)
	}
}

func TestWireScaffold(t *testing.T) {
	repo, run := fixture(t)
	if _, err := Record(RecordOptions{Repo: repo, Run: run, Timeout: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(FrontDoorOptions{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(repo, "unit")
	if err := os.MkdirAll(unit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unit, "unit.go"), []byte("package unit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Wire(WireOptions{Repo: repo, Unit: "unit", Commands: []string{"hello"}, Routes: []string{"GET /health"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Replay == nil || res.Replay.Failed != 0 {
		t.Fatalf("wire replay = %#v", res.Replay)
	}
	wired, err := os.ReadFile(res.Wired)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wired), `case "hello"`) {
		t.Fatalf("wired = %s", wired)
	}
	cfg, err := os.ReadFile(filepath.Join(repo, "go", "app", "wiring.json"))
	if err != nil || !strings.Contains(string(cfg), "GET /health") {
		t.Fatalf("wiring = %s, %v", cfg, err)
	}
}

func TestWireAndLiftBecomePure(t *testing.T) {
	repo := t.TempDir()
	run := []string{python(t), "cli.py"}
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte("print('hello')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(repo, "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"name":"hello","args":["hello"]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(RecordOptions{Repo: repo, Run: run, Inputs: inputs, NoTraps: true, Timeout: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(FrontDoorOptions{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	if _, err := Wire(WireOptions{Repo: repo, Unit: repo, Commands: []string{"hello"}, SkipGate: true}); err != nil {
		t.Fatal(err)
	}
	impl := `package main

import (
	"fmt"
	"io"
	"net/http"
)

func handleWired(command string, args []string, stdin io.Reader, stdout, stderr io.Writer) (bool, int) {
	if command == "hello" {
		fmt.Fprintln(stdout, "hello")
		return true, 0
	}
	return false, 0
}

func handleWiredHTTP(w http.ResponseWriter, r *http.Request) bool { return false }
`
	if err := os.WriteFile(filepath.Join(repo, "go", "app", "wired_impl.go"), []byte(impl), 0o644); err != nil {
		t.Fatal(err)
	}
	built, err := Wire(WireOptions{Repo: repo, Unit: repo, Commands: []string{"hello"}, SkipGate: true})
	if err != nil {
		t.Fatal(err)
	}
	if built.Replay == nil || built.Replay.Failed != 0 {
		t.Fatalf("wired replay = %#v", built.Replay)
	}
	lift, err := Lift(repo)
	if err != nil {
		t.Fatal(err)
	}
	if lift.Pure || lift.Lifted || len(lift.Blockers) == 0 {
		t.Fatalf("有 scaffold 时 lift 应拒绝：%#v", lift)
	}
}
