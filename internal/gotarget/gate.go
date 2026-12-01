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

// GateOutcome 是 `gate --json` 的顶层形状，对齐 rust-anything 的
// `{passed, checks}`。
type GateOutcome struct {
	Passed bool    `json:"passed"`
	Checks []Check `json:"checks"`
}

// Outcome 把检查列表包成顶层结果，并计算整体是否通过。
func Outcome(checks []Check) GateOutcome {
	if checks == nil {
		checks = []Check{}
	}
	outcome := GateOutcome{Passed: true, Checks: checks}
	for _, c := range checks {
		if !c.Passed {
			outcome.Passed = false
			break
		}
	}
	return outcome
}

// Gate 是一个端口的完成定义：gofmt、vet、build、测试、干净回放、
// 每个函数都已移植、没有未解释的 unsafe 或 panic、没有硬编码录制值、没有丢失测试、
// 未编辑的录制和体积上限。
func Gate(portDir string) ([]Check, error) {
	// 检查以端口目录为工作目录运行子进程，相对路径会被再解析一次。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return nil, err
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return nil, err
	}
	var checks []Check
	add := func(c Check) {
		checks = append(checks, c)
	}

	allGo, err := goFiles(portDir, true)
	if err != nil {
		return nil, err
	}
	nonTest, err := goFiles(portDir, false)
	if err != nil {
		return nil, err
	}
	scopedNonTest, err := scopedFiles(portDir, m, nonTest)
	if err != nil {
		return nil, err
	}
	scopedAll, err := scopedFiles(portDir, m, allGo)
	if err != nil {
		return nil, err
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

	add(apiCheck(portDir, m, scopedNonTest))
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
	add(sizeCheck(m, scopedNonTest))
	return checks, nil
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
	python, ok := proc.FindPython()
	if !ok {
		return failABI("没有可用的 Python 解释器（python3 或 python）", "安装 python3（或设置 GOLANG_ANYTHING_PYTHON）")
	}
	fn, required := firstABIFunction(m)
	if fn == "" {
		return failABI("没有可调用的导出函数", "恢复导出函数")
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
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return Check{Name: "api", Passed: false, Detail: err.Error(), Fix: "修复端口的语法"}
		}
		for _, d := range file.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
				decls[fd.Name.Name] = fd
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
	if len(problems) > 0 {
		return Check{Name: "api", Passed: false, Detail: strings.Join(problems, "; "), Fix: "恢复生成的签名"}
	}
	return Check{Name: "api", Passed: true, Detail: "每个导出函数都与原始 API 一致"}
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
		for _, symbol := range []string{"//go:build js && wasm", `"syscall/js"`, `js.Global().Set("GoCall"`, `js.Global().Set("GoFree"`} {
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
			if markers[lit.line] {
				continue
			}
			switch lit.kind {
			case "string":
				if len([]rune(lit.value)) < 8 || strings.Contains(src, lit.value) {
					continue
				}
				if recordedStrings[lit.value] {
					hits[lit.value] = true
				}
			case "number":
				if significantDigits(lit.value) < 5 || trivialNumber(lit.value) || strings.Contains(src, lit.value) {
					continue
				}
				if recordedNumbers[lit.value] {
					hits[lit.value] = true
				}
			}
		}
	}
	if len(hits) >= 3 {
		var values []string
		for v := range hits {
			values = append(values, strconv.Quote(v))
		}
		sort.Strings(values)
		return Check{
			Name:   "literals",
			Passed: false,
			Detail: fmt.Sprintf("端口中出现 %d 个录制值：%s", len(values), strings.Join(values, ", ")),
			Fix:    "计算它们，或标记 // recorded-literal: <原因>",
		}
	}
	if len(hits) > 0 {
		return Check{Name: "literals", Passed: true, Detail: fmt.Sprintf("点名了 %d 个录制字面量", len(hits))}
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
		return Check{Name: "recording", Passed: false, Detail: "没有 recorded-from.json", Fix: "运行 record"}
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
