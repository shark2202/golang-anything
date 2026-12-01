package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"golang-anything/internal/cases"
	"golang-anything/internal/proc"
)

func testNumber(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return -1
}

// record --from-tests -- <command> 的标志解析必须把 `--` 之后的命令原样交给捕获，
// 不能被 reorder 吃掉。测试用一个只在 helper 里以变量调用导出函数的测试，静态解析
// 看不到 add 的调用，因此能证明命令真的执行了。
func TestRecordFromTestsCommandFlag(t *testing.T) {
	py, ok := proc.FindPython()
	if !ok {
		t.Skip("python3/python 不可用")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "mod.py"), []byte(`def add(a, b=0):
    return a + b
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "tests", "test_mod.py"), []byte(`import unittest

from mod import add


def helper(value):
    return add(value, 2)


class ModTest(unittest.TestCase):
    def test_helper(self):
        self.assertEqual(helper(41), 43)
`), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(t.TempDir(), "mod")
	if code := run(t, "bridge", repo, "mod.py", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	if code := run(t, "record", port, "--count", "0", "--from-tests", "--",
		py, "-m", "unittest", "discover", "-s", "tests", "-p", "test_*.py"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	f, err := os.Open(filepath.Join(port, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	recs, err := cases.ReadRecorded(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rec := range recs {
		if rec.Fn == "add" && len(rec.Args) == 2 &&
			testNumber(rec.Args[0]) == 41 && testNumber(rec.Args[1]) == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("cases.jsonl 缺少测试命令捕获的 add(41, 2)：%+v", recs)
	}
	if code := run(t, "record", port, "--", py, "-c", "pass"); code != 2 {
		t.Fatalf("没有 --from-tests 的命令退出码 = %d，期望 2", code)
	}
}
