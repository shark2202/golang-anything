package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const unitGoMod = "module golang-anything.local/unit\n\ngo 1.22\n"

func writeUnit(t *testing.T, repo, source string) string {
	t.Helper()
	unit := filepath.Join(repo, "unit")
	if err := os.MkdirAll(unit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unit, "go.mod"), []byte(unitGoMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unit, "unit.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return unit
}

func TestDiscoverAdapterRejectsInvalidSignatures(t *testing.T) {
	cases := map[string]string{
		"wrong params": `package unit

//golang-anything:handle hello
func Hello(name string) int { return 0 }
`,
		"wrong result": `package unit

import (
	"io"
)

//golang-anything:handle hello
func Hello(args []string, stdin io.Reader, stdout, stderr io.Writer) string { return "" }
`,
		"unexported": `package unit

import "io"

//golang-anything:handle hello
func hello(args []string, stdin io.Reader, stdout, stderr io.Writer) int { return 0 }
`,
		"bad route": `package unit

import "net/http"

//golang-anything:route GET
func Health(w http.ResponseWriter, r *http.Request) {}
`,
		"method": `package unit

import "io"

//golang-anything:handle hello
func (u *Unit) Hello(args []string, stdin io.Reader, stdout, stderr io.Writer) int { return 0 }
`,
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			unit := writeUnit(t, t.TempDir(), source)
			if _, err := DiscoverAdapter(unit); err == nil {
				t.Fatal("期望适配器校验失败")
			}
		})
	}
}

func TestDiscoverAdapterWithoutModuleIsAnError(t *testing.T) {
	dir := t.TempDir()
	source := `package unit

import "io"

//golang-anything:handle hello
func Hello(args []string, stdin io.Reader, stdout, stderr io.Writer) int { return 0 }
`
	if err := os.WriteFile(filepath.Join(dir, "unit.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DiscoverAdapter(dir); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Fatalf("err = %v", err)
	}
}

func TestWireGoAdapterCLI(t *testing.T) {
	repo := t.TempDir()
	run := []string{python(t), "cli.py"}
	script := `import sys
print(sys.argv[1], *sys.argv[2:])
`
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(repo, "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"name":"hello","args":["hello","world"]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(RecordOptions{Repo: repo, Run: run, Inputs: inputs, NoTraps: true, Timeout: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(FrontDoorOptions{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	writeUnit(t, repo, `package unit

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
`)
	res, err := Wire(WireOptions{Repo: repo, Unit: "unit", Commands: []string{"hello"}, SkipGate: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Handlers) != 1 || res.Handlers[0].Command != "hello" || res.Scaffold {
		t.Fatalf("wire = %#v", res)
	}
	if res.Replay == nil || res.Replay.Failed != 0 || res.Replay.Passed != 1 {
		t.Fatalf("replay = %#v", res.Replay)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "app", "wired_impl.go")); !os.IsNotExist(err) {
		t.Fatalf("纯 Go 接线不应生成脚手架 glue：%v", err)
	}
	wired, err := os.ReadFile(res.Wired)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"unitpkg.HandleHello", `case "hello":`} {
		if !strings.Contains(string(wired), want) {
			t.Fatalf("wired.go 缺少 %q：\n%s", want, wired)
		}
	}
	gomod, err := os.ReadFile(filepath.Join(repo, "go", "app", "go.mod"))
	if err != nil || !strings.Contains(string(gomod), "golang-anything.local/unit => ../../unit") {
		t.Fatalf("go.mod = %s, %v", gomod, err)
	}
	lift, err := Lift(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !lift.Pure || !lift.StrictPassed || lift.Fallback != 0 || lift.Handlers != 1 || lift.Scaffold {
		t.Fatalf("lift = %#v", lift)
	}
	if !lift.Lifted {
		t.Fatalf("lift 应真正完成：%#v", lift)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "app", "wired_impl.go")); !os.IsNotExist(err) {
		t.Fatalf("lift 后 wired_impl.go 应被删除：%v", err)
	}
	if !IsLifted(repo) {
		t.Fatal("lift 后应写 LIFTED 标记")
	}
	if _, err := Wire(WireOptions{Repo: repo, Unit: "unit", Commands: []string{"hello"}, SkipGate: true}); err == nil {
		t.Fatal("lift 后 wire 应拒绝")
	}
	after, err := Replay(ReplayOptions{Repo: repo, Build: []string{filepath.Join(repo, "go", "app", "app")}})
	if err != nil || after.Failed != 0 {
		t.Fatalf("lift 后纯 Go 回放 = %#v, %v", after, err)
	}
}

func TestWireKeepsScaffoldForUnadaptedCommand(t *testing.T) {
	repo := t.TempDir()
	run := []string{python(t), "cli.py"}
	script := `import sys
print(sys.argv[1], *sys.argv[2:])
`
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(repo, "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"name":"hello","args":["hello"]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(RecordOptions{Repo: repo, Run: run, Inputs: inputs, NoTraps: true, Timeout: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(FrontDoorOptions{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	writeUnit(t, repo, `package unit

import "io"

//golang-anything:handle other
func HandleOther(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	_ = args
	_ = stdin
	_ = stdout
	_ = stderr
	return 0
}
`)
	res, err := Wire(WireOptions{Repo: repo, Unit: "unit", Commands: []string{"hello"}, SkipGate: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Scaffold || len(res.Handlers) != 0 {
		t.Fatalf("wire = %#v", res)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "app", "wired_impl.go")); err != nil {
		t.Fatalf("未适配命令应保留脚手架 glue：%v", err)
	}
	wired, err := os.ReadFile(res.Wired)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wired), "handleWired(") {
		t.Fatalf("wired.go 应回退到 glue：\n%s", wired)
	}
	lift, err := Lift(repo)
	if err != nil {
		t.Fatal(err)
	}
	if lift.Pure || !lift.Scaffold || lift.Fallback == 0 {
		t.Fatalf("未适配命令的 lift = %#v", lift)
	}
}

func TestWireGoAdapterHTTP(t *testing.T) {
	repo, run, inputs := httpFixture(t)
	if _, err := Record(RecordOptions{
		Repo: repo, Run: run, Inputs: inputs, HTTP: true, ReadyRequest: "GET /health", Timeout: 30,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(FrontDoorOptions{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	writeUnit(t, repo, `package unit

import (
	"bytes"
	"io"
	"net/http"
)

//golang-anything:route GET /
func Root(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte("hello"))
}

//golang-anything:route GET /health
func Health(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte("ok"))
}

//golang-anything:route POST /echo
func Echo(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	w.WriteHeader(201)
	_, _ = w.Write(bytes.ToUpper(body))
}
`)
	res, err := Wire(WireOptions{
		Repo: repo, Unit: "unit", SkipGate: true,
		Routes: []string{"GET /", "GET /health", "POST /echo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Handlers) != 3 || res.Scaffold {
		t.Fatalf("wire = %#v", res)
	}
	if res.Replay == nil || res.Replay.Failed != 0 || res.Replay.Passed != 3 {
		t.Fatalf("replay = %#v", res.Replay)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "app", "wired_impl.go")); !os.IsNotExist(err) {
		t.Fatalf("纯 Go HTTP 接线不应生成脚手架 glue：%v", err)
	}
	lift, err := Lift(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !lift.Pure || !lift.StrictPassed || lift.Fallback != 0 || lift.Handlers != 3 || lift.Scaffold {
		t.Fatalf("lift = %#v", lift)
	}
}
