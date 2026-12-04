# 与 rust-anything 的对齐矩阵

本文把 `golang-anything` 与 `rust-anything` 放在同一张表上：CLI 命令、参数、输入输出，
以及内部包和函数。目标状态是：

1. **CLI 命令和参数完全对齐，输入输出完全一致。**
2. **内部函数通过 AST 解析逐包对齐。**

对齐目标与五层验收标准见 [ALIGNMENT_SPEC.md](ALIGNMENT_SPEC.md)；组件图/架构图见
[ARCHITECTURE.md](ARCHITECTURE.md)；CLI 静态缺失见 [CLI_PARITY.md](CLI_PARITY.md)，
JSON 字段差异见 [SCHEMA_PARITY.md](SCHEMA_PARITY.md)。
逐命令的流程图/序列图见 [CLI_FLOWS.md](CLI_FLOWS.md)（由 `scripts/cli_flows.py` 生成）；
必须共同保持的不变量见 [INVARIANTS.md](INVARIANTS.md)。

基准：本文的缺口数字对照 **rust-anything 5.1.1**（`5d5d3fe5`）；本仓库与上一版 5.1.0（`e38671a`）
已完全对齐（三项缺口都是 0），见 [ALIGNMENT_BASE.md](ALIGNMENT_BASE.md)。

当前结论：核心闭环（analyze → bridge → record → diff → gate）的**语义**已经对齐；
AST 契约真实缺口为 0。rust-anything 5.1.1 的 CLI 面已补齐：35 个入口、缺失命令 0、
缺失参数 0、默认值/位置参数不一致 0（`CLI_PARITY.md`）；15 个 JSON 契约缺口 0
（`SCHEMA_PARITY.md`）。`--batch` 与 rust 一样写成 `function:param`（生成批处理类），
旧的“一次 bridge 多个单元”改名为 Go 扩展 `--units`。
剩余差距在 app 字段语义、行为证据规模、风险目录和打包（见第 7 节）。

CLI 参数以生成的 `CLI_PARITY.md` 为准；下面第 1 节的矩阵描述细节，参数变化时可能滞后。

## 0. 方法与统计

| 侧 | 解析器 | 范围 | 结果 |
| --- | --- | --- | --- |
| rust-anything | `syn 2.0.118`（`parse_file`，含 `impl` 方法） | `src/**/*.rs`，88 个文件 | 1935 个声明，其中 715 个公共项 |
| golang-anything | Go 标准库 `go/ast`（`parser.ParseFile`） | `internal/**/*.go`，9 个包 | 211 个声明，其中 88 个导出项 |
| CLI | 解析 `src/main.rs` 的 clap 定义 / `internal/cli/cli.go` 的 `flag` 定义 | 顶层命令 + `app` 子命令 | 176 个 rust-anything 参数字段 |

复现命令（临时工具，不提交）：

```sh
# Rust AST（syn）
cd /tmp/astdump-rust && cargo run --offline --quiet -- /path/to/rust-anything/src > /tmp/rust_ast.tsv
# Go AST
cd /tmp/astdump-go && go run . /path/to/golang-anything/internal > /tmp/go_ast.tsv
# CLI
python3 /tmp/parse_cli.py > /tmp/rust_cli.tsv
```

可复现的静态映射由 [`scripts/ast_contract.py`](scripts/ast_contract.py) 生成
[`AST_CONTRACT.md`](AST_CONTRACT.md)；CI 用 `python3 scripts/ast_contract.py --check` 检查同步，
并运行 `scripts/test_ast_contract.py` 校验词法、分类和语义别名目标。契约把函数分为
name / semantic / adapted / not_applicable / internal / gap，名称不同但语义相同的实现用显式
别名表登记；stale 别名会让检查失败，真实缺口仍单列。

状态图例：✅ 已对齐；🟡 部分；❌ 缺失；➖ 不适用（Rust 目标专属，或 Go 目标不需要）。

## 1. CLI 命令矩阵

### 1.1 顶层命令

| 命令 | rust-anything 参数 | golang-anything 现状 | 状态 | 差距 / 对齐动作 |
| --- | --- | --- | --- | --- |
| `analyze` | `[root="."] --json --out/-o --lang --whole-app` | `[repo="."] --lang --json --out/-o --whole-app` | ✅（有记录差异） | 默认 `.`、`--out/-o`、Markdown、`--whole-app`、JSON 顶层和 `units[]` 形状已对齐；目录遍历读取 `.gitignore`/`.ignore`/`.git/info/exclude` 与仓库内生效的全局 exclude（仓库根到扫描目录的上层规则也生效，但不读取仓库根以上；全局规则相对进程工作目录，与 `ignore` crate 一致），被忽略源文件、编译产物、混合语言和 Go 目标语言都会给出带原因的 `warnings`；`record` 的 Java 源码扫描、`app` 的 `--fresh` 快照/文件变化、`record --from-tests` 的静态收集共用这一遍历（直接点名的 `--fresh` 文件即使被忽略也会复制）；顶层有 `language`/`summary`/`packages`/`dependencies`/`warnings`，并保留 Go 的 `target`/`root`；units 按源文件夹分组（包源码根目录下的文件以完整路径自成单元），含 id/package/files/loc/wave/status/bridge/platforms/risks/deps/density/priority/exports/bridgeable/notes；`file_units[]` 是逐文件兼容视图并保留 path/lang/lines/functions/kept；`loc` 是逻辑行（rust 同义），`lines` 是物理行；`bridge` 用 rust 枚举序列化名（pyo3/jni/fiddle/napi-rs/wasm-bindgen/keep-in-js）；`wave`/`internal_deps`/`external_deps`/`fan_in`/`direct_tests` 由导入解析推导（TS/JS、Python、Java、Ruby；其他语言为空）；`risks` 同时输出 rust 的 risk/severity/count/samples 和 Go 的 title/line/text，severity/count/枚举顺序与 rust 排序一致，正则字面量只在真的需要 RE2 之外的特性时算 regex-syntax（变量模式算 dynamic-regex），并按 AST 语义计数（一行多个调用、跨行正则参数、Ruby `def` 记 dynamic-typing、TS 类型位置的函数/方法签名记回调，含泛型实参、约束、联合、元组、返回值与多行方法签名；字符串/heredoc/正则内容不参与），保留日期解析、空引用、回调、数组参数等可测启发式；就绪度/优先级公式与 rust 相同（风险权重、fan-in、未知/无等价依赖、测试加成、密度/规模）；包名/源码根来自 package.json、pyproject/setup/setup.cfg（含单行 install_requires、optional-dependencies、extras_require、setuptools dynamic file/attr 列表、setup.py `open(...).splitlines()`，以及 flit/hatch/poetry dev 组/pdm 后端配置）、requirements.txt（含 `-r` 引用）、pom/Gradle（忽略注释；`libs.versions.toml` 版本目录、`bundles`（数组可跨行）/plugin 别名、`add(...)`、`group`/`name`、pom `${properties}`）、Gemfile/gemspec（区分开发依赖）；混合语言与不受支持语言逐语言给出警告；`--whole-app --json` 把 `whole_app` 嵌进普通 analyze JSON，与 rust-anything 的 Report.whole_app 同形（入口保留清单/JSON 顺序（package.json bin 保留键顺序，代码入口按路径）、pyproject 脚本支持带引号名字、Electron 应用给出桌面外壳决定；决策 id/顺序/topic 与 rust 相同；Go 扩展 `dependencies[].go_module`）。 |
| `bridge` | `root unit --kind --out/-o --name --force --keep --batch --as-json --allocator` | `bridge <repo> <unit> --lang --out/-o --name --package --force --keep --batch` | 🟡 | `--name`/`--keep`/`-o`/`--batch` 已对齐；manifest 增加 `target: "go"` 并保留 `golang-anything/manifest@1`；`--kind`/`--allocator`/`--as-json` ➖ |
| `refresh` | `[crate_dir="."] --batch` | — | ➖ | Go 端口没有生成的绑定层；如保留，刷新 `port.go` 签名 |
| `record` | `[crate_dir="."] --count 200 --inputs --module --resolve-from --node-arg --float-tolerance --ignore-key-order --no-ignore-key-order --from-tests --profile --device --pin-clock --no-pin-clock` | `[port-dir="."] --count --inputs --module --resolve-from --node-arg --float-tolerance --ignore-key-order --from-tests --profile --device --pin-clock --no-pin-clock --runs --timeout --node --ruby --python --java --javac [-- <test command>]` | 🟡 | `--count`/`--inputs`/`--float-tolerance`/`--from-tests`/`--pin-clock`（Python 与 Node/JS/TS 单元）已对齐；`--from-tests -- <command>` 执行 Python 测试并捕获真实调用，不带命令时退回静态字面量解析；`--ignore-key-order` 把 `ignoreKeyOrder` 写入 manifest，`--no-ignore-key-order` 明确报错（Go map 不保留键顺序）；`--module`/`--resolve-from`/`--node-arg` 只在 TS/JS 上实现，其他语言明确报错；`--profile`/`--device` 接受后明确报错（Go 无 Android/JNI 绑定）；`--runs`/`--timeout`/`--python`/`--java`/`--javac` 是 Go 扩展。 |
| `build` | `[crate_dir="."] --profile --abi --api --ndk --jni-libs` | `build [dir] --json [--profile host] [--abi A] [--api N] [--ndk DIR] [--jni-libs DIR]` | ✅（不适用项） | `go build ./...` 已实现；`--profile android`/`--abi`/`--api`/`--ndk`/`--jni-libs` 接受后明确报错（Go 无 Android/JNI 绑定），`--profile host` 可用。 |
| `diff` | `[crate_dir="."] --profile --device --jni-libs --module --ignore-key-order --float-tolerance --redact --json --node-arg` | `[port-dir="."] --float-tolerance --redact --json --ignore-key-order --error-messages [--profile host]` | ✅（不适用项，有记录差异） | 默认 `.`、`--redact`、`--json` 已对齐；JSON 顶层用 `total`/`passed`/`failed`/`missing`/`mismatches`/`groups`/`stale_known`/`accepted`/`trend`，`missing`/`mismatches` 空时也输出数组（Go 端口的 `missing` 通常为空：缺少函数会先导致构建失败，由 gate 的 api 检查报告）；`trend` 在存在 `port.go` 时记录最近几次修改的通过数；`schema`/`skipped`/`sourceChanged`/`coverage`/`output` 是 Go 扩展；`--ignore-key-order` 接受（Go map 本就按键比较）；`--error-messages` 是 Go 扩展；`--profile`/`--device`/`--jni-libs`/`--module`/`--node-arg` 接受后明确报错。 |
| `bench` | `[crate_dir="."] --min-ms --resolve-from --json --node-arg` | `[port-dir] --min-ms 200 --resolve-from --node-arg --json --python/--java/--node/--ruby` | ✅（语言子集） | 进程内计时已实现；`--json` 输出 rust 的 `BenchRow[]`（`fn`/`cases`/`original_ns`/`rust_ns`/`speedup`/`failing`），`origCalls`/`origTotalNs`/`goCalls`/`goTotalNs` 是 Go 扩展；`--resolve-from`/`--node-arg` 只用于 TS/JS 原程序（Node resolve 钩子/透传 node），其他语言明确报错；需先 record；TS/Python/Java/Ruby。 |
| `fuzz` | `[crate_dir="."] --cases --seed --time --keep --resolve-from --json --node-arg` | `[port-dir] --cases 200 --seed --time --keep[=all] --resolve-from --node-arg --json --python/--java/--node/--ruby` | ✅（语言子集） | 核心参数与 `--keep=all` 已实现；`--json` 与 rust 的 `FuzzOutcome` 顶层同形（`seed`/`rounds` 轮数/`cases`/`passed`/`failed`/`missing`/`mismatches`/`kept`/`recording`），`schema` 和每轮 `round_details` 是 Go 扩展；`--resolve-from`/`--node-arg` 只用于 TS/JS 原程序，其他语言明确报错；需先 record。 |
| `profile` | `repo --json --lang -- <cmd>` | `profile [repo] --timeout --json -- <cmd>` | 🟡 | Python cProfile / Node CPU profile / Java JFR 已实现；Python/Node 归属子进程等待（`childPct`、`MostlyWaits`），Java 明确标注不支持 |
| `go` | `--root --agent --function --lang --count --rounds --json -- <cmd>` | `go --root --function --lang --count --json -- <cmd>` | 🟡 | 引导式 profile→bridge→record→gate 已实现；port.go 需用户/agent 编写 |
| `enable` | `crate_dir --only --partial --force --json` | `port-dir --json` | ✅（Python/Java/Node c-shared；Node/TS WASM） | 原位切换：Python 写模块标记块并重绑函数；Node/TS 写块并重绑顶层函数声明（c-shared 用 `wrapper/node/`，WASM 用 `wrapper/wasm/`；ESM 动态 import / CJS require）；Java 在 `public static` 方法体写守卫并生成同包 JNA helper。调用点不改；kill switch `GOLANG_ANYTHING_MODE=old`/`GOLANG_ANYTHING_UNIT_<NAME>=original`；加载失败默认回退（Java 对 `LinkageError`），`mode=new` 抛错 |
| `disable` | `crate_dir --json` | `port-dir --json` | ✅（Python/Java/Node c-shared；Node/TS WASM） | 删除标记块/守卫后用 enable 记录的 SHA-256 核对字节级恢复；Java 同时删除 helper 和复制的共享库；WASM 端口先确认 `.wasm`/`wasm_exec.cjs` |
| `report` | `crate_dir --out/-o --min-ms --json --node-arg --resolve-from` | `report [port] --no-diff --out/-o --min-ms --resolve-from --node-arg --json` | ✅（语言子集） | Markdown+SVG 与 bench 卡片已实现；`--min-ms`、`--resolve-from`/`--node-arg`（TS/JS 原程序）已对齐；`--no-diff` 是 Go 扩展。 |
| `clean` | `--dry-run --force --json` | `clean [repo] --dry-run --json` | 🟡 | 清理 `.golang-anything`；`--force` 未实现 |
| `shadow` | `crate_dir --out/-o` | `port-dir --out/-o --force --json` | ✅（Python/Java/Node c-shared；Node/TS WASM 单元级） | 生成 drop-in 模块/类：原实现回答、Go 只比较，差异只记录形状；Node 暴露 `stats`/`onMismatch`，Java 暴露 `calls`/`mismatches`/`recordsText()`/`onMismatch`；WASM 通过 `wrapper/wasm/` 门面比较；整应用 HTTP shadow 见 `app shadow` |
| `gate` | `[crate_dir="."] --json --node-arg` | `[port-dir="."] --json` | ✅（不适用项） | 默认 `.` 已对齐；`--json` 输出 `{passed, checks}`，检查字段 name/passed/detail/fix 与 rust 相同；失败退出 1；`checks` 空时也是数组；`--node-arg` 接受后明确报错（gate 回放 Go 代码，不运行 Node）。 |
| `package` | `crate_dir --name --version --out --fallback --bin --original --dry-run --json` | `package <port-dir> --target DIR [--dry-run] [--json] [--python/--java/--javac/--node/--jna/--ffi-node-modules]` | ✅（c-shared 宿主安装） | 不生成 napi/PyO3 包；把 c-shared 库/头文件和 Python ctypes、Java JNA、Node ffi-napi wrapper 安装到显式宿主项目。安装前宿主 ABI 探针，安装后用 `cases.jsonl` 回放（键顺序/空白不参与），调用点不改；缺库/坏 ABI/回放不一致非零。`--name`/`--version`/`--out`/`--fallback`/`--bin`/`--original` 不适用：目标没有包注册表布局。 |
| `app` | 见 1.2 | `record/replay/drift/front-door/shadow/wire/lift` | 🟡 | 已实现 CLI/HTTP 黑盒闭环、effects/DB、库前门；wire 支持 handler 适配器分发、lift 报告纯 Go |
| `mcp` | — | `mcp`（stdio） | ✅ | 31 个工具与 rust 同名、同参数、同 title/annotations（readOnly/destructive/idempotent/openWorld；refresh 在 Go 目标上明确报不适用），外加 Go 的 doctor；每个调用映射到同一条 CLI，stdio 只写 JSON-RPC（initialize 协商 2025-06-18/2025-03-26/2024-11-05）；prompts 为 port_unit/port_whole_app |
| `setup` | `--agent --remove --dry-run --no-backup --json` | `setup --agent claude|cursor|codex ... --repo --dry-run --remove --no-backup --json` | 🟡 | `--agent` 可重复/逗号分隔，一次配置多个；覆盖前默认写 `.golang-anything.bak`，`--no-backup` 跳过；项目本地配置与 skill（`.claude/skills/golang-anything/`、`.codex/skills/golang-anything/`），不修改全局 |
| `map` | `repo --crates --write --check --json` | `[repo="."] --crates --json --write --check` | 🟡 | `--crates` 额外扫描已实现 |
| `doctor` | `--json` | `doctor --json` | ✅ | — |
| `rules` | `repo --add --json` | `rules [repo] --add --json` | 🟡 | add/列出已实现；删除/校验未实现 |
| `version` / `help` | clap 自动 | 已实现 | ✅ | — |

### 1.2 `app` 子命令

| 子命令 | rust-anything 参数 | golang-anything | 状态 |
| --- | --- | --- | --- |
| `app record` | `repo --inputs --normalize --name --no-traps --timeout --http --no-http --port --no-args --fresh --no-fresh --pace --ready-timeout --ready --float-tolerance --float-file --effects --effect-env --effect-response --db-reset --db-dump --json` | `app record [repo] --inputs --normalize --name --no-traps --timeout --fresh --no-fresh --no-docs --pin-clock --no-pin-clock --http --no-http --port --arg --no-args --pace --ready --ready-timeout --float-tolerance --float-file --effects --effect-env --effect-response --db-reset --db-dump --json -- <command>` | 🟡 | CLI/HTTP 黑盒录制、effects(http/smtp)、effect-response、DB reset/dump、浮点容差/文件、README.md/docs/**/*.md 与 .sh shell 示例扫描（`--no-docs` 关闭，按 argv/env 去重）、Python 与 Node/JS/TS CLI `--pin-clock`/`--no-pin-clock` 已实现；sink 响应规则（204/205/304/HEAD、CONNECT）与 SMTP MIME 编码（RFC 2047/2231、重复参数、lossy UTF-8）对齐 Rust，DATA 非法 UTF-8 中止会话；sink 环境同时给 `GOLANG_ANYTHING_*`/`RUST_ANYTHING_*` 与大小写代理变量（`HTTPS_PROXY`/`NO_PROXY` 为 Go 扩展：net/http 对 https 只查 HTTPS_PROXY，NO_PROXY 排除本地 upstream，已写入 README），`--effect-env` 接受空变量名（含 Windows env dedup 测试），DB 失败文本为 Rust 英文（含 XCPU/XFSZ/VTALRM/PROF/SYS/IO 与 Linux PWR/STKFLT 等信号名、core dump 后缀、shell 启动失败 `running \`sh -c ...\`: <os error>`、`RUST_ANYTHING_COMMAND_TIMEOUT` 超时文本）；HTTP 录制同样扫描 README/docs 与 .sh 的本机 curl（外部主机/未知选项跳过并写入 `skipped_examples`） |
| `app replay` | `repo --build --timeout --port --case --redact --json` | `app replay [repo] --build --timeout --port --case --redact --json` | ✅ | CLI/HTTP 回放；比较输出/文件/effects |
| `app shadow` | `repo --build --listen --upstream --requests --timeout --keep --json` | `app shadow [repo] --build --listen --upstream --requests --timeout --keep --json` | 🟡 | HTTP 影子代理；客户端收到原程序原始响应字节（含比较跳过的头），客户端 Host 转给原程序与构建；客户端请求按原始字节转发（请求行/头顺序/大小写/重复头/正文，以及 chunked 的 chunk-size/扩展/trailer 分帧；分帧无法识别时才重建）；构建出站 HTTP/SMTP 走本地 sink，DB 命令排除；原始程序 live；SMTP 计数测试覆盖构建隔离 |
| `app front-door` | `repo --no-check --library --json` | `app front-door [repo] --no-check --library --force --json` | 🟡 | CLI/HTTP 前门与 `--library` 库包已实现；`--json` 的 `commands`/`flags` 从成功用例推断（rust 的 `infer_cli`）；`--force` 为 Go 扩展 |
| `app wire` | `repo <unit> --command --route --skip-gate --no-check --json` | `app wire <repo> <unit> --command --route --skip-gate --no-check --json` | 🟡 | 扫描 `//golang-anything:handle|route` 适配器生成真实分发并补 go.mod replace；无适配器入口保留 wired_impl.go glue |
| `app lift` | `repo --json` | `app lift [repo] --json` | 🟡 | 严格模式（禁止回退）已实现；报告适配器数量/scaffold，全部入口适配时报告纯 Go |
| `app drift` | `repo --build --timeout --json` | `app drift [repo] --build --timeout --json` | ✅（CLI/HTTP 示例） | CLI/HTTP 原始/构建漂移已实现，复用 effects/浮点配置；CLI 文档新增、未录制的命令与 HTTP 文档新增、未录制的本机 curl 都列入 `new` 并让退出码为 1（`unrecordedExamples`） |

### 1.3 核心命令参数逐项

| 参数 | `analyze` | `bridge` | `record` | `diff` | `gate` |
| --- | --- | --- | --- | --- | --- |
| 位置参数 | `root="."` | `root unit` | `crate_dir="."` | `crate_dir="."` | `crate_dir="."` |
| `--json` | rust ✅ / go ✅ | — | — | rust ✅ / go ✅ | rust ✅ / go ✅ |
| `--out/-o` | rust ✅ / go ✅ | rust ✅ / go ✅ | — | — | — |
| `--lang` | rust ✅ / go ✅ | rust ✅（Go 用 `--lang`） / go ✅ | — | — | — |
| `--name` | — | rust ✅ / go ✅ | — | — | — |
| `--force` | — | rust ✅ / go ✅ | — | — | — |
| `--keep` | — | rust ✅ / go ✅ | — | — | — |
| `--batch` | — | rust ✅ / go ✅ | — | — | — |
| `--count` | — | — | rust ✅（200） / go ✅（200） | — | — |
| `--inputs` | — | — | rust ✅ / go ✅ | — | — |
| `--float-tolerance` | — | — | rust ✅ / go ✅ | rust ✅ / go ✅ | — |
| `--module` / `--resolve-from` | — | — | rust ✅ / go ✅（record/bench/fuzz/report 的 TS/JS；其他语言报错） | rust ✅ / go ➖（diff 明确报错；Go 只回放 Go 端口） | — |
| `--ignore-key-order` | — | — | rust ✅ / go ✅（写入 manifest `ignoreKeyOrder`；`--no-ignore-key-order` 明确报错） | rust ✅ / go ✅（Go map 本就按键比较） | — |
| `--from-tests` | — | — | rust ✅ / go ✅（`-- <command>` 执行测试并捕获调用；无命令时静态字面量） | — | — |
| `--pin-clock` | — | — | rust ✅ / go ✅（Python 与 Node/JS/TS 单元；写入 recorded-from） | — | — |
| `--redact` | — | — | — | rust ✅ / go ✅ | — |
| `--node-arg` | — | — | rust ✅ / go ✅（record/bench/fuzz/report 的 TS/JS；其他语言报错） | rust ✅ / go ➖（明确报错） | rust ✅ / go ➖（明确报错） | — |
| `--profile` / `--device` | — | — | rust ✅ / go ➖（接受后明确报错） | rust ✅ / go ➖（接受后明确报错） | — |
| `--runs` / `--timeout` | — | — | — / go ✅（Go 扩展） | — | — |
| `--python` / `--java` / `--javac` | — | — | — / go ✅（Go 扩展） | — | — |

### 1.4 输入 / 输出契约

| 维度 | rust-anything | golang-anything | 状态 |
| --- | --- | --- | --- |
| 退出码 | 0 成功；1 检查失败；2 用法错误 | 0 成功；1 检查失败；2 用法/操作错误（含 diff 端口构建失败）；`gate --json` 失败 1 | ✅ |
| `analyze` 默认输出 | Markdown | Markdown | ✅ |
| `analyze` JSON | `rust-anything/analyze@1` | `rust-anything/analyze@1` + `target: "go"` | ✅ 顶层 schema/target/start_here 与 `units[]` 的 id/status/bridge/exports 等形状已对齐；units 按源文件夹分组，`file_units[]` 保留逐文件视图；Go 额外保留 path/lang/lines/functions/kept 字段 |
| `bridge` 产物 | `rust/<name>/{Cargo.toml,src/lib.rs,src/port.rs,rust-anything.json}` | `go/<pkg>/{go.mod,port.go,golang-anything.json}` | 🟡 目标语言不同；manifest 增加 `target: "go"`，字段仍是 Go 端口形状 |
| `record` 产物 | `cases.jsonl` + `recorded-from.json` | 同名、同标记格式 | ✅ |
| `record` 默认用例数 | 200/函数 | 200/函数 | ✅ |
| `diff` 输出 | `passed/total` + JSON path + 差异聚类 + `--redact` | `passed/total` + 用例号 + JSON path + 聚类 + `--redact` | ✅ |
| `diff --json` | 有 | 有（`total`/`passed`/`failed`/`missing`/`mismatches`/`groups`/`stale_known`/`accepted`/`trend`；空数组不省略；Go 扩展 `schema`/`skipped`/`sourceChanged`/`coverage`/`output`） | ✅（有记录差异） |
| `gate` 输出 | PASS/FAIL + `--json` | PASS/FAIL + `--json` | ✅ `{passed, checks}`，字段 name/passed/detail/fix；失败退出 1 |
| `gate` 检查名 | `fmt`、`clippy`、`tests`、`unsafe`、`ported`、`error-paths`、`unwrap`、`build`、`api`、`behavior`、`recording`、`size`、`literals` | `fmt`、`vet`、`build`、`test`、`behavior`、`api`、`unsafe`、`panic`、`literals`、`tests`、`recording`、`size` | 🟡 语义映射：`clippy`→`vet`，`ported`→`api`，`unwrap`→`panic`；Go 另用 `errorpaths` 检查错误路径 |
| 临时目录 | 共享 cargo target | Go 构建缓存 + `.golang-anything` | 🟡 需文档化并统一 `clean` |

## 2. 内部包矩阵（AST 逐包）

| rust-anything 模块（公共项） | golang-anything 包（导出项） | 状态 | 已对齐 / 差距 |
| --- | --- | --- | --- |
| `lang/mod.rs`（23） | `internal/model`（41）、`internal/pyparse`（3）、`internal/javaparse`（2）、`internal/csparse`（2） | 🟡 | `Lang`、类型方言、函数/参数、manifest 已对齐；发现支持 Python/Java/C# |
| `lang/python.rs`（9） | `internal/pyparse`（3） | ✅ | 顶层 `def`、注解、默认值、`__all__`、风险 |
| `lang/java.rs`（9） | `internal/javaparse`（2） | ✅ | public static 方法、类型、重载/实例方法保留 |
| `lang/csharp.rs`（10） | `internal/csparse`（2） | 🟡 | public 类的 public static 方法、类型、默认参数、重载/实例/泛型/async/ref 保留；自定义 record/class 参数不桥接 |
| 其余 `lang/*.rs`（C、Go、Ruby、Kotlin、PHP、PowerShell，共 72） | — | ❌ | 缺少源语言插件 |
| `ts/*`（45） | — | ❌ | 没有 oxc 等价物；Python/Java 用手写解析器 |
| `analyze.rs`（15） | `internal/analyze`（6） | 🟡 | 单元分组、风险（字面量正则按 RE2 特性判定）、就绪度、优先级、起点、依赖图、包元数据、混合语言警告、`.gitignore`/`.ignore`/全局 exclude 遍历、whole_app 嵌入已对齐；入口点识别仍简化 |
| `bridge.rs`（28） | `internal/gotarget` + `internal/model` | 🟡 | 导出过滤、类型映射、签名、`--keep`、`--batch function:param`、`--units`；缺别名/导入解析，`--as-json`/`--allocator` 为目标模型 N/A |
| `codegen.rs`（17）+ `codegen_*.rs`（85） | `internal/gotarget/codegen.go`（6）+ `driver.go` | 🟡 | `port.go` 桩 + diff 驱动；C ABI 与 WASM 回桥、batch、JSON wire；缺 napi/PyO3/JNI 绑定 |
| `harness.rs`（25）+ `harness_*.rs`（42） | `internal/cases`（14）+ `internal/drivers`（2）+ `internal/gotarget/record.go`（5）+ `internal/pyparse/testcalls.go` + `internal/gotarget/fromtests.go` | 🟡 | 生成、录制、回放；`from-tests` 执行测试命令或保守解析；缺 bench、scenarios、陷阱目录 |
| `gate.rs`（11） | `internal/gotarget/gate.go`（2） | 🟡 | fmt/vet/build/test/回放/API/unsafe/pure/panic/literals/tests/recording/size，c-shared 另有 abi、wasm 另有 wasm；缺 known-diffs、coverage、deny/audit |
| `recording.rs`（12） | `internal/gotarget/record.go` + `internal/model.RecordedFrom` | 🟡 | 源码/用例哈希；缺 known-diffs、coverage |
| `mismatch.rs`（18） | `internal/cases/codec.go`（6）+ 生成的 diff 驱动 | 🟡 | 值比较；缺 JSON path、聚类、redact |
| `process.rs`（9） | `internal/proc`（2） | ✅ | 超时、捕获、合并输出 |
| `walk.rs`（6） | `internal/walk` + 各包内遍历 | 🟡 | `.gitignore`/`.ignore`/`.git/info/exclude` 语义（嵌套、negation、目录规则、`**`、字符类）、仓库根检查、隐藏文件、全局 exclude（仅在仓库内生效，规则相对进程工作目录）、`WalkAll`、`IgnoredFiles` 已对齐；`file_url_path` 等进程辅助不适用；canonical path 仍由调用方处理 |
| `tolerance.rs`（4） | `internal/cases.Equal` | ✅ | 相对容差、NaN/Inf/-0 |
| `risks.rs`（11） | `pyparse`/`javaparse`/`lang` 内的风险表 + `internal/risks` | 🟡 | 15 + 15 条已扩展；新增动态正则、日期解析、空引用、回调、数组参数、运行时修改等可测启发式；多行调用、Ruby `def`、TS 类型位置回调按 rust AST 计数对齐；共享目录仍未收敛，`AlreadyCompiled` 严重度已对齐 rust（medium） |
| `crates.rs`（2）+ `crates.toml` | — | ❌ | 没有“库 → Go module”对照表 |
| `profile.rs`（11） | `internal/profile` | 🟡 | Python/Node/Java profiler；Python/Node 归属子进程等待，Java 明确不支持 |
| `fuzz.rs`（4） | `internal/gotarget.Fuzz` | ✅ | 已实现 |
| `shadow.rs`（2） | `internal/switchunit.Shadow` + `internal/app.Shadow` | 🟡 | 单元级 shadow（Python/Java/Node c-shared）：原实现回答、Go 比较、差异只记录形状；整应用 HTTP shadow：原始响应字节与客户端 Host 转发，客户端请求原始字节转发（含 chunked 分帧） |
| `enable.rs`（8） | `internal/switchunit` | ✅（Python/Java/Node c-shared） | enable/disable 与 kill switch；禁用后 SHA-256 恢复；Java 同时恢复 helper/复制的库 |
| `report.rs`（1）+ `card.rs`（7） | `internal/gotarget.BuildReport` | 🟡 | Markdown+SVG；无 bench 卡片 |
| `mcp.rs`（2）+ `mcp_prompts.rs`（2） | `internal/mcp` + `internal/cli.mcpCall` | ✅ | 31 个工具同名同参数、同 title/annotations，调用走同一条 CLI；prompts 与 tools/list、tools/call 已实现 |
| `setup.rs`（8） | `internal/setup` | 🟡 | 项目本地 MCP 配置与 workflow skill；不写全局 |
| `package.rs`（8） | `internal/gotarget.Package` | ✅（c-shared 宿主） | 共享库/头文件 + Python ctypes、Java JNA、Node ffi-napi wrapper 安装到显式项目；安装前 ABI、安装后回放 |
| `whole_app.rs`（7）+ `app.rs`（20）+ `app_shadow.rs`（4） | `internal/wholeapp` + `internal/app` | 🟡 | 入口/依赖/分批/决策嵌入 analyze JSON 的 `whole_app`；依赖按对照表行合并；CLI/HTTP 黑盒、shadow、frontdoor、drift；effects/DB 已实现并测试 |
| `lift.rs`（6）+ `wire.rs`（5）+ `drift.rs`（4） | `internal/app` | 🟡 | lift 严格检查、wire handler 适配器分发 + 脚手架回退、drift CLI/HTTP；任意 CLI 自动映射仍未实现 |
| `front_door.rs`（12）+ `front_door_http.rs`（2） | `internal/app/frontdoor.go` | 🟡 | CLI/HTTP 前门与 `--library` 库包；公共 API 自动映射未实现 |
| `http.rs`（3）+ `effects.rs`（13） | `internal/app/http.go` + `effects.go` | ✅ | HTTP 录制/回放；HTTP/SMTP sink、effect-response、effect-env（含空变量名与 Windows env dedup）、DB reset/dump（失败文本对齐 Rust 英文，含不常见信号名、core dump 后缀、shell 启动错误与 `RUST_ANYTHING_COMMAND_TIMEOUT` 超时）；原始 TCP 响应规则（204/205/304/HEAD/CONNECT）；sink 环境双前缀与大小写代理变量（HTTPS_PROXY/NO_PROXY 为文档化的 Go 超集）；`mime.go` 移植 Rust MIME 解码，DATA 非法 UTF-8 中止会话；DB 粒度与 shadow 隔离测试 |
| `android.rs`（11）+ `android_device.rs`（2） | — | ➖ | Android 目标专属 |
| `cache.rs`（8） | — | ❌ | 没有统一构建缓存管理 |
| `error_paths.rs`（6） | — | ❌ | 没有错误路径覆盖 |
| `from_tests.rs`（3） | `internal/gotarget.Capture` + `pyparse.HarvestTests` + `gotarget.Record` | ✅ | `--from-tests -- <command>` 执行测试并用 Python 导入钩子捕获真实调用；无命令时读取 pytest `test_*.py`/`*_test.py` 的字面量调用 |
| `pin.rs`（5） | `internal/pin` + `gotarget.Record`/`Fuzz`/`Diff` | 🟡 | Python（`sitecustomize`）与 Node/JS/TS（`NODE_OPTIONS=--require`）单元 `--pin-clock`/`--no-pin-clock`；写入 `recorded-from.json`，fuzz 沿用，diff 注入端口环境；其他语言明确报错 |
| `js_number.rs`（2） | — | ➖ | Go 用 `int64`/`float64` 映射，不需要 JS number 语义 |
| `library.rs`（1）+ `port_map.rs`（8）+ `rules.rs`（5） | `internal/analyze.Ports` + `gotarget.rules` | 🟡 | map/rules 已实现；package 已由 `internal/gotarget.Package` 覆盖，crates 未实现 |
| `doctor.rs`（15） | `internal/cli` 的 `doctor` | ✅ | 工具链检查；支持 `--json` |
| `go.rs`（10） | `internal/goflow` | 🟡 | 引导式 profile→bridge→record→gate；port.go 仍需实现 |
| `lib.rs`（67） | `main.go` + 各包 | 🟡 | 模块导出/注册 |

## 3. 核心闭环函数矩阵

| rust-anything 函数 | golang-anything 函数 | 状态 | 备注 |
| --- | --- | --- | --- |
| `analyze::analyze` | `analyze.Analyze` | 🟡 | 分组单元、风险形状、逻辑 LOC、就绪度/优先级、包元数据、ignore-aware 遍历、混合语言警告已对齐；whole_app 嵌入 `Report.whole_app`，入口点识别仍简化 |
| `analyze::analyze_lang` | `analyze.Analyze`（`lang` 过滤） | ✅ | — |
| `analyze::crate_for` | — | ❌ | 需要 Go module 对照表 |
| `bridge::bridge` | `cli.cmdBridge` + `gotarget.WritePort` | 🟡 | `--name`/`--keep`/签名/桩/manifest/`--batch` 已对齐 |
| `bridge::ts_functions` | `pyparse.Parse` / `javaparse.Parse` | 🟡 | Python/Java 版；TS 未实现 |
| `bridge::class_reason` / `js_only_reason` | `model.Type.Bridgeable` / `model.Func.Bridgeable` | ✅ | 保留原因已对齐 |
| `codegen::port_rs` | `gotarget.portSource` | 🟡 | 只生成 Go 端口桩 |
| `codegen::lib_rs` | — | ➖ | Go 没有绑定层；diff 直接 import 端口 |
| `codegen::parse_port` | `gotarget.apiCheck`（`go/ast`） | 🟡 | 只比对签名，不生成 |
| `harness::generate` | `cases.Generate` | 🟡 | 基础语料；缺陷阱目录/场景 |
| `harness::trap_args` | `cases.Generate` 的语料 | 🟡 | 语义陷阱未成目录 |
| `harness::record` | `gotarget.Record` | ✅ | 两遍、通配、Python 与 TS/JS 默认参数展开 |
| `harness::diff` / `diff_full` | `gotarget.Diff` + 生成的 diff 驱动 | 🟡 | 缺 path/聚类/redact |
| `harness::bench` | `gotarget.Bench` | ✅ | 进程内计时；`--json` 是 rust 的 `BenchRow[]`，Go 扩展 `origCalls`/`origTotalNs`/`goCalls`/`goTotalNs` |
| `gate::gate` | `gotarget.Gate` | 🟡 | 12 项检查 |
| `gate::literals_check` | `gotarget.literalsCheck` | ✅ | 防硬编码 |
| `gate::tests_check` | `gotarget.testsCheck` | ✅ | 测试/断言回退 |
| `gate::ported_check` | `gotarget.apiCheck` | ✅ | 函数与签名 |
| `gate::rust_checks` | `gotarget.commandCheck`（gofmt/vet/build/test） | 🟡 | 语言工具链不同 |
| `recording::cases_tampered` | `gotarget.recordingCheck` | ✅ | 用例哈希 |
| `recording::apply_known` | `gotarget.KnownDiffs` + `gate` | ✅ | known-diffs.jsonl：新增条目或占比超过十分之一时 gate 失败，`--accept-known-diffs N` 点名后通过 |
| `mismatch::annotate` / `locate_in` / `locate_value` | 生成的 `equal` / `show` + `groups` | ✅ | 差异给出 JSON path 与聚类，`--redact` 只隐藏值 |
| `mismatch::redact_*` | `gotarget` 的 `--redact` | ✅ | 失败仍非零退出，只隐藏值 |
| `process::output` / `status` / `limit` | `proc.Run` | ✅ | 超时、合并输出 |
| `tolerance` | `cases.Equal` | ✅ | 相对容差 |
| `lang::discover` / `exports` | `pyparse.Parse` / `javaparse.Parse` | 🟡 | 只有 Python/Java |
| `lang::lookup` / `resolve` | `model.ParsePyType` / `ParseJavaType` | 🟡 | 类型方言子集 |
| `crates::find` | `internal/crates.Find` | ✅ | 源语言导入 → Go 标准库/模块的对照表；未知库报告 unknown，不猜 |
| `error_paths` | gate 的 `error cases` + `panic` | 🟡 | Go 用录制的错误用例与 `// INFALLIBLE:` 标记覆盖同一目的，没有 rust 的逐路径行覆盖 |

## 4. 源语言与目标语言矩阵

| 源语言 | rust-anything | golang-anything | 状态 |
| --- | --- | --- | --- |
| TypeScript/JavaScript | `src/ts/*`、napi/wasm | `internal/lang/ts.go` + `internal/drivers/ts.go` | 🟡 函数/ESM/CJS 子集 |
| Python | `src/lang/python.rs`、PyO3 | `internal/pyparse` | ✅ 核心 |
| Java | `src/lang/java.rs`、JNI | `internal/javaparse` | ✅ 核心 |
| C | `src/lang/c.rs`、C ABI | — | ❌ |
| Go | `src/lang/go.rs`、cgo | —（目标语言本身，无意义） | ➖ |
| Ruby | `src/lang/ruby.rs`、magnus | `internal/lang/ruby.go` + `internal/drivers/ruby.go` | ✅ 核心 |
| Kotlin | `src/lang/kotlin.rs`、JNI | — | ❌ |
| PHP | `src/lang/php.rs`、FFI | — | ❌ |
| C# | `src/lang/csharp.rs`、P/Invoke | `internal/csparse` + `internal/drivers/csharp.go` + `internal/gotarget/csharp_wrapper.go` | ✅ 核心（纯 Go 端口 + c-shared P/Invoke wrapper） |
| Swift | `src/lang/swift.rs`、module map | `internal/swiftparse` + `internal/gotarget/swift_driver.go` | ✅ 核心（顶层函数；无宿主 wrapper） |
| PowerShell | `src/lang/powershell.rs`、P/Invoke | — | ❌ |
| 目标 | Rust（`Cargo.toml`、`lib.rs`、`port.rs`） | Go（`go.mod`、`port.go`，diff 直接 import） | ✅/🟡 |

## 5. 不适用项（Rust 目标专属）

这些参数在 Go 目标上不应照搬，应在对齐文档中标记为 ➖：

- `--kind napi`、`--allocator`：Rust 绑定/分配器。`--kind wasm` 已为 TypeScript/JavaScript 实现（GOOS=js GOARCH=wasm + syscall/js + JS wrapper，见 S5），enable/disable/单元 shadow 同样覆盖 WASM。
- `--profile android`、`--abi`、`--api`、`--ndk`、`--jni-libs`、`--device`：Android/JNI；Go 目标接受这些参数后明确报错（`--profile host` 除外）。
- `--module`、`--resolve-from`、`--node-arg`：TS/JS 单元已实现（`--module` 改导入构建产物、
  `--resolve-from` 用 Node resolve 钩子、`--node-arg` 透传 node）；Python/Java/Ruby 等其他
  语言明确报错，不静默忽略。
- `--as-json`：TS 泛型参数。
- `--pin-clock`：Python 单元 `record`、Node/JS/TS 单元 `record` 和 `app record`（Python 或 Node CLI）
  已支持；Java/Ruby 等其他单元与 HTTP 录制未覆盖。
- `PyO3`/`napi`/`wasm-bindgen`/`JNI` 的 Rust 绑定代码生成；Go 端已实现 C ABI（c-shared）与 WASM（syscall/js，见 S5）。
- `cargo` 共享 target、`crates.toml` 的 crate 映射。

Go 目标新增的扩展参数（rust-anything 没有）：`--runs`、`--timeout`、`--python`、
`--java`、`--javac`。这些应作为 Go 专属参数记录，不宣称与 rust-anything 完全一致。

## 6. 对齐实施顺序

### P0：CLI 契约（先让表面一致）

1. 所有命令的位置参数默认 `.`；增加 `--out/-o`。✅
2. `analyze` 默认 Markdown；JSON schema 为 `rust-anything/analyze@1`，增加 `target: "go"`。✅
3. `bridge` 增加 `--name`（`--package` 别名）、`--keep`、`--batch`。✅
4. `record` 增加 `--count`（默认 200）、`--inputs`、`--float-tolerance`、
   `--ignore-key-order`、`--from-tests`、`--pin-clock`；`--module`/`--resolve-from`/`--node-arg`
   在 TS/JS 上实现。✅（`--profile`/`--device` 接受后明确报错）
5. `diff` 增加 `--redact`、`--json`、`--ignore-key-order`。✅
6. `gate`/`map`/`doctor` 增加 `--json`；`map` 增加 `--write`、`--check`、`--crates`。✅
7. 统一 JSON schema 前缀和检查名映射；文档记录退出码。✅（`analyze`/`gate`/`diff`/`report`/`app`
   形状由 `internal/cli/schema_parity_test.go` 锁定；`scripts/schema_parity.py --check`
   对比 rust-anything 的 serde 结构与 15 个契约，当前缺口 0）

### P1：内部函数对齐

1. `mismatch`：JSON path、差异聚类、`--redact`。✅（`At.Path`、`Group`、`--redact`）
2. `risks`：把 31 个风险标题收敛成共享目录，Python/Java 插件只声明适用项。🟡
3. `crates`：建立“库 → Go module”对照表（npm、PyPI、Maven、RubyGems 等）。✅（`internal/crates`）
4. `harness`：`bench`、`scenarios`、`from-tests`（执行测试命令 + 无命令静态解析）、`pin-clock`（Python/Node 已实现）、`from-tests` 的 TS/JS 执行路径。✅
5. `gate`：error-path 覆盖、known-diffs、coverage、`--json` schema。✅（error cases、stale_known、coverage 只报告）
6. `recording`：known-diffs、coverage 行。✅

### P2：5.1.0 新增命令与参数（已实现）

rust-anything 5.1.0 的 4 个命令都有同名 Go 命令：`log`（审计账本，enable/disable/gate/
app wire/app lift 落盘）、`selftest`（内置 fixture + 17 条植入 bug 矩阵）、`new`（spec
脚手架）、`spec approve/check`（用例哈希、standing、done、未决问题）。7 个参数也已实现：
`--sandbox`（macOS sandbox-exec / Linux bwrap）、`--allow-dropped`/`--accept-dropped`、
`--held-out-cases`/`--held-out-seed`（TS/JS，其他语言按 rust 行为 skip）。
当前 `scripts/cli_parity.py --json`：34 个入口，缺失命令 0、缺失参数 0。

### P3：更多源语言

TypeScript/JavaScript、C、Ruby、Kotlin、PHP、PowerShell。每种语言需要：
发现/导出、类型方言、录制驱动、diff 驱动、风险目录、保留原因。

## 7. 结论

- **已对齐**：核心闭环的语义；5.1.0 新增的 `log`/`new`/`selftest`/`spec`、`--sandbox`/`--allow-dropped`/`--accept-dropped`/`--held-out-cases`/`--held-out-seed`、`--batch function:param`、`cases.jsonl` 标记格式、退出码、类型方言、
  源码/用例指纹、gate 的防作弊思路；CLI 命令、参数、默认值和位置参数
  （`CLI_PARITY.md`：34 个入口，缺失命令 0、缺失参数 0）；15 个机器可读输出的 JSON schema
  （`SCHEMA_PARITY.md`：缺口 0）；`AST_CONTRACT.md` 真实缺口 0。
- **部分对齐**：app 子命令的字段语义、错误比较、风险目录、`.gitignore`/`.ignore`
  遍历、混合语言检测、manifest 解析、CLI/HTTP whole-app
  （`app record/replay/drift/front-door/shadow/lift/wire`）、effects/DB、MCP/report/rules/profile/setup、
  引导式 go。whole-app 计划已作为 `whole_app` 嵌入 analyze JSON；入口点识别和风险共享目录仍简化。
- **未对齐**：打包（本地制品）、MCP prompts、更多源语言，以及
  profile/report/map/package 的 JSON 字段（语义不同，见 `SCHEMA_PARITY.md` 的 N/A 表）。

CLI 参数与输出 schema 的对齐已由 `scripts/cli_parity.py --check`、
`scripts/schema_parity.py --check` 和 `scripts/alignment_check.py` 固定：
新增/删除命令或字段、默认值变化、未登记扩展都会让 CI 失败。下一层是
AST 契约（已 0 缺口）与行为证据（官方案例与真实项目规模）。

## 8. JSON N/A：书面理由与前端影响

`SCHEMA_PARITY.md` 的 N/A 表只写“语义不同”不够；下面是四条契约的具体差异与前端影响。
完整 N/A 审计（185 条）见 [NA_AUDIT.md](NA_AUDIT.md)。

| 契约 | 字段差异 | 为什么不逐字段对齐 | 对读这个 JSON 的前端/工具的影响 |
| --- | --- | --- | --- |
| `profile` | Go `hot[]` 是 name/file/line/calls/selfMs/cumMs/childPct；rust `Hot` 还有 unit/exported/total_ms/total_pct/ns_per_call/callers/advice/portable/js_only | Go 用 go tool pprof/JFR 的采样，rust 用 oxc 分析给 advice/portable；字段含义不同 | 期望 rust Hot.advice/portable 的 UI 读不到；只能按 name/file/selfMs 展示，或加 Go 适配层 |
| `report` | Go `functions` 是数量、`markdown`/`svg` 是内容；rust `Card` 的 `functions` 是函数名、markdown/svg 是路径 | 两者服务于各自报告生成器，不是同一数据模型 | 期望函数名列表或报告路径的前端会拿到数字/内容；需要前端分支或只消费自己生成的报告 |
| `map` | Go 输出 `analyze.Ports{dir,lang,unit,package,cases,changed_upstream}`；rust 是 `port_map` 的 Markdown 数据 | Go map 直接渲染 Markdown，没有 rust 的 map 行模型 | 读 rust map JSON 的 UI 无法直接解析；Markdown 文本可以复用 |
| `package` | Go `PackageResult{port,target,host,lib,wrapper,files,abi,replay}`；rust `Outcome{kind,name,version,out,module,platforms,bin,original,files,dry_run,notes}` | Go package 是“装进宿主项目”，rust 是“生成 npm/PyPI/wasm 包布局”；目标不同 | 期望 npm/PyPI 包元数据的发布前端读不到 kind/platforms/bin/original；只能用于 Go 宿主安装工具 |
## 9. 已知平台差异：字符串大小写折叠

JS 的 `toLowerCase()` 与 Go 的 `strings.ToLower` 不是同一件事，移植任何做 Unicode 小写的 TS 端口都要注意：

- `İ`（U+0130）：JS 得到 `i` + `U+0307`（combining dot），Go 得到 `i`（丢 combining dot）；`TESTSET` 里已按 JS 修正，但这是端口层的特判，不是 `strings.ToLower` 本身。
- 希腊词尾 sigma：`ΑΣ` 在 JS 里是 `ας`，Go 的逐 rune `ToLower` 得到 `ασ`（没有 context-sensitive Final_Sigma 规则）。
- gate 的 held-out 输入来自固定字符串池与 fuzz 字母表，探不到这两类；端口必须自己覆盖，或把这类函数保留在原语言。

`SELFTEST_MATRIX.md` 的 İ 修复只覆盖测试 fixture；希腊 sigma 仍未在 fixture 覆盖。

另外两处已知、会按平台 skip 的差异：

- effects 的数据库测试用 `sh` 和 `sleep`；没有 `sh`/`sleep` 的 Windows runner 上这两个测试 skip，
  因此 Windows 上不验证这两类 shell 行为。
- “Rust and Go format Windows launch errors differently”：Windows 启动失败的错误文本两边不同；
  该测试在 Windows 上 skip，录制的错误文本比较不覆盖它。


## 10. CodeGraph 配置与索引（v1.6.4）

| 项目 | 结果 |
| --- | --- |
| 可执行文件 | `/usr/local/bin/codegraph`，版本 `1.6.4` |
| 初始化位置 | `rust-anything/` 仓库根目录（`codegraph init -y --local-only`） |
| 索引范围 | 927 个文件：Rust 532（524 个有符号）、Go 32、JS 98、TS 72、TSX 64、C 31 |
| 图规模 | 17,818 个节点，67,956 条边，SQLite 83.54 MB |
| 索引耗时 | 6.0 秒 |
| MCP | `codegraph: codegraph serve --mcp - ✔ Connected`；`rust-anything` MCP 仍待批准 |
| git | `.codegraph/` 被自身 `.gitignore` 忽略（`--local-only`），不会进入提交 |

复现命令：

```sh
codegraph init -y --local-only                 # 初始化 + 建索引
codegraph status                               # 查看规模
codegraph query <symbol>                       # 按名称找符号
codegraph node <symbol> --file <path>          # 某符号的源码 + 调用轨迹
codegraph callees <symbol> --file <path>       # 它调用了谁
codegraph callers <symbol> --file <path>       # 谁调用了它
```

当前会话的 MCP 工具可能仍显示为早期连接失败；CLI 与索引已可用，重启会话后
`mcp__codegraph__*` 工具会重新注册。

## 11. CodeGraph 符号矩阵

### 9.1 CLI 入口

| 能力 | rust-anything | golang-anything | 判定 |
| --- | --- | --- | --- |
| 顶层分发 | `run` @ `src/main.rs:856` | `Run` @ `golang-anything/internal/cli/cli.go:27` | ✅ 入口对齐 |
| 命令枚举 | `Cmd` @ `src/main.rs:53`，23 个成员 | `Run` 的 `switch`，7 个命令 + `version/help` | 🟡 少 16 个命令 |
| `app` 子命令 | `AppCmd` @ `src/main.rs:518`，7 个成员 | — | ❌ |
| 子命令分发 | `run_app` @ `src/main.rs:1750` | — | ❌ |
| 入口调用 | `main` → `run` | `main` @ `golang-anything/main.go:10` → `Run` | ✅ |

### 9.2 核心闭环

| 能力 | rust-anything | golang-anything | 判定 |
| --- | --- | --- | --- |
| 分析 | `analyze` @ `src/analyze.rs:254`；`analyze_opts` @ `262` | `Analyze` @ `internal/analyze/analyze.go:50`；`summarize` @ `132` | 🟡 语义对齐；`whole_app` 已嵌入 Report，入口点识别仍简化 |
| 桥接 | `bridge` @ `src/bridge.rs:1202` | `cmdBridge` @ `internal/cli/cli.go:179`；`WritePort` @ `internal/gotarget/codegen.go:22` | 🟡 只写 `port.go` 桩 |
| 生成用例 | `generate_cases` @ `src/harness.rs:151` | `Generate` @ `internal/cases/gen.go:29` | ✅ |
| 录制 | `record` @ `src/harness.rs:309` | `Record` @ `internal/gotarget/record.go:65` | 🟡 缺 coverage；pin 已接入 Python 与 Node/JS/TS |
| 回放 | `diff` @ `src/harness.rs:1077`；`diff_full` @ `1084` | `Diff` @ `internal/gotarget/diff.go:31`；`diffMain` @ `driver.go:491` | 🟡 缺 path/聚类/redact |
| 门禁 | `gate` @ `src/gate.rs:811` | `Gate` @ `internal/gotarget/gate.go:37` | 🟡 12 项检查 |
| 进程 | `output`/`status`/`limit` @ `src/process.rs` | `Run` @ `internal/proc/proc.go:14` | ✅ |
| 源语言 | `Lang` @ `src/lang/mod.rs:28`，16 个成员 | `Lang` @ `internal/model/types.go:12`，Python/Java 两个常量 | 🟡 只支持两种 |
| Manifest | `Manifest` @ `src/bridge.rs:71`（`load`/`save`/`lib_name`） | `Manifest` @ `internal/model/model.go:78` + `ReadManifest`/`WriteManifest` @ `codegen.go:42/53` | 🟡 方法拆到 gotarget |
| 检查结果 | `Check` @ `src/gate.rs:17` | `Check` @ `internal/gotarget/gate.go:27` | ✅ |
| 风险目录 | `Risk` @ `src/risks.rs:8`，34 个成员 | `Risk` @ `internal/model/model.go:46`（数据）+ 各语言 `riskPattern` 与 `internal/risks` | 🟡 目录未收敛；可测启发式已补齐 |
| 用例行 | `Recorded` @ `src/app.rs:1752`（CLI 录制结构） | `Recorded` @ `internal/cases/gen.go:177`（cases.jsonl 行） | ⚠️ 同名不同义，见 §13 |
| 类型方言 | `ts`/`lang` 的类型映射 | `Type` @ `internal/model/types.go:40`（8 个方法） | 🟡 子集 |
| 参数/函数 | `ts::exports::Param`/`Func` | `model.Param`/`Func` | ✅ 概念对齐 |
| 单元/报告 | `analyze::UnitReport`、`port_map::Port` | `analyze.UnitReport`、`analyze.Port` | ✅ 概念对齐 |
| 指纹 | `recording::fingerprint` @ `src/recording.rs`；`save_fingerprint` @ `73`；`stale` | `SourceHash` @ `record.go:448`；`CasesHash` @ `record.go:480` | 🟡 名称不同，语义对齐 |
| 比较 | `mismatch`/`tolerance` 的 `json_numbers_within_tolerance` 等 | `Equal` @ `internal/cases/codec.go`；`Normalize` @ `97`；`Encode` @ `26` | 🟡 无 path/聚类 |
| 语言检测 | `Lang::detect`/`detect_optional` @ `src/lang/mod.rs` | `Detect` @ `internal/analyze/analyze.go:256` | ✅ |
| 端口清单 | `port_map::map` @ `src/port_map.rs` | `Ports` @ `internal/analyze/analyze.go` | 🟡 输出形状不同 |
| Java 发现 | `harness_java` 的编译/运行 | `FindJava` @ `internal/proc/proc.go` | 🟡 概念对应 |

## 12. CodeGraph 调用路径矩阵

| 能力 | rust-anything 的 callees | golang-anything 的 callees | 差异 |
| --- | --- | --- | --- |
| 入口 | `run` → `run_app` → `AppCmd::*` | `Run` → `cmdAnalyze`…`cmdDoctor` | Go 少 16 个命令 |
| 分析 | `analyze` → `analyze_opts`、`Report` | `Analyze` → `Parse`（Python/Java）、`summarize`、`Report` | 语义一致；Go 只有两种源语言 |
| 桥接 | `bridge` → `default_crate_name`、`exported_classes`、`class_reason`、`js_lib_rs`、`with_rayon`、`bridge_c`、`use_typedefs`、`check_keep`、`parse_batches` | `WritePort` → `portSource`、`portGoMod`、`WriteManifest` | 导出发现/`--keep`/`--batch` 已对齐；README 不生成 |
| 录制 | `record` → `generate_cases`、`save_fingerprint`、`node_coverage`、`pin::*`、`RecordOptions` | `Record` → `Generate`、`WriteCalls`、`CasesHash`、`SourceHash`、`runDriver`、`sameRun`、`resolveRecordPin`、`ReadRecorded`、`Encode`、`Normalize` | 缺 coverage；pin 覆盖 Python 与 Node/JS/TS |
| 回放 | `diff` → `diff_full`、`DiffOutcome`、`DiffOptions` | `Diff` → `diffMain`、`Run`、`countCases`、`ReadManifest`、`SourceHash` | 缺 path/聚类/redact |
| 门禁 | `gate` → `tests_check`、`coverage_line`、`saved_coverage`、`lockfile_check`、`cases_tampered`、`literals_check`、`diff` | `Gate` → `sizeCheck`、`recordingCheck`、`Diff`、`apiCheck`、`literalsCheck`、`panicCheck`、`unsafeCheck`、`testsCheck` | 缺 coverage、lockfile（Cargo 专属） |

## 13. CodeGraph 发现的名称冲突与更正

CodeGraph 按名称匹配会命中不同概念；以下行必须按文件上下文理解，不能只按名字对齐：

| 名称 | 容易误判 | 正确映射 |
| --- | --- | --- |
| `Recorded` | Rust `app.rs:1752` 是 CLI 录制结构（stdout/stderr/effects/status/written） | Go `cases.Recorded` 是 `cases.jsonl` 的一行；两者不同义 |
| `Risk` | Rust `risks.rs:8` 是 34 个成员的枚举目录 | Go `model.Risk` 是数据；目录在 `pyparse`/`javaparse` 的 `riskPattern` |
| `Report` | Rust `go.rs`/`card.rs`/`drift.rs`/`profile.rs` 各有 `report` | Go `analyze.Report` 只对应 `analyze` 的计划 |
| `Port` | Rust `port_map::Port` 是端口地图条目 | Go `analyze.Port` 是端口清单条目；形状需对齐 |
| `Check` | Rust `doctor::Check` 与 `gate::Check` 同名 | Go 只有 `gotarget.Check`；doctor 用输出文本 |
| `Lang` | Rust 16 个源语言成员 | Go 只有 Python/Java 两个常量；其余缺失 |
| `Manifest` | Rust 的 `load`/`save`/`lib_name` 在 `bridge.rs` | Go 的读写拆到 `gotarget.ReadManifest`/`WriteManifest` |
| `Equal` | Rust 没有同名函数；比较在 `mismatch`/`tolerance` | Go `cases.Equal` 是概念替代，不是逐函数移植 |

## 14. CodeGraph 结论

- **索引健康**：CodeGraph 已覆盖 Rust 与 Go 两侧，MCP 已连接；CLI 可独立于 MCP 使用。
- **核心闭环**：`analyze`/`bridge`/`record`/`diff`/`gate` 在两侧都有符号，且调用路径可追踪；
  语义对齐已确认，但 Go 侧 `pin` 只实现了 Python/Node 单元的部分符号，`coverage`、`path/聚类/redact` 已实现；`--keep`/`--batch` 已实现。
- **CLI 表面**：Rust 23 个顶层命令 + 7 个 `app` 子命令；Go 7 个顶层命令 + `version/help`。
  “完全对齐”还差 16 个顶层命令和 7 个 `app` 子命令。
- **名称陷阱**：`Recorded`、`Risk`、`Report`、`Port`、`Check`、`Equal` 不能按名字直接配对；
  本文件的 §13 是回归检查时必须先看的表。
- **下一步**：先做 §6 的 P0（CLI 契约）和 P1（mismatch/risks/crates/bench），再用 CodeGraph
  的 `callees` 对比逐项验收；每次新增函数时同时更新 §11–§13。


## 15. 语言适配器进展（2026-11-28）

| 语言 | 状态 | 证据 |
| --- | --- | --- |
| TypeScript/JavaScript | ✅ 246/246 | `internal/lang/ts.go`、`internal/drivers/ts.go`、`TestTSLoop` |
| Python | ✅ 252/252 | `internal/pyparse`、`TestPythonLoop` |
| Ruby | ✅ 251/251 | `internal/lang/ruby.go`、`internal/drivers/ruby.go`、`TestRubyLoop` |
| Java | ✅ 299/299 | `internal/javaparse`、`TestJavaLoop` |
| C | ❌ 待实现 | `--lang c` 明确报“尚不支持” |
| Kotlin | ❌ 待实现 | 同上 |
| PHP | ❌ 待实现 | 同上 |
| C# | ✅ 406/406 | `internal/csparse`、`internal/drivers/csharp.go`、`TestCSharpLoop`（需要 .NET SDK） |
| Swift | ✅ 214/214 | `internal/swiftparse`、`internal/gotarget/swift_driver.go`、`TestSwiftLoop`（需要 swiftc） |
| PowerShell | ❌ 待实现 | 同上 |
| Go | ➖ 用户要求排除 | — |
| Rust | ➖ 目标语言 | — |

`--lang` 与 `record` 的运行时参数已接入；C/Kotlin/PHP/PowerShell 的解析器、录制驱动
和 gate 尚未实现。C# 支持纯 Go 与 c-shared P/Invoke wrapper；Swift 只支持纯 Go 端口。


## 16. 官方案例验证（当前目标）

| 语言 | 官方案例 | 来源 | 记录用例 | 结果 |
| --- | --- | --- | ---: | --- |
| TypeScript/JavaScript | vercel/ms | commit `4ff48ce`，MIT | 240 | 240/240，gate 通过 |
| TypeScript/JavaScript | Fuse.js `relevance` | commit `edf2fb6`，Apache-2.0 | 3,414 | 3,414/3,414，gate 通过（float 1e-15） |
| Python | CPython 3.13 `colorsys.py` | PSF-2.0 | 246 | 246/246，gate 通过 |
| Java | JDK 21 `Jdk.java` facade | rust-anything 官方案例 | 392 | 392/392，gate 通过 |

测试：`TestOfficialVercelMS`、`TestOfficialFuse`、`TestOfficialColorsys`、`TestOfficialJDK`（无运行时则跳过）。
源码、Go 端口、许可证说明和复现命令见 `testdata/real/README.md`。
