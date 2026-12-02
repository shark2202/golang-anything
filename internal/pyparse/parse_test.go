package pyparse

import (
	"testing"

	"golang-anything/internal/model"
)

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
	if fn := unit.Funcs[1]; !fn.Async || fn.Kept != "" {
		t.Fatalf("async function = %+v", fn)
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
	if gen := unit.Funcs[byName["gen"]]; !gen.Generator || gen.Kept != "" || len(gen.Results) != 1 || gen.Results[0].Kind != model.Stream {
		t.Errorf("generator = %+v", gen)
	}
	if unit.Funcs[byName["plain"]].Results[0].String() != "any" {
		t.Errorf("unannotated return = %s", unit.Funcs[byName["plain"]].Results[0])
	}
}

func TestParseRisks(t *testing.T) {
	src := `import re


def f(x):
    if isinstance(x, str):
        return re.sub(r"(?=a)b", "b", x)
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

// 字面量正则只有真的需要 RE2 之外的特性才算 regex-syntax；普通模式不报，
// 变量模式报 dynamic-regex。这与 rust-anything 的 AST 判断一致。
func TestRegexLiteralOnlyWhenFancy(t *testing.T) {
	plain := Parse("plain.py", []byte("import re\ndef f(s):\n    return re.sub(\"a+\", \"b\", s)\n"))
	for _, r := range plain.Risks {
		if r.Title == "Go regexp 缺少的正则特性" || r.Title == "动态正则" {
			t.Fatalf("plain literal flagged: %+v", plain.Risks)
		}
	}
	dynamic := Parse("dyn.py", []byte("import re\ndef f(p, s):\n    return re.sub(p, \"b\", s)\n"))
	found := false
	for _, r := range dynamic.Risks {
		if r.Title == "动态正则" {
			found = true
		}
	}
	if !found {
		t.Fatalf("computed pattern not flagged: %+v", dynamic.Risks)
	}
}

// 字符串（含三引号、f-string、raw）里的关键字不是代码；re.* 调用只在
// 真正的调用位置计数，模式仍按字面量判定。
func TestPythonStringsAreNotCode(t *testing.T) {
	src := `s = "eval( raise try async yield isinstance( [1:2] re.compile('x')"
t = '''eval( raise try
def fake(x):
    return x
'''
u = f"{s} eval( raise"
v = r"raise try"

def f(s: str) -> str:
    return re.sub("a+", "b", s)

def g(s: str) -> str:
    return re.sub(r"(?<=a)b", "b", s)

def h(p: str, s: str) -> str:
    return re.sub(p, "b", s)
`
	unit := Parse("mod.py", []byte(src))
	counts := map[string]int{}
	for _, r := range unit.Risks {
		counts[r.Title] += r.Count
	}
	if counts["Go regexp 缺少的正则特性"] != 1 || counts["动态正则"] != 1 {
		t.Fatalf("regex risks = %+v", unit.Risks)
	}
	for _, title := range []string{"动态代码（eval、exec）", "异常", "异步与 Promise",
		"生成器", "动态类型", "字符串偏移与切片"} {
		if counts[title] != 0 {
			t.Fatalf("%s from a string: %+v", title, unit.Risks)
		}
	}
}

// f-string 的静态文字不是代码，但 `{...}` 替换字段里的调用和运算符是；
// 格式说明（冒号之后）是文本，其中的嵌套字段仍然是代码。rust-anything
// 的 AST 会访问替换表达式。
func TestPythonFStringSubstitutionsAreCode(t *testing.T) {
	src := `import re, time

def f(x, s):
    a = f"clock {time.time()} set {set(x)} re {re.compile('(?=a)b')}"
    b = rf"raw {time.time()} {set(x)}"
    c = f"format {x:>{time.time()}} static time.time() set(x)"
    d = f"nested {f'{time.time()}'}"
    e = f"literal {{time.time()}} set(x)"
    g = "plain time.time() set(x) re.compile('(?=a)b')"
    return a, b, c, d, e, g
`
	unit := Parse("mod.py", []byte(src))
	counts := map[string]int{}
	for _, r := range unit.Risks {
		counts[r.Title] += r.Count
	}
	if counts["时钟与随机数"] != 4 {
		t.Fatalf("clock = %d, want 4: %+v", counts["时钟与随机数"], unit.Risks)
	}
	if counts["哈希迭代顺序"] != 2 {
		t.Fatalf("unordered = %d, want 2: %+v", counts["哈希迭代顺序"], unit.Risks)
	}
	if counts["Go regexp 缺少的正则特性"] != 1 {
		t.Fatalf("regex-syntax = %d, want 1: %+v", counts["Go regexp 缺少的正则特性"], unit.Risks)
	}
}

func TestMoreRisks(t *testing.T) {
	src := `import importlib
import os
import re
import secrets
import threading
import numpy as np


def f(pattern, data: np.ndarray):
    importlib.import_module("x")
    globals()
    re.compile(pattern)
    re.match(r"(?=a)b", data)
    os.urandom(8)
    secrets.token_hex()
    threading.Thread(target=print)
    Class.attr = 1
    return set(data), time.time()
`
	unit := Parse("mod.py", []byte(src))
	titles := map[string]bool{}
	for _, r := range unit.Risks {
		titles[r.Title] = true
	}
	for _, want := range []string{
		"动态代码（eval、exec）", "反射与原型", "动态正则",
		"Go regexp 缺少的正则特性", "时钟与随机数", "并发",
		"哈希迭代顺序", "运行时修改代码", "数组参数",
	} {
		if !titles[want] {
			t.Fatalf("risks missing %q: %+v", want, unit.Risks)
		}
	}
}

func TestSourceRoot(t *testing.T) {
	root := t.TempDir()
	if got := SourceRoot(root, "pkg/mod.py"); got != root {
		t.Fatalf("source root = %q, want %q", got, root)
	}
}

// 正则调用的模式写在下一行时仍按 rust-anything 的 AST 判定：字面量需要
// 环视时是 regex-syntax，变量模式是 dynamic-regex。
func TestMultiLineRegexCallRisk(t *testing.T) {
	src := `import re
def literal(s):
    return re.sub(
        "a(?=b)",
        "c",
        s,
    )

def computed(pattern, s):
    return re.compile(
        pattern,
    )
`
	unit := Parse("mod.py", []byte(src))
	counts := map[string]int{}
	for _, r := range unit.Risks {
		counts[r.Title] += r.Count
	}
	if counts["Go regexp 缺少的正则特性"] != 1 {
		t.Fatalf("regex-syntax count = %d: %+v", counts["Go regexp 缺少的正则特性"], unit.Risks)
	}
	if counts["动态正则"] != 1 {
		t.Fatalf("dynamic-regex count = %d: %+v", counts["动态正则"], unit.Risks)
	}
}
