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

func cmdAnalyze(args []string) int {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	langFlag := fs.String("lang", "", "源语言")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		return fail("用法：golang-anything analyze <repo> [--lang typescript|python|ruby|java|c|kotlin|php|csharp|powershell] [--json]")
	}
	lang, err := parseLang(*langFlag)
	if err != nil {
		return fail("%v", err)
	}
	report, err := analyze.Analyze(fs.Arg(0), lang)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(report)
	}
	fmt.Printf("%d 个单元，根目录 %s\n\n", len(report.Units), report.Root)
	fmt.Printf("%-48s %-7s %6s %5s %5s\n", "单元", "语言", "行数", "就绪", "优先")
	for _, u := range report.Units {
		fmt.Printf("%-48s %-7s %6d %5d %5d\n", u.Path, u.Lang, u.Lines, u.Readiness, u.Priority)
	}
	if len(report.StartHere) > 0 {
		fmt.Println("\nStart here:")
		for _, p := range report.StartHere {
			fmt.Println("  " + p)
		}
	}
	fmt.Println("\nRisks and kept functions:")
	for _, u := range report.Units {
		if len(u.Risks) == 0 && len(u.Kept) == 0 {
			continue
		}
		fmt.Printf("\n%s\n", u.Path)
		for _, r := range u.Risks {
			fmt.Printf("  %-8s %s ×%d（第 %d 行）\n", r.Severity, r.Title, r.Count, r.Line)
		}
		for _, k := range u.Kept {
			fmt.Printf("  保留     %s：%s\n", k.Name, k.Reason)
		}
	}
	return 0
}

func cmdBridge(args []string) int {
	fs := flag.NewFlagSet("bridge", flag.ContinueOnError)
	langFlag := fs.String("lang", "", "源语言")
	outFlag := fs.String("out", "", "输出目录")
	pkgFlag := fs.String("package", "", "Go 包名")
	force := fs.Bool("force", false, "写入非空目录")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		return fail("用法：golang-anything bridge <repo> <unit> [--lang ...] [--out DIR] [--package NAME] [--force]")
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
		pkg = unit.Package
	}
	out := *outFlag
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
	if fs.NArg() != 1 {
		return fail("用法：golang-anything record <port-dir> [--runs 2] [--timeout 10m]")
	}
	res, err := gotarget.Record(fs.Arg(0), gotarget.RecordOptions{
		Runs: *runs, Timeout: *timeout, Python: *python, Java: *java, Javac: *javac,
		Node: *node, Ruby: *ruby, Clang: *clang, Php: *php, Pwsh: *pwsh, Kotlin: *kotlin, Dotnet: *dotnet,
	})
	if err != nil {
		return fail("%v", err)
	}
	fmt.Printf("已在 %s 录制 %d 条用例\n", filepath.Join(fs.Arg(0), "cases.jsonl"), res.Cases)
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
	tol := fs.Float64("float-tolerance", 0, "浮点结果的相对容差")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		return fail("用法：golang-anything diff <port-dir> [--float-tolerance 0]")
	}
	res, err := gotarget.Diff(fs.Arg(0), *tol)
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
	if fs.NArg() != 1 {
		return fail("用法：golang-anything gate <port-dir> [--json]")
	}
	checks, err := gotarget.Gate(fs.Arg(0))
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

func cmdMap(args []string) int {
	fs := flag.NewFlagSet("map", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		return fail("用法：golang-anything map <repo> [--json]")
	}
	ports, err := analyze.Ports(fs.Arg(0))
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(ports)
	}
	if len(ports) == 0 {
		fmt.Println("未找到端口")
		return 0
	}
	fmt.Printf("%-32s %-7s %-36s %5s %6s\n", "端口", "语言", "单元", "函数", "用例")
	for _, p := range ports {
		fmt.Printf("%-32s %-7s %-36s %5d %6d\n", p.Dir, p.Lang, p.Unit, p.Functions, p.Cases)
	}
	return 0
}

func cmdDoctor(args []string) int {
	if len(args) > 0 {
		return fail("用法：golang-anything doctor")
	}
	fmt.Printf("golang-anything %s\n", Version)
	fmt.Printf("go:     %s\n", runtime.Version())
	if path, err := exec.LookPath("python3"); err != nil {
		fmt.Println("python3：未找到；Python 的 record 会失败")
	} else if out, err := proc.Run(exec.Command(path, "--version"), 10*time.Second); err != nil {
		fmt.Printf("python3：位于 %s，但无法运行：%s\n", path, firstLine(out))
	} else {
		fmt.Printf("python3：%s\n", firstLine(out))
	}
	if java, javac, ok := proc.FindJava(); ok {
		fmt.Printf("java：    %s\n", java)
		fmt.Printf("javac：   %s\n", javac)
	} else {
		fmt.Println("java：    没有可运行的 java/javac（Java 的 record 会失败；请传 --java/--javac）")
	}
	return 0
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
