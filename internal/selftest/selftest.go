// Package selftest 检查“检查本身能不能抓住它声称能抓住的东西”。
//
// 对每个有可用运行时的源语言，建一个内置 fixture：bridge -> record -> 正确端口
// 必须 diff/gate 通过；再种一个错误端口，diff 必须拒绝。另检查 go/gofmt、
// schema 编译与 MCP prompts。最近一版只跑 Python；缺运行时时记 skipped。
package selftest

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/mcp"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
	"golang-anything/internal/pyparse"
	"golang-anything/internal/schema"
	"golang-anything/internal/version"
)

// Status 与 rust-anything 的 selftest::Status 同名。
type Status string

const (
	Caught     Status = "caught"
	NotCaught  Status = "not-caught"
	KnownGap   Status = "known-gap"
	Passed     Status = "passed"
	Failed     Status = "failed"
	Unexpected Status = "unexpected"
	Skipped    Status = "skipped"
)

// Row 是一条检查结果。
type Row struct {
	Language string `json:"language"`
	ID       string `json:"id"`
	Bug      string `json:"bug"`
	Status   Status `json:"status"`
	By       string `json:"by"`
	Detail   string `json:"detail"`
}

// NotRun 是没跑的语言与原因。
type NotRun struct {
	Language string `json:"language"`
	Reason   string `json:"reason"`
}

// Report 是 selftest --json 的形状（rust 同形）。
type Report struct {
	Schema string   `json:"schema"`
	Passed bool     `json:"passed"`
	Strict bool     `json:"strict"`
	Rows   []Row    `json:"rows"`
	NotRun []NotRun `json:"not_run"`
	// Go 扩展：scratch 与 version。
	Scratch string `json:"scratch,omitempty"`
	Version string `json:"version,omitempty"`
	// Counts 是各 status 的行数（Go 扩展；rust 用 Report::count 计算）。
	Counts map[string]int `json:"counts,omitempty"`
}

// Options 配置一次 selftest。
type Options struct {
	Langs  []string
	Keep   bool
	Strict bool
	Only   []string
}

// Run 跑全部检查；passed 为 false 时调用方退出 1。
func Run(opts Options) Report {
	report := Report{Schema: "rust-anything/selftest@1", Strict: opts.Strict,
		Rows: []Row{}, NotRun: []NotRun{}, Version: version.Version}
	only := map[string]bool{}
	for _, id := range opts.Only {
		only[id] = true
	}
	add := func(row Row) {
		if len(only) > 0 && !only[row.ID] {
			return
		}
		report.Rows = append(report.Rows, row)
	}

	if path, err := exec.LookPath("go"); err != nil {
		add(Row{Language: "toolchain", ID: "go", Bug: "go on PATH", Status: Failed, By: "lookpath", Detail: err.Error()})
	} else {
		out, err := proc.Run(exec.Command(path, "version"), 30*time.Second)
		status := Passed
		detail := strings.TrimSpace(out)
		if err != nil {
			status, detail = Failed, err.Error()
		}
		add(Row{Language: "toolchain", ID: "go", Bug: "go on PATH", Status: status, By: "go version", Detail: detail})
	}
	if path, err := exec.LookPath("gofmt"); err != nil {
		add(Row{Language: "toolchain", ID: "gofmt", Bug: "gofmt on PATH", Status: Failed, By: "lookpath", Detail: err.Error()})
	} else {
		add(Row{Language: "toolchain", ID: "gofmt", Bug: "gofmt on PATH", Status: Passed, By: "gofmt", Detail: path})
	}
	if missing := missingSchemas(); len(missing) > 0 {
		add(Row{Language: "schema", ID: "schemas", Bug: "checked-in JSON schemas compile", Status: Failed,
			By: "schema.Schema", Detail: strings.Join(missing, "; ")})
	} else {
		add(Row{Language: "schema", ID: "schemas", Bug: "checked-in JSON schemas compile", Status: Passed,
			By: "schema.Schema", Detail: fmt.Sprintf("%d schemas", len(schema.Names))})
	}
	if hasPrompt() {
		add(Row{Language: "mcp", ID: "prompts", Bug: "MCP prompts are listed", Status: Passed, By: "mcp.ListPrompts", Detail: "port_unit, port_whole_app"})
	} else {
		add(Row{Language: "mcp", ID: "prompts", Bug: "MCP prompts are listed", Status: Failed, By: "mcp.ListPrompts", Detail: "missing port_unit/port_whole_app"})
	}

	python, ok := proc.FindPython()
	if !ok || !wantsLang(opts.Langs, "python") {
		report.NotRun = append(report.NotRun, NotRun{Language: "python", Reason: "没有可运行的 python3，或 --lang 没有点名"})
		add(Row{Language: "python", ID: "e2e-python", Bug: "built-in fixture end to end", Status: Skipped, By: "python", Detail: "no python3"})
	} else {
		scratch, err := os.MkdirTemp("", "golang-anything-selftest-*")
		if err == nil {
			report.Scratch = scratch
			if !opts.Keep {
				defer os.RemoveAll(scratch)
			}
			e2eRows, err := pythonE2E(scratch, python)
			if err != nil {
				add(Row{Language: "python", ID: "e2e-python", Bug: "built-in fixture end to end", Status: Unexpected, By: "bridge/record", Detail: err.Error()})
			} else {
				for _, row := range e2eRows {
					add(row)
				}
			}
		}
	}

	node, nodeErr := exec.LookPath("node")
	if nodeErr != nil || !wantsLang(opts.Langs, "ts") {
		report.NotRun = append(report.NotRun, NotRun{Language: "ts", Reason: "没有可运行的 node，或 --lang 没有点名"})
		add(Row{Language: "ts", ID: "e2e-ts", Bug: "built-in fixture end to end", Status: Skipped, By: "node", Detail: "no node"})
	} else {
		tsScratch, err := os.MkdirTemp("", "golang-anything-selftest-ts-*")
		if err == nil {
			if report.Scratch == "" {
				report.Scratch = tsScratch
			} else {
				report.Scratch += string(os.PathListSeparator) + tsScratch
			}
			if !opts.Keep {
				defer os.RemoveAll(tsScratch)
			}
			tsRows, err := tsE2E(tsScratch, node)
			if err != nil {
				add(Row{Language: "ts", ID: "e2e-ts", Bug: "built-in fixture end to end", Status: Unexpected, By: "bridge/record", Detail: err.Error()})
			} else {
				for _, row := range tsRows {
					add(row)
				}
			}
		}
	}

	report.Counts = map[string]int{}
	for _, row := range report.Rows {
		report.Counts[string(row.Status)]++
	}
	report.Passed = true
	for _, row := range report.Rows {
		switch row.Status {
		case Failed, NotCaught, Unexpected:
			report.Passed = false
		case KnownGap:
			if opts.Strict {
				report.Passed = false
			}
		}
	}
	return report
}

func wantsLang(langs []string, name string) bool {
	if len(langs) == 0 {
		return true
	}
	for _, l := range langs {
		if strings.EqualFold(l, name) {
			return true
		}
	}
	return false
}

func missingSchemas() []string {
	var missing []string
	for _, name := range schema.Names {
		if _, err := schema.Schema(name); err != nil {
			missing = append(missing, name+": "+err.Error())
		}
	}
	return missing
}

func hasPrompt() bool {
	list := mcp.ListPrompts()
	prompts, _ := list["prompts"].([]any)
	found := map[string]bool{}
	for _, p := range prompts {
		if m, ok := p.(map[string]any); ok {
			if name, ok := m["name"].(string); ok {
				found[name] = true
			}
		}
	}
	return found["port_unit"] && found["port_whole_app"]
}

// pythonE2E 建一个内置 fixture，验证正确端口通过、错误端口被 diff 拒绝。
func pythonE2E(root, python string) ([]Row, error) {
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return nil, err
	}
	// 与 rust-anything 的 selftest 内置原件同形：一个不会抛错的整数函数、
	// 一个在空输入上抛 ValueError 的字符串函数、一个浮点函数（容差检查用）。
	src := "def add(a: int, b: int) -> int:\n    return a ^ b ^ 25214903917\n\n\n" +
		"def shout(text: str) -> str:\n    if len(text) == 0:\n        raise ValueError(\"text must not be empty\")\n    return text + \"!\"\n\n\n" +
		"def half(x: float) -> float:\n    return x / 2\n"
	if err := os.WriteFile(filepath.Join(repo, "calc.py"), []byte(src), 0o644); err != nil {
		return nil, err
	}
	unit := pyparse.Parse("calc.py", []byte(src))
	if len(unit.Funcs) != 3 {
		return nil, errors.New("fixture did not parse to three functions")
	}
	port := filepath.Join(root, "calc")
	m := model.Manifest{
		Lang: model.Python, Root: repo, Unit: "calc.py", SourceRoot: repo,
		Module: "calc", Package: "calc", GoModule: "golang-anything.local/calc",
		Functions: unit.Funcs, Classes: unit.Classes,
	}
	if err := gotarget.WritePort(m, port, true); err != nil {
		return nil, fmt.Errorf("bridge: %w", err)
	}
	if _, err := gotarget.Record(port, gotarget.RecordOptions{Runs: 2, Count: 10, Timeout: 30 * time.Second, Python: python}); err != nil {
		return nil, fmt.Errorf("record: %w", err)
	}
	good := fixturePort(correctAdd, correctShout, correctHalf, errorsImport)
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(good), 0o644); err != nil {
		return nil, err
	}
	rows := []Row{}
	diff, err := gotarget.Diff(port, 0, false)
	if err != nil && diff.Failed == 0 {
		return nil, fmt.Errorf("diff correct port: %w", err)
	}
	if diff.Failed == 0 {
		rows = append(rows, Row{Language: "python", ID: "good-port-python", Bug: "correct port (must pass)",
			Status: Passed, By: "diff", Detail: fmt.Sprintf("%d/%d cases", diff.Passed, diff.Cases)})
	} else {
		rows = append(rows, Row{Language: "python", ID: "good-port-python", Bug: "correct port (must pass)",
			Status: Failed, By: "diff", Detail: fmt.Sprintf("%d/%d cases", diff.Passed, diff.Cases)})
	}
	bad := fixturePort("\treturn 0, nil", correctShout, correctHalf, errorsImport)
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(bad), 0o644); err != nil {
		return nil, err
	}
	badDiff, err := gotarget.Diff(port, 0, false)
	if err != nil && badDiff.Failed == 0 {
		return nil, fmt.Errorf("diff wrong port: %w", err)
	}
	if badDiff.Failed > 0 {
		rows = append(rows, Row{Language: "python", ID: "wrong-port-python", Bug: "wrong port (must fail)",
			Status: Caught, By: "diff", Detail: fmt.Sprintf("%d cases differ", badDiff.Failed)})
	} else {
		rows = append(rows, Row{Language: "python", ID: "wrong-port-python", Bug: "wrong port (must fail)",
			Status: NotCaught, By: "diff", Detail: "diff accepted a wrong port"})
	}
	rows = append(rows, plantRows(root, port)...)
	return rows, nil
}

// Selftest 是 Run 的别名，和 rust-anything 的 selftest 函数同名。
func Selftest(opts Options) Report { return Run(opts) }

// Count 统计某一状态的行数（rust Report::count）。
func (r Report) Count(status Status) int {
	n := 0
	for _, row := range r.Rows {
		if row.Status == status {
			n++
		}
	}
	return n
}

// Text 是 selftest 的人读输出。
func Text(r Report) string {
	var b strings.Builder
	for _, row := range r.Rows {
		fmt.Fprintf(&b, "%-11s %-22s %s  %s\n", row.Status, row.ID, row.By, row.Detail)
	}
	for _, nr := range r.NotRun {
		fmt.Fprintf(&b, "%-11s %-22s %s\n", "not-run", nr.Language, nr.Reason)
	}
	fmt.Fprintf(&b, "selftest %s\n", map[bool]string{true: "passed", false: "FAILED"}[r.Passed])
	return b.String()
}
