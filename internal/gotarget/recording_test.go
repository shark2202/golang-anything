package gotarget

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func TestApplyKnownAcceptsOnlyTheListedResult(t *testing.T) {
	out := &DiffOutcome{
		Total: 3, Passed: 1, Failed: 2,
		Mismatches: []Mismatch{
			{Fn: "f", Args: []any{int64(1)}, Expected: int64(1), Actual: int64(2)},
			{Fn: "f", Args: []any{int64(2)}, Expected: int64(1), Actual: int64(3)},
		},
	}
	entries := []KnownDiff{
		{Fn: "f", Args: []any{int64(1)}, Actual: int64(2), Reason: "fixed a bug"},
		{Fn: "f", Args: []any{int64(3)}, Actual: int64(4), Reason: "gone"},
	}
	ApplyKnown(out, entries)
	if out.Accepted != 1 || out.Passed != 2 || out.Failed != 1 {
		t.Fatalf("outcome = %+v", out)
	}
	if len(out.Mismatches) != 1 || out.Mismatches[0].Args[0] != int64(2) {
		t.Fatalf("remaining = %+v", out.Mismatches)
	}
	if len(out.StaleKnown) != 1 || out.StaleKnown[0].Reason != "gone" {
		t.Fatalf("stale = %+v", out.StaleKnown)
	}
}

func TestKnownDiffsNeedsAReason(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, KnownDiffsFile)
	if err := os.WriteFile(path, []byte(`{"fn":"f","args":[1],"actual":2}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := KnownDiffs(dir)
	if err == nil || !strings.Contains(err.Error(), "reason") {
		t.Fatalf("err = %v", err)
	}
	// A comment and a valid entry are fine.
	if err := os.WriteFile(path, []byte("// comment\n"+`{"fn":"f","args":[1],"actual":2,"reason":"why"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := KnownDiffs(dir)
	if err != nil || len(entries) != 1 || entries[0].Reason != "why" {
		t.Fatalf("entries = %+v err = %v", entries, err)
	}
}

func TestCoverageLineFloorsBelowFull(t *testing.T) {
	if got := CoverageLine(&model.Coverage{Lines: 1000, Reached: 999}); !strings.Contains(got, "99%") {
		t.Fatalf("line = %q", got)
	}
	c := &model.Coverage{
		Lines: 10, Reached: 7,
		Files: []model.CoverageFile{{File: "a.py", Lines: 10, Reached: 7, Missed: "3, 5-6"}},
	}
	got := CoverageLine(c)
	if !strings.Contains(got, "7/10") || !strings.Contains(got, "a.py: 3, 5-6") {
		t.Fatalf("line = %q", got)
	}
	if CoverageLine(nil) != "" || CoverageLine(&model.Coverage{}) != "" {
		t.Fatal("empty coverage should print nothing")
	}
}

func TestNodeCoverageReadsV8Ranges(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "a.js")
	if err := os.WriteFile(file, []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	covDir := t.TempDir()
	abs, err := filepath.Abs(file)
	if err != nil {
		t.Fatal(err)
	}
	report := `{"result":[{"url":"file://` + abs + `","functions":[{"ranges":[{"startOffset":0,"endOffset":5,"count":1}]}]}]}`
	if err := os.WriteFile(filepath.Join(covDir, "1.json"), []byte(report), 0o644); err != nil {
		t.Fatal(err)
	}
	cov := NodeCoverage(covDir, model.Manifest{Root: root, Unit: "a.js"})
	if cov == nil || cov.Lines != 2 || cov.Reached != 1 {
		t.Fatalf("coverage = %+v", cov)
	}
	if len(cov.Files) != 1 || cov.Files[0].Missed != "2" {
		t.Fatalf("files = %+v", cov.Files)
	}
}

func TestTrackAndLastDiff(t *testing.T) {
	dir := t.TempDir()
	for i, port := range []string{"a", "b", "c", "d"} {
		if err := os.WriteFile(filepath.Join(dir, "port.go"), []byte("package p\n// "+port+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		Track(dir, 2, 5)
		if i == 0 {
			passed, total, ok := LastDiff(dir)
			if !ok || passed != 2 || total != 5 {
				t.Fatalf("last = %d/%d %v", passed, total, ok)
			}
		}
	}
	trend := Track(dir, 2, 5)
	if trend == nil || !trend.Stalled {
		t.Fatalf("trend = %+v", trend)
	}
	if err := os.WriteFile(filepath.Join(dir, "port.go"), []byte("package p\n// e\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	trend = Track(dir, 3, 5)
	if trend == nil || trend.Stalled {
		t.Fatalf("trend after a gain = %+v", trend)
	}
}

func TestSaveFingerprintDetectsAChangedOriginal(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "unit.py"), []byte("def f(x):\n    return x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	port := t.TempDir()
	if err := os.WriteFile(filepath.Join(port, "cases.jsonl"), []byte(`{"fn":"f","args":[1],"ok":1}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := model.Manifest{Lang: model.Python, Root: root, Unit: "unit.py"}
	cov := &model.Coverage{Lines: 2, Reached: 1, Files: []model.CoverageFile{{File: "unit.py", Lines: 2, Reached: 1, Missed: "2"}}}
	if err := SaveFingerprint(port, m, cov); err != nil {
		t.Fatal(err)
	}
	if msg := Stale(port, m); msg != "" {
		t.Fatalf("fresh recording reported stale: %q", msg)
	}
	saved := SavedCoverage(port)
	if saved == nil || saved.Reached != 1 || len(saved.Files) != 1 {
		t.Fatalf("saved coverage = %+v", saved)
	}
	if err := os.WriteFile(filepath.Join(root, "unit.py"), []byte("def f(x):\n    return x + 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg := Stale(port, m); msg == "" {
		t.Fatal("changed original should be reported stale")
	}
}

func TestReportFallbackRate(t *testing.T) {
	if got := (PortReport{Cases: 0}).FallbackRate(); got != 0 {
		t.Fatalf("empty rate = %v", got)
	}
	if got := (PortReport{Cases: 4, Fallback: 1}).FallbackRate(); got != 0.25 {
		t.Fatalf("rate = %v", got)
	}
	if Machine() == "" {
		t.Fatal("Machine should not be empty")
	}
}
