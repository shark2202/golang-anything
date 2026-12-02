package profile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func TestExportsJudged(t *testing.T) {
	root := t.TempDir()
	source := "export function add(a: number, b: number): number { return a + b }\nexport async function later(x: number) { return x }\n"
	got := ExportsJudged(root, model.Ts, "m.ts", source)
	if len(got) != 2 {
		t.Fatalf("exports = %+v", got)
	}
	if got[0].Func.Name != "add" || got[0].Blocker != "" {
		t.Fatalf("add = %+v", got[0])
	}
	if got[1].Func.Name != "later" || got[1].Blocker != "" {
		t.Fatalf("later = %+v", got[1])
	}
}

// profile/go 与 bridge/analyze 用同一套类型补全：未标注的 JS 先从 JSDoc 取类型，
// 否则参数是 any，会被误判为不可桥接。
func TestExportsJudgedUsesJSDoc(t *testing.T) {
	root := t.TempDir()
	source := `/**
 * @param {string} text
 * @returns {string}
 */
export function shout(text) {
  return text + "!";
}
`
	got := ExportsJudged(root, model.Ts, "m.js", source)
	if len(got) != 1 {
		t.Fatalf("exports = %+v", got)
	}
	if got[0].Blocker != "" {
		t.Fatalf("JSDoc 类型没有生效：%+v", got[0])
	}
	if got[0].Func.Params[0].Type.Kind != model.String {
		t.Fatalf("param = %+v", got[0].Func.Params[0])
	}
}

// profile 的判定也必须沿调用链看到状态：否则会建议移植一个实际不能离开
// Java 的调用者。
func TestExportsJudgedJavaStateChain(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("demo/Helper.java", `package demo;

public final class Helper {
    private Helper() {}
    public static long now() { return System.currentTimeMillis(); }
}
`)
	app := `package demo;

public final class App {
    private App() {}
    public static String stamp() { return Long.toString(Helper.now()); }
    public static String echo(String s) { return s; }
}
`
	write("demo/App.java", app)
	got := ExportsJudged(root, model.Java, "demo/App.java", app)
	byName := map[string]string{}
	for _, e := range got {
		byName[e.Func.Name] = e.Blocker
	}
	if !strings.Contains(byName["stamp"], "calls `Helper.now`, which reads the clock") {
		t.Fatalf("stamp blocker = %q", byName["stamp"])
	}
	if byName["echo"] != "" {
		t.Fatalf("echo blocker = %q", byName["echo"])
	}
}
