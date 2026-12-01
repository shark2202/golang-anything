package gotarget

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateRulesDeduplicates(t *testing.T) {
	root := t.TempDir()
	res, err := UpdateRules(root, []string{"Keep errors visible", "Keep errors visible", "No unsafe"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 2 || len(res.Rules) != 2 {
		t.Fatalf("rules = %#v", res)
	}
	again, err := UpdateRules(root, []string{"Keep errors visible"})
	if err != nil || len(again.Added) != 0 {
		t.Fatalf("dedupe = %#v, %v", again, err)
	}
}

func TestBuildReportNoDiff(t *testing.T) {
	dir := t.TempDir()
	m := map[string]any{
		"schema": "golang-anything/manifest@1", "lang": "python", "unit": "x.py",
		"package": "x", "sourceLines": 3, "functions": []any{},
	}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), b, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := BuildReport(dir, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Markdown, "# Port report") || res.Path == "" {
		t.Fatalf("report = %#v", res)
	}
}
