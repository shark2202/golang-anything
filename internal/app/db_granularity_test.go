package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// In HTTP mode the database is reset once when the server starts and dumped
// after every request, so each case sees the state the earlier cases left.
func TestHTTPDatabaseResetRunsAtServerStartDumpPerCase(t *testing.T) {
	py := python(t)
	repo := t.TempDir()
	server := `import os
from http.server import BaseHTTPRequestHandler, HTTPServer
class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self):
        with open("db.txt", "a") as f:
            f.write(self.path + "\n")
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"ok")
class Server(HTTPServer):
    def server_bind(self):
        import socketserver
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = host
        self.server_port = port
Server(('127.0.0.1', int(os.environ['PORT'])), H).serve_forever()
`
	writeTestFile(t, repo, "server.py", server)
	writeTestFile(t, repo, "reset.py", `with open("db.txt", "w") as f:
    f.write("start\n")
`)
	writeTestFile(t, repo, "dump.py", `import sys
sys.stdout.write(open("db.txt").read())
`)
	inputs := filepath.Join(repo, "inputs.jsonl")
	writeTestFile(t, filepath.Dir(inputs), "inputs.jsonl",
		`{"name":"first","method":"GET","path":"/one"}`+"\n"+
			`{"name":"second","method":"GET","path":"/two"}`+"\n")

	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{py, "server.py"}, Inputs: inputs, HTTP: true,
		Timeout: 10, NoFresh: true, DBReset: py + " reset.py", DBDump: py + " dump.py",
	}); err != nil {
		t.Fatal(err)
	}
	cases, err := readHTTPCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 {
		t.Fatalf("cases = %d", len(cases))
	}
	if cases[0].Effects != "db\nstart\n/one\n" {
		t.Fatalf("first effects = %q (reset must run once at server start)", cases[0].Effects)
	}
	if cases[1].Effects != "db\nstart\n/one\n/two\n" {
		t.Fatalf("second effects = %q (state from the first case must remain)", cases[1].Effects)
	}
}

// In CLI mode every case gets a fresh sink, so the database is reset before
// each case and the dump only sees that case's writes.
func TestCLIDatabaseResetRunsPerCase(t *testing.T) {
	py := python(t)
	repo := t.TempDir()
	writeTestFile(t, repo, "app.py", `import sys
name = sys.argv[1] if len(sys.argv) > 1 else "none"
with open("db.txt", "a") as f:
    f.write(name + "\n")
print("done", name)
`)
	writeTestFile(t, repo, "reset.py", `with open("db.txt", "w") as f:
    f.write("start\n")
`)
	writeTestFile(t, repo, "dump.py", `import sys
sys.stdout.write(open("db.txt").read())
`)
	inputs := filepath.Join(repo, "inputs.jsonl")
	writeTestFile(t, filepath.Dir(inputs), "inputs.jsonl",
		`{"name":"one","args":["one"]}`+"\n"+
			`{"name":"two","args":["two"]}`+"\n")

	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{py, "app.py"}, Inputs: inputs, Timeout: 10,
		NoTraps: true, NoDocs: true, DBReset: py + " reset.py", DBDump: py + " dump.py",
	}); err != nil {
		t.Fatal(err)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 {
		t.Fatalf("cases = %d", len(cases))
	}
	effects := map[string]string{}
	for _, c := range cases {
		effects[c.Name] = c.Expect.Effects
	}
	for name, want := range map[string]string{
		"one": "db\nstart\none\n",
		"two": "db\nstart\ntwo\n",
	} {
		if effects[name] != want {
			t.Fatalf("%s effects = %q want %q (reset must run before each case)", name, effects[name], want)
		}
	}
}

func writeTestFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDumpTextNormalizesWindowsLineEndings(t *testing.T) {
	if got := dumpText("1 dave\r\n2 erin\r\n"); got != "1 dave\n2 erin\n" {
		t.Fatalf("dumpText = %q", got)
	}
	if got := dumpText("a\rb\r\n"); got != "a\rb\n" {
		t.Fatalf("lone carriage return is data: %q", got)
	}
	if strings.Contains(dumpText("x\r\n"), "\r") {
		t.Fatal("CRLF survived")
	}
	if got := dumpText("ok\xff\n"); got != "ok�\n" {
		t.Fatalf("invalid dump bytes = %q", got)
	}
}
