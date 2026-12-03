package app

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Replay 用 Go 构建回放 cases；返回摘要，不因失败返回 error。
func Replay(opts ReplayOptions) (ReplayResult, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return ReplayResult{}, err
	}
	if err := ensureRepo(repo); err != nil {
		return ReplayResult{}, err
	}
	config, err := LoadConfig(repo)
	if err != nil {
		return ReplayResult{}, err
	}
	if config == nil {
		return ReplayResult{}, errors.New("没有 go/app-cases/golang-anything.json；先运行 app record")
	}
	if config.HTTP != nil {
		return replayHTTP(repo, config, opts)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		return ReplayResult{}, err
	}
	if len(cases) == 0 {
		return ReplayResult{}, errors.New("cases.jsonl 为空；先运行 app record")
	}
	matched := 0
	command := opts.Build
	if len(command) == 0 {
		command = config.Run
	}
	if len(command) == 0 {
		return ReplayResult{}, errors.New("没有回放命令；用 --build 指定 Go 构建")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = config.TimeoutSecs
	}
	freshBase := ""
	if len(config.Fresh) > 0 {
		freshBase = filepath.Join(CasesPath(repo), "files")
	}
	pinDir, pinCleanup, err := preparePin(config.Pin)
	if err != nil {
		return ReplayResult{}, err
	}
	defer pinCleanup()
	result := ReplayResult{
		Schema: "golang-anything/app-replay@1", Repo: repo, Command: command,
	}
	for _, c := range cases {
		if opts.OnlyCase != "" && c.Name != opts.OnlyCase {
			continue
		}
		matched++
		got, err := RunOneWith(repo, command, c, RunOptions{
			Timeout: timeout, FreshBase: freshBase, ExtraEnv: opts.Env,
			Effects: config.Effects, FloatFiles: config.FloatFiles,
			Pin: config.Pin, PinDir: pinDir,
		})
		if err != nil {
			result.Rows = append(result.Rows, ReplayRow{Name: c.Name, Passed: false, Reason: err.Error()})
			result.Cases++
			result.Failed++
			continue
		}
		got.Stdout = NormalizeText(got.Stdout, config.Normalize, config.Normalizers)
		got.Stderr = NormalizeText(got.Stderr, config.Normalize, config.Normalizers)
		got.Effects = NormalizeText(got.Effects, config.Normalize, config.Normalizers)
		tolerance := 0.0
		if config.FloatTolerance != nil {
			tolerance = *config.FloatTolerance
		}
		row := compareCase(c, got, opts.Redact, tolerance, config.FloatFiles)
		result.Rows = append(result.Rows, row)
		result.Cases++
		if row.Passed {
			result.Passed++
		} else {
			result.Failed++
		}
	}
	if opts.OnlyCase != "" && matched == 0 {
		return result, fmt.Errorf("没有名为 %q 的用例", opts.OnlyCase)
	}
	result.Report = filepath.Join(CasesPath(repo), ReportFile)
	if err := writeReplayReport(result, opts.Redact); err != nil {
		return result, err
	}
	finalizeReplay(&result)
	return result, nil
}

// finalizeReplay 把 Go 的 ReplayResult 补成 rust-anything ReplayOutcome 的同名词段：
// build/total/skipped/failures/fallback/groups。Go 字段保留为扩展。
func finalizeReplay(result *ReplayResult) {
	if result.Command == nil {
		result.Command = []string{}
	}
	result.Build = result.Command
	result.Total = result.Cases
	result.Skipped = 0
	result.Failures = []ReplayFailure{}
	for _, row := range result.Rows {
		if row.Passed {
			continue
		}
		detail := row.Reason
		if len(row.Diff) > 0 {
			if detail != "" {
				detail += "\n"
			}
			detail += strings.Join(row.Diff, "\n")
		}
		result.Failures = append(result.Failures, ReplayFailure{
			Case: row.Name,
			Args: []string{},
			Problems: []ReplayProblem{{
				Field:  problemField(row),
				Detail: detail,
			}},
		})
	}
	result.Groups = ReplayGroups(result.Rows)
	if len(result.Groups) == 0 {
		result.Groups = nil
	}
}

func problemField(row ReplayRow) string {
	switch {
	case strings.HasPrefix(row.Reason, "退出码"):
		return "exit"
	case strings.HasPrefix(row.Reason, "stdout"):
		return "stdout"
	case strings.HasPrefix(row.Reason, "stderr"):
		return "stderr"
	case strings.HasPrefix(row.Reason, "effects"):
		return "effects"
	case row.Reason == "超时":
		return "timeout"
	default:
		return "case"
	}
}

func compareCase(c Case, got RunResult, redact bool, tolerance float64, floatFiles map[string]string) ReplayRow {
	row := ReplayRow{Name: c.Name, Passed: true, ExitWant: c.Expect.Exit, ExitGot: got.Exit}
	if got.TimedOut {
		row.Passed = false
		row.Reason = "超时"
		return row
	}
	if got.Exit != c.Expect.Exit {
		row.Passed = false
		row.Reason = fmt.Sprintf("退出码：期望 %d，实际 %d", c.Expect.Exit, got.Exit)
	}
	if c.Expect.Unstable {
		if row.Passed {
			row.Reason = "输出不稳定，已忽略 stdout/stderr"
		}
	} else {
		if !textMatches(c.Expect.Stdout, got.Stdout, tolerance) {
			row.Passed = false
			if row.Reason == "" {
				row.Reason = "stdout 不同"
			}
			row.Diff = append(row.Diff, diffLines("stdout", c.Expect.Stdout, got.Stdout, redact, tolerance)...)
		}
		if !textMatches(c.Expect.Stderr, got.Stderr, tolerance) {
			row.Passed = false
			if row.Reason == "" {
				row.Reason = "stderr 不同"
			}
			row.Diff = append(row.Diff, diffLines("stderr", c.Expect.Stderr, got.Stderr, redact, tolerance)...)
		}
	}
	if !textMatches(c.Expect.Effects, got.Effects, tolerance) {
		row.Passed = false
		if row.Reason == "" {
			row.Reason = "effects 不同"
		}
		if redact {
			row.Diff = append(row.Diff, "effects: shape differs")
		} else {
			row.Diff = append(row.Diff, diffLines("effects", c.Expect.Effects, got.Effects, false, tolerance)...)
		}
	}
	for path, want := range c.Expect.Files {
		gotValue, present := got.Files[path]
		ok := present
		if ok {
			if format, isFloat := floatFiles[path]; isFloat {
				ok = floatFileMatches(want, gotValue, format, tolerance)
			} else {
				ok = want == gotValue
			}
		}
		if !ok {
			row.Passed = false
			if row.Reason == "" {
				row.Reason = "文件不同：" + path
			}
			if redact {
				row.Diff = append(row.Diff, fmt.Sprintf("file %s: shape differs", path))
			} else {
				row.Diff = append(row.Diff, diffLines("file "+path, want, gotValue, false, tolerance)...)
			}
		}
	}
	for path := range got.Files {
		if _, ok := c.Expect.Files[path]; !ok {
			row.Passed = false
			if row.Reason == "" {
				row.Reason = "多出文件：" + path
			}
			if !redact {
				row.Diff = append(row.Diff, "unexpected file "+path)
			}
		}
	}
	wantRemoved := append([]string(nil), c.Expect.Removed...)
	gotRemoved := append([]string(nil), got.Removed...)
	sort.Strings(wantRemoved)
	sort.Strings(gotRemoved)
	if strings.Join(wantRemoved, "\x00") != strings.Join(gotRemoved, "\x00") {
		row.Passed = false
		if row.Reason == "" {
			row.Reason = "删除文件不同"
		}
		if !redact {
			row.Diff = append(row.Diff, "removed: want "+strings.Join(wantRemoved, ",")+" got "+strings.Join(gotRemoved, ","))
		}
	}
	return row
}

// textMatches 在容忍浮点差异时逐行比较；否则要求字节一致。
func textMatches(want, got string, tolerance float64) bool {
	if want == got {
		return true
	}
	if tolerance <= 0 {
		return false
	}
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	if len(wantLines) != len(gotLines) {
		return false
	}
	for i := range wantLines {
		if !lineMatches(wantLines[i], gotLines[i], tolerance) {
			return false
		}
	}
	return true
}

var numberPattern = regexp.MustCompile(`[-+]?(?:\d+\.\d*|\.\d+|\d+)(?:[eE][-+]?\d+)?`)

// lineMatches 比较一行；数字按相对容差比较，其余文本必须相同。
func lineMatches(want, got string, tolerance float64) bool {
	if want == got {
		return true
	}
	wp, gp := 0, 0
	for {
		wm := numberPattern.FindStringIndex(want[wp:])
		gm := numberPattern.FindStringIndex(got[gp:])
		if wm == nil || gm == nil {
			return wm == nil && gm == nil && want[wp:] == got[gp:]
		}
		wStart, wEnd := wp+wm[0], wp+wm[1]
		gStart, gEnd := gp+gm[0], gp+gm[1]
		if want[wp:wStart] != got[gp:gStart] {
			return false
		}
		wv, wErr := strconv.ParseFloat(want[wStart:wEnd], 64)
		gv, gErr := strconv.ParseFloat(got[gStart:gEnd], 64)
		if wErr != nil || gErr != nil {
			if want[wStart:wEnd] != got[gStart:gEnd] {
				return false
			}
		} else if !floatWithin(wv, gv, tolerance) {
			return false
		}
		wp, gp = wEnd, gEnd
	}
}

func floatWithin(want, got, tolerance float64) bool {
	if math.IsNaN(want) || math.IsNaN(got) {
		return math.IsNaN(want) && math.IsNaN(got)
	}
	if math.IsInf(want, 0) || math.IsInf(got, 0) {
		return want == got
	}
	scale := math.Max(1, math.Max(math.Abs(want), math.Abs(got)))
	return math.Abs(want-got) <= tolerance*scale
}

func floatFileMatches(want, got, format string, tolerance float64) bool {
	if want == got {
		return true
	}
	wantRaw, wOK := decodeBase64Value(want)
	gotRaw, gOK := decodeBase64Value(got)
	if !wOK || !gOK {
		return false
	}
	switch format {
	case "f32le":
		return compareFloats(wantRaw, gotRaw, 4, tolerance, func(b []byte) float64 {
			return float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
		})
	case "f64le":
		return compareFloats(wantRaw, gotRaw, 8, tolerance, func(b []byte) float64 {
			return math.Float64frombits(binary.LittleEndian.Uint64(b))
		})
	}
	return false
}

func compareFloats(want, got []byte, width int, tolerance float64, decode func([]byte) float64) bool {
	if len(want) != len(got) || len(want)%width != 0 {
		return false
	}
	for i := 0; i+width <= len(want); i += width {
		if !floatWithin(decode(want[i:i+width]), decode(got[i:i+width]), tolerance) {
			return false
		}
	}
	return true
}

func decodeBase64Value(value string) ([]byte, bool) {
	if !strings.HasPrefix(value, "b64:") {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "b64:"))
	return raw, err == nil
}

func diffLines(label, want, got string, redact bool, tolerance float64) []string {
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	var out []string
	limit := len(wantLines)
	if len(gotLines) > limit {
		limit = len(gotLines)
	}
	for i := 0; i < limit; i++ {
		var w, g string
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if w == g || (tolerance > 0 && lineMatches(w, g, tolerance)) {
			continue
		}
		if redact {
			out = append(out, fmt.Sprintf("%s line %d: want shape %s, got shape %s", label, i+1, shape(w), shape(g)))
		} else {
			out = append(out, fmt.Sprintf("%s line %d: want %q, got %q", label, i+1, w, g))
		}
		if len(out) >= 20 {
			out = append(out, "…")
			break
		}
	}
	return out
}

func shape(s string) string {
	if s == "" {
		return "<empty>"
	}
	return fmt.Sprintf("<%d bytes>", len(s))
}

func writeReplayReport(result ReplayResult, redact bool) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Whole-app replay\n\n")
	fmt.Fprintf(&b, "- Workspace: `%s`\n", result.Repo)
	fmt.Fprintf(&b, "- Command: `%s`\n", strings.Join(result.Command, " "))
	fmt.Fprintf(&b, "- Passed: **%d/%d**\n\n", result.Passed, result.Cases)
	if result.Failed == 0 {
		b.WriteString("All recorded cases match.\n")
	} else {
		b.WriteString("| Case | Result | Reason |\n|---|---|---|\n")
		for _, row := range result.Rows {
			status := "PASS"
			if !row.Passed {
				status = "FAIL"
			}
			fmt.Fprintf(&b, "| %s | %s | %s |\n", row.Name, status, strings.ReplaceAll(row.Reason, "|", "\\|"))
			if !row.Passed && len(row.Diff) > 0 {
				b.WriteString("\n```diff\n")
				for _, line := range row.Diff {
					b.WriteString(line)
					b.WriteByte('\n')
				}
				b.WriteString("```\n\n")
			}
		}
		if groups := ReplayGroups(result.Rows); len(groups) > 0 {
			b.WriteString("## Difference groups\n\n| Difference | Cases | Example |\n|---|---:|---|\n")
			for i, g := range groups {
				if i >= 5 {
					break
				}
				example, _ := g.Example.Expected.(string)
				fmt.Fprintf(&b, "| %s | %d | %s |\n", strings.ReplaceAll(g.Label(), "|", "\\|"), g.Cases, example)
			}
			b.WriteString("\n")
		}
	}
	_ = redact
	return os.WriteFile(result.Report, []byte(b.String()), 0o644)
}

// DriftResult 是 app drift 的结果。
type DriftResult struct {
	Schema          string       `json:"schema"`
	OriginalChanged bool         `json:"original_changed"`
	BuildFailed     bool         `json:"build_failed"`
	Original        ReplayResult `json:"original"`
	BuildResult     ReplayResult `json:"build_result"`
	Report          string       `json:"report"`

	// rust-anything DriftOutcome 的同名字段。
	Build   []string    `json:"build"`
	Cases   int         `json:"cases"`
	Changed []ReplayRow `json:"changed"`
	Failing []ReplayRow `json:"failing"`
	New     []string    `json:"new"`
	Drifted bool        `json:"drifted"`
}

// Drift 先回放原始程序，再回放 Go 构建；任何差异都报告。
func Drift(repo string, build []string, timeout int) (DriftResult, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return DriftResult{}, err
	}
	config, err := LoadConfig(repo)
	if err != nil {
		return DriftResult{}, err
	}
	if config == nil {
		return DriftResult{}, errors.New("没有 go/app-cases/golang-anything.json；先运行 app record")
	}
	original, err := Replay(ReplayOptions{Repo: repo, Timeout: timeout})
	if err != nil {
		return DriftResult{}, err
	}
	newExamples, err := unrecordedExamples(repo, *config)
	if err != nil {
		return DriftResult{}, err
	}
	result := DriftResult{
		Schema: "golang-anything/app-drift@1", OriginalChanged: original.Failed > 0,
		Original: original, Report: filepath.Join(CasesPath(repo), "drift-report.md"),
		Cases: original.Total, New: newExamples,
		Changed: failingRows(original), Failing: []ReplayRow{},
		// 没有 Go 构建命令时 build_result 仍是合法的空回放结果，schema/repo 让
		// `app drift --json` 的契约保持自描述。
		BuildResult: ReplayResult{Schema: "golang-anything/app-replay@1", Repo: repo,
			Build: []string{}, Failures: []ReplayFailure{}},
	}
	command := build
	if len(command) == 0 {
		candidate := filepath.Join(repo, "go", "app", "app")
		if isFile(candidate) {
			command = []string{candidate}
		}
	}
	result.Build = command
	if len(command) > 0 {
		built, err := Replay(ReplayOptions{Repo: repo, Build: command, Timeout: timeout})
		if err != nil {
			return result, err
		}
		result.BuildResult = built
		result.BuildFailed = built.Failed > 0
		result.Failing = failingRows(built)
	}
	result.Drifted = result.OriginalChanged || result.BuildFailed || len(result.New) > 0
	var b strings.Builder
	b.WriteString("# Whole-app drift\n\n")
	fmt.Fprintf(&b, "- Original changed: **%v** (%d/%d passed)\n", result.OriginalChanged, original.Passed, original.Cases)
	if len(command) > 0 {
		fmt.Fprintf(&b, "- Build passed: **%d/%d**\n", result.BuildResult.Passed, result.BuildResult.Cases)
	} else {
		b.WriteString("- Build: not provided (use `--build` or `app front-door`)\n")
	}
	if len(result.New) > 0 {
		b.WriteString("\n## New examples\n\nDocumented but not recorded; `golang-anything app record` adds them.\n\n")
		for _, example := range result.New {
			fmt.Fprintf(&b, "- `%s`\n", example)
		}
	}
	if err := os.WriteFile(result.Report, []byte(b.String()), 0o644); err != nil {
		return result, err
	}
	return result, nil
}

// failingRows 返回一次回放里没有通过的用例，保留原始顺序。
func failingRows(r ReplayResult) []ReplayRow {
	out := []ReplayRow{}
	for _, row := range r.Rows {
		if !row.Passed {
			out = append(out, row)
		}
	}
	return out
}
