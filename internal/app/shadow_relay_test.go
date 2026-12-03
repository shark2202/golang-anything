package app

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The client must receive the original's bytes unchanged, including headers the
// comparison skips (date, server, etag), and both the original and the build
// must see the Host the client sent.
func TestShadowRelaysRawResponseAndClientHost(t *testing.T) {
	py := python(t)
	repo := t.TempDir()
	build := `import os
from http.server import BaseHTTPRequestHandler, HTTPServer
class H(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass
    def do_GET(self):
        with open("host.txt", "w") as f:
            f.write(self.headers.get("Host", ""))
        body = b'ok'
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
class Server(HTTPServer):
    def server_bind(self):
        import socketserver
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = host
        self.server_port = port
Server(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`
	writeTestFile(t, repo, "build.py", build)
	if err := SaveConfig(repo, &Config{
		Schema: Schema, Name: "server", Run: []string{py, "build.py"},
		TimeoutSecs: 10, HTTP: &HTTPConfig{},
	}); err != nil {
		t.Fatal(err)
	}

	original, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	const originalResponse = "HTTP/1.1 201 Created\r\nDate: Mon, 01 Jan 2024 00:00:00 GMT\r\nServer: original/1.0\r\nETag: \"abc\"\r\nContent-Length: 2\r\n\r\nok"
	hostSeen := make(chan string, 1)
	go func() {
		conn, err := original.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		host := ""
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				break
			}
			if line == "\r\n" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "host:") {
				host = strings.TrimSpace(line[len("host:"):])
			}
		}
		hostSeen <- host
		_, _ = io.WriteString(conn, originalResponse)
	}()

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
			Repo: repo, Build: []string{py, "build.py"}, Listen: listen,
			Upstream: original.Addr().String(), Requests: 1, Timeout: 10,
		})
		finished <- outcome{result, shadowErr}
	}()
	waitForPort(t, listen, 30*time.Second)

	client, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", listen))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(client, "GET /relay HTTP/1.1\r\nHost: client.example\r\nConnection: close\r\n\r\n")
	got, err := io.ReadAll(client)
	client.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != originalResponse {
		t.Fatalf("client got %q\nwant %q", got, originalResponse)
	}

	select {
	case host := <-hostSeen:
		if host != "client.example" {
			t.Fatalf("original saw Host %q, want the client's", host)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the original never saw the request")
	}
	select {
	case got := <-finished:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.result.Requests != 1 {
			t.Fatalf("shadow result = %#v", got.result)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("shadow did not finish")
	}
	raw, err := os.ReadFile(filepath.Join(repo, "host.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "client.example" {
		t.Fatalf("build saw Host %q, want the client's", raw)
	}
}

// relayRawRequest sends request through a shadow whose original and build both
// read until EOF, and returns the bytes each of them saw.
func relayRawRequest(t *testing.T, request string) ([]byte, []byte) {
	t.Helper()
	py := python(t)
	repo := t.TempDir()
	build := `import os, socket
s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", int(os.environ["PORT"])))
s.listen()
response = b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"
while True:
    c, _ = s.accept()
    chunks = []
    while True:
        piece = c.recv(65536)
        if not piece:
            break
        chunks.append(piece)
    data = b"".join(chunks)
    if not data:
        c.close()
        continue
    with open("build_request.bin", "wb") as f:
        f.write(data)
    c.sendall(response)
    c.close()
`
	writeTestFile(t, repo, "build.py", build)
	if err := SaveConfig(repo, &Config{
		Schema: Schema, Name: "server", Run: []string{py, "build.py"},
		TimeoutSecs: 10, HTTP: &HTTPConfig{},
	}); err != nil {
		t.Fatal(err)
	}

	original, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	const originalResponse = "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"
	originalSeen := make(chan []byte, 1)
	go func() {
		conn, err := original.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		raw, _ := io.ReadAll(conn)
		originalSeen <- raw
		_, _ = io.WriteString(conn, originalResponse)
	}()

	listen, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		_, shadowErr := Shadow(ShadowOptions{
			Repo: repo, Build: []string{py, "build.py"}, Listen: listen,
			Upstream: original.Addr().String(), Requests: 1, Timeout: 10,
		})
		finished <- shadowErr
	}()
	waitForPort(t, listen, 30*time.Second)

	client, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", listen))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(client, request)
	got, err := io.ReadAll(client)
	client.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != originalResponse {
		t.Fatalf("client got %q\nwant %q", got, originalResponse)
	}
	var originalRaw []byte
	select {
	case originalRaw = <-originalSeen:
	case <-time.After(10 * time.Second):
		t.Fatal("the original never saw the request")
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	buildRaw, err := os.ReadFile(filepath.Join(repo, "build_request.bin"))
	if err != nil {
		t.Fatal(err)
	}
	return originalRaw, buildRaw
}

// The client's request bytes (request line, header case/order, duplicate headers
// and body) reach both the original and the build unchanged.
func TestShadowRelaysRawClientRequestBytes(t *testing.T) {
	request := "POST /raw HTTP/1.1\r\nhost: client.example\r\nX-Mixed-Case: Value\r\nx-order: first\r\nX-Dup: one\r\nX-Dup: two\r\nContent-Length: 4\r\n\r\nbody"
	original, build := relayRawRequest(t, request)
	if string(original) != request {
		t.Fatalf("original saw %q\nwant %q", original, request)
	}
	if string(build) != request {
		t.Fatalf("build saw %q\nwant %q", build, request)
	}
}

// A chunked request keeps its chunk-size lines, chunk extensions and trailers,
// so both servers receive exactly the bytes the client sent.
func TestShadowRelaysRawChunkedClientRequestBytes(t *testing.T) {
	request := "POST /raw HTTP/1.1\r\nhost: client.example\r\nX-Dup: one\r\nX-Dup: two\r\nTransfer-Encoding: chunked\r\n\r\n5;ext=1\r\nhello\r\n6\r\n world\r\n0\r\nX-Trailer: t\r\n\r\n"
	original, build := relayRawRequest(t, request)
	if string(original) != request {
		t.Fatalf("original saw %q\nwant %q", original, request)
	}
	if string(build) != request {
		t.Fatalf("build saw %q\nwant %q", build, request)
	}
}

func readRelayedRequest(t *testing.T, request string) shadowClientRequest {
	t.Helper()
	client, server := net.Pipe()
	done := make(chan struct{})
	go func() {
		_, _ = io.WriteString(client, request)
		_ = client.Close()
		close(done)
	}()
	parsed, err := readShadowRequest(server)
	_ = server.Close()
	<-done
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestShadowReadRequestKeepsRawBytesWhenNotChunked(t *testing.T) {
	request := "POST /raw HTTP/1.1\r\nhost: h\r\nX-Dup: one\r\nX-Dup: two\r\nContent-Length: 5\r\n\r\nhello"
	parsed := readRelayedRequest(t, request)
	if string(parsed.raw) != request {
		t.Fatalf("raw = %q, want %q", parsed.raw, request)
	}
	if got := parsed.request.Headers["x-dup"]; got != "one, two" {
		t.Fatalf("x-dup = %q", got)
	}
	if parsed.request.Body != "hello" {
		t.Fatalf("body = %q", parsed.request.Body)
	}
}

// A chunked body's framing bytes (chunk sizes, extensions and trailers) are
// kept, so the request is forwarded exactly as the client sent it.
func TestShadowReadRequestKeepsRawChunkedBytes(t *testing.T) {
	request := "POST /raw HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n5;ext=1\r\nhello\r\n6\r\n world\r\n0\r\nX-Trailer: t\r\n\r\n"
	parsed := readRelayedRequest(t, request)
	if string(parsed.raw) != request {
		t.Fatalf("chunked raw = %q, want %q", parsed.raw, request)
	}
	if parsed.request.Body != "hello world" {
		t.Fatalf("body = %q", parsed.request.Body)
	}
}

// The raw chunked bytes stop at the trailer's final empty line; bytes read
// ahead for a pipelined request do not leak into the forwarded request.
func TestShadowChunkedRawStopsAtBodyEnd(t *testing.T) {
	request := "POST /raw HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n0\r\n\r\n"
	raw := []byte(request + "GET /next HTTP/1.1\r\nHost: h\r\n\r\n")
	if end := chunkedBodyEnd(raw, strings.Index(request, "\r\n\r\n")+4); end != len(request) {
		t.Fatalf("body end = %d, want %d", end, len(request))
	}
	if end := chunkedBodyEnd([]byte("5\r\nhello"), 0); end != -1 {
		t.Fatalf("truncated body end = %d, want -1", end)
	}
}
