package goflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/analyze"
	"golang-anything/internal/profile"
)

func TestChooseSkipsInternalHotspots(t *testing.T) {
	high := 90.0
	hot := []profile.Hot{
		{Name: "<module>", File: "mod.py"},
		{Name: "<built-in method builtins.print>", File: "~"},
		{Name: "waits", File: "mod.py", ChildPct: &high},
		{Name: "add", File: "mod.py"},
	}
	got := choose(hot, "")
	if got == nil || got.Name != "add" {
		t.Fatalf("choose = %#v", got)
	}
	if choose(hot, "missing") != nil {
		t.Fatal("指定不存在的函数应返回 nil")
	}
}

func TestUnitForFile(t *testing.T) {
	report := analyze.Report{Units: []analyze.UnitReport{{Path: "src/mod.py"}, {Path: "other.py"}}}
	if got := unitForFile(report, "/repo/src/mod.py", "/repo"); got != "src/mod.py" {
		t.Fatalf("unit = %q", got)
	}
	if got := unitForFile(report, "/elsewhere/mod.py", "/repo"); got != "src/mod.py" {
		t.Fatalf("basename unit = %q", got)
	}
}

// --min-cases：不抛错的用例少于门槛时 go 要停下并说清差多少（rust 的 Stage::Thin）。
func TestThinRecording(t *testing.T) {
	if thinRecording(20, 0, 20, "/port", "f") != "" {
		t.Fatal("20 条不抛错、门槛 20 不应停下")
	}
	thin := thinRecording(12, 6, 20, "/port", "f")
	if thin == "" {
		t.Fatal("6 条不抛错、门槛 20 应停下")
	}
	for _, want := range []string{"12", "6", "20", "--min-cases", "f"} {
		if !strings.Contains(thin, want) {
			t.Fatalf("说明 %q 里缺少 %q", thin, want)
		}
	}
	if thinRecording(3, 3, 0, "/port", "f") != "" {
		t.Fatal("--min-cases 0 不应停下")
	}
}

func TestCountCases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cases.jsonl")
	lines := `{"fn":"f","args":[1],"ok":{}}` + "\n" +
		`{"fn":"f","args":[2],"err":"boom"}` + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	total, threw, err := countCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || threw != 1 {
		t.Fatalf("countCases = %d 条、%d 条抛错，期望 2 和 1", total, threw)
	}
}
