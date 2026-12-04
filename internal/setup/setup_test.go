package setup

import (
	"bytes"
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

// setup 还会写项目本地的 workflow skill（rust 的 setup::skill）；dry-run 不落盘，
// 内容相同不重写，--remove 删除，Cursor 不读 skill。
func TestSetupInstallsWorkflowSkill(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, ".claude", "skills", "golang-anything", "SKILL.md")
	res, err := Apply(Options{Agent: "claude", Repo: repo, Binary: "/tmp/golang-anything", DryRun: true})
	if err != nil || res.Skill != path || res.SkillAction != "added" {
		t.Fatalf("dry-run skill = %#v, %v", res, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("dry-run 写了 skill")
	}
	res, err = Apply(Options{Agent: "claude", Repo: repo, Binary: "/tmp/golang-anything"})
	if err != nil || res.SkillAction != "added" || !res.Changed {
		t.Fatalf("write skill = %#v, %v", res, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("golang-anything")) || !bytes.Contains(b, []byte("gate")) {
		t.Fatalf("skill = %s", b)
	}
	for _, name := range []string{"whole-app.md", "new-app.md", filepath.Join("languages", "csharp.md"), filepath.Join("languages", "swift.md"), filepath.Join("languages", "typescript.md")} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), name)); err != nil {
			t.Fatalf("%s 未安装：%v", name, err)
		}
	}
	res, err = Apply(Options{Agent: "claude", Repo: repo, Binary: "/tmp/golang-anything"})
	if err != nil || res.SkillAction != "unchanged" || res.Changed {
		t.Fatalf("second write = %#v, %v", res, err)
	}
	res, err = Apply(Options{Agent: "claude", Repo: repo, Remove: true})
	if err != nil || res.SkillAction != "removed" {
		t.Fatalf("remove skill = %#v, %v", res, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("skill 未被删除")
	}
}

func TestSetupSkillPaths(t *testing.T) {
	codex := t.TempDir()
	res, err := Apply(Options{Agent: "codex", Repo: codex, Binary: "/tmp/golang-anything"})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(codex, ".codex", "skills", "golang-anything", "SKILL.md")
	if res.Skill != want || res.SkillAction != "added" {
		t.Fatalf("codex skill = %#v", res)
	}
	cursor := t.TempDir()
	res, err = Apply(Options{Agent: "cursor", Repo: cursor, Binary: "/tmp/golang-anything"})
	if err != nil || res.Skill != "" || res.SkillAction != "" {
		t.Fatalf("cursor skill = %#v, %v", res, err)
	}
}
