// Package setup 生成项目本地的 MCP 注册配置；不修改全局 agent 配置。
package setup

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed skill/SKILL.md
var skillMD []byte

//go:embed skill/whole-app.md
var wholeAppMD []byte

//go:embed skill/new-app.md
var newAppMD []byte

//go:embed skill/languages/typescript.md
var langTypeScript []byte

//go:embed skill/languages/python.md
var langPython []byte

//go:embed skill/languages/java.md
var langJava []byte

//go:embed skill/languages/ruby.md
var langRuby []byte

//go:embed skill/languages/csharp.md
var langCSharp []byte

//go:embed skill/languages/swift.md
var langSwift []byte

var skillFiles = []struct {
	name string
	data []byte
}{
	{"SKILL.md", skillMD},
	{"whole-app.md", wholeAppMD},
	{"new-app.md", newAppMD},
	{filepath.Join("languages", "typescript.md"), langTypeScript},
	{filepath.Join("languages", "python.md"), langPython},
	{filepath.Join("languages", "java.md"), langJava},
	{filepath.Join("languages", "ruby.md"), langRuby},
	{filepath.Join("languages", "csharp.md"), langCSharp},
	{filepath.Join("languages", "swift.md"), langSwift},
}

// Options 配置 setup。
type Options struct {
	Agent  string
	Repo   string
	Binary string
	DryRun bool
	Remove bool
	// NoBackup 直接改配置，不先写 <file>.golang-anything.bak 副本。
	NoBackup bool
}

// Result 是 setup 结果。
type Result struct {
	Schema  string `json:"schema"`
	Agent   string `json:"agent"`
	Repo    string `json:"repo"`
	Path    string `json:"path"`
	DryRun  bool   `json:"dryRun"`
	Remove  bool   `json:"remove"`
	Config  string `json:"config,omitempty"`
	Changed bool   `json:"changed"`
	Backup  string `json:"backup,omitempty"`
	Note    string `json:"note"`
	// Skill 是项目本地的 workflow skill；SkillAction 是 added/updated/unchanged/removed/absent。
	Skill       string `json:"skill,omitempty"`
	SkillAction string `json:"skill_action,omitempty"`
}

// Report 是一次 setup 多个 agent 的结果。`--agent` 可重复，所以顶层
// 汇总所有写入，而不是只返回最后一个。
type Report struct {
	Schema  string   `json:"schema"`
	Repo    string   `json:"repo"`
	Agents  []string `json:"agents"`
	Results []Result `json:"results"`
	Changed bool     `json:"changed"`

	// rust-anything setup::Report 的同名字段。
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Changes []Result `json:"changes"`
	Remove  bool     `json:"remove"`
	DryRun  bool     `json:"dry_run"`
}

// ApplyMany 按顺序配置每个 agent；空列表等同于 claude（项目本地配置）。
func ApplyMany(opts Options, agents []string) (Report, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return Report{}, err
	}
	if len(agents) == 0 {
		agents = []string{"claude"}
	}
	report := Report{Schema: "golang-anything/setup@1", Repo: repo,
		Agents: []string{}, Results: []Result{}, Changes: []Result{},
		Args: []string{"mcp"}, Remove: opts.Remove, DryRun: opts.DryRun}
	report.Command = opts.Binary
	if report.Command == "" {
		report.Command, _ = os.Executable()
	}
	seen := map[string]bool{}
	for _, agent := range agents {
		agent = strings.ToLower(strings.TrimSpace(agent))
		if agent == "" || seen[agent] {
			continue
		}
		seen[agent] = true
		child := opts
		child.Agent = agent
		child.Repo = repo
		res, err := Apply(child)
		if err != nil {
			return report, err
		}
		report.Agents = append(report.Agents, agent)
		report.Results = append(report.Results, res)
		if res.Changed {
			report.Changed = true
		}
	}
	report.Changes = report.Results
	return report, nil
}

// Apply 写入/删除项目本地 MCP 配置。
func Apply(opts Options) (Result, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return Result{}, err
	}
	if opts.Agent == "" {
		opts.Agent = "claude"
	}
	opts.Agent = strings.ToLower(strings.TrimSpace(opts.Agent))
	binary := opts.Binary
	if binary == "" {
		binary, _ = os.Executable()
	}
	res := Result{
		Schema: "golang-anything/setup@1", Agent: opts.Agent, Repo: repo,
		DryRun: opts.DryRun, Remove: opts.Remove,
		Note: "项目本地配置；不修改全局 agent 配置。",
	}
	switch opts.Agent {
	case "claude":
		res.Path = filepath.Join(repo, ".mcp.json")
		res, err = claudeConfig(res, binary, opts.NoBackup)
	case "cursor":
		res.Path = filepath.Join(repo, ".cursor", "mcp.json")
		res, err = claudeConfig(res, binary, opts.NoBackup)
	case "codex":
		res.Path = filepath.Join(repo, ".codex", "config.toml")
		res, err = codexConfig(res, binary, opts.NoBackup)
	default:
		return Result{}, fmt.Errorf("setup 暂支持 claude/cursor/codex，收到 %q", opts.Agent)
	}
	if err != nil {
		return res, err
	}
	return installSkill(res, opts)
}

// skillPath 是项目本地的 workflow skill；Cursor 不读 skill，返回空。
func skillPath(repo, agent string) string {
	switch agent {
	case "claude":
		return filepath.Join(repo, ".claude", "skills", "golang-anything", "SKILL.md")
	case "codex":
		return filepath.Join(repo, ".codex", "skills", "golang-anything", "SKILL.md")
	}
	return ""
}

// installSkill 写入/删除项目本地 skill 文件；内容相同就保持不动
// （rust 的 setup::skill）。
func installSkill(res Result, opts Options) (Result, error) {
	path := skillPath(res.Repo, res.Agent)
	if path == "" {
		return res, nil
	}
	res.Skill = path
	dir := filepath.Dir(path)
	changed := false
	existed := false
	for _, file := range skillFiles {
		target := filepath.Join(dir, file.name)
		existing, readErr := os.ReadFile(target)
		if readErr == nil {
			existed = true
			if bytes.Equal(existing, file.data) {
				continue
			}
		}
		if opts.Remove {
			changed = true
			continue
		}
		changed = true
	}
	if opts.Remove {
		switch {
		case !existed:
			res.SkillAction = "absent"
			return res, nil
		case opts.DryRun:
			res.SkillAction = "removed"
			return res, nil
		}
		for _, file := range skillFiles {
			_ = os.Remove(filepath.Join(dir, file.name))
		}
		_ = os.Remove(filepath.Join(dir, "languages"))
		_ = os.Remove(dir)
		res.Changed = true
		res.SkillAction = "removed"
		return res, nil
	}
	if !changed {
		res.SkillAction = "unchanged"
		return res, nil
	}
	if existed {
		res.SkillAction = "updated"
	} else {
		res.SkillAction = "added"
	}
	if opts.DryRun {
		return res, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return res, err
	}
	for _, file := range skillFiles {
		target := filepath.Join(dir, file.name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return res, err
		}
		if err := os.WriteFile(target, file.data, 0o644); err != nil {
			return res, err
		}
	}
	res.Changed = true
	return res, nil
}

// backup 在覆盖已有配置文件前保存一份副本。首次写入（文件不存在）不备份。
func backup(res *Result, noBackup bool) error {
	existing, err := os.ReadFile(res.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if noBackup {
		return nil
	}
	path := res.Path + ".golang-anything.bak"
	if err := os.WriteFile(path, existing, 0o644); err != nil {
		return err
	}
	res.Backup = path
	return nil
}

func claudeConfig(res Result, binary string, noBackup bool) (Result, error) {
	existing, readErr := os.ReadFile(res.Path)
	config := map[string]any{}
	if readErr == nil {
		_ = json.Unmarshal(existing, &config)
	}
	servers, _ := config["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if res.Remove {
		delete(servers, "golang-anything")
	} else {
		servers["golang-anything"] = map[string]any{"command": binary, "args": []string{"mcp"}}
	}
	config["mcpServers"] = servers
	raw, _ := json.MarshalIndent(config, "", "  ")
	res.Config = string(raw) + "\n"
	if readErr == nil && string(existing) == res.Config {
		res.Note = "已是最新配置，未修改。"
		return res, nil
	}
	if res.DryRun {
		return res, nil
	}
	if err := os.MkdirAll(filepath.Dir(res.Path), 0o755); err != nil {
		return res, err
	}
	if err := backup(&res, noBackup); err != nil {
		return res, err
	}
	res.Changed = true
	return res, os.WriteFile(res.Path, []byte(res.Config), 0o644)
}

func codexConfig(res Result, binary string, noBackup bool) (Result, error) {
	existing, readErr := os.ReadFile(res.Path)
	content := string(existing)
	if res.Remove {
		// 只移除本工具追加的块；保留用户其它配置。
		start := "[mcp_servers.golang-anything]"
		if i := index(content, start); i >= 0 {
			j := len(content)
			if k := index(content[i+1:], "\n["); k >= 0 {
				j = i + 1 + k + 1
			}
			content = content[:i] + content[j:]
		}
	} else {
		if index(content, "[mcp_servers.golang-anything]") < 0 {
			if content != "" && content[len(content)-1] != '\n' {
				content += "\n"
			}
			content += "\n[mcp_servers.golang-anything]\ncommand = " + quote(binary) + "\nargs = [\"mcp\"]\n"
		}
	}
	res.Config = content
	if readErr == nil && string(existing) == content {
		res.Note = "已是最新配置，未修改。"
		return res, nil
	}
	if res.DryRun {
		return res, nil
	}
	if err := os.MkdirAll(filepath.Dir(res.Path), 0o755); err != nil {
		return res, err
	}
	if err := backup(&res, noBackup); err != nil {
		return res, err
	}
	res.Changed = true
	return res, os.WriteFile(res.Path, []byte(content), 0o644)
}

func index(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

var _ = errors.New
