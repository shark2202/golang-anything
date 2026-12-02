package profile

import (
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
