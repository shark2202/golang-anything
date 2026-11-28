package gotarget

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/drivers"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// BenchRow 是一条函数的计时结果。
type BenchRow struct {
	Fn                string  `json:"fn"`
	OrigCalls         int64   `json:"origCalls"`
	OrigNs            int64   `json:"origNs"`
	GoCalls           int64   `json:"goCalls"`
	GoNs              int64   `json:"goNs"`
	OriginalNsPerCall float64 `json:"originalNsPerCall"`
	GoNsPerCall       float64 `json:"goNsPerCall"`
	Speedup           float64 `json:"speedup"`
}

// BenchResult 是一次 bench 的全部行。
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
	m, err := ReadManifest(portDir)
	if err != nil {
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
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		o, ook := orig[fn.Name]
		g, gok := gob[fn.Name]
		if !ook || !gok {
			continue
		}
		row := BenchRow{Fn: fn.Name, OrigCalls: o.Calls, OrigNs: o.Ns, GoCalls: g.Calls, GoNs: g.Ns}
		if o.Calls > 0 {
			row.OriginalNsPerCall = float64(o.Ns) / float64(o.Calls)
		}
		if g.Calls > 0 {
			row.GoNsPerCall = float64(g.Ns) / float64(g.Calls)
		}
		if row.OriginalNsPerCall > 0 && row.GoNsPerCall > 0 {
			row.Speedup = row.OriginalNsPerCall / row.GoNsPerCall
		}
		res.Rows = append(res.Rows, row)
	}
	return res, nil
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
		args = append(args, driver, "--bench", m.SourceRoot, m.Unit, casesPath, strconv.Itoa(minMs))
		cmd = exec.Command(node, args...)
		cmd.Env = append(os.Environ(), "CI=1", "NODE_NO_WARNINGS=1")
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
		"go.mod":     benchGoMod(m),
		"main.go":    benchMain(m),
		"runtime.go": diffRuntime,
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
