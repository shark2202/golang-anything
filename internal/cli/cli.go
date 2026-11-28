// Package cli 是命令行：与 rust-anything 相同的闭环，目标语言换成 Go。
package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang-anything/internal/analyze"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/javaparse"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
	"golang-anything/internal/pyparse"
)

// Version 是本次构建的版本。
const Version = "0.1.0"

// Run 执行一个命令并返回进程退出码。
func Run(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}
	switch args[0] {
	case "analyze":
		return cmdAnalyze(args[1:])
	case "bridge":
		return cmdBridge(args[1:])
	case "record":
		return cmdRecord(args[1:])
	case "diff":
		return cmdDiff(args[1:])
	case "gate":
		return cmdGate(args[1:])
	case "bench":
		return cmdBench(args[1:])
	case "fuzz":
		return cmdFuzz(args[1:])
	case "map":
		return cmdMap(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "version", "--version", "-V":
		fmt.Printf("golang-anything %s（%s）\n", Version, runtime.Version())
		return 0
	case "help", "--help", "-h":
		usage()
		return 0
	}
	fmt.Fprintf(os.Stderr, "未知命令 %q\n\n", args[0])
	usage()
	return 2
}

func usage() {
	fmt.Fprint(os.Stderr, `golang-anything：把 Python 和 Java 翻译成 Go，并用录制行为证明端口一致。

用法：golang-anything <命令> [参数]

  analyze <repo> [--lang typescript|python|ruby|java|c|kotlin|php|csharp|powershell] [--json]
      列出单元、导出函数、风险和建议起点。

  bridge <repo> <unit> [--lang typescript|python|ruby|java|c|kotlin|php|csharp|powershell] [--out DIR] [--package NAME] [--force]
      写出带 port.go 桩和 golang-anything.json 的 Go 模块。

  record <port-dir> [--runs 2] [--timeout 10m] [--node PATH] [--ruby PATH] [--python PATH] [--java PATH] [--javac PATH] [--clang PATH] [--php PATH] [--pwsh PATH] [--kotlin PATH] [--dotnet PATH]
      在生成的用例上运行原始程序，保存 cases.jsonl。

  diff <port-dir> [--float-tolerance 0]
      用 Go 端口回放每一条录制用例。

  gate <port-dir> [--json]
      fmt、vet、build、test、回放、API、unsafe、panic、字面量、测试、录制、体积。

  bench <port-dir> [--min-ms 200] [--json]
      在原始运行时和 Go 端口进程内计时，报告每条函数的 ns/call 和加速比。

  fuzz <port-dir> [--cases 200] [--seed N] [--time SECS] [--keep] [--json]
      生成新种子输入，跑原始程序并用 Go 端口比较；--keep 追加失败用例。

  map <repo> [--json]
      列出仓库下的每个端口。

  doctor
      检查工具链。

闭环：analyze -> bridge -> record -> port.go -> diff -> gate。
`)
}

func fail(format string, args ...any) int {
	fmt.Fprintf(os.Stderr, "错误："+format+"\n", args...)
	return 1
}

func parseLang(s string) (model.Lang, error) {
	switch strings.ToLower(s) {
	case "":
		return "", nil
	case "python", "py":
		return model.Python, nil
	case "java":
		return model.Java, nil
	case "typescript", "ts", "javascript", "js":
		return model.Ts, nil
	case "c":
		return model.C, nil
	case "ruby", "rb":
		return model.Ruby, nil
	case "kotlin", "kt":
		return model.Kotlin, nil
	case "php":
		return model.Php, nil
	case "csharp", "cs", "c#":
		return model.Csharp, nil
	case "powershell", "pwsh", "ps1":
		return model.Powershell, nil
	}
	return "", fmt.Errorf("未知语言 %q；请使用 python、java、typescript、c、ruby、kotlin、php、csharp 或 powershell", s)
}

func reorder(args []string, boolFlags ...string) []string {
	isBool := map[string]bool{}
	for _, b := range boolFlags {
		isBool[b] = true
	}
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if strings.ContainsRune(name, '=') {
				continue
			}
			if !isBool[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(s string) error {
	*m = append(*m, s)
	return nil
}

func cmdAnalyze(args []string) int {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	langFlag := fs.String("lang", "", "源语言")
	asJSON := fs.Bool("json", false, "输出 JSON")
	var out string
	fs.StringVar(&out, "out", "", "写入文件")
	fs.StringVar(&out, "o", "", "写入文件（缩写）")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything analyze [repo] [--lang ...] [--json] [--out FILE]")
	}
	root := fs.Arg(0)
	if root == "" {
		root = "."
	}
	lang, err := parseLang(*langFlag)
	if err != nil {
		return fail("%v", err)
	}
	report, err := analyze.Analyze(root, lang)
	if err != nil {
		return fail("%v", err)
	}
	var text string
	if *asJSON {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return fail("%v", err)
		}
		text = string(b) + "\n"
	} else {
		text = renderAnalyzeMarkdown(report)
	}
	if out != "" {
		if err := os.WriteFile(out, []byte(text), 0o644); err != nil {
			return fail("%v", err)
		}
		return 0
	}
	fmt.Print(text)
	return 0
}

func cmdBridge(args []string) int {
	fs := flag.NewFlagSet("bridge", flag.ContinueOnError)
	langFlag := fs.String("lang", "", "源语言")
	var out string
	fs.StringVar(&out, "out", "", "输出目录")
	fs.StringVar(&out, "o", "", "输出目录（缩写）")
	pkgFlag := fs.String("package", "", "Go 包名")
	nameFlag := fs.String("name", "", "Go 包名（--package 的别名）")
	force := fs.Bool("force", false, "写入非空目录")
	var keep multiFlag
	fs.Var(&keep, "keep", "保留导出：name 或 name:reason，可重复")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		return fail("用法：golang-anything bridge <repo> <unit> [--lang ...] [--out DIR] [--name NAME] [--keep name[:reason]] [--force]")
	}
	root, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return fail("%v", err)
	}
	unitArg := fs.Arg(1)
	unitPath := unitArg
	if filepath.IsAbs(unitPath) {
		unitPath, err = filepath.Rel(root, unitPath)
		if err != nil {
			return fail("%v", err)
		}
	}
	if strings.HasPrefix(unitPath, "..") {
		return fail("%s is outside %s", unitArg, root)
	}
	unitPath = filepath.ToSlash(unitPath)
	src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(unitPath)))
	if err != nil {
		return fail("%v", err)
	}
	var lang model.Lang
	if *langFlag != "" {
		lang, err = parseLang(*langFlag)
		if err != nil {
			return fail("%v", err)
		}
	} else {
		lang, err = analyze.Detect(unitPath)
		if err != nil {
			return fail("%v", err)
		}
	}
	var unit model.Unit
	switch lang {
	case model.Python:
		unit = pyparse.Parse(unitPath, src)
	case model.Java:
		unit = javaparse.Parse(unitPath, src)
	default:
		u, err := langpkg.Parse(lang, unitPath, src)
		if err != nil {
			return fail("%v", err)
		}
		unit = u
	}
	if len(unit.Funcs) == 0 {
		return fail("%s 中没有导出的函数", unitPath)
	}
	for _, item := range keep {
		name, reason, _ := strings.Cut(item, ":")
		name = strings.TrimSpace(name)
		reason = strings.TrimSpace(reason)
		if reason == "" {
			reason = "kept by --keep"
		}
		found := false
		for i := range unit.Funcs {
			if unit.Funcs[i].Name == name {
				unit.Funcs[i].Kept = reason
				found = true
				break
			}
		}
		if !found {
			return fail("--keep：%s 不在 %s 的导出函数中", name, unitPath)
		}
	}
	bridgeable := 0
	for _, fn := range unit.Funcs {
		if ok, _ := fn.Bridgeable(); ok {
			bridgeable++
		}
	}
	if bridgeable == 0 {
		var reasons []string
		for _, fn := range unit.Funcs {
			if _, why := fn.Bridgeable(); why != "" {
				reasons = append(reasons, fn.Name+": "+why)
			}
		}
		return fail("nothing in %s can cross to Go (%s)", unitPath, strings.Join(reasons, "; "))
	}
	names := map[string]string{}
	for _, fn := range unit.Funcs {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		if prev, ok := names[fn.GoName]; ok {
			return fail("%s and %s both map to Go name %s; rename one in the source or split the unit", prev, fn.Name, fn.GoName)
		}
		names[fn.GoName] = fn.Name
	}
	pkg := *pkgFlag
	if pkg == "" {
		pkg = *nameFlag
	}
	if pkg == "" {
		pkg = unit.Package
	}
	if out == "" {
		out = filepath.Join(root, "go", pkg)
	}
	var sourceRoot string
	switch lang {
	case model.Python:
		sourceRoot = pyparse.SourceRoot(root, unitPath)
	case model.Java:
		sourceRoot = javaparse.SourceRoot(root, unitPath)
	default:
		sourceRoot = langpkg.SourceRoot(lang, root, unitPath)
	}
	m := model.Manifest{
		Lang:        lang,
		Root:        root,
		Unit:        unitPath,
		SourceRoot:  sourceRoot,
		Module:      unit.Module,
		Package:     pkg,
		GoModule:    "golang-anything.local/" + pkg,
		SourceLines: unit.Lines,
		Functions:   unit.Funcs,
	}
	keptSeen := map[string]bool{}
	for _, fn := range unit.Funcs {
		reason := fn.Kept
		if reason == "" {
			if ok, why := fn.Bridgeable(); !ok {
				reason = why
			}
		}
		if reason == "" || keptSeen[fn.Name+"\x00"+reason] {
			continue
		}
		keptSeen[fn.Name+"\x00"+reason] = true
		m.Kept = append(m.Kept, model.Kept{Name: fn.Name, Reason: reason, Line: fn.Line})
	}
	if err := gotarget.WritePort(m, out, *force); err != nil {
		return fail("%v", err)
	}
	fmt.Printf("已写入 %s\n\n", out)
	fmt.Printf("  包 %s（模块 %s）\n", m.Package, m.GoModule)
	var ported []string
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); ok {
			ported = append(ported, fn.Name)
		}
	}
	if len(ported) > 0 {
		fmt.Printf("  已移植：%s\n", strings.Join(ported, ", "))
	}
	for _, k := range m.Kept {
		fmt.Printf("  保留：  %s（%s）\n", k.Name, k.Reason)
	}
	fmt.Printf("\n下一步：\n  golang-anything record %s\n  # 实现 %s/port.go\n  golang-anything diff %s\n  golang-anything gate %s\n", out, out, out, out)
	return 0
}

func cmdRecord(args []string) int {
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	runs := fs.Int("runs", 2, "原始程序运行次数")
	count := fs.Int("count", 200, "每个函数生成的用例数")
	inputs := fs.String("inputs", "", "额外用例 JSONL")
	floatTolerance := fs.Float64("float-tolerance", 0, "浮点结果的相对容差，保存在 recorded-from.json")
	ignore := fs.Bool("ignore-key-order", false, "对象按 key 比较，顺序本就忽略（占位）")
	timeout := fs.Duration("timeout", 10*time.Minute, "每次驱动运行的超时")
	python := fs.String("python", "", "python3 可执行文件")
	java := fs.String("java", "", "java 可执行文件")
	javac := fs.String("javac", "", "javac 可执行文件")
	node := fs.String("node", "", "node 可执行文件")
	ruby := fs.String("ruby", "", "ruby 可执行文件")
	clang := fs.String("clang", "", "clang 可执行文件")
	php := fs.String("php", "", "php 可执行文件")
	pwsh := fs.String("pwsh", "", "pwsh 可执行文件")
	kotlin := fs.String("kotlin", "", "kotlin 可执行文件")
	dotnet := fs.String("dotnet", "", "dotnet 可执行文件")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	_ = *ignore
	if fs.NArg() > 1 {
		return fail("用法：golang-anything record [port-dir] [--count 200] [--inputs FILE] [--float-tolerance 0] [--runs 2] [--timeout 10m]")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	res, err := gotarget.Record(portDir, gotarget.RecordOptions{
		Runs: *runs, Count: *count, Inputs: *inputs, FloatTolerance: *floatTolerance,
		Timeout: *timeout, Python: *python, Java: *java, Javac: *javac,
		Node: *node, Ruby: *ruby, Clang: *clang, Php: *php, Pwsh: *pwsh, Kotlin: *kotlin, Dotnet: *dotnet,
	})
	if err != nil {
		return fail("%v", err)
	}
	fmt.Printf("已在 %s 录制 %d 条用例\n", filepath.Join(portDir, "cases.jsonl"), res.Cases)
	if res.Wildcards > 0 {
		fmt.Printf("%d 条用例两次运行不一致，匹配任意值：%s\n", res.Wildcards, strings.Join(unique(res.Unstable), ", "))
	}
	return 0
}

func unique(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func cmdDiff(args []string) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	tol := fs.Float64("float-tolerance", 0, "浮点结果的相对容差；0 使用 record 保存的值")
	redact := fs.Bool("redact", false, "只输出形状（类型、长度、哈希）")
	asJSON := fs.Bool("json", false, "输出 JSON")
	ignore := fs.Bool("ignore-key-order", false, "对象按 key 比较，顺序本就忽略（占位）")
	if err := fs.Parse(reorder(args, "json", "force", "redact", "ignore-key-order")); err != nil {
		return 2
	}
	_ = *ignore
	if fs.NArg() > 1 {
		return fail("用法：golang-anything diff [port-dir] [--float-tolerance 0] [--redact] [--json]")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	res, err := gotarget.Diff(portDir, *tol, *redact)
	if *asJSON {
		printJSON(struct {
			Schema        string `json:"schema"`
			Cases         int    `json:"cases"`
			Passed        int    `json:"passed"`
			Failed        int    `json:"failed"`
			Skipped       int    `json:"skipped"`
			SourceChanged bool   `json:"sourceChanged"`
			Output        string `json:"output"`
		}{"golang-anything/diff@1", res.Cases, res.Passed, res.Failed, res.Skipped, res.SourceChanged, res.Output})
		if err != nil {
			return 1
		}
		return 0
	}
	fmt.Print(res.Output)
	if res.SourceChanged {
		fmt.Fprintln(os.Stderr, "警告：原始程序在录制后发生变化；请重新运行 record")
	}
	if err != nil {
		return 1
	}
	return 0
}

func cmdGate(args []string) int {
	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything gate [port-dir] [--json]")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	checks, err := gotarget.Gate(portDir)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(checks)
	}
	failed := 0
	for _, c := range checks {
		status := "PASS"
		if !c.Passed {
			status = "FAIL"
			failed++
		}
		fmt.Printf("%s %-10s %s\n", status, c.Name, c.Detail)
		if !c.Passed && c.Fix != "" {
			fmt.Printf("     修复：%s\n", c.Fix)
		}
	}
	if failed > 0 {
		fmt.Printf("\n%d 项检查失败\n", failed)
		return 1
	}
	fmt.Println("\ngate 通过")
	return 0
}

func cmdFuzz(args []string) int {
	fs := flag.NewFlagSet("fuzz", flag.ContinueOnError)
	casesN := fs.Int("cases", 200, "每个函数每轮的新用例数")
	seed := fs.Int64("seed", 0, "第一轮种子；0 表示随机并打印")
	secs := fs.Float64("time", 0, "持续运行的秒数；0 表示只跑一轮")
	keep := fs.Bool("keep", false, "把失败用例追加到 cases.jsonl")
	asJSON := fs.Bool("json", false, "输出 JSON")
	python := fs.String("python", "", "python3 可执行文件")
	java := fs.String("java", "", "java 可执行文件")
	javac := fs.String("javac", "", "javac 可执行文件")
	node := fs.String("node", "", "node 可执行文件")
	ruby := fs.String("ruby", "", "ruby 可执行文件")
	if err := fs.Parse(reorder(args, "json", "keep", "force")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything fuzz [port-dir] [--cases 200] [--seed N] [--time SECS] [--keep] [--json]")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	res, err := gotarget.Fuzz(portDir, gotarget.FuzzOptions{
		Cases: *casesN, Seed: *seed, Time: time.Duration(*secs * float64(time.Second)), Keep: *keep,
		Record: gotarget.RecordOptions{
			Timeout: 10 * time.Minute, Python: *python, Java: *java, Javac: *javac, Node: *node, Ruby: *ruby,
		},
	})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(res)
	}
	for i, r := range res.Rounds {
		fmt.Printf("第 %d 轮（seed=%d）：%d/%d 匹配，%d 不同\n", i+1, r.Seed, r.Passed, r.Cases, r.Failed)
	}
	if res.Kept > 0 {
		fmt.Printf("已追加 %d 条失败用例到 cases.jsonl\n", res.Kept)
	}
	return 0
}

func cmdBench(args []string) int {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	minMs := fs.Int("min-ms", 200, "每条函数至少计时的毫秒数")
	asJSON := fs.Bool("json", false, "输出 JSON")
	python := fs.String("python", "", "python3 可执行文件")
	java := fs.String("java", "", "java 可执行文件")
	node := fs.String("node", "", "node 可执行文件")
	ruby := fs.String("ruby", "", "ruby 可执行文件")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything bench [port-dir] [--min-ms 200] [--json]")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	res, err := gotarget.Bench(portDir, *minMs, gotarget.BenchOptions{
		Timeout: 10 * time.Minute, Python: *python, Java: *java, Node: *node, Ruby: *ruby,
	})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(res)
	}
	if len(res.Rows) == 0 {
		fmt.Println("没有可计时的函数")
		return 0
	}
	fmt.Printf("%-24s %14s %12s %10s\n", "函数", "原实现 ns/call", "Go ns/call", "加速比")
	slow := false
	for _, row := range res.Rows {
		if row.Speedup > 0 && row.Speedup < 0.9 {
			slow = true
		}
		fmt.Printf("%-24s %14.1f %12.1f %9.2fx\n", row.Fn, row.OriginalNsPerCall, row.GoNsPerCall, row.Speedup)
	}
	if slow {
		fmt.Println("\n结论：至少一条函数比原实现慢；保留原实现，或考虑 batch。")
	} else {
		fmt.Println("\n结论：所有函数都不慢于原实现；可以上线。")
	}
	return 0
}

func cmdMap(args []string) int {
	fs := flag.NewFlagSet("map", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	write := fs.Bool("write", false, "写入 PORT_MAP.md")
	check := fs.Bool("check", false, "录制过期时退出 1")
	if err := fs.Parse(reorder(args, "json", "write", "check")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything map [repo] [--json] [--write] [--check]")
	}
	root := fs.Arg(0)
	if root == "" {
		root = "."
	}
	ports, err := analyze.Ports(root)
	if err != nil {
		return fail("%v", err)
	}
	stale := false
	if *check {
		for _, p := range ports {
			dir := filepath.Join(root, p.Dir)
			m, err := gotarget.ReadManifest(dir)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s：%v\n", p.Dir, err)
				stale = true
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, "recorded-from.json"))
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s：%v\n", p.Dir, err)
				stale = true
				continue
			}
			var rf model.RecordedFrom
			if err := json.Unmarshal(b, &rf); err != nil {
				fmt.Fprintf(os.Stderr, "%s：%v\n", p.Dir, err)
				stale = true
				continue
			}
			h, err := gotarget.SourceHash(m)
			if err != nil || h != rf.SourceHash {
				fmt.Printf("STALE %s\n", p.Dir)
				stale = true
			}
		}
	}
	if *write {
		path := filepath.Join(root, "PORT_MAP.md")
		if err := os.WriteFile(path, []byte(renderMapMarkdown(ports)), 0o644); err != nil {
			return fail("%v", err)
		}
		fmt.Printf("已写入 %s\n", path)
	}
	if *asJSON {
		printJSON(ports)
	} else if len(ports) == 0 {
		fmt.Println("未找到端口")
	} else {
		fmt.Printf("%-32s %-7s %-36s %5s %6s\n", "端口", "语言", "单元", "函数", "用例")
		for _, p := range ports {
			fmt.Printf("%-32s %-7s %-36s %5d %6d\n", p.Dir, p.Lang, p.Unit, p.Functions, p.Cases)
		}
	}
	if stale {
		return 1
	}
	return 0
}

type doctorTool struct {
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
	Detail  string `json:"detail,omitempty"`
	OK      bool   `json:"ok"`
}

func cmdDoctor(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		return fail("用法：golang-anything doctor [--json]")
	}
	tools := []doctorTool{{Name: "go", Version: runtime.Version(), OK: true}}
	if path, err := exec.LookPath("python3"); err != nil {
		tools = append(tools, doctorTool{Name: "python3", Detail: "未找到", OK: false})
	} else if out, err := proc.Run(exec.Command(path, "--version"), 10*time.Second); err != nil {
		tools = append(tools, doctorTool{Name: "python3", Path: path, Detail: firstLine(out), OK: false})
	} else {
		tools = append(tools, doctorTool{Name: "python3", Path: path, Version: firstLine(out), OK: true})
	}
	if java, javac, ok := proc.FindJava(); ok {
		tools = append(tools, doctorTool{Name: "java", Path: java, OK: true})
		tools = append(tools, doctorTool{Name: "javac", Path: javac, OK: true})
	} else {
		tools = append(tools, doctorTool{Name: "java", Detail: "没有可运行的 java/javac", OK: false})
	}
	if *asJSON {
		return printJSON(tools)
	}
	fmt.Printf("golang-anything %s\n", Version)
	for _, t := range tools {
		switch {
		case t.Name == "go":
			fmt.Printf("go:      %s\n", t.Version)
		case t.OK && t.Path != "":
			fmt.Printf("%-8s %s\n", t.Name+"：", t.Path)
		case t.OK:
			fmt.Printf("%-8s %s\n", t.Name+"：", t.Version)
		default:
			fmt.Printf("%-8s %s\n", t.Name+"：", t.Detail)
		}
	}
	return 0
}

func renderAnalyzeMarkdown(report analyze.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 迁移计划\n\n**根目录**：%s\n\n", report.Root)
	b.WriteString("## 单元\n\n| 单元 | 语言 | 行数 | 就绪 | 优先 |\n| --- | --- | ---: | ---: | ---: |\n")
	for _, u := range report.Units {
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d |\n", u.Path, u.Lang, u.Lines, u.Readiness, u.Priority)
	}
	if len(report.StartHere) > 0 {
		b.WriteString("\n## 建议起点\n\n")
		for _, p := range report.StartHere {
			fmt.Fprintf(&b, "- %s\n", p)
		}
	}
	b.WriteString("\n## 风险与保留函数\n")
	for _, u := range report.Units {
		if len(u.Risks) == 0 && len(u.Kept) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n### %s\n\n", u.Path)
		for _, r := range u.Risks {
			fmt.Fprintf(&b, "- %s **%s** ×%d（第 %d 行）\n", r.Severity, r.Title, r.Count, r.Line)
		}
		for _, k := range u.Kept {
			fmt.Fprintf(&b, "- 保留 `%s`：%s\n", k.Name, k.Reason)
		}
	}
	return b.String()
}

func renderMapMarkdown(ports []analyze.Port) string {
	var b strings.Builder
	b.WriteString("# 端口地图\n\n| 端口 | 语言 | 单元 | 函数 | 用例 |\n| --- | --- | --- | ---: | ---: |\n")
	for _, p := range ports {
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %d |\n", p.Dir, p.Lang, p.Unit, p.Functions, p.Cases)
	}
	return b.String()
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

func printJSON(v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fail("%v", err)
	}
	fmt.Println(string(b))
	return 0
}
