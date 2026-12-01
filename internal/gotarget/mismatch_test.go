package gotarget

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func TestLocateInFindsTheFirstPath(t *testing.T) {
	expected := map[string]any{"a": []any{int64(1), map[string]any{"b": "x"}}}
	actual := map[string]any{"a": []any{int64(1), map[string]any{"b": "y"}}}
	at := LocateIn(expected, actual)
	if at.Path != "$.a[1].b" || at.Kind != "value" {
		t.Fatalf("at = %+v", at)
	}
	if at.Context == nil || !strings.Contains(at.Context.Expected, "⟨x⟩") {
		t.Fatalf("context = %+v", at.Context)
	}

	at = LocateIn(map[string]any{"a": int64(1)}, map[string]any{})
	if at.Kind != "missing key" || at.Path != "$.a" {
		t.Fatalf("missing = %+v", at)
	}
	at = LocateIn([]any{int64(1), int64(2)}, []any{int64(1)})
	if at.Kind != "length" || at.ExpectedLen != 2 || at.ActualLen != 1 {
		t.Fatalf("length = %+v", at)
	}
}

func TestLocateValueNamesReturnAgainstThrow(t *testing.T) {
	at := LocateValue(map[string]any{"ok": int64(1)}, map[string]any{"error": "Error: boom"})
	if at.Channel != "return vs throw" || at.Kind != "type" {
		t.Fatalf("return vs throw = %+v", at)
	}
	at = LocateValue(
		map[string]any{"error": "TypeError: a"},
		map[string]any{"error": "TypeError: b"},
	)
	if at.Channel != "throw" || at.Kind != "value" {
		t.Fatalf("throw = %+v", at)
	}
	at = LocateValue([]any{map[string]any{"ok": int64(1)}, map[string]any{"ok": int64(2)}}, []any{map[string]any{"ok": int64(1)}, map[string]any{"ok": int64(3)}})
	if at.Channel != "call 1" || at.Path != "$" {
		t.Fatalf("step = %+v", at)
	}
}

func TestGroupMismatchesDropsIndices(t *testing.T) {
	first := At{Channel: "return", Path: "$.items[0].name", Kind: "value"}
	second := At{Channel: "return", Path: "$.items[3].name", Kind: "value"}
	groups := GroupMismatches([]Mismatch{
		{Fn: "f", Expected: "a", Actual: "b", At: &first},
		{Fn: "f", Expected: "c", Actual: "d", At: &second},
		{Fn: "f", Expected: int64(1), Actual: int64(2)},
	})
	if len(groups) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	if groups[0].Cases != 2 || groups[0].Path != "$.items[].name" {
		t.Fatalf("first group = %+v", groups[0])
	}
	if groups[0].Label() == "" {
		t.Fatal("label should not be empty")
	}
}

func TestDiffWritesMismatchesAndAppliesKnownDiffs(t *testing.T) {
	port := t.TempDir()
	m := model.Manifest{
		Lang: model.Python, Root: port, Unit: "unit.py", Package: "p", GoModule: "golang-anything.local/p",
		Functions: []model.Func{{
			Name: "add", GoName: "Add",
			Params:  []model.Param{{Name: "a", Type: model.Type{Kind: model.Int}}},
			Results: []model.Type{{Kind: model.Int}},
		}},
	}
	if err := WriteManifest(port, m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "go.mod"), []byte("module golang-anything.local/p\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte("package p\n\nfunc Add(a int64) int64 { return a + 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "cases.jsonl"), []byte(`{"fn":"add","args":[1],"ok":2}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := DiffWith(port, 0, false, false)
	if err == nil {
		t.Fatal("a differing port should fail")
	}
	if res.Cases != 1 || res.Failed != 1 || len(res.Mismatches) != 1 {
		t.Fatalf("result = %+v", res)
	}
	if res.Mismatches[0].At == nil || res.Mismatches[0].At.Kind != "value" {
		t.Fatalf("mismatch = %+v", res.Mismatches[0])
	}
	if len(res.Groups) != 1 || res.Groups[0].Cases != 1 {
		t.Fatalf("groups = %+v", res.Groups)
	}

	known := `{"fn":"add","args":[1],"actual":3,"reason":"fixed a bug"}` + "\n"
	if err := os.WriteFile(filepath.Join(port, KnownDiffsFile), []byte(known), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = DiffWith(port, 0, false, false)
	if err != nil {
		t.Fatalf("known diff should pass: %v", err)
	}
	if res.Accepted != 1 || res.Failed != 0 || res.Passed != 1 {
		t.Fatalf("result = %+v", res)
	}

	stale := `{"fn":"add","args":[1],"actual":99,"reason":"gone"}` + "\n"
	if err := os.WriteFile(filepath.Join(port, KnownDiffsFile), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = DiffWith(port, 0, false, false)
	if res.Failed != 1 || len(res.StaleKnown) != 1 {
		t.Fatalf("stale result = %+v", res)
	}
	if err == nil {
		t.Fatal("a stale known diff entry should still fail")
	}
}
