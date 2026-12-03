package cli

import (
	"os"
	"path/filepath"
	"testing"

	"golang-anything/internal/audit"
	"golang-anything/internal/obligations"
)

// app drift 必须把文档里新增、未录制的示例报成漂移：退出码 1，且 --json 的 new
// 里有它；已经录制的示例不能重复报告（rust 的 app::unrecorded_examples）。
func TestAppDriftReportsNewExamples(t *testing.T) {
	py := appPython(t)
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "cli.py"),
		[]byte("import sys\nprint(*sys.argv[1:])\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	readme := filepath.Join(repo, "README.md")
	if err := os.WriteFile(readme, []byte("~~~sh\npython3 cli.py hello\n~~~\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "app", "record", repo, "--no-traps", "--no-fresh", "--", py, "cli.py"); code != 0 {
		t.Fatalf("app record 退出码 = %d", code)
	}
	if code := run(t, "app", "drift", repo); code != 0 {
		t.Fatalf("已录制时 app drift 退出码 = %d，期望 0", code)
	}

	f, err := os.OpenFile(readme, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("~~~sh\npython3 cli.py world\n~~~\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "app", "drift", repo); code != 1 {
		t.Fatalf("新增示例后 app drift 退出码 = %d，期望 1", code)
	}
}

// app wire 与 app lift 必须各自写一条审计账本（go/audit.jsonl）。log 是生产里
// “什么在跑、何时改的”的唯一来源；只测 audit 包的 helper 不够，要证明命令真的调用了它。
func TestAppWireAndLiftWriteAuditLog(t *testing.T) {
	py := appPython(t)
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "cli.py"),
		[]byte("import argparse\n\nparser = argparse.ArgumentParser()\nsub = parser.add_subparsers(dest='cmd')\nhello = sub.add_parser('hello')\nhello.add_argument('name')\nargs = parser.parse_args()\nprint(args.cmd, args.name)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(repo, "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"name":"hello","args":["hello","world"]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "app", "record", repo, "--inputs", inputs, "--no-traps", "--no-fresh", "--no-docs", "--", py, "cli.py"); code != 0 {
		t.Fatalf("app record 退出码 = %d", code)
	}
	if code := run(t, "app", "front-door", repo); code != 0 {
		t.Fatalf("app front-door 退出码 = %d", code)
	}
	unit := filepath.Join(repo, "unit")
	if err := os.MkdirAll(unit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unit, "go.mod"), []byte("module golang-anything.local/unit\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	adapter := `package unit

import (
	"fmt"
	"io"
	"strings"
)

//golang-anything:handle hello
func HandleHello(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	_ = stdin
	_ = stderr
	fmt.Fprintln(stdout, "hello", strings.Join(args, " "))
	return 0
}
`
	if err := os.WriteFile(filepath.Join(unit, "unit.go"), []byte(adapter), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "app", "wire", repo, "unit", "--command", "hello", "--skip-gate"); code != 0 {
		t.Fatalf("app wire 退出码 = %d", code)
	}
	settleObligations(t, repo)
	if code := run(t, "app", "lift", repo); code != 0 {
		t.Fatalf("app lift 退出码 = %d", code)
	}

	log, err := audit.Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	sawWire, sawLift := false, false
	for _, e := range log.Entries {
		switch e.Command {
		case "app wire":
			sawWire = true
			if e.Change != "wire" || e.Unit == "" {
				t.Fatalf("app wire 条目 = %+v", e)
			}
		case "app lift":
			sawLift = true
			if e.Change != "lift" || len(e.Units) == 0 {
				t.Fatalf("app lift 条目 = %+v", e)
			}
		}
	}
	if !sawWire || !sawLift {
		t.Fatalf("审计账本缺少 app wire/app lift：%+v", log.Entries)
	}
}

// settleObligations 让 app lift 前义务账本 standing：没有录制的义务绑定，
// 无法证明完整的家族由人 attest。
func settleObligations(t *testing.T, repo string) {
	t.Helper()
	ledger, err := obligations.Build(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	ev, err := obligations.CollectEvidence(repo, ledger)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ledger.Obligations {
		if e := ev.For(o.ID); e != nil && e.Uncovered {
			if _, err := obligations.Bind(repo, []string{o.ID}, "audit fixture"); err != nil {
				t.Fatal(err)
			}
		}
	}
	ledger, err = obligations.Build(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range ledger.Families {
		if f.Completeness.NeedsAttestation() {
			if _, err := obligations.Attest(repo, []obligations.Family{f.Family}, "audit fixture"); err != nil {
				t.Fatal(err)
			}
		}
	}
}
