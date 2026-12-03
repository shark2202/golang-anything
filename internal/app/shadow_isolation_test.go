package app

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type countingSMTP struct {
	listener net.Listener
	port     int
	mails    atomic.Int64
}

func startCountingSMTP(t *testing.T) *countingSMTP {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	smtp := &countingSMTP{listener: listener, port: listener.Addr().(*net.TCPAddr).Port}
	t.Cleanup(func() { _ = listener.Close() })
	go smtp.serve()
	return smtp
}

func (c *countingSMTP) serve() {
	for {
		conn, err := c.listener.Accept()
		if err != nil {
			return
		}
		go c.handle(conn)
	}
}

func (c *countingSMTP) handle(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	say := func(line string) bool {
		_, err := io.WriteString(conn, line+"\r\n")
		return err == nil
	}
	if !say("220 test") {
		return
	}
	inData := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		upper := strings.ToUpper(strings.TrimRight(line, "\r\n"))
		if inData {
			if strings.TrimSpace(line) == "." {
				inData = false
				c.mails.Add(1)
				if !say("250 ok") {
					return
				}
			}
			continue
		}
		switch {
		case strings.HasPrefix(upper, "DATA"):
			inData = true
			if !say("354 go on") {
				return
			}
		case strings.HasPrefix(upper, "QUIT"):
			_ = say("221 bye")
			return
		default:
			if !say("250 ok") {
				return
			}
		}
	}
}

const shadowMailServer = `import json, os, smtplib
from email.message import EmailMessage
from http.server import BaseHTTPRequestHandler, HTTPServer

class H(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def reply(self, code, body):
        data = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        self.reply(200, {"ok": True})

    def do_POST(self):
        n = int(self.headers.get("Content-Length", "0"))
        user = json.loads(self.rfile.read(n) or b"{}").get("user", "nobody")
        m = EmailMessage()
        m["From"] = "app@example.test"
        m["To"] = user + "@example.test"
        m["Subject"] = "welcome"
        m.set_content("hi " + user)
        with smtplib.SMTP(os.environ["SMTP_HOST"], int(os.environ["SMTP_PORT"]), local_hostname="localhost", timeout=5) as s:
            s.send_message(m)
        self.reply(201, {"user": user})

class Server(HTTPServer):
    def server_bind(self):
        import socketserver
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = host
        self.server_port = port
Server(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

// The original is live and mails once; the build gets both sinks and no
// database commands, so its mail never reaches the original's SMTP server.
func TestShadowSendsBuildMailToSinkAndLeavesOriginalLive(t *testing.T) {
	py := python(t)
	repo := t.TempDir()
	writeTestFile(t, repo, "server.py", shadowMailServer)
	inputs := filepath.Join(repo, "inputs.jsonl")
	writeTestFile(t, filepath.Dir(inputs), "inputs.jsonl", `{"name":"health","method":"GET","path":"/health"}`+"\n")
	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{py, "server.py"}, Inputs: inputs, HTTP: true,
		ReadyRequest: "GET /health", Timeout: 10, NoFresh: true,
	}); err != nil {
		t.Fatal(err)
	}

	smtp := startCountingSMTP(t)
	originalPort, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	original := exec.Command(py, "server.py")
	original.Dir = repo
	original.Env = append(os.Environ(),
		fmt.Sprintf("PORT=%d", originalPort),
		"SMTP_HOST=127.0.0.1",
		fmt.Sprintf("SMTP_PORT=%d", smtp.port),
	)
	if err := original.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = original.Process.Kill()
		_, _ = original.Process.Wait()
	})
	waitForPort(t, originalPort, 30*time.Second)

	listen, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result ShadowResult
		err    error
	}
	finished := make(chan outcome, 1)
	go func() {
		result, shadowErr := Shadow(ShadowOptions{
			Repo: repo, Build: []string{py, "server.py"}, Listen: listen,
			Upstream: fmt.Sprintf("127.0.0.1:%d", originalPort), Requests: 1, Timeout: 10,
		})
		finished <- outcome{result, shadowErr}
	}()
	waitForPort(t, listen, 30*time.Second)

	response, err := postJSON(fmt.Sprintf("http://127.0.0.1:%d/signup", listen), `{"user":"erin"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(response, "201") || !strings.Contains(response, `"erin"`) {
		t.Fatalf("client did not receive the original answer: %q", response)
	}

	select {
	case got := <-finished:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.result.Requests != 1 || len(got.result.Mismatches) != 0 {
			t.Fatalf("shadow result = %#v", got.result)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("shadow did not finish")
	}
	if mails := smtp.mails.Load(); mails != 1 {
		t.Fatalf("the original's SMTP server saw %d mails; the build must use a sink", mails)
	}
}

func waitForPort(t *testing.T, port int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("port %d never opened", port)
}

func postJSON(url, body string) (string, error) {
	request, err := http.NewRequest("POST", url, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\n%s", response.Status, raw), nil
}
