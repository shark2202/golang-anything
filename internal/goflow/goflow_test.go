package goflow

import (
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
