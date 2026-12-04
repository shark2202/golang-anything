// Package goflow 实现引导式热路径闭环：profile -> 选函数 -> bridge -> record -> gate。
package goflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang-anything/internal/analyze"
	"golang-anything/internal/cases"
	"golang-anything/internal/model"
	"golang-anything/internal/profile"
)

// Options 配置 go。
type Options struct {
	Root     string
	Function string
	Lang     string
	Count    int
	Rounds   int
	Agent    string
	Command  []string
	Timeout  time.Duration
	// MinCases 是在 `go` 把端口交给 agent 或打开之前，录制用例里不抛错的最少条数：
	// 只用十来条（其中一半还是异常）验证的端口说明不了原程序的行为。
	MinCases int
}

// DefaultMinCases 是 min-cases 的默认值，与 rust-anything 的 go::DEFAULT_MIN_CASES 相同。
const DefaultMinCases = 20

// Result 是 go 的一次执行摘要。
type Result struct {
	Schema   string         `json:"schema"`
	Root     string         `json:"root"`
	Function string         `json:"function"`
	Unit     string         `json:"unit,omitempty"`
	Port     string         `json:"port,omitempty"`
	Profile  profile.Result `json:"profile"`
	Bridge   string         `json:"bridge,omitempty"`
	Record   string         `json:"record,omitempty"`
	Gate     string         `json:"gate,omitempty"`
	Gated    bool           `json:"gated"`
	Next     string         `json:"next"`
}

// Run 执行一次引导闭环。它不会自动编写 port.go：实现由用户或 agent 完成。
func Run(opts Options) (Result, error) {
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return Result{}, err
	}
	if len(opts.Command) == 0 {
		return Result{}, errors.New("缺少 workload：go -- <command...>")
	}
	if opts.Count <= 0 {
		opts.Count = 200
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Minute
	}
	prof, err := profile.Run(profile.Options{Repo: root, Command: opts.Command, Timeout: opts.Timeout})
	if err != nil {
		return Result{}, err
	}
	chosen := choose(prof.Hot, opts.Function)
	if chosen == nil {
		return Result{}, errors.New("没有可用的热点函数；用 --function 指定")
	}
	if chosen.MostlyWaits() {
		return Result{}, fmt.Errorf("`%s` 大部分时间（%.0f%%）在等待子进程；同样的工作移到 Go 仍然要等待，换一个热点或用 --function 明确选择",
			chosen.Name, *chosen.ChildPct)
	}
	report, err := analyze.Analyze(root, langArg(opts.Lang))
	if err != nil {
		return Result{}, err
	}
	unit := unitForFile(report, chosen.File, root)
	if unit == "" {
		return Result{}, fmt.Errorf("热点文件 %q 不在可分析单元中", chosen.File)
	}
	outDir := filepath.Join(root, "go", filepath.Base(unit))
	_ = outDir
	res := Result{
		Schema: "golang-anything/go@1", Root: root, Function: chosen.Name, Unit: unit,
		Profile: prof, Next: "实现 port 后运行 gate；go 不会自动编写 port.go。",
	}
	self, err := os.Executable()
	if err != nil {
		return res, err
	}
	bridgeArgs := []string{"bridge", root, unit, "--out", filepath.Join(root, "go", strings.TrimSuffix(filepath.Base(unit), filepath.Ext(unit))), "--force"}
	if opts.Lang != "" {
		bridgeArgs = append(bridgeArgs, "--lang", opts.Lang)
	}
	bridgeOut, err := run(self, root, bridgeArgs...)
	res.Bridge = bridgeOut
	if err != nil {
		return res, fmt.Errorf("bridge：%v\n%s", err, bridgeOut)
	}
	res.Port = filepath.Join(root, "go", strings.TrimSuffix(filepath.Base(unit), filepath.Ext(unit)))
	recordArgs := []string{"record", res.Port, "--count", fmt.Sprint(opts.Count)}
	if opts.Lang == "python" || strings.HasPrefix(strings.ToLower(filepath.Base(opts.Command[0])), "python") {
		recordArgs = append(recordArgs, "--python", opts.Command[0])
	}
	recordOut, err := run(self, root, recordArgs...)
	res.Record = recordOut
	if err != nil {
		return res, fmt.Errorf("record：%v\n%s", err, recordOut)
	}
	total, threw, err := countCases(res.Port)
	if err != nil {
		return res, fmt.Errorf("record：%w", err)
	}
	if thin := thinRecording(total, threw, opts.MinCases, res.Port, chosen.Name); thin != "" {
		res.Gated = false
		res.Next = thin
		return res, nil
	}
	gateOut, err := run(self, root, "gate", res.Port)
	res.Gate = gateOut
	res.Gated = err == nil
	if err != nil {
		res.Next = "实现 " + filepath.Join(res.Port, "port.go") + "，然后重新运行 gate；go 不会自动编写 port.go。"
	}
	return res, nil
}

func choose(hot []profile.Hot, name string) *profile.Hot {
	for i := range hot {
		h := &hot[i]
		if name != "" && h.Name == name {
			return h
		}
	}
	if name != "" {
		return nil
	}
	for i := range hot {
		h := &hot[i]
		if h.Name == "<module>" || h.Name == "(program)" || strings.Count(h.Name, "<") > 0 {
			continue
		}
		if h.File == "" || h.File == "~" || h.MostlyWaits() {
			continue
		}
		return h
	}
	return nil
}

func unitForFile(report analyze.Report, file, root string) string {
	clean := filepath.ToSlash(strings.TrimPrefix(file, root))
	clean = strings.TrimPrefix(clean, "/")
	units := report.FileUnits
	if len(units) == 0 {
		units = report.Units
	}
	for _, u := range units {
		if filepath.ToSlash(u.Path) == clean {
			return u.Path
		}
	}
	// Python profile 里常出现绝对路径；按文件名再匹配一次。
	base := filepath.Base(file)
	for _, u := range units {
		if filepath.Base(u.Path) == base {
			return u.Path
		}
	}
	return ""
}

// countCases 返回录制用例总数与其中在原程序里抛错的条数。
func countCases(port string) (total, threw int, err error) {
	f, err := os.Open(filepath.Join(port, "cases.jsonl"))
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	recs, err := cases.ReadRecorded(f)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range recs {
		if r.Err != nil {
			threw++
		}
	}
	return len(recs), threw, nil
}

// thinRecording 在“不抛错的用例太少”时给出停下来的说明，够多时返回空串：
// 十来条用例、一半还是异常的录制证明不了端口的行为（rust-anything 的 Stage::Thin）。
func thinRecording(total, threw, min int, port, fn string) string {
	ok := total - threw
	if ok >= min {
		return ""
	}
	return fmt.Sprintf(
		"%d 条录制用例（其中 %d 条在原程序里抛错），不抛错的有 %d 条，至少需要 %d 条：这么少的用例说明不了端口的行为。\n"+
			"为该函数录制更多输入：`golang-anything record %s --inputs <file>`（JSONL：{\"fn\": \"%s\", \"args\": [...]}，"+
			"参数取自真实调用和边界情况且不抛错），或提高 --count，然后重跑同一个 go。"+
			"函数本身可选输入很少时用 --min-cases 降低门槛。",
		total, threw, ok, min, port, fn)
}

func run(bin, dir string, args ...string) (string, error) {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

func langArg(s string) model.Lang {
	switch strings.ToLower(s) {
	case "python", "py":
		return model.Python
	case "java":
		return model.Java
	case "typescript", "ts", "javascript", "js":
		return model.Ts
	case "ruby", "rb":
		return model.Ruby
	case "csharp", "cs", "c#":
		return model.Csharp
	case "swift", "sw":
		return model.Swift
	}
	return ""
}

// Markdown 渲染 go 摘要。
func Markdown(r Result) string {
	var b strings.Builder
	b.WriteString("# Guided go\n\n")
	fmt.Fprintf(&b, "- Function: `%s`\n- Unit: `%s`\n- Port: `%s`\n- Gated: %v\n", r.Function, r.Unit, r.Port, r.Gated)
	if !r.Gated {
		b.WriteString("\n" + r.Next + "\n")
	}
	return b.String()
}

// JSON 便于 CLI 复用。
func JSON(r Result) (string, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	return string(b), err
}
