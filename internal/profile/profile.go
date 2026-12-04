// Package profile 运行 workload 并提取热点函数（Python cProfile / Node CPU profile）。
package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Options 配置一次 profile。
type Options struct {
	Repo    string
	Command []string
	Timeout time.Duration
	// Lang 强制选择 profiler（python/node/java）；为空时按命令名推断。
	Lang string
}

// Hot 是一个热点函数。
type Hot struct {
	Name   string  `json:"name"`
	File   string  `json:"file,omitempty"`
	Line   int     `json:"line,omitempty"`
	Calls  int64   `json:"calls,omitempty"`
	SelfMS float64 `json:"selfMs"`
	CumMS  float64 `json:"cumMs,omitempty"`
	// ChildPct 是该函数（含其调用者链上的被调用函数）等待子进程的时间占其总时间的
	// 百分比。只有 Python 与 Node 会归属；Java 的 JFR 不暴露阻塞等待，见 Notes。
	ChildPct *float64 `json:"childPct,omitempty"`
}

// MostlyWaits 报告函数的大部分时间是否花在等待子进程上：同样的工作移到 Go 仍然要
// 等待，所以不应作为移植目标。
func (h Hot) MostlyWaits() bool {
	return h.ChildPct != nil && *h.ChildPct >= 50
}

// Result 是 profile 摘要。
type Result struct {
	Schema  string   `json:"schema"`
	Repo    string   `json:"repo"`
	Tool    string   `json:"tool"`
	Command []string `json:"command"`
	Exit    int      `json:"exit"`
	Output  string   `json:"output,omitempty"`
	Hot     []Hot    `json:"hot"`
	// ChildProcesses 是归属到用户函数的子进程等待，最长在前。
	ChildProcesses []ChildProcess `json:"childProcesses,omitempty"`
	// Notes 说明 profiler 无法完成的事（如 Java 的等待归属），不静默留空。
	Notes []string `json:"notes,omitempty"`
}

// Run 执行 workload 并返回热点。
func Run(opts Options) (Result, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return Result{}, err
	}
	if len(opts.Command) == 0 {
		return Result{}, errors.New("缺少 workload 命令：profile <repo> -- <command>")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Minute
	}
	base := strings.ToLower(filepath.Base(opts.Command[0]))
	if opts.Lang != "" {
		switch strings.ToLower(opts.Lang) {
		case "python", "py":
			return runPython(repo, opts)
		case "node", "nodejs", "js", "javascript", "ts", "typescript":
			return runNode(repo, opts)
		case "java":
			return runJava(repo, opts)
		case "ruby", "rb":
			return runRuby(repo, opts)
		default:
			return Result{}, fmt.Errorf("profile --lang 支持 python/node/java/ruby，收到 %q", opts.Lang)
		}
	}
	switch {
	case strings.HasPrefix(base, "python"):
		return runPython(repo, opts)
	case base == "node" || base == "nodejs":
		return runNode(repo, opts)
	case base == "java":
		return runJava(repo, opts)
	case base == "ruby":
		return runRuby(repo, opts)
	}
	return Result{}, fmt.Errorf("profile 暂支持 python/node/java/ruby，收到 %q", opts.Command[0])
}

func runPython(repo string, opts Options) (Result, error) {
	dir, err := os.MkdirTemp("", "golang-anything-profile-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	prof := filepath.Join(dir, "profile.out")
	waitsPath := filepath.Join(dir, "child-waits.jsonl")
	hook, err := writeWaitHook("python", dir)
	if err != nil {
		return Result{}, err
	}
	args := []string{"-m", "cProfile", "-o", prof}
	rest := opts.Command[1:]
	if len(rest) >= 2 && rest[0] == "-c" {
		script := filepath.Join(dir, "workload.py")
		if err := os.WriteFile(script, []byte(rest[1]), 0o644); err != nil {
			return Result{}, err
		}
		args = append(args, script)
		args = append(args, rest[2:]...)
	} else {
		args = append(args, rest...)
	}
	cmd := exec.Command(opts.Command[0], args...)
	cmd.Dir = repo
	cmd.Env = waitEnv(hook, waitsPath, repo)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = runTimeout(cmd, opts.Timeout)
	exit := exitCode(err)
	if _, statErr := os.Stat(prof); statErr != nil {
		return Result{}, fmt.Errorf("cProfile 没有生成 profile：%v\n%s", err, out.String())
	}
	parse := `import pstats,json,sys
s=pstats.Stats(sys.argv[1]); s.sort_stats("cumulative")
rows=[]
for (file,line,name),(cc,nc,tt,ct,callers) in s.stats.items():
    rows.append({"name":name,"file":file,"line":line,"calls":nc,"selfMs":tt*1000,"cumMs":ct*1000})
rows.sort(key=lambda r:(-r["cumMs"],r["name"]))
print(json.dumps(rows[:50]))`
	parseCmd := exec.Command(opts.Command[0], "-c", parse, prof)
	var parsed bytes.Buffer
	parseCmd.Stdout = &parsed
	parseCmd.Stderr = &parsed
	if err := runTimeout(parseCmd, 30*time.Second); err != nil {
		return Result{}, fmt.Errorf("读取 cProfile：%v\n%s", err, parsed.String())
	}
	var hot []Hot
	if err := json.Unmarshal(parsed.Bytes(), &hot); err != nil {
		return Result{}, fmt.Errorf("解析 cProfile：%v\n%s", err, parsed.String())
	}
	procs := annotateWaits(hot, readChildWaits(waitsPath), repo)
	return Result{
		Schema: "golang-anything/profile@1", Repo: repo, Tool: "python-cProfile",
		Command: opts.Command, Exit: exit, Output: out.String(), Hot: hot,
		ChildProcesses: procs,
	}, nil
}

// waitEnv 让被 profile 的解释器加载钩子。已有的 PYTHONPATH 保留在后面，钩子目录
// 放在最前，保证 sitecustomize 是本次的。
func waitEnv(hook, waitsPath, repo string) []string {
	env := make([]string, 0, len(os.Environ())+4)
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "PYTHONPATH=") {
			continue
		}
		env = append(env, item)
	}
	if hook != "" {
		pyPath := filepath.Dir(hook)
		if existing := os.Getenv("PYTHONPATH"); existing != "" {
			pyPath += string(os.PathListSeparator) + existing
		}
		env = append(env, "PYTHONPATH="+pyPath)
	}
	env = append(env,
		"GOLANG_ANYTHING_CHILD_WAITS="+waitsPath,
		"GOLANG_ANYTHING_REPO="+repo,
	)
	return env
}

func runNode(repo string, opts Options) (Result, error) {
	dir, err := os.MkdirTemp("", "golang-anything-profile-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	waitsPath := filepath.Join(dir, "child-waits.jsonl")
	hook, err := writeWaitHook("node", dir)
	if err != nil {
		return Result{}, err
	}
	args := []string{"--cpu-prof", "--cpu-prof-dir=" + dir}
	if hook != "" {
		args = append(args, "--require="+hook)
	}
	args = append(args, opts.Command[1:]...)
	cmd := exec.Command(opts.Command[0], args...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(),
		"GOLANG_ANYTHING_CHILD_WAITS="+waitsPath,
		"GOLANG_ANYTHING_REPO="+repo,
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = runTimeout(cmd, opts.Timeout)
	exit := exitCode(err)
	matches, _ := filepath.Glob(filepath.Join(dir, "*.cpuprofile"))
	if len(matches) == 0 {
		return Result{}, fmt.Errorf("node 没有生成 CPU profile：%v\n%s", err, out.String())
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		return Result{}, err
	}
	hot, err := parseNodeProfile(raw)
	if err != nil {
		return Result{}, err
	}
	procs := annotateWaits(hot, readChildWaits(waitsPath), repo)
	return Result{
		Schema: "golang-anything/profile@1", Repo: repo, Tool: "node-cpu-profile",
		Command: opts.Command, Exit: exit, Output: out.String(), Hot: hot,
		ChildProcesses: procs,
	}, nil
}

func parseNodeProfile(raw []byte) ([]Hot, error) {
	var doc struct {
		Nodes []struct {
			ID        int   `json:"id"`
			HitCount  int64 `json:"hitCount"`
			Children  []int `json:"children"`
			CallFrame struct {
				FunctionName string `json:"functionName"`
				URL          string `json:"url"`
				LineNumber   int    `json:"lineNumber"`
			} `json:"callFrame"`
		} `json:"nodes"`
		Samples    []int   `json:"samples"`
		TimeDeltas []int64 `json:"timeDeltas"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	byID := map[int]*Hot{}
	children := map[int][]int{}
	for _, n := range doc.Nodes {
		name := n.CallFrame.FunctionName
		if name == "" {
			name = "(anonymous)"
		}
		byID[n.ID] = &Hot{Name: name, File: n.CallFrame.URL, Line: n.CallFrame.LineNumber + 1, Calls: n.HitCount}
		children[n.ID] = n.Children
	}
	// 将采样时间按样本归属累加到函数。
	for i, id := range doc.Samples {
		h := byID[id]
		if h == nil {
			continue
		}
		if i < len(doc.TimeDeltas) {
			h.SelfMS += float64(doc.TimeDeltas[i]) / 1000
		}
	}
	// 包含时间沿调用树自底向上累加；子进程等待归属需要它作为分母。
	memo := map[int]float64{}
	var inclusive func(id int) float64
	inclusive = func(id int) float64 {
		if v, ok := memo[id]; ok {
			return v
		}
		h := byID[id]
		if h == nil {
			return 0
		}
		memo[id] = h.SelfMS // 递归保护：环上只算一次自身
		total := h.SelfMS
		for _, c := range children[id] {
			if c != id {
				total += inclusive(c)
			}
		}
		memo[id] = total
		return total
	}
	for id, h := range byID {
		h.CumMS = inclusive(id)
	}
	var hot []Hot
	for _, h := range byID {
		if h.SelfMS > 0 || h.CumMS > 0 {
			hot = append(hot, *h)
		}
	}
	sort.Slice(hot, func(i, j int) bool {
		if hot[i].CumMS != hot[j].CumMS {
			return hot[i].CumMS > hot[j].CumMS
		}
		return hot[i].Name < hot[j].Name
	})
	if len(hot) > 50 {
		hot = hot[:50]
	}
	return hot, nil
}

func runTimeout(cmd *exec.Cmd, timeout time.Duration) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		<-done
		return errors.New("超时")
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if e, ok := err.(*exec.ExitError); ok {
		return e.ExitCode()
	}
	return -1
}

// Markdown 渲染热点表。
func Markdown(r Result) string {
	var b strings.Builder
	b.WriteString("# Profile\n\n")
	fmt.Fprintf(&b, "- Tool: `%s`\n- Command: `%s`\n- Exit: %d\n", r.Tool, strings.Join(r.Command, " "), r.Exit)
	for _, note := range r.Notes {
		fmt.Fprintf(&b, "- Note: %s\n", note)
	}
	b.WriteString("\n| Function | Self ms | Cum ms | Child wait | Calls | Location |\n|---|---:|---:|---:|---:|---|\n")
	for _, h := range r.Hot {
		loc := h.File
		if h.Line > 0 {
			loc += ":" + strconv.Itoa(h.Line)
		}
		child := "—"
		if h.ChildPct != nil {
			child = fmt.Sprintf("%.0f%%", *h.ChildPct)
		}
		fmt.Fprintf(&b, "| `%s` | %.1f | %.1f | %s | %d | %s |\n", h.Name, h.SelfMS, h.CumMS, child, h.Calls, loc)
	}
	if len(r.ChildProcesses) > 0 {
		b.WriteString("\n## Child processes\n\n| Function | Command | Wait ms | Location |\n|---|---|---:|---|\n")
		for _, p := range r.ChildProcesses {
			loc := p.File
			if p.Line > 0 {
				loc += ":" + strconv.Itoa(p.Line)
			}
			fmt.Fprintf(&b, "| `%s` | `%s` | %.1f | %s |\n", p.Function, p.Command, p.MS, loc)
		}
	}
	return b.String()
}

func runJava(repo string, opts Options) (Result, error) {
	jfr, err := exec.LookPath("jfr")
	if err != nil {
		return Result{}, errors.New("Java profile 需要 jfr（JDK 17+）")
	}
	dir, err := os.MkdirTemp("", "golang-anything-jfr-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	rec := filepath.Join(dir, "profile.jfr")
	args := []string{"-XX:StartFlightRecording=filename=" + rec + ",settings=profile,dumponexit=true"}
	args = append(args, opts.Command[1:]...)
	cmd := exec.Command(opts.Command[0], args...)
	cmd.Dir = repo
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = runTimeout(cmd, opts.Timeout)
	exit := exitCode(err)
	pr := exec.Command(jfr, "print", "--json", "--events", "jdk.ExecutionSample", rec)
	var raw bytes.Buffer
	pr.Stdout = &raw
	pr.Stderr = &raw
	if err := runTimeout(pr, 60*time.Second); err != nil {
		return Result{}, fmt.Errorf("jfr print：%v\n%s", err, raw.String())
	}
	hot := parseJavaJFR(raw.Bytes())
	return Result{Schema: "golang-anything/profile@1", Repo: repo, Tool: "java-jfr",
		Command: opts.Command, Exit: exit, Output: out.String(), Hot: hot,
		Notes: []string{"Java：JFR ExecutionSample 不记录阻塞在子进程上的等待，childPct 不归属；等待归属目前只支持 Python 与 Node。"}}, nil
}

func parseJavaJFR(raw []byte) []Hot {
	var doc any
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	counts := map[string]int{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if ev, ok := x["values"].(map[string]any); ok {
				if st, ok := ev["stackTrace"].(map[string]any); ok {
					if frames, ok := st["frames"].([]any); ok && len(frames) > 0 {
						if f, ok := frames[0].(map[string]any); ok {
							name := ""
							if m, ok := f["method"].(map[string]any); ok {
								name, _ = m["name"].(string)
								if typ, _ := m["type"].(string); typ != "" {
									name = typ + "." + name
								}
							}
							if name != "" {
								counts[name]++
							}
						}
					}
				}
			}
			for _, v := range x {
				walk(v)
			}
		case []any:
			for _, v := range x {
				walk(v)
			}
		}
	}
	walk(doc)
	var hot []Hot
	for name, n := range counts {
		hot = append(hot, Hot{Name: name, Calls: int64(n), SelfMS: float64(n)})
	}
	sort.Slice(hot, func(i, j int) bool { return hot[i].Calls > hot[j].Calls })
	if len(hot) > 50 {
		hot = hot[:50]
	}
	return hot
}
