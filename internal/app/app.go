// Package app 实现整应用的黑盒录制、回放、漂移检查和 Go 前门。
// 它不解析应用内部结构：原始程序始终是事实来源。
package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/sandbox"
	walkpkg "golang-anything/internal/walk"
)

const (
	// CasesDir 是整应用用例目录，与 rust-anything 的 rust/app-cases 对应。
	CasesDir = "go/app-cases"
	// ConfigFile 是录制配置。
	ConfigFile = "golang-anything.json"
	// ReportFile 是最近一次回放报告。
	ReportFile = "replay-report.md"
	// Schema 是录制配置的 schema。
	Schema = "golang-anything/app-cases@1"
)

var (
	timestampRe = regexp.MustCompile(`\b(?:Mon|Tue|Wed|Thu|Fri|Sat|Sun) (?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) \d{2} \d{4} \d{2}:\d{2}:\d{2} GMT[+-]\d{4}(?: \([^)\n]*\))?|\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(?::\d{2}(?:[.,]\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?|\b\d{2}:\d{2}:\d{2}(?:[.,]\d+)?\b`)
	uuidRe      = regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`)
)

// Config 是 go/app-cases/golang-anything.json。
type Config struct {
	Schema         string            `json:"schema"`
	Name           string            `json:"name"`
	Run            []string          `json:"run"`
	Normalize      []string          `json:"normalize,omitempty"`
	Normalizers    map[string]string `json:"normalizers,omitempty"`
	TimeoutSecs    int               `json:"timeout_secs,omitempty"`
	Fresh          []string          `json:"fresh,omitempty"`
	Recorded       []string          `json:"recorded,omitempty"`
	FloatTolerance *float64          `json:"float_tolerance,omitempty"`
	FloatFiles     map[string]string `json:"float_files,omitempty"`
	HTTP           *HTTPConfig       `json:"http,omitempty"`
	Effects        *EffectsConfig    `json:"effects,omitempty"`
	// Pin 固定 Python 或 Node/JS/TS 录制的挂钟与随机种子；只在 CLI 录制中生效。
	Pin *PinConfig `json:"pin_clock,omitempty"`
}

// Input 是 --inputs JSONL 的一行。
type Input struct {
	Name      string            `json:"name,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Stdin     *string           `json:"stdin,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	EnvRemove []string          `json:"env_remove,omitempty"`
	Files     map[string]string `json:"files,omitempty"`
	Remove    []string          `json:"remove,omitempty"`
}

// Case 是一条录制用例。
type Case struct {
	Name      string            `json:"name"`
	Args      []string          `json:"args,omitempty"`
	Stdin     *string           `json:"stdin,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	EnvRemove []string          `json:"env_remove,omitempty"`
	Files     map[string]string `json:"files,omitempty"`
	Remove    []string          `json:"remove,omitempty"`
	Expect    Expect            `json:"expect"`
}

// Expect 是原始程序在一条用例上的行为。
type Expect struct {
	Exit     int               `json:"exit"`
	Stdout   string            `json:"stdout"`
	Stderr   string            `json:"stderr"`
	Files    map[string]string `json:"files,omitempty"`
	Removed  []string          `json:"removed,omitempty"`
	Effects  string            `json:"effects,omitempty"`
	Unstable bool              `json:"unstable,omitempty"`
}

// RunResult 是一条用例的一次运行。
type RunResult struct {
	Exit     int
	TimedOut bool
	Stdout   string
	Stderr   string
	Files    map[string]string
	Removed  []string
	Effects  string
}

// RecordOptions 是 app record 的选项。
type RecordOptions struct {
	Repo           string
	Run            []string
	Inputs         string
	Normalize      []string
	Name           string
	NoTraps        bool
	Timeout        int
	Fresh          []string
	HTTP           bool
	NoHTTP         bool
	NoFresh        bool
	NoArgs         bool
	HTTPPort       int
	HTTPArgs       []string
	PaceMS         int
	ReadySecs      int
	ReadyRequest   string
	Effects        *EffectsConfig
	EffectKinds    []string
	EffectEnv      []string
	EffectResponse []string
	DBReset        string
	DBDump         string
	FloatTolerance *float64
	FloatFiles     []string
	// NoDocs 关闭 README.md / docs/**/*.md 的示例扫描。
	NoDocs bool
	// Sandbox 把原程序放进受限进程（app record --sandbox）。
	Sandbox bool
	// PinClock 固定 Python 或 Node/JS/TS CLI 录制的时钟和随机种子；NoPinClock 清除已保存值。
	PinClock   bool
	NoPinClock bool
}

// RecordResult 是 app record 的摘要。
type RecordResult struct {
	Schema    string   `json:"schema"`
	Repo      string   `json:"repo"`
	Name      string   `json:"name"`
	Run       []string `json:"run"`
	Cases     int      `json:"cases"`
	Unstable  []string `json:"unstable"`
	Config    string   `json:"config"`
	CasesFile string   `json:"cases_file"`

	// rust-anything RecordOutcome 的同名字段。
	Dir          string   `json:"dir"`
	Examples     int      `json:"examples"`
	Inputs       int      `json:"inputs"`
	Traps        int      `json:"traps"`
	TrapsDropped int      `json:"traps_dropped"`
	Noisy        []string `json:"noisy"`
	Noise        []any    `json:"noise"`
	TimedOut     []string `json:"timed_out"`
	Recorded     []string `json:"recorded"`
	Stale        []string `json:"stale"`
	Kept         []string `json:"kept"`
	// rust-anything RecordOutcome 的可选字段。
	NoArgs          int      `json:"no_args,omitempty"`
	SkippedExamples []string `json:"skipped_examples,omitempty"`
	// TrycmdTest、DuplicateInputs 与 SameFailure 是 rust RecordOutcome 的字段；
	// Go 目标目前不写 trycmd 测试，也不按重复输入/相同失败去重，因此保持为空。
	TrycmdTest      *string  `json:"trycmd_test,omitempty"`
	DuplicateInputs []string `json:"duplicate_inputs,omitempty"`
	SameFailure     *string  `json:"same_failure,omitempty"`
}

// ReplayOptions 是 app replay 的选项。
type ReplayOptions struct {
	Repo     string
	Build    []string
	Timeout  int
	OnlyCase string
	Redact   bool
	Env      []string
	Port     int
}

// ReplayRow 是一条回放结果。
type ReplayRow struct {
	Name     string   `json:"name"`
	Passed   bool     `json:"passed"`
	Reason   string   `json:"reason,omitempty"`
	ExitWant int      `json:"exit_want"`
	ExitGot  int      `json:"exit_got"`
	Diff     []string `json:"diff,omitempty"`
}

// ReplayProblem 与 rust-anything 的 Problem 同形：哪个字段、什么差异、首个差异位置。
type ReplayProblem struct {
	Field  string `json:"field"`
	Detail string `json:"detail"`
	At     any    `json:"at,omitempty"`
}

// ReplayFailure 与 rust-anything 的 Failure 同形。
type ReplayFailure struct {
	Case     string          `json:"case"`
	Args     []string        `json:"args"`
	Problems []ReplayProblem `json:"problems"`
}

// ReplayFallback 与 rust-anything 的 Fallback 同形：交给原程序的用例。
type ReplayFallback struct {
	Cases int      `json:"cases"`
	Total int      `json:"total"`
	Rate  float64  `json:"rate"`
	Names []string `json:"names"`
}

// ReplayResult 是 app replay 的摘要。
type ReplayResult struct {
	Schema  string      `json:"schema"`
	Repo    string      `json:"repo"`
	Command []string    `json:"command"`
	Cases   int         `json:"cases"`
	Passed  int         `json:"passed"`
	Failed  int         `json:"failed"`
	Rows    []ReplayRow `json:"rows"`
	Report  string      `json:"report"`

	// rust-anything ReplayOutcome 的同名字段。
	Build    []string         `json:"build"`
	Total    int              `json:"total"`
	Skipped  int              `json:"skipped"`
	Failures []ReplayFailure  `json:"failures"`
	Fallback *ReplayFallback  `json:"fallback"`
	Groups   []gotarget.Group `json:"groups,omitempty"`
}

// ensureRepo 要求仓库目录存在；避免拼错路径时静默创建录制。
func ensureRepo(repo string) error {
	info, err := os.Stat(repo)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("仓库目录不存在：%s", repo)
	}
	return nil
}

func validateFresh(items []string) error {
	for _, item := range items {
		clean := filepath.Clean(item)
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("--fresh 必须是仓库内相对路径：%s", item)
		}
	}
	return nil
}

// CasesPath 返回 go/app-cases。
func CasesPath(repo string) string { return filepath.Join(repo, CasesDir) }

// ConfigPath 返回 go/app-cases/golang-anything.json。
func ConfigPath(repo string) string { return filepath.Join(CasesPath(repo), ConfigFile) }

// LoadConfig 读取配置；不存在时返回 nil。
func LoadConfig(repo string) (*Config, error) {
	path := ConfigPath(repo)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var config Config
	if err := json.Unmarshal(b, &config); err != nil {
		return nil, fmt.Errorf("解析 %s：%w", path, err)
	}
	if config.Schema != Schema {
		return nil, fmt.Errorf("不支持的配置 schema %q", config.Schema)
	}
	if config.TimeoutSecs == 0 {
		config.TimeoutSecs = 30
	}
	return &config, nil
}

// SaveConfig 写入配置。
func SaveConfig(repo string, config *Config) error {
	if config.Schema == "" {
		config.Schema = Schema
	}
	if config.TimeoutSecs == 0 {
		config.TimeoutSecs = 30
	}
	return writeJSON(ConfigPath(repo), config)
}

// ReadInputs 读取 --inputs JSONL。
func ReadInputs(path string) ([]Input, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []Input
	for i, line := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var input Input
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&input); err != nil {
			return nil, fmt.Errorf("%s: physical line %d: %w", path, i+1, err)
		}
		out = append(out, input)
	}
	return out, nil
}

// ReadCases 读取 cases.jsonl。
func ReadCases(repo string) ([]Case, error) {
	b, err := os.ReadFile(filepath.Join(CasesPath(repo), "cases.jsonl"))
	if err != nil {
		return nil, err
	}
	var out []Case
	for i, line := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var c Case
		if err := json.Unmarshal(line, &c); err != nil {
			return nil, fmt.Errorf("cases.jsonl 第 %d 行：%w", i+1, err)
		}
		out = append(out, c)
	}
	return out, nil
}

// WriteCases 写入 cases.jsonl。
func WriteCases(repo string, cases []Case) error {
	if err := os.MkdirAll(CasesPath(repo), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for _, c := range cases {
		raw, err := json.Marshal(c)
		if err != nil {
			return err
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	return os.WriteFile(filepath.Join(CasesPath(repo), "cases.jsonl"), []byte(b.String()), 0o644)
}

func writeJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// ResolveWord 把仓库内存在的相对路径变成绝对路径；程序名保持原样。
func ResolveWord(repo, word string) string {
	if strings.HasPrefix(word, "-") {
		return word
	}
	path := filepath.Join(repo, word)
	looksLikePath := strings.ContainsAny(word, `/\`) || isFile(path)
	if looksLikePath && exists(path) {
		abs, err := filepath.Abs(path)
		if err == nil {
			return abs
		}
		return path
	}
	return word
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// SplitCommand 解析 --build 的简单 shell 命令；支持单/双引号和反斜杠转义。
func SplitCommand(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	escaped := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case ' ', '\t', '\n':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	if escaped {
		cur.WriteByte('\\')
	}
	if quote != 0 {
		return nil, errors.New("未闭合的引号")
	}
	flush()
	return out, nil
}

// NormalizeText 应用配置的规范化器。
func NormalizeText(text string, names []string, custom map[string]string) string {
	for _, name := range names {
		switch name {
		case "timestamps":
			text = timestampRe.ReplaceAllString(text, "<TIMESTAMP>")
		case "uuids":
			text = uuidRe.ReplaceAllString(text, "<UUID>")
		case "key-order":
			text = normalizeKeyOrder(text)
		default:
			if pattern, ok := custom[name]; ok {
				if re, err := regexp.Compile(pattern); err == nil {
					text = re.ReplaceAllString(text, "<"+name+">")
				}
			}
		}
	}
	return text
}

func normalizeKeyOrder(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
			continue
		}
		var value any
		if json.Unmarshal([]byte(trimmed), &value) != nil {
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			continue
		}
		lines[i] = string(raw)
	}
	return strings.Join(lines, "\n")
}

// RunOne 在临时工作目录里运行一条用例。
func RunOne(repo string, command []string, c Case, timeoutSecs int, freshBase string, extraEnv []string) (RunResult, error) {
	return RunOneWith(repo, command, c, RunOptions{Timeout: timeoutSecs, FreshBase: freshBase, ExtraEnv: extraEnv})
}

// RunOptions 是一条用例运行的附加配置。
type RunOptions struct {
	Timeout   int
	FreshBase string
	ExtraEnv  []string
	Effects   *EffectsConfig
	// FloatFiles 中的路径按 f32le/f64le 原始浮点保存，回放时逐值比较。
	FloatFiles map[string]string
	// Pin 与 PinDir 固定 Python/Node 的时钟和随机数（见 --pin-clock）。
	Pin    *PinConfig
	PinDir string
	// Sandbox 把原程序放进受限进程（app record --sandbox）。
	Sandbox bool
}

// RunOneWith 是带 effects/float 文件的运行入口。
func RunOneWith(repo string, command []string, c Case, opts RunOptions) (RunResult, error) {
	timeoutSecs := opts.Timeout
	freshBase := opts.FreshBase
	extraEnv := opts.ExtraEnv
	if len(command) == 0 {
		return RunResult{}, errors.New("空命令")
	}
	if timeoutSecs <= 0 {
		timeoutSecs = 30
	}
	sinks, err := StartSinks(opts.Effects)
	if err != nil {
		return RunResult{}, err
	}
	if sinks != nil {
		defer sinks.Close()
	}
	work, err := os.MkdirTemp("", "golang-anything-app-*")
	if err != nil {
		return RunResult{}, err
	}
	defer os.RemoveAll(work)
	if freshBase != "" {
		if err := CopyTreeAll(freshBase, work); err != nil {
			return RunResult{}, err
		}
	}
	for _, rel := range c.Remove {
		target := filepath.Join(work, filepath.FromSlash(rel))
		if info, err := os.Stat(target); err == nil {
			if info.IsDir() {
				_ = os.RemoveAll(target)
			} else {
				_ = os.Remove(target)
			}
		}
	}
	for rel, text := range c.Files {
		target := filepath.Join(work, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return RunResult{}, err
		}
		if err := os.WriteFile(target, []byte(text), 0o644); err != nil {
			return RunResult{}, err
		}
	}
	if sinks != nil {
		if err := sinks.Reset(work, repo); err != nil {
			return RunResult{}, err
		}
	}
	before := snapshot(work, opts.FloatFiles)

	args := make([]string, 0, len(command)-1+len(c.Args))
	for _, word := range command[1:] {
		args = append(args, ResolveWord(repo, word))
	}
	args = append(args, c.Args...)
	ctxTimeout := time.Duration(timeoutSecs) * time.Second
	cmd := exec.Command(ResolveWord(repo, command[0]), args...)
	cmd.Dir = work
	cmd.Env = os.Environ()
	if len(c.EnvRemove) > 0 {
		remove := map[string]bool{}
		for _, k := range c.EnvRemove {
			remove[k] = true
		}
		var env []string
		for _, kv := range cmd.Env {
			k, _, _ := strings.Cut(kv, "=")
			if !remove[k] {
				env = append(env, kv)
			}
		}
		cmd.Env = env
	}
	for k, v := range c.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Env = append(cmd.Env, extraEnv...)
	if opts.Pin != nil {
		cmd.Env = applyPinEnv(cmd.Env, opts.Pin, opts.PinDir)
	}
	if sinks != nil {
		cmd.Env = append(cmd.Env, sinks.Env()...)
	}
	if c.Stdin != nil {
		cmd.Stdin = strings.NewReader(*c.Stdin)
	}
	var stdout, stderr bytes.Buffer
	if opts.Sandbox {
		wrapped, err := sandbox.Wrap(cmd, sandbox.Options{
			ReadOnly: repo, Scratch: filepath.Join(work, "sandbox"),
			Writable: []string{work}, Loopback: sinks != nil,
		})
		if err != nil {
			return RunResult{}, err
		}
		cmd = wrapped
	}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return RunResult{}, err
	}
	go func() { done <- cmd.Wait() }()
	timedOut := false
	select {
	case err = <-done:
	case <-time.After(ctxTimeout):
		timedOut = true
		_ = cmd.Process.Kill()
		<-done
	}
	exit := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exit = exitErr.ExitCode()
		} else if !timedOut {
			return RunResult{}, err
		}
	}
	after := snapshot(work, opts.FloatFiles)
	files := map[string]string{}
	for rel, value := range after {
		old, ok := before[rel]
		if !ok || old != value {
			files[rel] = value
		}
	}
	var removed []string
	for rel := range before {
		if _, ok := after[rel]; !ok {
			removed = append(removed, rel)
		}
	}
	sort.Strings(removed)
	outText := stdout.String()
	errText := stderr.String()
	effectText := ""
	if sinks != nil {
		effectText = sinks.Take(work, repo)
	}
	realWork, _ := filepath.EvalSymlinks(work)
	for _, form := range []string{work, realWork} {
		if form != "" {
			outText = strings.ReplaceAll(outText, form, "[CWD]")
			errText = strings.ReplaceAll(errText, form, "[CWD]")
			effectText = strings.ReplaceAll(effectText, form, "[CWD]")
		}
	}
	return RunResult{
		Exit: exit, TimedOut: timedOut, Stdout: outText, Stderr: errText,
		Files: files, Removed: removed, Effects: effectText,
	}, nil
}

func snapshot(root string, floatFiles map[string]string) map[string]string {
	out := map[string]string{}
	// 快照记录应用写出的文件；.git 与之无关，跳过以免遍历整个对象库。
	skip := func(name string) bool { return name == ".git" }
	_ = walkpkg.WalkHidden(root, skip, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 1<<20 {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		key := filepath.ToSlash(rel)
		if _, ok := floatFiles[key]; ok {
			out[key] = "b64:" + base64.StdEncoding.EncodeToString(b)
			return nil
		}
		out[key] = encodeFile(b)
		return nil
	})
	return out
}

func encodeFile(b []byte) string {
	if utf8Valid(b) {
		return string(b)
	}
	h := sha256.Sum256(b)
	return "binary:" + hex.EncodeToString(h[:])
}

func utf8Valid(b []byte) bool { return utf8.Valid(b) }

// CopyTree 递归复制 src 到 dst，跳过 git 忽略的文件（隐藏文件保留）以及
// .git。`--fresh` 从仓库取文件时使用。
func CopyTree(src, dst string) error {
	return copyTree(src, dst, true)
}

// CopyTreeAll 复制每个文件，不读忽略规则。已录制的快照在录制时已经过滤过，
// 而仓库的 .gitignore 常常把快照目录本身藏起来，所以复制快照用它。
func CopyTreeAll(src, dst string) error {
	return copyTree(src, dst, false)
}

func copyTree(src, dst string, useIgnore bool) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copyFile(src, dst)
	}
	skip := func(name string) bool { return name == ".git" }
	walkFn := walkpkg.WalkHidden
	if !useIgnore {
		walkFn = walkpkg.WalkAll
	}
	return walkFn(src, skip, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	info, err := os.Stat(src)
	mode := os.FileMode(0o644)
	if err == nil {
		mode = info.Mode().Perm()
	}
	return os.WriteFile(dst, b, mode)
}
