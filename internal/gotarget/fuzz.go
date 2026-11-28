package gotarget

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/cases"
)

// FuzzOptions 调整一轮或多轮新输入。
type FuzzOptions struct {
	Cases  int
	Seed   int64
	Time   time.Duration
	Keep   bool
	Record RecordOptions
}

// FuzzRound 是一轮的结果。
type FuzzRound struct {
	Seed   int64 `json:"seed"`
	Cases  int   `json:"cases"`
	Passed int   `json:"passed"`
	Failed int   `json:"failed"`
}

// FuzzResult 是 fuzz 的汇总。
type FuzzResult struct {
	Schema string      `json:"schema"`
	Rounds []FuzzRound `json:"rounds"`
	Kept   int         `json:"kept"`
}

var fuzzCaseRe = regexp.MustCompile(`用例 (\d+)`)

// Fuzz 生成新种子输入，跑原始程序得到期望，再用 Go 端口回放比较。
// --keep 把失败的用例（带原始结果）追加到 cases.jsonl。
func Fuzz(portDir string, opts FuzzOptions) (FuzzResult, error) {
	var res FuzzResult
	res.Schema = "golang-anything/fuzz@1"
	if opts.Cases <= 0 {
		opts.Cases = 200
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return res, err
	}
	work := filepath.Join(portDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return res, err
	}
	base := opts.Seed
	if base == 0 {
		base = time.Now().UnixNano()
	}
	deadline := time.Now().Add(opts.Time)
	round := int64(0)
	for {
		seed := base + round
		rng := rand.New(rand.NewSource(seed))
		calls := cases.GenerateFresh(m.Functions, opts.Cases, rng)
		if len(calls) == 0 {
			return res, fmt.Errorf("%s 中没有可桥接的函数", m.Unit)
		}
		in := filepath.Join(work, "fuzz-in.jsonl")
		var buf strings.Builder
		if err := cases.WriteCalls(&buf, calls); err != nil {
			return res, err
		}
		if err := os.WriteFile(in, []byte(buf.String()), 0o644); err != nil {
			return res, err
		}
		out := filepath.Join(work, "fuzz-cases.jsonl")
		if err := runDriver(m, work, in, out, opts.Record); err != nil {
			return res, err
		}
		dres, derr := diffWithCases(portDir, out, 0, false)
		if derr != nil && !strings.Contains(dres.Output, "条用例匹配") {
			return res, fmt.Errorf("回放新输入失败：%w\n%s", derr, tail(dres.Output, 20))
		}
		roundRes := FuzzRound{Seed: seed, Cases: dres.Cases, Passed: dres.Passed, Failed: dres.Failed}
		res.Rounds = append(res.Rounds, roundRes)
		if opts.Keep && dres.Failed > 0 {
			n, err := keepFailing(portDir, out, dres.Output)
			if err != nil {
				return res, err
			}
			res.Kept += n
		}
		round++
		if opts.Time <= 0 || time.Now().After(deadline) {
			break
		}
	}
	return res, nil
}

func keepFailing(portDir, fuzzCases, output string) (int, error) {
	lines, err := readLines(fuzzCases)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	existing, err := readLines(filepath.Join(portDir, "cases.jsonl"))
	if err == nil {
		for _, line := range existing {
			seen[line] = true
		}
	}
	var appendLines []string
	added := map[int]bool{}
	for _, match := range fuzzCaseRe.FindAllStringSubmatch(output, -1) {
		n, err := strconv.Atoi(match[1])
		if err != nil || n < 1 || n > len(lines) || added[n] {
			continue
		}
		added[n] = true
		line := lines[n-1]
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		appendLines = append(appendLines, line)
	}
	if len(appendLines) == 0 {
		return 0, nil
	}
	f, err := os.OpenFile(filepath.Join(portDir, "cases.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	for _, line := range appendLines {
		if _, err := fmt.Fprintln(f, line); err != nil {
			return 0, err
		}
	}
	return len(appendLines), nil
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out, sc.Err()
}
