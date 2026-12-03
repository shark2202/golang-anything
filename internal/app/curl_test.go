package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 文档里的 curl 要按 rust-anything 的规则解析：本机 http(s)、方法/头/正文/表单，
// 外部主机、shell 操作符和不认识的选项都拒绝。
func TestParseCurlLine(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "payload.txt"), []byte("from-file"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		line    string
		ok      bool
		method  string
		path    string
		body    string
		headers map[string]string
	}{
		{line: "curl http://localhost:3000/health", ok: true, method: "GET", path: "/health"},
		{line: "curl localhost:3000", ok: true, method: "GET", path: "/"},
		{line: `curl -X PUT -H 'Content-Type: application/json' -d '{"a":1}' http://127.0.0.1:8080/users?x=1`,
			ok: true, method: "PUT", path: "/users?x=1", body: `{"a":1}`,
			headers: map[string]string{"Content-Type": "application/json"}},
		{line: `curl --json '{"x":1}' http://localhost:3000/api`, ok: true, method: "POST",
			path: "/api", body: `{"x":1}`,
			headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}},
		{line: "curl -d @payload.txt http://localhost:3000/submit", ok: true, method: "POST",
			path: "/submit", body: "from-file",
			headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}},
		{line: "curl --data-raw @literal http://localhost:3000/raw", ok: true, method: "POST",
			path: "/raw", body: "@literal"},
		{line: "curl -sSL http://localhost:3000/a", ok: true, method: "GET", path: "/a"},
		{line: "curl https://example.com/nope", ok: false},
		{line: "curl http://localhost:3000/a | jq .", ok: false},
		{line: "curl --unknown-option http://localhost:3000/a", ok: false},
	}
	for _, c := range cases {
		req, ok := parseCurlLine(c.line, repo, repo)
		if ok != c.ok {
			t.Fatalf("%q: ok = %v, want %v", c.line, ok, c.ok)
		}
		if !c.ok {
			continue
		}
		if req.Method != c.method || req.Path != c.path || req.Body != c.body {
			t.Fatalf("%q: %+v", c.line, req)
		}
		for k, v := range c.headers {
			if req.Headers[k] != v {
				t.Fatalf("%q: header %s = %q, want %q", c.line, k, req.Headers[k], v)
			}
		}
	}
}

func TestParseCurlMultipart(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	req, ok := parseCurlLine(`curl -F 'note=@note.txt;type=text/plain' http://localhost:3000/upload`, repo, repo)
	if !ok {
		t.Fatal("multipart curl 应能解析")
	}
	if req.Method != "POST" || req.Path != "/upload" {
		t.Fatalf("req = %+v", req)
	}
	if !strings.Contains(req.Headers["Content-Type"], "multipart/form-data; boundary=") {
		t.Fatalf("Content-Type = %q", req.Headers["Content-Type"])
	}
	if !strings.Contains(req.Body, `filename="note.txt"`) || !strings.Contains(req.Body, "hello") {
		t.Fatalf("body = %q", req.Body)
	}
}

// 文档扫描只收本机 curl；读不懂的 curl 行单独报告，外部 URL 不访问。
func TestHarvestCurlExamples(t *testing.T) {
	repo := t.TempDir()
	readme := "~~~sh\ncurl http://localhost:3000/health\ncurl -X POST -d hi http://localhost:3000/echo\ncurl https://example.com/x\n~~~\n"
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte(readme), 0o644); err != nil {
		t.Fatal(err)
	}
	examples, skipped, err := harvestCurlExamples(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(examples) != 2 {
		t.Fatalf("examples = %+v", examples)
	}
	if len(skipped) != 1 || !strings.Contains(skipped[0], "example.com") {
		t.Fatalf("skipped = %v", skipped)
	}
}

// --no-docs 对 HTTP 也要生效：README 里的 curl 不再变成用例。
func TestHTTPNoDocsSkipsCurl(t *testing.T) {
	repo, run, _ := httpFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "README.md"),
		[]byte("~~~sh\ncurl http://localhost:3000/health\n~~~\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	recorded, err := Record(RecordOptions{
		Repo: repo, Run: run, HTTP: true, ReadyRequest: "GET /health", Timeout: 30, NoDocs: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Examples != 0 || len(recorded.SkippedExamples) != 0 {
		t.Fatalf("--no-docs 仍扫描了文档：%+v", recorded)
	}
}

// HTTP 录制要把文档里的 curl 变成用例；drift 要把新增、未录制的 curl 报成 new。
func TestHTTPDocsExamplesAndDrift(t *testing.T) {
	repo, run, _ := httpFixture(t)
	readme := filepath.Join(repo, "README.md")
	if err := os.WriteFile(readme, []byte("~~~sh\ncurl http://localhost:3000/health\n~~~\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	recorded, err := Record(RecordOptions{
		Repo: repo, Run: run, HTTP: true, ReadyRequest: "GET /health", Timeout: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Examples != 1 {
		t.Fatalf("Examples = %d, want 1 (%+v)", recorded.Examples, recorded)
	}
	cases, err := readHTTPCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range cases {
		if c.Request.Method == "GET" && c.Request.Path == "/health" {
			found = true
		}
	}
	if !found {
		t.Fatalf("文档示例没有变成用例：%+v", cases)
	}
	drift, err := Drift(repo, nil, 5)
	if err != nil {
		t.Fatal(err)
	}
	if drift.Drifted || len(drift.New) != 0 {
		t.Fatalf("已录制的示例不应漂移：%+v", drift)
	}

	f, err := os.OpenFile(readme, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("~~~sh\ncurl -X POST -d hi http://localhost:3000/echo\n~~~\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	drift, err = Drift(repo, nil, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !drift.Drifted || len(drift.New) != 1 || drift.New[0] != "POST /echo" {
		t.Fatalf("new = %v, drifted = %v", drift.New, drift.Drifted)
	}
}
