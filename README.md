# golang-anything

把 Python、Java、C# 和 Swift 翻译成 Go，并用录制行为证明端口仍然一致。

`golang-anything` 遵循与 [rust-anything](https://github.com/erkamyaman/rust-anything) 相同的原则：
原始程序始终是事实来源。`record` 在生成或指定的边界输入上运行原始程序，保存每次调用返回或
抛出的结果；`diff` 用 Go 端口回放每一条用例；`gate` 是完成定义。只要还有一条录制用例不
匹配，就不能声称移植完成。

Go 端口保留原始程序的函数、参数和错误形状，因此 `diff` 能逐函数比较，调用方可以无感切换。

## 状态

| 源语言 | 状态 | 最近一次运行 | 结果 |
| --- | --- | --- | --- |
| TypeScript/JavaScript | 已验证 | `testdata/ts/textkit/slug.ts`（Node 24.21，macOS arm64） | 246/246 条用例，gate 通过 |
| Python | 已验证 | `testdata/python/textkit/slug.py`（Python 3.9.6，macOS arm64） | 252/252 条用例，gate 通过 |
| Ruby | 已验证 | `testdata/ruby/textkit/slug.rb`（Ruby 2.6.10，macOS arm64） | 251/251 条用例，gate 通过 |
| Java | 已验证 | `testdata/java/.../TextKit.java`（OpenJDK 27，macOS arm64） | 299/299 条用例，gate 通过 |
| C# | 已验证 | `testdata/csharp/Slug.cs`（.NET SDK 11.0.100，macOS arm64） | 406/406 条用例，gate 通过 |
| Swift | 已验证 | `testdata/swift/Slug.swift`（Swift 6.4，macOS arm64） | 214/214 条用例，gate 通过 |
| Whole-app CLI | 已验证 | 临时 Python CLI fixture | 7/7 录制/回放，Go 前门 7/7，drift 通过 |
| Whole-app HTTP | 已验证 | 临时 Python HTTP fixture | 3/3 录制/回放、HTTP 前门 3/3、shadow 3 请求 0 差异 |

**当前目标语言：TypeScript/JavaScript、Python、Java、C#、Swift。** Ruby 作为额外适配器保留；
C、Kotlin、PHP、PowerShell 不在当前目标，`--lang` 接受名字但会明确报“尚不支持”。

C# 单元是 public 类（或 record/struct）的 **public static 方法**，与 rust-anything 的
C# 插件同口径：实例方法、泛型、async、`ref`/`out`/`in`、`params`、委托、元组、`decimal`、
`char` 留在 C#，并在 `kept` 里说明原因。public record 和普通类按 rust-anything 的形状规则
（public、无继承、无带参构造、只有带 get/set 的自动属性、无 public 字段）作为 JSON 对象
`map[string]any` 跨桥；字段类型无法承载、声明重复或递归时留在 C#。`record` 需要 .NET SDK（`dotnet`，可用 `--dotnet` 指定；不在 PATH 时还会尝试
`/usr/local/share/dotnet`、`/opt/homebrew/share/dotnet` 和 `~/.dotnet`），
它把单元所在项目目录下的 `.cs`（跳过 `bin`/`obj` 与子项目）和项目的
`PackageReference`/`ProjectReference` 编进一个临时控制台驱动（缺少的设置从
`Directory.Build.props` 继承，没有 `Version` 的包从 `Directory.Packages.props` 取版本），
再用反射调用导出的静态方法；省略的尾参按 C#
默认值写回录制，因此 Go 端口收到的是原程序实际使用的那组参数。Swift 单元是顶层函数：`String`、整数、`Double`/`Float`、`Bool`、optional、数组和
`[String: T]` 字典可桥接；`throws` 的错误按类型比较，`Int` 溢出等 trap 记成 `trap: ...`，
端口返回同类型错误即可匹配。默认参数、泛型、async、`inout`、闭包、`Set`、`Character`、
Foundation 类型和自定义类型留在 Swift，并在 `kept` 里说明。`record` 需要 `swiftc`；每个
用例在独立进程里运行，一条 trap 不会带走后面的用例。Swift 只支持纯 Go 端口，不生成宿主
wrapper，也没有 bench/profile/coverage。

C# 既可生成纯 Go 端口，也可
`bridge --kind c-shared` 生成 `wrapper/csharp/GolangAnything.cs`：原类的 public static 方法保留
在 `<namespace>.Rust` 下，通过 P/Invoke 调用 GoCall/GoFree（设置 `GOLANG_ANYTHING_LIB` 或把共享库
放在程序目录旁）。`enable`/`disable`/`shadow`、`package` 宿主安装、`--batch` 与 held-out 输入
不适用于 C#。错误按
.NET 的完整类型名记录（如 `System.ArgumentException`，嵌套类型用 `+`），与 rust-anything
的 C# 插件一致。所有支持语言的录用例都带 `post`：`diff` 比较调用写出的标准输出和调用后的参数（列表、
map 或 record 被改成另一组值），因此只返回值、却丢掉打印或原地修改的端口会被拒绝。
Python/TS/Java/Ruby/C# 的驱动都会截获输出并重新编码调用后的参数。孤立代理项按 `{"$utf16":[...]}` 录制，`diff` 会报差异而不是跳过（Go 字符串
放不下它，需要 known-diffs 才能接受）。`analyze` 读取
`.csproj` 的 AssemblyName、运行时 `PackageReference` 与 `ProjectReference`，并把
`using` 命名空间解析到仓库内单元。

`analyze`、`bridge`、`record`、`diff`、`gate`、`map` 对当前目标语言都可用；`record` 和
`diff` 需要源语言运行时（`node`、`python3`、可运行的 JDK，或 C# 的 .NET SDK）；`analyze`
和 `bridge` 是纯 Go，无需运行时。

当前目标的 CLI 已对齐：默认位置参数 `.`、`--out/-o`、`--name`、`--keep`、`--count`
（默认 200）、`--inputs`、`--float-tolerance`、`diff --redact/--json`、
`map --write/--check`、`doctor --json`，`analyze` 默认输出 Markdown、`--json` 输出机器
可读报告（`schema`、`language`、`summary`、`packages`、`dependencies`、`warnings`、
`start_here`，以及 Go 的 `target: "go"`/`root`）。`analyze --json` 的 `units[]` 按
**源文件夹**分组（与 rust-anything 相同：包源码根目录下的文件以完整路径自成单元），包含
rust-anything 的 `id`/`package`/`files`/`loc`/`wave`/`status`/`bridge`/`exports`/
`bridgeable`/`notes` 等字段和 Go 目标的 `path`/`lang`/`lines`/`functions`/`kept` 字段；
`file_units[]` 是同一形状的逐文件兼容视图，`bridge`/`record` 仍按单个文件选择单元。
`loc` 是逻辑行（非空、非整行注释），`lines` 仍是物理行。`bridge` 用 rust-anything 枚举的
序列化名（`pyo3`、`jni`、`fiddle`、`napi-rs`、`wasm-bindgen`、`keep-in-js`），`wave` 和
`internal_deps`/`external_deps`/`direct_tests`/`fan_in` 由导入解析推导；`risks` 同时有
rust 的 `risk`/`severity`/`count`/`samples` 和 Go 的 `title`/`line`/`text`；风险按 AST 语义计数（一行多个调用、跨行正则参数、Ruby `def` 记 dynamic-typing、TS 只把类型位置的函数/方法签名记回调，含泛型实参、约束、联合、元组、返回值与多行方法签名；字符串、模板/heredoc 与正则字面量内容不算代码；C# 的风险是去掉注释和字符串后的行级扫描，不按 AST 计数）。`summary.loc`
是逻辑行，`parse_errors` 对括号/引号不配对、未闭合的块注释/三引号字符串，以及缺少冒号的
Python 文件计数。目录遍历读取 `.gitignore`、`.ignore`、`.git/info/exclude` 和 git 的全局
exclude 文件（仓库根到扫描目录的上层规则也会生效，但从不读取仓库根以上的普通 `.gitignore`；
全局文件只在其所在的仓库内生效，规则相对进程工作目录，与 `ignore` crate 一致）；被忽略的源文件会让 `warnings` 说明计划为何为空，
而不是伪装成空仓库。`record` 的 Java 源码扫描、`app` 的 `--fresh` 快照/文件变化、以及
`record --from-tests` 的静态测试收集使用同一套忽略规则；`--fresh` 直接点名的文件即使被忽略也会复制（目录复制仍跳过其中的被忽略文件）。包名和源码根来自 `package.json`、
`pyproject.toml`/`setup.py`/`setup.cfg`（含 `optional-dependencies`、`extras_require`、
setuptools `dynamic` 的 file 列表）、`requirements.txt`（含 `-r` 引用）、`pom.xml`/
Gradle（含 `libs.versions.toml` 版本目录、`bundles`（数组可跨行）/plugin 别名、`add(...)` 与
`group`/`name` 写法、pom `${properties}`）、`Gemfile`/gemspec；
C# 项目读取 `.csproj` 的 `AssemblyName`、运行时 `PackageReference`（排除 Source Link、
分析器、`PrivateAssets="all"` 等构建期依赖）和 `ProjectReference`。Gradle 注释和 Ruby
`group`/`add_development_dependency` 不会误算成运行时依赖。混合语言
仓库会为每一种未分析语言给出带数量的警告（并明确 Go/C/Kotlin/PHP/C#/PowerShell 源码不在
analyze 支持范围内；Go 是目标语言，不是源语言；C# 已在支持范围内）。`analyze --whole-app --json` 把
`whole_app` 字段嵌进普通 analyze JSON，与 rust-anything 的 `Report.whole_app` 同形
（`shape`/`entry_points`/`dependencies`/`pieces`/`decisions`）；Go 的
`dependencies[].go_module` 是额外字段。普通 `analyze --json` 不输出该字段。
`gate --json` 输出 `{passed, checks}`，失败时退出 1；`diff --json` 使用
`total`/`passed`/`failed`/`missing`/`trend`，其中 `missing` 和 `mismatches` 即使为空也
输出数组；`bench --json` 是 `fn`/`cases`/`original_ns`/`rust_ns`/`speedup` 的行数组，
`fuzz --json` 用 `seed`/`rounds`/`cases`/`passed`/`failed`/`missing`/`mismatches`/
`kept`/`recording` 汇总。
`record --ignore-key-order` 把 `ignoreKeyOrder` 写入 manifest；
`--no-ignore-key-order` 明确报错，因为 Go 的 map 不保留 JSON 键顺序。`record --module`、
`--resolve-from`、`--node-arg` 只在 TypeScript/JavaScript 单元上实现：分别改导入构建产物、
用 Node resolve 钩子从另一个 `node_modules` 解析 npm 包、透传 node 参数；其他语言明确报错。
`bench`、`fuzz`、`report` 也接受 `--resolve-from`/`--node-arg`（同样只用于 TS/JS 原程序），
`report` 还会运行 bench 卡片。
`setup --agent` 可重复或逗号分隔，覆盖配置前默认写 `.golang-anything.bak`（`--no-backup` 跳过）。
Go 目标没有 Android/JNI 绑定：`build`/`record`/`diff`/`gate` 会接受
`--profile`/`--device`/`--abi`/`--api`/`--ndk`/`--jni-libs`/`--node-arg` 等 rust-anything
参数，但明确报错说明不适用，而不是让 flag 包报“未定义”或静默忽略。

精确命令和结果见 [STATUS.md](STATUS.md)。与 rust-anything 的命令、参数、内部包和函数
对齐情况见 [ALIGNMENT.md](ALIGNMENT.md)。

所有对齐文档、流程图和生成器都维护在 golang-anything 工程内；rust-anything 只作为只读对比输入，不修改其源码或文档。当前 Python / Java / JS-TS 覆盖对齐见 [LANGUAGE_ALIGNMENT.md](LANGUAGE_ALIGNMENT.md)。第一性原理与本体论见 [ESSENCE.html](ESSENCE.html)。对齐目标、五层验收标准见 [ALIGNMENT_SPEC.md](ALIGNMENT_SPEC.md)；组件图/架构图见
[ARCHITECTURE.md](ARCHITECTURE.md)；CLI 静态缺失清单见 [CLI_PARITY.md](CLI_PARITY.md)。
每个 CLI 的流程图/序列图见 [CLI_FLOWS.md](CLI_FLOWS.md)；共同/整应用不变量见
[INVARIANTS.md](INVARIANTS.md)。该文件由 `scripts/cli_flows.py` 生成；修改流程后重新生成，
或用 `python3 scripts/cli_flows.py --check` 检查是否同步。

对 golang-anything 是否真实有用、是否符合预期、与 rust-anything 的差距，见
[EVALUATION.md](EVALUATION.md)。另一个真实项目（SkillAnything）的独立评估见
[ASSESSMENT.md](ASSESSMENT.md)；本轮已修复其 TS `T[]`、默认语料和 `tests` gate 的确定问题。

完整使用手册见 [MANUAL.html](MANUAL.html)。

## 安装

```sh
curl -fsSL https://raw.githubusercontent.com/shark2202/golang-anything/main/install.sh | sh
```

默认安装到 `$HOME/.local/bin`；`--dir DIR`（或 `GOLANG_ANYTHING_INSTALL_DIR`）换目录，
`--version v0.18.0` 指定版本，`--dry-run` 只打印下载地址。脚本从 GitHub Releases 下载
`golang-anything_<os>_<arch>.tar.gz`，用同一 release 的 `SHA256SUMS` 校验后再安装。
也可以直接从 Releases 下载对应平台包；Windows 用户下载 `.zip`。

模块路径目前是 `golang-anything`，因此不支持 `go install github.com/...`；从源码构建见下。

## 构建

```sh
cd golang-anything
go build -o golang-anything .
```

依赖固定的 permissive 模块（TOML/YAML 清单、gitignore/doublestar 遍历与 glob、
Unicode 大小写）；许可与完整文本见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## 快速开始

```sh
# 1. 看仓库里有什么、从哪里开始
./golang-anything analyze ../my-repo

# 2. 生成带 port.go 桩和 golang-anything.json 的 Go 模块
./golang-anything bridge ../my-repo src/textkit/slug.py --out ./go/slug

# 3. 在生成的边界用例上运行原始程序
./golang-anything record ./go/slug

# 4. 实现 ./go/slug/port.go，然后用 Go 端口回放每一条用例
./golang-anything diff ./go/slug

# 5. 计时与模糊测试（可选）
./golang-anything bench ./go/slug
./golang-anything fuzz ./go/slug --cases 200 --time 10 --keep

# 6. 一次跑完所有检查
./golang-anything gate ./go/slug
```

整应用（CLI）流程：

```sh
# 录制原始 CLI（命令在 -- 之后；自动加入语义陷阱）
./golang-anything app record . --inputs app-inputs.jsonl -- python3 cli.py

# 生成 Go 前门：未接线的命令回退到原程序
./golang-anything app front-door .

# 回放 Go 前门；任何 stdout/stderr/退出码/文件差异都失败
./golang-anything app replay . --build ./go/app/app

# 上游变化 + 构建漂移检查
./golang-anything app drift . --build ./go/app/app
```

HTTP 服务器：

```sh
./golang-anything app record . --http --ready 'GET /health' --inputs http-inputs.jsonl -- python3 server.py
./golang-anything app replay . --build 'go run ./cmd/server'
./golang-anything app shadow . --build 'go run ./cmd/server' --requests 100 --keep
./golang-anything app front-door .          # HTTP 前门：反向代理到原程序
./golang-anything app lift .                # 回放前门并统计回退率
./golang-anything app wire . go/unit --command hello --route 'GET /health'
```

`app wire` 优先使用单元暴露的稳定 handler 契约，生成 `go/app/wired.go` 里的真实分发：

```go
//golang-anything:handle hello
func HandleHello(args []string, stdin io.Reader, stdout, stderr io.Writer) int

//golang-anything:route GET /health
func Health(w http.ResponseWriter, r *http.Request)
```

CLI handler 收到命令名之后的参数，返回退出码；HTTP handler 就是普通的
`http.HandlerFunc`。单元必须有 `go.mod`（`bridge` 生成的端口已自带），`app wire` 会给
`go/app/go.mod` 补上 `require` + 本地 `replace`。没有适配器的入口仍生成
`go/app/wired_impl.go` 脚手架，由用户/agent 补 TODO；`app wire` 不猜测任意 CLI 参数解析。
`app lift` 只有用例全过、严格模式通过且回退数为 0 才报告纯 Go，并输出适配器数量与
`scaffold` 状态；测试覆盖 wire→adapter→pure 和“无适配器保留 glue”两条路径。

`app shadow` 把客户端请求同时发给原程序和构建，客户端收到原程序响应的原始字节（包括
`date`/`server`/`etag` 等比较时跳过的头），构建差异写形状日志；客户端 `Host` 原样转给
原程序和构建。请求按客户端原始字节转发：请求行、头顺序/大小写、重复头、正文，以及
chunked 的 chunk-size/扩展/trailer 分帧都不重写（分帧无法识别时才退回按 Rust 的形状
重建）。构建的出站 HTTP/SMTP 默认走本地 sink，
避免真实 webhook/邮件；原程序保持 live。HTTP `--inputs` 支持 `body`、`body_base64` 和
`body_file`。

出站副作用与数据库：

```sh
./golang-anything app record . --effects http,smtp \
  --effect-env WEBHOOK_URL=http-url --effect-response 'POST /hooks/x=201 {"ok":true}' \
  --db-reset 'python3 reset.py' --db-dump 'python3 dump.py' -- python3 cli.py
./golang-anything app record . --float-tolerance 1e-9 --float-file weights.bin=f32le -- python3 cli.py
```

`--effect-env` 把应用自己的变量指向本地 sink；sink 同时设置 `GOLANG_ANYTHING_*` 与
Rust 的 `RUST_ANYTHING_HTTP_SINK`/`RUST_ANYTHING_SMTP_SINK`。代理变量是 Go 的有意超集：
Rust 只设置 `HTTP_PROXY`/`http_proxy`，这里还给 `HTTPS_PROXY`/`https_proxy`
（Go 的 `net/http` 对 https URL 只查它，CONNECT 记为 `https ...` 并回 502）和
`NO_PROXY`/`no_proxy`（`127.0.0.1,localhost`，避免把本地 upstream 也代理掉）。
`--effect-env =http-url` 与 Rust 一样接受空变量名。
`--effect-response` 固定 HTTP sink 的回复，
按 RFC 9110 处理 204/205/304/HEAD（不写正文，也不写 Content-Type/Content-Length），
`CONNECT` 记录为 `https CONNECT host:port` 并回 502。`--effects smtp` 记录解码后的
From/To/Cc/Subject 和 MIME part（RFC 2047/2231、Latin-1/windows-1252、非法 UTF-8 lossy），
SMTP DATA 行本身不是合法 UTF-8 时会像 Rust 一样中止会话、不记录邮件；`smtp-raw` 保留原始
DATA。`--db-reset` 在 CLI 每个用例前、HTTP 每个服务器启动前运行一次，
`--db-dump` 在 CLI 每个用例后、HTTP 每个请求后追加状态，二者都进入 effects 比较；失败文本
与 Rust 一致（`--db-reset ... failed (exit status: N)`、`(db dump failed: ...)`；被信号终止时
`signal: N (SIGNAME)`，含 XCPU/XFSZ/VTALRM/PROF/SYS/IO 与 Linux 的 PWR/STKFLT 等不常见信号，
core dump 时再追加 `(core dumped)`；shell 无法启动时
`running \`sh -c ...\`: No such file or directory (os error 2)`；超过
`RUST_ANYTHING_COMMAND_TIMEOUT` 秒（默认 60）时停止整组进程并报
`... was still running after Ns and was stopped (...)`)；
dump 的 CRLF 统一为 LF，非法字节按 UTF-8 lossy 读取。`--float-file` 按 `f32le/f64le`
逐值比较录制出的原始浮点文件。

文档示例与固定时钟：

```sh
# 默认扫描 README.md 和 docs/**/*.md 的 shell 围栏（CLI 模式），命令匹配被录制程序时加入用例
./golang-anything app record . -- python3 cli.py
./golang-anything app record . --no-docs -- python3 cli.py

# 固定 Python 或 Node CLI 录制的挂钟与随机种子（保存到配置，回放继续生效）
./golang-anything app record . --pin-clock -- python3 cli.py
./golang-anything app record . --no-pin-clock -- python3 cli.py
```

文档扫描只接受简单的单条命令；带管道、重定向、`;`/`&&`、命令替换、变量或通配符展开的行会跳过，
因为用例只能重放 argv。显式 `--inputs` 与陷阱也会按 argv/env 去重，先出现的用例保留。

`--pin-clock` 支持 Python CLI 与 Node/JS/TS CLI 录制（不支持 `--http`）。Python 通过
`PYTHONPATH` 上的 `sitecustomize.py` 固定 `time.time`/`time_ns`、`time.localtime`/`gmtime`/
`ctime`/`asctime`/`strftime`、`datetime.now`/`utcnow`/`today`、`date.today`，并用录制种子
初始化 `random` 模块；Node 通过 `NODE_OPTIONS=--require` 预加载钩子（保留已有的
`NODE_OPTIONS`），固定 `Date.now()`、无参数的 `new Date()`/`Date()` 和 `Math.random()`。
两者都设置 `TZ=UTC`，录制和回放都会设置 `GOLANG_ANYTHING_NOW_MS`（默认 `1700000000000`）
和 `GOLANG_ANYTHING_SEED`（默认 `1`），Go 构建可以读取同样的变量。限制：Python 的
`time.monotonic`/`perf_counter`、`os.urandom`、`secrets`、`uuid` 和自行创建的
`random.Random()` 实例不会被固定；Node 的带参数 `new Date(x)` 保持原值，`Date.parse`/`UTC`、
定时器、`process.hrtime`、`performance.now` 和 `crypto` 随机数不会被固定；`node`/`nodejs` 之外的解释器
（如 `bun`、`deno`、`npx`）不保证加载 `NODE_OPTIONS` 的 `--require`，不算受支持。
`python -S` 或重置 `PYTHONPATH` 会绕过 Python 钩子；
已有的 `sitecustomize.py` 会在固定之后被继续执行，而不会被静默丢弃。

单元录制也可以从测试和固定时钟得到帮助：

```sh
# 执行项目自己的测试，并捕获测试期间对导出函数的真实调用
./golang-anything record ./go/slug --from-tests -- pytest
# 只做保守的静态字面量解析（不执行测试）
./golang-anything record ./go/slug --from-tests
# 固定 Python 单元的挂钟与随机种子；保存值在下次 record/fuzz 继续生效
./golang-anything record ./go/slug --pin-clock
./golang-anything record ./go/slug --no-pin-clock
# Node/JS/TS 单元同样可用；钩子通过 NODE_OPTIONS=--require 预加载
./golang-anything record ./go/ms --pin-clock
```

`--from-tests -- <command>` 会真正运行测试：Python 通过 `sitecustomize` 导入钩子在模块
加载后包裹导出函数，把每次调用的名字与可还原成 JSON 的参数写成输入，因此变量参数、helper
里的调用和条件分支中的调用也能被捕获。不能还原的值（函数、自定义对象、非字符串键的 dict）
会让整条调用跳过，不伪造参数。测试失败时仍保留已捕获的调用；测试命令没有加载钩子或没有调用
导出函数会明确报错。

不带命令的 `--from-tests` 保留保守的静态解析：它不运行测试，只在仓库里读取 pytest 约定命名的
`test_*.py` / `*_test.py`，把测试函数中导入自被录制模块、且参数是纯字面量的调用加入
`cases.jsonl`。期望结果仍然由 `record` 运行原始程序得到，不会猜测或伪造。限制：只扫描
`def test_*` 函数体（写在 `def` 同一行的函数体不扫描），只接受模块级函数的直接导入、
`import module as m` 和 `from . import module`；参数必须是 `None`/`True`/`False`、数字、
字符串或它们组成的 list/tuple/dict。fixture、参数化变量、`*`/`**` 展开、
`from module import *`、f-string、bytes、set、表达式和任意函数调用都会跳过，并在有导出调用
被跳过时计数。需要覆盖这些情况时请给出测试命令。

`--pin-clock` 与 `app record` 共用 `internal/pin` 的钩子，支持 Python 单元和 Node/JS/TS
单元；Python 走 `sitecustomize`，Node 走 `NODE_OPTIONS=--require`。它把
`{"now_ms":1700000000000,"seed":1}` 写进 `recorded-from.json` 的 `pinClock`。再次
`record`（不带标志）会沿用保存值；`--no-pin-clock` 清除。`fuzz` 重新运行原始程序时也读取它，
所以时间/随机相关的结果不会和录制时漂移；`diff` 在 Go 里回放已录制值，同时把
`GOLANG_ANYTHING_NOW_MS`/`GOLANG_ANYTHING_SEED`/`TZ=UTC` 放进端口环境，端口可以直接读取。
Java、Ruby 等其他单元使用 `--pin-clock` 会明确报错，已保存的 pin 遇到不支持的语言也会报错，
需要 `--no-pin-clock` 清除；`--from-tests` 仍然只支持 Python。

TypeScript/JavaScript 单元还可以控制 Node 的解析：

```sh
# 从构建产物导入，而不是 TS 源文件
./golang-anything record ./go/ms --module ./dist/index.js
# 仓库没有安装依赖时，从另一个项目的 node_modules 解析 npm 包
./golang-anything record ./go/ms --resolve-from ../shared
# 把额外参数传给 node（例如用 tsx 加载）
./golang-anything record ./go/ms --node-arg=--import=tsx
```

`--resolve-from` 通过 `node:module` 的 `register` 钩子实现：相对导入可以省略扩展名
（打包器风格），裸包名从该目录的 `node_modules` 解析。`--ignore-key-order` 把
`ignoreKeyOrder: true` 保存到 `golang-anything.json`；Go 的 map 总是按键比较，所以
`--no-ignore-key-order` 无法实现，会明确报错。Python/Java/Ruby 等单元使用这些 Node 选项
也会报错，而不是静默忽略。

也可以先 `analyze --whole-app` 看入口、依赖、分批和需要确认的决策。当前整应用支持
CLI/HTTP 黑盒录制、回放、漂移、Go 前门、库前门（`--library`）、HTTP 前门、HTTP shadow、
回退率检查、effects/DB sink 和 `app wire` 接线桩。

`analyze --json`、`diff`、`gate --json`、`map --json` 面向 agent 输出机器可读结果。

## 闭环

| 步骤 | 命令 | 作用 |
| --- | --- | --- |
| 计划 | `analyze <repo>` | 按源文件夹分组的单元、导出函数、带 `file:line` 样本的风险、逻辑 LOC、就绪度、优先级和建议起点；遍历读取 `.gitignore`/`.ignore`/`.git/info/exclude` 与仓库内生效、相对进程工作目录的全局 exclude，混合语言逐语言警告；JSON 的 units[] 与 rust-anything 同形，file_units[] 保留逐文件视图；`--whole-app` 嵌入 `whole_app` 字段（含 Electron 入口的桌面外壳决定；决策 id/顺序/topic 与 rust 相同）。 |
| 桥接 | `bridge <repo> <unit>` | 写出 `go.mod`、带原始签名的 `port.go` 和 `golang-anything.json`；非空目录需 `--force`。 |
| 录制 | `record <port-dir>` | 按参数类型生成边界用例，在原始运行时里跑两遍，写 `cases.jsonl`；两次不一致的值变成通配符并列出。`--from-tests -- <command>` 执行测试并捕获真实调用，不带命令时补充 pytest 字面量调用；`--pin-clock`/`--no-pin-clock` 固定或清除 Python 或 Node/JS/TS 单元的时钟种子。 |
| 移植 | （由 agent 完成） | 实现 `port.go`。 |
| 回放 | `diff <port-dir>` | 按调用方的方式调用 Go 端口，回放每一条用例，报告用例和第一个差异。 |
| 计时 | `bench <port-dir>` | 在原始运行时和 Go 端口进程内分别计时，报告每条函数的 ns/call 和加速比；需要先 `record`；TS/JS 原程序支持 `--resolve-from`/`--node-arg`。 |
| 模糊测试 | `fuzz <port-dir>` | 用新种子生成输入，跑原始程序并用 Go 端口比较，找出录制遗漏；`--keep[=all]` 追加失败/全部用例；TS/JS 原程序支持 `--resolve-from`/`--node-arg`。 |
| 门禁 | `gate <port-dir>` | gofmt、vet、build、test、干净回放、原始 API、无 `unsafe`/cgo、原始程序返回错误处无 `panic`、无硬编码录制值、测试未减少、录制未被编辑、体积上限；c-shared 另有 ABI 和 `pure`（`port.go` 无 cgo/unsafe，`cabi/` 允许 cgo）；wasm 另有 `wasm`（Node 加载、错误映射、GoFree）和 `pure`。 |
| 安装 | `package <port-dir> --target DIR` | 把 c-shared 共享库/头文件和 Python ctypes、Java JNA、Node ffi-napi wrapper 装进显式宿主项目；`--kind wasm` 端口安装 `.wasm`、`wasm_exec.cjs` 和 JS wrapper；安装前验证 ABI/WASM，安装后用 `cases.jsonl` 回放；缺库/坏 ABI/回放不一致非零。 |
| 启用 | `enable <port-dir>` | Python/Java c-shared 与 Node/TS c-shared\|wasm 单元：Python 写标记块并重绑函数，Node/TS 写块并重绑顶层函数声明（c-shared 走 `wrapper/node/`，WASM 走 `wrapper/wasm/`），Java 在静态方法体写守卫并生成 JNA helper；调用点不改。`GOLANG_ANYTHING_MODE=old` 或 `GOLANG_ANYTHING_UNIT_<NAME>=original` 保留原实现；加载失败默认回退，`GOLANG_ANYTHING_MODE=new` 时把错误抛给调用方。 |
| 关闭 | `disable <port-dir>` | 删除标记块，用 enable 记录的 SHA-256 核对恢复后的源文件；不是字节级恢复就非零退出。WASM 端口先确认 `.wasm`/`wasm_exec.cjs` 存在。 |
| 单元影子 | `shadow <port-dir>` | 生成 drop-in 模块：原实现回答，Go 只比较（c-shared 或 WASM 门面）；差异记录形状（类型/长度/键/路径），不记录值。`GOLANG_ANYTHING_MODE=old|shadow|new`；`--out`/`--force`/`--json`。 |

录制同时保存指纹：原始程序所在目录的文件和 `cases.jsonl` 都取哈希。原始程序变化后，`diff`
会警告，`gate` 会失败，直到重新 `record`，因此上游变化不会静默通过。

### 可替换性 S2：Java JNA / Node ffi-napi 宿主

`bridge --kind c-shared` 会按源语言生成原生宿主 wrapper，原调用点（Java 类路径、Node
模块路径）不变：

```sh
./golang-anything bridge repo textkit/num.ts --kind c-shared --out go/num
./golang-anything build go/num --kind c-shared
# wrapper/node/textkit/num.ts 覆盖原模块；GOLANG_ANYTHING_LIB 指向 libnum.dylib
```

Java 生成 `wrapper/java/<包路径>/<类名>.java`，用 JNA 加载共享库并保留静态方法签名；
Node 生成 `wrapper/node/<原单元路径>`，用 ffi-napi（或 API 相同的
`@2060.io/ffi-napi`）+ ref-napi 读取 `GoCall` 指针并调用 `GoFree`。两边都复用
`$num`/`$bytes`/`$repr` 标记，并把 `<异常类>: <消息>` 映射回宿主异常。

### 可替换性 S3：原位切换与单元级 shadow

`enable` 在单元源文件里落一个标记块（Java 是方法体守卫），调用点源码不动。
c-shared 的 Python/Java/Node 与 WASM 的 Node/TS 都支持：

```sh
./golang-anything bridge repo textkit/slug.py --kind c-shared --out go/slug
./golang-anything build go/slug --kind c-shared
./golang-anything enable go/slug     # 源文件出现标记块，app.py 不动
GOLANG_ANYTHING_UNIT_SLUG=original python3 repo/app.py   # 单次回到原实现
./golang-anything disable go/slug    # 删除标记块，SHA-256 恢复
```

- **Python**：块在模块末尾/`__main__` 之前重绑可桥接函数。
- **Node/TS/JS**：块加载 `wrapper/node/<原单元路径>`（c-shared）或
  `wrapper/wasm/<原单元路径>`（WASM）并重绑顶层函数声明（ESM 动态 `import`，
  CJS `require`）；`app.mjs` 不改。
- **Java**：每个 `public static` 方法体开头写环境守卫，打开时调用同包生成的
  `GolangAnything<Class>` JNA 类；共享库复制到项目根，`disable` 一并删除。

失败默认回退到原实现，`GOLANG_ANYTHING_MODE=new` 把加载错误抛给调用方。

单元级 shadow 不需要改调用点：把生成的模块/类放在应用原本导入原模块的位置即可。
调用方始终收到原实现的结果；Go 只用于比较，差异记录是形状（类型、长度、字典键、
差异路径），不含值：

```sh
./golang-anything shadow go/slug --out app/slug_shadow.py      # Python
./golang-anything shadow go/num --out app/num_shadow.mjs       # Node ESM/CJS
./golang-anything shadow go/numbers --out src/com/example/NumbersShadow.java
# 默认 shadow；GOLANG_ANYTHING_MODE=new 切换到 Go，=old 只跑原实现
```

### 可替换性 S4：安装到宿主项目

`package` 把已经构建好的 c-shared 端口装进显式项目。库和头文件放在项目根目录，wrapper
放回原单元路径，因此调用点不需要改：

```sh
./golang-anything package go/slug --target ../my-project
# Python: libslug.dylib + textkit/slug.py
# Java:   libnumbers.dylib + demo/src/main/java/com/example/Numbers.java（JNA）
# Node:   libnum.dylib + textkit/num.ts（ffi-napi）
```

安装前用宿主自己的加载器跑 ABI 探针（未知函数/非法 JSON/参数不足/释放），安装后用
`cases.jsonl` 回放；键顺序和空白不同不算差异。缺共享库、坏 ABI、缺录制用例或回放不一致
都非零退出。`--dry-run` 只列出要写的文件，`--json` 输出安装文件、ABI、回放和
`verified`。gate 的 `pure` 检查仍要求 `port.go` 无 cgo/unsafe，只有 `cabi/` 的 cgo 回桥
被允许。

### 可替换性 S5：Go WASM 后端（Node/TS）

`bridge --kind wasm` 为 TypeScript/JavaScript 单元生成 Go WASM 回桥。它不需要
ffi-napi/ref-napi：Go 编成 `GOOS=js GOARCH=wasm`，用 `syscall/js` 暴露
`GoCall`/`GoFree`；wrapper 用同步的 `WebAssembly.Module`/`Instance` 加载，原调用点仍是
同步 API，模块路径也不变：

```sh
./golang-anything bridge repo textkit/wasm.ts --kind wasm --out go/wasm
./golang-anything record go/wasm
# 实现 go/wasm/port.go
./golang-anything build go/wasm --kind wasm
# wrapper/wasm/textkit/wasm.ts 覆盖原模块；GOLANG_ANYTHING_WASM 指向 <port>/wasm.wasm
./golang-anything package go/wasm --target ../my-project
# 安装 <lib>.wasm、wasm_exec.cjs 和 textkit/wasm.ts
```

`wasm/main.go` 带 `//go:build js && wasm`，因此宿主的 `go build ./...`/`go test ./...`
不会编译它；`build --kind wasm` 才用 WASM 目标构建，并从构建所用 GOROOT 的
`lib/wasm`（旧版是 `misc/wasm`）复制并改名 `wasm_exec.cjs`。JSON wire 与 c-shared
完全相同（`$num`/`$bytes`/`$repr`、`<异常类>: <消息>`）。`gate` 的 `wasm` 检查在 Node
里加载模块并验证未知函数/非法 JSON/参数不足/`GoFree`，`pure` 检查确认 `port.go` 仍无
cgo/unsafe 且 `wasm/` 的 syscall/js 导出存在；`package` 安装后回放录制用例，缺 WASM
或坏 WASM 都非零退出。

S3 的 `enable`/`disable`/单元级 `shadow` 同样覆盖 WASM 单元：开关块动态导入
`wrapper/wasm/<原单元路径>`（与 c-shared 的 `wrapper/node/` 并列），kill switch 和
`GOLANG_ANYTHING_MODE=old|shadow|new` 语义一致，`disable` 仍按 enable 前的 SHA-256
核对字节级恢复（SUB4/5/6-WASM）。`GoCall`/`GoFree` 是 WASM 实例的全局名，同一进程应
只加载一个 WASM 端口；多个端口需要分开进程。`app shadow` 仍是整应用 HTTP 影子。

## 官方案例

当前目标语言各选了一个 rust-anything 官方真实案例作为回归基线：

| 语言 | 官方案例 | 来源 | 记录用例 | 结果 |
| --- | --- | --- | ---: | --- |
| TypeScript/JavaScript | vercel/ms | commit `4ff48ce`，MIT | 240 | 240/240，gate 通过 |
| TypeScript/JavaScript | Fuse.js `relevance` | commit `edf2fb6`，Apache-2.0 | 3,414 | 3,414/3,414，gate 通过（float 1e-15） |
| Python | CPython 3.13 `colorsys.py` | PSF-2.0 | 246 | 246/246，gate 通过 |
| Java | JDK 21 `Jdk.java` facade | rust-anything 官方案例 | 392 | 392/392，gate 通过 |

`bench` 已在 vercel/ms、colorsys、Jdk 和 Ruby fixture 上验证；叶子函数通常比原语言慢，
这与 rust-anything 对 Go/Java 的结论一致。官方 Fuse 用例未在本地重新录制，因此不参与
原实现计时。

源码、Go 端口、许可证说明和复现命令见 [testdata/real/README.md](testdata/real/README.md)。
测试：`go test ./internal/cli -run TestOfficial`。

## 门禁作用域与错误消息

`golang-anything.json` 支持两个可选字段：

- `portFiles`：只对这些相对路径的 Go 文件做 `api`、`unsafe`、`panic`、`literals`、
  `size`、`tests` 检查；适合整工程端口和含辅助文件的端口。`fmt`/`vet`/`build`/`test`
  仍然作用于整个模块。
- `errorMessages`：为 `true` 时，`diff`/`gate` 在错误类型相同后继续比较完整错误消息。
  默认只比较类型，因为不同语言的错误文本可能不同；CLI 也可用 `diff --error-messages`
  临时开启。

## 跨到 Go 的类型

| Python | Java | 方言 | Go |
| --- | --- | --- | --- |
| `str` | `String`、`CharSequence` | `string` | `string` |
| `int` | `int`、`short`、`byte`、装箱类型 | `int` / `int32` | `int64` / `int32` |
| — | `long`、`Long` | `int64` | `int64` |
| `float` | `double`、`Double` | `float64` | `float64` |
| — | `float`、`Float` | `float32` | `float32` |
| `bool` | `boolean`、`Boolean` | `bool` | `bool` |
| `bytes`、`bytearray` | `byte[]` | `bytes` | `[]byte` |
| `list[T]`、`List[T]`、`Sequence[T]` | `T[]`、`List<T>`、`Collection<T>` | `[]T` | `[]T` |
| `dict[str, T]`、`Dict[...]` | `Map<String, T>` | `map[string]T` | `map[string]T` |
| `Optional[T]`、`T \| None` | `Optional<T>` | `opt[T]` | `*T` |
| `Any`、`object` | `Object` | `any` | `any` |
| 其他 | `Set`、`char`、自定义类型 | `opaque:T` | 保留在源语言 |

每个移植函数都返回尾部 `error`，因为两种源语言都可能抛异常。录制错误写成
`Type: message`；`diff` 比较类型（第一个冒号之前的文本），不比较消息，除非消息就是整个
字符串。请用 `fmt.Errorf("ValueError: %s", detail)` 返回：裸 `errors.New("...")` 会
把自己的文本当成类型，无法匹配。

Python 和 TypeScript/JavaScript 的默认参数由录制器展开，因为 Go 没有默认参数：Go 签名
包含全部参数，`record` 保存实际调用。TS/JS 展开能脱离原始模块求值的自包含表达式：
字面量（数字、字符串、布尔、`null`、`NaN`、`Infinity`、`[]`、`{}`）、`-1`/`2 * 3`
等一元/二元/逻辑/条件运算、数组/对象字面量，以及确定性内置函数（`Math.max` 等
`Math` 纯函数、`Number`/`String`/`Boolean`/`parseInt`/`parseFloat`/`isNaN`/
`isFinite`）的调用。生成的 JS/TS 宿主 wrapper 保留同样的默认值，调用点可以照旧省略。

其他默认表达式依赖原始模块的运行时（模块/导入绑定、`undefined`、模板替换、
`new`/`this`/`await`、非确定性或未知调用），无法安全复制：`record` 不生成省略它们的
调用，wrapper 把参数保持必填并留下注释，调用方需要显式传参。`TestTSDefaultLiteral`、
`TestTSNonLiteralDefaultExpressions` 和 `TestNodeWrapperPreservesCopyableDefaults`
锁定这条边界。

## 保留在源语言

`bridge` 会列出每个保留函数及原因。目前包括：

- Python：**异步生成器**（`async def` 里再 `yield`）、可变参数（`*args`、`**kwargs`）、
  仅关键字参数（裸 `*`）、重载签名、property 对象，以及类型表之外的注解。
  普通 `async def` 与生成器（`yield`）**可以桥接**：Go 端口仍是同步函数/状态机，宿主
  wrapper 返回 awaitable 或迭代器（见 `BRIDGE_PROTOCOL.md`）。类、实例方法、构造函数
  和字段通过 S6 句柄协议桥接，不在这里保留。
- Java：重载、可变参数、嵌套类型，以及参数或返回值不在类型表里的 **public static**
  方法（其他单元的自定义类、`Set`、`char`、方法级泛型）。public class 的 public static
  方法逐个桥接；类本身（构造函数、实例方法、字段、自定义枚举）通过 S6 句柄协议桥接。
  非 public 的类/成员本来就不是源码的导出边界。

这些是当前实现的边界，不是语言能力边界：可变参数、重载分派、`char`/`Set`、嵌套类型、
方法级泛型、property、异步生成器都可以继续实现，每项都需要同时扩展 wrapper、录制、
diff 与 gate，并保持调用点 API。

## 环境秘密

`cases.jsonl` 是要提交的。`record` 写完后会检查每个名字像秘密的环境变量
（含 `SECRET`、`TOKEN`、`PASSWORD`、`PASSWD`、`PASSPHRASE`、`CREDENTIAL`、
`API_KEY`、`PRIVATE_KEY`，值至少 8 个字符）是否出现在录制里；出现就拒绝这次录制，
删除新文件，或在旧录制不含秘密时把它放回去。错误只点名变量和函数，不打印值。
用 `env -u NAME golang-anything record ...` 重新录制，或修改返回该值的函数/输入。
`fuzz --keep` 追加用例前也做同样检查：含秘密就一条也不追加，现有录制保持不动。

## 录制格式

`cases.jsonl` 是逐行 JSON，每行一次调用：

```json
{"fn":"slugify","args":["Hello, World!",42],"ok":"hello-world"}
{"fn":"truncate","args":["abc",-1],"err":"ValueError: limit must not be negative"}
```

JSON 无法表达 NaN、Infinity、-0 或 bytes，所以值使用标记，与 rust-anything 相同：
`{"$num":"NaN"}`、`{"$num":"Infinity"}`、`{"$num":"-Infinity"}`、`{"$num":"-0"}`、
`{"$bytes":"<base64>"}`。两次录制运行不一致的值是 `{"$any":true}`，匹配任意值；
`record` 会列出这些函数，让哈希顺序、时钟或并发差异可见，而不是被静默固定。桥接无法建模
的结果（Java `Set`、包含孤立代理项的字符串）写成 `{"$repr":"..."}`；`diff` 跳过这些
用例，而不是判失败。

## 已知边界

- **没人录制过的输入就是上限。** 生成器覆盖空字符串、非 ASCII、emoji、空白、整数边界、
  `NaN`/`±Inf`/`-0`、空和短列表/映射，以及默认值。真实生产输入会找到它遗漏的情况；
  请用 `--inputs` 或手写用例补充。
- **Python `int` 无界，Go 的 `int64` 有界。** 生成值保持在 `int64` 范围内。
- **Java `char` 是 UTF-16 码元，Go 的 `rune` 是码点。** Java 按码元遍历；按 rune 遍历的
  端口在非 BMP 文本上会不同。孤立代理项录制为 opaque 并跳过。
- **Go 的 `regexp` 是 RE2**：没有 lookaround 和反向引用，`\w`/`\b`/`\d` 以及非 ASCII
  大小写不敏感匹配与 Python、Java 不同。`analyze` 会标出正则。
- **映射和哈希顺序**：录制两遍；差异变成通配符。端口仍必须产出录制中的行，只有在录制
  允许时才可换序。
- **浮点**默认精确匹配；传 `--float-tolerance` 才允许误差；NaN、Infinity 和 -0 按值比较。
- **性能**：`bench` 的结果依函数、运行时和机器而定；不要预设 Go 一定更快或更慢，以实测为准。
- **无法建模的值**（自定义类、集合、孤立代理项）录制为 `$repr`，`diff` 跳过。
- **尚未实现/部分实现**：C、Kotlin、PHP、PowerShell 适配器；Swift 只覆盖顶层函数与基础类型，没有 effects/bench/profile/coverage，且默认参数等留在 Swift；`obligations` 已实现账本/证据/standing/waive/attest/bind，并读取 TS/JS 与 Python 的常见命令/flag/路由/env 声明：commander/yargs（`.command`/`.option`、`new Command/Option`、`options({...})` 的键与 alias）、NestJS `@Controller`/`@Get`、Fastify `route({method,url})`、express（route 链、路径数组、无 handler 的路由形状调用不算路由、`app.use` mount 前缀）、koa-router（`new Router({prefix})`/`.prefix`/`.routes()`）、Hono（`basePath`/`route` 挂载）、Fastify `register(plugin,{prefix})`（同文件插件）、argparse/optparse（全部别名、subparser、REMAINDER site；`sys.argv` 手工读取记 site，parser 消费的变量与 `argv[0]` 除外）、click/typer 命令、选项与参数（typer 参数枚举为 flag/positional）、FastAPI/Flask（Blueprint/APIRouter 前缀，注册可跨行、构造与注册顺序无关，非字面量前缀记 site；shorthand、`add_url_rule`、`api_route`）、Starlette `Route`/`Mount`、aiohttp `add_get`/`add_route`/`web.*`、Django `path` 生成 `ANY` 路由（跨行调用也读）、`re_path`/`url` 的正则路径记为 site、`include` 跨 URLconf 前缀组合（mount 路径本身不是路由；找不到、匹配多个文件或成环的 include 记 site）、`process.env`/`Bun.env`/`import.meta.env`/`Deno.env.get` 的字面量读取（Vite 自身常量不计）、`process.env` 解构、env 别名记 site，以及 `os.environ`/`getenv` 别名/setdefault；扫描器不认识的形式会记为 unresolved 并让家族保持 partial；error-path 从源码扫描 raise/throw，并用录制失败用例作证据；前门可写 fallback journal，`obligations fallbacks` 分类并可用 `--write`/`--inputs` 处理，`app lift` 要求义务账本 standing；C# 支持 record/普通类作为 JSON 对象，以及 c-shared P/Invoke 宿主 wrapper，但不支持 `--batch`、switch/shadow、package 宿主安装与 held-out 输入；Swift 只支持纯 Go 端口，默认参数/泛型/async/inout/闭包/Foundation 类型和自定义类型留在 Swift；`go` 是引导式闭环，
  port.go 仍需用户/agent 编写；S2 已为 Java/Node 生成 JNA/ffi-napi 原生宿主 wrapper
  并回放（SUB1/2/3-JAVA、SUB1/2/3-NODE），S3 的 `enable`/`disable`/单元级 `shadow`
  已覆盖 Python/Java/Node c-shared 单元（SUB4/5/6 与宿主条目），S4 的 `package`
  已支持 Python/Java/Node c-shared 单元的安装与回放（SUB7/SUB8），S5 的 WASM 后端
  支持 Node/TS 的 JSON 回桥与安装回放（SUB1/2/3/7/8-WASM，不需要 ffi-napi）；`profile` 支持
  Python/Node/Java/Ruby，Python/Node 会把子进程等待归属到函数（`childPct`），Ruby 的 TracePoint 只追踪主线程，Java 的 JFR
  不暴露阻塞等待并在 `notes` 中说明，`report` 生成 Markdown/SVG 和 bench 卡片、`rules` 仅
  add/列出、`mcp` 提供工具与 `port_unit`/`port_whole_app` prompts、
  `setup` 仅项目本地 MCP 配置。整应用已支持 CLI/HTTP 的
  `app record/replay/drift/front-door`、HTTP `shadow`、`app lift`（回退率检查）、
  effects/DB 录制、库前门和 `app wire`（handler 适配器分发 + 脚手架回退）；Rust→Go 的
  name/语义/真实缺口分类见 [AST_CONTRACT.md](AST_CONTRACT.md)，完整差距见
  [ALIGNMENT.md](ALIGNMENT.md)。
- **`--from-tests` 不带测试命令时是保守的静态解析，不执行测试。** 它只识别 pytest 测试
  函数里对导出函数的字面量调用；条件分支、fixture、参数化、循环和计算出来的参数不会变成
  用例。要捕获这些调用，给出测试命令（`--from-tests -- pytest`）。没有找到任何字面量调用
  时直接报错，而不是静默写一个空补充。
- **Python 导入**：`record` 把源根目录加入 `sys.path`，再按点分模块名导入（`src/` 布局
  会自动找到 `src/`）。导入布局特殊的仓库可能需要调整 `golang-anything.json` 里的
  `sourceRoot`。

## 目录结构

```
golang-anything/
  main.go
  internal/model/     方言类型、函数、manifest、命名转换
  internal/tsparse/   纯 Go tree-sitter 适配层（Python/Java/TS/JS 发现、签名、导入、语法错误）
  internal/pyparse/   Python 发现（顶层 def、注解、默认值、风险）
  internal/javaparse/ Java 发现（public static 方法、类型、风险）
  internal/lang/      TypeScript/JavaScript、Ruby 适配器与注册表
  internal/cases/     边界用例生成、标记编解码、比较
  internal/drivers/   Python 和 Java 录制驱动（固定模板）
  internal/gotarget/  端口代码生成、record/diff 编排、gate
  internal/analyze/   单元、就绪度、优先级、端口清单
  internal/cli/       命令
  testdata/           Python 和 Java fixture
```

## 测试

```sh
go test ./...
```

测试覆盖类型映射、两种解析器、标记编解码、生成包、两条端到端闭环，以及 gate 的防作弊
（硬编码录制值、删除测试、编辑录制、`panic`、`unsafe`、弱化 API 签名）。没有可运行 JDK
时 Java 闭环跳过。

`.github/workflows/test.yml` 在 Linux、macOS 和 Windows 上运行。macOS 跑完整套件
（官方案例与 c-shared/WASM substitutability）；Windows 安装 MinGW 后编译全部包，并运行
可移植包、官方案例、substitutability 和相对端口路径的 c-shared/WASM 构建回归。缺少
JNA、ffi-napi 或 Ruby 的宿主会跳过对应测试，不会假装通过。

## 与 rust-anything 的对齐

完整矩阵见 [ALIGNMENT.md](ALIGNMENT.md)：CLI 命令/参数/输入输出，以及通过 AST 解析出的
内部包/函数逐项对照。功能契约、行为等价和交付清单见 [CONSISTENCY.md](CONSISTENCY.md)；
自包含的 HTML 版本见 [consistency.html](consistency.html)（状态徽章、证据编号跳转、搜索与过滤）。
核心闭环的语义已经对齐；CLI 表面和大量命令仍是部分实现。
