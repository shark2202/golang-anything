package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	apppkg "golang-anything/internal/app"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/proc"
)

func appPython(t *testing.T) string {
	t.Helper()
	path, ok := proc.FindPython()
	if !ok {
		t.Skip("python3/python 不可用")
	}
	return path
}

func TestAppRecordEffectAndFloatFlags(t *testing.T) {
	py := appPython(t)
	repo := t.TempDir()
	app := `import os, struct, urllib.request
with open("floats.bin", "wb") as f:
    f.write(struct.pack("<ff", 0.1, 0.2))
with open("db.txt", "a") as f:
    f.write("case\n")
req = urllib.request.Request(os.environ["WEBHOOK_URL"] + "/hook", data=b"payload", method="POST")
with urllib.request.urlopen(req, timeout=5) as r:
    print(r.status, r.read().decode())
print(0.30000000000000004)
`
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(app), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "reset.py"), []byte("open('db.txt','w').write('start\\n')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "dump.py"), []byte("import sys; sys.stdout.write(open('db.txt').read())\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code := run(t, "app", "record", repo, "--no-traps", "--no-fresh",
		"--effects", "http", "--effect-env", "WEBHOOK_URL=http-url",
		"--effect-response", `POST /hook=201 {"ok":true}`,
		"--db-reset", "python3 reset.py", "--db-dump", "python3 dump.py",
		"--float-tolerance", "1e-6", "--float-file", "floats.bin=f32le",
		"--", py, "cli.py")
	if code != 0 {
		t.Fatalf("app record 退出码 = %d", code)
	}
	config, err := apppkg.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if config.Effects == nil || !config.Effects.HTTP || config.Effects.Env["WEBHOOK_URL"] != "http-url" {
		t.Fatalf("effects = %#v", config.Effects)
	}
	if config.Effects.DBReset == "" || config.Effects.DBDump == "" || len(config.Effects.HTTPResponses) != 1 {
		t.Fatalf("effects = %#v", config.Effects)
	}
	if config.FloatTolerance == nil || *config.FloatTolerance != 1e-6 {
		t.Fatalf("float tolerance = %v", config.FloatTolerance)
	}
	if config.FloatFiles["floats.bin"] != "f32le" {
		t.Fatalf("float files = %#v", config.FloatFiles)
	}
	cases, err := apppkg.ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || !strings.Contains(cases[0].Expect.Effects, "db\nstart\ncase\n") {
		t.Fatalf("cases = %#v", cases)
	}
	if code := run(t, "app", "replay", repo); code != 0 {
		t.Fatalf("app replay 退出码 = %d", code)
	}
}

func TestAppRecordRejectsBadFloatSpecs(t *testing.T) {
	py := appPython(t)
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte("print('hi')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "app", "record", repo, "--no-traps", "--float-file", "x=f16le", "--", py, "cli.py"); code != 2 {
		t.Fatalf("坏 float-file 退出码 = %d，期望 2", code)
	}
	if code := run(t, "app", "record", repo, "--no-traps", "--float-tolerance=-1", "--", py, "cli.py"); code != 2 {
		t.Fatalf("负 float-tolerance 退出码 = %d，期望 2", code)
	}
}

func TestAppRecordDocsAndPinFlags(t *testing.T) {
	py := appPython(t)
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte("import sys\nprint('|'.join(sys.argv[1:]))\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	readme := "~~~sh\npython3 cli.py docs-hello\n~~~\n"
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte(readme), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "app", "record", repo, "--no-traps", "--no-fresh", "--", py, "cli.py"); code != 0 {
		t.Fatalf("默认 docs 扫描退出码 = %d", code)
	}
	cases, err := apppkg.ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || !strings.HasPrefix(cases[0].Name, "docs-") || strings.Join(cases[0].Args, " ") != "docs-hello" {
		t.Fatalf("docs 用例 = %#v", cases)
	}
	if code := run(t, "app", "record", repo, "--no-docs", "--no-traps", "--no-fresh", "--", py, "cli.py"); code != 0 {
		t.Fatalf("--no-docs 退出码 = %d", code)
	}
	cases, err = apppkg.ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Name != "no-args" {
		t.Fatalf("--no-docs 用例 = %#v", cases)
	}
	if code := run(t, "app", "record", repo, "--pin-clock", "--no-pin-clock", "--no-docs", "--", py, "cli.py"); code != 2 {
		t.Fatalf("pin 冲突退出码 = %d，期望 2", code)
	}
	if code := run(t, "app", "record", repo, "--http", "--pin-clock", "--no-docs", "--", py, "cli.py"); code != 2 {
		t.Fatalf("--http --pin-clock 退出码 = %d，期望 2", code)
	}
	if code := run(t, "app", "record", repo, "--pin-clock", "--no-docs", "--no-traps", "--", "/bin/sh", "-c", "echo hi"); code != 2 {
		t.Fatalf("非 Python --pin-clock 退出码 = %d，期望 2", code)
	}
	if code := run(t, "app", "record", repo, "--pin-clock", "--no-docs", "--no-traps", "--no-fresh", "--", py, "cli.py"); code != 0 {
		t.Fatalf("Python --pin-clock 退出码 = %d", code)
	}
	config, err := apppkg.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if config.Pin == nil {
		t.Fatal("--pin-clock 没有保存到配置")
	}
}

func TestFuzzKeepAll(t *testing.T) {
	_, port := setupPython(t)
	casesPath := filepath.Join(port, "cases.jsonl")
	before, err := gotarget.JSONLineCount(casesPath)
	if err != nil {
		t.Fatal(err)
	}
	if code := run(t, "fuzz", port, "--cases", "10", "--seed", "9", "--keep=all"); code != 0 {
		t.Fatalf("fuzz --keep=all 退出码 = %d", code)
	}
	after, err := gotarget.JSONLineCount(casesPath)
	if err != nil {
		t.Fatal(err)
	}
	if after <= before {
		t.Fatalf("--keep=all 没有追加用例：%d -> %d", before, after)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("追加后的回放退出码 = %d", code)
	}
}
