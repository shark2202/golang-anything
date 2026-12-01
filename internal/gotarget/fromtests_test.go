package gotarget

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

func TestCaptureRunsTestCommand(t *testing.T) {
	py, ok := proc.FindPython()
	if !ok {
		t.Skip("python3/python 不可用")
	}
	root := t.TempDir()
	writeSource(t, root, "harvestmod.py", `def add(a, b=0):
    return a + b


def label(name):
    return "hi " + name
`)
	writeSource(t, root, "tests/test_capture.py", `import unittest

from harvestmod import add, label


def call_add(value):
    return add(value, 2)


class CaptureTest(unittest.TestCase):
    def test_calls(self):
        value = 12345 + 1
        self.assertEqual(call_add(value), 12348)
        self.assertEqual(label("harvested"), "hi harvested")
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
	cap, err := Capture(port, []string{py, "-m", "unittest", "discover", "-s", "tests", "-p", "test_*.py"}, 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !cap.TestsPassed {
		t.Fatal("测试应当通过")
	}
	calls, err := cases.ReadCalls(cap.Inputs)
	if err != nil {
		t.Fatal(err)
	}
	var addArgs [][]any
	for _, call := range calls {
		if call.Fn == "add" {
			addArgs = append(addArgs, call.Args)
		}
	}
	if len(addArgs) != 1 {
		t.Fatalf("add 调用 = %v（inputs=%s）", addArgs, readText(t, cap.Inputs))
	}
	if got := len(addArgs[0]); got != 2 || !sameNumber(addArgs[0][0], 12346) || !sameNumber(addArgs[0][1], 2) {
		t.Fatalf("add 参数 = %v，期望 [12346 2]；静态解析只能看到 call_add(value)", addArgs[0])
	}
	if cap.PerFunction["add"] != 1 || cap.PerFunction["label"] != 1 {
		t.Fatalf("perFunction = %v", cap.PerFunction)
	}
}

func TestRecordFromTestsRunsCommand(t *testing.T) {
	py, ok := proc.FindPython()
	if !ok {
		t.Skip("python3/python 不可用")
	}
	root := t.TempDir()
	writeSource(t, root, "harvestmod.py", `def add(a, b=0):
    return a + b
`)
	writeSource(t, root, "tests/test_capture.py", `import unittest

from harvestmod import add


def call_add(value):
    return add(value, 2)


class CaptureTest(unittest.TestCase):
    def test_calls(self):
        self.assertEqual(call_add(41), 43)
`)
	port := writePortManifest(t, root, model.Python, "harvestmod", "harvestmod.py", []model.Func{
		{Name: "add", GoName: "Add", Params: []model.Param{
			{Name: "a", Type: model.Type{Kind: model.Int}},
			{Name: "b", Type: model.Type{Kind: model.Int}, HasDefault: true},
		}, Results: []model.Type{{Kind: model.Int}}, Fallible: true},
	})
	res, err := Record(port, RecordOptions{
		Runs: 2, Count: 1, FromTests: true,
		TestCommand: []string{py, "-m", "unittest", "discover", "-s", "tests", "-p", "test_*.py"},
		Timeout:     60 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.TestSource != "command" || res.FromTests != 1 {
		t.Fatalf("res = %+v", res)
	}
	found := false
	for _, rec := range readCaseList(t, port) {
		if rec.Fn != "add" || len(rec.Args) != 2 {
			continue
		}
		if sameNumber(rec.Args[0], 41) && sameNumber(rec.Args[1], 2) {
			found = true
		}
	}
	if !found {
		t.Fatalf("cases.jsonl 缺少测试命令捕获的 add(41, 2)")
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func sameNumber(v any, want int64) bool {
	switch x := v.(type) {
	case int64:
		return x == want
	case int:
		return int64(x) == want
	case float64:
		return x == float64(want)
	case interface{ Int64() (int64, error) }:
		got, err := x.Int64()
		return err == nil && got == want
	}
	return false
}

func TestWithOwnInputs(t *testing.T) {
	dir := t.TempDir()
	own := filepath.Join(dir, "own.jsonl")
	captured := filepath.Join(dir, "captured.jsonl")
	if err := os.WriteFile(own, []byte(`{"fn":"a","args":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(captured, []byte(`{"fn":"b","args":[]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := WithOwnInputs(dir, own, captured)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, WorkDir, "record-inputs.jsonl") {
		t.Fatalf("path = %q", got)
	}
	text, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\"fn\":\"a\",\"args\":[]}\n{\"fn\":\"b\",\"args\":[]}\n"
	if string(text) != want {
		t.Fatalf("combined = %q, want %q", text, want)
	}
	if same, err := WithOwnInputs(dir, "", captured); err != nil || same != captured {
		t.Fatalf("no own = %q %v", same, err)
	}
}
