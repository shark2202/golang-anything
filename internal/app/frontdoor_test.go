package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// 前门的 commands/flags 从成功用例推断（rust 的 infer_cli）：失败的用例不贡献
// 命令；有子命令时选项归到子命令下，没有时归到空名字下。
func TestInferCLI(t *testing.T) {
	ok := func(args ...string) Case { return Case{Args: args, Expect: Expect{Exit: 0}} }
	bad := func(args ...string) Case { return Case{Args: args, Expect: Expect{Exit: 2}} }
	commands, flags := inferCLI([]Case{
		ok("div", "7", "2"),
		ok("show", "--json", "-v", "x"),
		ok("show", "--width=3"),
		bad("nope"),
		ok("--help"),
	})
	if !reflect.DeepEqual(commands, []string{"div", "show"}) {
		t.Fatalf("commands = %v", commands)
	}
	show := flags["show"]
	if show["json"].TakesValue || show["json"].Long != "json" {
		t.Fatalf("json = %+v", show["json"])
	}
	if !show["width"].TakesValue {
		t.Fatalf("width 应带值：%+v", show["width"])
	}
	if show["short-v"].Short != "v" {
		t.Fatalf("short-v = %+v", show["short-v"])
	}
	if len(flags["div"]) != 0 {
		t.Fatalf("div flags = %+v", flags["div"])
	}

	rootCommands, rootFlags := inferCLI([]Case{ok("-n", "5", "file.txt")})
	if len(rootCommands) != 0 {
		t.Fatalf("没有子命令时 commands = %v", rootCommands)
	}
	if rootFlags[""]["short-n"].Short != "n" {
		t.Fatalf("root flags = %+v", rootFlags)
	}
}

// app front-door 要把推断出的命令/选项写进结果，而不是录制用例的名字。
func TestFrontDoorReportsInferredCLI(t *testing.T) {
	repo, run := fixture(t)
	inputs := filepath.Join(repo, "inputs.jsonl")
	body := `{"name":"hello","args":["hello","--json"]}
{"name":"show","args":["show","--width=3","-v"]}
`
	if err := os.WriteFile(inputs, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(RecordOptions{
		Repo: repo, Run: run, Inputs: inputs, NoTraps: true, NoFresh: true, NoDocs: true, Timeout: 30,
	}); err != nil {
		t.Fatal(err)
	}
	front, err := FrontDoor(FrontDoorOptions{Repo: repo, NoCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(front.Commands, []string{"hello", "show"}) {
		t.Fatalf("commands = %v", front.Commands)
	}
	show, ok := front.Flags["show"].(map[string]CLIFlag)
	if !ok {
		t.Fatalf("flags = %#v", front.Flags)
	}
	if show["width"].Long != "width" || !show["width"].TakesValue || show["short-v"].Short != "v" {
		t.Fatalf("show flags = %+v", show)
	}
}

func TestFrontDoorWritesFallbackJournal(t *testing.T) {
	repo := t.TempDir()
	cases := filepath.Join(repo, "go", "app-cases")
	if err := os.MkdirAll(cases, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cases, "golang-anything.json"), []byte(`{"schema":"golang-anything/app-cases@1","name":"echo","run":["/bin/echo"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := FrontDoor(FrontDoorOptions{Repo: repo, NoCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cases, "cases.jsonl"), []byte(`{"name":"hello","args":["hello"],"expect":{"exit":0}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(res.Dir, "app"), ".")
	cmd.Dir = res.Dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	journal := filepath.Join(t.TempDir(), "journal.jsonl")
	run := exec.Command(filepath.Join(res.Dir, "app"), "hello")
	run.Env = append(os.Environ(), "GOLANG_ANYTHING_FALLBACK_JOURNAL="+journal)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("front door: %v\n%s", err, out)
	}
	b, err := os.ReadFile(journal)
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	if !strings.Contains(string(b), `"kind":"cli"`) || !strings.Contains(string(b), `"args":["hello"]`) || !strings.Contains(string(b), `"status":0`) {
		t.Fatalf("journal = %s", b)
	}
}
