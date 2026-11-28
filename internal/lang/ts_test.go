package lang

import (
	"os"
	"testing"

	"golang-anything/internal/model"
)

func TestParseTS(t *testing.T) {
	src, err := os.ReadFile("../../testdata/ts/textkit/slug.ts")
	if err != nil {
		t.Fatal(err)
	}
	unit := parseTS("textkit/slug.ts", src)
	if unit.Lang != model.Ts || unit.Package != "slug" || unit.Module != "textkit/slug" {
		t.Fatalf("unit = %+v", unit)
	}
	byName := map[string]model.Func{}
	for _, fn := range unit.Funcs {
		byName[fn.Name] = fn
	}
	slug := byName["slugify"]
	if len(slug.Params) != 2 || slug.Params[0].Type.String() != "string" || slug.Params[1].Type.String() != "float64" {
		t.Fatalf("slugify params = %+v", slug.Params)
	}
	if len(slug.Results) != 1 || slug.Results[0].String() != "string" || !slug.Fallible {
		t.Fatalf("slugify results = %+v", slug.Results)
	}
	if byName["wordCount"].Results[0].String() != "float64" {
		t.Fatalf("wordCount result = %s", byName["wordCount"].Results[0])
	}
	if byName["truncate"].Params[1].Type.String() != "float64" {
		t.Fatalf("truncate params = %+v", byName["truncate"].Params)
	}
	if len(unit.Risks) == 0 {
		t.Fatal("expected risks")
	}
}

func TestParseTSGenericsAndUnions(t *testing.T) {
	src := []byte(`export function f(a: string, b?: number, ...rest: any[]): string { return a; }
export const g = (x: Array<string>): Record<string, number> => ({});
export function h(cb: (x: number) => void): void {}
export async function later(x: number): Promise<string> { return ""; }
export function gen(): Generator<number> { yield 1; }
`)
	unit := parseTS("mod.ts", src)
	byName := map[string]model.Func{}
	for _, fn := range unit.Funcs {
		byName[fn.Name] = fn
	}
	f := byName["f"]
	if f.Kept != "variadic parameters" {
		t.Fatalf("f kept = %q", f.Kept)
	}
	if f.Params[1].Type.String() != "opt[float64]" {
		t.Fatalf("b type = %s", f.Params[1].Type)
	}
	g := byName["g"]
	if g.Params[0].Type.String() != "[]string" || g.Results[0].String() != "map[string]float64" {
		t.Fatalf("g = %+v", g)
	}
	if byName["h"].Params[0].Type.Opaque == "" {
		t.Fatalf("callback type should be opaque: %s", byName["h"].Params[0].Type)
	}
	if byName["later"].Kept == "" {
		t.Fatal("async function should be kept")
	}
	if byName["gen"].Results[0].Opaque == "" {
		t.Fatal("Generator should be opaque")
	}
}

func TestParseTSCJSAndExportList(t *testing.T) {
	src := []byte(`function add(a: number, b: number): number { return a + b; }
function sub(a: number, b: number): number { return a - b; }
export { add as plus, sub };
`)
	unit := parseTS("mod.js", src)
	if len(unit.Funcs) != 2 {
		t.Fatalf("funcs = %+v", unit.Funcs)
	}
	names := map[string]bool{}
	for _, fn := range unit.Funcs {
		names[fn.Name] = true
	}
	if !names["plus"] || !names["sub"] {
		t.Fatalf("names = %+v", names)
	}
}

func TestParseCJS(t *testing.T) {
	src := []byte(`function add(a: number, b: number): number { return a + b; }
module.exports = { add };
`)
	unit := parseTS("mod.js", src)
	if len(unit.Funcs) != 1 || unit.Funcs[0].Name != "add" {
		t.Fatalf("funcs = %+v", unit.Funcs)
	}
}
