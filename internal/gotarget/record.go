package gotarget

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/drivers"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
	"golang-anything/internal/pin"
	"golang-anything/internal/proc"
	"golang-anything/internal/pyparse"
	"golang-anything/internal/sandbox"
	walkpkg "golang-anything/internal/walk"
)

// RecordOptions 调整 record 运行原始程序的方式。
type RecordOptions struct {
	Runs      int
	Count     int
	Inputs    string
	FromTests bool
	// TestCommand 是 `--from-tests -- <command>` 给出的测试命令；非空时执行测试并
	// 捕获真实调用，为空时退回保守的 pytest 字面量解析。
	TestCommand []string
	// AllowDropped 是驱动可以丢掉的用例数上限（record --allow-dropped N）。
	AllowDropped int
	// Sandbox 把原程序放进受限进程（record --sandbox）。
	Sandbox        bool
	PinClock       bool
	NoPinClock     bool
	FloatTolerance float64
	Timeout        time.Duration
	Python         string
	Java           string
	Javac          string
	Node           string
	Ruby           string
	Clang          string
	Php            string
	Pwsh           string
	Kotlin         string
	Dotnet         string
	Swift          string
	// ErrorMessages 是 record --messages/--no-messages 的选择；nil 表示不改。
	ErrorMessages *bool
	// Module 是 TypeScript/JavaScript 单元要导入的替代模块（如构建产物），
	// 而不是源文件。其他语言明确报错。
	Module string
	// ResolveFrom 是 TypeScript/JavaScript 单元解析 npm 包的目录（其
	// node_modules 被 Node 的 resolve 钩子使用）。其他语言明确报错。
	ResolveFrom string
	// NodeArgs 是传给 node 的额外参数（如 --import=tsx），仅 TS/JS。
	NodeArgs []string

	// pin 是解析后的固定时钟，pinDir 是已写出的钩子目录；runDriver 用它们
	// 包装 Python/Node 驱动。
	pin    *pin.Config
	pinDir string
	// coverageDir 是 Node 写 V8 覆盖的目录，仅 TypeScript/JavaScript 单元使用。
	coverageDir string
}

// RecordResult 汇总一次录制。
type RecordResult struct {
	Cases     int
	Wildcards int
	Unstable  []string
	FromTests int
	TestFiles int
	// TestSource 说明 FromTests 的来源：command（执行测试命令）或 pytest-literal
	// （没有命令时的保守静态解析）。
	TestSource string
	Coverage   *model.Coverage
	// Dropped 是驱动没有给出结果的用例数。
	Dropped int
}

// Record 生成用例，把原始程序跑两遍，保存一致的结果。两次
// 运行结果不一致的值会变成通配符并列出，让哈希顺序或时钟差异
// 可见，而不是被静默固定。
func Record(portDir string, opts RecordOptions) (RecordResult, error) {
	var res RecordResult
	// 驱动以 work 为工作目录运行，拼进 work 的路径会再相对 work 解析一次，
	// 所以这里先把端口目录变成绝对路径。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return res, err
	}
	// record 会替换 cases.jsonl；与 fuzz/held-out 的写者互斥，并先恢复被中断的
	// fuzz 留下的临时用例（rust 的 RecordingLock::take_recovered）。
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
	m, err := ReadManifest(portDir)
	if err != nil {
		return res, err
	}
	if opts.ErrorMessages != nil && m.ErrorMessages != *opts.ErrorMessages {
		m.ErrorMessages = *opts.ErrorMessages
		if err := WriteManifest(portDir, m); err != nil {
			return res, err
		}
	}
	// rust-anything 把比较设置写在 manifest 里，record 会把这次的
	// --float-tolerance 记下来；gate 再和 recorded-from.json 的快照对账。
	var wantTol *float64
	if opts.FloatTolerance > 0 {
		tol := opts.FloatTolerance
		wantTol = &tol
	}
	if !sameTolerance(m.FloatTolerance, wantTol) {
		m.FloatTolerance = wantTol
		if err := WriteManifest(portDir, m); err != nil {
			return res, err
		}
	}
	if err := validateRecordLanguageOptions(m, opts); err != nil {
		return res, err
	}
	existing, rfErr := readRecordedFrom(portDir)
	hasExisting := rfErr == nil
	pinCfg, err := resolveRecordPin(m, existing, hasExisting, opts)
	if err != nil {
		return res, err
	}
	if pinCfg != nil {
		dir, cleanup, err := pin.Prepare(pinCfg)
		if err != nil {
			return res, err
		}
		defer cleanup()
		opts.pin, opts.pinDir = pinCfg, dir
	}
	work := filepath.Join(portDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return res, err
	}
	if m.Lang == model.Ts || m.Lang == model.Python {
		opts.coverageDir = filepath.Join(work, "coverage")
		_ = os.RemoveAll(opts.coverageDir)
		if err := os.MkdirAll(opts.coverageDir, 0o755); err != nil {
			return res, err
		}
		if m.Lang == model.Python {
			files, err := pythonCoverageSources(m)
			if err != nil {
				return res, err
			}
			b, err := json.Marshal(files)
			if err != nil {
				return res, err
			}
			if err := os.WriteFile(filepath.Join(work, "python-coverage-sources.json"), b, 0o644); err != nil {
				return res, err
			}
		}
	}
	calls := cases.Generate(m.Functions, opts.Count)
	if m.Lang == model.Ts {
		// TS/JS 只有自包含的默认表达式能写进录制驱动；依赖原模块运行时的
		// 表达式回放时会变成零值，宁可不生成，也不记录一条注定不同的用例。
		calls = dropUnknownDefaultCalls(calls, m.Functions)
	}
	if opts.Inputs != "" {
		extra, err := cases.ReadCalls(opts.Inputs)
		if err != nil {
			return res, fmt.Errorf("--inputs：%w", err)
		}
		calls = append(calls, extra...)
	}
	if opts.FromTests {
		if m.Lang != model.Python && m.Lang != model.Ts {
			return res, fmt.Errorf("--from-tests 目前只支持 TS/JS 与 Python 单元，%s 单元不支持", m.Lang)
		}
		var extra []cases.Call
		if len(opts.TestCommand) > 0 {
			captured, err := Capture(portDir, opts.TestCommand, opts.Timeout)
			if err != nil {
				return res, fmt.Errorf("--from-tests：%w", err)
			}
			extra, err = cases.ReadCalls(captured.Inputs)
			if err != nil {
				return res, fmt.Errorf("--from-tests：%w", err)
			}
			res.FromTests, res.TestSource = len(extra), "command"
			if len(extra) == 0 {
				return res, fmt.Errorf("--from-tests：测试命令运行了，但没有调用 %s 的导出函数", m.Module)
			}
		} else {
			if m.Lang == model.Ts {
				return res, fmt.Errorf("--from-tests 对 TS/JS 单元需要测试命令，例如 --from-tests -- npx jest")
			}
			var exported []string
			for _, fn := range m.Functions {
				if ok, _ := fn.Bridgeable(); ok {
					exported = append(exported, fn.Name)
				}
			}
			root := m.Root
			if root == "" {
				root = m.SourceRoot
			}
			harvested, err := pyparse.HarvestTests(root, m.Module, exported)
			if err != nil {
				return res, fmt.Errorf("--from-tests：%w", err)
			}
			res.FromTests, res.TestFiles = len(harvested.Calls), len(harvested.Files)
			res.TestSource = "pytest-literal"
			if len(harvested.Calls) == 0 {
				return res, fmt.Errorf("--from-tests：在 %s 中没有找到 %s 导出函数的字面量调用；只读取 test_*.py / *_test.py 的测试函数，参数必须是 None/True/False、数字、字符串或它们组成的 list/tuple/dict；要执行真实测试，用 --from-tests -- <test command>", root, m.Module)
			}
			for _, call := range harvested.Calls {
				extra = append(extra, cases.Call{Fn: call.Fn, Args: call.Args, Kwargs: call.Kwargs})
			}
		}
		seen := map[string]bool{}
		for _, call := range calls {
			seen[callKey(call)] = true
		}
		for _, call := range extra {
			key := callKey(call)
			if seen[key] {
				continue
			}
			seen[key] = true
			calls = append(calls, call)
		}
	}
	if len(calls) == 0 {
		return res, fmt.Errorf("%s 中没有可桥接的函数", m.Unit)
	}
	casesIn := filepath.Join(work, "cases-in.jsonl")
	var in bytes.Buffer
	if err := cases.WriteCalls(&in, calls); err != nil {
		return res, err
	}
	if err := os.WriteFile(casesIn, in.Bytes(), 0o644); err != nil {
		return res, err
	}

	runs := opts.Runs
	if runs < 1 {
		runs = 2
	}
	recorded := make([][]cases.Recorded, 0, runs)
	allowedDropped := allowDropped(opts.AllowDropped)
	droppedTotal := 0
	for i := 0; i < runs; i++ {
		out := filepath.Join(work, fmt.Sprintf("run%d.jsonl", i+1))
		if err := runDriver(m, work, casesIn, out, opts); err != nil {
			return res, err
		}
		f, err := os.Open(out)
		if err != nil {
			return res, err
		}
		recs, err := cases.ReadRecorded(f)
		f.Close()
		if err != nil {
			return res, err
		}
		if len(recs) > len(calls) {
			return res, fmt.Errorf("驱动写了 %d 条用例，多于请求的 %d 条", len(recs), len(calls))
		}
		if dropped := len(calls) - len(recs); dropped > 0 {
			if dropped > allowedDropped {
				return res, fmt.Errorf("驱动丢了 %d 条用例（请求 %d，得到 %d）：结果无法编码或原程序结束了运行；确认后可用 --allow-dropped %d",
					dropped, len(calls), len(recs), dropped)
			}
			if dropped > droppedTotal {
				droppedTotal = dropped
			}
		}
		recorded = append(recorded, recs)
	}
	if droppedTotal > 0 {
		var err error
		calls, recorded, err = alignDropped(calls, recorded)
		if err != nil {
			return res, err
		}
		if len(calls) == 0 {
			return res, fmt.Errorf("所有用例都被驱动丢掉（--allow-dropped %d）", allowedDropped)
		}
	}
	res.Dropped = droppedTotal

	lines := make([][]byte, 0, len(calls))
	for i, call := range calls {
		base := recorded[0][i]
		args := make([]any, len(base.Args))
		for j, a := range base.Args {
			args[j] = cases.Normalize(a)
		}
		unstable := false
		for _, run := range recorded[1:] {
			if !sameRun(base, run[i]) {
				unstable = true
				break
			}
		}
		var line []byte
		if unstable {
			res.Wildcards++
			res.Unstable = append(res.Unstable, call.Fn)
			line, _ = json.Marshal(map[string]any{
				"fn":   call.Fn,
				"args": cases.Encode(args),
				"ok":   map[string]any{"$any": true},
			})
		} else {
			entry := map[string]any{"fn": call.Fn, "args": cases.Encode(args)}
			if base.Post {
				entry["post"] = true
				if base.Stdout != nil {
					entry["stdout"] = *base.Stdout
				}
				if len(base.ArgsAfter) > 0 {
					after := make([]any, len(base.ArgsAfter))
					for j, a := range base.ArgsAfter {
						after[j] = cases.Normalize(a)
					}
					entry["args_after"] = cases.Encode(after)
				}
			}
			if base.Err != nil {
				entry["err"] = *base.Err
			} else {
				entry["ok"] = json.RawMessage(base.OK)
			}
			if len(base.Callbacks) > 0 {
				entry["callbacks"] = base.Callbacks
			}
			line, _ = json.Marshal(entry)
		}
		lines = append(lines, line)
	}
	var out bytes.Buffer
	for _, line := range lines {
		out.Write(line)
		out.WriteByte('\n')
	}
	casesPath := filepath.Join(portDir, "cases.jsonl")
	previousCases, previousErr := os.ReadFile(casesPath)
	if err := os.WriteFile(casesPath, out.Bytes(), 0o644); err != nil {
		return res, err
	}
	// cases.jsonl 是要提交的：值出现在录制里的秘密环境变量（*TOKEN*、*SECRET* 等）
	// 必须拒绝录制，并尽量把不含秘密的旧录制放回去（rust 的 refuse_recorded_secrets）。
	if err := refuseRecordedSecrets(casesPath, previousCases, previousErr == nil, os.Environ()); err != nil {
		return res, err
	}
	res.Cases = len(calls)

	srcHash, err := SourceHash(m)
	if err != nil {
		return res, err
	}
	casesHashValue, count, err := CasesHash(casesPath, 0)
	if err != nil {
		return res, err
	}
	rf := model.RecordedFrom{
		Schema:         "golang-anything/recorded-from@1",
		Lang:           m.Lang,
		Unit:           m.Unit,
		SourceHash:     srcHash,
		CasesHash:      casesHashValue,
		Cases:          count,
		FloatTolerance: opts.FloatTolerance,
		Loosened:       &model.RecordedLoosening{FloatTolerance: wantTol, IgnoreKeyOrder: m.IgnoreKeyOrder},
		Pin:            opts.pin,
		RecordedAt:     time.Now().UTC().Format(time.RFC3339),
		Dropped:        droppedTotal,
	}
	if err := writeRecordedFrom(portDir, rf); err != nil {
		return res, err
	}
	if opts.coverageDir != "" {
		if m.Lang == model.Python {
			res.Coverage = PythonCoverage(opts.coverageDir, m)
		} else {
			res.Coverage = NodeCoverage(opts.coverageDir, m)
		}
	}
	if err := SaveFingerprint(portDir, m, res.Coverage); err != nil {
		return res, err
	}
	return res, nil
}

// allowDropped 是 --allow-dropped N 与环境变量抬高后的上限。rust-anything 用
// RUST_ANYTHING_ALLOW_DROPPED 抬高它；Go 用 GOLANG_ANYTHING_ALLOW_DROPPED，并接受前者，
// 这样从 rust 工作流切过来的脚本不用改。非法值（负数、非整数）被忽略。
func allowDropped(allowed int) int {
	for _, name := range []string{"GOLANG_ANYTHING_ALLOW_DROPPED", "RUST_ANYTHING_ALLOW_DROPPED"} {
		raw, ok := os.LookupEnv(name)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err == nil && n > allowed {
			allowed = n
		}
	}
	return allowed
}

// alignDropped 在驱动丢掉部分用例后，按 fn+参数 把每次运行的录制结果对齐；
// 任一运行都缺的用例视为 dropped，不写进 cases.jsonl。
func alignDropped(calls []cases.Call, runs [][]cases.Recorded) ([]cases.Call, [][]cases.Recorded, error) {
	byRun := make([]map[string][]cases.Recorded, len(runs))
	for i, run := range runs {
		m := map[string][]cases.Recorded{}
		for _, rec := range run {
			b, err := json.Marshal(cases.Normalize(rec.Args))
			if err != nil {
				return nil, nil, err
			}
			key := rec.Fn + "\x00" + string(b)
			m[key] = append(m[key], rec)
		}
		byRun[i] = m
	}
	var kept []cases.Call
	aligned := make([][]cases.Recorded, len(runs))
	for i := range aligned {
		aligned[i] = []cases.Recorded{}
	}
	for _, call := range calls {
		b, err := json.Marshal(cases.Encode(call.Args))
		if err != nil {
			return nil, nil, err
		}
		key := call.Fn + "\x00" + string(b)
		chosen := make([]cases.Recorded, len(runs))
		ok := true
		for i := range runs {
			list := byRun[i][key]
			if len(list) == 0 {
				ok = false
				break
			}
			chosen[i] = list[0]
			byRun[i][key] = list[1:]
		}
		if !ok {
			continue
		}
		kept = append(kept, call)
		for i := range runs {
			aligned[i] = append(aligned[i], chosen[i])
		}
	}
	return kept, aligned, nil
}

// dropUnknownDefaultCalls 去掉省略了无法还原默认值的参数的调用。TS/JS
// 只有自包含的默认表达式能写进录制驱动（见 tsDefaultLiteral）；模块/导入
// 绑定、undefined、模板替换等依赖原始模块的运行时，回放时只会拿到 Go
// 零值，因此不生成这类用例。
func dropUnknownDefaultCalls(calls []cases.Call, fns []model.Func) []cases.Call {
	byName := make(map[string]model.Func, len(fns))
	for _, fn := range fns {
		byName[fn.Name] = fn
	}
	out := calls[:0]
	for _, c := range calls {
		fn, ok := byName[c.Fn]
		if !ok || len(c.Kwargs) > 0 {
			out = append(out, c)
			continue
		}
		drop := false
		for i := len(c.Args); i < len(fn.Params); i++ {
			if fn.Params[i].HasDefault && fn.Params[i].Default == "" {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, c)
		}
	}
	return out
}

// resolveRecordPin 合并命令行与 recorded-from.json 中的固定时钟，并在
// 不支持的语言上明确报错。
func resolveRecordPin(m model.Manifest, existing model.RecordedFrom, hasExisting bool, opts RecordOptions) (*pin.Config, error) {
	if opts.PinClock && opts.NoPinClock {
		return nil, errors.New("--pin-clock 与 --no-pin-clock 不能同时使用")
	}
	if opts.NoPinClock {
		return nil, nil
	}
	var saved *pin.Config
	if hasExisting {
		saved = existing.Pin
	}
	if !pinLangSupported(m.Lang) {
		if saved != nil {
			return nil, fmt.Errorf("已保存 --pin-clock 只支持 Python 和 Node/JS/TS 单元录制；%s 单元请加 --no-pin-clock", m.Lang)
		}
		if opts.PinClock {
			return nil, fmt.Errorf("--pin-clock 目前只支持 Python 和 Node/JS/TS 单元录制，%s 单元不支持", m.Lang)
		}
		return nil, nil
	}
	if !opts.PinClock {
		if saved == nil {
			return nil, nil
		}
		return pin.Clone(saved), nil
	}
	if saved != nil {
		return pin.Clone(saved), nil
	}
	return pin.Default(), nil
}

func pinLangSupported(l model.Lang) bool {
	return l == model.Python || l == model.Ts
}

// validateRecordLanguageOptions 拒绝 Node/TS 专属选项用在其他语言上，
// 而不是静默忽略。Rust 只在 TS/JS 上解释这些参数。
func validateRecordLanguageOptions(m model.Manifest, opts RecordOptions) error {
	if m.Lang == model.Ts {
		return nil
	}
	var unsupported []string
	if opts.Module != "" {
		unsupported = append(unsupported, "--module")
	}
	if opts.ResolveFrom != "" {
		unsupported = append(unsupported, "--resolve-from")
	}
	if len(opts.NodeArgs) > 0 {
		unsupported = append(unsupported, "--node-arg")
	}
	if len(unsupported) > 0 {
		return fmt.Errorf("%s 只支持 TypeScript/JavaScript 单元，%s 单元不支持；Node 解析参数不适用于该语言",
			strings.Join(unsupported, "、"), m.Lang)
	}
	return nil
}

func callKey(c cases.Call) string {
	payload := map[string]any{"fn": c.Fn, "args": cases.Encode(c.Args)}
	if len(c.Kwargs) > 0 {
		payload["kwargs"] = cases.Encode(c.Kwargs)
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Sprintf("%s%v%v", c.Fn, c.Args, c.Kwargs)
	}
	return string(b)
}

func sameStringPtr(a, b *string) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	return a == nil || *a == *b
}

func sameRun(a, b cases.Recorded) bool {
	if (a.Err == nil) != (b.Err == nil) {
		return false
	}
	if a.Err != nil {
		return *a.Err == *b.Err
	}
	if !a.HasOK() || !b.HasOK() {
		return false
	}
	if !reflect.DeepEqual(a.Callbacks, b.Callbacks) {
		return false
	}
	if a.Post != b.Post || !reflect.DeepEqual(a.ArgsAfter, b.ArgsAfter) || !sameStringPtr(a.Stdout, b.Stdout) {
		return false
	}
	ok, _ := cases.Equal(a.Result(), b.Result(), 0)
	return ok
}

func runDriver(m model.Manifest, work, casesIn, out string, opts RecordOptions) error {
	switch m.Lang {
	case model.Python:
		driver := filepath.Join(work, "record_driver.py")
		if err := os.WriteFile(driver, []byte(drivers.PythonRecord), 0o644); err != nil {
			return err
		}
		cmd := exec.Command(pythonBin(opts.Python), driver, m.SourceRoot, m.Module, casesIn, out)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1", "CI=1")
		if opts.coverageDir != "" {
			cmd.Env = append(cmd.Env,
				"GOLANG_ANYTHING_COVERAGE="+opts.coverageDir,
				"GOLANG_ANYTHING_COVERAGE_FILES="+filepath.Join(work, "python-coverage-sources.json"),
			)
		}
		cmd.Env = pin.ApplyEnv(cmd.Env, opts.pin, opts.pinDir)
		wrapped, err := sandboxCommand(cmd, m, work, opts)
		if err != nil {
			return err
		}
		cmd = wrapped
		output, err := proc.Run(cmd, opts.Timeout)
		if err != nil {
			return fmt.Errorf("Python 驱动失败：%w\n%s", err, tail(output, 30))
		}
		return nil
	case model.Java:
		driverDir := filepath.Join(work, "java")
		classes := filepath.Join(driverDir, "classes")
		if err := os.MkdirAll(classes, 0o755); err != nil {
			return err
		}
		driver := filepath.Join(driverDir, "RecordDriver.java")
		if err := os.WriteFile(driver, []byte(drivers.JavaRecord), 0o644); err != nil {
			return err
		}
		sources, err := javaSources(m.SourceRoot)
		if err != nil {
			return err
		}
		sources = append(sources, driver)
		javaBinPath, javacBin := opts.Java, opts.Javac
		if javaBinPath == "" || javacBin == "" {
			if j, c, ok := proc.FindJava(); ok {
				if javaBinPath == "" {
					javaBinPath = j
				}
				if javacBin == "" {
					javacBin = c
				}
			}
		}
		javac := javacBin
		if javac == "" {
			javac = "javac"
		}
		cmd := exec.Command(javac, append([]string{"-d", classes, "-encoding", "UTF-8"}, sources...)...)
		cmd.Dir = work
		output, err := proc.Run(cmd, opts.Timeout)
		if err != nil {
			return fmt.Errorf("javac 失败：%w\n%s", err, tail(output, 30))
		}
		java := javaBinPath
		if java == "" {
			java = "java"
		}
		cmd = exec.Command(java, "-Dfile.encoding=UTF-8", "-cp", classes, "RecordDriver", m.Module, casesIn, out)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "CI=1")
		if cmd, err = sandboxCommand(cmd, m, work, opts); err != nil {
			return err
		}
		output, err = proc.Run(cmd, opts.Timeout)
		if err != nil {
			return fmt.Errorf("Java 驱动失败：%w\n%s", err, tail(output, 30))
		}
		return nil
	case model.Csharp:
		dotnet, err := csharpDotnet(opts.Dotnet)
		if err != nil {
			return err
		}
		dll, err := prepareCsharpDriver(m, work, dotnet, opts.Timeout)
		if err != nil {
			return err
		}
		driverDir := filepath.Join(work, "csharp")
		targets := filepath.Join(driverDir, "targets.json")
		if err := writeCsharpTargets(m, targets); err != nil {
			return err
		}
		cmd := exec.Command(dotnet, dll, targets, casesIn, out)
		cmd.Dir = work
		cmd.Env = csharpEnv()
		wrapped, err := sandboxCommand(cmd, m, work, opts)
		if err != nil {
			return err
		}
		cmd = wrapped
		output, err := proc.Run(cmd, opts.Timeout)
		if err != nil {
			return fmt.Errorf("C# 驱动失败：%w\n%s", err, tail(output, 30))
		}
		return nil
	case model.Swift:
		swiftc := opts.Swift
		if swiftc == "" {
			path, ok := proc.FindSwift()
			if !ok {
				return fmt.Errorf("没有可运行的 Swift 编译器（swiftc）；Swift 单元需要 swiftc 才能 record")
			}
			swiftc = path
		}
		bin, err := prepareSwiftDriver(m, work, swiftc, opts.Timeout)
		if err != nil {
			return err
		}
		return runSwiftCases(bin, work, casesIn, out, opts)
	}
	return langpkg.Record(m.Lang, work, m, casesIn, out, langpkg.Options{
		Timeout:     opts.Timeout,
		Node:        opts.Node,
		Ruby:        opts.Ruby,
		Clang:       opts.Clang,
		Php:         opts.Php,
		Pwsh:        opts.Pwsh,
		Kotlin:      opts.Kotlin,
		Dotnet:      opts.Dotnet,
		Pin:         opts.pin,
		PinDir:      opts.pinDir,
		Module:      opts.Module,
		ResolveFrom: opts.ResolveFrom,
		NodeArgs:    opts.NodeArgs,
		CoverageDir: opts.coverageDir,
		Sandbox:     sandboxOptions(m, work, opts),
	})
}

// sandboxOptions 是录制驱动运行原程序时的沙箱配置；没开 --sandbox 时为 nil。
func sandboxOptions(m model.Manifest, work string, opts RecordOptions) *sandbox.Options {
	if !opts.Sandbox {
		return nil
	}
	root := m.Root
	if root == "" {
		root = m.SourceRoot
	}
	return &sandbox.Options{ReadOnly: root, Scratch: filepath.Join(work, "sandbox"), Writable: []string{work}}
}

func sandboxCommand(cmd *exec.Cmd, m model.Manifest, work string, opts RecordOptions) (*exec.Cmd, error) {
	spec := sandboxOptions(m, work, opts)
	if spec == nil {
		return cmd, nil
	}
	return sandbox.Wrap(cmd, *spec)
}

func pythonBin(preferred string) string {
	if preferred != "" {
		return preferred
	}
	if path, ok := proc.FindPython(); ok {
		return path
	}
	return "python"
}

// pythonCoverageSources 是单元所在目录里的 Python 文件；覆盖只看这些文件。
func pythonCoverageSources(m model.Manifest) ([]string, error) {
	unit := filepath.Join(m.Root, filepath.FromSlash(m.Unit))
	dir := filepath.Dir(unit)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".py") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out, nil
}

func javaSources(root string) ([]string, error) {
	var out []string
	skip := map[string]bool{
		".git": true, "target": true, "build": true, "out": true, ".gradle": true,
		"node_modules": true, WorkDir: true, "classes": true,
	}
	err := walkpkg.Walk(root, func(name string) bool { return skip[name] },
		func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(path, ".java") {
				out = append(out, path)
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

// runSwiftCases 每个用例起一个进程：Swift 的 overflow/! nil 会终止整个进程，
// 一条用例的 trap 不能带走后面的用例。没有写出结果的那条记成 trap。
func runSwiftCases(bin, work, casesIn, out string, opts RecordOptions) error {
	data, err := os.ReadFile(casesIn)
	if err != nil {
		return err
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	for i, line := range lines {
		caseFile := filepath.Join(work, fmt.Sprintf("swift-case-%d.jsonl", i))
		part := filepath.Join(work, fmt.Sprintf("swift-out-%d.jsonl", i))
		_ = os.Remove(part)
		if err := os.WriteFile(caseFile, []byte(line+"\n"), 0o644); err != nil {
			return err
		}
		cmd := exec.Command(bin, caseFile, part)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "CI=1")
		wrapped, err := sandboxCommand(cmd, mFromWork(work), work, opts)
		if err != nil {
			return err
		}
		cmd = wrapped
		_, runErr := proc.Run(cmd, opts.Timeout)
		if b, err := os.ReadFile(part); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			if _, err := f.Write(b); err != nil {
				return err
			}
			if len(b) > 0 && b[len(b)-1] != '\n' {
				if _, err := f.WriteString("\n"); err != nil {
					return err
				}
			}
			continue
		}
		// 没有结果：进程被 trap/信号终止，或驱动没有写文件。
		var call struct {
			Fn   string          `json:"fn"`
			Args json.RawMessage `json:"args"`
		}
		_ = json.Unmarshal([]byte(line), &call)
		status := "unknown"
		if exit, ok := runErr.(*exec.ExitError); ok {
			status = fmt.Sprintf("exit %d", exit.ExitCode())
			if ws, ok := exit.Sys().(interface {
				Signaled() bool
				Signal() os.Signal
			}); ok && ws.Signaled() {
				status = fmt.Sprintf("signal %v", ws.Signal())
			}
		}
		if runErr == nil {
			status = "no output"
		}
		// A Swift trap prints a backtrace with addresses; keep only the signal,
		// so two recording runs agree.
		trap := map[string]any{
			"fn": call.Fn, "args": json.RawMessage(call.Args),
			"err": "trap: stopped by " + status,
		}
		b, err := json.Marshal(trap)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(b, '\n')); err != nil {
			return err
		}
	}
	return nil
}

func mFromWork(work string) model.Manifest {
	if m, err := ReadManifest(filepath.Dir(work)); err == nil {
		return m
	}
	return model.Manifest{}
}

func sourceExt(l model.Lang, ext string) bool {
	switch l {
	case model.Python:
		return ext == ".py"
	case model.Java:
		return ext == ".java"
	case model.Ts:
		switch ext {
		case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
			return true
		}
	case model.Ruby:
		return ext == ".rb"
	case model.Csharp:
		return ext == ".cs"
	case model.Swift:
		return ext == ".swift"
	}
	return false
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// SourceHash 计算单元所在目录中原始文件的指纹。
func SourceHash(m model.Manifest) (string, error) {
	unit := filepath.Join(m.Root, filepath.FromSlash(m.Unit))
	var files []string
	if m.Lang == model.Csharp {
		// C# 单元依赖同项目的其他文件；只按单元目录取指纹会漏掉它们。
		projectDir, _ := csharpUnitProject(m)
		all, err := csharpSources(m, projectDir)
		if err != nil {
			return "", err
		}
		files = all
	} else {
		dir := filepath.Dir(unit)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := filepath.Ext(e.Name())
			if sourceExt(m.Lang, ext) {
				files = append(files, filepath.Join(dir, e.Name()))
			}
		}
	}
	sort.Strings(files)
	h := fnv.New64a()
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		h.Write(b)
		h.Write([]byte{0})
	}
	return fmt.Sprintf("%x", h.Sum64()), nil
}

// CasesHash 对 cases.jsonl 的前 n 行（n 为 0 时全部）取哈希，并返回
// 文件中的行数。
func CasesHash(path string, n int) (string, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := fnv.New64a()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	count := 0
	for sc.Scan() {
		count++
		if n > 0 && count > n {
			continue
		}
		h.Write(sc.Bytes())
		h.Write([]byte{'\n'})
	}
	if err := sc.Err(); err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%x", h.Sum64()), count, nil
}

// sameTolerance 比较两个可选的浮点容差（nil 表示没有设置）。
func sameTolerance(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
