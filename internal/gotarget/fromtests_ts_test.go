package gotarget

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang-anything/internal/model"
)

func nodeSupportsTypes(t *testing.T, node string) bool {
	t.Helper()
	out, err := exec.Command(node, "--version").Output()
	if err != nil {
		return false
	}
	n := strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
	parts := strings.Split(n, ".")
	if len(parts) < 2 {
		return false
	}
	major, _ := strconv.Atoi(parts[0])
	minor, _ := strconv.Atoi(parts[1])
	return major > 22 || (major == 22 && minor >= 6)
}

// TS/JS 的 from-tests 通过给源文件追加捕获块来包裹函数声明；测试结束后必须
// 从备份恢复，否则用户的源码会留着插桩代码。
func TestCaptureTSWrapsFunctionDeclarations(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil || !nodeSupportsTypes(t, node) {
		t.Skip("没有支持 --experimental-strip-types 的 node")
	}
	root := t.TempDir()
	source := `export function add(a: number, b: number): number {
  return a + b
}

export const mul = (a: number, b: number) => a * b
`
	if err := os.WriteFile(filepath.Join(root, "math.ts"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	test := `import { add } from './math.ts'
console.log(add(1, 2))
console.log(add(3, 4))
`
	if err := os.WriteFile(filepath.Join(root, "test.mjs"), []byte(test), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(root, "port")
	if err := os.MkdirAll(port, 0o755); err != nil {
		t.Fatal(err)
	}
	m := model.Manifest{
		Lang: model.Ts, Unit: "math.ts", Module: "math",
		Functions: []model.Func{{Name: "add"}, {Name: "mul"}},
	}
	res, err := captureTS(m, port, root,
		[]string{node, "--experimental-strip-types", "--no-warnings", "test.mjs"}, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.PerFunction["add"] < 2 {
		t.Fatalf("captured = %+v", res.PerFunction)
	}
	body, err := os.ReadFile(res.Inputs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"fn":"add"`, `"args":[1,2]`, `"args":[3,4]`} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("inputs 缺少 %q：\n%s", want, body)
		}
	}
	restored, err := os.ReadFile(filepath.Join(root, "math.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(restored), "__gaWrap") {
		t.Fatalf("源文件没有恢复：\n%s", restored)
	}
	if _, err := os.Stat(filepath.Join(root, "math.ts"+tsBackupSuffix)); !os.IsNotExist(err) {
		t.Fatalf("备份应在恢复后删除：%v", err)
	}
	if !regexp.MustCompile(`export function add`).Match(restored) {
		t.Fatalf("恢复后的源文件不对：\n%s", restored)
	}
}

// record --from-tests 对 TS/JS 必须真的把测试调用写进 cases.jsonl。
func TestRecordTSCapturesTestCalls(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil || !nodeSupportsTypes(t, node) {
		t.Skip("没有支持 --experimental-strip-types 的 node")
	}
	root := t.TempDir()
	source := `export function add(a: number, b: number): number {
  return a + b
}
`
	if err := os.WriteFile(filepath.Join(root, "math.ts"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	test := `import { add } from './math.ts'
console.log(add(7, 5))
`
	if err := os.WriteFile(filepath.Join(root, "test.mjs"), []byte(test), 0o644); err != nil {
		t.Fatal(err)
	}
	port := writePortManifest(t, root, model.Ts, "math", "math.ts", []model.Func{{
		Name: "add", GoName: "Add",
		Params: []model.Param{
			{Name: "a", Type: model.Type{Kind: model.Int}},
			{Name: "b", Type: model.Type{Kind: model.Int}},
		},
		Results: []model.Type{{Kind: model.Int}}, Fallible: true,
	}})
	res, err := Record(port, RecordOptions{
		Runs: 2, Count: 1, FromTests: true, Timeout: 30 * time.Second,
		TestCommand: []string{node, "--experimental-strip-types", "--no-warnings", "test.mjs"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.FromTests < 1 || res.TestSource != "command" {
		t.Fatalf("record = %+v", res)
	}
	found := false
	for _, rec := range readCaseList(t, port) {
		if rec.Fn == "add" && fmt.Sprint(rec.Args) == "[7 5]" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cases.jsonl 没有测试里的 add(7,5)：%+v", readCaseList(t, port))
	}
}
