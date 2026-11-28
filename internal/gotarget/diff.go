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
	"golang-anything/internal/proc"
)

// DiffResult 是一次回放的结果。
type DiffResult struct {
	Output        string
	Cases         int
	Passed        int
	Failed        int
	Skipped       int
	SourceChanged bool
	RecordedAt    string
}

// Diff 回放端口目录里的 cases.jsonl。
func Diff(portDir string, tol float64, redact bool) (DiffResult, error) {
	casesPath, err := filepath.Abs(filepath.Join(portDir, "cases.jsonl"))
	if err != nil {
		return DiffResult{}, err
	}
	return diffWithCases(portDir, casesPath, tol, redact)
}

// diffWithCases 回放指定用例文件，供 diff 和 fuzz 共用。
func diffWithCases(portDir, casesPath string, tol float64, redact bool) (DiffResult, error) {
	var res DiffResult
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
		"go.mod":     diffGoMod(m),
		"main.go":    diffMain(m, redact),
		"runtime.go": diffRuntime,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0o644); err != nil {
			return res, err
		}
	}

	res.Cases, _ = countCases(casesPath)
	if rf, err := readRecordedFrom(portDir); err == nil {
		res.RecordedAt = rf.RecordedAt
		if tol == 0 {
			tol = rf.FloatTolerance
		}
		if h, err := SourceHash(m); err == nil && h != rf.SourceHash {
			res.SourceChanged = true
		}
	}

	cmd := exec.Command("go", "run", ".", casesPath, strconv.FormatFloat(tol, 'g', -1, 64))
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	output, err := proc.Run(cmd, 10*time.Minute)
	res.Output = output
	parseSummary(&res)
	return res, err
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
