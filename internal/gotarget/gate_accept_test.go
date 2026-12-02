package gotarget

import (
	"os"
	"path/filepath"
	"testing"
)

const oneKnownDiff = `{"fn":"f","args":[1],"actual":{"err":"boom"},"reason":"端口抛不同的错"}` + "\n"

// --accept-known-diffs：没点名就新增的 known-diffs 不放过；点名后通过。
func TestKnownDiffsCheck(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, KnownDiffsFile), []byte(oneKnownDiff), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, ok := knownDiffsCheck(dir, 1, 10, GateOptions{}); !ok || c.Passed {
		t.Fatalf("没有点名时 known-diffs 检查 = %+v（ok=%v），期望失败", c, ok)
	}
	said := 1
	c, ok := knownDiffsCheck(dir, 1, 10, GateOptions{AcceptKnownDiffs: &said})
	if !ok || !c.Passed {
		t.Fatalf("--accept-known-diffs 1 后 = %+v（ok=%v），期望通过", c, ok)
	}
	// 超过十分之一的用例被当作 known-diffs 接受：即便条目数被点名，也要再点名一次。
	if c, ok := knownDiffsCheck(dir, 20, 100, GateOptions{AcceptKnownDiffs: &said}); !ok || c.Passed {
		t.Fatalf("20/100 条被接受时 = %+v（ok=%v），期望失败", c, ok)
	}
	// 没有 known-diffs.jsonl 就没有这条检查。
	empty := t.TempDir()
	if _, ok := knownDiffsCheck(empty, 0, 10, GateOptions{}); ok {
		t.Fatal("没有 known-diffs.jsonl 时不应产生检查")
	}
}

// --accept-smaller-recording：录制比上次通过的 gate 少时要失败，点名后通过并说清差多少。
func TestRecordingSizeCheck(t *testing.T) {
	dir := t.TempDir()
	if _, ok := recordingSizeCheck(dir, 5, GateOptions{}); ok {
		t.Fatal("没有基线时不应产生检查")
	}
	if err := saveGateBaseline(dir, gateBaseline{RecordedCases: 100, KnownDiffsAccepted: 2}); err != nil {
		t.Fatal(err)
	}
	if _, ok := recordingSizeCheck(dir, 100, GateOptions{}); ok {
		t.Fatal("录制没有缩水时不应产生检查")
	}
	c, ok := recordingSizeCheck(dir, 50, GateOptions{})
	if !ok || c.Passed {
		t.Fatalf("录制从 100 掉到 50 = %+v（ok=%v），期望失败", c, ok)
	}
	c, ok = recordingSizeCheck(dir, 50, GateOptions{AcceptSmallerRecording: true})
	if !ok || !c.Passed {
		t.Fatalf("--accept-smaller-recording 后 = %+v（ok=%v），期望通过并留说明", c, ok)
	}
	base, ok := readGateBaseline(dir)
	if !ok || base.RecordedCases != 100 || base.KnownDiffsAccepted != 2 {
		t.Fatalf("基线 = %+v（ok=%v）", base, ok)
	}
}
