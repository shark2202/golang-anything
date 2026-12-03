package gotarget

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/model"
	"golang-anything/internal/pin"
	"golang-anything/internal/proc"
	"golang-anything/internal/sandbox"
)

func python3(t *testing.T) {
	t.Helper()
	// Windows 的官方 Python 安装通常只有 python.exe，没有 python3.exe。
	if _, ok := proc.FindPython(); !ok {
		t.Skip("python3/python 不可用")
	}
}

func nodeBin(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node 不可用")
	}
	return path
}

func writeSource(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePortManifest(t *testing.T, root string, lang model.Lang, module, unit string, funcs []model.Func) string {
	t.Helper()
	port := t.TempDir()
	m := model.Manifest{
		Lang:       lang,
		Root:       root,
		Unit:       unit,
		SourceRoot: root,
		Module:     module,
		Package:    "mod",
		GoModule:   "golang-anything.local/mod",
		Functions:  funcs,
	}
	if err := WriteManifest(port, m); err != nil {
		t.Fatal(err)
	}
	return port
}

func readCaseList(t *testing.T, port string) []cases.Recorded {
	t.Helper()
	f, err := os.Open(filepath.Join(port, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := cases.ReadRecorded(f)
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func readCases(t *testing.T, port string) map[string]cases.Recorded {
	t.Helper()
	out := map[string]cases.Recorded{}
	for _, rec := range readCaseList(t, port) {
		out[rec.Fn] = rec
	}
	return out
}

func numeric(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case int:
		return float64(x), true
	}
	return 0, false
}

func TestRecordPinClockPersistsAndReuses(t *testing.T) {
	python3(t)
	root := t.TempDir()
	writeSource(t, root, "clockmod.py", `import datetime
import random
import time


def now():
    return time.time()


def today():
    return datetime.date.today().isoformat()


def rand():
    return random.random()
`)
	port := writePortManifest(t, root, model.Python, "clockmod", "clockmod.py", []model.Func{
		{Name: "now", GoName: "Now", Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
		{Name: "today", GoName: "Today", Results: []model.Type{{Kind: model.String}}, Fallible: true},
		{Name: "rand", GoName: "Rand", Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
	})
	opts := RecordOptions{Runs: 2, Count: 5, Timeout: 30 * time.Second}
	opts.PinClock = true
	res, err := Record(port, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Wildcards != 0 {
		t.Fatalf("固定时钟后仍有通配：%v", res.Unstable)
	}
	rf, err := readRecordedFrom(port)
	if err != nil {
		t.Fatal(err)
	}
	if rf.Pin == nil || rf.Pin.NowMS != pin.Default().NowMS || rf.Pin.Seed != pin.Default().Seed {
		t.Fatalf("recorded-from pin = %#v", rf.Pin)
	}
	got := readCases(t, port)
	if v, ok := numeric(got["now"].Result()); !ok || v != 1700000000 {
		t.Fatalf("now = %#v", got["now"].Result())
	}
	if v, ok := got["today"].Result().(string); !ok || v != "2023-11-14" {
		t.Fatalf("today = %#v", got["today"].Result())
	}

	// 不带参数再录制：沿用 recorded-from.json 保存的固定时钟。
	opts.PinClock = false
	if _, err := Record(port, opts); err != nil {
		t.Fatal(err)
	}
	rf, err = readRecordedFrom(port)
	if err != nil {
		t.Fatal(err)
	}
	if rf.Pin == nil {
		t.Fatal("重新录制不应丢掉已保存的 --pin-clock")
	}

	// --no-pin-clock 清除它；random.random() 两次运行不同，成为通配。
	opts.NoPinClock = true
	cleared, err := Record(port, opts)
	if err != nil {
		t.Fatal(err)
	}
	rf, err = readRecordedFrom(port)
	if err != nil {
		t.Fatal(err)
	}
	if rf.Pin != nil {
		t.Fatalf("--no-pin-clock 后 pin = %#v", rf.Pin)
	}
	if cleared.Wildcards == 0 {
		t.Fatal("没有固定种子时 random.random() 应两次不同")
	}
}

func TestRecordPinClockNodePersistsAndReuses(t *testing.T) {
	node := nodeBin(t)
	root := t.TempDir()
	writeSource(t, root, "clockmod.mjs", `export function now() { return Date.now(); }
export function iso() { return new Date().toISOString(); }
export function rand() { return Math.random(); }
`)
	port := writePortManifest(t, root, model.Ts, "clockmod", "clockmod.mjs", []model.Func{
		{Name: "now", GoName: "Now", Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
		{Name: "iso", GoName: "Iso", Results: []model.Type{{Kind: model.String}}, Fallible: true},
		{Name: "rand", GoName: "Rand", Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
	})
	opts := RecordOptions{Runs: 2, Count: 5, Timeout: 30 * time.Second, Node: node}
	opts.PinClock = true
	res, err := Record(port, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Wildcards != 0 {
		t.Fatalf("固定时钟后仍有通配：%v", res.Unstable)
	}
	rf, err := readRecordedFrom(port)
	if err != nil {
		t.Fatal(err)
	}
	if rf.Pin == nil || rf.Pin.NowMS != pin.Default().NowMS || rf.Pin.Seed != pin.Default().Seed {
		t.Fatalf("recorded-from pin = %#v", rf.Pin)
	}
	got := readCases(t, port)
	if v, ok := numeric(got["now"].Result()); !ok || v != 1700000000000 {
		t.Fatalf("now = %#v", got["now"].Result())
	}
	if v, ok := got["iso"].Result().(string); !ok || v != "2023-11-14T22:13:20.000Z" {
		t.Fatalf("iso = %#v", got["iso"].Result())
	}
	if _, ok := numeric(got["rand"].Result()); !ok {
		t.Fatalf("rand = %#v", got["rand"].Result())
	}

	// 不带参数再录制：沿用 recorded-from.json 保存的固定时钟。
	opts.PinClock = false
	if _, err := Record(port, opts); err != nil {
		t.Fatal(err)
	}
	rf, err = readRecordedFrom(port)
	if err != nil {
		t.Fatal(err)
	}
	if rf.Pin == nil {
		t.Fatal("重新录制不应丢掉已保存的 --pin-clock")
	}

	// --no-pin-clock 清除它；Math.random() 两次运行不同，成为通配。
	opts.NoPinClock = true
	cleared, err := Record(port, opts)
	if err != nil {
		t.Fatal(err)
	}
	rf, err = readRecordedFrom(port)
	if err != nil {
		t.Fatal(err)
	}
	if rf.Pin != nil {
		t.Fatalf("--no-pin-clock 后 pin = %#v", rf.Pin)
	}
	if cleared.Wildcards == 0 {
		t.Fatal("没有固定种子时 Math.random() 应两次不同")
	}
}

func TestRecordPinClockTypeScript(t *testing.T) {
	node := nodeBin(t)
	if err := exec.Command(node, "--experimental-strip-types", "--eval", "1").Run(); err != nil {
		t.Skip("node 不支持 --experimental-strip-types")
	}
	root := t.TempDir()
	writeSource(t, root, "clockmod.ts", `export function now(): number { return Date.now(); }
export function iso(): string { return new Date().toISOString(); }
export function rand(): number { return Math.random(); }
`)
	port := writePortManifest(t, root, model.Ts, "clockmod", "clockmod.ts", []model.Func{
		{Name: "now", GoName: "Now", Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
		{Name: "iso", GoName: "Iso", Results: []model.Type{{Kind: model.String}}, Fallible: true},
		{Name: "rand", GoName: "Rand", Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
	})
	res, err := Record(port, RecordOptions{Runs: 2, Count: 5, Timeout: 30 * time.Second, Node: node, PinClock: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Wildcards != 0 {
		t.Fatalf("TypeScript 固定时钟后仍有通配：%v", res.Unstable)
	}
	got := readCases(t, port)
	if v, ok := numeric(got["now"].Result()); !ok || v != 1700000000000 {
		t.Fatalf("now = %#v", got["now"].Result())
	}
	if v, ok := got["iso"].Result().(string); !ok || v != "2023-11-14T22:13:20.000Z" {
		t.Fatalf("iso = %#v", got["iso"].Result())
	}
}

func TestRecordPinClockRejectsUnsupportedLanguages(t *testing.T) {
	root := t.TempDir()
	port := writePortManifest(t, root, model.Java, "mod", "Mod.java", []model.Func{
		{Name: "f", GoName: "F", Results: []model.Type{{Kind: model.Int}}, Fallible: true},
	})
	_, err := Record(port, RecordOptions{Runs: 2, Timeout: 10 * time.Second, PinClock: true})
	if err == nil || !strings.Contains(err.Error(), "只支持 Python 和 Node/JS/TS") || !strings.Contains(err.Error(), "java") {
		t.Fatalf("Java --pin-clock 错误 = %v", err)
	}
	_, err = Record(port, RecordOptions{Runs: 2, Timeout: 10 * time.Second, PinClock: true, NoPinClock: true})
	if err == nil || !strings.Contains(err.Error(), "不能同时") {
		t.Fatalf("冲突标志错误 = %v", err)
	}
	// 已保存的 pin 遇到不支持的语言也要报错，而不是静默忽略。
	m := model.Manifest{Lang: model.Java}
	_, err = resolveRecordPin(m, model.RecordedFrom{Pin: pin.Default()}, true, RecordOptions{})
	if err == nil || !strings.Contains(err.Error(), "已保存 --pin-clock") || !strings.Contains(err.Error(), "java") {
		t.Fatalf("Java 已保存 pin 错误 = %v", err)
	}
}

func TestRecordFromTests(t *testing.T) {
	python3(t)
	root := t.TempDir()
	writeSource(t, root, "harvestmod.py", `def add(a, b=0):
    return a + b


def label(name):
    return "hi " + name
`)
	writeSource(t, root, "tests/test_harvest.py", `from harvestmod import add, label as lab


def test_calls():
    assert add(12345, 67890) == 80135
    assert add(-1) == -1
    assert lab("harvested") == "hi harvested"


def helper():
    add(1, 2)
`)
	port := writePortManifest(t, root, model.Python, "harvestmod", "harvestmod.py", []model.Func{
		{Name: "add", GoName: "Add", Params: []model.Param{
			{Name: "a", Type: model.Type{Kind: model.Int}},
			{Name: "b", Type: model.Type{Kind: model.Int}, HasDefault: true},
		}, Results: []model.Type{{Kind: model.Int}}, Fallible: true},
		{Name: "label", GoName: "Label", Params: []model.Param{
			{Name: "name", Type: model.Type{Kind: model.String}},
		}, Results: []model.Type{{Kind: model.String}}, Fallible: true},
	})
	res, err := Record(port, RecordOptions{Runs: 2, Count: 1, FromTests: true, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if res.FromTests != 3 || res.TestFiles != 1 {
		t.Fatalf("from-tests = %d/%d", res.FromTests, res.TestFiles)
	}
	got := readCases(t, port)
	var addCalls [][]any
	for _, rec := range readCaseList(t, port) {
		if rec.Fn == "add" {
			args := make([]any, len(rec.Args))
			for i, a := range rec.Args {
				args[i] = cases.Normalize(a)
			}
			addCalls = append(addCalls, args)
		}
	}
	want := map[string]bool{
		"[12345 67890]": false,
		"[-1 0]":        false,
	}
	for _, args := range addCalls {
		key := fmt.Sprint(args)
		if _, ok := want[key]; ok {
			want[key] = true
		}
	}
	for key, found := range want {
		if !found {
			t.Fatalf("缺少测试调用 %s；实际 %v", key, addCalls)
		}
	}
	if v, ok := got["label"].Result().(string); !ok || v != "hi harvested" {
		t.Fatalf("label = %#v", got["label"].Result())
	}
}

func TestRecordFromTestsFindsNothing(t *testing.T) {
	python3(t)
	root := t.TempDir()
	writeSource(t, root, "nomod.py", `def add(a, b):
    return a + b
`)
	writeSource(t, root, "test_nomod.py", `from nomod import add


def test_variable():
    value = 1
    add(value, 2)
`)
	port := writePortManifest(t, root, model.Python, "nomod", "nomod.py", []model.Func{
		{Name: "add", GoName: "Add", Params: []model.Param{
			{Name: "a", Type: model.Type{Kind: model.Int}},
			{Name: "b", Type: model.Type{Kind: model.Int}},
		}, Results: []model.Type{{Kind: model.Int}}, Fallible: true},
	})
	_, err := Record(port, RecordOptions{Runs: 2, Count: 1, FromTests: true, Timeout: 30 * time.Second})
	if err == nil || !strings.Contains(err.Error(), "--from-tests") || !strings.Contains(err.Error(), "字面量") {
		t.Fatalf("没有字面量调用时错误 = %v", err)
	}
}

func TestRecordFromTestsTSRequiresCommand(t *testing.T) {
	root := t.TempDir()
	port := writePortManifest(t, root, model.Ts, "mod", "mod.ts", []model.Func{
		{Name: "f", GoName: "F", Results: []model.Type{{Kind: model.Int}}, Fallible: true},
	})
	_, err := Record(port, RecordOptions{Runs: 2, Count: 1, FromTests: true, Timeout: 10 * time.Second})
	if err == nil || !strings.Contains(err.Error(), "需要测试命令") {
		t.Fatalf("TS --from-tests 缺少命令的错误 = %v", err)
	}
}

func TestRecordFromTestsRejectsOtherLanguages(t *testing.T) {
	root := t.TempDir()
	port := writePortManifest(t, root, model.Java, "mod", "Mod.java", []model.Func{
		{Name: "f", GoName: "F", Results: []model.Type{{Kind: model.Int}}, Fallible: true},
	})
	_, err := Record(port, RecordOptions{Runs: 2, Count: 1, FromTests: true, TestCommand: []string{"true"}, Timeout: 10 * time.Second})
	if err == nil || !strings.Contains(err.Error(), "只支持 TS/JS 与 Python") {
		t.Fatalf("Java --from-tests 错误 = %v", err)
	}
}

// diff 回放 Go 端口时也应把 recorded-from 的固定时钟/种子放进环境，
// 让端口能读到和录制时相同的值。
func TestDiffAppliesPinEnv(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "mod.py", "def env_now():\n    return ''\n")
	port := t.TempDir()
	m := model.Manifest{
		Lang:       model.Python,
		Root:       root,
		Unit:       "mod.py",
		SourceRoot: root,
		Module:     "mod",
		Package:    "envtest",
		GoModule:   "golang-anything.local/envtest",
		Functions: []model.Func{
			{Name: "env_now", GoName: "EnvNow", Results: []model.Type{{Kind: model.String}}, Fallible: true},
		},
	}
	if err := WriteManifest(port, m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "go.mod"), []byte("module golang-anything.local/envtest\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(`package envtest

import "os"

func EnvNow() (string, error) {
	return os.Getenv("GOLANG_ANYTHING_NOW_MS"), nil
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "cases.jsonl"), []byte(`{"fn":"env_now","args":[],"ok":"1700000000000"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcHash, err := SourceHash(m)
	if err != nil {
		t.Fatal(err)
	}
	rf, err := json.Marshal(model.RecordedFrom{
		Schema:     "golang-anything/recorded-from@1",
		Lang:       model.Python,
		Unit:       "mod.py",
		SourceHash: srcHash,
		Cases:      1,
		Pin:        pin.Default(),
		RecordedAt: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "recorded-from.json"), rf, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := DiffWith(port, 0, false, false)
	if err != nil {
		t.Fatalf("diff: %v\n%s", err, res.Output)
	}
	if res.Cases != 1 || res.Passed != 1 || res.Failed != 0 {
		t.Fatalf("diff = %+v\n%s", res, res.Output)
	}
}

// record 的 Java 源码扫描跳过被忽略的生成源码。
func TestJavaSourcesRespectsIgnoreRules(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("gen/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, text := range map[string]string{
		"src/A.java":        "class A {}\n",
		"gen/Gen.java":      "class Gen {}\n",
		"build/B.java":      "class B {}\n",
		"src/Notes.txt":     "not java\n",
		"src/nested/C.java": "class C {}\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := javaSources(root)
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, p := range got {
		rel, _ := filepath.Rel(root, p)
		rels = append(rels, filepath.ToSlash(rel))
	}
	want := "src/A.java,src/nested/C.java"
	if strings.Join(rels, ",") != want {
		t.Fatalf("sources = %v, want %s", rels, want)
	}
}

// TS/JS 的默认参数在录制时展开：省略的尾参用原始默认值补全，cases.jsonl
// 保存实际生效的调用，Go 回放才能得到相同结果。
func TestRecordExpandsTSDefaults(t *testing.T) {
	nodeBin(t)
	root := t.TempDir()
	writeSource(t, root, "defmod.ts", `export function add(a: number, b: number = 40): number {
  return a + b;
}
`)
	port := writePortManifest(t, root, model.Ts, "defmod", "defmod.ts", []model.Func{
		{Name: "add", GoName: "Add", Params: []model.Param{
			{Name: "a", Type: model.Type{Kind: model.Float64}},
			{Name: "b", Type: model.Type{Kind: model.Float64}, HasDefault: true, Default: "40"},
		}, Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
	})
	if _, err := Record(port, RecordOptions{Runs: 2, Count: 2, Timeout: 60 * time.Second}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rec := range readCaseList(t, port) {
		if rec.Fn != "add" || len(rec.Args) != 2 {
			continue
		}
		if b, ok := numeric(cases.Normalize(rec.Args[1])); ok && b == 40 {
			found = true
		}
	}
	if !found {
		t.Fatalf("没有展开默认值 40 的用例：%+v", readCaseList(t, port))
	}
}

// 无法还原的默认值（名字、调用）不生成省略参数的用例，避免录制一条
// 回放时必然不同的调用。
func TestDropUnknownDefaultCalls(t *testing.T) {
	fns := []model.Func{{
		Name: "f",
		Params: []model.Param{
			{Name: "a", Type: model.Type{Kind: model.Float64}},
			{Name: "b", Type: model.Type{Kind: model.Float64}, HasDefault: true},
		},
	}}
	calls := []cases.Call{
		{Fn: "f", Args: []any{float64(0), float64(0)}},
		{Fn: "f", Args: []any{float64(0)}},
		{Fn: "g", Args: []any{float64(0)}},
	}
	got := dropUnknownDefaultCalls(calls, fns)
	if len(got) != 2 {
		t.Fatalf("calls = %+v, want 2", got)
	}
	for _, c := range got {
		if c.Fn == "f" && len(c.Args) == 1 {
			t.Fatalf("省略未知默认值的调用未被去掉：%+v", got)
		}
	}
}

// record --sandbox 必须真的把原程序放进沙箱：同一份会写仓库的 Python 源码，
// 不加 --sandbox 能写成，加了必须被拒绝且仓库里没有文件。
func TestRecordSandboxRunsDriver(t *testing.T) {
	if _, err := sandbox.Tool(); err != nil {
		t.Skip(err)
	}
	python := pythonBin("")
	src := `import os
HERE = os.path.dirname(os.path.abspath(__file__))

def try_write() -> str:
    with open(os.path.join(HERE, "written.txt"), "w") as f:
        f.write("x")
    return "ok"
`
	root := t.TempDir()
	writeSource(t, root, "mod.py", src)
	mk := func(name string) string {
		port := writePortManifest(t, root, model.Python, "mod", "mod.py", []model.Func{{
			Name: "try_write", GoName: "TryWrite", Results: []model.Type{{Kind: model.String}}, Fallible: true,
		}})
		return port
	}
	// 反证：不加 --sandbox，函数能写仓库。
	plain := mk("plain")
	if _, err := Record(plain, RecordOptions{Runs: 2, Count: 1, Timeout: 30 * time.Second, Python: python}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "written.txt")); err != nil {
		t.Fatalf("不加沙箱时应该写成仓库文件：%v", err)
	}
	_ = os.Remove(filepath.Join(root, "written.txt"))
	// 加 --sandbox：仓库只读，写入失败；录制记录到 PermissionError 类错误。
	sandboxed := mk("sandboxed")
	if _, err := Record(sandboxed, RecordOptions{Runs: 2, Count: 1, Timeout: 30 * time.Second, Python: python, Sandbox: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "written.txt")); !os.IsNotExist(err) {
		t.Fatalf("沙箱内不应写成仓库文件：%v", err)
	}
	recs := readCaseList(t, sandboxed)
	found := false
	for _, rec := range recs {
		if rec.Fn != "try_write" {
			continue
		}
		found = true
		if rec.Err == nil {
			t.Fatalf("沙箱内写入应失败：%+v", rec)
		}
		msg := strings.ToLower(*rec.Err)
		// macOS sandbox-exec 报 Operation not permitted；Linux bwrap 的只读挂载报
		// EROFS（Read-only file system）。两者都是拒绝。
		if !strings.Contains(msg, "permission") && !strings.Contains(msg, "not permitted") &&
			!strings.Contains(msg, "denied") && !strings.Contains(msg, "operation not") &&
			!strings.Contains(msg, "read-only") {
			t.Fatalf("沙箱错误不像拒绝：%q", *rec.Err)
		}
	}
	if !found {
		t.Fatalf("没有录制 try_write：%+v", recs)
	}
}

// alignDropped 按 fn+参数 对齐各次运行的录制；缺的用例不写出。
func TestAlignDropped(t *testing.T) {
	mk := func(args ...any) cases.Recorded { return cases.Recorded{Fn: "add", Args: args, OK: []byte("1")} }
	calls := []cases.Call{{Fn: "add", Args: []any{1}}, {Fn: "add", Args: []any{2}}, {Fn: "add", Args: []any{3}}}
	runs := [][]cases.Recorded{
		{mk(1), mk(3)},
		{mk(3), mk(1)},
	}
	kept, aligned, err := alignDropped(calls, runs)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 || fmt.Sprint(kept[0].Args) != "[1]" || fmt.Sprint(kept[1].Args) != "[3]" {
		t.Fatalf("kept = %+v", kept)
	}
	for _, run := range aligned {
		if len(run) != 2 || fmt.Sprint(run[0].Args) != "[1]" || fmt.Sprint(run[1].Args) != "[3]" {
			t.Fatalf("aligned = %+v", aligned)
		}
	}
}

func TestRecordWritesToleranceAndGateChecksIt(t *testing.T) {
	python3(t)
	root := t.TempDir()
	writeSource(t, root, "halfmod.py", "def half(x: float) -> float:\n    return x / 2\n")
	port := writePortManifest(t, root, model.Python, "halfmod", "halfmod.py", []model.Func{
		{Name: "half", GoName: "Half", Params: []model.Param{{Name: "x", Type: model.Type{Kind: model.Float64}}},
			Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
	})
	if err := os.WriteFile(filepath.Join(port, "port.go"),
		[]byte("package mod\n\nfunc Half(x float64) (float64, error) { return x / 2, nil }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(port, RecordOptions{Runs: 2, Count: 4, Timeout: 30 * time.Second, FloatTolerance: 0.001}); err != nil {
		t.Fatal(err)
	}
	m, err := ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	if m.FloatTolerance == nil || *m.FloatTolerance != 0.001 {
		t.Fatalf("manifest float_tolerance = %v", m.FloatTolerance)
	}
	if c := recordingCheck(port, m); !c.Passed {
		t.Fatalf("刚录制的端口 recording 检查失败：%s", c.Detail)
	}

	// 录制之后把容差放宽：比较会放过差异，recording 必须拒绝。
	loose := 0.9
	m.FloatTolerance = &loose
	if err := WriteManifest(port, m); err != nil {
		t.Fatal(err)
	}
	if c := recordingCheck(port, m); c.Passed {
		t.Fatal("容差被放宽后 recording 检查仍通过")
	}
}

func TestRecordingCheckRejectsChangedKeyOrderSetting(t *testing.T) {
	python3(t)
	root := t.TempDir()
	writeSource(t, root, "idmod.py", "def ident(x: int) -> int:\n    return x\n")
	port := writePortManifest(t, root, model.Python, "idmod", "idmod.py", []model.Func{
		{Name: "ident", GoName: "Ident", Params: []model.Param{{Name: "x", Type: model.Type{Kind: model.Int}}},
			Results: []model.Type{{Kind: model.Int}}, Fallible: true},
	})
	if err := os.WriteFile(filepath.Join(port, "port.go"),
		[]byte("package mod\n\nfunc Ident(x int64) (int64, error) { return x, nil }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(port, RecordOptions{Runs: 2, Count: 4, Timeout: 30 * time.Second}); err != nil {
		t.Fatal(err)
	}
	m, err := ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	if c := recordingCheck(port, m); !c.Passed {
		t.Fatalf("刚录制的端口 recording 检查失败：%s", c.Detail)
	}
	m.IgnoreKeyOrder = true
	if err := WriteManifest(port, m); err != nil {
		t.Fatal(err)
	}
	if c := recordingCheck(port, m); c.Passed {
		t.Fatal("比较设置被改动后 recording 检查仍通过")
	}
}

func TestRecordingCheckAllowsLegacyMark(t *testing.T) {
	python3(t)
	root := t.TempDir()
	writeSource(t, root, "idmod.py", "def ident(x: int) -> int:\n    return x\n")
	port := writePortManifest(t, root, model.Python, "idmod", "idmod.py", []model.Func{
		{Name: "ident", GoName: "Ident", Params: []model.Param{{Name: "x", Type: model.Type{Kind: model.Int}}},
			Results: []model.Type{{Kind: model.Int}}, Fallible: true},
	})
	if err := os.WriteFile(filepath.Join(port, "port.go"),
		[]byte("package mod\n\nfunc Ident(x int64) (int64, error) { return x, nil }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(port, RecordOptions{Runs: 2, Count: 4, Timeout: 30 * time.Second}); err != nil {
		t.Fatal(err)
	}
	// 没有指纹就等于没有录制：默认必须失败，否则删掉 recorded-from.json 就能关掉检查。
	if err := os.Remove(filepath.Join(port, RecordedFromFile)); err != nil {
		t.Fatal(err)
	}
	m, err := ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	if c := recordingCheck(port, m); c.Passed {
		t.Fatal("缺 recorded-from.json 且未标 legacy_recording 时 recording 检查仍通过")
	}
	// rust 的 legacy_recording：旧录制按现状使用，gate 在 notes 里写明。
	m.LegacyRecording = true
	if c := recordingCheck(port, m); !c.Passed {
		t.Fatalf("标了 legacy_recording 仍失败：%s", c.Detail)
	}
}

func TestFindRecordedSecrets(t *testing.T) {
	cases := `{"fn":"token","args":[],"ok":"abc12345"}` + "\n" +
		`{"fn":"other","args":["abc12345"],"ok":1}` + "\n" +
		`{"fn":"escaped","ok":"a\u003cbcdefg"}` + "\n"
	env := []string{
		"API_TOKEN=abc12345",
		"SHORT_TOKEN=abc",
		"PUBLIC_VALUE=abcdefgh",
		"ESCAPE_SECRET=a<bcdefg",
	}
	found := findRecordedSecrets(cases, env)
	byName := map[string][]string{}
	for _, f := range found {
		byName[f.Name] = f.Functions
	}
	if !reflect.DeepEqual(byName["API_TOKEN"], []string{"token", "other"}) {
		t.Fatalf("API_TOKEN = %+v", byName["API_TOKEN"])
	}
	if !reflect.DeepEqual(byName["ESCAPE_SECRET"], []string{"escaped"}) {
		t.Fatalf("ESCAPE_SECRET = %+v", byName["ESCAPE_SECRET"])
	}
	if _, ok := byName["SHORT_TOKEN"]; ok {
		t.Fatal("短值不应算秘密")
	}
	if _, ok := byName["PUBLIC_VALUE"]; ok {
		t.Fatal("名字不像秘密的变量不应被扫描")
	}
}

// cases.jsonl 要提交：函数返回秘密环境变量时 record 必须拒绝，且不泄漏值。
func TestRecordRefusesEnvironmentSecrets(t *testing.T) {
	python3(t)
	root := t.TempDir()
	writeSource(t, root, "envmod.py", `import os


def token() -> str:
    return os.environ.get("API_TOKEN", "")
`)
	mk := func() string {
		return writePortManifest(t, root, model.Python, "envmod", "envmod.py", []model.Func{{
			Name: "token", GoName: "Token", Results: []model.Type{{Kind: model.String}}, Fallible: true,
		}})
	}
	opts := RecordOptions{Runs: 2, Count: 2, Timeout: 30 * time.Second}

	t.Setenv("API_TOKEN", "")
	clean := mk()
	if _, err := Record(clean, opts); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(clean, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	// 新端口：秘密出现在录制里 → 拒绝并删除新录制。
	t.Setenv("API_TOKEN", "supersecretvalue123")
	dirty := mk()
	_, err = Record(dirty, opts)
	if err == nil {
		t.Fatal("record 接受了含秘密的录制")
	}
	if strings.Contains(err.Error(), "supersecretvalue123") {
		t.Fatalf("错误泄漏了秘密值：%v", err)
	}
	if !strings.Contains(err.Error(), "API_TOKEN") {
		t.Fatalf("错误没有点名变量：%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dirty, "cases.jsonl")); !os.IsNotExist(statErr) {
		t.Fatalf("含秘密的新录制没有被删除：%v", statErr)
	}

	// 旧录制不含秘密：拒绝时放回去。
	if _, err := Record(clean, opts); err == nil {
		t.Fatal("record 接受了含秘密的录制")
	}
	after, err := os.ReadFile(filepath.Join(clean, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("旧录制没有恢复：\n%s", after)
	}
}

// fuzz --keep 追加的用例也必须拒绝秘密环境变量；现有录制不动。
func TestKeepRefusesEnvironmentSecrets(t *testing.T) {
	dir := t.TempDir()
	casesPath := filepath.Join(dir, "cases.jsonl")
	if err := os.WriteFile(casesPath, []byte(`{"fn":"token","args":[],"ok":"old"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("API_TOKEN", "supersecretvalue123")
	lines := []string{`{"fn":"token","args":[],"ok":"supersecretvalue123"}`}
	if _, err := appendCaseLines(dir, lines); err == nil {
		t.Fatal("追加了含秘密的用例")
	} else if strings.Contains(err.Error(), "supersecretvalue123") {
		t.Fatalf("错误泄漏了秘密值：%v", err)
	}
	body, err := os.ReadFile(casesPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"fn":"token","args":[],"ok":"old"}`+"\n" {
		t.Fatalf("现有录制被改动：%s", body)
	}
}
