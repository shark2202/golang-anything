package pyparse

import "testing"

func TestParseExports(t *testing.T) {
	src := `"""Doc."""
__all__ = ["kept", "async_fn"]


def kept(a: int, b: str = "x") -> str:
    return b


def hidden(a):
    return a


async def async_fn() -> None:
    return None


def gen() -> int:
    yield 1
`
	unit := Parse("pkg/mod.py", []byte(src))
	if unit.Module != "pkg.mod" {
		t.Fatalf("module = %q", unit.Module)
	}
	if len(unit.Funcs) != 2 {
		t.Fatalf("got %d functions, want 2: %+v", len(unit.Funcs), unit.Funcs)
	}
	kept := unit.Funcs[0]
	if kept.Name != "kept" || kept.GoName != "Kept" {
		t.Fatalf("first function = %+v", kept)
	}
	if len(kept.Params) != 2 || kept.Params[0].Type.String() != "int" || kept.Params[1].Type.String() != "string" || !kept.Params[1].HasDefault {
		t.Fatalf("params = %+v", kept.Params)
	}
	if len(kept.Results) != 1 || kept.Results[0].String() != "string" {
		t.Fatalf("results = %+v", kept.Results)
	}
	if !kept.Fallible {
		t.Fatal("Python functions are fallible")
	}
	if unit.Funcs[1].Kept != "异步函数" {
		t.Fatalf("async function kept = %q", unit.Funcs[1].Kept)
	}
}

func TestParseInferenceAndGenerators(t *testing.T) {
	src := `def defaults(a, b=1.5, c=None, d=True, e=[], f={}):
    return a


def variadic(*args, **kwargs):
    return args


def keyword_only(a, *, b=1):
    return a + b


def gen():
    yield 1


def plain(x):
    return x
`
	unit := Parse("mod.py", []byte(src))
	byName := map[string]int{}
	for i, fn := range unit.Funcs {
		byName[fn.Name] = i
	}
	defaults := unit.Funcs[byName["defaults"]]
	want := map[string]string{
		"a": "any", "b": "float64", "c": "opt[any]", "d": "bool", "e": "[]any", "f": "map[string]any",
	}
	for _, p := range defaults.Params {
		if want[p.Name] != p.Type.String() {
			t.Errorf("param %s = %s, want %s", p.Name, p.Type, want[p.Name])
		}
	}
	if unit.Funcs[byName["variadic"]].Kept != "可变参数" {
		t.Errorf("variadic kept = %q", unit.Funcs[byName["variadic"]].Kept)
	}
	if unit.Funcs[byName["keyword_only"]].Kept != "仅关键字参数" {
		t.Errorf("keyword-only kept = %q", unit.Funcs[byName["keyword_only"]].Kept)
	}
	if unit.Funcs[byName["gen"]].Kept != "生成器" {
		t.Errorf("generator kept = %q", unit.Funcs[byName["gen"]].Kept)
	}
	if unit.Funcs[byName["plain"]].Results[0].String() != "any" {
		t.Errorf("unannotated return = %s", unit.Funcs[byName["plain"]].Results[0])
	}
}

func TestParseRisks(t *testing.T) {
	src := `import re


def f(x):
    if isinstance(x, str):
        return re.sub("a", "b", x)
    return x
`
	unit := Parse("mod.py", []byte(src))
	titles := map[string]bool{}
	for _, r := range unit.Risks {
		titles[r.Title] = true
	}
	if !titles["动态类型"] || !titles["Go regexp 缺少的正则特性"] {
		t.Fatalf("risks = %+v", unit.Risks)
	}
}

func TestSourceRoot(t *testing.T) {
	root := t.TempDir()
	if got := SourceRoot(root, "pkg/mod.py"); got != root {
		t.Fatalf("source root = %q, want %q", got, root)
	}
}
