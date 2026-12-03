package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
)

// gate --json 的 behavior/comparison 必须来自这次真实回放：behavior 的 matched/total
// 是录制用例数，comparison.known_diffs 是 known-diffs.jsonl 的条目数，接受后写进 notes。
// 只看结构（TestGateJSONShape）不够：字段存在但数值错，绿色的 gate 仍会少说它依赖了什么。
func TestGateJSONBehaviorAndComparison(t *testing.T) {
	_, port := setupPython(t)

	checks, ctx, err := gotarget.GateStreamWithContext(port, gotarget.GateOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Behavior == nil || ctx.Behavior.Total == 0 || ctx.Behavior.Matched != ctx.Behavior.Total {
		t.Fatalf("behavior = %+v，期望 matched == total > 0", ctx.Behavior)
	}
	if ctx.Comparison.KnownDiffs != 0 || ctx.Comparison.Dropped != 0 {
		t.Fatalf("comparison = %+v，期望没有 known-diffs 或 dropped", ctx.Comparison)
	}
	for _, c := range checks {
		if c.Name == "behavior" && !c.Passed {
			t.Fatalf("behavior 检查失败：%s", c.Detail)
		}
	}

	known := `{"fn":"slugify","args":["x"],"actual":{"err":"ValueError: boom"},"reason":"端口抛不同的错"}` + "\n"
	if err := os.WriteFile(filepath.Join(port, gotarget.KnownDiffsFile), []byte(known), 0o644); err != nil {
		t.Fatal(err)
	}
	accepted := 1
	checks, ctx, err = gotarget.GateStreamWithContext(port,
		gotarget.GateOptions{AcceptKnownDiffs: &accepted}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Comparison.KnownDiffs != 1 {
		t.Fatalf("comparison.known_diffs = %d，期望 1", ctx.Comparison.KnownDiffs)
	}
	joined := strings.Join(ctx.Notes, "\n")
	if !strings.Contains(joined, "known-diffs") {
		t.Fatalf("notes = %q，期望说明接受了 1 条 known-diffs", joined)
	}
	for _, c := range checks {
		if c.Name == "known-diffs" && !c.Passed {
			t.Fatalf("点名接受后 known-diffs 检查仍失败：%s", c.Detail)
		}
	}
}
