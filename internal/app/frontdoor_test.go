package app

import (
	"os"
	"path/filepath"
	"reflect"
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
