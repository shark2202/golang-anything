# Changelog

## 0.18.0 — 2026-12-05

- 新增 `install.sh`（Linux/macOS）：从 GitHub Releases 下载固定名产物
  `golang-anything_<os>_<arch>.tar.gz`，用同一 release 的 `SHA256SUMS` 校验后安装到
  `$HOME/.local/bin`（可 `--dir`/`--version`/`--dry-run`）；`scripts/test-install.sh`
  在 CI 里用本地伪造的 release 验证安装成功与篡改校验和被拒绝。goreleaser 产物改为固定名
  （`/releases/latest/download/<name>` 可用）并加 `-trimpath`；release workflow 校验
  tag 与 `internal/version` 一致，版本升到 0.18.0。
- MCP 工具面补齐 rust-anything 5.1.1 的 `obligations`、`obligations_check`、`obligations_fallbacks`
  （同名同参数，分别映射到 `obligations [repo] --json`、`obligations --check --json`、
  `obligations fallbacks ...`）；`tools/list` 的 title 与 annotations（readOnly/destructive/
  idempotent/openWorld）与 rust 的 TOOL_META 一致；initialize 按 rust 在
  2025-06-18/2025-03-26/2024-11-05 之间协商；工具面 31 个 + Go 的 doctor。
- 对齐基准升到 rust-anything **5.1.1**（`5d5d3fe5`，包含 obligations registry）；CI 参考检出
  和 `ALIGNMENT_BASE.md` 同步更新，静态契约仍为 CLI/AST/schema 0 缺口。
- obligations 的 TS/Python surface 检测器扩展：commander/yargs 的 `new Command`/`new Option`、`.command`/`.option` 字符串形式
  （`options` 对象按键与 `alias` 枚举）；express 的 `route().get().post()` 链、路径数组（无 handler 的路由形状
  调用是读值，不算路由）、`app.use('/prefix', router)`
  的 mount 前缀组合；FastAPI/Flask 的 `Blueprint`/`APIRouter` 前缀（注册/包含可跨行，构造与注册先后
  无关；前缀不是字面量时记 site）、shorthand 方法；argparse/optparse 的多个 alias、subparser、`REMAINDER`/`PARSER` site；click/typer 的 command/group/option/argument，typer 函数参数枚举为
  flag/positional；Flask `add_url_rule`、FastAPI `api_route`、Starlette `Route`/`Mount`、aiohttp
  `add_get`/`add_route`/`web.*`、Django `path` 生成 `ANY` 路由（调用可跨行）、`re_path`/`url` 的正则路径记为
  site（不猜路径）、`include` 跨 URLconf 组合前缀（mount 路径本身不是路由；找不到、匹配多个
  文件或成环的 include 记 site）、
  `environ.setdefault`；`process.env`/`Bun.env`/`import.meta.env`/`Deno.env.get` 的字面量读取
  （Vite 自身常量不计）、`process.env` 解构、env 别名记 site，以及 `os.environ`/`getenv` 的 import 别名；
  `sys.argv` 的手工读取记 site（被 parser 消费的变量与 `argv[0]` 除外，`from sys import argv as ...` 也读）。
  未命名的动态路径/命令仍是 unresolved，家族保持 partial。`TestSourceSurfaceForms`、
  `TestDjangoIncludeComposition`、`TestDjangoMultilinePath`、`TestDjangoIncludeKeepsSameNamedRoutes`、
  `TestDjangoIncludeAmbiguousModule`、`TestDjangoIncludeCycleEnds`、`TestTSSurfaceEnvSources`、
  `TestPythonArgvSites`、`TestPythonFlaskMultilinePrefixes`、`TestTSRouteNeedsAHandler` 覆盖。
- 新增 **Swift → Go** 支持：`internal/swiftparse` 读取顶层函数，类型映射覆盖
  `String`、整数、`Double`/`Float`、`Bool`、optional、数组和 `[String: T]` 字典；默认参数、
  泛型、async、`inout`、闭包、`Set`、`Character`、Foundation/自定义类型留在 Swift。
  `record` 生成按签名分派的 Swift 驱动并编译，每个用例在独立进程里运行：trap（如 Int
  溢出）记成 `trap: ...`，不会带走后面的用例。`bridge/analyze/diff/gate` 与 SwiftPM
  `Package.swift` 基础支持已接入；`testdata/swift` 214/214，`TestSwiftLoop` 覆盖。
  Swift 暂不支持 effects、bench/profile/coverage、c-shared 宿主 wrapper 和 held-out。
- C# 的 `bridge --kind c-shared` 现在生成 P/Invoke 宿主 wrapper
  `wrapper/csharp/GolangAnything.cs`：原类的 public static 方法保留在 `<namespace>.Rust` 下，
  record/POCO 原类型、默认参数、nullable、List/Dictionary 和完整异常名都保留；运行时通过
  `GoCall`/`GoFree` 调用共享库，`GOLANG_ANYTHING_LIB` 或程序目录旁的库文件都能加载。
  `TestCSharpCSharedWrapper` 用 dotnet 真正编译并调用 Add/Move（record 参数与返回值），
  并跑 `record`/`gate`；C# 的 `gate` ABI 检查改用 dotnet 探针（未知函数、非法 JSON、
  参数不足、200 次 GoFree），不再要求 Python。
- `profile` 增加 Ruby：通过 `RUBYOPT=-r` 载入 TracePoint tracer，记录主线程每个
  Ruby 方法调用的 inclusive/self 时间，按 cum 排序输出；`--lang ruby` 与 `ruby ...`
  命令都可用，`notes` 说明只追踪主线程且会拖慢程序。`TestProfileRubyCommand` 覆盖。
- Python 覆盖：`record` 驱动在导入模块前开始 `sys.settrace`（3.10+ 用 `co_lines`，更早用
  `dis.findlinestarts` 计算可执行行），每个用例后把 python-*.json 写到工作目录；
  `PythonCoverage` 汇总行/到达/未运行区间，`CoverageLine` 与 `recorded-from.json` 和 Node V8
  覆盖走同一套结构。`TestPythonLoop` 断言覆盖非空。
- obligations 的 error-path 也对齐源码扫描：对每个单元的导出函数用
  `gotarget.Raises` 找 `raise`/`throw` 位置，写成 `error-path:<file>#<fn>@<site>`；
  录制中该函数的失败用例成为证据，家族为 enumerated（仍需 attest）。
  `TestErrorPathObligationsAndEvidence` 覆盖。
- fallback journal 与 lift 集成：生成的 CLI/HTTP 前门在
  `GOLANG_ANYTHING_FALLBACK_JOURNAL`/`RUST_ANYTHING_FALLBACK_JOURNAL` 指向的文件里写
  `{"v":1,"kind":"cli|http",...}` 行（行长/文件大小有界，超长写 skipped）；新增
  `obligations fallbacks <journal>...`，把每条分成 refused/recorded/registry/outside/unreadable，
  `--write` 存到 `go/obligations-fallbacks.jsonl`，`--inputs` 用 `create_new` 写 app record 输入。
  `waive` 现在也接受 `fallback:...` id；`CheckWithFallbacks` 让存下来的 outside/unreadable
  条目继续阻塞，`app lift` 在义务账本不 standing 时失败。`TestFrontDoorWritesFallbackJournal`、
  `TestFallbacksClassifyWriteAndWaive` 与更新后的 lift 审计测试覆盖。
- effects 对齐到所有支持语言：Python/TS/Java/Ruby 的录制驱动也会截获标准输出并在调用后
  重新编码参数，写入 `post`/`stdout`/`args_after`；生成的 Go diff 驱动本来已按 `post`
  比较，因此只返回值、却丢掉打印或原地修改的端口现在在五种语言上都会失败。
  `TestPythonEffectsCatchWrongPort` 覆盖正确端口通过、空端口被拒绝。
- 新增 `obligations` 义务账本：`internal/obligations` 从 analyze 的导出与整应用录制建立
  export/command/flag/route/env/error-path 家族，链接录制证据，读取/写入 `go/` 下的
  decisions/bindings/DECISIONS.md，`--check` 在每个无证据且未 waive/bind 的义务或未 attest
  的家族上失败；`waive` 支持精确 id 与 `*` 模式（先按精确 id 比较），`attest` 的指纹随账本
  变化失效，`bind` 不写 ADR。export 可 complete；命令/flag/路由目前从整应用录制枚举
  （源码级检测器未移植），env/error-path 为 none-found 需要 attest，fallbacks 子命令未实现。
  `TestBuildAndEvidence`/`TestWaiveAttestStanding`/`TestBindAndWrite` 覆盖。CLI parity、AST
  contract（剩余小函数以 adapted 记录差异）和 JSON schema 现在都是 0 缺口；
  `scripts/alignment_check.py` 通过。
- CLI parity 再补四项：`record --messages/--no-messages`（把错误消息比较写入 manifest，
  `gate`/`report`/`bench` 与 `diff` 共用）、`fuzz --generator <command>`（每轮从命令 stdout
  读取 `--inputs` 用例，带 `RUST_ANYTHING_SEED`/`RUST_ANYTHING_CASES` 与
  `GOLANG_ANYTHING_*`；非零退出、坏行、空输出都失败）、`app record --allow-large-tolerance`
  与 `app front-door --command NAME`（跳过子命令推断）。`TestFuzzGenerator` 覆盖生成器成功与
  失败；`cli_parity.py` 的缺失参数从 5 降到 0，只剩 `obligations` 命令未实现。
- skill 与 rust-anything 的结构对齐：`SKILL.md`、`whole-app.md`、`new-app.md` 和
  `languages/{typescript,python,java,ruby,csharp}.md`（项目本地安装，rust 写全局目录），
  每个语言文件写 Go 目标的类型映射与陷阱；`TestSkillLinksResolveToEmbeddedFiles` 保证文档链接
  与 `go:embed` 列表一致。C# 的详细规则从 `SKILL.md` 移到了 `languages/csharp.md`，`SKILL.md`
  只保留入口与 C# 的摘要。
- 新增 **C# → Go** 支持（与 rust-anything 的 C# 插件同口径）：`internal/csparse` 用
  tree-sitter 读取 public 类的 public static 方法，`internal/model.ParseCsharpType` 映射
  `int`/`long`/`float`/`double`/`bool`/`string`/`byte[]`/数组/`List<T>`/`Dictionary<string,T>`/
  `T?`；public record/普通类按 rust-anything 的形状规则作为 JSON 对象 `map[string]any` 跨桥
  （无继承、无带参构造、只有自动 get/set 属性、无 public 字段，字段类型可桥接）；实例方法、泛型、async、`ref`/`out`/`in`、`params`、委托、元组、`decimal`、`char`
  和自定义 record/class 类型写入 `kept`。`record`/`bench` 生成临时控制台项目，用 JSON 反射
  驱动调用原方法；省略的尾参按 C# 默认值写回录制，Go 端口因此收到原程序实际使用的参数。
  `dotnet build` 关闭共享编译器和 MSBuild 节点复用（服务进程会继承 stdout 管道，让
  `proc.Run` 等到超时）；`proc.FindDotnet` 依次尝试 `GOLANG_ANYTHING_DOTNET`、PATH、
  `/usr/local/share/dotnet`、`/opt/homebrew/share/dotnet` 和 `~/.dotnet`。`analyze` 读取
  `.csproj` 的 AssemblyName、运行时 `PackageReference`/`ProjectReference` 和 `using`
  命名空间；驱动项目从 `Directory.Build.props` 继承未写在 csproj 里的设置，并从
  `Directory.Packages.props` 给中央包管理的引用补版本；crates 表新增 C# 行。`bridge --kind c-shared`、`enable`/`disable`/`shadow`、
  `package`、`--batch` 与 held-out 对 C# 明确不适用；异常按 .NET 完整类型名记录（嵌套用
  `+`，如 `System.ArgumentException`），与 rust-anything 一致。C# 录用例带 `post`：
  驱动截获 `Console.Out` 并在调用后重新编码参数，`diff` 比较 `stdout` 与 `args_after`；
  `TestCSharpEffectsCatchWrongPort` 证明丢掉打印或原地修改的端口会被拒绝。孤立代理项录成
  `{"$utf16":[...]}`（cases 与生成的 diff 驱动都认识），`diff` 比较而不是当 opaque 跳过，
  `TestCSharpLoneSurrogateIsCompared` 固定这个行为。证据：`testdata/csharp` 在 .NET SDK 11.0.100、
  macOS arm64 上 record 406 条、`diff` 406/406、`gate` 通过（`TestCSharpLoop`）；
  `internal/csparse`、`internal/model`、`internal/analyze`、`internal/gotarget` 的单元测试
  覆盖类型、保留原因、csproj 读取和 targets。
- MCP 工具面补齐到 rust-anything 的 28 个工具（analyze/bridge/refresh/record/build/
  diff/profile/go/enable/disable/report/bench/fuzz/shadow/map/log/rules/package/gate/
  selftest/app_*/new/spec_check）+ Go 的 doctor：工具名与参数用 rust 的 snake_case，
  每个调用映射到同一条 CLI（`mcpCall`），stdio 只写 JSON-RPC。`refresh` 在 Go 目标上
  明确报不适用。`TestMCPToolNamesMatchRustSurface`、`TestMCPCallRunsTheCLI`、
  `TestMCPCallErrors`、`TestMCPCallSpecCheckReportsFailure`。
- `setup` 现在同时安装项目本地的 workflow skill（`SKILL.md` 与 `whole-app.md`；claude 写
  `.claude/skills/golang-anything/`，codex 写 `.codex/skills/golang-anything/`；
  Cursor 不读 skill）：内容相同不重写，`--remove` 删除，`--dry-run` 只报告动作，JSON 增加
  `skill`/`skill_action`。这是 rust `setup::skill` 的项目本地版本（rust 写全局目录）。
  `TestSetupInstallsWorkflowSkill`、`TestSetupSkillPaths`。
- CLI 文档示例的扫描范围与 rust 对齐：仓库内四层以内的 Markdown 与 .sh 都扫描
  （之前只看 README.md 和 docs/**/*.md），带 shell 操作符的行仍跳过。
  `TestDocsHarvestsShellFiles`。
- `app front-door --json` 的 `commands`/`flags` 现在从成功录制（exit 0）的用例推断
  （rust 的 `infer_cli`）：子命令按字母序，`--name`/`--name=value`/`-x` 的选项
  与是否带值都报告；没有子命令时归到空名字下。之前 `commands` 填的是录制用例名，
  不是应用真正的命令。`TestInferCLI`、`TestFrontDoorReportsInferredCLI`。
- `app record --http` 现在扫描 README.md、docs/**/*.md 与仓库里的 .sh，把指向本机的
  curl 示例录成 HTTP 用例（rust 的 `http::parse_curl`）：支持 `-X`、`-H`、`-d`
  （含 `@file`）、`--json`、`-F`/`--form`、User-Agent/Cookie/Referer；外部主机、
  shell 操作符和未知选项跳过并写进 `skipped_examples`（CLI 也会打印）。
  `app drift` 对 HTTP 同样把文档里新增、未录制的 curl 报成 `new`。
  `TestParseCurlLine`、`TestParseCurlMultipart`、`TestHarvestCurlExamples`、
  `TestHTTPDocsExamplesAndDrift`。
- `app drift` 现在把文档里新增、但没有录制用例覆盖的 CLI 示例列入 `new`（rust 的
  `app::unrecorded_examples`），并在报告里给出可直接粘回 shell 的写法；有 `new` 时
  退出码为 1。已录制的示例不会重复报告；HTTP 录制尚未扫描 curl 示例。
  `TestDriftReportsUnrecordedDocsExamples`。
- `app lift` 的 `units` 现在记录这次真正接过来的单元（wiring.json 里适配器的模块名），
  审计账本里的 lift 条目不再为空；`log` 的 enable/disable/app wire/app lift 每条命令
  都有端到端测试（`TestSubstitutabilityS3EnableDisable`、`TestAppWireAndLiftWriteAuditLog`），
  `gate --json` 的 `behavior.matched/total` 与 `comparison.known_diffs` 也由真实回放
  （`TestGateJSONBehaviorAndComparison`）固定，而不只校验结构。
- `record --allow-dropped` 的上限现在也能由环境变量抬高：`GOLANG_ANYTHING_ALLOW_DROPPED`
  与 rust 的 `RUST_ANYTHING_ALLOW_DROPPED` 都接受，非法值（负数/非整数）被忽略。
  环境变量只能抬高、不能低于命令行给的数，与 rust 的 `allow_dropped` 同义；
  `TestAllowDropped`。
- Java 回桥的 wire 参数改走 UTF-8 字节并显式 NUL 结尾：JNA 的 `String` 映射用
  平台默认编码，JDK 17 在 POSIX locale（Docker/CI 常见）下是 ASCII，非 ASCII
  字符串会被替换成 `?`，shadow/record 对 `世界😀` 一类输入出现假差异。
- Linux `--sandbox` 参数与 rust-anything 对齐：去掉 `--tmpfs /tmp`（仓库或 scratch
  位于 /tmp 时会被整块 tmpfs 盖住，写入/导入全失败），补 `--unshare-pid`、
  `--unshare-ipc`、`--new-session`，TMPDIR 指向 scratch。Linux 容器验收抓到，
  `TestRecordSandboxRunsDriver` 也接受 bwrap 的 EROFS 拒绝文本。
- `bridge` 的状态外泄分析：Java 方法直接读时钟/默认 locale/单例，或调用别的
  单元里这样做的函数时，留在 Java；理由沿调用链传播（`StateThroughCallsWith`）。
  四个 rust 函数（`outside_state*`/`state_through_calls*`）在 AST 契约里从 N/A
  转为实现映射；Java 的 mutable static 字段读取也按 AST 参数/局部集合排除后识别。
  Go 的类句柄承载类实例状态，因此类不再因 `uses the class` 阻塞。
- Fuse 官方案例现在包含上游源码（`testdata/real/fuse/src`，Apache-2.0，commit
  `edf2fb6`；相对 import 补 `.ts` 扩展名），`gate --held-out` 不再 skip，
  50 条新输入（seed 1）与 Go 端口一致。
- `gate` 增加 `runtime` 检查（rust 5.1 同名校验）：端口加载插件/共享库
  （`plugin.Open`、`syscall.Dlopen`/`LoadLibrary`）或读端口目录外的文件（`../`、
  绝对路径）即失败；运行程序仍由 `spawns` 拒绝，录制文件由 `literals` 拒绝。
- `record` 拒绝把秘密环境变量的值写进要提交的 `cases.jsonl`：名字像秘密且值
  ≥8 字符，出现即删除新录制（旧录制干净时放回），只报变量名与函数名；`fuzz --keep` 也拒绝追加。
- 未标注的 JS 在 `bridge`/`analyze` 前补类型：先找兄弟 `.d.ts/.d.mts/.d.cts`，
  再用 JSDoc；两者都没有时保持 `any`。此前只有 `profile` 走这条路径，
  `bridge` 会把 `.js` 的参数都当成 `any`；`profile` 也走同一路径（`ApplyAnnotations`）。
- `selftest` 增加 TS/JS 内置 fixture（`shout`/`grade`/`half`）：19 行植入矩阵，
  其中录制外输入与 legacy 标记由 `gate --held-out` 真正抓住。合计 42 行：
  caught 30 / known-gap 4 / passed 8（Python 侧仍按 rust 记 Gap）。
- 录制语料与大小写语义对齐 rust-anything：
  - `record` 的字符串语料补上 rust `STRINGS` 里的破坏性输入（`straße`、`İstanbul`、
    `ΣΊΣΥΦΟΣ`、组合字符、BOM、glob、路径等）；数字/日期形状保留为 Go 扩展。
  - 官方用例/fixture 端口改用 `golang.org/x/text/cases` 做完整 Unicode 大小写
    （`cases.Lower/Upper(language.Und)`）：Go 的 `strings.ToLower/ToUpper` 不做
    final sigma（`ΣΊΣΥΦΟΣ` -> `σίσυφος`）和 `ß -> SS` 的上下文映射。
  - 修 colorsys 端口的浮点结合顺序（`(2.0+rc)-bc`，不是 `2.0+(rc-bc)`），新输入下
    的 1 ULP 差异消失。
  - 三个官方案例在 gate 之后跑 `fuzz --cases 40 --seed 1`，固定这次发现的回归。
  - 实测用例数：fixture TS 246、Python 252、Ruby 251、Java 299；官方 vercel/ms 240、
    colorsys 246、JDK 392、Fuse 3,414。
- 对齐 rust-anything 5.1.0 的语言行为：
  - `record --count` 改为**每个函数**的用例数（与 rust 同义）。旧实现按全局总数截断，
    参数多的第一个函数会吃掉全部预算，后面的函数一条也录不到；内置 selftest 的
    三函数 fixture 暴露了这一点，新增 `TestGenerateCountIsPerFunction`。
  - 比较设置参与录制对账：`record` 把 `--float-tolerance` 写进 manifest 的
    `float_tolerance`，并把录制时的容差/忽略键顺序存进 `recorded-from.json` 的
    `loosened`；`gate` 的 `recording` 检查在设置被改过时失败（rust 的
    `raise-tolerance`），旧录制没有快照时不误判。
  - 支持 `manifest.legacy_recording`：没有指纹的旧录制按现状使用，`gate` 在 notes
    写明；删除 `recorded-from.json` 仍默认失败（rust 的 legacy 规则）。
  - `selftest` 的内置 fixture 扩成 `add`/`shout`/`half`，植入矩阵补上
    `wrong-error-type`（diff 比较错误类型）与 `raise-tolerance`（recording 对账）；
    `marked-legacy-recording` 变成可验证的 Gap（gate note），与 rust 对非 TS/JS
    语言的期望一致。
  - `fuzz`/`record` 的录制加独占锁（`.golang-anything/recording.lock`：Unix `flock`、
    Windows 独占 `CreateFile`），两个写者不再互相覆盖；`--keep` 在跑之前保存副本，
    进程被杀后下一次读录制的命令会把临时用例换回原录制（rust 的 `RecordingLock`/
    `recover_interrupted`）。
  - `profile` 的 Java JFR 路径补了端到端测试（`TestProfileJavaCommand`），并改正
    `LANGUAGE_ALIGNMENT.md` 里“Java profile 未覆盖”的过期说法。
- `bridge --batch` 与 rust 一样写成 `function:param` 并生成批处理类；旧的“一次
  bridge 多个单元”改名为 Go 扩展 `--units`（`--end-state` 同时可用）。

- 采用已批准的 permissive 依赖，并用差异测试锁住输出：
  - `pyproject.toml` 与 Gradle `libs.versions.toml` 改由 `github.com/BurntSushi/toml`
    解码；严格解码失败的清单回退到原来的手写读取器，新增测试逐项比对两者。
  - conda `environment.yml`/`environment.yaml` 作为 Python 清单，由
    `gopkg.in/yaml.v3` 读取依赖（含 `pip:` 子列表）；`.github/workflows/test.yml`
    作为已有 YAML fixture 参与解析测试。
  - `.gitignore`/`.ignore` 规则改由 `github.com/sabhiram/go-gitignore` 编译匹配，
    保留嵌套优先级、negation、锚定、目录规则、`?`、字符类与转义；新增与
    `git check-ignore` 的差异测试。HTTP effects 的规则 glob 改由
    `github.com/bmatcuk/doublestar/v4` 匹配，并以原字节匹配器做差异测试。
  - PEP 503 名称规范化改用 `golang.org/x/text/cases` 的完整 Unicode 小写，
    与 CPython 的 `re.sub(...).lower()` 逐项比对（`İ`、`ẞ`、希腊词尾 sigma）。
  - 新增 `THIRD_PARTY_NOTICES.md` 与 `licenses/`，README 的“仅标准库”说明改为
    指向许可清单。

- Substitutability S3 扩展到 WASM：`enable`/`disable`/单元级 `shadow` 现在也接受
  `--kind wasm` 的 Node/TS 单元。开关块加载 `wrapper/wasm/<原单元路径>`（与 c-shared
  的 `wrapper/node/` 并列），kill switch、`GOLANG_ANYTHING_MODE=old|shadow|new` 和
  SHA-256 字节级恢复语义与 c-shared 一致；`disable` 前确认 `.wasm`/`wasm_exec.cjs`
  存在。新增 `TestSubstitutabilityS5WasmEnableDisable`/`S5WasmUnitShadow`，检查器新增
  SUB4/5/6-WASM，`scripts/verify_substitutability.py` 现为 28/28 PASS。

- TS/JS 默认参数：录制器和生成的 JS/TS 宿主 wrapper 现在保留自包含默认表达式，不再
  只限字面量。支持一元/二元/逻辑/条件运算、数组/对象字面量、`NaN`/`Infinity`，以及
  `Math` 纯函数、`Number`/`String`/`Boolean`/`parseInt`/`parseFloat`/`isNaN`/
  `isFinite` 等确定性内置调用；依赖原始模块/导入绑定、`undefined`、模板替换、
  `new`/`this`/`await` 的表达式仍不生成省略调用，wrapper 把参数保持必填并留下注释。
  新增 `ts_defaults.go`、`TestTSDefaultLiteral`（扩充）、
  `TestTSNonLiteralDefaultExpressions`、`TestNodeWrapperPreservesCopyableDefaults`，
  并扩充 manifest 参数 schema 测试。

- Substitutability S3 扩展到 Java 与 Node：`enable`/`disable`/单元级 `shadow` 现在
  支持 Python、Java、Node 三种 c-shared 单元，调用点源码都不改。
  - Node/TS/JS：`enable` 在 shebang/`"use strict"` 后写标记块，按相对路径加载
    `wrapper/node/<原单元路径>` 并重绑顶层函数声明（ESM 动态 `import`，CJS
    `require`）；`disable` 删除块并核对 enable 前 SHA-256。
  - Java：`enable` 在每个可桥接 `public static` 方法体开头写环境守卫，同包生成
    JNA helper `GolangAnything<Class>`，共享库复制到宿主项目根；默认走 Go，kill switch
    保留原方法体，`mode=new` 把加载错误抛给调用方；`disable` 恢复 `Numbers.java`
    的字节并删除 helper/复制的库。
  - shadow：Node 生成 ESM/CJS drop-in 模块（`stats`/`onMismatch`），Java 生成同包
    `<Class>Shadow.java` + JNA 回桥类（`calls`/`mismatches`/`recordsText()`/
    `onMismatch`）。两者都由原实现回答，差异只记录形状。
  新增 `internal/javaparse` 的 `BodyOpen`、`gotarget.JavaBridgeClass`/
  `NodeModuleKind`/`SplitJavaModule`/`JavaParamType`/`JavaReturnType`、
  `TestSubstitutabilityS3JavaEnableDisable`/`S3JavaUnitShadow`/
  `S3NodeEnableDisable`/`S3NodeUnitShadow` 与 switchunit 往返测试；检查器新增
  SUB4/SUB5/SUB6-JAVA 与 -NODE 运行证据，25/25 PASS。`gofmt`/`go vet`/
  `go test ./...`/official/acceptance 通过。

- Substitutability S5：新增 `bridge --kind wasm` / `build --kind wasm`（仅
  TypeScript/JavaScript）。`wasm/main.go` 带 `//go:build js && wasm`，用 `syscall/js`
  注册 `GoCall`/`GoFree`，与 c-shared 共用 `$num`/`$bytes`/`$repr` JSON wire；构建时从
  构建所用 GOROOT 的 `lib/wasm`（或旧版 `misc/wasm`）复制 `wasm_exec.cjs`。
  `wrapper/wasm/<原单元路径>` 用同步 `WebAssembly.Module`/`Instance` 加载，保留原导出
  函数名，不需要 ffi-napi。`gate` 新增 `wasm` 检查（Node 加载、错误映射、`GoFree`），
  `pure` 检查同时覆盖 `port.go` 无 cgo/unsafe 与 `wasm/` 的 syscall/js 导出；
  `package` 把 `.wasm`、`wasm_exec.cjs` 和 JS wrapper 安装到显式宿主项目并回放。
  新增 `testdata/sub5/ts` fixture 与 `TestSubstitutabilityS5WasmHost`/`WasmGate`/
  `Package`；检查器新增 SUB1/2/3/7/8-WASM 运行证据，19/19 PASS。

- Substitutability S4：新增 `package <port-dir> --target DIR [--dry-run] [--json]`。
  把 `bridge --kind c-shared` 的共享库/头文件放到显式宿主项目根目录，把 Python ctypes、
  Java JNA、Node ffi-napi wrapper 放回原单元路径；安装前用宿主加载器跑 ABI 探针
  （未知函数/非法 JSON/参数不足/`GoFree`），安装后用 `cases.jsonl` 回放，键顺序和空白
  不同不算差异。缺共享库、坏 ABI、缺录制用例或回放不一致都非零退出；`--dry-run`
  只列出文件。`gate` 新增 `pure` 检查：c-shared 的 `cabi/` 允许 cgo，`port.go` 仍禁止
  cgo/unsafe/linkname；污染 `port.go` 后检查失败（SUB8）。新增
  `TestSubstitutabilityS4PackagePython`/`PackageJava`/`PackageNode`/
  `PurePortGate`；`scripts/verify_substitutability.py` 的 SUB7/SUB8 改为运行证据，
  检查器 14/14 PASS.

- Substitutability S2：`bridge --kind c-shared` 为 Java 和 TypeScript 单元生成原生宿主
  wrapper。Java 输出 `wrapper/java/<包路径>/<类名>.java`，保留原静态方法签名，用 JNA
  `Native.load` 加载共享库；Node 输出 `wrapper/node/<原单元路径>`（按最近 package.json
  生成 ESM/CJS），用 `ffi-napi`（或 API 相同的 `@2060.io/ffi-napi`）+ `ref-napi` 读取
  `GoCall` 指针并调用 `GoFree`。两边复用 `$num`/`$bytes`/`$repr` JSON 标记，并把
  `<异常类>: <消息>` 映射回宿主异常；同时生成 `GolangAnythingAbiProbe.java` /
  `abi_probe.mjs`。新增 `testdata/sub2/java`（202 条用例）与 `testdata/sub2/ts`
  （158 条）fixture、`TestSubstitutabilityS2JavaHost`/`TestSubstitutabilityS2NodeHost`、
  `internal/gotarget` 的 wrapper 生成测试；`scripts/verify_substitutability.py` 新增
  SUB1/2/3-JAVA 与 SUB1/2/3-NODE 运行证据（原始调用点 stdout 一致、ABI 探针、逐行回放）。
  S1/S2/S3 检查通过；SUB7/SUB8（package/gate）仍 FAIL。

- Substitutability S3：新增 `enable`/`disable`/单元级 `shadow`（Python + c-shared）。
  `enable` 在单元源文件写标记块并按相对路径加载 `wrapper/`，调用点不改；kill switch
  `GOLANG_ANYTHING_MODE=old` 或 `GOLANG_ANYTHING_UNIT_<NAME>=original`；加载失败默认
  回退，`mode=new` 抛错。`disable` 删除块后用 `.golang-anything/enable.json` 记录的
  SHA-256 核对字节级恢复。`shadow` 生成 drop-in 模块，原实现回答、Go 只比较，差异只
  记录形状（类型/长度/键/差异路径），不记录值；`GOLANG_ANYTHING_SHADOW_NATIVE` 用于
  验证分歧路径。新增 `internal/switchunit` 单元测试、`TestSubstitutabilityS3EnableDisable`/
  `TestSubstitutabilityS3UnitShadow`，`scripts/verify_substitutability.py` 的 SUB4-SUB6
  改为运行证据；SUB7/SUB8（package/gate）仍 FAIL。`gofmt`/`go vet`/`go test ./...`/
  official/acceptance 通过。

- analyze 剩余差异（item 2）边界收尾：whole-app 决策的 `id`/顺序/`topic` 与
  rust-anything 相同（`shape`、`desktop shell`、`keep`/`blocked`、`dependency`、
  `tangled units`），问题与建议文本仍按 Go 目标调整；入口覆盖 package.json、
  pyproject、Go `cmd/`、PHP composer/front controller、C# Web SDK/Exe、Ruby
  gemspec，并新增测试；没有包时的根库入口是文档化扩展。Python 清单新增
  setuptools dynamic `{attr = "module.NAME"}`（静态读模块里的列表字面量）、
  setup.py 的 `open(...).read().splitlines()`，以及 flit/hatch/poetry dev
  组/pdm 后端配置；setup.py 字符串按 Python 字面量扫描，环境标记里的另一种
  引号和转义不再丢失依赖名。风险启发式按 rust-anything 的 AST 语义遮掉字符串/
  字符/文本块/模板/heredoc/正则字面量内容：Java 无接收者的
  `matches/split/compile` 调用也计数、方法声明不算；Ruby `{}`/do block/lambda
  计数与 heredoc、`:do`、while/for 的 do 对齐；TS 类型位置扩展到泛型实参/
  约束/联合/元组/返回值/多行方法签名，构造签名不算，Promise 只在值位置算
  异步；Python 三引号/f-string/raw 字符串不算代码。四个语言的对照 fixture 与
  rust-anything 的 risk/count 逐项一致；`gofmt`/`go vet`/`go test ./...`/
  official/acceptance 通过。

- analyze 剩余差异（item 2）边界收尾：Gradle 版本目录支持 `[bundles]`（数组可跨行，
  `libs.bundles.*` 展开为多个依赖）和 `[plugins]` 别名（`alias(libs.plugins.*)` 记为构建期
  DevDeps）；Python 清单读取 `[project.optional-dependencies]`、setup.py 的
  `extras_require`/`tests_require`/`setup_requires`、列表/字典变量，以及 setuptools
  `dynamic` 的 `{file = [...]}`（仍不执行构建后端）。全局 gitignore 的规则改为相对进程
  工作目录（与 `ignore` crate 一致），不再相对仓库根；`--fresh` 直接点名的被忽略文件仍会
  快照（新增测试）。风险启发式按 rust-anything 的 AST 节点计数：一行多个调用分别计数，
  跨行正则参数（Java `Pattern.compile`、Python `re.*`、TS `RegExp`）仍能判定，
  Ruby `def`/`self.def` 记 dynamic-typing、`.method/.send` 记 reflection、哈希/排序记
  ordered-collections，TS 只把类型位置的函数类型和 interface/type 方法签名记 callbacks
  （箭头函数和对象字面量不再误报）。四个 fixture、官方案例与真实 fixture 的风险
  risk/count 已与 rust-anything 逐项一致。新增 walk/README/STATUS/ALIGNMENT/CHANGELOG 测试
  与文档；`gofmt`/`go vet`/`go test ./...`/acceptance 通过。

- analyze 剩余差异（item 2）续：遍历统一到 `internal/walk`。`app` 的 `--fresh` 复制与用例文件变化快照、`record --from-tests` 的静态测试收集、`gate`
  的原始源码字面量扫描和 `app record` 的文档示例扫描都使用同一套忽略规则；新增
  `WalkAll` 供复制已过滤的快照（`CopyTreeAll`），避免仓库 `.gitignore` 把快照目录本身
  藏起来。`walk` 现在读取 git 全局 exclude 文件（`GIT_CONFIG_GLOBAL`/`~/.gitconfig`/
  XDG/系统配置里的 `core.excludesFile`，否则 `$XDG_CONFIG_HOME/git/ignore`），规则相对仓库
  根、优先级低于 `.git/info/exclude`，且只在仓库内生效（仓库外不读，避免全局 `*` 隐藏一切）。
  风险启发式对齐 rust 的 AST 语义：Python/TS/Java 的正则**字面量**只有真的需要环视、反向
  引用或 `y` 标志时才算 `regex-syntax`，变量模式算 `dynamic-regex`（此前任何字面量都报）；
  Python 不再把 `dict.keys()/values()/items()` 当作哈希顺序风险；新增 Java
  `import java.util.regex` 与 `hashCode`、TS `Symbol`/`Object.defineProperty|freeze`/
  `performance.now`/`crypto.*`/`: any`/`for...in`、Ruby `sort|tally` 与更多
  metaprogramming 调用。whole-app：package.json `bin` 对象保留 JSON 键顺序，pyproject
  脚本按 TOML 读带引号的键与行内注释，新增 Electron 桌面外壳决定（与 rust 同一位置），
  未知依赖的研究建议带目标文件路径。manifest 解析：setup.cfg 单行 `install_requires`、
  poetry 带引号键、Gradle `libs.versions.toml` 版本目录、`add(...)`、`group`/`name`
  写法，pom `${properties}`/`${project.groupId}` 替换。新增 walk/全局 exclude、Java 源码
  扫描、静态测试收集、`CopyTree`/快照、正则判定、manifest 与 whole-app 测试；更新
  README/STATUS/ALIGNMENT。

- analyze 剩余差异（item 2）：新增 `internal/walk`，遍历读取 `.gitignore`/`.ignore`/`.git/info/exclude`（嵌套、
  negation、目录规则、`**`、字符类、仓库根到扫描目录的上层规则，不读仓库根以上），跳过
  隐藏文件，并统计被忽略/已编译文件，让空计划给出原因；`analyze`、`discoverPackages`、
  `Ports` 和 whole-app 都使用它。混合语言按每种未分析语言给出带数量的警告，默认语言按
  rust 的清单优先级（go.mod、构建文件、.NET、Python、Gemfile、composer.json、
  package.json、源码计数）选择；Go 目标语言明确报“不是源语言”，不再把每个 Go 文件记成
  parse error。`analyze --whole-app --json` 改为把 `whole_app` 嵌入普通 analyze JSON（与
  rust-anything 的 `Report.whole_app` 同形：`shape`/`entry_points`/`dependencies`/
  `pieces`/`decisions`），依赖按对照表行合并并输出 `crates`/`fit`/`note`，Go 扩展
  `go_module` 另行记录；普通 analyze 不输出该字段。manifest 解析补齐 requirements.txt
  与 `-r` 引用、VCS/本地路径排除、setup.cfg 多行 install_requires、Gradle 注释、Ruby
  `group`/`add_development_dependency`。风险/解析启发式新增动态正则、日期解析、空引用、
  回调、数组参数、运行时修改等可测规则，`AlreadyCompiled` 严重度对齐 rust；未闭合字符串、
  三引号、文本块或块注释计入 `parse_errors`。新增 `internal/walk`、manifest、whole-app
  embedding、风险与语法启发式测试。更新 README/STATUS/ALIGNMENT/CONSISTENCY/CLI_FLOWS。
- analyze 计划与 rust-anything 的单元语义对齐：`units[]` 按源文件夹分组（包源码根目录下的
  文件以完整路径自成单元），同一形状的 `file_units[]` 保留逐文件兼容视图；`loc` 改为逻辑
  行，`parse_errors` 对括号/引号不配对、Python def/class 缺冒号的文件计数；包名和源码根从
  `package.json`、`pyproject.toml`/`setup.py`/`setup.cfg`、`pom.xml`/Gradle、
  `Gemfile`/gemspec 读取；混合语言给出警告，并说明 Go/C/Kotlin/PHP/C#/PowerShell 源码不受
  analyze 支持。`risks` 同时输出 rust 的 `risk`/`severity`/`count`/`samples` 和 Go 的
  `title`/`line`/`text`；severity/count/枚举顺序与 rust 一致。就绪度和优先级使用
  rust-anything 的公式（风险权重、fan-in、未知/无等价依赖、测试加成、密度和规模），
  `notes` 补齐导入、测试、循环、解析错误、workspace 依赖和 wasm 提示；`bridge` 改用 rust
  枚举的 kebab-case 序列化名（`pyo3`、`jni`、`napi-rs`、`keep-in-js` 等）。Python/Java/
  TS/Ruby 的风险识别按 rust 的规则收紧（跳过块注释和正则字面量误报、按 AST 语义计数），
  四个 fixture 的 readiness/density/priority/risks 与 rust-anything 逐项一致。新增
  `internal/analyze/parity_test.go` 覆盖分组、公式、逻辑 LOC/parse_errors、manifest 包
  元数据、Gradle 与混合语言；golden schema 测试增加 `file_units` 和风险字段。更新
  README/STATUS/ALIGNMENT。
- effects/shadow 剩余差异收敛（item 3）：sink 环境同时提供 `RUST_ANYTHING_*` 与
  `GOLANG_ANYTHING_*` 名字（`GOLANG_ANYTHING_HTTP_SINK`/`RUST_ANYTHING_HTTP_SINK`、
  `GOLANG_ANYTHING_SMTP_SINK`/`RUST_ANYTHING_SMTP_SINK`），代理变量同时给大写和小写；
  SMTP DATA 行出现非法 UTF-8 时中止会话（与 Rust `BufReader::read_line` 一致，不记录
  邮件）；`--effect-env =http-url` 接受空变量名（新增 Windows env dedup 测试）；
  `--db-reset`/`--db-dump` 失败文本改为 Rust 英文（`exit status: N`、
  `signal: N (SIGNAME)`，补齐 XCPU/XFSZ/VTALRM/PROF/SYS/IO 与 Linux PWR/STKFLT 等不常见
  信号，core dump 时追加 `(core dumped)`，未知信号只写编号；
  shell 启动失败为 `running \`sh -c ...\`: No such file or directory (os error 2)`，缺少
  shell 本身时指名前缀与 `doctor`；超过 `RUST_ANYTHING_COMMAND_TIMEOUT` 秒（默认 60）时
  停止整个进程组并输出 Rust 的 `... was still running after Ns and was stopped (...)`
  文本）；
  `app shadow` 改为原始 TCP 转发，客户端收到原程序响应的原始字节（包括 `date`/`server`/
  `etag` 等比较时跳过的头），并把客户端 `Host` 转给原程序与构建；客户端请求按原始字节
  转发（请求行、头顺序/大小写、重复头和正文都不重写，chunked 的 chunk-size/扩展/trailer
  分帧也保留，仅分帧无法识别时退回按 Rust 形状重建）。代理变量保留 Go 超集：Rust 的
  `HTTP_PROXY`/`http_proxy` 之外再给
  `HTTPS_PROXY`/`https_proxy`（net/http 对 https 只查它，CONNECT 记为 https 并回 502）与
  `NO_PROXY`/`no_proxy`（本地 upstream 直连），已在 README 记录理由。新增 sink 环境、
  空变量名、SMTP 非法 UTF-8、DB 失败/启动/超时文本、不常见信号、shadow 原始请求（含
  chunked）/响应/Host 测试；CI 新增 Windows job 运行只能在该平台验证的 env dedup 测试。
- effects/DB 边界对齐（item 3）：HTTP sink 改为原始 TCP 应答，固定响应按 RFC 9110
  处理 204/205/304/HEAD（无正文、无 Content-Type/Content-Length），无匹配规则时保持
  `200 {}`；`CONNECT` 记录 `https CONNECT host:port` 并回 502。SMTP MIME 解码改为
  Rust `mime.rs` 的逐函数移植，覆盖 RFC 2047 编码字（跨编码字多字节、Latin-1、
  windows-1252、相邻词合并）、RFC 2231 `filename*`/分段、重复参数取最后值、非法
  UTF-8 按 Rust 规则逐子序列替换、base64/quoted-printable 边界。`--db-dump` 输出
  先做 UTF-8 lossy。`--db-reset`/`--db-dump` 的 shell 读词移植 Rust：sh 的续行、
  转义、注释、here-document（含 `<<-` 和带引号结束标记）与 cmd 的 `^`/括号分组，
  只改写命令里的脚本名，不改写重定向目标、here-document 正文和注释。HTTP 响应比较
  按字节比较正文（空文本不再匹配二进制正文）。
  新增 MIME 编码、HTTP 响应规则/CONNECT、HTTP 服务器启动时一次 reset + 每请求 dump、
  CLI 每用例 reset、shadow 构建 SMTP 隔离（原程序邮件计数）测试；更新
  STATUS/ALIGNMENT。

- AST 契约（category 5）收敛到 0 个真实缺口（原 95）：C/C#/Kotlin/PHP/PowerShell 插件与
  Android 按目标不适用（N/A）；`wire` 二进制协议、batch 绑定、Rust 绑定剥离等 Rust 专属
  实现按 N/A 而不是匹配处理。JS/TS 新增 `.vue/.svelte/.astro` 脚本提取、工作区发现、导入/
  平台扫描、导出类/声明函数/本地类型、JSDoc、tsconfig 路径别名、类型形状与 npm→Go module
  对照表；Python 新增 dataclass 类型与 numba/Cython/JAX 识别；Java 新增 `Receiver`；
  MCP 新增 `prompts/list` 与 `prompts/get`；`map` 报告源单元变化数。新增对应单元测试。
  真实缺口归零：`from_tests::capture` 现在执行 `record --from-tests -- <command>` 的测试命令，
  通过 Python `sitecustomize` 导入钩子包裹导出函数，捕获变量参数和 helper 里的真实调用；
  不带命令时保留静态字面量解析作为回退。`profile::mostly_waits` 在 Python/Node 上按函数归属
  子进程等待（`childPct`），`go` 跳过大部分时间在等待的热点；Java 的 JFR 不暴露阻塞等待，
  在 `notes` 中明确说明，不伪造归因。新增 `TestCaptureRunsTestCommand`、
  `TestRecordFromTestsRunsCommand`、`TestProfilePythonChildWaits`、`TestProfileNodeChildWaits`
  等测试。
- 剩余 CLI 参数/JSON schema 对齐（item 2）：`analyze --json` 的 `units[]` 增加
  rust-anything 形状的 `id`/`package`/`files`/`loc`/`wave`/`status`/`bridge`/`platforms`/
  `internal_deps`/`workspace_deps`/`external_deps`/`direct_tests`/`fan_in`/`density`/
  `exports`/`bridgeable`/`notes`，同时保留 Go 的 `path`/`lang`/`lines`/`functions`/`kept`；
  `--whole-app --json` 后续收敛为把 `whole_app` 嵌入普通 analyze JSON（见本节第一条）。
  `bench`/`fuzz`/`report` 增加 `--resolve-from`/`--node-arg`（TS/JS 原程序；其他语言明确报错），
  `report` 增加 `--min-ms` 并生成 bench 卡片。`diff --json` 增加 `missing`，
  `missing`/`mismatches` 空时输出数组；`gate --json` 失败时退出 1，空 `checks` 输出数组。
  `record`/`diff`/`build`/`gate` 接受 rust-anything 的
  `--profile`/`--device`/`--abi`/`--api`/`--ndk`/`--jni-libs`/`--node-arg`，在 Go 目标上明确
  报错而不是“flag 未定义”或静默忽略。新增 golden schema 与不支持参数测试，更新
  README/STATUS/ALIGNMENT/CLI_FLOWS。
- 剩余 CLI 参数/JSON schema 对齐：`record --ignore-key-order` 把 `ignoreKeyOrder` 写入
  manifest，`--no-ignore-key-order` 明确报错（Go map 不保留 JSON 键顺序）；`record --module`、
  `--resolve-from`、`--node-arg` 在 TypeScript/JavaScript 单元上实现（导入构建产物、Node
  resolve 钩子、透传 node 参数），其他语言明确报错；`diff --ignore-key-order` 接受。
  `gate --json` 改为与 rust-anything 相同的 `{passed, checks}`；`analyze --json` 顶层
  `schema: rust-anything/analyze@1`、`target: "go"`、`start_here`；manifest 增加
  `target: "go"`；`diff --json` 使用 `total` 和 Rust 字段名。
  `setup --agent` 可重复/逗号分隔，覆盖配置前保存 `.golang-anything.bak`（`--no-backup`
  跳过）。新增 `internal/cli/schema_parity_test.go` 锁定 analyze/diff/gate/report/app/setup
  的 JSON 形状，并测试 `--module`/`--resolve-from`。更新 README/STATUS/ALIGNMENT/CLI_FLOWS。
- AST 契约（category 5）改为语义分类：解析前剥离 Rust/Go 注释、字符串、字符字面量与
  反引号模板，`#[cfg(test)]` 项单独列出并排除；字符串里的生成代码片段不再算作公共函数。
  函数分类为 name / semantic / adapted / not_applicable / internal / gap，并新增显式语义
  别名表（目标必须真实存在，stale 别名让 `--check` 失败）。`AST_CONTRACT.md` 增加分类计数、
  语义匹配、真实缺口、内部辅助和同名不同义表；新增 `scripts/test_ast_contract.py`（词法、
  归一化、分类、别名目标）并接入 CI，`--json` 提供机器可读报告。
- `app wire` 支持单元 handler 适配器：Go 单元用 `//golang-anything:handle <command>` 或
  `//golang-anything:route <METHOD> <path>` 声明稳定契约，`app wire` 扫描签名（CLI：
  `func(args []string, stdin io.Reader, stdout, stderr io.Writer) int`；HTTP：
  `func(w http.ResponseWriter, r *http.Request)`），生成真实分发并给 `go/app/go.mod`
  补 `require` + 本地 `replace`；没有适配器的入口继续保留 `wired_impl.go` 脚手架回退。
  `app lift` 报告适配器数量与 `scaffold` 状态，全部入口由适配器处理时报告纯 Go。
  新增 `internal/app/adapter_test.go`（CLI/HTTP 纯 Go、未适配命令保留 glue、签名校验）并
  更新 README/STATUS/ALIGNMENT/CLI_FLOWS。
- 单元 `record --pin-clock` / `--no-pin-clock` 扩展到 Node/JS/TS：`internal/pin` 通过
  `NODE_OPTIONS=--require` 预加载钩子（保留已有 `NODE_OPTIONS`），固定 `Date.now()`、
  无参数 `new Date()`/`Date()` 和 `Math.random()`；`record` 把 `pinClock` 写入
  `recorded-from.json`，再次录制和 `fuzz` 沿用，`diff` 继续把变量注入 Go 端口环境。
- `app record --pin-clock` / `--no-pin-clock` 支持 Node/JS/TS CLI：录制和回放通过
  `NODE_OPTIONS` 固定 Node 的时钟与随机数，保存到配置；`--no-pin-clock` 清除。Java、Ruby
  等其他单元/CLI 与 HTTP 录制明确报错，不静默忽略。
- 新增 Node 单元与整应用的确定性、回放、`--no-pin-clock`、`NODE_OPTIONS` 链式和
  不支持语言报错测试；更新 README/STATUS/ALIGNMENT/CLI_FLOWS/AST_CONTRACT。

## 0.17.0 — 2026-11-29

- 单元 `record --from-tests`：读取项目的 pytest `test_*.py` / `*_test.py`，把测试函数里
  对导出函数的纯字面量调用补进 `cases.jsonl`；期望值仍由原始程序产生。限制见 README。
- 单元 `record --pin-clock` / `--no-pin-clock`：Python 单元复用 `sitecustomize` 钩子固定
  挂钟、`datetime`/`date` 和 `random` 种子，把 `pinClock` 写进 `recorded-from.json`；
  再次录制和 `fuzz` 沿用保存值，`diff` 把变量注入 Go 端口环境。非 Python 与冲突标志明确报错。
- 抽出 `internal/pin`，供 `app record` 与单元 `record` 共用钩子、环境变量和 Python 判定；
  records 的 `Call` 支持关键字参数。
- 新增 `pyparse.HarvestTests` 与 `gotarget` 的 pin/from-tests 端到端测试。
- `app record` 默认扫描 `README.md` 与 `docs/**/*.md` 里的 shell 围栏示例，把调用被录制程序的命令
  加入用例，并按 argv/env 去重；`--no-docs` 关闭。带管道、重定向、命令连接、命令替换或变量/
  通配符展开的行跳过。
- `app record --pin-clock` / `--no-pin-clock`：Python CLI 录制固定挂钟、`datetime`/`date` 和
  `random` 默认种子，保存到配置并在回放时继续生效；非 Python 与 `--http` 明确报错。
- 新增 `internal/app` 的文档示例与固定时钟测试，CLI 增加对应标志与冲突校验。

## 0.16.0 — 2026-11-29

- 对齐 rust-anything effects：`app record --effects http|smtp`、`--effect-env`、
  `--effect-response`；CLI 与 HTTP 模式都记录出站 HTTP/SMTP，回放逐用例比较。
- `--db-reset` 在每个用例/服务器启动前运行；`--db-dump` 在每个用例/请求后追加状态并比较。
- `app record --float-tolerance/--float-file`：浮点容差逐行比较，`f32le/f64le` 文件逐值比较。
- `app front-door --library` 生成可导入的 Go 包；`fuzz --keep=all` 追加全部新用例。
- shadow 构建侧使用 HTTP+SMTP sink 且排除 DB 命令，原程序保持 live。
- `map --crates DIR` 额外扫描仓库外的端口目录。
- 新增 `scripts/ast_contract.py` 与 `AST_CONTRACT.md`；CI 检查 AST 映射同步。

## 0.15.0 — 2026-11-29

- `profile` 增加 Java JFR 热点提取；当前覆盖 Python/Node/Java。
- `bridge --batch`、HTTP `body_file`、shadow HTTP sink 保留。

## 0.14.0 — 2026-11-29

- `bridge --batch`：一次桥接多个单元，递归复用单单元逻辑。
- HTTP `body_file`、shadow HTTP sink、`env_remove` 保留。

## 0.13.0 — 2026-11-29

- HTTP 请求支持 `body_file`，用于二进制/大请求体。
- 整应用 shadow 构建出站 HTTP 走本地 sink；cases 支持 `env_remove`。

## 0.12.0 — 2026-11-29

- Shadow 构建侧增加本地 HTTP sink，避免真实 webhook 副作用。
- 整应用 cases 支持 `env_remove`。
- `app wire` 生成 glue 契约；`app lift` 严格模式与 pure Go 测试通过。

## 0.11.0 — 2026-11-29

- `app wire` 生成 `wired.go` 分发 + `wired_impl.go` glue，保留已有 wiring。
- `app lift` 严格模式可与 glue 配合报告纯 Go；测试覆盖 wire→glue→pure。
- 前门拒绝覆盖不同 main.go；空 cases/超时/仓库路径等继续严格。

## 0.10.0 — 2026-11-29

- 退出码对齐：操作/用法错误 2，检查失败 1；diff/fuzz/gate/doctor/go 等修正。
- HTTP 录制改为两遍并支持 normalizer；无 --fresh 时在原仓库运行。
- Shadow 差异只记录 path hash/形状，不再泄露具体值。
- 前门拒绝覆盖内容不同的 main.go（`--force` 可覆盖）。
- 空 cases、无效 `--case`、错误仓库路径、超时用例不再静默成功。
- 新增 `app record --no-args/--no-fresh`、`app replay --port`、`clean --force`、`setup --no-backup`。

## 0.9.0 — 2026-11-29

- `app lift` 增加严格模式：前门禁止回退；HTTP lift 也支持。
- `report` 增加 SVG 卡片。

## 0.8.0 — 2026-11-29

- 新增引导式 `go`：profile→bridge→record→gate；port.go 仍需用户/agent 实现。
- CLI 命令入口齐全；CLI parity 缺失降到 0（5 个目标不适用）。

## 0.7.0 — 2026-11-29

- 新增 `setup`：项目本地 claude/cursor/codex MCP 配置，支持 dry-run/remove。
- CLI parity 缺失降到 1（`go`）。

## 0.6.0 — 2026-11-29

- 新增 `profile`：Python cProfile / Node CPU profile 热点提取。
- `report`、`rules`、最小 `mcp` 继续完善；CLI parity 缺失降到 2（`go`、`setup`）。

## 0.5.0 — 2026-11-29

- 新增 `report`：Markdown 端口报告，可选 `--no-diff`。
- 新增 `rules`：维护 `RULES.md`，add/列出/去重。
- 新增最小 `mcp` stdio 服务：analyze/diff/gate/report/map/doctor。
- MCP、report、rules 进入 CLI parity 与流程图。

## 0.4.0 — 2026-11-29

- 新增 `app wire` 接线桩：生成命令/路由分发，前门构建后可回放。
- 新增 `build`、`clean` 顶层命令。
- 新增 `app lift` 回退率检查；当前 wire 为桩，报告非纯 Go 是正确结果。
- `portFiles`、`errorMessages`、TS `T[]`、数字语料、tests gate 修复继续保留。

## 0.3.0 — 2026-11-29

- 新增 HTTP Go 前门：反向代理到原程序，`app replay` 3/3。
- 新增 `app lift`：回放前门并统计回退率；当前没有 `wire` 时正确报告非纯 Go。
- 新增 `portFiles` 门禁作用域和 `errorMessages` 可选完整错误消息比较。
- 增加 MIT LICENSE、GitHub Actions 和 CHANGELOG。

## 0.2.0 — 2026-11-29

- 新增整应用 CLI/HTTP 黑盒能力：`analyze --whole-app`、`app record/replay/drift/shadow`、
  CLI `app front-door`。
- 新增 `portFiles` 门禁作用域和 `errorMessages` 可选完整错误消息比较。
- 修复 TypeScript `T[]` 在 token 拼接后被误判为不可桥接。
- 默认字符串语料加入数字、小数、前导零和日期形态。
- `tests` gate 不再把合理的 `.Skip(` 当成删除测试。
- 增加 MIT LICENSE 与 GitHub Actions 测试工作流。
- 补齐 HTTP 录制/回放、shadow 和整应用文档。

## 0.1.0

- 初始版本：analyze、bridge、record、diff、gate、bench、fuzz、map、doctor。
