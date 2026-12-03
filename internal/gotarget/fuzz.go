package gotarget

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/pin"
)

// KeepMode 控制哪些新用例追加到 cases.jsonl。
type KeepMode string

const (
	KeepNone       KeepMode = ""
	KeepMismatches KeepMode = "mismatches"
	KeepAll        KeepMode = "all"
)

// FuzzOptions 调整一轮或多轮新输入。
type FuzzOptions struct {
	Cases int
	Seed  int64
	Time  time.Duration
	Keep  KeepMode
	// Generator 是每轮自行打印 --inputs 格式用例的命令；它拿到
	// RUST_ANYTHING_SEED 与 RUST_ANYTHING_CASES（以及 GOLANG_ANYTHING_*）。
	Generator string
	Record    RecordOptions
}

// FuzzRound 是一轮的结果。
type FuzzRound struct {
	Seed   int64 `json:"seed"`
	Cases  int   `json:"cases"`
	Passed int   `json:"passed"`
	Failed int   `json:"failed"`
}

// FuzzResult 是 fuzz 的汇总。字段与 rust-anything 的 FuzzOutcome 对齐：
// seed、rounds（轮数）、cases/passed/failed 是各轮合计，missing 是端口没有
// 的导出，mismatches 是前 20 条新差异，recording 是写回的 cases.jsonl。
//
// schema 和 round_details 是 Go 目标的扩展：前者标明目标，后者保留每轮
// 的 seed/计数（rust-anything 的 rounds 只是整数）。
type FuzzResult struct {
	Schema     string     `json:"schema"`
	Seed       int64      `json:"seed"`
	Rounds     int        `json:"rounds"`
	Cases      int        `json:"cases"`
	Passed     int        `json:"passed"`
	Failed     int        `json:"failed"`
	Missing    []string   `json:"missing"`
	Mismatches []Mismatch `json:"mismatches"`
	Kept       int        `json:"kept"`
	Recording  string     `json:"recording"`
	// Dropped 是录制时驱动丢掉的用例数（rust 的 FuzzOutcome.dropped）。
	Dropped int `json:"dropped,omitempty"`

	RoundDetails []FuzzRound `json:"round_details,omitempty"`
}

var fuzzCaseRe = regexp.MustCompile(`用例 (\d+)`)

// Fuzz 生成新种子输入，跑原始程序得到期望，再用 Go 端口回放比较。
// --keep 把失败的用例（带原始结果）追加到 cases.jsonl；--keep=all 追加全部。
func Fuzz(portDir string, opts FuzzOptions) (FuzzResult, error) {
	var res FuzzResult
	if rf, err := readRecordedFrom(portDir); err == nil {
		res.Dropped = rf.Dropped
	}
	res.Schema = "golang-anything/fuzz@1"
	if opts.Cases <= 0 {
		opts.Cases = 200
	}
	switch opts.Keep {
	case KeepNone, KeepMismatches, KeepAll:
	default:
		return res, fmt.Errorf("--keep 只接受 mismatches 或 all（%q）", opts.Keep)
	}
	// 驱动以 portDir/.golang-anything 为工作目录运行，相对路径会被再解析
	// 一次；先把端口目录变成绝对路径。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return res, err
	}
	// fuzz 会往 cases.jsonl 追加用例；与其它写者互斥，并先恢复被中断的上一轮。
	lock, err := TakeRecordingLock(portDir, time.Minute)
	if err != nil {
		return res, err
	}
	defer lock.Release()
	if msg, err := restoreLocked(portDir); err != nil {
		return res, err
	} else if msg != "" {
		fmt.Fprintln(os.Stderr, msg)
	}
	// --keep 会改 cases.jsonl；先留一份副本，进程被杀时下一次读录制能换回来。
	// 正常返回（含错误）时副本丢弃：本轮追加的用例是要保留的。
	if opts.Keep != KeepNone {
		if err := saveRestorePoint(portDir); err != nil {
			return res, err
		}
		defer func() { _ = discardRestorePoint(portDir) }()
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return res, err
	}
	if err := validateRecordLanguageOptions(m, opts.Record); err != nil {
		return res, err
	}
	// fuzz 重新运行原程序来得到期望；沿用录制时保存的固定时钟，否则
	// 时间相关的结果会和 cases.jsonl 不同。
	if rf, err := readRecordedFrom(portDir); err == nil && rf.Pin != nil {
		if !pinLangSupported(m.Lang) {
			return res, fmt.Errorf("recorded-from.json 保存了 --pin-clock，但 %s 单元不是 Python 或 Node/JS/TS；请先 record --no-pin-clock", m.Lang)
		}
		opts.Record.pin = pin.Clone(rf.Pin)
		dir, cleanup, err := pin.Prepare(opts.Record.pin)
		if err != nil {
			return res, err
		}
		defer cleanup()
		opts.Record.pinDir = dir
	}
	work := filepath.Join(portDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return res, err
	}
	base := opts.Seed
	if base == 0 {
		base = time.Now().UnixNano()
	}
	res.Seed = base
	if abs, err := filepath.Abs(filepath.Join(portDir, "cases.jsonl")); err == nil {
		res.Recording = abs
	}
	res.Missing = []string{}
	res.Mismatches = []Mismatch{}
	deadline := time.Now().Add(opts.Time)
	round := int64(0)
	for {
		seed := base + round
		var calls []cases.Call
		var err error
		if opts.Generator != "" {
			calls, err = generatorCalls(opts.Generator, work, seed, opts.Cases, opts.Record.Timeout)
			if err != nil {
				return res, err
			}
		} else {
			rng := rand.New(rand.NewSource(seed))
			calls = cases.GenerateFresh(m.Functions, opts.Cases, rng)
			if len(calls) == 0 {
				return res, fmt.Errorf("%s 中没有可桥接的函数", m.Unit)
			}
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
		dres, derr := diffWithCases(portDir, out, 0, false, false)
		if derr != nil && !strings.Contains(dres.Output, "条用例匹配") {
			return res, fmt.Errorf("回放新输入失败：%w\n%s", derr, tail(dres.Output, 20))
		}
		roundRes := FuzzRound{Seed: seed, Cases: dres.Cases, Passed: dres.Passed, Failed: dres.Failed}
		res.Rounds++
		res.Cases += dres.Cases
		res.Passed += dres.Passed
		res.Failed += dres.Failed
		res.RoundDetails = append(res.RoundDetails, roundRes)
		known := map[string]bool{}
		for _, name := range res.Missing {
			known[name] = true
		}
		for _, name := range dres.Missing {
			if !known[name] {
				known[name] = true
				res.Missing = append(res.Missing, name)
			}
		}
		for _, mismatch := range dres.Mismatches {
			if len(res.Mismatches) >= 20 {
				break
			}
			res.Mismatches = append(res.Mismatches, mismatch)
		}
		if opts.Keep == KeepAll {
			n, err := keepAll(portDir, out)
			if err != nil {
				return res, err
			}
			res.Kept += n
		} else if opts.Keep == KeepMismatches && dres.Failed > 0 {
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

// generatorCalls 运行用户给的输入生成器，读取它写到 stdout 的 JSONL。
// 输出落到文件而不是管道，避免大轮次占满内存。
func generatorCalls(command, work string, seed int64, count int, timeout time.Duration) ([]cases.Call, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil, fmt.Errorf("--generator 为空：给出打印用例的命令")
	}
	outPath := filepath.Join(work, "generator-out.jsonl")
	errPath := filepath.Join(work, "generator-err.txt")
	_ = os.Remove(outPath)
	_ = os.Remove(errPath)
	outFile, err := os.Create(outPath)
	if err != nil {
		return nil, err
	}
	defer outFile.Close()
	errFile, err := os.Create(errPath)
	if err != nil {
		return nil, err
	}
	defer errFile.Close()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	cmd.Dir = work
	cmd.Stdout = outFile
	cmd.Stderr = errFile
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("RUST_ANYTHING_SEED=%d", seed),
		fmt.Sprintf("RUST_ANYTHING_CASES=%d", count),
		fmt.Sprintf("GOLANG_ANYTHING_SEED=%d", seed),
		fmt.Sprintf("GOLANG_ANYTHING_CASES=%d", count),
	)
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	if err := runFileCommand(cmd, timeout); err != nil {
		stderr, _ := os.ReadFile(errPath)
		said := ""
		if text := strings.TrimSpace(string(stderr)); text != "" {
			said = "：" + tail(text, 10)
		}
		return nil, fmt.Errorf("generator 命令失败（seed %d）%s：%v", seed, said, err)
	}
	_ = outFile.Close()
	errFile.Close()
	out, err := cases.ReadCalls(outPath)
	if err != nil {
		return nil, fmt.Errorf("generator 命令（seed %d）输出的用例无法读取：%w", seed, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("generator 命令（seed %d）没有打印任何用例", seed)
	}
	return out, nil
}

// runFileCommand 运行已经接好文件的命令，并在超时后杀掉它。
func runFileCommand(cmd *exec.Cmd, timeout time.Duration) error {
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
		return fmt.Errorf("超时（%s）", timeout)
	}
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
	return appendCaseLines(portDir, appendLines)
}

// keepAll 追加这一轮的全部新用例，去重后写入。
func keepAll(portDir, fuzzCases string) (int, error) {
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
	for _, line := range lines {
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		appendLines = append(appendLines, line)
	}
	if len(appendLines) == 0 {
		return 0, nil
	}
	return appendCaseLines(portDir, appendLines)
}

func appendCaseLines(portDir string, lines []string) (int, error) {
	// 保留的用例也要进要提交的 cases.jsonl：含秘密环境变量的值就不写（rust 的
	// fuzz::append_kept），现有录制保持不动。
	if found := findRecordedSecrets(strings.Join(lines, "\n"), os.Environ()); len(found) > 0 {
		listed := make([]string, len(found))
		for i, f := range found {
			listed[i] = fmt.Sprintf("%s (in %s)", f.Name, strings.Join(f.Functions, ", "))
		}
		return 0, fmt.Errorf("保留的用例含有环境秘密的值：%s；cases.jsonl 是要提交的，本次没有追加。用 `env -u NAME golang-anything fuzz ...` 重跑，或修改返回这些值的函数/输入", strings.Join(listed, "; "))
	}
	f, err := os.OpenFile(filepath.Join(portDir, "cases.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	for _, line := range lines {
		if _, err := fmt.Fprintln(f, line); err != nil {
			return 0, err
		}
	}
	return len(lines), nil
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
