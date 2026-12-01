package pyparse

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestHarvestTestsFromImports(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "tests/test_slug.py", `import pytest

from textkit.slug import slugify, word_count as wc
import textkit.slug
import textkit.slug as ts

def test_direct():
    assert slugify("Hello, World!", 30) == "hello-world"
    assert wc("a b") == 2
    assert slugify("x", max_length=10) == "x"
    assert slugify("line\nbreak", None)

def test_module_chain():
    assert textkit.slug.slugify("A B", 5) == "a-b"
    assert ts.slugify("C D") == "c-d"

def helper():
    slugify("not-a-test", 3)

@pytest.mark.parametrize("value", ["one", "two"])
def test_parsed(value):
    slugify(value, 3)

def test_not_literal():
    slugify("".join(["a", "b"]), 3)
    slugify(b"bytes", 3)
    slugify(f"{1}", 3)
    slugify(set([1]), 3)
    slugify(*["a"], 3)
`)
	harvest, err := HarvestTests(root, "textkit.slug", []string{"slugify", "word_count"})
	if err != nil {
		t.Fatal(err)
	}
	if len(harvest.Files) != 1 || harvest.Files[0] != "tests/test_slug.py" {
		t.Fatalf("files = %v", harvest.Files)
	}
	want := []TestCall{
		{Fn: "slugify", Args: []any{"Hello, World!", int64(30)}, File: "tests/test_slug.py", Line: 8},
		{Fn: "word_count", Args: []any{"a b"}, File: "tests/test_slug.py", Line: 9},
		{Fn: "slugify", Args: []any{"x"}, Kwargs: map[string]any{"max_length": int64(10)}, File: "tests/test_slug.py", Line: 10},
		{Fn: "slugify", Args: []any{"line\nbreak", nil}, File: "tests/test_slug.py", Line: 11},
		{Fn: "slugify", Args: []any{"A B", int64(5)}, File: "tests/test_slug.py", Line: 14},
		{Fn: "slugify", Args: []any{"C D"}, File: "tests/test_slug.py", Line: 15},
	}
	if len(harvest.Calls) != len(want) {
		t.Fatalf("calls = %+v", harvest.Calls)
	}
	for i := range want {
		if !reflect.DeepEqual(harvest.Calls[i], want[i]) {
			t.Errorf("call %d = %+v, want %+v", i, harvest.Calls[i], want[i])
		}
	}
	if harvest.Skipped != 6 {
		t.Fatalf("skipped = %d, want 6", harvest.Skipped)
	}
}

func TestHarvestTestsRelativeImport(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "pkg/test_slug.py", `from . import slug
from .slug import slugify

def test_module():
    assert slug.slugify("A B", 4) == "a-b"
    assert slugify("C", 4) == "c"
`)
	harvest, err := HarvestTests(root, "pkg.slug", []string{"slugify"})
	if err != nil {
		t.Fatal(err)
	}
	if len(harvest.Calls) != 2 {
		t.Fatalf("calls = %+v", harvest.Calls)
	}
	if harvest.Calls[0].Fn != "slugify" || harvest.Calls[1].Fn != "slugify" {
		t.Fatalf("calls = %+v", harvest.Calls)
	}
}

func TestHarvestTestsIgnoresOtherFilesAndNames(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "test_other.py", `from other.module import slugify

def test_other():
    slugify("not ours", 3)
`)
	writeTestFile(t, root, "notes.py", `from textkit.slug import slugify

def test_hidden():
    slugify("not collected", 3)
`)
	harvest, err := HarvestTests(root, "textkit.slug", []string{"slugify"})
	if err != nil {
		t.Fatal(err)
	}
	if len(harvest.Calls) != 0 || len(harvest.Files) != 0 {
		t.Fatalf("harvest = %+v", harvest)
	}
}

func TestHarvestTestsLiteralForms(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "test_literals.py", `from textkit.slug import render

def test_literals():
    render("plain", 1.5, True, None)
    render([1, "two", (3, 4)], {"k": [5], "n": -6})
    render('single', "double", "日")
    render(raw)
    render(name="kw", count=-7)
`)
	harvest, err := HarvestTests(root, "textkit.slug", []string{"render"})
	if err != nil {
		t.Fatal(err)
	}
	if len(harvest.Calls) != 4 || harvest.Skipped != 1 {
		t.Fatalf("harvest = %+v skipped=%d", harvest.Calls, harvest.Skipped)
	}
	second := harvest.Calls[1]
	wantArgs := []any{
		[]any{int64(1), "two", []any{int64(3), int64(4)}},
		map[string]any{"k": []any{int64(5)}, "n": int64(-6)},
	}
	if !reflect.DeepEqual(second.Args, wantArgs) {
		t.Fatalf("complex args = %#v", second.Args)
	}
	third := harvest.Calls[2]
	if !reflect.DeepEqual(third.Args, []any{"single", "double", "日"}) {
		t.Fatalf("string args = %#v", third.Args)
	}
	fourth := harvest.Calls[3]
	if !reflect.DeepEqual(fourth.Kwargs, map[string]any{"name": "kw", "count": int64(-7)}) {
		t.Fatalf("kwargs = %#v", fourth.Kwargs)
	}
}

func writeTestFile(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 被 .gitignore 隐藏的测试文件不再被静态收集。
func TestHarvestTestsRespectsIgnoreRules(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, ".gitignore", "generated/\n")
	writeTestFile(t, root, "tests/test_keep.py", "from mod import f\ndef test_a():\n    f(1)\n")
	writeTestFile(t, root, "generated/test_drop.py", "from mod import f\ndef test_b():\n    f(2)\n")
	got, err := HarvestTests(root, "mod", []string{"f"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || got.Files[0] != "tests/test_keep.py" {
		t.Fatalf("files = %v", got.Files)
	}
	if len(got.Calls) != 1 || got.Calls[0].Args[0] != int64(1) {
		t.Fatalf("calls = %+v", got.Calls)
	}
}
