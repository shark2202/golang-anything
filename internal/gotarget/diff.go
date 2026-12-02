package gotarget

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/model"
	"golang-anything/internal/pin"
	"golang-anything/internal/proc"
	"golang-anything/internal/state"
)

// DiffResult 是一次回放的结果。
type DiffResult struct {
	Output        string
	Cases         int
	Passed        int
	Failed        int
	Skipped       int
	Missing       []string
	Accepted      int
	SourceChanged bool
	RecordedAt    string
	Mismatches    []Mismatch
	Groups        []Group
	StaleKnown    []KnownDiff
	CoverageLine  string
	// Trend 与 rust-anything 的 DiffOutcome.trend 相同：port.go 最近几次
	// 修改的通过数，以及是否连续几次没有进展。nil 时不输出。
	Trend *Trend
	// At/Port 是这次回放的戳记：什么时候、在哪个端口版本上跑出来的
	// （rust 的 DiffOutcome.at/port）。
	At   string
	Port string
	// Notes 是这次判定放宽了什么，一句话一条（rust 的 DiffOutcome.notes）。
	Notes []string
}

// DiffJSON 是 `diff --json` 的顶层形状。字段名与 rust-anything 的
// `DiffOutcome` 对齐（total/passed/failed/missing/mismatches/groups/
// stale_known/accepted/trend）。Go 目标的扩展字段是 schema、skipped、
// sourceChanged、coverage 和 output；rust-anything 不输出它们。
// missing 与 mismatches 即使为空也输出为数组，与 rust-anything 的 Vec 一致。
type DiffJSON struct {
	Schema        string      `json:"schema"`
	At            string      `json:"at,omitempty"`
	Port          string      `json:"port,omitempty"`
	Total         int         `json:"total"`
	Passed        int         `json:"passed"`
	Failed        int         `json:"failed"`
	Skipped       int         `json:"skipped"`
	Missing       []string    `json:"missing"`
	Accepted      int         `json:"accepted,omitempty"`
	SourceChanged bool        `json:"sourceChanged"`
	Mismatches    []Mismatch  `json:"mismatches"`
	Groups        []Group     `json:"groups,omitempty"`
	StaleKnown    []KnownDiff `json:"stale_known,omitempty"`
	Trend         *Trend      `json:"trend,omitempty"`
	Notes         []string    `json:"notes,omitempty"`
	Coverage      string      `json:"coverage,omitempty"`
	Output        string      `json:"output"`
}

// JSON 返回带版本前缀的机器可读回放结果。
func (r DiffResult) JSON() DiffJSON {
	missing := r.Missing
	if missing == nil {
		missing = []string{}
	}
	mismatches := r.Mismatches
	if mismatches == nil {
		mismatches = []Mismatch{}
	}
	return DiffJSON{
		Schema:        "golang-anything/diff@1",
		At:            r.At,
		Port:          r.Port,
		Total:         r.Cases,
		Passed:        r.Passed,
		Failed:        r.Failed,
		Skipped:       r.Skipped,
		Missing:       missing,
		Accepted:      r.Accepted,
		SourceChanged: r.SourceChanged,
		Mismatches:    mismatches,
		Groups:        r.Groups,
		StaleKnown:    r.StaleKnown,
		Trend:         r.Trend,
		Notes:         r.Notes,
		Coverage:      r.CoverageLine,
		Output:        r.Output,
	}
}

// Diff 回放端口目录里的 cases.jsonl。
func Diff(portDir string, tol float64, redact bool) (DiffResult, error) {
	return DiffWith(portDir, tol, redact, false)
}

// DiffWith 回放端口；errorMessages 为 true 时同时比较完整错误消息。
func DiffWith(portDir string, tol float64, redact, errorMessages bool) (DiffResult, error) {
	// 回放驱动以端口内的临时目录为工作目录，参数里的相对路径会被再解析
	// 一次；先把端口目录变成绝对路径。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return DiffResult{}, err
	}
	// 被中断的 fuzz 留下的临时用例先换回录制（另一个进程在写时不碰）。
	if msg, err := RecoverInterrupted(portDir); err != nil {
		return DiffResult{}, err
	} else if msg != "" {
		fmt.Fprintln(os.Stderr, msg)
	}
	casesPath, err := filepath.Abs(filepath.Join(portDir, "cases.jsonl"))
	if err != nil {
		return DiffResult{}, err
	}
	return diffWithCases(portDir, casesPath, tol, redact, errorMessages)
}

// diffWithCases 回放指定用例文件，供 diff 和 fuzz 共用。
func diffWithCases(portDir, casesPath string, tol float64, redact, errorMessages bool) (DiffResult, error) {
	var res DiffResult
	// 戳记取运行前的端口版本：运行中改端口不算到被检查的代码上。
	stamp := state.New(portDir, "diff")
	res.At, res.Port = stamp.At, stamp.Port
	m, err := ReadManifest(portDir)
	if err != nil {
		return res, err
	}
	if _, err := os.Stat(casesPath); err != nil {
		return res, fmt.Errorf("%s 中没有 cases.jsonl；请先运行 record", portDir)
	}
	work := filepath.Join(portDir, WorkDir, "diff")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return res, err
	}
	files := map[string]string{
		"go.mod":      diffGoMod(m),
		"main.go":     diffMain(m, redact, errorMessages),
		"runtime.go":  diffRuntime,
		"protocol.go": protocolDiffSource,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0o644); err != nil {
			return res, err
		}
	}

	res.Cases, _ = countCases(casesPath)
	var pinCfg *pin.Config
	if rf, err := readRecordedFrom(portDir); err == nil {
		res.RecordedAt = rf.RecordedAt
		pinCfg = rf.Pin
		if tol == 0 {
			if m.FloatTolerance != nil {
				tol = *m.FloatTolerance
			} else {
				tol = rf.FloatTolerance
			}
		}
		if h, err := SourceHash(m); err == nil && h != rf.SourceHash {
			res.SourceChanged = true
		}
	}

	mismatchPath := filepath.Join(work, "mismatches.jsonl")
	_ = os.Remove(mismatchPath)
	cmd := exec.Command("go", "run", ".", casesPath, strconv.FormatFloat(tol, 'g', -1, 64), mismatchPath)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	// 端口可以直接读取这些变量，让回放看到和录制时相同的时刻/种子。
	cmd.Env = pin.ApplyEnv(cmd.Env, pinCfg, "")
	output, runErr := proc.Run(cmd, 10*time.Minute)
	res.Output = output
	parseSummary(&res)

	mismatches, haveMismatches := readMismatches(mismatchPath)
	outcome := DiffOutcome{
		Total: res.Cases, Passed: res.Passed, Failed: res.Failed,
		Skipped: res.Skipped, Mismatches: mismatches,
	}
	Annotate(&outcome)
	entries, err := KnownDiffs(portDir)
	if err != nil {
		return res, err
	}
	ApplyKnown(&outcome, entries)
	res.Passed, res.Failed, res.Accepted = outcome.Passed, outcome.Failed, outcome.Accepted
	res.Mismatches = outcome.Mismatches
	res.StaleKnown = outcome.StaleKnown
	if redact {
		res.Mismatches = RedactMismatches(res.Mismatches)
	}
	res.Groups = GroupMismatches(res.Mismatches)
	res.CoverageLine = CoverageLine(SavedCoverage(portDir))
	if haveMismatches && res.Cases > 0 && res.Failed == 0 && len(res.StaleKnown) == 0 {
		if _, ok := runErr.(*exec.ExitError); ok {
			runErr = nil
		}
	}
	res.Notes = diffNotes(res, tol)
	return res, runErr
}

// diffNotes 是这次判定放宽了什么，一句话一条（rust 的 DiffOutcome.notes）：
// 绿色的 diff 也不该把"实际比较得更松"藏起来。
func diffNotes(res DiffResult, tol float64) []string {
	var notes []string
	if tol > 0 {
		notes = append(notes, fmt.Sprintf("浮点容差 %v：数字按相对误差比较，不是逐位相同", tol))
	}
	if res.Accepted > 0 {
		notes = append(notes, fmt.Sprintf("%d 条差异按 known-diffs 接受", res.Accepted))
	}
	if res.Skipped > 0 {
		notes = append(notes, fmt.Sprintf("%d 条用例跳过（端口里没有这些函数）", res.Skipped))
	}
	return notes
}

var (
	summaryRe = regexp.MustCompile(`(\d+)/(\d+) 条用例匹配`)
	differRe  = regexp.MustCompile(`，(\d+) 条不同`)
	skipRe    = regexp.MustCompile(`跳过 (\d+) 条`)
)

func parseSummary(res *DiffResult) {
	if m := summaryRe.FindStringSubmatch(res.Output); len(m) == 3 {
		res.Passed, _ = strconv.Atoi(m[1])
		res.Cases, _ = strconv.Atoi(m[2])
	}
	if m := differRe.FindStringSubmatch(res.Output); len(m) == 2 {
		res.Failed, _ = strconv.Atoi(m[1])
	}
	if m := skipRe.FindStringSubmatch(res.Output); len(m) == 2 {
		res.Skipped, _ = strconv.Atoi(m[1])
	}
}

func countCases(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	recs, err := cases.ReadRecorded(f)
	if err != nil {
		return 0, err
	}
	return len(recs), nil
}

func readRecordedFrom(portDir string) (model.RecordedFrom, error) {
	var rf model.RecordedFrom
	b, err := os.ReadFile(filepath.Join(portDir, "recorded-from.json"))
	if err != nil {
		return rf, err
	}
	err = json.Unmarshal(b, &rf)
	return rf, err
}

// JSONLineCount 统计非空行，不解析内容。
func JSONLineCount(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, line := range bytes.Split(b, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) > 0 {
			n++
		}
	}
	return n, nil
}
