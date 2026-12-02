package state

import (
	"os"
	"path/filepath"
	"testing"
)

// 端口版本只看决定行为的输入：源、录制和 manifest；不看运行时文件与构建产物。
func TestPortVersionFollowsPortAndCasesOnly(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("port.go", "package slug\n\nfunc Shout(s string) string { return s }\n")
	write("cases.jsonl", "{\"fn\":\"Shout\",\"args\":[\"a\"],\"ok\":\"a\"}\n")
	write("golang-anything.json", "{}\n")

	first := PortVersion(dir)
	if len(first) != 16 {
		t.Fatalf("PortVersion = %q，期望 16 位十六进制", first)
	}
	if again := PortVersion(dir); again != first {
		t.Fatalf("内容没变却换了版本：%q -> %q", first, again)
	}
	// 运行时文件与构建产物不算端口的一部分。
	write(WorkDir+"/last-diff.json", "{\"passed\":1}")
	write("libslug.so", "binary")
	if got := PortVersion(dir); got != first {
		t.Fatalf("运行时/产物文件改了版本：%q -> %q", first, got)
	}
	// 端口源变了，版本必须跟着变。
	write("port.go", "package slug\n\nfunc Shout(s string) string { return s + \"!\" }\n")
	afterPort := PortVersion(dir)
	if afterPort == first {
		t.Fatal("port.go 改了但版本没变")
	}
	// 录制变了，版本也要变。
	write("cases.jsonl", "{\"fn\":\"Shout\",\"args\":[\"b\"],\"ok\":\"b\"}\n")
	if got := PortVersion(dir); got == afterPort {
		t.Fatal("cases.jsonl 改了但版本没变")
	}
}

func TestSchemaAndRelativeToRepo(t *testing.T) {
	if got := Schema("gate"); got != "rust-anything/gate@1" {
		t.Fatalf("Schema = %q", got)
	}
	if got := RelativeToRepo("/r/x/port.go:/r/y", "/r"); got != "x/port.go:y" {
		t.Fatalf("RelativeToRepo = %q", got)
	}
	if got := RelativeToRepo("nothing to strip", ""); got != "nothing to strip" {
		t.Fatalf("空仓库根的 RelativeToRepo = %q", got)
	}
}

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()

	type saved struct {
		Passed bool `json:"passed"`
	}
	Save(dir, LastGate, saved{Passed: true})
	var back saved
	if !Load(dir, LastGate, &back) || !back.Passed {
		t.Fatalf("Load = %+v", back)
	}
	var missing saved
	if Load(dir, "nope.json", &missing) {
		t.Fatal("不存在的文件不应读成功")
	}
	if _, err := os.Stat(filepath.Join(dir, LastGate)); err != nil {
		t.Fatal(err)
	}
}
