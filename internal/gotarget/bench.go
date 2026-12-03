package gotarget

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/drivers"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// BenchRow 是一条函数的计时结果。字段名与 rust-anything 的 BenchRow
// 对齐：cases、original_ns、rust_ns（Go 端口）和 speedup 都是每次调用的
// 数值；failing 表示该函数有录制用例不匹配（或端口缺少它），此时它的
// 时间不是端口工作的时间。
//
// origCalls/origTotalNs/goCalls/goTotalNs 是 Go 目标的扩展，保留总调用
// 次数和总耗时，便于核对进程内计时；rust-anything 不输出它们。
type BenchRow struct {
	Fn         string  `json:"fn"`
	Cases      int     `json:"cases"`
	OriginalNs float64 `json:"original_ns"`
	RustNs     float64 `json:"rust_ns"`
	Speedup    float64 `json:"speedup"`
	Failing    bool    `json:"failing,omitempty"`

	OrigCalls   int64 `json:"origCalls,omitempty"`
	OrigTotalNs int64 `json:"origTotalNs,omitempty"`
	GoCalls     int64 `json:"goCalls,omitempty"`
	GoTotalNs   int64 `json:"goTotalNs,omitempty"`
}

// BenchResult 是 bench 的内部汇总。`bench --json` 按 rust-anything 的形状
// 只输出 Rows 数组；schema 和 minMs 留在这里给报告等内部消费者。
type BenchResult struct {
	Schema string     `json:"schema"`
	MinMs  int        `json:"minMs"`
	Rows   []BenchRow `json:"rows"`
}

type benchLine struct {
	Fn    string `json:"fn"`
	Calls int64  `json:"calls"`
	Ns    int64  `json:"ns"`
}

// BenchOptions 是 bench 可用的运行时路径。
type BenchOptions struct {
	Timeout time.Duration
	Python  string
	Java    string
	Node    string
	Ruby    string
	Dotnet  string
	// ResolveFrom 与 NodeArgs 只用于 TypeScript/JavaScript 原程序：前者让
	// Node 从该目录的 node_modules 解析 npm 包，后者把额外参数传给 node。
	// 其他语言明确报错。
	ResolveFrom string
	NodeArgs    []string
}

// Bench 在原始运行时和 Go 端口进程内分别计时，并比较每条函数的 ns/call。
// 需要先运行 record（复用其驱动）。
func Bench(portDir string, minMs int, opts BenchOptions) (BenchResult, error) {
	var res BenchResult
	res.Schema = "golang-anything/bench@1"
	if minMs <= 0 {
		minMs = 200
	}
	res.MinMs = minMs
	// 驱动以 portDir/.golang-anything 为工作目录运行，相对路径会被再解析
	// 一次；先把端口目录变成绝对路径。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return res, err
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return res, err
	}
	if err := validateRecordLanguageOptions(m, RecordOptions{ResolveFrom: opts.ResolveFrom, NodeArgs: opts.NodeArgs}); err != nil {
		return res, err
	}
	casesPath, err := filepath.Abs(filepath.Join(portDir, "cases.jsonl"))
	if err != nil {
		return res, err
	}
	if _, err := os.Stat(casesPath); err != nil {
		return res, fmt.Errorf("%s 中没有 cases.jsonl；请先运行 record", portDir)
	}
	orig, err := benchOriginal(portDir, m, casesPath, minMs, opts)
	if err != nil {
		return res, err
	}
	gob, err := benchGo(portDir, m, casesPath, minMs)
	if err != nil {
		return res, err
	}
	caseCounts := caseCountsByFn(casesPath)
	res.Rows = []BenchRow{}
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		o, ook := orig[fn.Name]
		g, gok := gob[fn.Name]
		if !ook || !gok {
			continue
		}
		row := BenchRow{
			Fn: fn.Name, Cases: caseCounts[fn.Name],
			OrigCalls: o.Calls, OrigTotalNs: o.Ns, GoCalls: g.Calls, GoTotalNs: g.Ns,
		}
		if o.Calls > 0 {
			row.OriginalNs = float64(o.Ns) / float64(o.Calls)
		}
		if g.Calls > 0 {
			row.RustNs = float64(g.Ns) / float64(g.Calls)
		}
		if row.OriginalNs > 0 && row.RustNs > 0 {
			row.Speedup = row.OriginalNs / row.RustNs
		}
		res.Rows = append(res.Rows, row)
	}
	failing := failingFunctions(portDir, casesPath, m)
	for i := range res.Rows {
		res.Rows[i].Failing = failing[res.Rows[i].Fn]
	}
	return res, nil
}

// caseCountsByFn 统计录制文件里每个函数的用例数；它与计时调用次数不同，
// 对应 rust-anything BenchRow.cases。
func caseCountsByFn(casesPath string) map[string]int {
	counts := map[string]int{}
	f, err := os.Open(casesPath)
	if err != nil {
		return counts
	}
	defer f.Close()
	recs, err := cases.ReadRecorded(f)
	if err != nil {
		return counts
	}
	for _, rec := range recs {
		counts[rec.Fn]++
	}
	return counts
}

// failingFunctions 回放录制用例，标记有差异或缺失的函数。与 rust-anything
// 一样，这些函数不进整体加速比：它们的耗时是失败的成本，不是端口的工作。
func failingFunctions(portDir, casesPath string, m model.Manifest) map[string]bool {
	out := map[string]bool{}
	d, err := diffWithCases(portDir, casesPath, 0, false, m.ErrorMessages)
	if err != nil && !strings.Contains(d.Output, "条用例匹配") {
		return out
	}
	for _, mismatch := range d.Mismatches {
		out[mismatch.Fn] = true
	}
	for _, name := range d.Missing {
		out[name] = true
	}
	return out
}

func benchOriginal(portDir string, m model.Manifest, casesPath string, minMs int, opts BenchOptions) (map[string]benchLine, error) {
	work := filepath.Join(portDir, WorkDir)
	var cmd *exec.Cmd
	switch m.Lang {
	case model.Python:
		driver := filepath.Join(work, "record_driver.py")
		if err := os.WriteFile(driver, []byte(drivers.PythonRecord), 0o644); err != nil {
			return nil, err
		}
		bin := opts.Python
		if bin == "" {
			bin = pythonBin("")
		}
		cmd = exec.Command(bin, driver, "--bench", m.SourceRoot, m.Module, casesPath, strconv.Itoa(minMs))
		cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1", "CI=1")
	case model.Ts:
		driver := filepath.Join(work, "record_driver.mjs")
		if err := os.WriteFile(driver, []byte(drivers.TSRecord), 0o644); err != nil {
			return nil, err
		}
		node := opts.Node
		if node == "" {
			node = "node"
		}
		var args []string
		switch strings.ToLower(filepath.Ext(m.Unit)) {
		case ".ts", ".tsx", ".mts", ".cts":
			args = append(args, "--experimental-strip-types")
		}
		resolveFrom := ""
		if opts.ResolveFrom != "" {
			dir, register, err := langpkg.PrepareNodeResolve(work, opts.ResolveFrom)
			if err != nil {
				return nil, err
			}
			resolveFrom = dir
			args = append(args, "--import="+nodeFileURL(register))
		}
		args = append(args, opts.NodeArgs...)
		args = append(args, driver, "--bench", m.SourceRoot, m.Unit, casesPath, strconv.Itoa(minMs))
		cmd = exec.Command(node, args...)
		cmd.Env = append(os.Environ(), "CI=1", "NODE_NO_WARNINGS=1")
		if resolveFrom != "" {
			cmd.Env = append(cmd.Env, "GOLANG_ANYTHING_RESOLVE_FROM="+resolveFrom)
		}
	case model.Ruby:
		driver := filepath.Join(work, "record_driver.rb")
		if err := os.WriteFile(driver, []byte(drivers.RubyRecord), 0o644); err != nil {
			return nil, err
		}
		ruby := opts.Ruby
		if ruby == "" {
			ruby = "ruby"
		}
		cmd = exec.Command(ruby, driver, "--bench", m.SourceRoot, m.Unit, casesPath, strconv.Itoa(minMs), m.Module)
		cmd.Env = append(os.Environ(), "CI=1")
	case model.Csharp:
		dotnet, err := csharpDotnet(opts.Dotnet)
		if err != nil {
			return nil, err
		}
		dll, err := prepareCsharpDriver(m, work, dotnet, opts.Timeout)
		if err != nil {
			return nil, err
		}
		targets := filepath.Join(work, "csharp", "targets.json")
		if err := writeCsharpTargets(m, targets); err != nil {
			return nil, err
		}
		cmd = exec.Command(dotnet, dll, "--bench", targets, casesPath, strconv.Itoa(minMs))
		cmd.Env = csharpEnv()
	case model.Java:
		java, _, ok := proc.FindJava()
		if opts.Java != "" {
			java, ok = opts.Java, true
		}
		if !ok {
			return nil, fmt.Errorf("没有可运行的 JDK")
		}
		classes := filepath.Join(work, "java", "classes")
		if _, err := os.Stat(classes); err != nil {
			return nil, fmt.Errorf("缺少 %s；请先运行 record", classes)
		}
		cmd = exec.Command(java, "-Dfile.encoding=UTF-8", "-cp", classes, "RecordDriver", "--bench", m.Module, casesPath, strconv.Itoa(minMs))
		cmd.Env = append(os.Environ(), "CI=1")
	default:
		return nil, fmt.Errorf("bench 尚不支持 %s", m.Lang)
	}
	cmd.Dir = work
	output, err := proc.Run(cmd, opts.Timeout)
	if err != nil {
		return nil, fmt.Errorf("原始程序 bench 失败：%w\n%s", err, tail(output, 20))
	}
	return parseBench(output), nil
}

func benchGo(portDir string, m model.Manifest, casesPath string, minMs int) (map[string]benchLine, error) {
	work := filepath.Join(portDir, WorkDir, "bench")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	files := map[string]string{
		"go.mod":      benchGoMod(m),
		"main.go":     benchMain(m),
		"runtime.go":  diffRuntime,
		"protocol.go": protocolDiffSource,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0o644); err != nil {
			return nil, err
		}
	}
	cmd := exec.Command("go", "run", ".", casesPath, strconv.Itoa(minMs))
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	output, err := proc.Run(cmd, 10*time.Minute)
	if err != nil {
		return nil, fmt.Errorf("Go bench 失败：%w\n%s", err, tail(output, 30))
	}
	return parseBench(output), nil
}

// nodeFileURL 把绝对路径变成 Node --import 能使用的 file: URL。
func nodeFileURL(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func parseBench(output string) map[string]benchLine {
	out := map[string]benchLine{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var b benchLine
		if json.Unmarshal([]byte(line), &b) == nil && b.Fn != "" {
			out[b.Fn] = b
		}
	}
	return out
}

func benchGoMod(m model.Manifest) string {
	return fmt.Sprintf("module golang-anything.local/bench\n\ngo 1.22\n\nrequire %s v0.0.0\n\nreplace %s => ../..\n", m.GoModule, m.GoModule)
}

func benchMain(m model.Manifest) string {
	var b strings.Builder
	fmt.Fprintf(&b, `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	port %q
)

var sink any

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: bench <cases.jsonl> <min-ms>")
		os.Exit(2)
	}
	minMs, _ := strconv.Atoi(os.Args[2])
	minNs := int64(minMs) * 1000000
	if minNs <= 0 {
		minNs = 1
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer f.Close()
	groups := map[string][][]any{}
	var order []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var c caseRec
		dec := json.NewDecoder(strings.NewReader(line))
		dec.UseNumber()
		if dec.Decode(&c) != nil {
			continue
		}
		args := make([]any, len(c.Args))
		for i, a := range c.Args {
			args[i] = normalize(a)
		}
		if _, ok := groups[c.Fn]; !ok {
			order = append(order, c.Fn)
		}
		groups[c.Fn] = append(groups[c.Fn], args)
	}
	for _, fn := range order {
		calls := groups[fn]
		for _, args := range calls {
			res, _ := call(fn, args)
			if len(res) > 0 {
				sink = res[0]
			}
		}
		n := int64(0)
		start := time.Now()
		for n == 0 || time.Since(start).Nanoseconds() < minNs {
			for _, args := range calls {
				res, _ := call(fn, args)
				if len(res) > 0 {
					sink = res[0]
				}
				n++
			}
		}
		elapsed := time.Since(start).Nanoseconds()
		fmt.Printf("{\"fn\":%%q,\"calls\":%%d,\"ns\":%%d}\n", fn, n, elapsed)
	}
}

func call(fn string, args []any) (res []any, err error) {
	defer func() {
		if r := recover(); r != nil {
			res, err = nil, fmt.Errorf("bench call: %%v", r)
		}
	}()
	switch fn {
`, m.GoModule)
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
		fmt.Fprintf(&b, "\tcase %q:\n", fn.Name)
		fmt.Fprintf(&b, "\t\tif len(args) < %d || len(args) > %d {\n\t\t\treturn nil, fmt.Errorf(\"期望 %d..%d 个参数，实际 %%d\", len(args))\n\t\t}\n", required, len(fn.Params), required, len(fn.Params))
		fmt.Fprintf(&b, "\t\tfor len(args) < %d {\n\t\t\targs = append(args, nil)\n\t\t}\n", len(fn.Params))
		var callArgs []string
		for i, p := range fn.Params {
			callArgs = append(callArgs, fmt.Sprintf("as[%s](args[%d])", p.Type.GoType(), i))
		}
		argList := strings.Join(callArgs, ", ")
		switch {
		case len(fn.Results) == 0 && fn.Fallible:
			fmt.Fprintf(&b, "\t\te := port.%s(%s)\n\t\treturn nil, e\n", fn.GoName, argList)
		case len(fn.Results) == 0:
			fmt.Fprintf(&b, "\t\tport.%s(%s)\n\t\treturn nil, nil\n", fn.GoName, argList)
		default:
			var names []string
			for i := range fn.Results {
				names = append(names, fmt.Sprintf("r%d", i))
			}
			lhs := strings.Join(names, ", ")
			if fn.Fallible {
				fmt.Fprintf(&b, "\t\t%s, e := port.%s(%s)\n\t\tif e != nil {\n\t\t\treturn nil, e\n\t\t}\n", lhs, fn.GoName, argList)
			} else {
				fmt.Fprintf(&b, "\t\t%s := port.%s(%s)\n", lhs, fn.GoName, argList)
			}
			var enc []string
			for _, n := range names {
				enc = append(enc, "encode("+n+")")
			}
			fmt.Fprintf(&b, "\t\treturn []any{%s}, nil\n", strings.Join(enc, ", "))
		}
	}
	b.WriteString(`	}
	return nil, fmt.Errorf("未知函数 %q", fn)
}
`)
	out := strings.Replace(b.String(), "var sink any", fmt.Sprintf("var sink any\nvar conversionType = %q\nvar redact = false", conversionErrorType(m.Lang)), 1)
	return out
}
