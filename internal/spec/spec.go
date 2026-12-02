// Package spec 实现“先写规格、再写实现”的新应用脚手架：
// new 写出 spec/SPEC.md、spec/cases 和一个能构建的 Go main；
// approve 由用户批准用例；check 判定应用是否完成（批准且通过、没有未决问题）。
package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/proc"
)

const (
	CasesDir  = "spec/cases"
	SpecFile  = "spec/SPEC.md"
	RulesFile = "spec/RULES.md"
	Approved  = "spec/approved.json"
	Config    = "golang-anything.json"
)

// NewOutcome 是 new --json 的形状。
type NewOutcome struct {
	Dir   string   `json:"dir"`
	Name  string   `json:"name"`
	Files []string `json:"files"`
}

var nameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// New 在空目录里搭一个新应用。
func New(dir string, name string) (NewOutcome, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return NewOutcome{}, err
	}
	if info, err := os.Stat(abs); err == nil {
		if !info.IsDir() {
			return NewOutcome{}, fmt.Errorf("%s 是文件", abs)
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			return NewOutcome{}, err
		}
		if len(entries) > 0 {
			return NewOutcome{}, fmt.Errorf("%s 已有文件；new 只写空目录或新目录", abs)
		}
	}
	if name == "" {
		name = filepath.Base(abs)
	}
	if !nameRe.MatchString(name) {
		return NewOutcome{}, fmt.Errorf("%q 不是合法的应用名：字母开头，只含字母、数字、- 和 _（用 --name）", name)
	}
	files := map[string]string{
		"go.mod": fmt.Sprintf("module %s\n\ngo 1.22\n", name),
		"main.go": fmt.Sprintf("package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tfmt.Fprintln(os.Stderr, %q)\n\tos.Exit(1)\n}\n",
			name+": not written yet, see spec/SPEC.md"),
		".gitignore": "/target\n/.golang-anything/\n",
		SpecFile:     specTemplate(name),
		RulesFile:    "# Rules\n\nBehavior the app must keep, learned from corrections. Add one with `golang-anything rules --add`.\n\n",
		filepath.ToSlash(filepath.Join(CasesDir, Config)): fmt.Sprintf(
			"{\n  \"schema\": \"golang-anything/app-cases@1\",\n  \"name\": %q,\n  \"run\": [\"go\", \"run\", \".\"]\n}\n", name),
		filepath.ToSlash(filepath.Join(CasesDir, "hello.toml")):   "args = [\"world\"]\nstatus.code = 0\n",
		filepath.ToSlash(filepath.Join(CasesDir, "hello.stdout")): "Hello, world!\n",
	}
	var written []string
	for rel, text := range files {
		path := filepath.Join(abs, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return NewOutcome{}, err
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return NewOutcome{}, err
		}
		written = append(written, rel)
	}
	sort.Strings(written)
	return NewOutcome{Dir: abs, Name: name, Files: written}, nil
}

func specTemplate(name string) string {
	return fmt.Sprintf(`# %s

What %s does, in a few sentences: who runs it, what goes in, what comes out.

## Inputs

Arguments, standard input and files it reads.

## Outputs

What it prints, the files it writes and its exit codes.

## Errors

What it does with bad input: the message, where it goes and the exit code.

## Out of scope

What it does not do.

## Open questions

One line per question the spec does not answer yet, as `+"`- [ ] the question`"+`. Once the user
answers, write it as `+"`- [x] the question: the answer`"+`. `+"`golang-anything spec check`"+` does not
call the app done while a question is open.
`, name, name)
}

// Shown 是 approve 结果里的一条用例预览。
type Shown struct {
	Name   string   `json:"name"`
	Args   []string `json:"args"`
	Stdout *string  `json:"stdout,omitempty"`
}

// ApproveOutcome 是 spec approve --json 的形状。
type ApproveOutcome struct {
	File      string   `json:"file"`
	Approved  []Shown  `json:"approved"`
	Unchanged []string `json:"unchanged"`
	Forgotten []string `json:"forgotten"`
}

type approval struct {
	Hash string `json:"hash"`
	At   string `json:"at"`
}

type approvals struct {
	Schema string              `json:"schema"`
	Cases  map[string]approval `json:"cases"`
}

// Approve 批准 spec/cases 下的用例（全部或点名的）。
func Approve(dir string, only []string) (ApproveOutcome, error) {
	root, err := ensureNewApp(dir)
	if err != nil {
		return ApproveOutcome{}, err
	}
	cases, err := listCases(root)
	if err != nil {
		return ApproveOutcome{}, err
	}
	if len(cases) == 0 {
		return ApproveOutcome{}, fmt.Errorf("%s 没有用例可批准", CasesDir)
	}
	names := make([]string, len(cases))
	for i, c := range cases {
		names[i] = c.Name
	}
	picked := names
	if len(only) > 0 {
		for _, want := range only {
			if !contains(names, want) {
				return ApproveOutcome{}, fmt.Errorf("没有名为 %s 的用例；现有：%s", want, strings.Join(names, ", "))
			}
		}
		picked = only
	}
	old, err := loadApprovals(root)
	if err != nil {
		return ApproveOutcome{}, err
	}
	forgotten := []string{}
	if len(only) == 0 {
		for name := range old.Cases {
			if !contains(names, name) {
				forgotten = append(forgotten, name)
				delete(old.Cases, name)
			}
		}
	}
	sort.Strings(forgotten)
	at := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	out := ApproveOutcome{File: filepath.Join(root, Approved)}
	for _, c := range cases {
		if !contains(picked, c.Name) {
			continue
		}
		hash, err := caseHash(root, c.Name)
		if err != nil {
			return ApproveOutcome{}, err
		}
		if a, ok := old.Cases[c.Name]; ok && a.Hash == hash {
			out.Unchanged = append(out.Unchanged, c.Name)
			continue
		}
		old.Cases[c.Name] = approval{Hash: hash, At: at}
		stdout := c.Stdout
		shown := Shown{Name: c.Name, Args: c.Args}
		if stdout != "" {
			shown.Stdout = &stdout
		}
		out.Approved = append(out.Approved, shown)
	}
	old.Schema = "golang-anything/spec-approved@1"
	b, _ := json.MarshalIndent(old, "", "  ")
	if err := os.WriteFile(filepath.Join(root, Approved), append(b, '\n'), 0o644); err != nil {
		return ApproveOutcome{}, err
	}
	return out, nil
}

// Standing 是一条用例相对批准记录的状态。
type Standing string

const (
	ApprovedStanding Standing = "approved"
	Changed          Standing = "changed"
	Draft            Standing = "draft"
)

// CaseResult 是一条用例的检查结果。
type CaseResult struct {
	Name     string   `json:"name"`
	Standing Standing `json:"standing"`
	Passed   bool     `json:"passed"`
}

// Count 是批准用例的通过数。
type Count struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
}

// CheckOutcome 是 spec check --json 的形状。
type CheckOutcome struct {
	Schema        string       `json:"schema"`
	At            string       `json:"at"`
	App           string       `json:"app"`
	Done          bool         `json:"done"`
	Approved      Count        `json:"approved"`
	Cases         []CaseResult `json:"cases"`
	Removed       []string     `json:"removed"`
	Failures      []any        `json:"failures"`
	OpenQuestions []string     `json:"open_questions"`
	Checks        []any        `json:"checks"`
	Next          string       `json:"next,omitempty"`
}

// Check 构建应用并逐条回放用例。
func Check(dir, only string) (CheckOutcome, error) {
	root, err := ensureNewApp(dir)
	if err != nil {
		return CheckOutcome{}, err
	}
	cases, err := listCases(root)
	if err != nil {
		return CheckOutcome{}, err
	}
	out := CheckOutcome{Schema: "rust-anything/spec-check@1",
		At: time.Now().UTC().Format("2006-01-02T15:04:05Z"), App: filepath.Base(root),
		Cases: []CaseResult{}, Removed: []string{}, Failures: []any{}, Checks: []any{}}
	if only != "" {
		var picked []caseSpec
		for _, c := range cases {
			if c.Name == only {
				picked = append(picked, c)
			}
		}
		if len(picked) == 0 {
			return out, fmt.Errorf("没有名为 %s 的用例", only)
		}
		cases = picked
	}
	bin := filepath.Join(root, ".golang-anything", "spec-app")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return out, err
	}
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = root
	if output, err := proc.Run(build, 5*time.Minute); err != nil {
		out.Checks = append(out.Checks, map[string]any{"name": "build", "passed": false, "detail": strings.TrimSpace(output)})
		out.Next = "fix the build (see `build`)"
		out.OpenQuestions = openQuestions(root)
		return out, nil
	}
	out.Checks = append(out.Checks, map[string]any{"name": "build", "passed": true, "detail": "ok"})
	out.Checks = append(out.Checks, goChecks(root)...)
	old, err := loadApprovals(root)
	if err != nil {
		return out, err
	}
	approvedTotal, approvedPassed := 0, 0
	for _, c := range cases {
		hash, err := caseHash(root, c.Name)
		if err != nil {
			return out, err
		}
		standing := Draft
		if a, ok := old.Cases[c.Name]; ok {
			if a.Hash == hash {
				standing = ApprovedStanding
			} else {
				standing = Changed
			}
		}
		passed := runCase(root, bin, c, &out)
		out.Cases = append(out.Cases, CaseResult{Name: c.Name, Standing: standing, Passed: passed})
		if standing != Draft {
			approvedTotal++
			if standing == ApprovedStanding && passed {
				approvedPassed++
			}
		}
	}
	out.Approved = Count{Passed: approvedPassed, Total: approvedTotal}
	for name := range old.Cases {
		if only != "" {
			break
		}
		found := false
		for _, c := range cases {
			if c.Name == name {
				found = true
				break
			}
		}
		if !found {
			out.Removed = append(out.Removed, name)
		}
	}
	sort.Strings(out.Removed)
	text, _ := os.ReadFile(filepath.Join(root, SpecFile))
	for _, line := range strings.Split(string(text), "\n") {
		if q := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "- [ ]")); strings.HasPrefix(strings.TrimSpace(line), "- [ ]") && q != "" {
			out.OpenQuestions = append(out.OpenQuestions, q)
		}
	}
	checksOK := true
	for _, raw := range out.Checks {
		if c, ok := raw.(map[string]any); ok {
			if passed, _ := c["passed"].(bool); !passed {
				checksOK = false
				break
			}
		}
	}
	out.Done = approvedTotal > 0 && approvedPassed == approvedTotal && len(out.Removed) == 0 && len(out.OpenQuestions) == 0 && len(out.Failures) == 0 && checksOK
	switch {
	case !out.Done && len(out.Removed) > 0:
		out.Next = "approved cases were removed: " + strings.Join(out.Removed, ", ")
	case !out.Done && approvedTotal == 0:
		out.Next = "no case is approved yet: ask the user to run `golang-anything spec approve`"
	case !out.Done && len(out.Failures) > 0:
		out.Next = fmt.Sprintf("make the approved cases pass; %d of %d fail", approvedTotal-approvedPassed, approvedTotal)
	case !out.Done && len(out.OpenQuestions) > 0:
		out.Next = "ask the user: " + out.OpenQuestions[0]
	}
	return out, nil
}

// goChecks 是 rust spec check 的 fmt/clippy/unsafe/placeholders 的 Go 对应：
// gofmt、go vet、unsafe 使用、以及 TODO/未实现标记。
func goChecks(root string) []any {
	checks := []any{}
	files, _ := filepath.Glob(filepath.Join(root, "*.go"))
	if len(files) > 0 {
		cmd := exec.Command("gofmt", append([]string{"-l"}, files...)...)
		cmd.Dir = root
		if out, err := proc.Run(cmd, 2*time.Minute); err != nil || strings.TrimSpace(out) != "" {
			checks = append(checks, map[string]any{"name": "fmt", "passed": false, "detail": strings.TrimSpace(out)})
		} else {
			checks = append(checks, map[string]any{"name": "fmt", "passed": true, "detail": "ok"})
		}
	}
	cmd := exec.Command("go", "vet", "./...")
	cmd.Dir = root
	if out, err := proc.Run(cmd, 5*time.Minute); err != nil {
		checks = append(checks, map[string]any{"name": "vet", "passed": false, "detail": strings.TrimSpace(out)})
	} else {
		checks = append(checks, map[string]any{"name": "vet", "passed": true, "detail": "ok"})
	}
	var unsafeUse, placeholders []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			if info != nil && info.IsDir() && (info.Name() == ".golang-anything" || info.Name() == "spec") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		for i, line := range strings.Split(string(b), "\n") {
			code := line
			if j := strings.Index(code, "//"); j >= 0 {
				code = code[:j]
			}
			if strings.Contains(code, `"unsafe"`) || strings.Contains(code, "unsafe.") {
				unsafeUse = append(unsafeUse, fmt.Sprintf("%s:%d", filepath.ToSlash(rel), i+1))
			}
			// TODO 最常见的写法是注释；注释里的也要算占位符。
			if strings.Contains(line, "TODO") || strings.Contains(line, "not implemented") {
				placeholders = append(placeholders, fmt.Sprintf("%s:%d", filepath.ToSlash(rel), i+1))
			}
		}
		return nil
	})
	if len(unsafeUse) > 0 {
		checks = append(checks, map[string]any{"name": "unsafe", "passed": false, "detail": strings.Join(unsafeUse, ", ")})
	} else {
		checks = append(checks, map[string]any{"name": "unsafe", "passed": true, "detail": "no unsafe"})
	}
	if len(placeholders) > 0 {
		checks = append(checks, map[string]any{"name": "placeholders", "passed": false, "detail": strings.Join(placeholders, ", ")})
	} else {
		checks = append(checks, map[string]any{"name": "placeholders", "passed": true, "detail": "no TODO/not implemented"})
	}
	return checks
}

type caseSpec struct {
	Name   string
	Args   []string
	Status int
	Stdout string
}

func listCases(root string) ([]caseSpec, error) {
	dir := filepath.Join(root, CasesDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []caseSpec
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".toml")
		c, err := parseCase(dir, name)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// parseCase 读取 new 写出的那部分 TOML：args、status.code 与同名的 .stdout 文件。
func parseCase(dir, name string) (caseSpec, error) {
	c := caseSpec{Name: name}
	b, err := os.ReadFile(filepath.Join(dir, name+".toml"))
	if err != nil {
		return c, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "args") && strings.Contains(line, "=") {
			value := strings.TrimSpace(strings.SplitN(line, "=", 2)[1])
			if err := json.Unmarshal([]byte(value), &c.Args); err != nil {
				return c, fmt.Errorf("%s: args: %w", name, err)
			}
		}
		if strings.HasPrefix(line, "status.code") && strings.Contains(line, "=") {
			value := strings.TrimSpace(strings.SplitN(line, "=", 2)[1])
			n, err := strconv.Atoi(value)
			if err != nil {
				return c, fmt.Errorf("%s: status.code: %w", name, err)
			}
			c.Status = n
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, name+".stdout")); err == nil {
		c.Stdout = string(b)
	}
	return c, nil
}

func runCase(root, bin string, c caseSpec, out *CheckOutcome) bool {
	cmd := exec.Command(bin, c.Args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CI=1")
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		out.Failures = append(out.Failures, map[string]any{"case": c.Name, "problems": []any{map[string]any{"field": "run", "detail": err.Error()}}})
		return false
	}
	if code != c.Status {
		out.Failures = append(out.Failures, map[string]any{"case": c.Name, "problems": []any{map[string]any{
			"field": "exit", "detail": fmt.Sprintf("want %d, got %d", c.Status, code)}}})
		return false
	}
	if c.Stdout != "" && stdout.String() != c.Stdout {
		out.Failures = append(out.Failures, map[string]any{"case": c.Name, "problems": []any{map[string]any{
			"field": "stdout", "detail": "stdout differs from " + c.Name + ".stdout"}}})
		return false
	}
	return true
}

func ensureNewApp(dir string) (string, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(root, CasesDir, Config)); err != nil {
		return "", fmt.Errorf("%s 没有 %s/%s：先用 `golang-anything new` 建应用", root, CasesDir, Config)
	}
	return root, nil
}

func loadApprovals(root string) (approvals, error) {
	out := approvals{Schema: "golang-anything/spec-approved@1", Cases: map[string]approval{}}
	b, err := os.ReadFile(filepath.Join(root, Approved))
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, fmt.Errorf("解析 %s：%w", Approved, err)
	}
	if out.Cases == nil {
		out.Cases = map[string]approval{}
	}
	return out, nil
}

// caseHash 覆盖 cases 的配置、同名前缀的文件与 in/out 目录；编辑用例后必须重新批准。
func caseHash(root, name string) (string, error) {
	dir := filepath.Join(root, CasesDir)
	h := sha256.New()
	config, _ := os.ReadFile(filepath.Join(dir, Config))
	h.Write(config)
	var files []string
	for _, ext := range []string{"toml", "stdin", "stdout", "stderr", "removed", "effects"} {
		path := filepath.Join(dir, name+"."+ext)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			files = append(files, path)
		}
	}
	for _, side := range []string{"in", "out"} {
		base := filepath.Join(dir, name+"."+side)
		_ = filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				files = append(files, path)
			}
			return nil
		})
	}
	sort.Strings(files)
	for _, path := range files {
		rel, _ := filepath.Rel(dir, path)
		h.Write([]byte(rel))
		h.Write([]byte{0})
		b, _ := os.ReadFile(path)
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func openQuestions(root string) []string {
	b, _ := os.ReadFile(filepath.Join(root, SpecFile))
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "- [ ]") {
			if q := strings.TrimSpace(strings.TrimPrefix(t, "- [ ]")); q != "" {
				out = append(out, q)
			}
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// IsNewApp 报告目录是否是 new 写出的应用布局。
func IsNewApp(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, CasesDir, Config))
	return err == nil
}

// OpenQuestions 是 SPEC.md 里仍未回答的问题。
func OpenQuestions(dir string) []string { return openQuestions(dir) }

// ApproveText 是 spec approve 的人读输出。
func ApproveText(out ApproveOutcome) string {
	var b strings.Builder
	for _, s := range out.Approved {
		fmt.Fprintf(&b, "Approved %s: %s\n", s.Name, strings.Join(s.Args, " "))
		if s.Stdout != nil {
			for _, line := range strings.Split(strings.TrimRight(*s.Stdout, "\n"), "\n") {
				fmt.Fprintf(&b, "    %s\n", line)
			}
		}
	}
	if len(out.Unchanged) > 0 {
		fmt.Fprintf(&b, "Already approved: %s\n", strings.Join(out.Unchanged, ", "))
	}
	if len(out.Forgotten) > 0 {
		fmt.Fprintf(&b, "No longer in the spec: %s\n", strings.Join(out.Forgotten, ", "))
	}
	fmt.Fprintf(&b, "Saved in %s\n", out.File)
	return b.String()
}

// Text 是 spec check 的人读输出。
func Text(out CheckOutcome) string {
	var b strings.Builder
	state := "not done"
	if out.Done {
		state = "done"
	}
	fmt.Fprintf(&b, "%s: %s\n", out.App, state)
	fmt.Fprintf(&b, "  approved cases: %d of %d pass\n", out.Approved.Passed, out.Approved.Total)
	for _, c := range out.Cases {
		if c.Standing != ApprovedStanding || !c.Passed {
			fmt.Fprintf(&b, "  %s: %s, %s\n", c.Name, c.Standing, map[bool]string{true: "passes", false: "fails"}[c.Passed])
		}
	}
	for _, q := range out.OpenQuestions {
		fmt.Fprintf(&b, "  open question: %s\n", q)
	}
	if out.Next != "" {
		fmt.Fprintf(&b, "  next: %s\n", out.Next)
	}
	return b.String()
}
