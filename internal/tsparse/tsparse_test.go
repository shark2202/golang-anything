package tsparse

import "testing"

func TestPythonExtraction(t *testing.T) {
	src := []byte(`__all__ = ["kept", "async_fn"]

@overload
def kept(a: int, b: str = "x", *args, c=1.5, **kw) -> str:
    return b

def hidden(a):
    return a

async def async_fn() -> None:
    return None

def gen() -> int:
    yield 1

def outer():
    def nested() -> int:
        return 1
`)
	file, err := Parse(Python, src)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if file.HasError() {
		t.Fatal("valid Python reported an error")
	}
	got := file.Python()
	if !got.HasAll || len(got.All) != 2 {
		t.Fatalf("__all__ = %+v", got.All)
	}
	if len(got.Funcs) != 5 {
		t.Fatalf("top-level funcs = %+v", got.Funcs)
	}
	for _, fn := range got.Funcs {
		if fn.Name == "nested" {
			t.Fatal("nested function was treated as top-level")
		}
	}
	kept := got.Funcs[0]
	if kept.Name != "kept" || kept.Line != 4 || kept.Async {
		t.Fatalf("kept = %+v", kept)
	}
	if len(kept.Params) != 5 {
		t.Fatalf("kept params = %+v", kept.Params)
	}
	if p := kept.Params[0]; p.Name != "a" || p.Type != "int" || !p.HasType {
		t.Fatalf("a = %+v", p)
	}
	if p := kept.Params[1]; p.Name != "b" || !p.HasDefault || p.Default != `"x"` {
		t.Fatalf("b = %+v", p)
	}
	if !kept.Params[2].Variadic || !kept.Params[4].Variadic {
		t.Fatalf("splats = %+v", kept.Params)
	}
	if got.Funcs[2].Name != "async_fn" || !got.Funcs[2].Async {
		t.Fatalf("async = %+v", got.Funcs[2])
	}
	if !got.Funcs[3].Generator {
		t.Fatalf("gen = %+v", got.Funcs[3])
	}
}

func TestPythonKeywordAndPositionalSeparators(t *testing.T) {
	src := []byte(`def f(a, b, /, c=1, *, d: int = 2):
    return a
`)
	file, err := Parse(Python, src)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	got := file.Python()
	if len(got.Funcs) != 1 {
		t.Fatalf("funcs = %+v", got.Funcs)
	}
	params := got.Funcs[0].Params
	if len(params) != 5 {
		t.Fatalf("params = %+v", params)
	}
	marker := -1
	for i, p := range params {
		if p.KeywordOnly {
			marker = i
		}
	}
	if marker < 0 || params[marker].Name != "" {
		t.Fatalf("keyword-only marker = %+v", params)
	}
}

func TestJavaExtraction(t *testing.T) {
	src := []byte(`package com.example;
import java.util.List;
public final class Demo {
    private Demo() {}
    @Deprecated
    public static String pad(String s, int n) throws Exception { return s; }
    public static int[] copy(int[] a) { return a; }
    public static String join(String sep, String... parts) { return sep; }
    public static void log(String message) { System.out.println(message); }
    public String instanceOnly(int x) { return ""; }
    public static native int nativeOnly(int x);
    private static void hidden() {}
}
`)
	file, err := Parse(Java, src)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if file.HasError() {
		t.Fatal("valid Java reported an error")
	}
	got := file.Java()
	if got.Package != "com.example" || got.Class != "Demo" || !got.Public {
		t.Fatalf("class = %+v", got)
	}
	if len(got.Funcs) != 7 {
		t.Fatalf("methods = %+v", got.Funcs)
	}
	byName := map[string]Func{}
	for _, fn := range got.Funcs {
		byName[fn.Name] = fn
	}
	pad := byName["pad"]
	if !pad.Static || !pad.Public || len(pad.Params) != 2 || pad.Return != "String" {
		t.Fatalf("pad = %+v", pad)
	}
	if !byName["join"].Params[1].Variadic {
		t.Fatalf("join params = %+v", byName["join"].Params)
	}
	if !byName["nativeOnly"].Native {
		t.Fatalf("nativeOnly = %+v", byName["nativeOnly"])
	}
	if byName["hidden"].Public {
		t.Fatal("private method was marked public")
	}
}

func TestTSExportsAndTypes(t *testing.T) {
	src := []byte(`type Leaf = string | null;
export function f(a: string, b?: number, ...rest: any[]): string { return a; }
export const g = (x: Array<string>): Record<string, number> => ({});
async function later(x: number): Promise<string> { return ""; }
export { later as postponed };
function plain(a: number = 42) { return a; }
module.exports = { plain };
`)
	file, err := Parse(TypeScript, src)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if file.HasError() {
		t.Fatal("valid TypeScript reported an error")
	}
	got := file.TS()
	if got.Aliases["Leaf"] != "string | null" {
		t.Fatalf("aliases = %+v", got.Aliases)
	}
	if len(got.Funcs) != 4 {
		t.Fatalf("funcs = %+v", got.Funcs)
	}
	if len(got.Exports) != 4 {
		t.Fatalf("exports = %+v", got.Exports)
	}
	byLocal := map[string]Func{}
	for _, fn := range got.Funcs {
		byLocal[fn.Name] = fn
	}
	f := byLocal["f"]
	if f.Return != "string" || len(f.Params) != 3 || !f.Params[1].Optional || !f.Params[2].Variadic {
		t.Fatalf("f = %+v", f)
	}
	later := byLocal["later"]
	if !later.Async || later.Return != "Promise<string>" {
		t.Fatalf("later = %+v", later)
	}
	if p := byLocal["plain"].Params[0]; !p.HasDefault || p.Default != "42" {
		t.Fatalf("plain = %+v", byLocal["plain"].Params)
	}
}

func TestTSClasses(t *testing.T) {
	src := []byte(`export class Counter extends Base {
  private n = 0;
  public label: string;
  constructor(start: number, label?: string) { this.n = start; }
  inc(by: number): number { return this.n += by; }
  private secret(): void {}
  static make(): Counter { return new Counter(0); }
  get value(): number { return this.n; }
}
export default class Other {}
`)
	file, err := Parse(TypeScript, src)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	classes := file.TSClasses()
	if len(classes) != 2 {
		t.Fatalf("classes = %+v", classes)
	}
	c := classes[0]
	if c.Name != "Counter" || !c.Extends || c.Default {
		t.Fatalf("class = %+v", c)
	}
	byName := map[string]ClassMember{}
	for _, m := range c.Members {
		byName[m.Name] = m
	}
	if m := byName["constructor"]; m.Kind != "constructor" || len(m.Params) != 2 || !m.Params[1].Optional {
		t.Fatalf("constructor = %+v", m)
	}
	if m := byName["inc"]; m.Kind != "method" || m.Static || m.Hidden || m.Return != "number" {
		t.Fatalf("inc = %+v", m)
	}
	if !byName["secret"].Hidden {
		t.Fatalf("secret = %+v", byName["secret"])
	}
	if !byName["make"].Static {
		t.Fatalf("make = %+v", byName["make"])
	}
	if !byName["value"].Accessor {
		t.Fatalf("value = %+v", byName["value"])
	}
	if m := byName["label"]; m.Kind != "field" || m.Hidden {
		t.Fatalf("label = %+v", m)
	}
	if !byName["n"].Hidden {
		t.Fatalf("n = %+v", byName["n"])
	}
	if !classes[1].Default || classes[1].Name != "Other" {
		t.Fatalf("default class = %+v", classes[1])
	}
}

func TestTSDeclarationSignatures(t *testing.T) {
	src := []byte("export function f(a: string, b: number): boolean;\ndefine();\ndeclare function g(x: number): void;\n")
	file, err := Parse(TypeScript, src)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	got := file.TS()
	byName := map[string]Func{}
	for _, fn := range got.Funcs {
		byName[fn.Name] = fn
	}
	if f, ok := byName["f"]; !ok || len(f.Params) != 2 || f.Return != "boolean" || !f.Native {
		t.Fatalf("f = %+v (all %+v)", f, got.Funcs)
	}
	if g, ok := byName["g"]; !ok || len(g.Params) != 1 || g.Return != "void" {
		t.Fatalf("g = %+v (all %+v)", g, got.Funcs)
	}
	if len(got.Exports) != 1 || got.Exports[0].Name != "f" {
		t.Fatalf("exports = %+v", got.Exports)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		lang Lang
		src  string
	}{
		{Python, "def broken(:\n    return (1\n"},
		{Java, `class A { String s = "x; }`},
		{TypeScript, "const s = `one\ntwo;\n"},
	}
	for _, c := range cases {
		file, err := Parse(c.lang, []byte(c.src))
		if err != nil {
			t.Fatalf("%s: %v", c.lang, err)
		}
		if !file.HasError() {
			t.Errorf("%s: expected HasError", c.lang)
		}
		file.Close()
	}
}
