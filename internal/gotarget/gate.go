package gotarget

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
	walkpkg "golang-anything/internal/walk"
)

// Check 是一条 gate 结果。字段与 rust-anything 的 `gate --json` 相同：
// name、passed、detail，失败时还有 fix。
type Check struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// Count 是行为检查匹配到的用例数（rust 的 audit::Count）。
type Count struct {
	Matched int `json:"matched"`
	Total   int `json:"total"`
}

// Loosening 是录制用例在什么条件下比较的（rust 的 recording::Loosening）：
// 绿色的 gate 也必须说清有没有放宽比较，所以它是必输出的字段。
type Loosening struct {
	FloatTolerance *float64 `json:"float_tolerance"`
	IgnoreKeyOrder bool     `json:"ignore_key_order"`
	KnownDiffs     int      `json:"known_diffs"`
	Dropped        int      `json:"dropped"`
}

// GateContext 是检查之外这次判定依赖的东西：行为检查的数字、比较条件、
// 以及调用者点名接受过什么（rust 的 GateOutcome.behavior/comparison/notes）。
type GateContext struct {
	Behavior   *Count
	Comparison Loosening
	Notes      []string
}

// GateOutcome 是 `gate --json` 的顶层形状，字段与 rust-anything 的
// GateOutcome 对齐：passed/failed/behavior/checks/comparison/notes。
type GateOutcome struct {
	Passed     bool      `json:"passed"`
	Failed     []string  `json:"failed"`
	Behavior   *Count    `json:"behavior,omitempty"`
	Checks     []Check   `json:"checks"`
	Comparison Loosening `json:"comparison"`
	Notes      []string  `json:"notes"`
}

// Outcome 把检查列表包成顶层结果（没有上下文时 comparison 全零、notes 为空）。
func Outcome(checks []Check) GateOutcome {
	return OutcomeFrom(checks, GateContext{})
}

// OutcomeFrom 用检查列表与上下文组成顶层结果，并算出失败的检查名。
func OutcomeFrom(checks []Check, ctx GateContext) GateOutcome {
	if checks == nil {
		checks = []Check{}
	}
	failed := []string{}
	notes := ctx.Notes
	if notes == nil {
		notes = []string{}
	}
	outcome := GateOutcome{
		Passed: true, Failed: failed, Behavior: ctx.Behavior, Checks: checks,
		Comparison: ctx.Comparison, Notes: notes,
	}
	for _, c := range checks {
		if !c.Passed {
			outcome.Passed = false
			outcome.Failed = append(outcome.Failed, c.Name)
		}
	}
	return outcome
}

// CheckEvent 是 `gate --json-events` 的一行：每得出一个检查就输出一条，
// 最后一条是 result（rust-anything 的 gate::emit）。
type CheckEvent struct {
	Event  string `json:"event"`
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// Gate 是一个端口的完成定义：gofmt、vet、build、测试、干净回放、
// 每个函数都已移植、没有未解释的 unsafe 或 panic、没有硬编码录制值、没有丢失测试、
// 未编辑的录制和体积上限。
func Gate(portDir string) ([]Check, error) {
	return GateStream(portDir, GateOptions{}, nil)
}

// GateStream 与 Gate 相同，但接受调用者点名的 GateOptions，并且每得出一个检查就回调
// 一次 emit，供 `gate --json-events` 边跑边输出（emit 为 nil 时就是 Gate）。
func GateStream(portDir string, opts GateOptions, emit func(Check)) ([]Check, error) {
	checks, _, err := GateStreamWithContext(portDir, opts, emit)
	return checks, err
}

// GateStreamWithContext 除检查外还返回本次判定依赖的上下文（行为数字、比较条件、
// 调用者点名接受过什么），供 `gate --json` 的 behavior/comparison/notes 使用。
func GateStreamWithContext(portDir string, opts GateOptions, emit func(Check)) ([]Check, GateContext, error) {
	// 上一次 fuzz/held-out 被杀时会把临时用例留在 cases.jsonl 里；读录制之前先换
	// 回来（另一个进程正在写时不碰，它自己的用例可能是要保留的）。
	if msg, err := RecoverInterrupted(portDir); err != nil {
		return nil, GateContext{}, err
	} else if msg != "" {
		fmt.Fprintln(os.Stderr, msg)
	}
	// 检查以端口目录为工作目录运行子进程，相对路径会被再解析一次。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return nil, GateContext{}, err
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return nil, GateContext{}, err
	}
	var checks []Check
	add := func(c Check) {
		checks = append(checks, c)
		if emit != nil {
			emit(c)
		}
	}

	allGo, err := goFiles(portDir, true)
	if err != nil {
		return nil, GateContext{}, err
	}
	nonTest, err := goFiles(portDir, false)
	if err != nil {
		return nil, GateContext{}, err
	}
	scopedNonTest, err := scopedFiles(portDir, m, nonTest)
	if err != nil {
		return nil, GateContext{}, err
	}
	scopedAll, err := scopedFiles(portDir, m, allGo)
	if err != nil {
		return nil, GateContext{}, err
	}

	add(fmtCheck(portDir, allGo))
	add(commandCheck("vet", "go vet ./...", portDir, "go", "vet", "./..."))
	add(commandCheck("build", "go build ./...", portDir, "go", "build", "./..."))
	add(commandCheck("test", "go test ./...", portDir, "go", "test", "./..."))
	if m.Kind == "c-shared" {
		add(abiCheck(portDir, m))
	}
	if m.Kind == "wasm" {
		add(wasmCheck(portDir, m))
	}

	diffRes, diffErr := DiffWith(portDir, 0, false, m.ErrorMessages)
	detail := lastLine(diffRes.Output)
	if diffErr != nil && detail == "" {
		detail = diffErr.Error()
	}
	if len(diffRes.StaleKnown) > 0 {
		var stale []string
		for _, e := range diffRes.StaleKnown {
			stale = append(stale, e.Fn)
		}
		detail += "；known-diffs 条目不再发生：" + strings.Join(stale, ", ")
	}
	add(Check{
		Name: "behavior", Passed: diffErr == nil && len(diffRes.StaleKnown) == 0,
		Detail: detail, Fix: "运行 `golang-anything diff .`",
	})
	if c, ok := knownDiffsCheck(portDir, diffRes.Accepted, diffRes.Cases, opts); ok {
		add(c)
	}

	add(apiCheck(portDir, m, scopedNonTest))
	add(spawnsCheck(m, scopedNonTest))
	add(runtimeCheck(scopedNonTest))
	add(unsafeCheck(scopedNonTest))
	if m.Kind == "c-shared" || m.Kind == "wasm" {
		add(purePortCheck(portDir, m, scopedNonTest))
	}
	for _, c := range Checks(portDir, m, scopedNonTest) {
		add(c)
	}
	add(literalsCheck(portDir, m, scopedNonTest))
	add(testsCheck(portDir, scopedAll))
	add(recordingCheck(portDir, m))
	if c, ok := recordingSizeCheck(portDir, diffRes.Cases, opts); ok {
		add(c)
	}
	if c := heldOutCheck(portDir, m, opts); c.Name != "" {
		add(c)
	}
	if c, ok := droppedCheck(portDir, opts); ok {
		add(c)
	}
	add(coverageCheck(portDir))
	add(sizeCheck(m, scopedNonTest))
	// 通过的 gate 留下基线：下一次比它判“录制缩水”和“没点名就多出来的 known-diffs”。
	if Outcome(checks).Passed {
		known, err := KnownDiffs(portDir)
		if err != nil {
			return checks, GateContext{}, err
		}
		if err := saveGateBaseline(portDir, gateBaseline{
			RecordedCases:      diffRes.Cases,
			KnownDiffsAccepted: len(known),
		}); err != nil {
			return checks, GateContext{}, err
		}
	}
	return checks, gateContext(portDir, m, diffRes, opts), nil
}

// heldOutCheck 用新种子生成输入，原程序与端口各跑一遍；不是录制里的用例。
// 语言/单元不支持时跳过并说明，而不是假通过。
func heldOutCheck(portDir string, m model.Manifest, opts GateOptions) Check {
	n := opts.HeldOutCases
	if n <= 0 {
		return Check{}
	}
	if m.Lang != model.Ts {
		return Check{Name: "held-out", Passed: true, Detail: fmt.Sprintf(
			"skipped: held-out inputs are only tested for TypeScript/JavaScript ports, and this one is %s; the recorded cases are the only inputs checked", m.Lang)}
	}
	seed := int64(0)
	if opts.HeldOutSeed != nil {
		seed = int64(*opts.HeldOutSeed)
	}
	started := time.Now()
	res, err := Fuzz(portDir, FuzzOptions{Cases: n, Seed: seed, Keep: KeepNone})
	if err != nil {
		return Check{Name: "held-out", Passed: true, Detail: "skipped: " + err.Error()}
	}
	detail := fmt.Sprintf("%d fresh inputs, seed %d (%.1fs)", res.Cases, res.Seed, time.Since(started).Seconds())
	if res.Failed > 0 {
		return Check{Name: "held-out", Passed: false,
			Detail: fmt.Sprintf("%d of %d fresh inputs differ from the original (seed %d)", res.Failed, res.Cases, res.Seed),
			Fix:    fmt.Sprintf("run `golang-anything gate . --held-out-cases %d --held-out-seed %d` to replay it", n, res.Seed)}
	}
	if res.Cases == 0 {
		return Check{Name: "held-out", Passed: true, Detail: "nothing new to try: every generated input is already in the recording"}
	}
	return Check{Name: "held-out", Passed: true, Detail: detail}
}

// droppedCheck 要求驱动丢掉的用例数被 --accept-dropped 点名；没有丢用例时不出现在结果里。
func droppedCheck(portDir string, opts GateOptions) (Check, bool) {
	dropped := 0
	if rf, err := readRecordedFrom(portDir); err == nil {
		dropped = rf.Dropped
	}
	if dropped == 0 {
		return Check{}, false
	}
	accepted := 0
	if opts.AcceptDropped != nil {
		accepted = *opts.AcceptDropped
	}
	if accepted >= dropped {
		return Check{Name: "dropped", Passed: true, Detail: fmt.Sprintf(
			"驱动丢掉 %d 条用例，已由 --accept-dropped %d 接受", dropped, accepted)}, true
	}
	return Check{Name: "dropped", Passed: false, Detail: fmt.Sprintf(
		"驱动丢掉 %d 条用例，原程序在这些输入上没有可比较的结果", dropped),
		Fix: fmt.Sprintf("确认后运行 `golang-anything gate . --accept-dropped %d`", dropped)}, true
}

// gateContext 说清一次判定依赖了什么：匹配的用例数、比较时的放宽、以及调用者
// 点名接受过的东西。绿色的 gate 也必须把这些写出来。
func gateContext(portDir string, m model.Manifest, diffRes DiffResult, opts GateOptions) GateContext {
	var behavior *Count
	if diffRes.Cases > 0 {
		behavior = &Count{Matched: diffRes.Passed, Total: diffRes.Cases}
	}
	var tolerance *float64
	dropped := 0
	if rf, err := readRecordedFrom(portDir); err == nil {
		if m.FloatTolerance != nil {
			t := *m.FloatTolerance
			tolerance = &t
		} else if rf.FloatTolerance != 0 {
			t := rf.FloatTolerance
			tolerance = &t
		}
		dropped = rf.Dropped
	}
	known := 0
	if entries, err := KnownDiffs(portDir); err == nil {
		known = len(entries)
	}
	notes := []string{}
	if m.LegacyRecording {
		notes = append(notes, "legacy recording: the recording has no fingerprint, so edits and changes to the original are not detected")
	}
	if opts.AcceptKnownDiffs != nil && *opts.AcceptKnownDiffs > 0 {
		notes = append(notes, fmt.Sprintf("accepted %d known-diffs entries with --accept-known-diffs", *opts.AcceptKnownDiffs))
	}
	if opts.AcceptSmallerRecording {
		notes = append(notes, "accepted a smaller recording than the last passing gate")
	}
	if tolerance != nil {
		notes = append(notes, fmt.Sprintf("float tolerance %g", *tolerance))
	}
	if known > 0 {
		notes = append(notes, fmt.Sprintf("%d entries in %s", known, KnownDiffsFile))
	}
	if dropped > 0 {
		if opts.AcceptDropped != nil && *opts.AcceptDropped >= dropped {
			notes = append(notes, fmt.Sprintf("record could not record %d generated cases: accepted with --accept-dropped", dropped))
		} else {
			notes = append(notes, fmt.Sprintf("record dropped %d generated cases (not accepted)", dropped))
		}
	}
	return GateContext{
		Behavior: behavior,
		Comparison: Loosening{
			FloatTolerance: tolerance, IgnoreKeyOrder: m.IgnoreKeyOrder,
			KnownDiffs: known, Dropped: dropped,
		},
		Notes: notes,
	}
}

// coverageCheck 报告录制用例跑过原程序多少行；与 rust-anything 一样只报告，不因此失败。
func coverageCheck(portDir string) Check {
	line := CoverageLine(SavedCoverage(portDir))
	if line == "" {
		return Check{Name: "coverage", Passed: true, Detail: "录制没有测量覆盖（该语言尚不支持）"}
	}
	return Check{Name: "coverage", Passed: true, Detail: line}
}

func fmtCheck(dir string, files []string) Check {
	if len(files) == 0 {
		return Check{Name: "fmt", Passed: true, Detail: "没有 Go 文件"}
	}
	cmd := exec.Command("gofmt", append([]string{"-l"}, files...)...)
	cmd.Dir = dir
	output, err := proc.Run(cmd, 5*time.Minute)
	if err != nil {
		return Check{Name: "fmt", Passed: false, Detail: tail(output, 20), Fix: "对端口运行 gofmt -w"}
	}
	if strings.TrimSpace(output) != "" {
		return Check{Name: "fmt", Passed: false, Detail: "未格式化：" + strings.TrimSpace(output), Fix: "对端口运行 gofmt -w"}
	}
	return Check{Name: "fmt", Passed: true, Detail: "ok"}
}

func commandCheck(name, label, dir string, args ...string) Check {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	output, err := proc.Run(cmd, 10*time.Minute)
	if err != nil {
		return Check{Name: name, Passed: false, Detail: tail(output, 20), Fix: label}
	}
	return Check{Name: name, Passed: true, Detail: "ok"}
}

// abiCheck 构建 c-shared 库，并用 ctypes 加载：未知函数、非法 JSON 和
// 参数不足都必须返回错误 JSON 而不是崩溃；随后反复调用并释放。
func abiCheck(portDir string, m model.Manifest) Check {
	failABI := func(detail, fix string) Check {
		return Check{Name: "abi", Passed: false, Detail: detail, Fix: fix}
	}
	build, err := BuildShared(portDir)
	if err != nil {
		return failABI(err.Error(), "运行 go build -buildmode=c-shared ./cabi")
	}
	header, err := os.ReadFile(build.Header)
	if err != nil {
		return failABI(err.Error(), "重新构建 c-shared 库")
	}
	for _, symbol := range []string{"GoCall", "GoFree"} {
		if !strings.Contains(string(header), symbol) {
			return failABI("头文件缺少 "+symbol, "检查 cabi 的 //export 声明")
		}
	}
	fn, required := firstABIFunction(m)
	if fn == "" {
		return failABI("没有可调用的导出函数", "恢复导出函数")
	}
	if m.Lang == model.Csharp {
		return csharpABICheck(build, fn, required, failABI)
	}
	python, ok := proc.FindPython()
	if !ok {
		return failABI("没有可用的 Python 解释器（python3 或 python）", "安装 python3（或设置 GOLANG_ANYTHING_PYTHON）")
	}
	dir, err := os.MkdirTemp("", "golang-anything-abi-")
	if err != nil {
		return failABI(err.Error(), "")
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "probe.py")
	if err := os.WriteFile(script, []byte(abiProbe), 0o644); err != nil {
		return failABI(err.Error(), "")
	}
	cmd := exec.Command(python, script, build.Lib, fn, strconv.Itoa(required))
	output, err := proc.Run(cmd, 2*time.Minute)
	if err != nil {
		return failABI(strings.TrimSpace(output), "检查 C ABI、错误映射和 GoFree")
	}
	return Check{Name: "abi", Passed: true, Detail: "库加载、错误映射和释放通过（" + filepath.Base(build.Lib) + "）"}
}

// firstABIFunction 选择 ABI 探针调用的函数，并返回其必需参数个数。
func firstABIFunction(m model.Manifest) (string, int) {
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		required := len(fn.Params)
		for i := len(fn.Params) - 1; i >= 0; i-- {
			p := fn.Params[i]
			if p.HasDefault || p.Type.Kind == model.Optional {
				required = i
				continue
			}
			break
		}
		return fn.Name, required
	}
	// 类单元没有顶层函数；句柄协议本身也有一个无参入口，用它验证
	// GoCall/GoFree/错误映射，不需要伪造一个用户函数。
	for _, class := range m.Classes {
		if ok, _ := class.Bridgeable(); ok {
			return "__ga_stats", 0
		}
	}
	return "", 0
}

// wasmCheck 构建 GOOS=js GOARCH=wasm 产物。wazero 先在不依赖 Node 的情况下
// 解析、验证并编译模块，核对 gojs/syscall/js 导入、run/mem 导出和
// GoCall/GoFree ABI 符号；有 Node 时再运行运行时探针：未知函数、非法 JSON、
// 参数不足都必须返回错误 JSON，GoFree 可调用，反复调用不崩溃。没有 Node 的
// 机器只跳过运行时探针，结构 ABI 仍被验收。
func wasmCheck(portDir string, m model.Manifest) Check {
	failWasm := func(detail, fix string) Check {
		return Check{Name: "wasm", Passed: false, Detail: detail, Fix: fix}
	}
	build, err := BuildWasm(portDir)
	if err != nil {
		return failWasm(err.Error(), "运行 GOOS=js GOARCH=wasm go build ./wasm")
	}
	abi, err := VerifyWasmABI(build.Wasm)
	if err != nil {
		return failWasm("WASM 结构验证失败："+err.Error(), "重新运行 bridge --kind wasm 和 build --kind wasm")
	}
	fn, required := firstABIFunction(m)
	if fn == "" {
		return failWasm("没有可调用的导出函数", "恢复导出函数")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		if env := os.Getenv("GOLANG_ANYTHING_NODE"); env != "" {
			node = env
		} else {
			return Check{
				Name: "wasm", Passed: true,
				Detail: "WASM 结构验证通过（wazero）：" + WASMABIDetail(abi) + "；node 不可用，跳过运行时探针",
			}
		}
	}
	dir, err := os.MkdirTemp("", "golang-anything-wasm-")
	if err != nil {
		return failWasm(err.Error(), "")
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "probe.mjs")
	if err := os.WriteFile(script, []byte(wasmProbeSource), 0o644); err != nil {
		return failWasm(err.Error(), "")
	}
	cmd := exec.Command(node, script, build.Wasm, fn, strconv.Itoa(required))
	cmd.Env = append(os.Environ(), "NODE_NO_WARNINGS=1", "GOLANG_ANYTHING_WASM_EXEC="+build.Exec)
	output, err := proc.Run(cmd, 2*time.Minute)
	if err != nil {
		return failWasm(strings.TrimSpace(output), "检查 syscall/js 导出、JSON wire 和 GoFree")
	}
	if !strings.Contains(output, "abi ok") {
		return failWasm(strings.TrimSpace(output), "WASM 探针没有报告 abi ok")
	}
	return Check{
		Name: "wasm", Passed: true,
		Detail: "WASM 结构验证（wazero）与 Node 运行时探针通过（" + filepath.Base(build.Wasm) + "）：" + WASMABIDetail(abi),
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return strings.TrimSpace(lines[i])
		}
	}
	return ""
}

func scopedFiles(portDir string, m model.Manifest, all []string) ([]string, error) {
	if len(m.PortFiles) == 0 {
		return all, nil
	}
	allowed := map[string]bool{}
	for _, rel := range m.PortFiles {
		path := rel
		if !filepath.IsAbs(path) {
			path = filepath.Join(portDir, filepath.FromSlash(rel))
		}
		path, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		allowed[path] = true
	}
	var out []string
	for _, path := range all {
		abs, _ := filepath.Abs(path)
		if allowed[abs] {
			out = append(out, path)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("portFiles 没有匹配的 Go 文件")
	}
	return out, nil
}

func goFiles(dir string, includeTests bool) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != dir && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		if !includeTests && strings.HasSuffix(path, "_test.go") {
			return nil
		}
		out = append(out, path)
		return nil
	})
	sort.Strings(out)
	return out, err
}

func apiCheck(portDir string, m model.Manifest, files []string) Check {
	if len(files) == 0 {
		return Check{Name: "api", Passed: false, Detail: "portFiles 没有 Go 文件", Fix: "检查 golang-anything.json 的 portFiles"}
	}
	fset := token.NewFileSet()
	decls := map[string]*ast.FuncDecl{}
	types := map[string]bool{}
	methods := map[string]map[string]bool{}
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return Check{Name: "api", Passed: false, Detail: err.Error(), Fix: "修复端口的语法"}
		}
		for _, d := range file.Decls {
			switch item := d.(type) {
			case *ast.FuncDecl:
				if item.Recv == nil {
					decls[item.Name.Name] = item
					continue
				}
				if len(item.Recv.List) == 1 {
					recv := receiverTypeName(item.Recv.List[0].Type)
					if methods[recv] == nil {
						methods[recv] = map[string]bool{}
					}
					methods[recv][item.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range item.Specs {
					if ts, ok := spec.(*ast.TypeSpec); ok {
						types[ts.Name.Name] = true
					}
				}
			}
		}
	}
	var problems []string
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		d, ok := decls[fn.GoName]
		if !ok {
			problems = append(problems, "缺少 "+fn.GoName)
			continue
		}
		want, got := signature(fn), declSignature(fset, d)
		if want != got {
			problems = append(problems, fmt.Sprintf("%s: want %s, got %s", fn.GoName, want, got))
		}
	}
	for _, class := range m.Classes {
		if ok, _ := class.Bridgeable(); !ok {
			continue
		}
		if !types[class.GoName] {
			problems = append(problems, "缺少类 "+class.GoName)
			continue
		}
		if class.Kind == "enum" {
			continue
		}
		ctor := "New" + class.GoName
		if _, ok := decls[ctor]; !ok {
			problems = append(problems, "缺少构造函数 "+ctor)
		}
		for _, method := range class.Methods {
			if !methods[class.GoName][method.GoName] {
				problems = append(problems, "缺少方法 "+class.GoName+"."+method.GoName)
			}
		}
	}
	if len(problems) > 0 {
		return Check{Name: "api", Passed: false, Detail: strings.Join(problems, "; "), Fix: "恢复生成的签名"}
	}
	return Check{Name: "api", Passed: true, Detail: "每个导出函数/类都与原始 API 一致"}
}

// receiverTypeName 取 `*Wallet` 或 `Wallet` 接收者的类型名。
func receiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

func signature(fn model.Func) string {
	var params []string
	for _, p := range fn.Params {
		params = append(params, p.Type.GoType())
	}
	var results []string
	for _, r := range fn.Results {
		results = append(results, r.GoType())
	}
	if fn.Fallible {
		results = append(results, "error")
	}
	return "(" + strings.Join(params, ", ") + ") (" + strings.Join(results, ", ") + ")"
}

func declSignature(fset *token.FileSet, d *ast.FuncDecl) string {
	var params []string
	for _, f := range d.Type.Params.List {
		n := len(f.Names)
		if n == 0 {
			n = 1
		}
		for i := 0; i < n; i++ {
			params = append(params, exprString(fset, f.Type))
		}
	}
	var results []string
	if d.Type.Results != nil {
		for _, f := range d.Type.Results.List {
			n := len(f.Names)
			if n == 0 {
				n = 1
			}
			for i := 0; i < n; i++ {
				results = append(results, exprString(fset, f.Type))
			}
		}
	}
	return "(" + strings.Join(params, ", ") + ") (" + strings.Join(results, ", ") + ")"
}

func exprString(fset *token.FileSet, e ast.Expr) string {
	var b strings.Builder
	_ = printer.Fprint(&b, fset, e)
	return strings.ReplaceAll(b.String(), "interface{}", "any")
}

// spawnsCheck 报告端口是否启动其它程序：一个靠运行原程序来回答的端口不是端口。
// 原程序自己也启动进程时，端口文件里任一行标 `// SPAWNS: <原因>` 即可放行该文件。
// 原程序的判断先剥掉注释与字符串，避免一句注释解锁 shell out。
func spawnsCheck(m model.Manifest, files []string) Check {
	original := stripLiterals(originalSources(m))
	originalSpawns := false
	for _, token := range []string{"child_process", "execSync", "execFile", "subprocess",
		"os.system", "os.popen", "os.spawn", "os/exec", "exec.Command", "ProcessBuilder",
		"getRuntime().exec", "IO.popen", "Open3", "shell_exec", "proc_open", "Process.Start",
		"Start-Process", "popen("} {
		if strings.Contains(original, token) {
			originalSpawns = true
			break
		}
	}
	var found []string
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if originalSpawns && strings.Contains(string(text), "SPAWNS:") {
			continue
		}
		sites, parseErr := goSpawnSites(f)
		if parseErr != nil {
			return Check{Name: "spawns", Passed: false,
				Detail: "无法解析端口源码，需人工确认：" + parseErr.Error(),
				Fix:    "修好端口源码，或确认它没有启动其它程序"}
		}
		found = append(found, sites...)
	}
	if len(found) > 0 {
		return Check{Name: "spawns", Passed: false,
			Detail: "端口启动了其它程序：" + strings.Join(found, ", ") + "；只有原程序也启动进程时才能在文件里标 // SPAWNS:",
			Fix:    "不要从端口运行原程序"}
	}
	return Check{Name: "spawns", Passed: true, Detail: "the port starts no other program"}
}

// spawnPackages 是 Go 里「启动其它程序」的包 → 函数（平台登记位）。
// syscall 的 Syscall 系列还要求调用里出现 SYS_EXECVE/SYS_FORK/SYS_POSIX_SPAWN。
var spawnPackages = map[string]map[string]bool{
	"os/exec": {"Command": true, "CommandContext": true},
	"os":      {"StartProcess": true},
	"syscall": {"Exec": true, "ForkExec": true, "Syscall": true, "RawSyscall": true,
		"Syscall6": true, "RawSyscall6": true},
	"golang.org/x/sys/unix": {"Exec": true, "Execve": true, "ForkExec": true, "Syscall": true},
}

// goSpawnSites 用 Go AST 找端口里启动进程的调用，避免只靠 token 漏掉 syscall/unix 绕法。
func goSpawnSites(path string) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return nil, err
	}
	imports := map[string]string{}
	for _, imp := range file.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		alias := ""
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		if alias == "_" || alias == "." {
			continue
		}
		if alias == "" {
			alias = filepath.Base(p)
		}
		imports[alias] = p
	}
	src, _ := os.ReadFile(path)
	code := stripLiterals(string(src))
	// 常量间接：文件里出现过 SYS_EXEC* 就让 syscall.Syscall 系列一律可疑。
	execConst := strings.Contains(code, "SYS_EXEC") || strings.Contains(code, "SYS_FORK") ||
		strings.Contains(code, "SYS_POSIX_SPAWN")
	// 先记录作为调用目标的 SelectorExpr，其余 SelectorExpr 是函数值使用。
	callFun := map[token.Pos]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				callFun[sel.Pos()] = true
			}
		}
		return true
	})
	var sites []string
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		pkg, name := imports[id.Name], sel.Sel.Name
		if !spawnPackages[pkg][name] {
			return true
		}
		line := fset.Position(sel.Pos()).Line
		if !callFun[sel.Pos()] {
			// 函数值：exec.Command 被赋值/传参/返回，同样能启动进程。
			sites = append(sites, fmt.Sprintf("%s:%d (%s.%s 作为函数值：无法解析的间接引用，需人工确认)", rel(path), line, pkg, name))
			return true
		}
		if call, ok := parentCall(file, sel); ok && (pkg == "syscall" || pkg == "golang.org/x/sys/unix") {
			if name == "Syscall" || name == "RawSyscall" || name == "Syscall6" || name == "RawSyscall6" {
				var b strings.Builder
				_ = printer.Fprint(&b, token.NewFileSet(), call)
				text := b.String()
				literal := strings.Contains(text, "SYS_EXECVE") || strings.Contains(text, "SYS_FORK") ||
					strings.Contains(text, "SYS_POSIX_SPAWN")
				if !literal && !execConst {
					return true
				}
				if !literal {
					sites = append(sites, fmt.Sprintf("%s:%d (%s.%s 的间接常量：无法解析的间接引用，需人工确认)", rel(path), line, pkg, name))
					return true
				}
			}
		}
		sites = append(sites, fmt.Sprintf("%s:%d (%s.%s)", rel(path), line, pkg, name))
		return true
	})
	return sites, nil
}

// parentCall 返回把 sel 当作 Fun 的调用表达式（sel 已在 callFun 里）。
func parentCall(file *ast.File, sel *ast.SelectorExpr) (*ast.CallExpr, bool) {
	var found *ast.CallExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if s, ok := call.Fun.(*ast.SelectorExpr); ok && s.Pos() == sel.Pos() {
				found = call
				return false
			}
		}
		return true
	})
	return found, found != nil
}

// tokenSpawnSites 是解析失败时的兜底。
func tokenSpawnSites(path, text string) []string {
	tokens := []string{"os/exec", "exec.Command", "exec.CommandContext", "os.StartProcess",
		"syscall.Exec", "syscall.ForkExec", "syscall.Syscall", "syscall.RawSyscall",
		"syscall.Syscall6", "syscall.RawSyscall6", "SYS_EXECVE", "SYS_FORK",
		"unix.Exec", "unix.Execve", "unix.ForkExec"}
	var out []string
	for i, line := range strings.Split(text, "\n") {
		code := line
		if j := strings.Index(code, "//"); j >= 0 {
			code = code[:j]
		}
		for _, token := range tokens {
			if strings.Contains(code, token) {
				out = append(out, fmt.Sprintf("%s:%d (%s)", rel(path), i+1, token))
				break
			}
		}
	}
	return out
}

// stripLiterals 去掉源码里的注释与字符串，只留代码；用于判断原程序是否真的启动进程。
func stripLiterals(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '/' && i+1 < len(s) && s[i+1] == '/':
			for i < len(s) && s[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case s[i] == '/' && i+1 < len(s) && s[i+1] == '*':
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i++
			b.WriteByte(' ')
		case s[i] == '#':
			for i < len(s) && s[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case s[i] == '"' || s[i] == '\'' || s[i] == '`':
			q := s[i]
			i++
			for i < len(s) && s[i] != q {
				if s[i] == '\\' {
					i++
				}
				i++
			}
			b.WriteByte(' ')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func unsafeCheck(files []string) Check {
	hits := unsafeHits(files)
	if len(hits) > 0 {
		return Check{Name: "unsafe", Passed: false, Detail: strings.Join(hits, ", "), Fix: "端口内不要使用 unsafe"}
	}
	return Check{Name: "unsafe", Passed: true, Detail: "没有 unsafe、cgo 或 linkname"}
}

// unsafeHits 找出端口文件里的 unsafe、cgo 或 linkname。c-shared 回桥的
// cgo 位于独立的 cabi 子包，不在 portFiles 里，因此不会被这里命中。
func unsafeHits(files []string) []string {
	var hits []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(b), "\n") {
			code := stripLineComment(line)
			if strings.Contains(code, `"unsafe"`) || strings.Contains(code, `import "C"`) ||
				strings.Contains(line, "//go:linkname") || strings.Contains(line, "//go:noescape") {
				hits = append(hits, fmt.Sprintf("%s:%d", rel(f), i+1))
			}
		}
	}
	return hits
}

// purePortCheck 是 SUB8 的独立证据：c-shared/WASM 允许回桥子包里的
// cgo/syscall/js，但纯 Go 端口文件仍必须没有 cgo/unsafe，且回桥的导出符号
// 确实存在。
func purePortCheck(portDir string, m model.Manifest, files []string) Check {
	if hits := unsafeHits(files); len(hits) > 0 {
		return Check{
			Name:   "pure",
			Passed: false,
			Detail: "端口文件被回桥污染：" + strings.Join(hits, ", "),
			Fix:    "把 cgo/unsafe 留在回桥子包，port.go 保持纯 Go",
		}
	}
	portFiles := make([]string, 0, len(files))
	for _, f := range files {
		portFiles = append(portFiles, rel(f))
	}
	sort.Strings(portFiles)
	switch m.Kind {
	case "c-shared":
		bridge := filepath.Join(portDir, BridgeDir, "cabi.go")
		b, err := os.ReadFile(bridge)
		if err != nil {
			return Check{Name: "pure", Passed: false, Detail: "缺少 c-shared 回桥 " + BridgeDir + "/cabi.go", Fix: "重新运行 bridge --kind c-shared"}
		}
		source := string(b)
		for _, symbol := range []string{`import "C"`, "//export GoCall", "//export GoFree"} {
			if !strings.Contains(source, symbol) {
				return Check{Name: "pure", Passed: false, Detail: BridgeDir + "/cabi.go 缺少 " + symbol, Fix: "恢复生成的 C ABI 回桥"}
			}
		}
		return Check{
			Name:   "pure",
			Passed: true,
			Detail: "端口文件（" + strings.Join(portFiles, ", ") + "）无 cgo/unsafe；cabi/ 的 cgo 回桥由 abi 检查单独验收",
		}
	case "wasm":
		bridge := filepath.Join(portDir, WasmDir, "main.go")
		b, err := os.ReadFile(bridge)
		if err != nil {
			return Check{Name: "pure", Passed: false, Detail: "缺少 WASM 回桥 " + WasmDir + "/main.go", Fix: "重新运行 bridge --kind wasm"}
		}
		source := string(b)
		for _, symbol := range []string{"//go:build js && wasm", `"syscall/js"`, `js.Global().Set(`, `"GoCall"`, `"GoFree"`} {
			if !strings.Contains(source, symbol) {
				return Check{Name: "pure", Passed: false, Detail: WasmDir + "/main.go 缺少 " + symbol, Fix: "恢复生成的 WASM 回桥"}
			}
		}
		return Check{
			Name:   "pure",
			Passed: true,
			Detail: "端口文件（" + strings.Join(portFiles, ", ") + "）无 cgo/unsafe；wasm/ 的 syscall/js 回桥由 wasm 检查单独验收",
		}
	}
	return Check{Name: "pure", Passed: true, Detail: "纯 Go 端口"}
}

func literalsCheck(portDir string, m model.Manifest, files []string) Check {
	src := originalSources(m)
	recs, err := readRecorded(filepath.Join(portDir, "cases.jsonl"))
	if err != nil {
		return Check{Name: "literals", Passed: true, Detail: "尚未录制"}
	}
	recordedStrings, recordedNumbers := recordedLiterals(recs)
	hits := map[string]bool{}
	markedHits := map[string]bool{}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		raw := string(text)
		for _, forbidden := range []string{"cases.jsonl", "recorded-from.json", "known-diffs.jsonl", "golang-anything.json"} {
			if strings.Contains(raw, forbidden) {
				return Check{Name: "literals", Passed: false, Detail: rel(f) + " mentions " + forbidden, Fix: "do not read the recording from the port"}
			}
		}
		literals, markers, err := scanGoLiterals(f)
		if err != nil {
			continue
		}
		for _, lit := range literals {
			recorded := false
			switch lit.kind {
			case "string":
				if len([]rune(lit.value)) < 8 || strings.Contains(src, lit.value) {
					continue
				}
				recorded = recordedStrings[lit.value]
			case "number":
				if significantDigits(lit.value) < 5 || trivialNumber(lit.value) || strings.Contains(src, lit.value) {
					continue
				}
				recorded = recordedNumbers[lit.value]
			}
			if !recorded {
				continue
			}
			if markers[lit.line] {
				markedHits[lit.value] = true
			} else {
				hits[lit.value] = true
			}
		}
	}
	// rust 的门禁最多允许两个录制字面量；标了 // recorded-literal: 的也算，
	// 只是详情里写明是标记过的（否则一张硬编码表只要每行加注释就能过）。
	total := len(hits) + len(markedHits)
	if total >= 3 {
		var values []string
		for v := range hits {
			values = append(values, strconv.Quote(v))
		}
		for v := range markedHits {
			values = append(values, strconv.Quote(v)+"(marked)")
		}
		sort.Strings(values)
		return Check{
			Name:   "literals",
			Passed: false,
			Detail: fmt.Sprintf("端口中出现 %d 个录制值：%s", total, strings.Join(values, ", ")),
			Fix:    "计算它们；// recorded-literal: 最多允许两个",
		}
	}
	if total > 0 {
		return Check{Name: "literals", Passed: true, Detail: fmt.Sprintf("点名了 %d 个录制字面量", total)}
	}
	return Check{Name: "literals", Passed: true, Detail: "没有硬编码录制值"}
}

type literal struct {
	value string
	line  int
	kind  string
}

// originalSources 是单元源码加上仓库根目录下同语言的所有源文件。端口
// 重新写出原始程序自己定义的常量（例如另一个 mapper 文件里的状态名）
// 是复现，不是硬编码录制值，所以它们也必须算作“原始程序含有”。
func originalSources(m model.Manifest) string {
	root := m.Root
	skip := map[string]bool{
		".git": true, "node_modules": true, "target": true, "build": true, "out": true,
		"coverage": true, ".gradle": true, "vendor": true, ".venv": true, "venv": true,
		"__pycache__": true, ".idea": true, WorkDir: true,
	}
	var b strings.Builder
	_ = walkpkg.Walk(root, func(name string) bool { return skip[name] },
		func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if b.Len() > 32<<20 || !sourceExt(m.Lang, strings.ToLower(filepath.Ext(path))) {
				return nil
			}
			text, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			b.Write(text)
			b.WriteByte('\n')
			return nil
		})
	return b.String()
}

func scanGoLiterals(path string) ([]literal, map[int]bool, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	fset := token.NewFileSet()
	file := fset.AddFile(path, -1, len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, scanner.ScanComments)
	var out []literal
	markers := map[int]bool{}
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		line := fset.Position(pos).Line
		switch tok {
		case token.STRING:
			v := lit
			if u, err := strconv.Unquote(lit); err == nil {
				v = u
			}
			out = append(out, literal{value: v, line: line, kind: "string"})
		case token.INT, token.FLOAT:
			out = append(out, literal{value: lit, line: line, kind: "number"})
		case token.COMMENT:
			if strings.Contains(lit, "recorded-literal:") {
				markers[line] = true
			}
		}
	}
	return out, markers, nil
}

func recordedLiterals(recs []cases.Recorded) (map[string]bool, map[string]bool) {
	strs := map[string]bool{}
	nums := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if len([]rune(x)) >= 8 {
				strs[x] = true
			}
		case []byte:
			if len(x) >= 8 {
				strs[string(x)] = true
			}
		case int64:
			nums[strconv.FormatInt(x, 10)] = true
		case uint64:
			nums[strconv.FormatUint(x, 10)] = true
		case float64:
			nums[strconv.FormatFloat(x, 'g', -1, 64)] = true
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			for _, y := range x {
				walk(y)
			}
		}
	}
	for _, r := range recs {
		args := make([]any, len(r.Args))
		for i, a := range r.Args {
			args[i] = cases.Normalize(a)
		}
		walk(args)
		if r.HasOK() {
			walk(r.Result())
		}
	}
	return strs, nums
}

func significantDigits(s string) int {
	s = strings.TrimLeft(s, "+-")
	s = strings.TrimPrefix(s, "0.")
	s = strings.TrimLeft(s, "0")
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimRight(s, "0")
	return len(strings.ReplaceAll(s, ".", ""))
}

func trivialNumber(s string) bool {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return true
	}
	if f == 0 || f == 1 || f == -1 {
		return true
	}
	for _, limit := range []float64{
		math.MaxInt8, math.MinInt8, math.MaxInt16, math.MinInt16,
		math.MaxInt32, math.MinInt32, math.MaxInt64, math.MinInt64,
		math.MaxFloat32, math.MaxFloat64, math.SmallestNonzeroFloat64,
	} {
		if f == limit {
			return true
		}
	}
	n := math.Abs(f)
	if n == math.Trunc(n) {
		t := n
		for t > 1 && math.Mod(t, 10) == 0 {
			t /= 10
		}
		if t == 1 {
			return true
		}
		for t > 1 && math.Mod(t, 2) == 0 {
			t /= 2
		}
		if t == 1 {
			return true
		}
	}
	return false
}

type testState struct {
	Tests      int `json:"tests"`
	Assertions int `json:"assertions"`
	Ignored    int `json:"ignored"`
}

var testFuncRe = regexp.MustCompile(`(?m)^func\s+Test\w*\s*\(`)

func testsCheck(portDir string, files []string) Check {
	var state testState
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		text := string(b)
		state.Tests += len(testFuncRe.FindAllStringIndex(text, -1))
		for _, token := range []string{".Error(", ".Errorf(", ".Fatal(", ".Fatalf(", ".Fail(", ".FailNow("} {
			state.Assertions += strings.Count(text, token)
		}
		for _, token := range []string{".Skip(", ".Skipf(", ".SkipNow("} {
			state.Ignored += strings.Count(text, token)
		}
	}
	statePath := filepath.Join(portDir, WorkDir, "tests.json")
	var prev testState
	if b, err := os.ReadFile(statePath); err == nil {
		_ = json.Unmarshal(b, &prev)
	}
	if state.Tests < prev.Tests || state.Assertions < prev.Assertions {
		return Check{
			Name:   "tests",
			Passed: false,
			Detail: fmt.Sprintf("此前 %d 个测试/%d 个断言/%d 个忽略，现在 %d/%d/%d", prev.Tests, prev.Assertions, prev.Ignored, state.Tests, state.Assertions, state.Ignored),
			Fix:    "恢复删除的测试；如果是有意修改，删除 .golang-anything/tests.json",
		}
	}
	_ = os.MkdirAll(filepath.Dir(statePath), 0o755)
	if b, err := json.MarshalIndent(state, "", "  "); err == nil {
		_ = os.WriteFile(statePath, append(b, '\n'), 0o644)
	}
	return Check{Name: "tests", Passed: true, Detail: fmt.Sprintf("%d 个测试，%d 个断言", state.Tests, state.Assertions)}
}

func recordingCheck(portDir string, m model.Manifest) Check {
	rf, err := readRecordedFrom(portDir)
	if err != nil {
		if m.LegacyRecording {
			return Check{Name: "recording", Passed: true, Detail: "legacy recording：没有 recorded-from.json，按现状使用（原程序变化无法发现）"}
		}
		return Check{Name: "recording", Passed: false, Detail: "没有 recorded-from.json", Fix: "运行 record"}
	}
	if rf.CasesHash == "" || rf.Cases == 0 {
		if m.LegacyRecording {
			return Check{Name: "recording", Passed: true, Detail: "legacy recording：录制没有指纹或用例哈希，按现状使用"}
		}
		return Check{Name: "recording", Passed: false, Detail: "recorded-from.json 没有指纹或用例哈希，无法确认录制未被编辑", Fix: "运行 record；只有旧版 rust-anything 做的录制才能标 legacy_recording"}
	}
	casesPath := filepath.Join(portDir, "cases.jsonl")
	hash, count, err := CasesHash(casesPath, rf.Cases)
	if err != nil {
		return Check{Name: "recording", Passed: false, Detail: err.Error(), Fix: "运行 record"}
	}
	if count < rf.Cases {
		return Check{Name: "recording", Passed: false, Detail: fmt.Sprintf("cases.jsonl 有 %d 行，录制了 %d 行", count, rf.Cases), Fix: "恢复删除的用例；重新运行 record"}
	}
	if hash != rf.CasesHash {
		return Check{Name: "recording", Passed: false, Detail: "录制用例被编辑或删除", Fix: "重新运行 record；不要编辑 cases.jsonl"}
	}
	// 比较设置也是录制的一部分：record 之后把容差放宽（或改成忽略键顺序），
	// 相当于换了一套判定标准，gate 不能当作没发生。旧录制没有 loosened 快照，
	// 不能凭空判它被改过（rust 的 recorded-from.json 同样用 "loosened" 区分）。
	if rf.Loosened != nil {
		nowTol := 0.0
		if m.FloatTolerance != nil {
			nowTol = *m.FloatTolerance
		}
		rfTol := 0.0
		if rf.Loosened.FloatTolerance != nil {
			rfTol = *rf.Loosened.FloatTolerance
		}
		if nowTol != rfTol {
			return Check{Name: "recording", Passed: false,
				Detail: fmt.Sprintf("比较设置在 record 之后被改动：浮点容差 %s -> %s；用要用的设置重新运行 record，让录制和判定一致", toleranceName(rfTol), toleranceName(nowTol)),
				Fix:    "重新运行 record（带上 --float-tolerance），不要改 manifest"}
		}
		if rf.Loosened.IgnoreKeyOrder != m.IgnoreKeyOrder {
			return Check{Name: "recording", Passed: false,
				Detail: fmt.Sprintf("比较设置在 record 之后被改动：忽略键顺序 %t -> %t；用要用的设置重新运行 record", rf.Loosened.IgnoreKeyOrder, m.IgnoreKeyOrder),
				Fix:    "重新运行 record（带上 --ignore-key-order），不要改 manifest"}
		}
	}
	if msg := Stale(portDir, m); msg != "" {
		return Check{Name: "recording", Passed: false, Detail: msg, Fix: "重新运行 record，然后运行 diff"}
	}
	return Check{Name: "recording", Passed: true, Detail: fmt.Sprintf("%d 条用例，录制于 %s", rf.Cases, rf.RecordedAt)}
}

func sizeCheck(m model.Manifest, files []string) Check {
	portLines := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		portLines += strings.Count(string(b), "\n") + 1
	}
	sourceLines := m.SourceLines
	if sourceLines == 0 {
		if b, err := os.ReadFile(filepath.Join(m.Root, filepath.FromSlash(m.Unit))); err == nil {
			sourceLines = strings.Count(string(b), "\n") + 1
		}
	}
	limit := 3*sourceLines + 50
	if portLines > limit {
		return Check{Name: "size", Passed: false, Detail: fmt.Sprintf("%d 行，上限 %d（3×%d + 50）", portLines, limit, sourceLines), Fix: "端口体积超过原始程序；减少移植量"}
	}
	return Check{Name: "size", Passed: true, Detail: fmt.Sprintf("%d 行（原始 %d 行）", portLines, sourceLines)}
}

func readRecorded(path string) ([]cases.Recorded, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return cases.ReadRecorded(f)
}

func rel(path string) string {
	if wd, err := os.Getwd(); err == nil {
		if r, err := filepath.Rel(wd, path); err == nil {
			return filepath.ToSlash(r)
		}
	}
	return filepath.ToSlash(path)
}

func stripLineComment(line string) string {
	var quote byte
	esc := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '`', '\'':
			quote = c
		case '/':
			if i+1 < len(line) && line[i+1] == '/' {
				return line[:i]
			}
		}
	}
	return line
}

// toleranceName 把 0 写成 none，其余按最短形式输出（与 rust 的 detail 同义）。
func toleranceName(v float64) string {
	if v == 0 {
		return "none"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
