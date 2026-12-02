package lang

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"golang-anything/internal/model"
)

func TestScriptOf(t *testing.T) {
	if got := ScriptOf("a.ts", "export const x = 1\n"); got != "export const x = 1\n" {
		t.Fatalf("plain = %q", got)
	}
	sfc := "<template>\n<div/>\n</template>\n<script setup lang=\"ts\">\nimport x from './x'\n</script>\n"
	script := ScriptOf("App.vue", sfc)
	lines := splitLines(script)
	if len(lines) < 5 || lines[4] != "import x from './x'" {
		t.Fatalf("script lines = %#v", lines)
	}
	two := "<script>a</script><script>b</script>"
	got := ScriptOf("App.svelte", two)
	if containsText(got, "ab") {
		t.Fatalf("bodies glued: %q", got)
	}
	if len(splitLines(got)) != 1 {
		t.Fatalf("blocks should stay on one line: %q", got)
	}
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

func containsText(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestPackageSpecAndJoinSource(t *testing.T) {
	cases := map[string]string{
		"yaml":                   "yaml",
		"svelte/compiler":        "svelte",
		"@x18n/core":             "@x18n/core",
		"@x18n/builtins/presets": "@x18n/builtins",
	}
	for in, want := range cases {
		if got := PackageSpec(in); got != want {
			t.Errorf("PackageSpec(%q) = %q, want %q", in, got, want)
		}
	}
	if got := JoinSource("", "a.ts"); got != "a.ts" {
		t.Errorf("JoinSource empty = %q", got)
	}
	if got := JoinSource("src", "a.ts"); got != "src/a.ts" {
		t.Errorf("JoinSource = %q", got)
	}
}

func TestDiscoverWorkspace(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "package.json", `{"name":"demo","dependencies":{"yaml":"1"},"devDependencies":{"jest":"1"}}`)
	writeFile(t, root, "src/a.ts", "export const a = 1\n")
	writeFile(t, root, "src/a.test.ts", "export const t = 1\n")
	writeFile(t, root, "src/App.vue", "<script>export const v = 1</script>\n")
	writeFile(t, root, "src/types.d.ts", "export type X = string\n")
	writeFile(t, root, "vite.config.ts", "export default {}\n")
	writeFile(t, root, "node_modules/x/index.js", "module.exports = 1\n")
	ws, err := DiscoverWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Packages) != 1 || ws.Packages[0].Name != "demo" || ws.Packages[0].SrcRoot != "src" {
		t.Fatalf("packages = %+v", ws.Packages)
	}
	if len(ws.Packages[0].Deps) != 1 || ws.Packages[0].Deps[0] != "yaml" {
		t.Fatalf("deps = %+v", ws.Packages[0].Deps)
	}
	got := map[string]FileKind{}
	for _, f := range ws.Files {
		got[f.Path] = f.Kind
	}
	want := map[string]FileKind{
		"src/a.ts":      FileSource,
		"src/a.test.ts": FileTest,
		"src/App.vue":   FileUI,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("files = %+v, want %+v", got, want)
	}
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPlatformOf(t *testing.T) {
	for _, spec := range []string{
		"stream/web", "util/types", "dns/promises", "fs/promises", "node:fs/promises",
		"tls", "http2", "querystring", "string_decoder", "wasi",
	} {
		if got := PlatformOf(spec); got != PlatformNode {
			t.Errorf("PlatformOf(%q) = %q, want node", spec, got)
		}
	}
	if got := PlatformOf("react/jsx-runtime"); got != "" {
		t.Errorf("react subpath = %q", got)
	}
	if got := PlatformOf("vscode"); got != PlatformEditor {
		t.Errorf("vscode = %q", got)
	}
	if got := PlatformOf("svelte/store"); got != "" {
		t.Errorf("svelte subpath = %q", got)
	}
	if got := PlatformOf("vue"); got != PlatformUI {
		t.Errorf("vue = %q", got)
	}
}

func TestScanTS(t *testing.T) {
	source := "/**\n * Adds.\n */\n" +
		"import { readFile } from 'node:fs'\n" +
		"import type { X } from './types'\n" +
		"export * from './util.js'\n" +
		"export function f(s: string) { return s }\n" +
		"const re = /ab+c/g\n" +
		"const out = 'x'.slice(1)\n" +
		"for (const x of [] ) { while (x) {} }\n"
	facts := ScanTS("a.ts", source)
	var specs []string
	for _, imp := range facts.Imports {
		specs = append(specs, imp.Specifier)
	}
	want := []string{"node:fs", "./types", "./util.js"}
	if !reflect.DeepEqual(specs, want) {
		t.Fatalf("imports = %v, want %v", specs, want)
	}
	if !facts.Imports[1].TypeOnly {
		t.Fatal("type-only import not flagged")
	}
	if !containsPlatform(facts.Platforms, PlatformNode) {
		t.Fatalf("platforms = %v", facts.Platforms)
	}
	if facts.Loops != 2 {
		t.Fatalf("loops = %d, want 2", facts.Loops)
	}
	if facts.Loc != 7 {
		t.Fatalf("loc = %d, want 7", facts.Loc)
	}
	if len(facts.Risks) == 0 {
		t.Fatal("expected per-file risks")
	}
}

func containsPlatform(list []Platform, want Platform) bool {
	for _, p := range list {
		if p == want {
			return true
		}
	}
	return false
}

func TestShapes(t *testing.T) {
	if got := ParseShape("number"); got.String() != "float64" {
		t.Fatalf("ParseShape = %s", got)
	}
	types := LocalTypes("m.ts", []byte("export interface Range { readonly start: number }\nexport type Leaf = string | null\n"))
	if len(types) != 2 || types[0].Name != "Range" || types[0].Alias || types[1].Name != "Leaf" || !types[1].Alias {
		t.Fatalf("types = %+v", types)
	}
	if got := ResolveShape("Leaf", types); got.String() != "opt[string]" {
		t.Fatalf("ResolveShape Leaf = %s", got)
	}
}

func TestDeclaredFunctions(t *testing.T) {
	src := []byte("function hidden(a: number): number { return a }\nexport function shown(b: string): string { return b }\n")
	fns := DeclaredFunctions("m.ts", src)
	var names []string
	for _, f := range fns {
		names = append(names, f.Name)
	}
	if !reflect.DeepEqual(names, []string{"hidden", "shown"}) {
		t.Fatalf("declared = %v", names)
	}
}

func TestExportedClasses(t *testing.T) {
	src := []byte(`export class Counter {
  private n = 0;
  constructor(start: number, label?: string) { this.n = start; }
  inc(by: number): number { return this.n += by; }
  private secret(): void {}
  static make(): Counter { return new Counter(0); }
}
`)
	classes := ExportedClasses("m.ts", src)
	if len(classes) != 1 {
		t.Fatalf("classes = %+v", classes)
	}
	c := classes[0]
	if c.Name != "Counter" || len(c.Constructor) != 2 {
		t.Fatalf("class = %+v", c)
	}
	if c.Constructor[0].Type.String() != "float64" || c.Constructor[1].Type.String() != "opt[string]" {
		t.Fatalf("constructor = %+v", c.Constructor)
	}
	if len(c.Methods) != 1 || c.Methods[0].Name != "inc" || c.Methods[0].Results[0].String() != "float64" {
		t.Fatalf("methods = %+v", c.Methods)
	}
	if !containsText(c.Blocker, "static method") {
		t.Fatalf("blocker = %q", c.Blocker)
	}
}

func TestJSDoc(t *testing.T) {
	ts := func(t string) (string, bool, bool) { return JSDocToTS(t) }
	if got, _, ok := ts("string"); got != "string" || !ok {
		t.Fatalf("string = %q %v", got, ok)
	}
	if got, _, _ := ts("Array.<String>"); got != "Array<string>" {
		t.Fatalf("Array = %q", got)
	}
	if got, _, _ := ts("?number"); got != "(number) | null" {
		t.Fatalf("nullable = %q", got)
	}
	if got, _, _ := ts("Object.<string, number>"); got != "Record<string, number>" {
		t.Fatalf("object = %q", got)
	}
	if _, _, ok := ts("function(string): number"); ok {
		t.Fatal("function type should be rejected")
	}
	if got, opt, ok := ts("number="); got != "number" || !opt || !ok {
		t.Fatalf("optional = %q %v %v", got, opt, ok)
	}
	doc := ParseJSDoc("\n * Splits a line.\n * @param {string} source - the text\n * @param {string} [delimiter=\",\"]\n" +
		" * @param {Object} opts\n * @param {boolean} opts.trim\n * @param {number} [opts.limit]\n * @returns {string[]}\n ")
	if p := doc.Param("source"); p == nil || p.Type != "string" || p.Optional {
		t.Fatalf("source = %+v", p)
	}
	if p := doc.Param("delimiter"); p == nil || !p.Optional {
		t.Fatalf("delimiter = %+v", p)
	}
	if p := doc.Param("opts"); p == nil || p.Type != "{ trim: boolean; limit?: number }" {
		t.Fatalf("opts = %+v", p)
	}
	if doc.Returns != "string[]" || !doc.HasRet {
		t.Fatalf("returns = %q", doc.Returns)
	}
}

func TestJSDocLeading(t *testing.T) {
	source := "/**\n * Does x.\n * @param {number} n\n */\nexport function f(n) { return n }\n"
	start := indexText(source, "export function f")
	doc, ok := JSDocLeading(source, start)
	if !ok || doc.Param("n") == nil || doc.Param("n").Type != "number" {
		t.Fatalf("doc = %+v ok=%v", doc, ok)
	}
	if _, ok := JSDocLeading("const x = 1\n", 5); ok {
		t.Fatal("should not find a doc")
	}
}

func indexText(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestApplyDeclarations(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "m.d.ts", "export function f(a: string, b: number): boolean;\n")
	fns := []model.Func{{
		Name: "f",
		Params: []model.Param{
			{Name: "a", Type: model.Type{Kind: model.Any}},
			{Name: "b", Type: model.Type{Kind: model.Any}},
		},
		Results: []model.Type{{Kind: model.Any}},
	}}
	ApplyDeclarations(root, "m.js", fns)
	if fns[0].Params[0].Type.String() != "string" || fns[0].Params[1].Type.String() != "float64" {
		t.Fatalf("params = %+v", fns[0].Params)
	}
	if len(fns[0].Results) != 1 || fns[0].Results[0].String() != "bool" {
		t.Fatalf("results = %+v", fns[0].Results)
	}
}

func TestTSConfig(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "tsconfig.json", `{
  // project aliases
  "compilerOptions": {
    "baseUrl": ".",
    "paths": {
      "~/*": ["src/*"],
      "@lib/*": ["packages/lib/src/*", "vendor/lib/*"],
      "@lib/special": ["src/special.ts"],
    },
  },
}
`)
	cfg := NearestTSConfig(root, "src/deep")
	if got := cfg.Candidates("~/util/strings"); !reflect.DeepEqual(got, []string{"src/util/strings"}) {
		t.Fatalf("~/ = %v", got)
	}
	if got := cfg.Candidates("@lib/a"); !reflect.DeepEqual(got, []string{"packages/lib/src/a", "vendor/lib/a"}) {
		t.Fatalf("@lib/* = %v", got)
	}
	if got := cfg.Candidates("@lib/special"); !reflect.DeepEqual(got, []string{"src/special.ts"}) {
		t.Fatalf("@lib/special = %v", got)
	}
	if got := cfg.Candidates("lodash"); len(got) != 0 {
		t.Fatalf("lodash = %v", got)
	}
}

// 未标注的 JS 参数是 any；JSDoc 要在 bridge/analyze 之前补上类型。
func TestApplyJSDocTypesUntypedJS(t *testing.T) {
	src := `/**
 * 加感叹号。
 * @param {string} text
 * @returns {string}
 */
export function shout(text) {
  return text + "!";
}
`
	unit := parseTS("m.js", []byte(src))
	if len(unit.Funcs) != 1 {
		t.Fatalf("functions = %+v", unit.Funcs)
	}
	fns := unit.Funcs
	if fns[0].Params[0].Type.Kind != model.Any || fns[0].Results[0].Kind != model.Any {
		t.Fatalf("解析阶段应为 any：%+v", fns[0])
	}
	ApplyJSDoc(src, fns)
	if fns[0].Params[0].Type.Kind != model.String || fns[0].Results[0].Kind != model.String {
		t.Fatalf("JSDoc 没有补上类型：%+v", fns[0])
	}
}

// 兄弟 .d.ts 优先于 JSDoc；两者都没有时保持 any，不猜。
func TestApplyAnnotationsPrefersDeclarationFile(t *testing.T) {
	dir := t.TempDir()
	src := `/**
 * @param {string} score
 * @returns {string}
 */
export function grade(score) {
  return String(score);
}
`
	if err := os.WriteFile(filepath.Join(dir, "m.js"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	decl := "export function grade(score: number): string;\n"
	if err := os.WriteFile(filepath.Join(dir, "m.d.ts"), []byte(decl), 0o644); err != nil {
		t.Fatal(err)
	}
	fns := parseTS("m.js", []byte(src)).Funcs
	ApplyAnnotations(dir, "m.js", []byte(src), fns)
	if fns[0].Params[0].Type.Kind != model.Float64 || fns[0].Results[0].Kind != model.String {
		t.Fatalf("d.ts 应优先于 JSDoc：%+v", fns[0])
	}

	// 没有声明文件时 JSDoc 生效；没有注释时保持 any。
	dir2 := t.TempDir()
	fns2 := parseTS("m.js", []byte(src)).Funcs
	ApplyAnnotations(dir2, "m.js", []byte(src), fns2)
	if fns2[0].Params[0].Type.Kind != model.String {
		t.Fatalf("没有 d.ts 时应使用 JSDoc：%+v", fns2[0])
	}
	plain := "export function plain(x) { return x; }\n"
	fns3 := parseTS("m.js", []byte(plain)).Funcs
	ApplyAnnotations(dir2, "m.js", []byte(plain), fns3)
	if fns3[0].Params[0].Type.Kind != model.Any {
		t.Fatalf("没有类型信息时应保持 any：%+v", fns3[0])
	}
}
