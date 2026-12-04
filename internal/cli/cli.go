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
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/analyze"
	apppkg "golang-anything/internal/app"
	"golang-anything/internal/audit"
	"golang-anything/internal/csparse"
	"golang-anything/internal/goflow"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/javaparse"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/mcp"
	"golang-anything/internal/model"
	"golang-anything/internal/obligations"
	"golang-anything/internal/proc"
	"golang-anything/internal/profile"
	"golang-anything/internal/pyparse"
	"golang-anything/internal/selftest"
	"golang-anything/internal/setup"
	"golang-anything/internal/spec"
	"golang-anything/internal/swiftparse"
	"golang-anything/internal/switchunit"
	"golang-anything/internal/version"
	"golang-anything/internal/wholeapp"
)

// Version 是本次构建的版本。
const Version = version.Version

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
	case "log":
		return cmdLog(args[1:])
	case "selftest":
		return cmdSelftest(args[1:])
	case "obligations":
		return cmdObligations(args[1:])
	case "new":
		return cmdNew(args[1:])
	case "spec":
		return cmdSpec(args[1:])
	case "build":
		return cmdBuild(args[1:])
	case "enable":
		return cmdEnable(args[1:])
	case "disable":
		return cmdDisable(args[1:])
	case "shadow":
		return cmdShadow(args[1:])
	case "package":
		return cmdPackage(args[1:])
	case "clean":
		return cmdClean(args[1:])
	case "report":
		return cmdReport(args[1:])
	case "rules":
		return cmdRules(args[1:])
	case "profile":
		return cmdProfile(args[1:])
	case "setup":
		return cmdSetup(args[1:])
	case "go":
		return cmdGo(args[1:])
	case "mcp":
		if err := mcp.Serve(Version, mcpCall); err != nil {
			return fail("%v", err)
		}
		return 0
	case "app":
		return cmdApp(args[1:])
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
	fmt.Fprint(os.Stderr, `golang-anything：把 TypeScript/JavaScript、Python、Java、Ruby 和 C# 翻译成 Go，并用录制行为证明端口一致。

用法：golang-anything <命令> [参数]

  analyze <repo> [--lang typescript|python|ruby|java|c|kotlin|php|csharp|swift|powershell] [--whole-app] [--json]
      列出单元、导出函数、风险和建议起点；遍历读取 .gitignore/.ignore；--whole-app 把整应用计划
      放进 JSON 的 whole_app 字段（与 rust-anything 相同）。

  bridge <repo> <unit> [--lang typescript|python|ruby|java|c|kotlin|php|csharp|swift|powershell] [--kind c-shared|wasm] [--out DIR] [--package NAME] [--force]
      写出带 port.go 桩和 golang-anything.json 的 Go 模块。--kind c-shared 额外生成
      cabi/（cgo C ABI 共享库，GoCall/GoFree + C 头文件）和 wrapper/（Python ctypes
      门面，保持原模块调用点 API），并构建 .so/.dylib/.dll。--kind wasm（仅
      TypeScript/JavaScript）生成 wasm/（GOOS=js GOARCH=wasm，syscall/js 暴露
      GoCall/GoFree）和 wrapper/wasm/（保持原模块路径的 JS 门面），并构建 .wasm。

  record <port-dir> [--runs 2] [--timeout 10m] [--count 200] [--inputs FILE] [--from-tests [-- TEST-COMMAND...]]
         [--ignore-key-order] [--module FILE] [--resolve-from DIR] [--node-arg ARG]
         [--pin-clock|--no-pin-clock] [--node PATH] [--ruby PATH] [--python PATH] [--java PATH] [--javac PATH] [--clang PATH] [--php PATH] [--pwsh PATH] [--kotlin PATH] [--dotnet PATH] [--swiftc PATH]
      在生成的用例上运行原始程序，保存 cases.jsonl；--from-tests 不带命令时静态解析 pytest 字面量调用，
      带 “-- <command>” 时执行测试并捕获真实调用；
      --ignore-key-order 把“对象按键比较”写入 manifest；--module/--resolve-from/--node-arg 只用于
      TypeScript/JavaScript 单元；--pin-clock 固定 Python 或 Node/JS/TS 单元的挂钟与随机种子。

  diff <port-dir> [--float-tolerance 0] [--redact] [--ignore-key-order] [--json]
      用 Go 端口回放每一条录制用例；对象始终按键比较，--ignore-key-order 为兼容而接受。

  gate <port-dir> [--json]
      fmt、vet、build、test、回放、API、unsafe、panic、字面量、测试、录制、体积；
      由 bridge --kind c-shared 生成的端口另有 ABI 加载、错误映射和释放检查；
      --kind wasm 端口有 WASM 加载/错误映射/GoFree 检查（需要 node）。

  bench <port-dir> [--min-ms 200] [--resolve-from DIR] [--node-arg ARG] [--json]
      在原始运行时和 Go 端口进程内计时，报告每条函数的 ns/call 和加速比。

  fuzz <port-dir> [--cases 200] [--seed N] [--time SECS] [--keep[=all]] [--generator CMD] [--resolve-from DIR] [--node-arg ARG] [--json]
      生成新种子输入，跑原始程序并用 Go 端口比较；--keep 追加失败用例，--keep=all 追加全部。
      --resolve-from/--node-arg 只用于 TypeScript/JavaScript 原程序。

  map <repo> [--crates DIR] [--json] [--write] [--check]
      列出仓库下的每个端口。

  doctor
      检查工具链。

  new <dir> [--name NAME] [--json]
      在空目录里搭一个新应用：go.mod/main.go、spec/SPEC.md、spec/RULES.md、
      spec/cases（hello 示例）与 .gitignore；spec check 可立即运行。

  spec approve [dir] [--case NAME]... [--json]
  spec check [dir] [--case NAME] [--json]
      用户批准 spec/cases 的用例；check 构建应用、回放用例，只有全部批准且通过、
      没有未决问题才算 done。

  selftest [--lang L]... [--only ID]... [--keep] [--strict] [--json]

  obligations [repo] [--lang L] [--check] [--write] [--json] [--evidence]
      建立义务账本：原程序的导出/命令/flag/路由/环境变量/错误路径，哪些有录制证据。
      --check 在还有无证据、未 waive/bind 的义务或未 attest 的家族时退出 1；
      --write 写 go/OBLIGATIONS.json，--evidence 打印证据（与 --write 一起写文件）。
  obligations waive <id|pattern>... --reason R [--repo DIR]
  obligations attest <family>... --reason R [--repo DIR]
  obligations bind <id|pattern>... --reason R [--repo DIR]
  obligations fallbacks <journal>... [--repo DIR] [--write] [--inputs FILE] [--json]
      自检：go/gofmt、JSON schema、MCP prompts、内置 fixture 的 bridge -> record
      -> diff（正确端口通过、错误端口被拒）。

  log [repo] [--json]
      按时间顺序列出审计账本 go/audit.jsonl：enable/disable/app wire/app lift/gate
      的每一次改动；字段与 rust-anything 的 rust/audit.jsonl 对应。

  build [dir] [--kind c-shared|wasm] [--json] [--profile host] [--abi A] [--api N] [--ndk DIR] [--jni-libs DIR]
      构建 Go 端口模块（go build ./...）。--kind c-shared 改用
      go build -buildmode=c-shared ./cabi，产出共享库和 C 头文件。
      --kind wasm 改用 GOOS=js GOARCH=wasm go build ./wasm，产出 .wasm 和
      wasm_exec.cjs。Go 目标没有 Android/JNI 绑定；Android 参数明确报错。

  enable <port-dir> [--json]
      把 Python 单元的原调用点切到 c-shared Go 回桥：在源文件写入标记块，
      重绑可桥接函数，调用方不改。GOLANG_ANYTHING_MODE=old 或
      GOLANG_ANYTHING_UNIT_<NAME>=original 保留原实现；重复运行只替换块。

  disable <port-dir> [--json]
      删除 enable 块并核对 SHA-256；源文件恢复到 enable 前的字节。

  shadow <port-dir> [--out FILE] [--force] [--json]
      生成单元级 shadow 模块：原实现回答，Go 只比较；差异只记录形状
      （类型/长度/键/路径），不记录值。GOLANG_ANYTHING_MODE=old|shadow|new。

  package <port-dir> --target DIR [--dry-run] [--json]
       把 c-shared 共享库和宿主 wrapper 安装到显式宿主项目：库放在项目根目录，
      wrapper 放回原单元路径，调用点不改。--kind wasm 端口安装 .wasm 和
      wasm_exec.cjs，并把 JS wrapper 放回原单元路径。安装前验证 ABI/WASM 加载，
      安装后用 cases.jsonl 回放；缺库、坏 ABI 或回放不一致非零退出。

  clean [repo] [--dry-run] [--json]
      删除 .golang-anything 临时目录。

  report [port-dir] [--no-diff] [--min-ms 200] [--resolve-from DIR] [--node-arg ARG] [--out FILE] [--json]
      生成端口报告 PORT_REPORT.md，并给原程序和 Go 端口计时。

  rules [repo] [--add RULE] [--json]
      维护 RULES.md 移植规则。

  profile <repo> [--timeout SECS] [--json] -- <command...>
      运行 workload 并提取 Python/Node/Java/Ruby 热点函数。

  setup [--agent claude|cursor|codex]... [--repo DIR] [--dry-run] [--remove] [--no-backup] [--json]
      --agent 可重复或逗号分隔；写入项目本地 MCP 配置，覆盖前默认保存 .golang-anything.bak 副本。

  go [--root DIR] [--function NAME] [--lang L] [--count N] [--json] -- <workload...>
      引导式热路径闭环：profile -> bridge -> record -> gate；port.go 由用户/agent 实现。

  mcp
      在 stdio 上运行最小 MCP 服务（analyze/diff/gate/report/map/doctor）。

  app record <repo> [--inputs FILE] [--normalize NAME] [--fresh PATH] [--timeout SECS]
             [--no-docs] [--pin-clock|--no-pin-clock]
             [--http] [--port N] [--arg ARG] [--ready "GET /path"] [--pace MS]
             [--float-tolerance T] [--float-file PATH=f32le|f64le]
             [--effects http,smtp] [--effect-env VAR=KIND] [--effect-response SPEC]
             [--db-reset CMD] [--db-dump CMD] -- <command...>
  app replay <repo> [--build COMMAND] [--case NAME] [--port N] [--redact] [--json]
  app drift <repo> [--build COMMAND] [--json]
  app front-door <repo> [--library] [--no-check] [--json]
  app shadow <repo> --build COMMAND [--listen PORT] [--requests N] [--keep] [--json]
  app lift <repo> [--json]
  app wire <repo> <unit> [--command CMD] [--route "GET /path"] [--skip-gate] [--no-check] [--json]
      整应用黑盒录制、回放、漂移检查、Go 前门、HTTP 影子代理、前门回退率检查和接线桩。
      --effects 记录出站 HTTP/SMTP；--db-reset/--db-dump 重置并比较数据库状态。

闭环：analyze -> bridge -> record -> port.go -> diff -> gate。
整应用：app record -> app front-door -> app replay/drift。
`)
}

func fail(format string, args ...any) int {
	fmt.Fprintf(os.Stderr, "错误："+format+"\n", args...)
	return 2
}

// rejectAndroidFlags 明确拒绝 Go 目标没有的 Android/JNI 参数。rust-anything
// 用它们生成 JNI 库或到设备上录制；Go 端口是直接 import 生成的 Go 代码，
// 没有对应物，所以接受参数后报错，而不是让 flag 包报“未定义”或静默忽略。
func rejectAndroidFlags(command, profile, device string, abis []string, api int, ndk, jniLibs string) error {
	var set []string
	if profile != "" && profile != "host" {
		set = append(set, "--profile "+profile)
	}
	if device != "" {
		set = append(set, "--device")
	}
	if len(abis) > 0 {
		set = append(set, "--abi")
	}
	if api != 0 {
		set = append(set, "--api")
	}
	if ndk != "" {
		set = append(set, "--ndk")
	}
	if jniLibs != "" {
		set = append(set, "--jni-libs")
	}
	if len(set) == 0 {
		return nil
	}
	return fmt.Errorf("%s：Go 目标是直接 import 生成的 Go 代码，不生成 Android/JNI 绑定；%s 不适用（Android 录制/构建请使用 rust-anything 或原语言工具）",
		command, strings.Join(set, "、"))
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
	case "swift", "sw":
		return model.Swift, nil
	case "powershell", "pwsh", "ps1":
		return model.Powershell, nil
	}
	return "", fmt.Errorf("未知语言 %q；请使用 python、java、typescript、c、ruby、kotlin、php、csharp、swift 或 powershell", s)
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

// optionalInt 区分“没有给值”和“给了 0”，供 --accept-known-diffs 这类点名接受的参数使用。
type optionalInt struct {
	value int
	set   bool
}

func (o *optionalInt) String() string {
	if !o.set {
		return ""
	}
	return strconv.Itoa(o.value)
}

func (o *optionalInt) Set(s string) error {
	value, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	o.value, o.set = value, true
	return nil
}

// optionalFloat 区分“没有给值”和“给了 0”。
type optionalFloat struct {
	value float64
	set   bool
}

func (o *optionalFloat) String() string {
	if !o.set {
		return ""
	}
	return strconv.FormatFloat(o.value, 'g', -1, 64)
}

func (o *optionalFloat) Set(s string) error {
	value, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	o.value, o.set = value, true
	return nil
}

// keepModeFlag 支持 --keep（=mismatches）与 --keep=all。
type keepModeFlag struct {
	mode gotarget.KeepMode
}

func (k *keepModeFlag) String() string   { return string(k.mode) }
func (k *keepModeFlag) IsBoolFlag() bool { return true }
func (k *keepModeFlag) Set(s string) error {
	switch s {
	case "", "true", "mismatches":
		k.mode = gotarget.KeepMismatches
	case "all":
		k.mode = gotarget.KeepAll
	default:
		return fmt.Errorf("--keep 只接受 mismatches 或 all（%q）", s)
	}
	return nil
}

func cmdAnalyze(args []string) int {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	langFlag := fs.String("lang", "", "源语言")
	asJSON := fs.Bool("json", false, "输出 JSON")
	whole := fs.Bool("whole-app", false, "生成整应用移植计划")
	var out string
	fs.StringVar(&out, "out", "", "写入文件")
	fs.StringVar(&out, "o", "", "写入文件（缩写）")
	if err := fs.Parse(reorder(args, "json", "force", "whole-app")); err != nil {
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
	if *whole {
		plan, err := wholeapp.Analyze(root, lang)
		if err != nil {
			return fail("%v", err)
		}
		var text string
		if *asJSON {
			b, err := json.MarshalIndent(plan, "", "  ")
			if err != nil {
				return fail("%v", err)
			}
			text = string(b) + "\n"
		} else {
			text = wholeapp.RenderMarkdown(plan)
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
	kindFlag := fs.String("kind", "", "回桥类型：c-shared（生成 C ABI 共享库与宿主 wrapper）")
	var out string
	fs.StringVar(&out, "out", "", "输出目录")
	fs.StringVar(&out, "o", "", "输出目录（缩写）")
	pkgFlag := fs.String("package", "", "Go 包名")
	nameFlag := fs.String("name", "", "Go 包名（--package 的别名）")
	force := fs.Bool("force", false, "写入非空目录")
	var keep multiFlag
	fs.Var(&keep, "keep", "保留导出：name 或 name:reason，可重复")
	var units multiFlag
	fs.Var(&units, "units", "批量单元路径，可重复")
	var batchSpecs multiFlag
	fs.Var(&batchSpecs, "batch", "批处理类 function:param，可重复")
	endState := fs.String("end-state", "", "端口走完之后原代码的去向：replace、bindings 或 scaffold")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	kind := strings.TrimSpace(*kindFlag)
	switch kind {
	case "", "package", "go":
		kind = ""
	case "c-shared", "wasm":
	default:
		return fail("--kind %q 不支持；可选 c-shared、wasm（默认输出纯 Go 包）", *kindFlag)
	}
	if *endState != "" {
		if err := model.CheckEndState(*endState); err != nil {
			return fail("%v", err)
		}
	}
	if len(units) > 0 {
		if fs.NArg() < 1 || fs.NArg() > 2 {
			return fail("用法：golang-anything bridge <repo> [unit] --units UNIT [...]")
		}
		if out != "" {
			return fail("--units 不能和单一 --out 同时使用；请分别 bridge 或去掉 --out")
		}
		root := fs.Arg(0)
		allUnits := append([]string{}, fs.Args()[1:]...)
		allUnits = append(allUnits, units...)
		for _, unit := range allUnits {
			child := []string{"bridge", root, unit}
			if *langFlag != "" {
				child = append(child, "--lang", *langFlag)
			}
			if *kindFlag != "" {
				child = append(child, "--kind", *kindFlag)
			}
			if *pkgFlag != "" {
				child = append(child, "--package", *pkgFlag)
			}
			if *nameFlag != "" {
				child = append(child, "--name", *nameFlag)
			}
			if *force {
				child = append(child, "--force")
			}
			for _, k := range keep {
				child = append(child, "--keep", k)
			}
			if code := Run(child); code != 0 {
				return code
			}
		}
		return 0
	}
	if fs.NArg() != 2 {
		return fail("用法：golang-anything bridge <repo> <unit> [--lang ...] [--kind c-shared|wasm] [--out DIR] [--name NAME] [--keep name[:reason]] [--batch function:param] [--units UNIT...] [--end-state replace|bindings|scaffold] [--force]")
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
	if kind == "wasm" && lang != model.Ts {
		return fail("--kind wasm 只支持 TypeScript/JavaScript 单元；%s 是 %s", unitPath, lang)
	}
	var unit model.Unit
	var csharpShapes map[string]csparse.Shape
	if lang == model.Csharp {
		csharpShapes = csparse.CollectShapes(root)
	}
	switch lang {
	case model.Python:
		unit = pyparse.Parse(unitPath, src)
	case model.Java:
		unit = javaparse.Parse(unitPath, src)
	case model.Csharp:
		unit = csparse.ParseWith(unitPath, src, csharpShapes)
	case model.Swift:
		unit = swiftparse.Parse(unitPath, src)
	default:
		u, err := langpkg.Parse(lang, unitPath, src)
		if err != nil {
			return fail("%v", err)
		}
		if lang == model.Ts {
			// 未标注的 .js/.mjs：兄弟 .d.ts 优先，其次 JSDoc；与 analyze 同一路径。
			langpkg.ApplyAnnotations(root, unitPath, src, u.Funcs)
		}
		unit = u
	}
	if len(unit.Funcs) == 0 && len(unit.Classes) == 0 {
		return fail("%s 中没有导出的函数或类", unitPath)
	}
	// 状态外泄分析（rust-anything 的 bridge::state_through_calls_with）：函数读
	// 时钟/默认 locale/单例，或者调用别的单元里这样做过的函数时，端口无法携带
	// 那份状态；理由沿调用链传给调用者，函数留在源语言。
	if lang == model.Java || lang == model.Csharp {
		// Java 与 C# 插件会产出状态读取的理由；Python/TS 的类状态由句柄承载，
		// 扫描整个仓库只会白跑，也会让大仓库的 bridge 变慢。
		var outsideIndex []model.Func
		outside := gotarget.OutsideStateCalls(lang, root, &outsideIndex, unit.Funcs)
		reasons := gotarget.StateThroughCallsWith(unit.Funcs, outside)
		for i := range unit.Funcs {
			if reasons[i] != "" && unit.Funcs[i].Kept == "" {
				unit.Funcs[i].Kept = reasons[i]
			}
		}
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
		for i := range unit.Classes {
			if unit.Classes[i].Name == name {
				unit.Classes[i].Kept = reason
				found = true
				break
			}
		}
		if !found {
			return fail("--keep：%s 不在 %s 的导出函数或类中", name, unitPath)
		}
	}
	bridgeable := 0
	for _, fn := range unit.Funcs {
		if ok, _ := fn.Bridgeable(); ok {
			bridgeable++
		}
	}
	for _, class := range unit.Classes {
		if ok, _ := class.Bridgeable(); ok {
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
		for _, class := range unit.Classes {
			if _, why := class.Bridgeable(); why != "" {
				reasons = append(reasons, class.Name+": "+why)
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
	for _, class := range unit.Classes {
		if ok, _ := class.Bridgeable(); !ok {
			continue
		}
		if prev, ok := names[class.GoName]; ok {
			return fail("%s and class %s both map to Go name %s; rename one in the source or split the unit", prev, class.Name, class.GoName)
		}
		names[class.GoName] = "class " + class.Name
		if class.Kind != "enum" {
			ctor := "New" + class.GoName
			if prev, ok := names[ctor]; ok {
				return fail("%s and constructor of %s both map to Go name %s; rename one in the source or split the unit", prev, class.Name, ctor)
			}
			names[ctor] = "constructor " + class.Name
		}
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
	case model.Csharp:
		sourceRoot = csparse.SourceRoot(root, unitPath)
	case model.Swift:
		sourceRoot = swiftparse.SourceRoot(root, unitPath)
	default:
		sourceRoot = langpkg.SourceRoot(lang, root, unitPath)
	}
	m := model.Manifest{
		Lang:        lang,
		Kind:        kind,
		Root:        root,
		Unit:        unitPath,
		SourceRoot:  sourceRoot,
		Module:      unit.Module,
		Package:     pkg,
		GoModule:    "golang-anything.local/" + pkg,
		SourceLines: unit.Lines,
		Functions:   unit.Funcs,
		Classes:     unit.Classes,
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
	for _, class := range unit.Classes {
		reason := class.Kept
		if reason == "" {
			if ok, why := class.Bridgeable(); !ok {
				reason = why
			}
		}
		if reason == "" || keptSeen[class.Name+"\x00"+reason] {
			continue
		}
		keptSeen[class.Name+"\x00"+reason] = true
		m.Kept = append(m.Kept, model.Kept{Name: class.Name, Reason: "class: " + reason, Line: class.Line})
	}
	if lang == model.Csharp && len(batchSpecs) > 0 {
		return fail("--batch 不支持 C# 单元（与 rust-anything 的 C# 插件相同）；批量处理请在 Go 侧按普通函数组合")
	}
	seenBatch := map[string]bool{}
	for _, spec := range batchSpecs {
		fnName, paramName, ok := strings.Cut(spec, ":")
		fnName, paramName = strings.TrimSpace(fnName), strings.TrimSpace(paramName)
		if !ok || fnName == "" || paramName == "" {
			return fail("--batch 写成 function:param，例如 --batch slugify:text")
		}
		var fn *model.Func
		for i := range m.Functions {
			if m.Functions[i].Name == fnName {
				fn = &m.Functions[i]
				break
			}
		}
		if fn == nil {
			return fail("--batch：%s 不在 %s 的导出函数中", fnName, unitPath)
		}
		if ok, why := fn.Bridgeable(); !ok {
			return fail("--batch：%s 不能桥接（%s）", fnName, why)
		}
		paramIdx := -1
		for i, p := range fn.Params {
			if p.Name == paramName {
				paramIdx = i
				break
			}
		}
		if paramIdx < 0 {
			return fail("--batch：%s 没有参数 %s", fnName, paramName)
		}
		if !batchScalar(fn.Params[paramIdx].Type.Kind) {
			return fail("--batch：%s.%s 必须是标量或字符串（当前 %s）", fnName, paramName, fn.Params[paramIdx].Type.GoType())
		}
		if len(fn.Results) != 1 || !batchScalar(fn.Results[0].Kind) {
			return fail("--batch：%s 必须只返回一个标量或字符串结果", fnName)
		}
		key := fnName + "\x00" + paramName
		if seenBatch[key] {
			continue
		}
		seenBatch[key] = true
		m.Batches = append(m.Batches, model.Batch{Function: fnName, Param: paramName})
	}
	m.EndState = *endState
	if err := gotarget.WritePort(m, out, *force); err != nil {
		return fail("%v", err)
	}
	fmt.Printf("已写入 %s\n\n", out)
	if m.EndState != "" {
		fmt.Printf("  终态：%s\n", m.EndState)
	}
	if m.Kind == "c-shared" {
		build, err := gotarget.BuildShared(out)
		if err != nil {
			return fail("%v", err)
		}
		fmt.Printf("  回桥：%s（头文件 %s）\n", build.Lib, build.Header)
		fmt.Printf("  宿主 wrapper：%s\n", filepath.Join(out, gotarget.WrapperDir))
	}
	if m.Kind == "wasm" {
		build, err := gotarget.BuildWasm(out)
		if err != nil {
			return fail("%v", err)
		}
		fmt.Printf("  WASM：%s（加载器 %s）\n", build.Wasm, build.Exec)
		fmt.Printf("  JS wrapper：%s\n", filepath.Join(out, gotarget.WrapperDir, "wasm"))
	}
	fmt.Printf("  包 %s（模块 %s）\n", m.Package, m.GoModule)
	var ported []string
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); ok {
			ported = append(ported, fn.Name)
		}
	}
	for _, class := range m.Classes {
		if ok, _ := class.Bridgeable(); ok {
			ported = append(ported, class.Name)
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

func cmdNew(args []string) int {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	name := fs.String("name", "", "应用与二进制名；默认取目录名")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		return fail("用法：golang-anything new <dir> [--name NAME] [--json]")
	}
	out, err := spec.New(fs.Arg(0), *name)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(out)
	}
	fmt.Printf("Made %s in %s:\n", out.Name, out.Dir)
	for _, f := range out.Files {
		fmt.Printf("  %s\n", f)
	}
	fmt.Println("Next: 写 spec/SPEC.md 与 spec/cases（hello 是示例），再让用户运行 `golang-anything spec approve`。")
	return 0
}

func cmdSpec(args []string) int {
	if len(args) == 0 {
		return fail("用法：golang-anything spec approve|check [dir] [--case NAME] [--json]")
	}
	switch args[0] {
	case "approve":
		fs := flag.NewFlagSet("spec approve", flag.ContinueOnError)
		var only multiFlag
		fs.Var(&only, "case", "只批准这条用例，可重复")
		asJSON := fs.Bool("json", false, "输出 JSON")
		if err := fs.Parse(reorder(args[1:], "json")); err != nil {
			return 2
		}
		if fs.NArg() > 1 {
			return fail("用法：golang-anything spec approve [dir] [--case NAME]... [--json]")
		}
		dir := fs.Arg(0)
		if dir == "" {
			dir = "."
		}
		out, err := spec.Approve(dir, only)
		if err != nil {
			return fail("%v", err)
		}
		if *asJSON {
			return printJSON(out)
		}
		for _, s := range out.Approved {
			fmt.Printf("Approved %s: %s\n", s.Name, strings.Join(s.Args, " "))
			if s.Stdout != nil {
				for i, line := range strings.Split(strings.TrimRight(*s.Stdout, "\n"), "\n") {
					if i >= 3 {
						break
					}
					fmt.Printf("    %s\n", line)
				}
			}
		}
		if len(out.Unchanged) > 0 {
			fmt.Printf("Already approved: %s\n", strings.Join(out.Unchanged, ", "))
		}
		if len(out.Forgotten) > 0 {
			fmt.Printf("No longer in the spec: %s\n", strings.Join(out.Forgotten, ", "))
		}
		fmt.Printf("Saved in %s\n", out.File)
		return 0
	case "check":
		fs := flag.NewFlagSet("spec check", flag.ContinueOnError)
		only := fs.String("case", "", "只检查这条用例")
		asJSON := fs.Bool("json", false, "输出 JSON")
		if err := fs.Parse(reorder(args[1:], "json")); err != nil {
			return 2
		}
		if fs.NArg() > 1 {
			return fail("用法：golang-anything spec check [dir] [--case NAME] [--json]")
		}
		dir := fs.Arg(0)
		if dir == "" {
			dir = "."
		}
		out, err := spec.Check(dir, *only)
		if err != nil {
			return fail("%v", err)
		}
		if *asJSON {
			printJSON(out)
		} else {
			state := "not done"
			if out.Done {
				state = "done"
			}
			fmt.Printf("%s: %s\n", out.App, state)
			fmt.Printf("  approved cases: %d of %d pass\n", out.Approved.Passed, out.Approved.Total)
			for _, c := range out.Cases {
				if c.Standing != spec.ApprovedStanding || !c.Passed {
					fmt.Printf("  %s: %s, %s\n", c.Name, c.Standing, map[bool]string{true: "passes", false: "fails"}[c.Passed])
				}
			}
			for _, q := range out.OpenQuestions {
				fmt.Printf("  open question: %s\n", q)
			}
			if out.Next != "" {
				fmt.Printf("  next: %s\n", out.Next)
			}
		}
		if !out.Done {
			return 1
		}
		return 0
	}
	return fail("用法：golang-anything spec approve|check [dir] [--case NAME] [--json]")
}

func cmdSelftest(args []string) int {
	fs := flag.NewFlagSet("selftest", flag.ContinueOnError)
	var langs, only multiFlag
	fs.Var(&langs, "lang", "只跑这些源语言，可重复")
	keep := fs.Bool("keep", false, "保留临时目录并打印位置")
	strict := fs.Bool("strict", false, "把已知缺口也算失败")
	fs.Var(&only, "only", "只跑这些检查 id，可重复")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "keep", "strict", "json")); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		return fail("用法：golang-anything selftest [--lang L]... [--only ID]... [--keep] [--strict] [--json]")
	}
	report := selftest.Run(selftest.Options{Langs: langs, Keep: *keep, Strict: *strict, Only: only})
	if *asJSON {
		printJSON(report)
	} else {
		for _, row := range report.Rows {
			fmt.Printf("%-11s %-22s %s  %s\n", row.Status, row.ID, row.By, row.Detail)
		}
		for _, nr := range report.NotRun {
			fmt.Printf("%-11s %-22s %s\n", "not-run", nr.Language, nr.Reason)
		}
		if report.Scratch != "" {
			fmt.Printf("scratch: %s\n", report.Scratch)
		}
		fmt.Printf("selftest %s\n", map[bool]string{true: "passed", false: "FAILED"}[report.Passed])
	}
	if !report.Passed {
		return 1
	}
	return 0
}

func cmdLog(args []string) int {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything log [repo] [--json]")
	}
	repo := fs.Arg(0)
	if repo == "" {
		repo = "."
	}
	log, err := audit.Read(repo)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(log)
	}
	fmt.Print(audit.Text(log))
	return 0
}

// auditRepo 是端口所属的仓库根；manifest 的 root 优先。
func auditRepo(dir string) string {
	if m, err := gotarget.ReadManifest(dir); err == nil && m.Root != "" {
		return m.Root
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

func replayCount(r *apppkg.ReplayResult) *audit.Count {
	if r == nil {
		return nil
	}
	return &audit.Count{Matched: r.Passed, Total: r.Cases}
}

func relPaths(repo string, files []string) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		if rel, err := filepath.Rel(repo, f); err == nil {
			out = append(out, filepath.ToSlash(rel))
		} else {
			out = append(out, filepath.ToSlash(f))
		}
	}
	return out
}

func cmdRecord(args []string) int {
	left, testCommand := splitDoubleDash(args)
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	runs := fs.Int("runs", 2, "原始程序运行次数")
	count := fs.Int("count", 200, "每个函数生成的用例数")
	inputs := fs.String("inputs", "", "额外用例 JSONL")
	fromTests := fs.Bool("from-tests", false, "从项目的 pytest 测试中补充调用；给出 `-- <command>` 时执行真实测试")
	allowDropped := fs.Int("allow-dropped", 0, "允许驱动丢掉 N 条用例（结果无法编码或原程序结束）")
	sandbox := fs.Bool("sandbox", false, "把原程序放进沙箱：无网络、仓库只读、CPU 限制")
	pinClock := fs.Bool("pin-clock", false, "固定 Python 或 Node/JS/TS 单元的挂钟与随机种子")
	noPinClock := fs.Bool("no-pin-clock", false, "清除已保存的 --pin-clock")
	messages := fs.Bool("messages", false, "比较完整错误消息（写入 manifest）")
	noMessages := fs.Bool("no-messages", false, "只比较错误类型（清除 manifest 的 errorMessages）")
	profile := fs.String("profile", "host", "目标 profile（Go 目标只支持 host）")
	device := fs.String("device", "", "Android 设备序列号（Go 目标不支持）")
	floatTolerance := fs.Float64("float-tolerance", 0, "浮点结果的相对容差，保存在 recorded-from.json")
	allowLargeTolerance := fs.Bool("allow-large-tolerance", false, "接受高于 1e-6 的 --float-tolerance")
	ignoreKeyOrder := fs.Bool("ignore-key-order", false, "对象按 key 比较（Go 的目标语义，保存到 manifest）")
	noIgnoreKeyOrder := fs.Bool("no-ignore-key-order", false, "明确拒绝：Go 端口无法保留 JSON 对象顺序")
	module := fs.String("module", "", "TypeScript/JavaScript 单元改从这个模块（如构建产物）导入")
	resolveFrom := fs.String("resolve-from", "", "从该文件夹的 node_modules 解析 npm 包（TS/JS）")
	var nodeArgs multiFlag
	fs.Var(&nodeArgs, "node-arg", "传给 node 的额外参数，例如 --import=tsx")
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
	swiftc := fs.String("swiftc", "", "swiftc 可执行文件")
	if err := fs.Parse(reorder(left, "json", "force", "from-tests", "pin-clock", "no-pin-clock", "messages", "no-messages", "ignore-key-order", "no-ignore-key-order", "sandbox")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything record [port-dir] [--count 200] [--inputs FILE] [--from-tests [-- TEST-COMMAND...]] [--pin-clock|--no-pin-clock] [--float-tolerance 0] [--messages|--no-messages] [--ignore-key-order] [--module FILE] [--resolve-from DIR] [--node-arg ARG] [--profile host] [--runs 2] [--timeout 10m]")
	}
	if len(testCommand) > 0 && !*fromTests {
		return fail("`--` 之后的命令是 --from-tests 的测试命令；请同时给出 --from-tests")
	}
	if *sandbox && *fromTests {
		return fail("--sandbox 不能与 --from-tests 一起使用：测试命令要按项目自己的方式运行")
	}
	if *pinClock && *noPinClock {
		return fail("--pin-clock 与 --no-pin-clock 不能同时使用")
	}
	if *messages && *noMessages {
		return fail("--messages 与 --no-messages 不能同时使用")
	}
	if err := rejectAndroidFlags("record", *profile, *device, nil, 0, "", ""); err != nil {
		return fail("%v", err)
	}
	if *ignoreKeyOrder && *noIgnoreKeyOrder {
		return fail("--ignore-key-order 与 --no-ignore-key-order 不能同时使用")
	}
	if *noIgnoreKeyOrder {
		return fail("--no-ignore-key-order 无法在 Go 端口上实现：Go 的 map 总是按 key 比较对象，不保留 JSON 键顺序；去掉该标志即可（record 默认就忽略键顺序）")
	}
	if err := gotarget.CheckBoundedTolerance(*floatTolerance, *allowLargeTolerance); err != nil {
		return fail("%v", err)
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	if *ignoreKeyOrder {
		manifest, err := gotarget.ReadManifest(portDir)
		if err != nil {
			return fail("%v", err)
		}
		manifest.IgnoreKeyOrder = true
		if err := gotarget.WriteManifest(portDir, manifest); err != nil {
			return fail("%v", err)
		}
	}
	var errorMessages *bool
	if *messages {
		yes := true
		errorMessages = &yes
	} else if *noMessages {
		no := false
		errorMessages = &no
	}
	res, err := gotarget.Record(portDir, gotarget.RecordOptions{
		Runs: *runs, Count: *count, Inputs: *inputs, FromTests: *fromTests, TestCommand: testCommand,
		ErrorMessages: errorMessages,
		AllowDropped:  *allowDropped, Sandbox: *sandbox,
		PinClock: *pinClock, NoPinClock: *noPinClock,
		FloatTolerance: *floatTolerance,
		Module:         *module, ResolveFrom: *resolveFrom, NodeArgs: nodeArgs,
		Timeout: *timeout, Python: *python, Java: *java, Javac: *javac,
		Node: *node, Ruby: *ruby, Clang: *clang, Php: *php, Pwsh: *pwsh, Kotlin: *kotlin, Dotnet: *dotnet,
		Swift: *swiftc,
	})
	if err != nil {
		return fail("%v", err)
	}
	fmt.Printf("已在 %s 录制 %d 条用例\n", filepath.Join(portDir, "cases.jsonl"), res.Cases)
	if res.Dropped > 0 {
		fmt.Printf("驱动丢掉 %d 条用例（已由 --allow-dropped 接受）\n", res.Dropped)
	}
	if res.FromTests > 0 {
		if res.TestSource == "command" {
			fmt.Printf("测试命令捕获到 %d 条调用\n", res.FromTests)
		} else {
			fmt.Printf("从 %d 个 pytest 测试文件找到 %d 条字面量调用\n", res.TestFiles, res.FromTests)
		}
	}
	if res.Wildcards > 0 {
		fmt.Printf("%d 条用例两次运行不一致，匹配任意值：%s\n", res.Wildcards, strings.Join(unique(res.Unstable), ", "))
	}
	if line := gotarget.CoverageLine(res.Coverage); line != "" {
		fmt.Println(line)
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
	allowLargeTolerance := fs.Bool("allow-large-tolerance", false, "接受高于 1e-6 的 --float-tolerance")
	redact := fs.Bool("redact", false, "只输出形状（类型、长度、哈希）")
	errorMessages := fs.Bool("error-messages", false, "同时比较完整错误消息")
	asJSON := fs.Bool("json", false, "输出 JSON")
	ignore := fs.Bool("ignore-key-order", false, "对象按 key 比较（Go 的目标语义；接受以兼容 rust-anything）")
	profile := fs.String("profile", "host", "目标 profile（Go 目标只支持 host）")
	device := fs.String("device", "", "Android 设备序列号（Go 目标不支持）")
	jniLibs := fs.String("jni-libs", "", "Android JNI 库文件夹（Go 目标不支持）")
	module := fs.String("module", "", "要测试的 JS 模块（Go 端口不使用；明确报错）")
	var nodeArgs multiFlag
	fs.Var(&nodeArgs, "node-arg", "传给 node 的额外参数（Go 端口不使用；明确报错）")
	if err := fs.Parse(reorder(args, "json", "force", "redact", "ignore-key-order", "error-messages")); err != nil {
		return 2
	}
	// Go 的 map 本来就不保留键顺序，所以该标志不会改变比较；它被接受，
	// 让 rust-anything 的脚本可以直接复用。
	_ = *ignore
	if fs.NArg() > 1 {
		return fail("用法：golang-anything diff [port-dir] [--float-tolerance 0] [--redact] [--json] [--profile host]")
	}
	if err := rejectAndroidFlags("diff", *profile, *device, nil, 0, "", *jniLibs); err != nil {
		return fail("%v", err)
	}
	if err := gotarget.CheckBoundedTolerance(*tol, *allowLargeTolerance); err != nil {
		return fail("%v", err)
	}
	if *module != "" || len(nodeArgs) > 0 {
		return fail("diff 的 --module/--node-arg 不适用于 Go 端口：回放运行的是生成的 Go 代码，不运行 Node")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	res, err := gotarget.DiffWith(portDir, *tol, *redact, *errorMessages)
	if *asJSON {
		// trend 与 rust-anything 的 diff --json 一样只在有 port.go 时出现；
		// 先记录本次再序列化，人类可读路径稍后自己调用 Track。
		if res.Cases > 0 {
			res.Trend = gotarget.Track(portDir, res.Passed, res.Cases)
		}
		printJSON(res.JSON())
		return diffExitCode(res, err)
	}
	prevPassed, prevTotal, hasPrev := gotarget.LastDiff(portDir)
	fmt.Print(res.Output)
	if res.Accepted > 0 {
		fmt.Printf("known-diffs：%d 条差异按条目接受\n", res.Accepted)
	}
	for _, e := range res.StaleKnown {
		fmt.Fprintf(os.Stderr, "known-diffs 条目不再发生：%s（%s）；删除这条\n", e.Fn, e.Reason)
	}
	for i, g := range res.Groups {
		if i >= 5 {
			break
		}
		fmt.Printf("  %s，%d 条\n", g.Label(), g.Cases)
	}
	if res.CoverageLine != "" {
		fmt.Println(res.CoverageLine)
	}
	if res.SourceChanged {
		fmt.Fprintln(os.Stderr, "警告：原始程序在录制后发生变化；请重新运行 record")
	}
	if res.Cases == 0 {
		return 2
	}
	if hasPrev {
		fmt.Printf("上次：%d/%d\n", prevPassed, prevTotal)
	}
	if trend := gotarget.Track(portDir, res.Passed, res.Cases); trend != nil && trend.Stalled {
		fmt.Fprintln(os.Stderr, "连续几次修改端口没有多匹配任何用例；检查是否卡住。")
	}
	return diffExitCode(res, err)
}

// diffExitCode 对齐 rust-anything：没有录制用例是用法/操作错误 2；有差异、
// 原始程序变化或 known-diffs 过期是检查失败 1；其余运行错误（如端口无法构建）
// 是 2，而不是被当成差异。
func diffExitCode(res gotarget.DiffResult, err error) int {
	if res.Cases == 0 {
		return 2
	}
	if res.Failed > 0 || res.SourceChanged || len(res.StaleKnown) > 0 {
		return 1
	}
	if err != nil {
		return 2
	}
	return 0
}

func cmdGate(args []string) int {
	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	jsonEvents := fs.Bool("json-events", false, "每个检查一有结果就输出一行 JSON，最后一行是 result")
	var acceptKnownDiffs optionalInt
	fs.Var(&acceptKnownDiffs, "accept-known-diffs", "点名接受 N 条 known-diffs 条目")
	var acceptDropped optionalInt
	fs.Var(&acceptDropped, "accept-dropped", "点名接受录制时被丢掉的 N 条用例")
	heldOut := fs.Int("held-out-cases", 50, "每函数生成 N 条新输入再比较；0 关闭")
	var heldOutSeed optionalInt
	fs.Var(&heldOutSeed, "held-out-seed", "固定 held-out 生成的种子")
	acceptSmallerRecording := fs.Bool("accept-smaller-recording", false, "接受录制比上次通过的 gate 更少")
	var nodeArgs multiFlag
	fs.Var(&nodeArgs, "node-arg", "传给 node 的额外参数（Go 端口不使用；明确报错）")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything gate [port-dir] [--json|--json-events]")
	}
	if *jsonEvents && *asJSON {
		return fail("--json-events 与 --json 不能同时使用：前者边跑边输出，后者一次输出完整报告")
	}
	if len(nodeArgs) > 0 {
		return fail("--node-arg 不适用于 Go 端口：gate 回放的是生成的 Go 代码，不运行 Node；Node 解析参数只在 record/bench/fuzz/report 的 TS/JS 原程序上生效")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	var emit func(gotarget.Check)
	if *jsonEvents {
		emit = func(c gotarget.Check) {
			printJSONLine(gotarget.CheckEvent{Event: "check", Name: c.Name, Passed: c.Passed, Detail: c.Detail})
		}
	}
	gateOpts := gotarget.GateOptions{AcceptSmallerRecording: *acceptSmallerRecording, HeldOutCases: *heldOut}
	if acceptKnownDiffs.set {
		gateOpts.AcceptKnownDiffs = &acceptKnownDiffs.value
	}
	if acceptDropped.set {
		gateOpts.AcceptDropped = &acceptDropped.value
	}
	if heldOutSeed.set {
		seed := uint64(heldOutSeed.value)
		gateOpts.HeldOutSeed = &seed
	}
	checks, ctx, err := gotarget.GateStreamWithContext(portDir, gateOpts, emit)
	if err != nil {
		return fail("%v", err)
	}
	outcome := gotarget.OutcomeFrom(checks, ctx)
	passedChecks := 0
	for _, c := range checks {
		if c.Passed {
			passedChecks++
		}
	}
	var gateCases *audit.Count
	if ctx.Behavior != nil {
		gateCases = &audit.Count{Matched: ctx.Behavior.Matched, Total: ctx.Behavior.Total}
	}
	audit.Gate(auditRepo(portDir), outcome.Passed, passedChecks, len(checks), outcome.Failed, outcome.Notes, gateCases)

	if *asJSON {
		printJSON(outcome)
		if !outcome.Passed {
			return 1
		}
		return 0
	}
	if *jsonEvents {
		printJSONLine(map[string]any{"event": "result", "passed": outcome.Passed, "checks": outcome.Checks})
		if !outcome.Passed {
			return 1
		}
		return 0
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
	keep := &keepModeFlag{}
	fs.Var(keep, "keep", "把失败用例追加到 cases.jsonl（--keep=all 追加全部）")
	generator := fs.String("generator", "", "每轮打印 --inputs 格式用例的命令（拿到 SEED/CASES 环境变量）")
	sandbox := fs.Bool("sandbox", false, "每轮都用 record 的沙箱运行原程序")
	asJSON := fs.Bool("json", false, "输出 JSON")
	resolveFrom := fs.String("resolve-from", "", "从该文件夹的 node_modules 解析 npm 包（TS/JS）")
	var nodeArgs multiFlag
	fs.Var(&nodeArgs, "node-arg", "传给 node 的额外参数，例如 --import=tsx（TS/JS）")
	python := fs.String("python", "", "python3 可执行文件")
	java := fs.String("java", "", "java 可执行文件")
	javac := fs.String("javac", "", "javac 可执行文件")
	node := fs.String("node", "", "node 可执行文件")
	ruby := fs.String("ruby", "", "ruby 可执行文件")
	if err := fs.Parse(reorder(args, "json", "keep", "force", "sandbox")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything fuzz [port-dir] [--cases 200] [--seed N] [--time SECS] [--keep] [--resolve-from DIR] [--node-arg ARG] [--json]")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	res, err := gotarget.Fuzz(portDir, gotarget.FuzzOptions{
		Cases: *casesN, Seed: *seed, Time: time.Duration(*secs * float64(time.Second)), Keep: keep.mode,
		Generator: *generator,
		Record: gotarget.RecordOptions{
			Timeout: 10 * time.Minute, Python: *python, Java: *java, Javac: *javac, Node: *node, Ruby: *ruby,
			ResolveFrom: *resolveFrom, NodeArgs: nodeArgs, Sandbox: *sandbox,
		},
	})
	if err != nil {
		return fail("%v", err)
	}
	failed := res.Failed > 0
	if *asJSON {
		printJSON(res)
		if failed {
			return 1
		}
		return 0
	}
	for i, r := range res.RoundDetails {
		fmt.Printf("第 %d 轮（seed=%d）：%d/%d 匹配，%d 不同\n", i+1, r.Seed, r.Passed, r.Cases, r.Failed)
	}
	if res.Kept > 0 {
		if keep.mode == gotarget.KeepAll {
			fmt.Printf("已追加 %d 条新用例到 cases.jsonl\n", res.Kept)
		} else {
			fmt.Printf("已追加 %d 条失败用例到 cases.jsonl\n", res.Kept)
		}
	}
	if failed {
		return 1
	}
	return 0
}

func cmdBench(args []string) int {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	minMs := fs.Int("min-ms", 200, "每条函数至少计时的毫秒数")
	asJSON := fs.Bool("json", false, "输出 JSON")
	resolveFrom := fs.String("resolve-from", "", "从该文件夹的 node_modules 解析 npm 包（TS/JS）")
	var nodeArgs multiFlag
	fs.Var(&nodeArgs, "node-arg", "传给 node 的额外参数，例如 --import=tsx（TS/JS）")
	python := fs.String("python", "", "python3 可执行文件")
	java := fs.String("java", "", "java 可执行文件")
	node := fs.String("node", "", "node 可执行文件")
	ruby := fs.String("ruby", "", "ruby 可执行文件")
	dotnet := fs.String("dotnet", "", "dotnet 可执行文件（C# 原程序）")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything bench [port-dir] [--min-ms 200] [--resolve-from DIR] [--node-arg ARG] [--dotnet PATH] [--json]")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	res, err := gotarget.Bench(portDir, *minMs, gotarget.BenchOptions{
		Timeout: 10 * time.Minute, Python: *python, Java: *java, Node: *node, Ruby: *ruby,
		Dotnet: *dotnet, ResolveFrom: *resolveFrom, NodeArgs: nodeArgs,
	})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		// rust-anything 的 `bench --json` 是 BenchRow 数组，不是对象。
		return printJSON(res.Rows)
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
		fmt.Printf("%-24s %14.1f %12.1f %9.2fx\n", row.Fn, row.OriginalNs, row.RustNs, row.Speedup)
	}
	if slow {
		fmt.Println("\n结论：至少一条函数比原实现慢；保留原实现，或考虑 batch。")
	} else {
		fmt.Println("\n结论：所有函数都不慢于原实现；可以上线。")
	}
	return 0
}

func portDir(root, display string) string {
	if filepath.IsAbs(display) {
		return display
	}
	return filepath.Join(root, display)
}

func cmdMap(args []string) int {
	fs := flag.NewFlagSet("map", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	write := fs.Bool("write", false, "写入 PORT_MAP.md")
	check := fs.Bool("check", false, "录制过期时退出 1")
	var crates multiFlag
	fs.Var(&crates, "crates", "额外扫描的端口文件夹，可重复")
	if err := fs.Parse(reorder(args, "json", "write", "check")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything map [repo] [--crates DIR] [--json] [--write] [--check]")
	}
	root := fs.Arg(0)
	if root == "" {
		root = "."
	}
	ports, err := analyze.PortsWith(root, crates)
	if err != nil {
		return fail("%v", err)
	}
	stale := false
	if *check {
		for _, p := range ports {
			dir := portDir(root, p.Dir)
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

// doctorCheck 与 rust-anything 的 doctor::Check 同形：name/status/required/detail/fix。
// path、version、ok 是 Go 目标的扩展。
type doctorCheck struct {
	Name     string `json:"name"`
	Status   string `json:"status"` // ok | missing | outdated
	Required bool   `json:"required"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix,omitempty"`
	Path     string `json:"path,omitempty"`
	Version  string `json:"version,omitempty"`
	OK       bool   `json:"ok"`
}

// doctorReport 与 rust-anything 的 doctor::Report 同形；checks 是主体。
type doctorReport struct {
	Checks []doctorCheck `json:"checks"`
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
	tools := []doctorCheck{{Name: "go", Status: "ok", Required: true, Detail: runtime.Version(), Version: runtime.Version(), OK: true}}
	if path, ok := proc.FindPython(); !ok {
		tools = append(tools, doctorCheck{Name: "python3", Status: "missing", Required: true,
			Detail: "未找到", Fix: "安装 Python 3 或把它放进 PATH", OK: false})
	} else if out, err := proc.Run(exec.Command(path, "--version"), 10*time.Second); err != nil {
		tools = append(tools, doctorCheck{Name: "python3", Status: "missing", Required: true,
			Detail: firstLine(out), Fix: "检查 python3 是否可执行", Path: path, OK: false})
	} else {
		tools = append(tools, doctorCheck{Name: "python3", Status: "ok", Required: true,
			Detail: firstLine(out), Version: firstLine(out), Path: path, OK: true})
	}
	if java, javac, ok := proc.FindJava(); ok {
		tools = append(tools, doctorCheck{Name: "java", Status: "ok", Required: true, Detail: java, Path: java, OK: true})
		tools = append(tools, doctorCheck{Name: "javac", Status: "ok", Required: true, Detail: javac, Path: javac, OK: true})
	} else {
		tools = append(tools, doctorCheck{Name: "java", Status: "missing", Required: true,
			Detail: "没有可运行的 java/javac", Fix: "安装 JDK 17+ 或把它放进 PATH", OK: false})
	}
	okAll := true
	for _, t := range tools {
		if !t.OK {
			okAll = false
		}
	}
	if *asJSON {
		printJSON(doctorReport{Checks: tools})
		if !okAll {
			return 1
		}
		return 0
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
	if !okAll {
		return 1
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

// printJSONLine 输出一行紧凑 JSON，供 gate --json-events 逐条输出事件。
func printJSONLine(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		// 事件只含字符串和布尔，不可能序列化失败；真失败也不能让一行坏输出掩盖它。
		fmt.Fprintf(os.Stderr, "错误：%v\n", err)
		return
	}
	fmt.Println(string(b))
}

func printJSON(v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fail("%v", err)
	}
	fmt.Println(string(b))
	return 0
}

func cmdApp(args []string) int {
	if len(args) == 0 {
		return fail("用法：golang-anything app record|replay|drift|front-door ...")
	}
	switch args[0] {
	case "record":
		return cmdAppRecord(args[1:])
	case "replay":
		return cmdAppReplay(args[1:])
	case "drift":
		return cmdAppDrift(args[1:])
	case "front-door":
		return cmdAppFrontDoor(args[1:])
	case "shadow":
		return cmdAppShadow(args[1:])
	case "lift":
		return cmdAppLift(args[1:])
	case "wire":
		return cmdAppWire(args[1:])
	}
	return fail("未知 app 子命令 %q", args[0])
}

func splitDoubleDash(args []string) ([]string, []string) {
	for i, a := range args {
		if a == "--" {
			return args[:i], args[i+1:]
		}
	}
	return args, nil
}

func cmdAppRecord(args []string) int {
	left, run := splitDoubleDash(args)
	fs := flag.NewFlagSet("app record", flag.ContinueOnError)
	inputs := fs.String("inputs", "", "额外用例 JSONL")
	timeout := fs.Int("timeout", 0, "每次运行超时秒数；0 使用已保存值或 30")
	name := fs.String("name", "", "应用名")
	noTraps := fs.Bool("no-traps", false, "不生成语义陷阱")
	httpMode := fs.Bool("http", false, "按 HTTP 服务器录制")
	noHTTP := fs.Bool("no-http", false, "按 CLI 录制，清除 HTTP 配置")
	port := fs.Int("port", 0, "服务器固定端口；0 使用空闲端口")
	noArgs := fs.Bool("no-args", false, "清除服务器附加参数")
	noFresh := fs.Bool("no-fresh", false, "清除 fresh 文件快照")
	noDocs := fs.Bool("no-docs", false, "不扫描 README.md / docs/**/*.md 中的示例")
	sandbox := fs.Bool("sandbox", false, "把原程序放进沙箱：无网络、仓库只读、CPU 限制")
	pinClock := fs.Bool("pin-clock", false, "固定 Python 或 Node/JS/TS CLI 录制的挂钟与随机种子")
	noPinClock := fs.Bool("no-pin-clock", false, "清除已保存的 --pin-clock")
	pace := fs.Int("pace", 0, "每个响应后等待毫秒")
	ready := fs.String("ready", "", "就绪请求，例如 GET /health")
	readyTimeout := fs.Int("ready-timeout", 0, "等待服务器就绪秒数")
	dbReset := fs.String("db-reset", "", "每个用例/服务器启动前运行的数据库重置命令")
	dbDump := fs.String("db-dump", "", "每个用例/请求后运行的数据库导出命令")
	var floatTolerance optionalFloat
	fs.Var(&floatTolerance, "float-tolerance", "浮点结果的相对容差；0 表示移除")
	allowLargeTolerance := fs.Bool("allow-large-tolerance", false, "接受高于 1e-6 的 --float-tolerance")
	var effectKinds, effectEnv, effectResponse multiFlag
	fs.Var(&effectKinds, "effects", "出站副作用 sink：http、smtp、smtp-raw，可逗号分隔或重复")
	fs.Var(&effectEnv, "effect-env", "把应用自己的变量指向 sink：VAR=http-url|smtp-host|smtp-port|smtp-url")
	fs.Var(&effectResponse, "effect-response", "HTTP sink 固定响应：METHOD /path=STATUS [BODY|@FILE]")
	var floatFiles multiFlag
	fs.Var(&floatFiles, "float-file", "按原始浮点比较的文件：PATH=f32le|f64le")
	var serverArgs multiFlag
	asJSON := fs.Bool("json", false, "输出 JSON")
	var normalize multiFlag
	var fresh multiFlag
	fs.Var(&normalize, "normalize", "规范化器：timestamps、uuids、key-order 或 name=regex")
	fs.Var(&fresh, "fresh", "每个用例复制到临时目录的仓库路径")
	fs.Var(&serverArgs, "arg", "服务器启动附加参数，可重复")
	if err := fs.Parse(reorder(left, "no-traps", "json", "http", "no-http", "no-args", "no-fresh", "no-docs", "pin-clock", "no-pin-clock")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything app record [repo] [flags] -- <command...>")
	}
	repo := fs.Arg(0)
	if repo == "" {
		repo = "."
	}
	if *pinClock && *noPinClock {
		return fail("--pin-clock 与 --no-pin-clock 不能同时使用")
	}
	if *pinClock && *httpMode {
		return fail("--pin-clock 目前只支持 Python 或 Node/JS/TS CLI 录制，不支持 --http")
	}
	if *noHTTP && (*httpMode || *port != 0 || len(serverArgs) > 0 || *pace != 0 || *ready != "" || *readyTimeout != 0) {
		return fail("--no-http 不能与 --http/--port/--arg/--pace/--ready/--ready-timeout 同时使用")
	}
	var tolerance *float64
	if floatTolerance.set {
		tolerance = &floatTolerance.value
		if err := gotarget.CheckBoundedTolerance(*tolerance, *allowLargeTolerance); err != nil {
			return fail("%v", err)
		}
	}
	res, err := apppkg.Record(apppkg.RecordOptions{
		Repo: repo, Run: run, Inputs: *inputs, Normalize: normalize, Name: *name,
		NoTraps: *noTraps, Timeout: *timeout, Fresh: fresh, HTTP: *httpMode, NoHTTP: *noHTTP,
		NoFresh: *noFresh, NoArgs: *noArgs,
		NoDocs: *noDocs, PinClock: *pinClock, NoPinClock: *noPinClock,
		HTTPPort: *port, HTTPArgs: serverArgs, PaceMS: *pace, ReadySecs: *readyTimeout, ReadyRequest: *ready,
		EffectKinds: effectKinds, EffectEnv: effectEnv, EffectResponse: effectResponse,
		DBReset: *dbReset, DBDump: *dbDump, FloatTolerance: tolerance, FloatFiles: floatFiles,
		Sandbox: *sandbox,
	})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("已录制 %d 条整应用用例：%s\n", res.Cases, res.CasesFile)
	if len(res.SkippedExamples) > 0 {
		fmt.Printf("跳过 %d 条无法录制的 curl 示例：%s\n",
			len(res.SkippedExamples), strings.Join(res.SkippedExamples, " | "))
	}
	if len(res.Unstable) > 0 {
		fmt.Printf("输出不稳定（回放忽略 stdout/stderr）：%s\n", strings.Join(res.Unstable, ", "))
	}
	return 0
}

func cmdAppReplay(args []string) int {
	fs := flag.NewFlagSet("app replay", flag.ContinueOnError)
	build := fs.String("build", "", "回放命令")
	timeout := fs.Int("timeout", 0, "每次运行超时秒数")
	serverPort := fs.Int("port", 0, "HTTP 固定端口；0 使用录制/空闲端口")
	onlyCase := fs.String("case", "", "只回放这条用例")
	redact := fs.Bool("redact", false, "只输出形状")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "redact", "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything app replay [repo] [--build COMMAND] [--case NAME] [--redact] [--json]")
	}
	repo := fs.Arg(0)
	if repo == "" {
		repo = "."
	}
	var command []string
	if *build != "" {
		var err error
		command, err = apppkg.SplitCommand(*build)
		if err != nil {
			return fail("解析 --build：%v", err)
		}
	}
	res, err := apppkg.Replay(apppkg.ReplayOptions{
		Repo: repo, Build: command, Timeout: *timeout, OnlyCase: *onlyCase, Redact: *redact, Port: *serverPort,
	})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		printJSON(res)
	} else {
		for _, row := range res.Rows {
			status := "PASS"
			if !row.Passed {
				status = "FAIL"
			}
			fmt.Printf("%s %s", status, row.Name)
			if row.Reason != "" {
				fmt.Printf(" — %s", row.Reason)
			}
			fmt.Println()
			for _, line := range row.Diff {
				fmt.Println("  " + line)
			}
		}
		fmt.Printf("\n%d/%d 条整应用用例匹配；报告：%s\n", res.Passed, res.Cases, res.Report)
	}
	if res.Failed > 0 {
		return 1
	}
	return 0
}

func cmdAppDrift(args []string) int {
	fs := flag.NewFlagSet("app drift", flag.ContinueOnError)
	build := fs.String("build", "", "Go 构建命令")
	timeout := fs.Int("timeout", 0, "每次运行超时秒数")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything app drift [repo] [--build COMMAND] [--json]")
	}
	repo := fs.Arg(0)
	if repo == "" {
		repo = "."
	}
	var command []string
	if *build != "" {
		var err error
		command, err = apppkg.SplitCommand(*build)
		if err != nil {
			return fail("解析 --build：%v", err)
		}
	}
	res, err := apppkg.Drift(repo, command, *timeout)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		printJSON(res)
	} else {
		fmt.Printf("原始程序变化：%v（%d/%d）\n", res.OriginalChanged, res.Original.Passed, res.Original.Cases)
		if res.BuildResult.Cases > 0 {
			fmt.Printf("Go 构建：%d/%d\n", res.BuildResult.Passed, res.BuildResult.Cases)
		}
		if len(res.New) > 0 {
			fmt.Println("文档新增示例（未录制）：")
			for _, example := range res.New {
				fmt.Println("- " + example)
			}
		}
		fmt.Printf("报告：%s\n", res.Report)
	}
	if res.Drifted {
		return 1
	}
	return 0
}

func cmdAppFrontDoor(args []string) int {
	fs := flag.NewFlagSet("app front-door", flag.ContinueOnError)
	noCheck := fs.Bool("no-check", false, "只写文件，不构建/回放")
	force := fs.Bool("force", false, "覆盖内容不同的 go/app/main.go")
	library := fs.Bool("library", false, "生成可导入的 Go 包而不是可执行文件")
	var commands multiFlag
	fs.Var(&commands, "command", "前门子命令；给出时跳过推断，可重复或逗号分隔")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "no-check", "json", "force", "library")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything app front-door [repo] [--library] [--no-check] [--command NAME] [--json]")
	}
	repo := fs.Arg(0)
	if repo == "" {
		repo = "."
	}
	res, err := apppkg.FrontDoor(apppkg.FrontDoorOptions{Repo: repo, NoCheck: *noCheck, Force: *force, Library: *library, Commands: commands})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		printJSON(res)
	} else {
		fmt.Printf("已写入 %s\n", res.Main)
		if res.Replay != nil {
			fmt.Printf("前门回放：%d/%d\n", res.Replay.Passed, res.Replay.Cases)
		}
	}
	if res.Replay != nil && res.Replay.Failed > 0 {
		return 1
	}
	return 0
}

func cmdAppShadow(args []string) int {
	fs := flag.NewFlagSet("app shadow", flag.ContinueOnError)
	build := fs.String("build", "", "Go 构建命令")
	listen := fs.Int("listen", 0, "代理监听端口；0 使用空闲端口")
	upstream := fs.String("upstream", "", "已在运行的原程序 HOST:PORT")
	requests := fs.Int("requests", 0, "处理 N 个请求后停止；0 持续运行")
	timeout := fs.Int("timeout", 0, "超时秒数")
	keep := fs.Bool("keep", false, "把差异请求追加到 shadow/inputs.jsonl")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "keep", "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 || *build == "" {
		return fail("用法：golang-anything app shadow [repo] --build COMMAND [--listen PORT] [--requests N] [--keep] [--json]")
	}
	repo := fs.Arg(0)
	if repo == "" {
		repo = "."
	}
	command, err := apppkg.SplitCommand(*build)
	if err != nil {
		return fail("解析 --build：%v", err)
	}
	res, err := apppkg.Shadow(apppkg.ShadowOptions{
		Repo: repo, Build: command, Listen: *listen, Upstream: *upstream,
		Requests: *requests, Timeout: *timeout, Keep: *keep,
	})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		printJSON(res)
	} else {
		fmt.Printf("影子代理 127.0.0.1:%d，请求 %d，出站副作用 %d，差异 %d\n", res.Listen, res.Requests, res.Effects, len(res.Mismatches))
		for _, mm := range res.Mismatches {
			fmt.Printf("  %s %s: %s\n", mm.Method, mm.PathHash, strings.Join(mm.Diff, "; "))
		}
	}
	if len(res.Mismatches) > 0 {
		return 1
	}
	return 0
}

func cmdAppLift(args []string) int {
	fs := flag.NewFlagSet("app lift", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything app lift [repo] [--json]")
	}
	repo := fs.Arg(0)
	if repo == "" {
		repo = "."
	}
	res, err := apppkg.Lift(repo)
	if err != nil {
		return fail("%v", err)
	}
	// lift 的完成定义包含义务账本：无证据且未 waive/bind 的义务、未 attest 的
	// 家族、以及没有解释的 fallback 都会挡住纯 Go。
	ledger, err := obligations.Build(repo, "")
	if err != nil {
		return fail("义务账本：%v", err)
	}
	ev, err := obligations.CollectEvidence(repo, ledger)
	if err != nil {
		return fail("义务证据：%v", err)
	}
	dec, err := obligations.LoadDecisions(repo)
	if err != nil {
		return fail("义务决策：%v", err)
	}
	standing, err := obligations.CheckWithFallbacks(repo, ledger, ev, dec)
	if err != nil {
		return fail("义务账本：%v", err)
	}
	if !standing.Passed {
		fmt.Fprintf(os.Stderr, "义务账本未 standing：%d 个阻塞项\n", len(standing.Blockers))
		for i, b := range standing.Blockers {
			if i >= 20 {
				fmt.Fprintf(os.Stderr, "  …还有 %d 项\n", len(standing.Blockers)-i)
				break
			}
			if b.ID != "" {
				fmt.Fprintf(os.Stderr, "  [%s] %s：%s\n", b.Kind, b.ID, b.Reason)
			} else {
				fmt.Fprintf(os.Stderr, "  [%s] %s：%s\n", b.Kind, b.Family, b.Reason)
			}
		}
		return 1
	}
	if res.Lifted {
		audit.Lifted(auditRepo(repo), res.Units, replayCount(res.Replay))
	}
	if *asJSON {
		printJSON(res)
	} else {
		fmt.Printf("前门回放 %d/%d，回退 %d，适配器 %d，脚手架=%v，严格模式通过=%v，纯 Go=%v\n",
			res.Passed, res.Cases, res.Fallback, res.Handlers, res.Scaffold, res.StrictPassed, res.Pure)
		fmt.Printf("报告：%s\n", res.Report)
	}
	if !res.Pure {
		return 1
	}
	return 0
}

func cmdEnable(args []string) int {
	fs := flag.NewFlagSet("enable", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	var only multiFlag
	fs.Var(&only, "only", "只启用这些导出函数，可重复")
	partial := fs.Bool("partial", false, "只启用录制用例全部匹配的函数")
	force := fs.Bool("force", false, "录制用例不一致也启用")
	if err := fs.Parse(reorder(args, "json", "partial", "force")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything enable [port-dir] [--only NAME]... [--partial] [--force] [--json]")
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	res, err := switchunit.EnableWith(dir, switchunit.EnableOptions{
		Only: only, Partial: *partial, Force: *force,
	})
	if err != nil {
		return fail("%v", err)
	}
	selection := ""
	if *partial {
		selection = "partial"
	} else if len(only) > 0 {
		selection = "only"
	}
	audit.Switched(auditRepo(dir), "enable", "on", res.Functions, relPaths(auditRepo(dir), res.Files), *force, selection, nil, nil)
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("已启用 %s：%d 个函数走 Go 回桥（%s）\n", res.Package, len(res.Functions), strings.Join(res.Functions, ", "))
	fmt.Printf("  kill switch：%s=original 或 GOLANG_ANYTHING_MODE=old\n", res.Switch)
	for _, f := range res.Files {
		fmt.Printf("  源文件（调用点未改）：%s\n", f)
	}
	for _, f := range res.Generated {
		fmt.Printf("  生成物（disable 会删除）：%s\n", f)
	}
	if len(res.Skipped) > 0 {
		fmt.Printf("  保留原实现：%s\n", strings.Join(res.Skipped, "; "))
	}
	fmt.Printf("  恢复：golang-anything disable %s\n", dir)
	return 0
}

func cmdDisable(args []string) int {
	fs := flag.NewFlagSet("disable", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything disable [port-dir] [--json]")
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	res, err := switchunit.Disable(dir)
	if err != nil {
		return fail("%v", err)
	}
	audit.Switched(auditRepo(dir), "disable", "off", res.Functions, relPaths(auditRepo(dir), res.Files), false, "", nil, nil)
	if *asJSON {
		return printJSON(res)
	}
	if !res.Restored {
		fmt.Println("单元未启用；源文件未修改")
		return 0
	}
	for _, f := range res.Files {
		fmt.Printf("已恢复 %s\n", f)
		if before := res.BeforeSHA256[f]; before != "" {
			after := res.AfterSHA256[f]
			state := "一致"
			if !res.Verified {
				state = "无 enable 前哈希，未核对"
			}
			fmt.Printf("  SHA-256 %s：enable 前 %s，恢复后 %s（%s）\n", f, before, after, state)
		}
	}
	return 0
}

func cmdShadow(args []string) int {
	fs := flag.NewFlagSet("shadow", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	out := fs.String("out", "", "shadow 模块输出文件")
	force := fs.Bool("force", false, "覆盖已存在的输出文件")
	if err := fs.Parse(reorder(args, "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything shadow [port-dir] [--out FILE] [--force] [--json]")
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	res, err := switchunit.Shadow(dir, *out, *force)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("已写入单元级 shadow：%s\n", res.Path)
	for _, f := range res.Generated {
		fmt.Printf("  生成物：%s\n", f)
	}
	fmt.Printf("  模块 %s；函数：%s\n", res.Module, strings.Join(res.Functions, ", "))
	fmt.Printf("  默认模式 shadow：原实现回答，Go 比较；差异只记录形状\n")
	fmt.Printf("  开关：GOLANG_ANYTHING_MODE=old|shadow|new，%s=original\n", res.Switch)
	if len(res.Skipped) > 0 {
		fmt.Printf("  保留原实现：%s\n", strings.Join(res.Skipped, "; "))
	}
	return 0
}

func cmdBuild(args []string) int {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON")
	kindFlag := fs.String("kind", "", "构建产物：c-shared（C ABI 共享库）")
	profile := fs.String("profile", "host", "目标 profile（Go 目标只支持 host）")
	var abis multiFlag
	fs.Var(&abis, "abi", "Android ABI（Go 目标不支持）")
	api := fs.Int("api", 0, "Android API level（Go 目标不支持）")
	ndk := fs.String("ndk", "", "Android NDK 根目录（Go 目标不支持）")
	jniLibs := fs.String("jni-libs", "", "Android JNI 库文件夹（Go 目标不支持）")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything build [dir] [--kind c-shared|wasm] [--json]")
	}
	if err := rejectAndroidFlags("build", *profile, "", abis, *api, *ndk, *jniLibs); err != nil {
		return fail("%v", err)
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	kind := strings.TrimSpace(*kindFlag)
	switch kind {
	case "":
	case "c-shared":
		build, err := gotarget.BuildShared(dir)
		if *asJSON {
			value := map[string]any{"schema": "golang-anything/build@1", "dir": dir, "ok": err == nil, "kind": kind}
			if err == nil {
				value["lib"], value["header"] = build.Lib, build.Header
			} else {
				value["output"] = err.Error()
			}
			printJSON(value)
		} else if err != nil {
			fmt.Println(err)
			return 2
		} else {
			fmt.Printf("c-shared：%s\n头文件：%s\n", build.Lib, build.Header)
		}
		if err != nil {
			return 1
		}
		return 0
	case "wasm":
		build, err := gotarget.BuildWasm(dir)
		if *asJSON {
			value := map[string]any{"schema": "golang-anything/build@1", "dir": dir, "ok": err == nil, "kind": kind}
			if err == nil {
				value["wasm"], value["exec"] = build.Wasm, build.Exec
			} else {
				value["output"] = err.Error()
			}
			printJSON(value)
		} else if err != nil {
			fmt.Println(err)
			return 2
		} else {
			fmt.Printf("WASM：%s\n加载器：%s\n", build.Wasm, build.Exec)
		}
		if err != nil {
			return 1
		}
		return 0
	default:
		return fail("--kind %q 不支持；可选 c-shared、wasm", *kindFlag)
	}
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	output, err := proc.Run(cmd, 10*time.Minute)
	value := map[string]any{"schema": "golang-anything/build@1", "dir": dir, "ok": err == nil, "output": output}
	if *asJSON {
		printJSON(value)
	} else if err != nil {
		fmt.Print(output)
		return 2
	} else {
		fmt.Println("go build ./... 通过")
	}
	if err != nil {
		return 1
	}
	return 0
}

func cmdPackage(args []string) int {
	fs := flag.NewFlagSet("package", flag.ContinueOnError)
	target := fs.String("target", "", "宿主项目目录（必填）")
	var into string
	fs.StringVar(&into, "into", "", "宿主项目目录（--target 的别名）")
	dryRun := fs.Bool("dry-run", false, "只列出要安装的文件")
	asJSON := fs.Bool("json", false, "输出 JSON")
	python := fs.String("python", "", "python 可执行文件")
	java := fs.String("java", "", "java 可执行文件")
	javac := fs.String("javac", "", "javac 可执行文件")
	node := fs.String("node", "", "node 可执行文件")
	jna := fs.String("jna", "", "JNA jar")
	nodeModules := fs.String("ffi-node-modules", "", "包含 ffi-napi/ref-napi 的 node_modules")
	if err := fs.Parse(reorder(args, "json", "dry-run")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything package [port-dir] --target DIR [--dry-run] [--json]")
	}
	if *target == "" {
		*target = into
	}
	if *target == "" {
		return fail("package 需要显式的宿主项目目录：--target DIR")
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	res, err := gotarget.Package(dir, *target, gotarget.PackageOptions{
		Python: *python, Java: *java, Javac: *javac, Node: *node,
		JNA: *jna, NodeModules: *nodeModules, DryRun: *dryRun,
	})
	if err != nil {
		if *asJSON {
			printJSON(map[string]any{
				"schema": "golang-anything/package@1",
				"ok":     false,
				"port":   dir,
				"target": *target,
				"error":  err.Error(),
			})
		} else {
			fmt.Fprintln(os.Stderr, "错误："+err.Error())
		}
		return 1
	}
	if *asJSON {
		return printJSON(res)
	}
	if res.DryRun {
		fmt.Printf("将安装到 %s（%s 宿主）：\n", res.Target, res.Host)
	} else {
		fmt.Printf("已安装到 %s（%s 宿主）：\n", res.Target, res.Host)
	}
	for _, f := range res.Files {
		fmt.Printf("  %s\n", f)
	}
	if res.DryRun {
		return 0
	}
	fmt.Printf("  ABI：%s\n", res.ABI)
	fmt.Printf("  回放：%s\n", res.Replay)
	return 0
}

func cmdClean(args []string) int {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "只列出")
	force := fs.Bool("force", false, "兼容 rust-anything 的 --force（Go 无额外保护）")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "dry-run", "json", "force")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything clean [repo] [--dry-run] [--json]")
	}
	root := fs.Arg(0)
	if root == "" {
		root = "."
	}
	_ = force
	paths, err := gotarget.Clean(root, *dry)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(map[string]any{"schema": "golang-anything/clean@1", "root": root, "dryRun": *dry, "paths": paths})
	}
	for _, p := range paths {
		fmt.Println(p)
	}
	return 0
}

func cmdAppWire(args []string) int {
	fs := flag.NewFlagSet("app wire", flag.ContinueOnError)
	var commands, routes multiFlag
	fs.Var(&commands, "command", "接线命令，可重复")
	fs.Var(&routes, "route", "接线路由，例如 GET /health，可重复")
	skipGate := fs.Bool("skip-gate", false, "不先运行单元 gate")
	noCheck := fs.Bool("no-check", false, "只写 wiring，不构建/回放")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "skip-gate", "no-check", "json")); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		return fail("用法：golang-anything app wire <repo> <unit> [--command CMD] [--route \"GET /path\"]")
	}
	res, err := apppkg.Wire(apppkg.WireOptions{
		Repo: fs.Arg(0), Unit: fs.Arg(1), Commands: commands, Routes: routes,
		SkipGate: *skipGate, NoCheck: *noCheck,
	})
	if err != nil {
		return fail("%v", err)
	}
	audit.Wired(auditRepo(fs.Arg(0)), res.Unit, res.CrateDir, res.Routes, *skipGate, replayCount(res.Replay))
	if *asJSON {
		printJSON(res)
	} else {
		fmt.Printf("已写入 %s\n", res.Wired)
		if len(res.Handlers) > 0 {
			fmt.Printf("单元适配器：%d 个入口\n", len(res.Handlers))
		}
		if res.Scaffold {
			fmt.Println("仍有入口走 wired_impl.go 脚手架回退")
		}
		if res.Replay != nil {
			fmt.Printf("前门回放：%d/%d\n", res.Replay.Passed, res.Replay.Cases)
		}
	}
	if res.Replay != nil && res.Replay.Failed > 0 {
		return 1
	}
	return 0
}

func cmdReport(args []string) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	noDiff := fs.Bool("no-diff", false, "不运行回放")
	minMs := fs.Int("min-ms", 200, "每条函数至少计时的毫秒数")
	resolveFrom := fs.String("resolve-from", "", "从该文件夹的 node_modules 解析 npm 包（TS/JS）")
	var nodeArgs multiFlag
	fs.Var(&nodeArgs, "node-arg", "传给 node 的额外参数，例如 --import=tsx（TS/JS）")
	var out string
	fs.StringVar(&out, "out", "", "输出文件")
	fs.StringVar(&out, "o", "", "输出文件（缩写）")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "no-diff", "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything report [port-dir] [--no-diff] [--min-ms 200] [--resolve-from DIR] [--node-arg ARG] [--out FILE] [--json]")
	}
	if *minMs < 1 {
		return fail("--min-ms 至少为 1（report 需要计时原程序和 Go 端口）")
	}
	portDir := fs.Arg(0)
	if portDir == "" {
		portDir = "."
	}
	res, err := gotarget.BuildReportWith(portDir, gotarget.ReportOptions{
		RunDiff: !*noDiff, Out: out, MinMs: *minMs,
		ResolveFrom: *resolveFrom, NodeArgs: nodeArgs,
	})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		printJSON(res)
		if res.Diff != nil && res.Diff.Failed > 0 {
			return 1
		}
		return 0
	}
	fmt.Print(res.Markdown)
	fmt.Printf("\n报告：%s；SVG：%s\n", res.Path, res.SVGPath)
	if res.Diff != nil && res.Diff.Failed > 0 {
		return 1
	}
	return 0
}

func cmdRules(args []string) int {
	fs := flag.NewFlagSet("rules", flag.ContinueOnError)
	var add multiFlag
	fs.Var(&add, "add", "追加规则，可重复")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything rules [repo] [--add RULE] [--json]")
	}
	root := fs.Arg(0)
	if root == "" {
		root = "."
	}
	res, err := gotarget.UpdateRules(root, add)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("规则文件：%s\n", res.Path)
	for _, r := range res.Rules {
		fmt.Println("- " + r)
	}
	return 0
}

func cmdProfile(args []string) int {
	left, command := splitDoubleDash(args)
	fs := flag.NewFlagSet("profile", flag.ContinueOnError)
	timeout := fs.Int("timeout", 600, "超时秒数")
	lang := fs.String("lang", "", "源语言：python/node/java；默认按命令名推断")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(left, "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 || len(command) == 0 {
		return fail("用法：golang-anything profile [repo] [--timeout SECS] [--json] -- <command...>")
	}
	repo := fs.Arg(0)
	if repo == "" {
		repo = "."
	}
	res, err := profile.Run(profile.Options{
		Repo: repo, Command: command, Timeout: time.Duration(*timeout) * time.Second,
		Lang: *lang,
	})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Print(profile.Markdown(res))
	return 0
}

func cmdSetup(args []string) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	var agents multiFlag
	fs.Var(&agents, "agent", "claude/cursor/codex，可重复或逗号分隔")
	repo := fs.String("repo", ".", "项目目录")
	dry := fs.Bool("dry-run", false, "只打印配置")
	remove := fs.Bool("remove", false, "移除配置")
	noBackup := fs.Bool("no-backup", false, "直接改配置，不保存 .golang-anything.bak 副本")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "dry-run", "remove", "json", "no-backup")); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		return fail("用法：golang-anything setup [--agent claude|cursor|codex]... [--repo DIR] [--dry-run] [--remove] [--no-backup] [--json]")
	}
	var list []string
	for _, item := range agents {
		for _, agent := range strings.Split(item, ",") {
			if agent = strings.TrimSpace(agent); agent != "" {
				list = append(list, agent)
			}
		}
	}
	report, err := setup.ApplyMany(setup.Options{Repo: *repo, DryRun: *dry, Remove: *remove, NoBackup: *noBackup}, list)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(report)
	}
	for _, res := range report.Results {
		if *dry {
			fmt.Print(res.Config)
			if res.Skill != "" {
				fmt.Printf("skill：%s（%s）\n", res.Skill, res.SkillAction)
			}
			continue
		}
		fmt.Printf("已写入 %s（%s）\n", res.Path, res.Note)
		if res.Backup != "" {
			fmt.Printf("  备份：%s\n", res.Backup)
		}
		if res.Skill != "" {
			fmt.Printf("  skill：%s（%s）\n", res.Skill, res.SkillAction)
		}
	}
	return 0
}

func cmdGo(args []string) int {
	left, command := splitDoubleDash(args)
	fs := flag.NewFlagSet("go", flag.ContinueOnError)
	root := fs.String("root", ".", "仓库根目录")
	function := fs.String("function", "", "热点函数名")
	lang := fs.String("lang", "", "源语言")
	count := fs.Int("count", 200, "录制用例数")
	rounds := fs.Int("rounds", 3, "轮次（当前只执行一轮）")
	minCases := fs.Int("min-cases", goflow.DefaultMinCases, "不抛错的录制用例至少要有的条数")
	agent := fs.String("agent", "", "宿主 agent 名（仅记录）")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(left, "json")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything go [ROOT] [--root DIR] [--function NAME] [--lang L] [--count 200] [--min-cases 20] [--json] -- <workload...>")
	}
	if fs.NArg() == 1 {
		rootSet := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "root" {
				rootSet = true
			}
		})
		if rootSet {
			return fail("位置参数 <ROOT> 不能与 --root 同时使用")
		}
		*root = fs.Arg(0)
	}
	if len(command) == 0 {
		return fail("用法：golang-anything go [ROOT] [--root DIR] -- <workload...>")
	}
	res, err := goflow.Run(goflow.Options{
		Root: *root, Function: *function, Lang: *lang, Count: *count, Rounds: *rounds,
		Agent: *agent, Command: command, MinCases: *minCases,
	})
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		printJSON(res)
		if !res.Gated {
			return 1
		}
		return 0
	}
	fmt.Print(goflow.Markdown(res))
	if !res.Gated {
		return 1
	}
	return 0
}

func batchScalar(k model.Kind) bool {
	switch k {
	case model.String, model.Int, model.Int64, model.Int32, model.Float64, model.Float32, model.Bool:
		return true
	}
	return false
}

func cmdObligations(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "waive":
			return cmdObligationsWaive(args[1:])
		case "attest":
			return cmdObligationsAttest(args[1:])
		case "bind":
			return cmdObligationsBind(args[1:])
		case "fallbacks":
			return cmdObligationsFallbacks(args[1:])
		}
	}
	fs := flag.NewFlagSet("obligations", flag.ContinueOnError)
	langFlag := fs.String("lang", "", "源语言；默认检测")
	check := fs.Bool("check", false, "有阻塞项时退出 1")
	write := fs.Bool("write", false, "写 go/OBLIGATIONS.json")
	asJSON := fs.Bool("json", false, "输出 JSON")
	evidence := fs.Bool("evidence", false, "显示证据；与 --write 一起写 go/OBLIGATIONS.evidence.json")
	if err := fs.Parse(reorder(args, "check", "write", "json", "evidence")); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return fail("用法：golang-anything obligations [repo] [--lang L] [--check] [--write] [--json] [--evidence]")
	}
	if *check && (*write || *evidence) {
		return fail("--check 不能与 --write/--evidence 同时使用")
	}
	repo := fs.Arg(0)
	if repo == "" {
		repo = "."
	}
	var lang model.Lang
	if *langFlag != "" {
		var err error
		lang, err = parseLang(*langFlag)
		if err != nil {
			return fail("%v", err)
		}
	}
	ledger, err := obligations.Build(repo, lang)
	if err != nil {
		return fail("%v", err)
	}
	ev, err := obligations.CollectEvidence(repo, ledger)
	if err != nil {
		return fail("%v", err)
	}
	dec, err := obligations.LoadDecisions(repo)
	if err != nil {
		return fail("%v", err)
	}
	standing, err := obligations.CheckWithFallbacks(repo, ledger, ev, dec)
	if err != nil {
		return fail("%v", err)
	}
	if *write {
		path, err := obligations.WriteLedger(repo, ledger)
		if err != nil {
			return fail("%v", err)
		}
		if *evidence {
			if _, err := obligations.WriteEvidence(repo, ev); err != nil {
				return fail("%v", err)
			}
		}
		if !*asJSON {
			fmt.Printf("已写入 %s\n", path)
		}
	}
	if *asJSON {
		var code int
		switch {
		case *check:
			code = printJSON(standing)
		case *evidence:
			code = printJSON(ev)
		default:
			code = printJSON(ledger)
		}
		if *check && !standing.Passed {
			return 1
		}
		return code
	}
	if *evidence {
		printEvidence(ev)
		if *check && !standing.Passed {
			return 1
		}
		return 0
	}
	printLedger(ledger, ev, standing)
	if *check && !standing.Passed {
		return 1
	}
	return 0
}

func cmdObligationsFallbacks(args []string) int {
	fs := flag.NewFlagSet("obligations fallbacks", flag.ContinueOnError)
	repo := fs.String("repo", ".", "仓库根目录")
	write := fs.Bool("write", false, "把 outside 条目存到 go/obligations-fallbacks.jsonl")
	inputs := fs.String("inputs", "", "把 outside/registry 条目写成 app record --inputs 文件（不覆盖）")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json", "write")); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		return fail("用法：golang-anything obligations fallbacks <journal>... [--repo DIR] [--write] [--inputs FILE] [--json]")
	}
	report, err := obligations.RunFallbacks(fs.Args(), *repo, *write, *inputs)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(report)
	}
	for _, e := range report.Entries {
		status := ""
		if e.Status != nil {
			status = fmt.Sprintf(" status=%d", *e.Status)
		}
		fmt.Printf("%-10s %s%s：%s\n", e.Classification, e.Kind, status, e.Summary)
	}
	fmt.Printf("回退 %d 条：", len(report.Entries))
	var parts []string
	for _, name := range []string{"refused", "recorded", "registry", "explained", "outside", "unreadable"} {
		if n := report.Counts[name]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", name, n))
		}
	}
	fmt.Println(strings.Join(parts, "，"))
	return 0
}

func cmdObligationsWaive(args []string) int {
	fs := flag.NewFlagSet("obligations waive", flag.ContinueOnError)
	reason := fs.String("reason", "", "为什么这些义务不需要录制用例")
	repo := fs.String("repo", ".", "仓库根目录")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		return fail("用法：golang-anything obligations waive <id|pattern>... --reason R [--repo DIR]")
	}
	ids, err := obligations.Waive(*repo, fs.Args(), *reason)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(map[string]any{"waived": ids, "reason": *reason})
	}
	fmt.Printf("已放弃 %d 项：%s\n", len(ids), strings.Join(ids, ", "))
	return 0
}

func cmdObligationsAttest(args []string) int {
	fs := flag.NewFlagSet("obligations attest", flag.ContinueOnError)
	reason := fs.String("reason", "", "为什么这个家族可以这样相信")
	repo := fs.String("repo", ".", "仓库根目录")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		return fail("用法：golang-anything obligations attest <family>... --reason R [--repo DIR]")
	}
	var families []obligations.Family
	for _, name := range fs.Args() {
		f, err := obligations.ParseFamily(name)
		if err != nil {
			return fail("%v", err)
		}
		families = append(families, f)
	}
	out, err := obligations.Attest(*repo, families, *reason)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(map[string]any{"attested": out, "reason": *reason})
	}
	fmt.Printf("已 attest：%s\n", familyList(out))
	return 0
}

func cmdObligationsBind(args []string) int {
	fs := flag.NewFlagSet("obligations bind", flag.ContinueOnError)
	reason := fs.String("reason", "", "这项义务由哪个已有实现承担")
	repo := fs.String("repo", ".", "仓库根目录")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(reorder(args, "json")); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		return fail("用法：golang-anything obligations bind <id|pattern>... --reason R [--repo DIR]")
	}
	ids, err := obligations.Bind(*repo, fs.Args(), *reason)
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		return printJSON(map[string]any{"bound": ids, "reason": *reason})
	}
	fmt.Printf("已绑定 %d 项：%s\n", len(ids), strings.Join(ids, ", "))
	return 0
}

func familyList(families []obligations.Family) string {
	out := make([]string, len(families))
	for i, f := range families {
		out[i] = string(f)
	}
	return strings.Join(out, ", ")
}

func printLedger(ledger obligations.Ledger, ev obligations.Evidence, standing obligations.Standing) {
	fmt.Printf("语言 %s，形态 %s\n", ledger.Language, ledger.Shape)
	for _, f := range ledger.Families {
		line := fmt.Sprintf("  %-11s %-12s %d 项", f.Family, f.Completeness, f.Count)
		if f.Reason != "" {
			line += "（" + f.Reason + "）"
		}
		fmt.Println(line)
	}
	uncovered := 0
	for _, entry := range ev.Obligations {
		if entry.Uncovered {
			uncovered++
		}
	}
	fmt.Printf("义务 %d 项，其中没有录制证据的 %d 项\n", len(ledger.Obligations), uncovered)
	if len(standing.Blockers) == 0 {
		fmt.Println("standing：通过")
		return
	}
	fmt.Printf("standing：未通过，%d 个阻塞项\n", len(standing.Blockers))
	for i, b := range standing.Blockers {
		if i >= 50 {
			fmt.Printf("  …还有 %d 项\n", len(standing.Blockers)-i)
			break
		}
		if b.ID != "" {
			fmt.Printf("  [%s] %s：%s\n", b.Kind, b.ID, b.Reason)
		} else {
			fmt.Printf("  [%s] %s：%s\n", b.Kind, b.Family, b.Reason)
		}
	}
}

func printEvidence(ev obligations.Evidence) {
	uncovered := 0
	for _, entry := range ev.Obligations {
		if entry.Uncovered {
			uncovered++
			fmt.Printf("无证据 %s：%s\n", entry.ID, entry.Candidate)
			continue
		}
		fmt.Printf("有证据 %s：%s\n", entry.ID, strings.Join(entry.Covered, ", "))
	}
	fmt.Printf("证据：%d 项义务，%d 项没有证据\n", len(ev.Obligations), uncovered)
}
