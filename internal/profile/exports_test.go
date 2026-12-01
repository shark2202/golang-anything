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
	if got[1].Func.Name != "later" || got[1].Blocker == "" {
		t.Fatalf("later = %+v", got[1])
	}
}
