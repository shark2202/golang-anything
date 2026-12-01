package app

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHTTPSinkRecordsProxiedRequest(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{HTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	proxyURL, err := url.Parse("http://127.0.0.1:" + strconv.Itoa(sinks.http.port))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
	}
	resp, err := client.Get("http://example.invalid/hook?q=1")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	text := sinks.Take(t.TempDir(), t.TempDir())
	if !strings.Contains(text, "http GET http://example.invalid/hook?q=1") {
		t.Fatalf("代理请求没有记录：%q", text)
	}
	if sinks.Count() != 1 {
		t.Fatalf("count = %d", sinks.Count())
	}
}

func TestParseEffectsKindsEnvAndMerge(t *testing.T) {
	config, err := ParseEffects([]string{"http,smtp"}, []string{"WEBHOOK_URL=http-url"}, nil, t.TempDir(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !config.HTTP || !config.SMTP || !config.SMTPParts {
		t.Fatalf("config = %#v", config)
	}
	if config.Env["WEBHOOK_URL"] != "http-url" {
		t.Fatalf("env = %#v", config.Env)
	}
	if _, err := ParseEffects([]string{"carrier-pigeon"}, nil, nil, t.TempDir(), "", ""); err == nil {
		t.Fatal("未知 effect 应报错")
	}
	if _, err := ParseEffects(nil, []string{"HOOK=carrier-pigeon"}, nil, t.TempDir(), "", ""); err == nil {
		t.Fatal("未知 effect-env 种类应报错")
	}
	// --effects 替换 sink 种类，--effect-env 只增补变量。
	saved := &EffectsConfig{HTTP: true, SMTP: true, SMTPParts: true, Env: map[string]string{"OLD": "http-url"}}
	given, err := ParseEffects([]string{"http"}, []string{"NEW=http-url"}, nil, t.TempDir(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	merged := MergeEffects(saved, given)
	if merged.SMTP || !merged.HTTP {
		t.Fatalf("--effects 应替换种类：%#v", merged)
	}
	if merged.Env["OLD"] != "http-url" || merged.Env["NEW"] != "http-url" {
		t.Fatalf("env 应合并：%#v", merged.Env)
	}
}

func TestParseEffectResponseSpecs(t *testing.T) {
	repo := t.TempDir()
	body := filepath.Join(repo, "charge.json")
	if err := os.WriteFile(body, []byte(`{"ok":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rule, err := ParseEffects(nil, nil, []string{"POST /v1/charges=201 @charge.json"}, repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !rule.HTTP || len(rule.HTTPResponses) != 1 {
		t.Fatalf("rule = %#v", rule)
	}
	got := rule.HTTPResponses[0]
	if got.Method != "POST" || got.Path != "/v1/charges" || got.Status != 201 || got.Body != `{"ok":true}` || got.ContentType != "application/json" {
		t.Fatalf("response = %#v", got)
	}
	any, err := ParseEffects(nil, nil, []string{"/hooks/*=500 boom"}, repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if any.HTTPResponses[0].Method != "*" || any.HTTPResponses[0].Status != 500 || any.HTTPResponses[0].Body != "boom" {
		t.Fatalf("response = %#v", any.HTTPResponses[0])
	}
	for _, bad := range []string{"GET /x", "GET x=200", "GET /x=99", "GET /x=200 @missing.json"} {
		if _, err := ParseEffects(nil, nil, []string{bad}, repo, "", ""); err == nil {
			t.Fatalf("%q 应报错", bad)
		}
	}
}

func TestEffectResponseRulesMatchAndResponse(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{
		HTTP: true,
		HTTPResponses: []HTTPResponseRule{
			{Method: "POST", Path: "/v1/charges", Status: 201, ContentType: "application/json", Body: `{"id":"c1"}`},
			{Method: "*", Path: "/hooks/*", Status: 500, Body: "boom"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	for _, item := range []struct {
		method, target string
		want           int
	}{
		{"POST", "/v1/charges", 201},
		{"GET", "/hooks/a/b", 500},
		{"GET", "/other", 200},
	} {
		if rule := sinks.http.match(item.method, item.target); (rule != nil && rule.Status != item.want) || (rule == nil && item.want != 200) {
			t.Fatalf("%s %s => %#v", item.method, item.target, rule)
		}
	}
}

func TestHTTPAndDatabaseEffectsEndToEnd(t *testing.T) {
	repo := t.TempDir()
	app := `import json, os, urllib.request
with open("db.txt", "a") as f:
    f.write("case\n")
url = os.environ["WEBHOOK_URL"] + "/hook"
req = urllib.request.Request(url, data=b"payload", method="POST", headers={"Content-Type": "text/plain"})
with urllib.request.urlopen(req, timeout=5) as r:
    print(r.status, r.read().decode())
print("done")
`
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(app), 0o644); err != nil {
		t.Fatal(err)
	}
	reset := `with open("db.txt", "w") as f:
    f.write("start\n")
`
	if err := os.WriteFile(filepath.Join(repo, "reset.py"), []byte(reset), 0o644); err != nil {
		t.Fatal(err)
	}
	dump := `import sys
sys.stdout.write(open("db.txt").read())
`
	if err := os.WriteFile(filepath.Join(repo, "dump.py"), []byte(dump), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 10, NoTraps: true,
		NoFresh: true, EffectKinds: []string{"http"}, EffectEnv: []string{"WEBHOOK_URL=http-url"},
		EffectResponse: []string{`POST /hook=201 {"accepted":true}`},
		DBReset:        "python3 reset.py", DBDump: "python3 dump.py",
	})
	if err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if config.Effects == nil || !config.Effects.HTTP || config.Effects.DBReset == "" || config.Effects.DBDump == "" {
		t.Fatalf("effects = %#v", config.Effects)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 {
		t.Fatalf("cases = %d", len(cases))
	}
	effects := cases[0].Expect.Effects
	for _, want := range []string{"http POST http://sink/hook", "content-type: text/plain", "payload", "db\nstart\ncase\n"} {
		if !strings.Contains(effects, want) {
			t.Fatalf("effects 缺少 %q：\n%s", want, effects)
		}
	}
	replayed, err := Replay(ReplayOptions{Repo: repo, Timeout: 10})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Failed != 0 {
		t.Fatalf("回放失败：%#v", replayed.Rows)
	}
}

func TestSMTPEffectEndToEnd(t *testing.T) {
	repo := t.TempDir()
	app := `import os, smtplib
from email.message import EmailMessage
msg = EmailMessage()
msg["From"] = "app@example.test"
msg["To"] = "alice@example.test"
msg["Subject"] = "café"
msg.set_content("héllo")
with smtplib.SMTP(os.environ["SMTP_HOST"], int(os.environ["SMTP_PORT"]), local_hostname="localhost", timeout=5) as s:
    s.send_message(msg)
print("sent")
`
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(app), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 10, NoTraps: true,
		NoFresh: true, EffectKinds: []string{"smtp"},
	}); err != nil {
		t.Fatal(err)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	effects := cases[0].Expect.Effects
	for _, want := range []string{"smtp from <app@example.test> to <alice@example.test>", "Subject: café", "part text/plain", "héllo"} {
		if !strings.Contains(effects, want) {
			t.Fatalf("SMTP effects 缺少 %q：\n%s", want, effects)
		}
	}
	replayed, err := Replay(ReplayOptions{Repo: repo, Timeout: 10})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Failed != 0 {
		t.Fatalf("回放失败：%#v", replayed.Rows)
	}
}

func TestFormatEmailMultipartAndAttachment(t *testing.T) {
	raw := "From: =?utf-8?q?Caf=C3=A9?= <app@example.test>\r\n" +
		"To: Alice <alice@example.test>\r\n" +
		"Subject: =?utf-8?q?Welcome_=E2=80=94?=\r\n =?utf-8?b?IEFs?= =?utf-8?b?aWNl?=\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"outer\"\r\n\r\n" +
		"--outer\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nHello=\r\n Caf=C3=A9!\r\n" +
		"--outer\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=\"invoice 1.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\nJVBERi0xLjQ=\r\n" +
		"--outer--\r\n"
	out := FormatEmail(raw)
	for _, want := range []string{
		"From: Café <app@example.test>\n",
		"To: Alice <alice@example.test>\n",
		"Subject: Welcome — Alice\n",
		"part text/plain\nHello Café!\n",
		"attachment invoice 1.pdf (application/pdf, 8 bytes, sha256:",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("FormatEmail 缺少 %q：\n%s", want, out)
		}
	}
	if got := FormatEmail("Subject: plain\n\nbody\n"); got != "Subject: plain\npart text/plain\nbody\n" {
		t.Fatalf("简单邮件 = %q", got)
	}
}

func TestFloatMatching(t *testing.T) {
	if !lineMatches("value 0.30000000000000004", "value 0.3", 1e-9) {
		t.Fatal("浮点容差应匹配")
	}
	if lineMatches("value 0.3", "value 0.31", 1e-9) {
		t.Fatal("超出容差不应匹配")
	}
	if lineMatches("a 1", "b 1", 1e-9) {
		t.Fatal("文本不同不应匹配")
	}
	if !textMatches("x 1.0000001\ny 2\n", "x 1\ny 2\n", 1e-6) {
		t.Fatal("多行容差应匹配")
	}
	want := "b64:" + base64.StdEncoding.EncodeToString(f32le(0.1, 0.2))
	got := "b64:" + base64.StdEncoding.EncodeToString(f32le(float64(float32(0.1))+1e-9, 0.2))
	if !floatFileMatches(want, got, "f32le", 1e-6) {
		t.Fatal("float 文件应在容差内匹配")
	}
	bad := "b64:" + base64.StdEncoding.EncodeToString(f32le(0.5, 0.2))
	if floatFileMatches(want, bad, "f32le", 1e-6) {
		t.Fatal("float 文件不应匹配")
	}
}

func f32le(values ...float64) []byte {
	out := make([]byte, 0, 4*len(values))
	for _, value := range values {
		bits := math.Float32bits(float32(value))
		out = append(out, byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24))
	}
	return out
}

func TestWithRepoScriptsPointsAtRepository(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "reset.py"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	got := withRepoScripts("python3 reset.py > snapshot.sql && echo 'reset.py'", repo)
	if !strings.Contains(got, filepath.Join(repo, "reset.py")) {
		t.Fatalf("脚本没有指向仓库：%s", got)
	}
	if strings.Contains(got, filepath.Join(repo, "snapshot.sql")) {
		t.Fatalf("重定向目标被改写：%s", got)
	}
}

func TestGlobMatchAndRequestPath(t *testing.T) {
	cases := []struct {
		pattern, text string
		want          bool
	}{
		{"/hooks/*", "/hooks/a/b", true},
		{"/hooks/*", "/other", false},
		{"/a*b", "/axxb", true},
		{"/a*b", "/axx", false},
		{"/x?", "/x?", true},
	}
	for _, c := range cases {
		if got := globMatch(c.pattern, c.text); got != c.want {
			t.Fatalf("globMatch(%q,%q) = %v", c.pattern, c.text, got)
		}
	}
	if got := requestPath("http://example.test/a/b?x=1"); got != "/a/b?x=1" {
		t.Fatalf("requestPath = %q", got)
	}
	if got := requestPath("?x=1"); got != "/?x=1" {
		t.Fatalf("requestPath = %q", got)
	}
}

func sendRawHTTP(t *testing.T, port int, request string) string {
	t.Helper()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(conn)
	return string(raw)
}

func TestHTTPResponseRulesSuppressBodyAndTypeLikeRust(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{
		HTTP: true,
		HTTPResponses: []HTTPResponseRule{
			{Method: "GET", Path: "/only", Status: 500},
			{Method: "GET", Path: "/nocontent", Status: 204, ContentType: "text/plain", Body: "ignored"},
			{Method: "GET", Path: "/reset", Status: 205, ContentType: "text/plain", Body: "reset"},
			{Method: "GET", Path: "/stale", Status: 304, ContentType: "text/plain", Body: "stale"},
			{Method: "HEAD", Path: "/head", Status: 200, ContentType: "text/plain", Body: "sample"},
			{Method: "GET", Path: "/notfound", Status: 404, ContentType: "text/plain", Body: "missing"},
			{Method: "GET", Path: "/json", Status: 201, ContentType: "application/json", Body: `{"ok":true}`},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	port := sinks.http.port

	// A status-only rule has no Content-Type, unlike the 200 {} fallback.
	only := sendRawHTTP(t, port, "GET /only HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(only, "HTTP/1.1 500 Internal Server Error\r\n") || strings.Contains(only, "Content-Type") || !strings.Contains(only, "Content-Length: 0\r\n") {
		t.Fatalf("status-only rule = %q", only)
	}
	for _, item := range []struct {
		path, status string
	}{
		{"/nocontent", "HTTP/1.1 204 No Content\r\n"},
		{"/reset", "HTTP/1.1 205 Status\r\n"},
		{"/stale", "HTTP/1.1 304 Not Modified\r\n"},
	} {
		raw := sendRawHTTP(t, port, "GET "+item.path+" HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
		if !strings.HasPrefix(raw, item.status) || strings.Contains(raw, "Content-Type") || strings.Contains(raw, "Content-Length") || !strings.HasSuffix(raw, "\r\n\r\n") {
			t.Fatalf("%s = %q", item.path, raw)
		}
	}

	// HEAD: a matched rule suppresses Content-Type as well as the body.
	head := sendRawHTTP(t, port, "HEAD /head HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(head, "HTTP/1.1 200 OK\r\n") || strings.Contains(head, "Content-Type") || strings.Contains(head, "Content-Length") || !strings.HasSuffix(head, "\r\n\r\n") {
		t.Fatalf("matched HEAD = %q", head)
	}
	// The unmatched fallback keeps Content-Type but no Content-Length for HEAD.
	headFallback := sendRawHTTP(t, port, "HEAD /nothing HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.Contains(headFallback, "Content-Type: application/json\r\n") || strings.Contains(headFallback, "Content-Length") {
		t.Fatalf("fallback HEAD = %q", headFallback)
	}

	notFound := sendRawHTTP(t, port, "GET /notfound HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.HasSuffix(notFound, "missing") || !strings.Contains(notFound, "Content-Type: text/plain\r\n") || !strings.Contains(notFound, "Content-Length: 7\r\n") {
		t.Fatalf("typed body = %q", notFound)
	}
	json := sendRawHTTP(t, port, "GET /json HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(json, "HTTP/1.1 201 Created\r\n") || !strings.Contains(json, "Content-Type: application/json\r\n") || !strings.HasSuffix(json, `{"ok":true}`) {
		t.Fatalf("json rule = %q", json)
	}
	fallback := sendRawHTTP(t, port, "GET /nothing HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.Contains(fallback, "Content-Type: application/json\r\n") || !strings.HasSuffix(fallback, "{}") {
		t.Fatalf("fallback = %q", fallback)
	}
}

func TestHTTPConnectIsRecordedAndRefused(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{HTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	raw := sendRawHTTP(t, sinks.http.port, "CONNECT example.test:443 HTTP/1.1\r\nHost: example.test:443\r\n\r\n")
	if !strings.HasPrefix(raw, "HTTP/1.1 502 Bad Gateway\r\n") || !strings.Contains(raw, "Content-Length: 0\r\n") {
		t.Fatalf("CONNECT response = %q", raw)
	}
	text := sinks.Take(t.TempDir(), t.TempDir())
	if text != "https CONNECT example.test:443\n" {
		t.Fatalf("CONNECT effects = %q", text)
	}
}

func TestHTTPEffectBodyEncodingIsStable(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{HTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	raw := sendRawHTTP(t, sinks.http.port,
		"POST /binary HTTP/1.1\r\nHost: x\r\nContent-Type: application/x-exotic; charset=x-weird\r\nContent-Length: 3\r\n\r\n"+"\xff\x00\xfe")
	if !strings.HasPrefix(raw, "HTTP/1.1 200 OK\r\n") {
		t.Fatalf("response = %q", raw)
	}
	text := sinks.Take(t.TempDir(), t.TempDir())
	want := "http POST http://x/binary\ncontent-type: application/x-exotic; charset=x-weird\n\n(3 bytes)\n"
	if text != want {
		t.Fatalf("effects = %q want %q", text, want)
	}
}

func TestSinksForShadowIsolatesBothSinksAndDropsDatabase(t *testing.T) {
	saved := &EffectsConfig{
		HTTP: true, SMTP: true, SMTPParts: false,
		Env:           map[string]string{"HOOK": "http-url"},
		HTTPResponses: []HTTPResponseRule{{Method: "GET", Path: "/x", Status: 404}},
		DBReset:       "reset",
		DBDump:        "dump",
	}
	got := SinksForShadow(saved)
	if !got.HTTP || !got.SMTP || got.SMTPParts {
		t.Fatalf("shadow sinks = %#v", got)
	}
	if got.Env["HOOK"] != "http-url" || len(got.HTTPResponses) != 1 {
		t.Fatalf("saved settings were lost: %#v", got)
	}
	if got.DBReset != "" || got.DBDump != "" {
		t.Fatalf("database commands reached the build: %#v", got)
	}
	if saved.DBReset != "reset" || saved.DBDump != "dump" {
		t.Fatalf("SinksForShadow mutated the saved config: %#v", saved)
	}
	fresh := SinksForShadow(nil)
	if !fresh.HTTP || !fresh.SMTP || !fresh.SMTPParts {
		t.Fatalf("default shadow sinks = %#v", fresh)
	}
}

func TestCompareHTTPComparesBodyBytes(t *testing.T) {
	binary := base64.StdEncoding.EncodeToString([]byte{0xff})
	if diff := compareHTTP(HTTPExpect{Status: 200}, HTTPExpect{Status: 200, BodyBase64: binary}); len(diff) == 0 {
		t.Fatal("an empty text body matched a binary body")
	}
	same := base64.StdEncoding.EncodeToString([]byte("hi"))
	if diff := compareHTTP(HTTPExpect{Status: 200, Body: "hi"}, HTTPExpect{Status: 200, BodyBase64: same}); len(diff) != 0 {
		t.Fatalf("same bytes differed: %v", diff)
	}
	if diff := compareHTTP(HTTPExpect{Status: 200, BodyBase64: binary}, HTTPExpect{Status: 200, BodyBase64: same}); len(diff) == 0 {
		t.Fatal("different binary bodies matched")
	}
}

func TestHTTPSClientCONNECTGoesThroughSinkEnv(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{HTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	proxyURL, err := url.Parse("http://127.0.0.1:" + strconv.Itoa(sinks.http.port))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
	}
	if response, err := client.Get("https://example.invalid/secure"); err == nil {
		response.Body.Close()
		t.Fatal("the sink must refuse the CONNECT tunnel")
	}
	text := sinks.Take(t.TempDir(), t.TempDir())
	if text != "https CONNECT example.invalid:443\n" {
		t.Fatalf("CONNECT effects = %q", text)
	}
}

// Rust 的程序读 RUST_ANYTHING_*，Go 的程序读 GOLANG_ANYTHING_*；sink 同时给两套名字，
// 代理变量也同时给大写和小写。
func TestSinkEnvUsesBothProjectPrefixes(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{HTTP: true, SMTP: true, SMTPParts: true})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	env := map[string]string{}
	for _, pair := range sinks.Env() {
		key, value, ok := strings.Cut(pair, "=")
		if !ok {
			t.Fatalf("env entry %q", pair)
		}
		env[key] = value
	}
	httpURL := env["GOLANG_ANYTHING_HTTP_SINK"]
	if httpURL == "" || env["RUST_ANYTHING_HTTP_SINK"] != httpURL {
		t.Fatalf("HTTP sink env = %#v", env)
	}
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		if env[key] != httpURL {
			t.Fatalf("%s = %q, want %q", key, env[key], httpURL)
		}
	}
	if env["NO_PROXY"] != "127.0.0.1,localhost" || env["no_proxy"] != "127.0.0.1,localhost" {
		t.Fatalf("NO_PROXY = %q / %q", env["NO_PROXY"], env["no_proxy"])
	}
	smtpURL := env["GOLANG_ANYTHING_SMTP_SINK"]
	if smtpURL == "" || env["RUST_ANYTHING_SMTP_SINK"] != smtpURL {
		t.Fatalf("SMTP sink env = %#v", env)
	}
	if env["SMTP_HOST"] != "127.0.0.1" || env["SMTP_PORT"] == "" {
		t.Fatalf("SMTP env = %#v", env)
	}
}

// Rust 的 --effect-env 用 split_once('=')，空变量名也算合法；Go 以前拒绝它。
func TestParseEffectEnvAcceptsEmptyVariableName(t *testing.T) {
	config, err := ParseEffects(nil, []string{"=http-url"}, nil, t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("空变量名应被接受：%v", err)
	}
	if !config.HTTP || config.Env[""] != "http-url" {
		t.Fatalf("config = %#v", config)
	}
	if _, err := ParseEffects(nil, []string{"NOEQUAL"}, nil, t.TempDir(), "", ""); err == nil {
		t.Fatal("缺少 = 的 --effect-env 应报错")
	}
}

// Rust 的 BufReader::read_line 遇到非法 UTF-8 会失败并关闭 SMTP 会话；
// Go 也必须中止会话，不能把坏字节当成邮件正文记录。
func TestSMTPInvalidUTF8AbortsExchange(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{SMTP: true, SMTPParts: true})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	port := (*sinks.smtp).Addr().(*net.TCPAddr).Port
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	reader := bufio.NewReader(conn)
	readReply := func() string {
		t.Helper()
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("reading SMTP reply: %v", err)
		}
		return line
	}
	if got := readReply(); !strings.HasPrefix(got, "220 ") {
		t.Fatalf("greeting = %q", got)
	}
	_, _ = io.WriteString(conn, "MAIL FROM:<a@x.test>\r\nRCPT TO:<b@y.test>\r\nDATA\r\n")
	for _, want := range []string{"250 OK", "250 OK", "354 "} {
		if got := readReply(); !strings.HasPrefix(got, want) {
			t.Fatalf("reply = %q, want prefix %q", got, want)
		}
	}
	if _, err := conn.Write([]byte("Subject: x\r\n\r\nbad \xff\r\n.\r\n")); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(reader)
	if strings.Contains(string(rest), "250 OK queued") {
		t.Fatalf("the exchange was acknowledged after invalid UTF-8: %q", rest)
	}
	// 给 handler 一点时间退出；它不得记录任何邮件。
	deadline := time.Now().Add(2 * time.Second)
	for sinks.Count() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := sinks.Count(); got != 0 {
		t.Fatalf("invalid UTF-8 recorded %d SMTP events", got)
	}
	if text := sinks.Take(t.TempDir(), t.TempDir()); strings.Contains(text, "smtp from") {
		t.Fatalf("invalid UTF-8 became an effect: %q", text)
	}
}

// DB 失败信息用 Rust 的英文文本（exit status / signal），不用中文。
func TestDatabaseFailureMessagesMatchRust(t *testing.T) {
	dir := t.TempDir()
	reset := &EventSink{config: &EffectsConfig{DBReset: "printf oops >&2; exit 3"}}
	err := reset.Reset(dir, dir)
	if err == nil {
		t.Fatal("failing --db-reset should return an error")
	}
	want := "--db-reset `printf oops >&2; exit 3` failed (exit status: 3): oops"
	if err.Error() != want {
		t.Fatalf("reset error = %q, want %q", err.Error(), want)
	}
	dump := &EventSink{config: &EffectsConfig{DBDump: "printf oops >&2; exit 3"}}
	if got, wantDump := dump.Take(dir, dir), "db\n(db dump failed: exit status: 3)\n"; got != wantDump {
		t.Fatalf("dump text = %q, want %q", got, wantDump)
	}
	if runtime.GOOS != "windows" {
		signal := &EventSink{config: &EffectsConfig{DBReset: "kill -TERM $$"}}
		err := signal.Reset(dir, dir)
		if err == nil || !strings.Contains(err.Error(), "failed (signal: 15 (SIGTERM)):") {
			t.Fatalf("signal error = %v", err)
		}
	}
}

// Rust wraps a failed shell launch as `running \`sh -c ...\`: <os error>`; Go's
// raw `chdir ...` text would not match.
func TestDatabaseShellStartErrorMatchesRust(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Rust and Go format Windows launch errors differently")
	}
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	reset := &EventSink{config: &EffectsConfig{DBReset: "true"}}
	err := reset.Reset(missing, dir)
	want := "running `sh -c true`: No such file or directory (os error 2)"
	if err == nil || err.Error() != want {
		t.Fatalf("reset error = %v, want %q", err, want)
	}
	dump := &EventSink{config: &EffectsConfig{DBDump: "true"}}
	wantDump := "db\n(db dump failed: " + want + ")\n"
	if got := dump.Take(missing, dir); got != wantDump {
		t.Fatalf("dump text = %q, want %q", got, wantDump)
	}
}

// The command limit follows Rust's RUST_ANYTHING_COMMAND_TIMEOUT; invalid
// values fall back to 60 seconds instead of panicking.
func TestEffectCommandLimitMatchesRust(t *testing.T) {
	cases := []struct {
		raw  string
		want time.Duration
	}{
		{"2.5", 2500 * time.Millisecond},
		{"1e10", time.Duration(math.MaxInt64)},
		{"1e19", time.Duration(math.MaxInt64)},
		{"", 60 * time.Second},
		{"abc", 60 * time.Second},
		{"0", 60 * time.Second},
		{"-1", 60 * time.Second},
		{"NaN", 60 * time.Second},
		{"Inf", 60 * time.Second},
		{"1e20", 60 * time.Second},
	}
	for _, c := range cases {
		t.Setenv("RUST_ANYTHING_COMMAND_TIMEOUT", c.raw)
		if got := effectCommandLimit(); got != c.want {
			t.Errorf("limit(%q) = %s, want %s", c.raw, got, c.want)
		}
	}
}

// A shell past its limit is stopped with Rust's exact timeout text, both for
// --db-reset (the error itself) and --db-dump (wrapped as a dump failure).
func TestDatabaseShellTimeoutMatchesRust(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh and sleep")
	}
	t.Setenv("RUST_ANYTHING_COMMAND_TIMEOUT", "0.2")
	dir := t.TempDir()
	want := "`sh -c sleep 5` was still running after 0s and was stopped (set RUST_ANYTHING_COMMAND_TIMEOUT to allow longer; a test runner in watch mode never ends, so run it once, e.g. `vitest run`)"
	start := time.Now()
	reset := &EventSink{config: &EffectsConfig{DBReset: "sleep 5"}}
	err := reset.Reset(dir, dir)
	if err == nil || err.Error() != want {
		t.Fatalf("reset error = %v, want %q", err, want)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("timeout took %s", elapsed)
	}
	dump := &EventSink{config: &EffectsConfig{DBDump: "sleep 5"}}
	if got, wantDump := dump.Take(dir, dir), "db\n(db dump failed: "+want+")\n"; got != wantDump {
		t.Fatalf("dump text = %q, want %q", got, wantDump)
	}
}

// --effect-env =http-url keeps the empty name verbatim in the injected entry.
func TestSinkEnvRendersEmptyVariableName(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{HTTP: true, Env: map[string]string{"": "http-url"}})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	want := fmt.Sprintf("=http://127.0.0.1:%d", sinks.http.port)
	found := false
	for _, entry := range sinks.Env() {
		if entry == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("env = %#v, want %q", sinks.Env(), want)
	}
}

// Go's exec env dedup special-cases a leading "=". An empty --effect-env name
// must survive next to Windows' own `=C:` drive-relative entries, not replace
// them; the Windows-only test runs the same check through a real cmd.
func TestEmptyEffectEnvNameSurvivesEnvDedup(t *testing.T) {
	cmd := &exec.Cmd{Env: []string{"=C:=C:\\", "A=1", "=http://127.0.0.1:1234"}}
	got := cmd.Environ()
	found := map[string]bool{}
	for _, entry := range got {
		found[entry] = true
	}
	for _, want := range []string{"A=1", "=C:=C:\\", "=http://127.0.0.1:1234"} {
		if !found[want] {
			t.Fatalf("Environ() = %#v, lost %q", got, want)
		}
	}
}
