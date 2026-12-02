package gotarget

import (
	"strings"
	"testing"
)

// rust-anything 的 RulesOutcome 有 file 和 skipped；Go 的 path 是扩展。
func TestUpdateRulesReportsFileAndSkipped(t *testing.T) {
	dir := t.TempDir()
	res, err := UpdateRules(dir, []string{"check one", "check one", "check two"})
	if err != nil {
		t.Fatal(err)
	}
	if res.File == "" || res.File != res.Path || !strings.HasSuffix(res.Path, "RULES.md") {
		t.Fatalf("file/path = %q / %q", res.File, res.Path)
	}
	if strings.Join(res.Added, ",") != "check one,check two" {
		t.Fatalf("added = %v", res.Added)
	}
	if len(res.Skipped) != 1 || res.Skipped[0] != "check one" {
		t.Fatalf("skipped = %v", res.Skipped)
	}

	again, err := UpdateRules(dir, []string{"check one"})
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Added) != 0 || len(again.Skipped) != 1 || len(again.Rules) != 2 {
		t.Fatalf("第二次：%+v", again)
	}
	if again.Added == nil || again.Rules == nil {
		t.Fatalf("added/rules 必须序列化为空数组而不是 null：%+v", again)
	}
}
