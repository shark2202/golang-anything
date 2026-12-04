# 状态

哪些功能可用，以及最近一次如何检查。更新于 2026-12-04。

**已验证**：在本仓库自带的 fixture 上端到端跑通（analyze、bridge、record、diff、gate），
机器如下。

## 移植单元

| 语言 | 状态 | 最近一次运行 | 结果 |
| --- | --- | --- | --- |
| TypeScript/JavaScript | 已验证 | `testdata/ts/textkit/slug.ts`，macOS arm64，Node 24.21.0，Go 1.26.11 | 246/246 条用例，gate 通过 |
| Python | 已验证 | `testdata/python/textkit/slug.py`，macOS arm64，Python 3.9.6，Go 1.26.11 | 252/252 条用例，gate 通过 |
| Ruby | 已验证 | `testdata/ruby/textkit/slug.rb`，macOS arm64，Ruby 2.6.10，Go 1.26.11 | 251/251 条用例，gate 通过 |
| Java | 已验证 | `testdata/java/demo/src/main/java/com/example/TextKit.java`，macOS arm64，Homebrew OpenJDK 27，Go 1.26.11 | 299/299 条用例，gate 通过 |
| C# | 已验证 | `testdata/csharp/Slug.cs`，macOS arm64，.NET SDK 11.0.100，Go 1.26.11 | 406/406 条用例，gate 通过 |
| Swift | 已验证 | `testdata/swift/Slug.swift`，macOS arm64，Swift 6.4，Go 1.26.11 | 214/214 条用例，gate 通过 |
| 类/实例方法（Python/Java/TS） | 已验证 | `testdata/sub6/{python,java,ts}`，macOS arm64，Python 3.9.6、Node 24.21.0、OpenJDK 27，Go 1.26.11 | 原调用点逐字节一致；构造/实例方法/字段 property、字符串枚举、`dict[str,list]`/`Map<string,T[]>`/`List<String>`；句柄 release/finalizer/Cleaner 与同句柄并发 |

字符串语料与 rust-anything 的 `STRINGS` 对齐（含 `straße`、`İstanbul`、`ΣΊΣΥΦΟΣ`、
组合字符、BOM）；fixture 端口用 `golang.org/x/text/cases` 做完整 Unicode 大小写，
因为 Go 的 `strings.ToLower/Upper` 不做 final sigma 与 `ß -> SS`。
TypeScript 单元覆盖 Unicode 属性正则、默认参数、负 `maxLength` 的 `slice` 语义，以及
`RangeError`。Python 单元覆盖 Unicode 小写和 `isalnum`（重音、CJK、emoji 文本）、空白
切分、默认参数、负 `maxLength` 切片，以及 `ValueError`。Ruby 单元覆盖 YARD 类型、
`module_function`、负索引切片，以及 `ArgumentError`。Java 单元覆盖 UTF-16 字符串长度和
切片、`Character.isLetterOrDigit`、`Locale.ROOT` 小写、`List<String>` 结果、
`List<Integer>` 参数（泛型容器逐元素转换），以及 `IllegalArgumentException`。C# 单元覆盖
`int`/`string`/`List<int>`/`Dictionary<string,int>`/`int?`/`record Point`、省略的尾参
（驱动把默认值写回录制）、`ArgumentException`，以及 `bridge --kind c-shared` 的 P/Invoke 宿主
wrapper（`<namespace>.Rust`，保留原 static 方法签名）；
读时钟、读 mutable static 字段和非静态方法留在 C#；打印和原地修改参数会被录制并比较
（`post`/`stdout`/`args_after`）。Python/Java/TS/JS/Ruby 的驱动也记录这两个通道；
`TestPythonEffectsCatchWrongPort` 证明丢掉打印或原地修改的端口会被拒绝。

## 官方案例（real-world）

| 语言 | 案例 | 来源 | 记录用例 | 结果 |
| --- | --- | --- | ---: | --- |
| TypeScript/JavaScript | vercel/ms | commit `4ff48ce`，MIT | 240 | 240/240，gate 通过 |
| TypeScript/JavaScript | Fuse.js `relevance` | commit `edf2fb6`，Apache-2.0（源码已随 fixture） | 3,414 | 3,414/3,414，gate 通过（float 1e-15）；held-out 50 条新输入（seed 1）通过 |
| Python | CPython 3.13 `colorsys.py` | PSF-2.0 | 246 | 246/246，gate 通过 |
| Java | JDK 21 `Jdk.java` facade | rust-anything 官方案例 | 392 | 392/392，gate 通过 |

测试：`TestCSharpLoop` 覆盖 C# 的 bridge/record/diff/gate；`TestSwiftLoop` 覆盖 Swift 的顶层函数、optional/list/dict/throws 和 overflow trap；`TestOfficialVercelMS`、
`TestOfficialFuse`、`TestOfficialColorsys`、`TestOfficialJDK`；前三者同时运行 `bench --min-ms 10`。选择理由和复现命令见
[`testdata/real/README.md`](testdata/real/README.md)。

## 命令

| 命令 | 状态 | 说明 |
| --- | --- | --- |
| `analyze` | 已验证 | 四种 fixture；默认 Markdown；遍历读取 `.gitignore`/`.ignore`/`.git/info/exclude` 和 git 全局 exclude 文件（含仓库根到扫描目录的上层规则，不读仓库根以上的普通 `.gitignore`；全局文件只在仓库内生效，规则相对进程工作目录），被忽略文件会让警告说明计划为何为空；`record` 的 Java 源码扫描、`app` 的 `--fresh` 快照/文件变化、`record --from-tests` 的静态测试收集共用同一套规则；`--json` 顶层 `schema: rust-anything/analyze@1`、`language`、`summary`、`packages`、`units`、`start_here`、`dependencies`、`warnings`，并保留 Go 的 `target: go`/`root`；`units[]` 按源文件夹分组（与 rust-anything 相同），含 id/package/files/loc/wave/status/bridge/exports/bridgeable/notes 等字段；`file_units[]` 是逐文件兼容视图，保留 path/lang/lines/functions/kept；`loc` 是逻辑行，`lines` 是物理行；`bridge` 用 rust 枚举序列化名（pyo3/jni/fiddle/napi-rs/wasm-bindgen/keep-in-js），`wave`/`internal_deps`/`external_deps`/`fan_in`/`direct_tests` 由导入解析推导（TS/JS、Python、Java、Ruby、C#；其他语言为空）；`risks` 同时输出 rust 的 risk/severity/count/samples 和 Go 的 title/line/text，正则字面量只在真的需要 RE2 之外的特性时算 regex-syntax（变量模式算 dynamic-regex），并按 AST 语义计数（一行多个调用、跨行正则参数、Ruby `def` 记 dynamic-typing、TS 只把类型位置的函数/方法签名记回调，含泛型实参、约束、联合、元组、返回值与多行方法签名；字符串、模板/heredoc 与正则字面量内容不参与），新增日期解析、空引用、回调、数组参数、Java `hashCode`/regex import 等可测启发式；就绪度/优先级公式与 rust 一致；包名/源码根读取 package.json、pyproject/setup/setup.cfg（含单行 install_requires、optional-dependencies、extras_require、setuptools dynamic file/attr 列表、setup.py `open(...).splitlines()`，以及 flit/hatch/poetry dev 组/pdm 后端配置）、requirements.txt（含 `-r`）、pom/Gradle（忽略注释；支持 `libs.versions.toml` 版本目录、`bundles`（数组可跨行）/plugin 别名、`add(...)`、`group`/`name`、pom `${properties}`）、Gemfile/gemspec（区分开发依赖）；混合语言为每种未分析语言给出带数量的警告，Go 目标语言明确说明不解析；`--whole-app --json` 把 `whole_app` 嵌进普通 analyze JSON（与 rust-anything 的 Report.whole_app 同形，`dependencies[].go_module` 是 Go 扩展；入口保留清单/JSON 顺序（package.json bin 保留键顺序，代码入口按路径），pyproject 脚本支持带引号的名字，Electron 应用给出桌面外壳决定；决策 id/顺序/topic 与 rust 相同）；`--out/-o`；默认 `.` |
| `bridge` | 已验证 | 四种 fixture；状态外泄分析：读时钟/默认 locale/单例、mutable static 字段（或调用这样的函数）会留在源语言，理由沿调用链传播；bridge、analyze、profile 同一口径（`TestBridgeKeepsStateReadersAndCallers`、`TestAnalyzeJavaStateThroughCalls`、`TestExportsJudgedJavaStateChain`、`TestJavaStaticFieldContext`）；未标注的 `.js`/`.mjs` 在 bridge 前用兄弟 `.d.ts`、其次 JSDoc 补类型（与 analyze、profile 同一路径；`TestBridgeJSDocTypes`、`TestApplyJSDocTypesUntypedJS`、`TestExportsJudgedUsesJSDoc`）；`-o`、`--name`、`--keep name[:reason]`、`--force`、`--batch function:param`（生成 Go 包内的并行 `Run`/`Rank` 批处理类，manifest 写入 `batches`）、`--units`（Go 扩展：一次 bridge 多个单元，rust 用多次 bridge）、`--end-state replace|bindings|scaffold`（写 manifest 的 `end_state`）；生成的包能通过 `go build`；`--kind c-shared` 为 Python/Java/TS 生成 ctypes/JNA/ffi-napi wrapper 与 ABI 探针（S2），
C# 的 `gate` ABI 检查使用 dotnet 探针，C# 的 `--kind c-shared` 生成 P/Invoke wrapper（`wrapper/csharp/GolangAnything.cs`，`<namespace>.Rust` 保留原 static 签名）；`--kind wasm`（仅 TS/JS）生成 `wasm/`（`js && wasm`，syscall/js 暴露 GoCall/GoFree）与 `wrapper/wasm/` JS 门面，并构建 `.wasm`（S5）；类/枚举生成不透明句柄协议与保持原类 API 的 Python/Java/Node wrapper（S6），不支持继承/重载/静态/访问器/可变参数等时写入 `kept` |
| `record` | 已验证 | 四种 fixture；`--count 200`、`--inputs`、`--float-tolerance`（必须在 [0,1) 内）、`--allow-large-tolerance`（高于 1e-6 的容差必须点名）、`--runs`、`--timeout`；`--from-tests -- <command>` 执行 Python 或 TS/JS 测试：Python 用 `sitecustomize` 导入钩子捕获真实调用（变量、helper 里的调用也能捕获，`TestCaptureRunsTestCommand`/`TestRecordFromTestsRunsCommand`），TS/JS 给源文件追加捕获块并在结束后恢复（`TestRecordTSCapturesTestCalls`）；不带命令时 Python 退回读取 `test_*.py`/`*_test.py` 的字面量调用，TS/JS 明确要求测试命令；`--pin-clock`/`--no-pin-clock` 固定 Python（`sitecustomize`）或 Node/JS/TS（`NODE_OPTIONS=--require`）单元，把 `pinClock` 写入 `recorded-from.json`，重新录制和 `fuzz` 沿用；`--ignore-key-order` 把 `ignoreKeyOrder` 写入 manifest，`--no-ignore-key-order` 明确报错；`--module`/`--resolve-from`/`--node-arg` 只在 TS/JS 上实现（`TestRecordModuleImportsBuiltFile`、`TestRecordResolveFromNodeModules`），其他语言明确报错；`--profile`/`--device` 接受后明确报错（Go 无 Android 绑定）；展开 Python 默认参数与 TS/JS 自包含默认表达式（字面量、`-1`/`2*3`、数组/对象字面量、`Math.max(...)` 等确定性内置调用；`TestTSNonLiteralDefaultExpressions`），依赖原始模块/导入绑定、`undefined`、模板替换、`new`/`this`/`await` 的表达式不生成省略调用；报告通配；保存源码和用例指纹；录制里出现秘密环境变量的值（名字含 `*TOKEN*`/`*SECRET*` 等且值 ≥8 字符）时拒绝录制，删除新录制或恢复不含秘密的旧录制（`TestRecordRefusesEnvironmentSecrets`） |
| `diff` | 已验证 | 四种 fixture；246/246、252/252、251/251 和 299/299；默认 `.`；`--redact`、`--float-tolerance`+`--allow-large-tolerance`（与 record 相同的界：必须在 [0,1) 内，高于 1e-6 必须点名）、`--json`（rust 字段 `total`/`passed`/`failed`/`missing`/`mismatches`/`groups`/`stale_known`/`accepted`/`trend`；空 `missing`/`mismatches` 也输出数组；有 `port.go` 时 `trend` 记录最近几次修改的通过数；Go 端口缺少函数会先构建失败，`missing` 通常为空；`schema`/`skipped`/`sourceChanged`/`coverage`/`output` 是 Go 扩展）、`--ignore-key-order`、`--error-messages`；差异列表和汇总；回放时把 `pinClock` 的 `GOLANG_ANYTHING_NOW_MS`/`GOLANG_ANYTHING_SEED`/`TZ=UTC` 写进端口环境；`--profile`/`--device`/`--jni-libs`/`--module`/`--node-arg` 接受后明确报错 |
| `bench` | 已验证 | vercel/ms、colorsys、Jdk、Ruby fixture；`--min-ms 200`、`--resolve-from`/`--node-arg`（TS/JS 原程序；其他语言报错）、`--json`；JSON 是 rust 的 `BenchRow[]`（`fn`/`cases`/`original_ns`/`rust_ns`/`speedup`/`failing`），`origCalls`/`origTotalNs`/`goCalls`/`goTotalNs` 是 Go 扩展；回放录制用例标记 failing；叶子函数通常更慢 |
| `fuzz` | 已测试 | Python fixture；写者由 `.golang-anything/recording.lock` 互斥（flock / Windows 独占 CreateFile）；`--keep` 追加前拒绝含秘密环境变量值的用例（`TestKeepRefusesEnvironmentSecrets`），被中断的 `--keep` 留下的临时用例在下次 `record`/`fuzz`/`diff`/`gate` 读录制前自动恢复（`TestRecordingLockExcludesOtherWriters`、`TestGateRestoresInterruptedFuzzRecording`）；`--cases`、`--seed`、`--time`、`--keep`、`--keep=all`、`--resolve-from`/`--node-arg`（TS/JS 原程序；其他语言报错）、`--json`；JSON 与 rust 的 `FuzzOutcome` 同形（`seed`/`rounds` 轮数/`cases`/`passed`/`failed`/`missing`/`mismatches`/`kept`/`recording`），`schema` 与 `round_details` 是 Go 扩展；`TestFuzzKeep`/`TestFuzzKeepAll` 验证追加；官方案例在 gate 后跑 `fuzz --cases 40 --seed 1`（它抓到过 colorsys 的浮点结合顺序与 JDK 的 `ß` 大小写）；重新录制时沿用 `recorded-from.json` 的 `pinClock`（实现覆盖 Python 与 Node/JS/TS） |
| `gate` | 已验证 | 四种 fixture；默认 `.`；fmt/vet/build/test/回放/API/unsafe/panic/字面量/测试/录制/覆盖/体积检查；`--json` 输出 passed/failed/behavior/comparison/notes/checks；`--accept-known-diffs`/`--accept-smaller-recording`/`--accept-dropped`/`--held-out-cases`（默认 50，TS/JS；其他语言 skip）/`--held-out-seed`，c-shared 另有 `abi` 与 `pure`，wasm 另有 `wasm` 与 `pure`（Node 加载、错误映射、GoFree）；`--json` 输出 `{passed, checks}`（name/passed/detail/fix，与 rust 相同），失败退出 1，空 checks 也是数组；`--json-events`（每得出一个检查就输出一行 JSON，末行是 result，与 `--json` 互斥）、`--accept-known-diffs N`/`--accept-smaller-recording`（通过的 gate 写 `.golang-anything/gate-baseline.json`：录制缩水、或基线之后多出来的 known-diffs 没点名就失败）、`--node-arg` 接受后明确报错；防作弊由测试覆盖 |
| `map` | 已测试 | `analyze.Ports` 扫描已录制端口；`--crates DIR` 扫描仓库外端口；`--write` 写 `PORT_MAP.md`；`--check` 录制过期退出 1 |
| `doctor` | 已测试 | 查找 `go`、`python3`、`java`、`javac`；`--json` 输出 `{checks:[{name,status,required,detail,fix?}]}`（rust 同形），`path`/`version`/`ok` 是扩展 |
| `build` | 已验证 | `go build ./...`；`--json`；`--kind c-shared` 产出共享库/头文件；`--kind wasm` 用 `GOOS=js GOARCH=wasm` 产出 `.wasm` 和 `wasm_exec.cjs`；`--profile android`/`--abi`/`--api`/`--ndk`/`--jni-libs` 接受后明确报错（Go 无 Android/JNI 绑定） |
| `enable` | 已验证（S3/S5） | Python/Java c-shared 与 Node/TS c-shared\|wasm 单元：Python 写模块标记块并重绑函数；Node/TS 写块并重绑顶层函数声明（ESM 动态 import / CJS require，c-shared 走 `wrapper/node/`，WASM 走 `wrapper/wasm/`）；Java 在 `public static` 方法体写守卫并生成同包 JNA helper；`--only`/`--partial`/`--force` 与 rust 一致（默认先回放，不一致拒绝；`--only` 校验请求的函数，`--partial` 只启用全部匹配的函数）；调用点源码不改；`GOLANG_ANYTHING_MODE=old`/`GOLANG_ANYTHING_UNIT_<NAME>=original` 保留原实现，`mode=new` 把加载错误抛给调用方；重复运行只替换块/守卫；`--json`；`TestSubstitutabilityS3EnableDisable`/`S3JavaEnableDisable`/`S3NodeEnableDisable`/`S5WasmEnableDisable`、检查器 SUB4/SUB4-JAVA/SUB4-NODE/SUB4-WASM |
| `disable` | 已验证（S3/S5） | 删除标记块/方法守卫并核对 enable 前 SHA-256；字节级恢复；Java 同时删除 helper 和复制的共享库；WASM 端口核对 `.wasm`/`wasm_exec.cjs` 后同样恢复；未启用时不动文件；`--json`；`TestSubstitutabilityS5WasmEnableDisable`、检查器 SUB5-WASM |
| `shadow` | 已验证（S3/S5，单元级） | Python 模块、Node ESM/CJS 模块（c-shared 或 WASM 门面）、Java 同包 `<Class>Shadow.java` + JNA 回桥：原实现回答、Go 比较；差异只记录形状（类型/长度/键/路径），不记录值；`--out`/`--force`/`--json`；`GOLANG_ANYTHING_SHADOW_NATIVE` 可替换 native 验证分歧；`TestSubstitutabilityS3UnitShadow`/`S3JavaUnitShadow`/`S3NodeUnitShadow`/`S5WasmUnitShadow`、检查器 SUB6/SUB6-JAVA/SUB6-NODE/SUB6-WASM |
| `package` | 已验证（S4/S5） | `package <port> --target DIR` 把 c-shared 库/头文件和 Python ctypes、Java JNA、Node ffi-napi wrapper 安装到显式宿主项目；`--kind wasm` 端口把 `.wasm`、`wasm_exec.cjs` 和 JS wrapper 装回原单元路径；安装前宿主 ABI/WASM 探针，安装后用 `cases.jsonl` 回放（键顺序/空白不参与），调用点不改；缺库、坏 ABI、缺录制或回放不一致非零；`--dry-run`/`--json`；`TestSubstitutabilityS4*`/`S5Package`、检查器 SUB7/SUB7-WASM |
| `clean` | 已验证 | 删除 `.golang-anything`；`--dry-run`、`--json` |
| `report` | 已验证 | Markdown+SVG+bench 卡片；`--min-ms`、`--resolve-from`/`--node-arg`（TS/JS 原程序）、`--no-diff`、`--json`；无 bench 时用 `BuildReport` 包装 |
| `rules` | 已验证 | `RULES.md` add/列出/去重；`--json` 同时输出 `file`/`skipped`（rust 同形） |
| `obligations` | 部分实现 | 账本/证据/standing/waive/attest/bind 已实现，写 `go/OBLIGATIONS.json`、`go/OBLIGATIONS.evidence.json`、`go/obligations-decisions.toml`、`go/obligations-bindings.toml` 与 `go/DECISIONS.md`；export 从源码完整读取，命令/flag/路由同时读取 TS/JS 与 Python 的常见声明（commander/yargs 的 command/option/new Command/Option/options 对象与 alias、NestJS 控制器/方法、Fastify route({method,url})、argparse/optparse 全部别名与 subparser、`sys.argv` 手工读取记 site（parser 消费的变量与 argv[0] 除外）、click/typer（含 typer 函数参数）、express route 链/路径数组（无 handler 的路由形状调用不算路由）/use 前缀、koa-router new Router/prefix/routes、Hono basePath/route、Fastify 同文件插件 register prefix、FastAPI/Flask Blueprint/APIRouter 前缀（跨行注册、构造与注册顺序无关；非字面量前缀记 site）/shorthand/add_url_rule/api_route、Starlette Route/Mount、aiohttp add_get/add_route/web.*、Django path 生成 ANY 路由（跨行调用也读）、re_path/url 的正则路径记 site、include 跨文件前缀组合（mount 路径本身不是路由；找不到、匹配多个文件或成环的 include 记 site）、env（process/Bun/import.meta/Deno 的字面量读取，Vite 常量不计；process.env 解构与 env 别名记 site）/setdefault）并与整应用录制合并，源码里无法命名的形式记为 unresolved（家族 partial，不能 attest）；env 从源码读取，error-path 从源码扫描 raise/throw 并用录制失败用例作证据；`--check/--write/--json/--evidence` 与 rust 同形；前门在 `GOLANG_ANYTHING_FALLBACK_JOURNAL` / `RUST_ANYTHING_FALLBACK_JOURNAL` 指向的文件里写 cli/http 回退行，`obligations fallbacks` 分类为 refused/recorded/registry/outside/unreadable，`--write` 存到 `go/obligations-fallbacks.jsonl`，`--inputs` 写 app record 输入；`app lift` 现在要求义务账本 standing（含未解释的 fallback） |
| `mcp` | 已验证 | stdio initialize（协议版本协商 2025-06-18/2025-03-26/2024-11-05）/tools/list/tools/call/prompts/list/prompts/get；31 个工具与 rust 同名、同参数、同 title/annotations（analyze/bridge/refresh/record/build/diff/profile/go/enable/disable/report/bench/fuzz/shadow/map/log/rules/package/gate/selftest/obligations/obligations_check/obligations_fallbacks/app_*/new/spec_check），外加 Go 的 doctor；工具调用映射到同一条 CLI（`mcpCall`），不另有一套语义；prompts 为 port_unit/port_whole_app |
| `profile` | 已验证 | Python cProfile / Node CPU profile / Java JFR / Ruby TracePoint；`--timeout`、`--lang`（python/node/java/ruby）、`--json`；Ruby tracer 只追踪主线程并在 `notes` 说明 |
| `setup` | 已验证 | 项目本地 `.mcp.json` / `.codex/config.toml`，并为 claude/codex 写项目本地 workflow skill（`SKILL.md`、`whole-app.md`、`new-app.md` 与 `languages/*.md`；Cursor 不读 skill）；`--agent` 可重复/逗号分隔；`--dry-run`、`--remove`；覆盖前写 `.golang-anything.bak`，`--no-backup` 跳过；JSON 同时输出 `command`/`changes`/`dry_run` 与 `skill`/`skill_action`（rust 同形） |
| `log` | 已验证 | 读取 `go/audit.jsonl`：time/command/change/unit/crate/crate_dir/functions/files/forced/selection/skipped_gate/cases/gate/routes/units/version/commit/notes，与 rust 的 `rust/audit.jsonl` 同字段；enable/disable/gate/app wire/app lift 写入；`--json` 带 schema |
| `selftest` | 已测试 | go/gofmt、checked-in schema 编译、MCP prompts；Python 与 TS/JS 各一套内置 fixture（Python `add`/`shout`/`half`，TS `shout`/`grade`/`half`；TS 的 held-out 固定 seed=1）。植入矩阵：**caught 30 / known-gap 4 / passed 8（42 行）**。TS 的 `differs-outside-recording` 与 `marked-legacy-recording` 由 `gate --held-out` 真正抓住；Python 侧按 rust 的期望记为 Gap（无 held-out）；`prints-extra-output` 两种语言都是 rust 同样的已知缺口。确定性清单见 SELFTEST_MATRIX.md；`--lang/--only/--keep/--strict/--json`；缺运行时记 skipped，不假通过 |
| `new` | 已验证 | 空目录写 go.mod/main.go、spec/SPEC.md、spec/RULES.md、spec/cases（hello 示例）与 .gitignore；spec check 可立即运行 |
| `spec` | 已验证 | `approve` 记录每条用例哈希；`check` 构建并回放用例，done 要求全部批准且通过、无未决问题，且 fmt(gofmt)/vet(clippy 对应)/unsafe/placeholders 检查通过 |
| `go` | 已验证（引导式） | profile→bridge→record→gate；`--min-cases`（默认 20：不抛错的录制用例少于它就停下并说清差多少，不再往下 gate）；port.go 需实现后重跑 gate |
| `analyze --whole-app` | 已验证 | 临时 Python CLI fixture；入口/依赖/分批/决策；作为 `whole_app` 字段嵌入普通 analyze JSON，依赖按对照表行合并并给出 `crates`/`fit`/`note`（Go 扩展 `go_module`）；Go 仓库读取 go.mod、`cmd/` 与 `func main`；没有包时 shape=library 给根入口是 Go 扩展 |
| `app` | 已验证 | CLI/HTTP 整应用闭环；子命令见下（record/replay/drift/front-door/shadow/wire/lift） |
| `app record` | 已验证 | CLI：7 条；HTTP：3 条（`--http --ready`）；effects http/smtp、effect-env/response、db-reset/dump、float-tolerance/float-file；sink 响应按 RFC 9110（204/205/304/HEAD 无正文/长度，CONNECT 记录并 502），SMTP MIME 解码移植 Rust（RFC 2047/2231、重复参数、非法 UTF-8 lossy），DATA 非法 UTF-8 中止会话；sink 环境同时提供 `GOLANG_ANYTHING_*`/`RUST_ANYTHING_*` 与大小写代理变量（`HTTPS_PROXY`/`NO_PROXY` 为文档化的 Go 超集），`--effect-env` 接受空变量名（Windows env dedup 有测试），DB 失败文本为 Rust 英文（含 XCPU/XFSZ/VTALRM/PROF/SYS/IO 与 Linux PWR/STKFLT 等信号名、core dump 后缀、shell 启动错误与 `RUST_ANYTHING_COMMAND_TIMEOUT` 超时文本）；Windows env dedup 测试由 `windows` CI job 运行；`--sandbox`；仓库内 Markdown 与 .sh 示例扫描（`--no-docs`、去重）；HTTP 录制扫描 README/docs 与 .sh 的本机 curl（外部主机/未知选项跳过，CLI 打印）；Python 与 Node/JS/TS CLI `--pin-clock`/`--no-pin-clock`（保存到配置，回放沿用） |
| `app replay` | 已验证 | CLI 7/7；HTTP 3/3；Go 前门 7/7；比较 effects 与浮点容差 |
| `app front-door` | 已验证 | CLI 7/7；HTTP 反向代理前门 3/3；`--library` 生成可构建库包；`--json` 的 `commands`/`flags` 从成功用例推断（rust 的 `infer_cli`） |
| `app drift` | 已验证 | CLI 原始 7/7 + Go 构建 7/7；HTTP 可复用 replay；CLI 文档新增、未录制的示例与 HTTP 文档新增、未录制的本机 curl 列入 `new` 并让退出码为 1 |
| `app shadow` | 已验证 | HTTP 3 个请求，客户端收到原程序原始响应字节（含 date/server/etag 等比较跳过的头），0 差异；客户端 Host 转给原程序与构建，客户端请求按原始字节转发（请求行/头顺序/大小写/重复头/正文，以及 chunked 的 chunk-size/扩展/trailer 分帧；分帧无法识别时才重建）；构建出站 HTTP/SMTP 走本地 sink，原程序保持 live；邮件计数测试证明构建不会发到原程序的 SMTP 服务器 |
| `app lift` | 已验证 | 普通/严格回放；报告适配器数量与 scaffold；全部入口由单元适配器处理时可报告纯 Go；HTTP lift 已支持 |
| `app wire` | 已验证 | 扫描 `//golang-anything:handle|route` 适配器生成真实分发并补 go.mod replace；无适配器入口保留 wired_impl.go glue；构建并回放 7/7 |

## 对齐检查

基准：**rust-anything 5.1.1**，commit `5d5d3fe5`（`origin/main`；见 `ALIGNMENT_BASE.md`）。同一份代码对照
rust-anything 5.0.1（`main`，`6617916`）时三项缺口都是 0 —— 本仓库已完全对齐 5.0.1；
下面的数字是 5.1.1 的差距。基准与复现命令见 [ALIGNMENT_BASE.md](ALIGNMENT_BASE.md)。

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| CLI 命令/参数/默认值/位置参数 | `python3 scripts/cli_parity.py --json` | 34 个入口：缺失命令 0、缺失参数 0、默认值不一致 0、位置参数不一致 0；`refresh` 等 3 个参数按目标模型标 N/A |
| JSON schema | `python3 scripts/schema_parity.py --json` | 15 个契约，缺口 0 |
| AST 映射 | `python3 scripts/ast_contract.py --check` | 真实缺口 0 |
| 汇总 | `python3 scripts/alignment_check.py` | PASS |

## gate 检查

| 检查 | 证明什么 |
| --- | --- |
| `fmt` | `gofmt -l` 没有输出 |
| `vet` | `go vet ./...` 通过 |
| `build` | `go build ./...` 通过 |
| `test` | `go test ./...` 通过 |
| `behavior` | 每一条录制用例都匹配 |
| `api` | 每个可桥接源函数都有 Go 函数，且参数/返回类型与原始签名一致 |
| `unsafe` | 没有 `unsafe`、`import "C"`、`//go:linkname` 或 `//go:noescape` |
| `spawns` | 端口不启动其它程序（Go AST：os/exec.Command、os.StartProcess、syscall.Exec/ForkExec/Syscall/RawSyscall/Syscall6 含 SYS_EXECVE/SYS_FORK、x/sys/unix.Exec/Execve/ForkExec）；原程序源码（剥掉注释/字符串后）也启动进程时，端口文件任一行 `// SPAWNS:` 即可放行该文件；`exec.Command` 当函数值使用、`const e = syscall.SYS_EXECVE` 再传给 Syscall、或端口源码解析失败时，检查输出「无法解析的间接引用，需人工确认」并失败（不静默通过） |
| `panic` | 原始程序返回错误处没有 `panic`、`log.Fatal` 或 `os.Exit`，除非标记 `// INFALLIBLE: <原因>` |
| `literals` | 端口中硬编码的录制值少于三个；没有提到录制文件；`// recorded-literal: <原因>` 可放行一个 |
| `tests` | 测试或断言数量不少于上次通过时，忽略数量不多于上次 |
| `recording` | `cases.jsonl` 没有被编辑或删除，原始程序在录制后没有变化 |
| `coverage` | 报告录制用例覆盖原程序的行数（Node V8 与 Python；只报告，不因此失败） |
| `size` | 端口行数不超过原始程序的 3 倍加 50；`portFiles` 可限定作用域 |

## 测试

`go test ./...` 覆盖：

- `internal/model`：方言、Python/Java/TS 类型映射（含 token 空白的 `T[]`）、Go 类型、命名。
- `internal/tsparse`：纯 Go tree-sitter 适配层（python/java/typescript/javascript/tsx）；
  顶层函数、类、参数/返回类型、默认值、装饰器、导出清单、导入与语法错误。
- `internal/pyparse`：导出、`__all__`、注解、默认值、异步、生成器、可变参数、仅关键字
  参数、风险；发现与签名来自 tree-sitter，语法错误时退回原行扫描器。
- `internal/javaparse`：public static 方法、数组、泛型、可变参数、`throws`、保留方法
  （实例方法、重载）、嵌套/私有方法、风险；发现与签名来自 tree-sitter，语法错误时退回原 token 扫描器。
- `internal/cases`：标记、通配、浮点容差、容器、用例生成、去重、数字/日期字符串语料。
- `internal/gotarget`：生成的包能构建；保留函数不写出；`--force`。
- `internal/switchunit`：enable 块插入/删除字节级往返（含 main guard、无末尾换行、
  重复 enable 只留一个块）、kill switch 名称；Node 标记块与 Java 方法守卫的往返；
  `internal/cli` 的 S3/S5 端到端测试覆盖 Python/Java/Node c-shared 与 Node/TS WASM
  的 enable 走 Go、kill switch、disable SHA-256 恢复、单元 shadow 的原实现回答/形状
  差异。
- `internal/app`：整应用 CLI/HTTP 的录制、回放、Go 前门、漂移检测、HTTP shadow；语义陷阱、文件变化、失败路径；
  effects HTTP/SMTP sink、effect-response、db-reset/dump、浮点容差与 `f32le/f64le` 文件、`--library` 前门；
  HTTP sink 响应规则/CONNECT、MIME 编码（RFC 2047/2231、非法 UTF-8、Latin-1）、DB reset/dump 粒度（含 sh/cmd 读词、here-document/注释）与 shadow 隔离测试；
  README/docs 示例扫描与去重、`--no-docs`、Python CLI 固定时钟（时间/日期/默认随机种子及回放）；
  `app wire` 单元适配器契约（CLI/HTTP 纯 Go、未适配命令保留脚手架、签名/路由校验）与 `app lift` 报告。
- `internal/analyze`：分组单元、依赖/包元数据、逻辑 LOC、就绪度/优先级、混合语言警告；
  `.gitignore`/`.ignore` 集成（被忽略文件警告、编译产物警告）；manifest 解析
  （requirements 引用、Gradle 注释与版本目录/`bundles`/plugin 别名/`add(...)`/`group`/`name`、pom `${properties}`、
  Ruby 开发依赖、setup.cfg 单行/多行/extras、PEP 503 名称、带引号的 poetry 键、pyproject optional/dynamic）；风险目录与
  未闭合字符串/注释的解析启发式；风险按 AST 节点计数（跨行调用、Ruby def、TS 类型回调），正则字面量按 RE2 特性判定。
- `internal/risks`：regex-syntax 与大小写折叠判定的共享实现。
- `internal/walk`：gitignore 语义（嵌套、negation、目录规则、`**`、字符类）、仓库上层规则、
  全局 exclude（仅在仓库内生效，规则相对进程工作目录）、隐藏文件、`.ignore`、`WalkAll` 与 `IgnoredFiles` 计数。
- `internal/wholeapp`：入口（清单/JSON 顺序、package.json bin 键顺序、带引号的 pyproject 脚本）、依赖（按对照表行合并）、
  分批、决策（含 Electron 桌面外壳）的静态计划；嵌入 analyze JSON 的 `whole_app`。
- `internal/cli`：端到端闭环（Python、Java、TS/JS、Ruby）；四个官方案例；桩失败；gate
  防作弊（三个硬编码录制字面量、`panic`、`unsafe`、删除测试、编辑录制、弱化 API 签名）；
  `gate --json` 的 `behavior.matched/total` 与 `comparison.known_diffs` 由真实回放固定；
  `log` 的 enable/disable/app wire/app lift 逐命令写入并断言（含 `app lift` 的 `units`）。

没有 `node`、`ruby`、可运行的 JDK、可运行的 .NET SDK，或 JDK 不在 `PATH` 与
`/opt/homebrew/opt/openjdk/bin` 时，对应闭环跳过；也没有可运行的 `python3`/`python` 时
Python 闭环跳过。C、Kotlin、PHP、PowerShell 适配器尚未实现；`--lang` 接受名字但会明确
报“尚不支持”。C# 的 record/bench 使用 `proc.FindDotnet`（`GOLANG_ANYTHING_DOTNET` → PATH 上的
`dotnet` → `/usr/local/share/dotnet`、`/opt/homebrew/share/dotnet`、`~/.dotnet`），
`--dotnet` 可显式指定。

## 平台 CI

`.github/workflows/test.yml` 在 Linux、macOS 和 Windows 上运行：

- Linux：`go test ./...`、Python 脚本自检、流程图/AST/一致性检查。
- macOS：完整 `go test ./...`，加官方案例和 substitutability 冒烟；Python、Node、
  JDK 和 C 编译器都可用，所以 c-shared 与 WASM 回桥实际构建并回放，只有缺少
  JNA/ffi-napi 的宿主跳过。
- Windows：编译全部包和测试，运行可移植包、官方案例、substitutability 冒烟，
  以及 `TestRelativePortDir`（相对端口路径下的 record/diff/bench/fuzz 和
  c-shared/WASM 构建）。MinGW 不在默认镜像里时先安装并写进 `go env CC`；
  ffi-napi、JNA 和 Ruby 缺失时对应测试跳过而不是失败。

Python 发现统一走 `proc.FindPython`（`GOLANG_ANYTHING_PYTHON` → `python3` → `python`），
测试不再硬编码 `python3`，所以 Windows 官方安装也能真正运行而不是静默跳过。c-shared 与
WASM 构建在运行 `go build -o` 前把端口目录变成绝对路径，避免相对端口路径被以端口为
工作目录的子进程再解析一次。

## 当前语言覆盖

Python、Java、JS/TS、C#、Swift 的 analyze/bridge/record/diff/gate 已对齐并通过测试；边界见
`LANGUAGE_ALIGNMENT.md`。Ruby 额外保留；其他语言不在当前目标。C# 不支持实例类、自定义
record/class 参数、c-shared 宿主 wrapper、switch/shadow、package 和 held-out 输入。

Rust→Go 的 AST 契约真实缺口从 95 降到 0：`from_tests::capture` 现在会执行测试命令并通过
Python 导入钩子捕获真实调用（无命令时保留保守的字面量静态解析）；`profile::mostly_waits`
在 Python/Node 上按函数归属子进程等待，Java 的 JFR 无法暴露阻塞等待，在 `notes` 中明确说明。
C/Kotlin/PHP/PowerShell 插件与 Android 按目标不适用处理，不计缺口；C# 已有源语言插件。JS/TS 侧新增 SFC
`<script>` 提取、导入/平台扫描、导出类与本地类型、JSDoc、tsconfig 路径别名、npm 包 →
Go module 对照表；Python 新增 dataclass 类型与 numba/Cython/JAX 装饰器识别；Java 新增
声明类/方法名拆分的 `Receiver`。

## 对齐验收

对齐分五层：不变量、功能契约、静态/AST、行为等价、工程运营。完整标准见
`ALIGNMENT_SPEC.md`；组件图/架构图见 `ARCHITECTURE.md`；CLI 静态缺失见 `CLI_PARITY.md`；
Rust→Go 的 AST 映射与缺口见 `AST_CONTRACT.md`（`scripts/ast_contract.py` 生成）。

## 不变量维护

`INVARIANTS.md` 列出 rust-anything 与 golang-anything 的共同不变量、整应用不变量、
允许差异和当前未满足项。新增/修改 CLI 或门禁时必须同步更新。

## CLI 流程图维护

`CLI_FLOWS.md` 由 `scripts/cli_flows.py` 生成，覆盖 23 个顶层命令、7 个 `app` 子命令和
`help/version` 的逻辑流程、交互序列与 golang-anything 状态。CI/本地可用：

```sh
python3 scripts/cli_flows.py --check
```

## 退出码与整应用修复

- 操作/用法错误统一 2；检查失败 1（diff/fuzz/gate/doctor/go/app drift）。`diff` 的端口构建/驱动失败是 2，
  有差异、原始程序变化或 known-diffs 过期是 1；`gate --json` 失败退出 1；`app drift` 在原程序变化、
  构建差异或文档新增未录制示例时退出 1。
- HTTP 录制两遍去噪并应用 normalizer；无 `--fresh` 时原程序在仓库目录运行。
- Shadow 只记录 path hash 和形状；前门默认拒绝覆盖不同 main.go。
- 空 cases/无效 `--case`/错误仓库路径/超时用例不再静默成功。

## 平台证据

- macOS：Acceptance 11/11、Substitutability 32/32
- Linux Docker（Node 22 + JNA + Go/JDK/Python/Ruby，`--privileged`）：`scripts/docker-verify.sh` 端到端 rc=0，Acceptance 11/11、Substitutability 32/32
- Windows：GitHub Actions `windows` job 全绿（gofmt/vet/compile、portable smoke、官方与替换 smoke）
- GitHub Actions：Ubuntu / macOS / Windows 三 job 全绿（run `47020739147`，`73a62f8`；`47013876773`，`f25cd28`，2026-12-03）

## 尚未覆盖

全局 agent 注册、`go` 的自动 port.go 编写。S2 已为 Java/Node 生成
JNA/ffi-napi 原生宿主 wrapper，并用 `testdata/sub2/{java,ts}` 各回放 202/158 条用例
（SUB1/2/3-JAVA、SUB1/2/3-NODE PASS；`TestSubstitutabilityS2JavaHost`/
`TestSubstitutabilityS2NodeHost`）。S3 的 `enable`/`disable`/单元级 `shadow` 已覆盖
Python、Java 和 Node c-shared 单元：检查器 SUB4/5/6 与 SUB4/5/6-JAVA/NODE PASS，
`TestSubstitutabilityS3{Java,Node}*` 保留运行证据。S4 的 `package` 已覆盖
Python/Java/Node c-shared 单元：安装前后验证 ABI 与录制用例回放，缺库/坏 ABI 非零；
gate 的 `pure` 检查证明 `port.go` 仍无 cgo/unsafe（SUB7/SUB8 PASS，
`TestSubstitutabilityS4*`）。S5 的 WASM 后端已覆盖 TS/JS：`bridge --kind wasm`
生成 `js && wasm` 的 syscall/js 回桥和保持原模块路径的 JS wrapper（不需要
ffi-napi），`build --kind wasm` 产出 `.wasm`/`wasm_exec.cjs`，`gate` 的 `wasm`/`pure`
检查和 `package` 安装回放通过（SUB1/2/3/7/8-WASM PASS，
`TestSubstitutabilityS5*`）。S3 的 `enable`/`disable`/单元级 `shadow` 也覆盖 WASM
（Node/TS）：门面在 `wrapper/wasm/`，与 c-shared 的 `wrapper/node/` 并列，调用点
同样不改；检查器 SUB4/5/6-WASM PASS。`app shadow` 仍是整应用 HTTP 影子。单元 `record` 的
Python 与 Node/JS/TS `--pin-clock`/`--no-pin-clock` 已覆盖；`--from-tests` 执行测试命令时支持 Python（`sitecustomize` 导入钩子）与 TS/JS（源文件捕获块），
Python 另保留不执行测试的静态字面量解析作为无命令回退。`--sandbox` 的 macOS `sandbox-exec` 与 Linux `bwrap`
分支都已实测（Linux 在 `--privileged` 容器内；默认容器权限拒绝 user namespace，属运行环境限制）。
CI 用 `scripts/check_skips.py` 统计 `go test -json` 的 skip：白名单在 `scripts/skip_allow.txt`，
sandbox 测试故意不在白名单里。effects 的 `sh`/`sleep` 测试与 “Windows launch errors” 测试按平台
skip，这两类 Windows 行为不在验证范围。Unicode 大小写：JS/Python/Java 的 `toLowerCase`/`toUpperCase` 在 `İ`、希腊词尾 sigma、`ß` 上与 Go 的
`strings.ToLower/ToUpper` 不同；录制语料已补这些输入，fixture 端口改用 `golang.org/x/text/cases`
（见 `LANGUAGE_ALIGNMENT.md`）。`profile` 的 Python/Node 子进程等待归属已覆盖，Java 的 JFR 无法归属，结果里明确标注。
`app record` 的文档示例扫描与
Python/Node CLI `--pin-clock` 也已覆盖；`--pin-clock` 不覆盖 HTTP 录制、Java/Ruby 等其他单元、
`time.monotonic`、`os.urandom`/`secrets`/`uuid`、`random.Random()` 实例、Node 的
`Date.parse`/定时器/`performance.now`/`crypto`（见 README）。
完整差距和逐包对照见
[ALIGNMENT.md](ALIGNMENT.md)，Rust→Go 的 name/语义/真实缺口分类见
[AST_CONTRACT.md](AST_CONTRACT.md)，已知边界见 [README.md](README.md)。
