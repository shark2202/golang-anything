package lang

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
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

func TestTSRiskHeuristics(t *testing.T) {
	src := `const clock = new Date();
const parsed = new Date("2020-01-01");
const parsed2 = Date.parse(s);
const parsed3 = new Date(s);
const dynamic = new RegExp(pattern);
const literal = new RegExp("(?=a)b");
const plain = new RegExp("a+");
const encoded = atob("x");
const folded = s.normalize("NFC");
function run(cb: (x: number) => void) { return cb(1); }
`
	risks := tsRisks(strings.Split(src, "\n"))
	titles := map[string]bool{}
	for _, r := range risks {
		titles[r.Title] = true
	}
	for _, want := range []string{
		"时钟与随机数", "日期解析", "动态正则", "Go regexp 缺少的正则特性",
		"URL 与编码 API", "Intl 与区域感知字符串", "回调",
	} {
		if !titles[want] {
			t.Fatalf("risks missing %q: %+v", want, risks)
		}
	}
	// 只有真正需要 RE2 之外特性的字面量算 regex-syntax；`new RegExp("a+")`
	// 不算，与 rust-anything 的 AST 判断一致。
	for _, r := range risks {
		if r.Title == "Go regexp 缺少的正则特性" && r.Count != 1 {
			t.Fatalf("plain regex literal was flagged: %+v", risks)
		}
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
	if byName["h"].Params[0].Type.Kind != model.Callback {
		t.Fatalf("callback type should bridge as Callback: %s", byName["h"].Params[0].Type)
	}
	if cb := byName["h"].Params[0].Type.Callback; cb == nil || len(cb.Params) != 1 || cb.Params[0].Kind != model.Float64 || len(cb.Results) != 0 {
		t.Fatalf("callback signature = %+v", byName["h"].Params[0].Type.Callback)
	}
	if later := byName["later"]; !later.Async || later.Kept != "" || len(later.Results) != 1 || later.Results[0].String() != "string" {
		t.Fatalf("async function = %+v", later)
	}
	if gen := byName["gen"]; !gen.Generator || gen.Kept != "" || len(gen.Results) != 1 || gen.Results[0].Kind != model.Stream || gen.Results[0].Elem == nil || gen.Results[0].Elem.Kind != model.Float64 {
		t.Fatalf("generator = %+v", gen)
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

func TestParseTSPostfixArrays(t *testing.T) {
	src := []byte(`export function scale(xs: number[], factor: number): number[] { return xs.map(x => x * factor); }
`)
	unit := parseTS("mod.ts", src)
	if len(unit.Funcs) != 1 {
		t.Fatalf("funcs = %+v", unit.Funcs)
	}
	fn := unit.Funcs[0]
	if fn.Kept != "" {
		t.Fatalf("postfix array function should bridge, kept=%q", fn.Kept)
	}
	if fn.Params[0].Type.String() != "[]float64" || fn.Results[0].String() != "[]float64" {
		t.Fatalf("types = %s -> %s", fn.Params[0].Type, fn.Results[0])
	}
	if ok, why := fn.Bridgeable(); !ok {
		t.Fatalf("Bridgeable = false: %s", why)
	}
}

// 类型位置不只在 `:` 后：泛型实参、约束、联合/交叉、元组、返回值里的
// 函数类型都算；构造签名和箭头函数表达式不算。数字与 rust-anything 一致。
func TestTSCallbackUncommonTypePositions(t *testing.T) {
	src := `type Fn = (x: number) => void;
type Ret = () => (a: string) => void;
type Gen = Array<(x: number) => void>;
type Nested = Promise<Array<(x: number) => void>>;
type Union = string | ((x: number) => void);
type Multi =
  | string
  | ((x: number) => void);
type Cond<T> = T extends (x: any) => void ? 1 : 0;
type Tuple = [ (x: number) => void, string ];
type Keyed = keyof ((x: number) => void);
type Ctor = new (x: number) => Ctor;
interface I<T extends (x: number) => void> {
  run(
    x: string
  ): void;
  cb: (e: Event) => void;
  new (x: number): I<T>;
}
class C implements I<(x: number) => void> {
  method(cb: (x: string) => void): (y: number) => void { return (y) => y; }
}
const f: () => (a: string) => void = () => (a) => {};
const g = () => (x: number) => x;
const obj = { cb: (x: number) => x, nested: { run: () => 1 } };
`
	risks := tsRisks(strings.Split(src, "\n"))
	count := 0
	for _, r := range risks {
		if r.Title == "回调" {
			count += r.Count
		}
	}
	if count != 18 {
		t.Fatalf("callbacks = %d, want 18: %+v", count, risks)
	}
}

// 值位置的位运算算数字语义（rust 的 BinaryExpression）；联合/交叉类型、
// 跨行联合的前导 `|`/`&`、`||`/`&&` 和复合赋值都不算。
func TestTSBitwiseOperatorsAreValuesOnly(t *testing.T) {
	src := `type U =
  | A
  | B;
type V = A & B;
type W =
  | A
  | B;
export function f(a: number, b: number, o: A | B): number {
  const x = a | b;
  const y = a & b;
  const z = a ^ b;
  const q = a << 1;
  const r = a >> 1;
  const t = a >>> 1;
  const u = a || b;
  const v = a && b;
  const w = a > b;
  const c = a
    & b;
  a |= b;
  return x + y + z + q + r + t + u + v + w + c;
}
`
	risks := tsRisks(strings.Split(src, "\n"))
	counts := map[string]int{}
	for _, r := range risks {
		counts[r.Title] += r.Count
	}
	if counts["数字语义"] != 7 {
		t.Fatalf("number semantics = %d, want 7: %+v", counts["数字语义"], risks)
	}
}

// 模板字符串的静态文字不是代码，但 `${...}` 替换里的调用是；rust-anything
// 的 AST 仍然访问替换表达式。vercel/ms 的 Math.round 和 JSON.stringify
// 就在模板里。
func TestTSTemplateSubstitutionsAreCode(t *testing.T) {
	src := "const a = `${Math.round(ms / y)}y`;\n" +
		"const b = `value=${JSON.stringify(value)}`;\n" +
		"const c = `outer ${`inner ${parseInt(x)}`} tail`;\n" +
		"const d = `static Math.round(1) JSON.stringify(x) parseInt(y)`;\n" +
		"const e = `obj ${{ a: Math.round(1) }.a}`;\n"
	risks := tsRisks(strings.Split(src, "\n"))
	counts := map[string]int{}
	for _, r := range risks {
		counts[r.Title] += r.Count
	}
	if counts["数字语义"] != 3 {
		t.Fatalf("number semantics = %d, want 3: %+v", counts["数字语义"], risks)
	}
	if counts["JSON 往返"] != 1 {
		t.Fatalf("JSON = %d, want 1: %+v", counts["JSON 往返"], risks)
	}
}

// 字符串、模板字符串的静态文字和正则字面量不是代码；Promise 只在值位置
// 算异步依赖，类型注解里的 Promise<string> 不算。
func TestTSStringsAndPromiseTypesAreNotCode(t *testing.T) {
	src := `const s = "throw try await function* Date.now Math.random .slice(";
const t = ` + "`throw try ${obj.cb} nil`" + `;
const re = /throw|try|nil/;
type A = Promise<string>;
function f(x: Promise<string>): Promise<string> { return x; }
const p = Promise.resolve(1);
async function g() { await h(); }
`
	risks := tsRisks(strings.Split(src, "\n"))
	counts := map[string]int{}
	for _, r := range risks {
		counts[r.Title] += r.Count
	}
	for _, title := range []string{"异常", "生成器", "时钟与随机数", "字符串偏移与切片"} {
		if counts[title] != 0 {
			t.Fatalf("%s from a literal: %+v", title, risks)
		}
	}
	// Promise.resolve is a value; two async/await uses plus that Promise
	// reference. `Promise<string>` in types adds nothing.
	if counts["异步与 Promise"] != 3 {
		t.Fatalf("async = %d, want 3: %+v", counts["异步与 Promise"], risks)
	}
	if counts["Go regexp 缺少的正则特性"] != 0 {
		t.Fatalf("plain literal flagged: %+v", risks)
	}
}

// 回调按 rust-anything 的 AST 计数：类型别名、参数类型、interface/type
// 字面量里的方法签名算；对象字面量和普通箭头函数不算。
func TestTSCallbackASTCounts(t *testing.T) {
	src := `type Handler = (x: number) => void;
type Pair =
  (a: string) => string;
interface Widget {
  run(): void;
  on: (e: Event) => void;
  label: string;
}
type Shape = {
  area(): number;
  draw: (ctx: Ctx) => void;
};
const obj = {
  on: (x: number) => x + 1,
  nested: {
    cb: (y: string) => y,
  },
};
const fn = (z: number) => z;
const typed: (a: number) => void = (a) => {};
export function f(cb: (v: string) => void, done: () => void): void {
  const local: (q: number) => number = (q) => q;
  cb("x");
}
export class C {
  method(x: number): number { return x; }
}
`
	risks := tsRisks(strings.Split(src, "\n"))
	count := 0
	for _, r := range risks {
		if r.Title == "回调" {
			count += r.Count
		}
	}
	if count != 10 {
		t.Fatalf("callbacks = %d, want 10: %+v", count, risks)
	}
}

// 默认参数是可省略的；能原样写回的字面量保存源码文本，供宿主 wrapper
// 和录制驱动还原默认调用。依赖原始模块运行时的表达式留空。
func TestParseTSDefaults(t *testing.T) {
	src := []byte(`export function withDefaults(
  a: number,
  b: number = 42,
  c: string = "x",
  d: boolean = true,
  e: string | null = null,
  f: number[] = [],
  g: Record<string, number> = {},
  h: number = fallback,
  i?: number,
  j: number = -1,
  k: string = 'y',
): number { return a; }
`)
	unit := parseTS("mod.ts", src)
	if len(unit.Funcs) != 1 {
		t.Fatalf("funcs = %+v", unit.Funcs)
	}
	params := unit.Funcs[0].Params
	if len(params) != 11 {
		t.Fatalf("params = %+v", params)
	}
	want := map[int]struct {
		has bool
		def string
		typ string
	}{
		0:  {false, "", "float64"},
		1:  {true, "42", "float64"},
		2:  {true, `"x"`, "string"},
		3:  {true, "true", "bool"},
		4:  {true, "null", "opt[string]"},
		5:  {true, "[]", "[]float64"},
		6:  {true, "{}", "map[string]float64"},
		7:  {true, "", "float64"},
		8:  {false, "", "opt[float64]"},
		9:  {true, "-1", "float64"},
		10: {true, "'y'", "string"},
	}
	for i, w := range want {
		p := params[i]
		if p.HasDefault != w.has || p.Default != w.def || p.Type.String() != w.typ {
			t.Errorf("param %d (%s) = hasDefault=%v default=%q type=%s, want %+v",
				i, p.Name, p.HasDefault, p.Default, p.Type, w)
		}
	}
}

// 词法 token 拼接会插入空白（`- 1`、`[ ]`）；默认值判断先规范化。能脱离
// 原始模块求值的自包含表达式被保留，模块/导入绑定、模板替换、未知调用
// 和 undefined 留空。
func TestTSDefaultLiteral(t *testing.T) {
	cases := map[string]string{
		"42":        "42",
		"- 1":       "-1",
		"0x10":      "0x10",
		"1e3":       "1e3",
		"true":      "true",
		"false":     "false",
		"null":      "null",
		`"x"`:       `"x"`,
		`'y'`:       `'y'`,
		`"a b"`:     `"a b"`,
		"[ ]":       "[]",
		"{ }":       "{}",
		"fallback":  "",
		"NaN":       "NaN",
		"Infinity":  "Infinity",
		"undefined": "",
		"`x`":       "",
		"foo()":     "",
		"[1, 2]":    "[1,2]",
		// 自包含表达式：运算、数组/对象、内置函数。
		"2 * 3":                    "2*3",
		"- 1 + 2":                  "-1+2",
		"- - 1":                    "- -1",
		"1 + + 2":                  "1+ +2",
		"1 < 3 ? 1 : 2":            "1<3?1:2",
		"[1, 'a', true]":           "[1,'a',true]",
		"{ a : 1 , b : 'x' }":      "{a:1,b:'x'}",
		"Math . max ( 1 , 2 )":     "Math.max(1,2)",
		"Math . PI":                "Math.PI",
		"Number . MAX_VALUE":       "Number.MAX_VALUE",
		"parseInt ( \"10\" , 10 )": "parseInt(\"10\",10)",
		"Number ( 1 )":             "Number(1)",
		// 仍然依赖原始模块或不可安全复制。
		"Math . random ( )": "",
		"Math . max":        "",
		"parseInt":          "",
		"foo . bar":         "",
		"[].length":         "",
		"undefined ?? 1":    "",
		"`a${b}`":           "",
		"...xs":             "",
		"await f()":         "",
	}
	for in, want := range cases {
		if got := tsDefaultLiteral(in); got != want {
			t.Errorf("tsDefaultLiteral(%q) = %q, want %q", in, got, want)
		}
	}
}

// 默认值表的 JSON 形状供录制驱动使用；未知默认值不写入。
func TestTSDefaultsJSON(t *testing.T) {
	fns := []model.Func{{
		Name: "f",
		Params: []model.Param{
			{Name: "a", Type: model.Type{Kind: model.Float64}, HasDefault: true, Default: "42"},
			{Name: "b", Type: model.Type{Kind: model.String}, HasDefault: true, Default: `"x"`},
			{Name: "c", Type: model.Type{Kind: model.Any}, HasDefault: true},
			{Name: "d", Type: model.Type{Kind: model.Float64}},
			{Name: "e", Type: model.Type{Kind: model.Float64}, HasDefault: true, Default: "Math.max(1,2)"},
			{Name: "g", Type: model.Type{Kind: model.List, Elem: &model.Type{Kind: model.Float64}}, HasDefault: true, Default: "[1,2]"},
			{Name: "h", Type: model.Type{Kind: model.String}, HasDefault: true, Default: "`x`"},
		},
	}}
	var got map[string]map[string]string
	if err := json.Unmarshal(tsDefaultsJSON(fns), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{
		"f": {"0": "42", "1": `"x"`, "4": "Math.max(1,2)", "5": "[1,2]"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("defaults = %#v, want %#v", got, want)
	}
}
