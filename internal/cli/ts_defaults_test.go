package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
)

// tsDefaultsPortSource 是 ts_defaults.fixture 的 Go 端口实现。
const tsDefaultsPortSource = `// 由 golang-anything 生成。保留签名，实现函数体。
package mod

func Arith(x float64) (float64, error)          { return x, nil }
func Builtin(x float64) (float64, error)        { return x, nil }
func Arr(x []float64) (float64, error)          { return float64(len(x)), nil }
func Obj(x map[string]float64) (float64, error) { return float64(len(x)), nil }
func Local(x float64) (float64, error)          { return x, nil }
`

const tsDefaultsModule = `const LIMIT = 4;
export function arith(x: number = 2 * 3): number { return x; }
export function builtin(x: number = Math.max(1, 2)): number { return x; }
export function arr(x: number[] = [1, 2]): number { return x.length; }
export function obj(x: Record<string, number> = { a: 1 }): number { return Object.keys(x).length; }
export function local(x: number = LIMIT): number { return x; }
`

// TestTSNonLiteralDefaultExpressions 覆盖 TS/JS 默认参数的自包含表达式：
// 录制器展开省略的尾参，生成的 WASM wrapper 保留同样的默认值。依赖原始
// 模块的表达式（LIMIT）无法复制，录制时省略它的调用被丢弃，wrapper 把
// 参数保持必填并在生成物里说明。
func TestTSNonLiteralDefaultExpressions(t *testing.T) {
	node := requireWasm(t)
	work := t.TempDir()
	repo := filepath.Join(work, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "mod.ts"), []byte(tsDefaultsModule), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{"type":"module"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(work, "port")
	if code := run(t, "bridge", repo, "mod.ts", "--kind", "wasm", "--out", port); code != 0 {
		t.Fatalf("bridge --kind wasm 退出码 = %d", code)
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(tsDefaultsPortSource), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}

	cases := readCaseCalls(t, filepath.Join(port, "cases.jsonl"))
	want := map[string][]any{
		"arith":   {float64(6)},
		"builtin": {float64(2)},
		"arr":     {[]any{float64(1), float64(2)}},
		"obj":     {map[string]any{"a": float64(1)}},
	}
	for fn, args := range want {
		if !containsCall(t, cases[fn], args) {
			t.Errorf("%s 没有展开默认值的调用 %v：%v", fn, args, cases[fn])
		}
	}
	for _, call := range cases["local"] {
		if len(call) == 0 {
			t.Errorf("local 依赖模块的默认值不应被录制为零参调用：%v", cases["local"])
		}
	}

	if code := run(t, "build", port, "--kind", "wasm"); code != 0 {
		t.Fatalf("build --kind wasm 退出码 = %d", code)
	}
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	wasm := filepath.Join(port, gotarget.WasmName(m))
	client := filepath.Join(work, "client.mjs")
	src := `import { arith, builtin, arr, obj, local } from ` +
		strconv.Quote(filepath.ToSlash(filepath.Join(port, "wrapper", "wasm", "mod.ts"))) + `;
console.log(JSON.stringify([arith(), builtin(), arr(), obj(), local()]));
`
	if err := os.WriteFile(client, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out := runNodeAt(t, node, work, cleanNodeEnv("NODE_NO_WARNINGS=1", "GOLANG_ANYTHING_WASM="+wasm), client)
	var got []any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &got); err != nil {
		t.Fatalf("解析 wrapper 输出：%v\n%s", err, out)
	}
	// arith/builtin/arr/obj 的默认值被 wrapper 保留；local 的默认表达式
	// 依赖原模块，省略时得到 Go 零值 0（文档化限制）。
	if !sameJSON(t, mustJSON(t, []any{float64(6), float64(2), float64(2), float64(1), float64(0)}), got) {
		t.Fatalf("wrapper 默认值 = %v", got)
	}

	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
}

func readCaseCalls(t *testing.T, path string) map[string][][]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][][]any{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var obj struct {
			Fn   string `json:"fn"`
			Args []any  `json:"args"`
		}
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("解析 case %q：%v", line, err)
		}
		out[obj.Fn] = append(out[obj.Fn], obj.Args)
	}
	return out
}

func containsCall(t *testing.T, calls [][]any, want []any) bool {
	t.Helper()
	for _, call := range calls {
		if sameJSON(t, mustJSON(t, want), call) {
			return true
		}
	}
	return false
}
