package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocsHarvestAddsCases(t *testing.T) {
	repo := t.TempDir()
	script := `import sys
print("args:" + "|".join(sys.argv[1:]))
`
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	readme := strings.Join([]string{
		"# App",
		"",
		"~~~sh",
		"# comment is skipped",
		"$ python3 cli.py hello world",
		"python3 cli.py hello world",
		"./cli.py --help",
		"cli bye",
		"python3 cli.py bye # trailing comment",
		"python3 cli.py $HOME",
		"golang-anything app record . -- python3 cli.py ignored",
		"printf 'x' | python3 cli.py piped",
		"$ python3 cli.py multi \\",
		"> line",
		"~~~",
		"",
		"~~~txt",
		"python3 cli.py not-harvested",
		"~~~",
	}, "\n")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte(readme), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	guide := strings.Join([]string{
		"# Guide",
		"",
		"~~~bash",
		"python3 cli.py from-docs",
		"~~~",
	}, "\n")
	if err := os.WriteFile(filepath.Join(repo, "docs", "guide.md"), []byte(guide), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(repo, "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"name":"input-hello","args":["hello","world"]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	recorded, err := Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Inputs: inputs,
		Timeout: 10, NoTraps: true, NoFresh: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Cases != 5 || len(cases) != 5 {
		t.Fatalf("docs 用例数 = %d/%d，期望 5：%#v", recorded.Cases, len(cases), cases)
	}
	if cases[0].Name != "input-hello" || strings.Join(cases[0].Args, " ") != "hello world" {
		t.Fatalf("显式 inputs 应先占位并去重：%#v", cases[0])
	}
	want := map[string]string{
		"--help":     "args:--help\n",
		"bye":        "args:bye\n",
		"from-docs":  "args:from-docs\n",
		"multi line": "args:multi|line\n",
	}
	got := map[string]string{}
	for _, c := range cases[1:] {
		if !strings.HasPrefix(c.Name, "docs-") {
			t.Fatalf("docs 用例名 = %q", c.Name)
		}
		got[strings.Join(c.Args, " ")] = c.Expect.Stdout
	}
	for args, stdout := range want {
		if got[args] != stdout {
			t.Fatalf("args %q 的 stdout = %q，期望 %q；全部=%#v", args, got[args], stdout, got)
		}
	}
	if _, ok := got["piped"]; ok {
		t.Fatal("带管道的行不应被录制")
	}
	if _, ok := got["not-harvested"]; ok {
		t.Fatal("非 shell 围栏不应被录制")
	}
}

func TestDocTargetModuleInvocation(t *testing.T) {
	target := docTargetFor([]string{"python3", "-m", "mypkg"}, "mypkg")
	args, ok := target.match("python3 -m mypkg hello world")
	if !ok || strings.Join(args, " ") != "hello world" {
		t.Fatalf("python -m 匹配 = %v, %v", args, ok)
	}
	if _, ok := target.match("-m hello"); ok {
		t.Fatal("-m 不应被当成程序名")
	}
}

func TestNoDocsLeavesOnlyDefaultCase(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte("print('hi')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("~~~sh\npython3 cli.py docs\n~~~\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	recorded, err := Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 10, NoTraps: true, NoFresh: true, NoDocs: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Cases != 1 || len(cases) != 1 || cases[0].Name != "no-args" {
		t.Fatalf("--no-docs 结果 = %#v", cases)
	}
}

// shellQuote 只给含歧义字符的参数加引号；单引号按 POSIX 规则拆开再转义。
func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"":             "''",
		"plain":        "plain",
		"--name=a-b_1": "--name=a-b_1",
		"two words":    "'two words'",
		"it's":         `'it'\''s'`,
		"$HOME":        "'$HOME'",
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Fatalf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

// 文档示例也来自 .sh 文件，不只是 README/docs 的 Markdown（rust 的 scan_examples）。
func TestDocsHarvestsShellFiles(t *testing.T) {
	repo, run := fixture(t)
	scripts := filepath.Join(repo, "scripts")
	if err := os.MkdirAll(scripts, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scripts, "run.sh"),
		[]byte("#!/bin/sh\npython3 cli.py from-sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	recorded, err := Record(RecordOptions{
		Repo: repo, Run: run, Timeout: 10, NoTraps: true, NoFresh: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Examples != 1 {
		t.Fatalf("Examples = %d, want 1", recorded.Examples)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range cases {
		if len(c.Args) == 1 && c.Args[0] == "from-sh" {
			found = true
		}
	}
	if !found {
		t.Fatalf(".sh 示例没有变成用例：%+v", cases)
	}
}
