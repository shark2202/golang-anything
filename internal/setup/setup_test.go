package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeSetupWritesAndRemovesProjectConfig(t *testing.T) {
	repo := t.TempDir()
	res, err := Apply(Options{Agent: "claude", Repo: repo, Binary: "/tmp/golang-anything", DryRun: true})
	if err != nil || res.Changed {
		t.Fatalf("dry = %#v, %v", res, err)
	}
	if !strings.Contains(res.Config, "golang-anything") {
		t.Fatalf("config = %s", res.Config)
	}
	res, err = Apply(Options{Agent: "claude", Repo: repo, Binary: "/tmp/golang-anything"})
	if err != nil || !res.Changed {
		t.Fatalf("write = %#v, %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".mcp.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(Options{Agent: "claude", Repo: repo, Remove: true}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(repo, ".mcp.json"))
	if strings.Contains(string(b), "golang-anything") {
		t.Fatalf("remove = %s", b)
	}
}

// 覆盖已有配置前保存 .golang-anything.bak；--no-backup 不写副本。
func TestApplyBacksUpUnlessNoBackup(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, ".mcp.json")
	original := `{"mcpServers":{"other":{"command":"x"}}}`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Apply(Options{Agent: "claude", Repo: repo, Binary: "/tmp/golang-anything"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Backup != path+".golang-anything.bak" {
		t.Fatalf("backup = %q", res.Backup)
	}
	backup, err := os.ReadFile(res.Backup)
	if err != nil || string(backup) != original {
		t.Fatalf("backup 内容 = %q, %v", backup, err)
	}
	// 再改一次，这次不备份；旧备份保留原始内容。
	if err := os.WriteFile(path, []byte(`{"mcpServers":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Apply(Options{Agent: "claude", Repo: repo, Binary: "/tmp/golang-anything", NoBackup: true})
	if err != nil || res.Backup != "" {
		t.Fatalf("no-backup = %#v, %v", res, err)
	}
	backup, _ = os.ReadFile(path + ".golang-anything.bak")
	if string(backup) != original {
		t.Fatalf("--no-backup 不应覆盖旧备份：%q", backup)
	}
}

func TestApplyManyConfiguresEachAgent(t *testing.T) {
	repo := t.TempDir()
	report, err := ApplyMany(Options{Repo: repo, Binary: "/tmp/golang-anything"}, []string{"claude", "codex", "claude"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Results) != 2 || len(report.Agents) != 2 || !report.Changed {
		t.Fatalf("report = %#v", report)
	}
	for _, path := range []string{".mcp.json", ".codex/config.toml"} {
		if _, err := os.Stat(filepath.Join(repo, path)); err != nil {
			t.Fatalf("%s：%v", path, err)
		}
	}
}
