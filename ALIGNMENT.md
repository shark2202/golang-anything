# 与 rust-anything 的对齐矩阵

本文把 `golang-anything` 与 `rust-anything` 放在同一张表上：CLI 命令、参数、输入输出，
以及内部包和函数。目标状态是：

1. **CLI 命令和参数完全对齐，输入输出完全一致。**
2. **内部函数通过 AST 解析逐包对齐。**

当前结论：核心闭环（analyze → bridge → record → diff → gate）的**语义**已经对齐；
CLI 表面、输出 schema 和大部分命令仍是部分实现。下面是逐项差距。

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

状态图例：✅ 已对齐；🟡 部分；❌ 缺失；➖ 不适用（Rust 目标专属，或 Go 目标不需要）。

## 1. CLI 命令矩阵

### 1.1 顶层命令

| 命令 | rust-anything 参数 | golang-anything 现状 | 状态 | 差距 / 对齐动作 |
| --- | --- | --- | --- | --- |
| `analyze` | `[root="."] --json --out/-o --lang --whole-app` | `[repo="."] --lang --json --out/-o` | 🟡 | 默认 `.`、`--out/-o`、Markdown 已对齐；缺 `--whole-app` 和相同 JSON schema |
| `bridge` | `root unit --kind --out/-o --name --force --keep --batch --as-json --allocator` | `bridge <repo> <unit> --lang --out/-o --name --package --force --keep` | 🟡 | `--name`/`--keep`/`-o` 已对齐；缺 `--batch`；`--kind`/`--allocator` ➖ |
| `refresh` | `[crate_dir="."] --batch` | — | ➖ | Go 端口没有生成的绑定层；如保留，刷新 `port.go` 签名 |
| `record` | `[crate_dir="."] --count 200 --inputs --module --resolve-from --node-arg --float-tolerance --ignore-key-order --no-ignore-key-order --from-tests --profile --device --pin-clock --no-pin-clock` | `[port-dir="."] --count --inputs --runs --timeout --node --ruby --python --java --javac` | 🟡 | `--count`/`--inputs` 已对齐；缺 `--float-tolerance`、`--ignore-key-order`、`--from-tests`、`--pin-clock`；其余 ➖ |
| `build` | `[crate_dir="."] --profile --abi --api --ndk --jni-libs` | — | ❌ | 增加 `build`（`go build ./...`）；Android 参数 ➖ |
| `diff` | `[crate_dir="."] --profile --device --jni-libs --module --ignore-key-order --float-tolerance --redact --json --node-arg` | `[port-dir="."] --float-tolerance --redact --json` | ✅ 核心参数 | 默认 `.`、`--redact`、`--json` 已对齐；`--ignore-key-order` 无操作（map 按 key 比较） |
| `bench` | `[crate_dir="."] --min-ms --resolve-from --json --node-arg` | `[port-dir] --min-ms 200 --json --python/--java/--node/--ruby` | 🟡 | 进程内计时已实现；需先 record；TS/Python/Java/Ruby |
| `fuzz` | `[crate_dir="."] --cases --seed --time --keep --resolve-from --json --node-arg` | `[port-dir] --cases 200 --seed --time --keep --json --python/--java/--node/--ruby` | 🟡 | 核心参数已实现；需先 record |
| `profile` | `repo --json --lang -- <cmd>` | — | ❌ | Python `cProfile`、Java JFR/pprof 适配 |
| `go` | `--root --agent --function --lang --count --rounds --json -- <cmd>` | — | ❌ | 热路径闭环 |
| `enable` | `crate_dir --only --partial --force --json` | — | ❌ | 源码内改写开关 |
| `disable` | `crate_dir --json` | — | ❌ | 字节级还原 |
| `report` | `crate_dir --out/-o --min-ms --json --node-arg --resolve-from` | — | ❌ | Markdown + SVG 卡片 |
| `clean` | `--dry-run --force --json` | — | ❌ | 清理 Go 构建缓存 |
| `shadow` | `crate_dir --out/-o` | — | ❌ | 双跑影子模块 |
| `gate` | `[crate_dir="."] --json --node-arg` | `[port-dir="."] --json` | 🟡 | 默认 `.` 已对齐；检查名/JSON schema 待对齐 |
| `package` | `crate_dir --name --version --out --fallback --bin --original --dry-run --json` | — | ❌ | 打包安装 |
| `app` | 见 1.2 | — | ❌ | whole-app |
| `mcp` | — | — | ❌ | MCP 服务器 |
| `setup` | `--agent --remove --dry-run --no-backup --json` | — | ❌ | 注册 agent |
| `map` | `repo --crates --write --check --json` | `[repo="."] --json --write --check` | 🟡 | 缺 `--crates` |
| `doctor` | `--json` | `doctor --json` | ✅ | — |
| `rules` | `repo --add --json` | — | ❌ | 移植规则 |
| `version` / `help` | clap 自动 | 已实现 | ✅ | — |

### 1.2 `app` 子命令

| 子命令 | rust-anything 参数 | golang-anything | 状态 |
| --- | --- | --- | --- |
| `app record` | `repo --inputs --normalize --name --no-traps --timeout --http --no-http --port --no-args --fresh --no-fresh --pace --ready-timeout --ready --float-tolerance --float-file --effects --effect-env --effect-response --db-reset --db-dump --json` | — | ❌ |
| `app replay` | `repo --build --timeout --port --case --redact --json` | — | ❌ |
| `app shadow` | `repo --build --listen --upstream --requests --timeout --keep --json` | — | ❌ |
| `app front-door` | `repo --no-check --library --json` | — | ❌ |
| `app wire` | `repo <unit> --command --route --skip-gate --no-check --json` | — | ❌ |
| `app lift` | `repo --json` | — | ❌ |
| `app drift` | `repo --build --timeout --json` | — | ❌ |

### 1.3 核心命令参数逐项

| 参数 | `analyze` | `bridge` | `record` | `diff` | `gate` |
| --- | --- | --- | --- | --- | --- |
| 位置参数 | `root="."` | `root unit` | `crate_dir="."` | `crate_dir="."` | `crate_dir="."` |
| `--json` | rust ✅ / go ✅ | — | — | rust ✅ / go ❌ | rust ✅ / go ✅ |
| `--out/-o` | rust ✅ / go ✅ | rust ✅ / go ✅ | — | — | — |
| `--lang` | rust ✅ / go ✅ | rust ✅（Go 用 `--lang`） / go ✅ | — | — | — |
| `--name` | — | rust ✅ / go ✅ | — | — | — |
| `--force` | — | rust ✅ / go ✅ | — | — | — |
| `--keep` | — | rust ✅ / go ✅ | — | — | — |
| `--batch` | — | rust ✅ / go ❌ | — | — | — |
| `--count` | — | — | rust ✅（200） / go ✅（200） | — | — |
| `--inputs` | — | — | rust ✅ / go ✅ | — | — |
| `--float-tolerance` | — | — | rust ✅ / go ❌ | rust ✅ / go ✅ | — |
| `--ignore-key-order` | — | — | rust ✅ / go ❌ | rust ✅ / go ❌ | — |
| `--from-tests` | — | — | rust ✅ / go ❌ | — | — |
| `--pin-clock` | — | — | rust ✅ / go ❌ | — | — |
| `--redact` | — | — | — | rust ✅ / go ❌ | — |
| `--node-arg` | — | — | rust ✅ / go ➖ | rust ✅ / go ➖ | rust ✅ / go ➖ |
| `--profile` / `--device` | — | — | rust ✅ / go ➖ | rust ✅ / go ➖ | — |
| `--runs` / `--timeout` | — | — | — / go ✅（Go 扩展） | — | — |
| `--python` / `--java` / `--javac` | — | — | — / go ✅（Go 扩展） | — | — |

### 1.4 输入 / 输出契约

| 维度 | rust-anything | golang-anything | 状态 |
| --- | --- | --- | --- |
| 退出码 | 0 成功；1 检查失败；2 用法错误 | 0 成功；1 检查失败；2 用法错误 | ✅ |
| `analyze` 默认输出 | Markdown | 人类可读表格 | ❌ 需改为 Markdown，或增加 `--format markdown\|json` |
| `analyze` JSON | `rust-anything/analyze@1` | `golang-anything/analyze@1` | 🟡 字段需逐项对齐，`target` 增加 `go` |
| `bridge` 产物 | `rust/<name>/{Cargo.toml,src/lib.rs,src/port.rs,rust-anything.json}` | `go/<pkg>/{go.mod,port.go,golang-anything.json}` | 🟡 目标语言不同；文件名和 manifest 字段需对齐 |
| `record` 产物 | `cases.jsonl` + `recorded-from.json` | 同名、同标记格式 | ✅ |
| `record` 默认用例数 | 200/函数 | 固定 150 | ❌ 增加 `--count`，默认 200 |
| `diff` 输出 | `passed/total` + JSON path + 差异聚类 + `--redact` | `passed/total` + 用例号 + want/got | 🟡 增加路径、聚类、`--redact` |
| `diff --json` | 有 | 无 | ❌ |
| `gate` 输出 | PASS/FAIL 检查行 + `--json` | PASS/FAIL 检查行 + `--json` | 🟡 检查名和 JSON 字段需对齐 |
| `gate` 检查名 | `fmt`、`clippy`、`tests`、`unsafe`、`ported`、`error-paths`、`unwrap`、`build`、`api`、`behavior`、`recording`、`size`、`literals` | `fmt`、`vet`、`build`、`test`、`behavior`、`api`、`unsafe`、`panic`、`literals`、`tests`、`recording`、`size` | 🟡 语义映射：`clippy`→`vet`，`ported`→`api`，`unwrap`→`panic`，`error-paths` 待补 |
| 临时目录 | 共享 cargo target | Go 构建缓存 + `.golang-anything` | 🟡 需文档化并统一 `clean` |

## 2. 内部包矩阵（AST 逐包）

| rust-anything 模块（公共项） | golang-anything 包（导出项） | 状态 | 已对齐 / 差距 |
| --- | --- | --- | --- |
| `lang/mod.rs`（23） | `internal/model`（41）、`internal/pyparse`（3）、`internal/javaparse`（2） | 🟡 | `Lang`、类型方言、函数/参数、manifest 已对齐；只支持 Python/Java 发现 |
| `lang/python.rs`（9） | `internal/pyparse`（3） | ✅ | 顶层 `def`、注解、默认值、`__all__`、风险 |
| `lang/java.rs`（9） | `internal/javaparse`（2） | ✅ | public static 方法、类型、重载/实例方法保留 |
| 其余 `lang/*.rs`（C、Go、Ruby、Kotlin、PHP、C#、PowerShell，共 72） | — | ❌ | 缺少源语言插件 |
| `ts/*`（45） | — | ❌ | 没有 oxc 等价物；Python/Java 用手写解析器 |
| `analyze.rs`（15） | `internal/analyze`（6） | 🟡 | 单元、风险、就绪度、优先级、起点；缺 whole-app、入口点、依赖图、crate 映射 |
| `bridge.rs`（28） | `internal/gotarget` + `internal/model` | 🟡 | 导出过滤、类型映射、签名；缺别名/导入解析、`--keep`、`--batch`、`--as-json` |
| `codegen.rs`（17）+ `codegen_*.rs`（85） | `internal/gotarget/codegen.go`（6）+ `driver.go` | 🟡 | `port.go` 桩 + diff 驱动；缺 napi/wasm/PyO3/JNI 绑定、batch、wire |
| `harness.rs`（25）+ `harness_*.rs`（42） | `internal/cases`（14）+ `internal/drivers`（2）+ `internal/gotarget/record.go`（5） | 🟡 | 生成、录制、回放；缺 bench、scenarios、陷阱目录、from-tests |
| `gate.rs`（11） | `internal/gotarget/gate.go`（2） | 🟡 | 12 项检查；缺 error-path 覆盖、known-diffs、coverage、deny/audit |
| `recording.rs`（12） | `internal/gotarget/record.go` + `internal/model.RecordedFrom` | 🟡 | 源码/用例哈希；缺 known-diffs、coverage |
| `mismatch.rs`（18） | `internal/cases/codec.go`（6）+ 生成的 diff 驱动 | 🟡 | 值比较；缺 JSON path、聚类、redact |
| `process.rs`（9） | `internal/proc`（2） | ✅ | 超时、捕获、合并输出 |
| `walk.rs`（6） | 标准库 `filepath.WalkDir` + 各包内遍历 | 🟡 | 跳过目录分散；需统一 canonical path 和 skip 规则 |
| `tolerance.rs`（4） | `internal/cases.Equal` | ✅ | 相对容差、NaN/Inf/-0 |
| `risks.rs`（11） | `pyparse`/`javaparse` 内的风险表 | 🟡 | 15 + 15 条；rust-anything 有 31 个标题 |
| `crates.rs`（2）+ `crates.toml` | — | ❌ | 没有“库 → Go module”对照表 |
| `profile.rs`（11） | — | ❌ | 没有性能剖析 |
| `fuzz.rs`（4） | — | ❌ | 没有模糊测试 |
| `shadow.rs`（2） | — | ❌ | 没有影子模块 |
| `enable.rs`（8） | — | ❌ | 没有源码内开关 |
| `report.rs`（1）+ `card.rs`（7） | — | ❌ | 没有报告/卡片 |
| `mcp.rs`（2）+ `mcp_prompts.rs`（2） | — | ❌ | 没有 MCP |
| `setup.rs`（8） | — | ❌ | 没有 agent 注册 |
| `package.rs`（8） | — | ❌ | 没有打包 |
| `whole_app.rs`（7）+ `app.rs`（20）+ `app_shadow.rs`（4） | — | ❌ | 没有 whole-app |
| `lift.rs`（6）+ `wire.rs`（5）+ `drift.rs`（4） | — | ❌ | 没有 lift/wire/drift |
| `front_door.rs`（12）+ `front_door_http.rs`（2） | — | ❌ | 没有前端入口 |
| `http.rs`（3）+ `effects.rs`（13） | — | ❌ | 没有 HTTP/副作用录制 |
| `android.rs`（11）+ `android_device.rs`（2） | — | ➖ | Android 目标专属 |
| `cache.rs`（8） | — | ❌ | 没有统一构建缓存管理 |
| `error_paths.rs`（6） | — | ❌ | 没有错误路径覆盖 |
| `from_tests.rs`（3） | — | ❌ | 没有 `--from-tests` |
| `pin.rs`（5） | — | ❌ | 没有 `--pin-clock` |
| `js_number.rs`（2） | — | ➖ | Go 用 `int64`/`float64` 映射，不需要 JS number 语义 |
| `library.rs`（1）+ `port_map.rs`（8）+ `rules.rs`（5） | — | ❌ | 没有库映射/端口地图/规则 |
| `doctor.rs`（15） | `internal/cli` 的 `doctor` | 🟡 | 工具链检查；缺 `--json` |
| `go.rs`（10） | — | ❌ | 没有热路径 `go` 命令 |
| `lib.rs`（67） | `main.go` + 各包 | 🟡 | 模块导出/注册 |

## 3. 核心闭环函数矩阵

| rust-anything 函数 | golang-anything 函数 | 状态 | 备注 |
| --- | --- | --- | --- |
| `analyze::analyze` | `analyze.Analyze` | 🟡 | 单元、风险、就绪度、优先级、起点已对齐；缺 whole-app |
| `analyze::analyze_lang` | `analyze.Analyze`（`lang` 过滤） | ✅ | — |
| `analyze::crate_for` | — | ❌ | 需要 Go module 对照表 |
| `bridge::bridge` | `cli.cmdBridge` + `gotarget.WritePort` | 🟡 | 签名、桩、manifest 已对齐；缺 `--name`/`--keep`/`--batch` |
| `bridge::ts_functions` | `pyparse.Parse` / `javaparse.Parse` | 🟡 | Python/Java 版；TS 未实现 |
| `bridge::class_reason` / `js_only_reason` | `model.Type.Bridgeable` / `model.Func.Bridgeable` | ✅ | 保留原因已对齐 |
| `codegen::port_rs` | `gotarget.portSource` | 🟡 | 只生成 Go 端口桩 |
| `codegen::lib_rs` | — | ➖ | Go 没有绑定层；diff 直接 import 端口 |
| `codegen::parse_port` | `gotarget.apiCheck`（`go/ast`） | 🟡 | 只比对签名，不生成 |
| `harness::generate` | `cases.Generate` | 🟡 | 基础语料；缺陷阱目录/场景 |
| `harness::trap_args` | `cases.Generate` 的语料 | 🟡 | 语义陷阱未成目录 |
| `harness::record` | `gotarget.Record` | ✅ | 两遍、通配、默认参数展开 |
| `harness::diff` / `diff_full` | `gotarget.Diff` + 生成的 diff 驱动 | 🟡 | 缺 path/聚类/redact |
| `harness::bench` | — | ❌ | — |
| `gate::gate` | `gotarget.Gate` | 🟡 | 12 项检查 |
| `gate::literals_check` | `gotarget.literalsCheck` | ✅ | 防硬编码 |
| `gate::tests_check` | `gotarget.testsCheck` | ✅ | 测试/断言回退 |
| `gate::ported_check` | `gotarget.apiCheck` | ✅ | 函数与签名 |
| `gate::rust_checks` | `gotarget.commandCheck`（gofmt/vet/build/test） | 🟡 | 语言工具链不同 |
| `recording::cases_tampered` | `gotarget.recordingCheck` | ✅ | 用例哈希 |
| `recording::apply_known` | — | ❌ | known-diffs 未实现 |
| `mismatch::annotate` / `locate_in` / `locate_value` | 生成的 `equal` / `show` | 🟡 | 只给第一个差异，无 JSON path |
| `mismatch::redact_*` | — | ❌ | 未实现 |
| `process::output` / `status` / `limit` | `proc.Run` | ✅ | 超时、合并输出 |
| `tolerance` | `cases.Equal` | ✅ | 相对容差 |
| `lang::discover` / `exports` | `pyparse.Parse` / `javaparse.Parse` | 🟡 | 只有 Python/Java |
| `lang::lookup` / `resolve` | `model.ParsePyType` / `ParseJavaType` | 🟡 | 类型方言子集 |
| `crates::find` | — | ❌ | 无 Go module 表 |
| `error_paths` | — | ❌ | 无错误路径覆盖 |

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
| C# | `src/lang/csharp.rs`、P/Invoke | — | ❌ |
| PowerShell | `src/lang/powershell.rs`、P/Invoke | — | ❌ |
| 目标 | Rust（`Cargo.toml`、`lib.rs`、`port.rs`） | Go（`go.mod`、`port.go`，diff 直接 import） | ✅/🟡 |

## 5. 不适用项（Rust 目标专属）

这些参数在 Go 目标上不应照搬，应在对齐文档中标记为 ➖：

- `--kind napi|wasm`、`--allocator`：Rust 绑定/分配器。
- `--profile android`、`--abi`、`--api`、`--ndk`、`--jni-libs`、`--device`：Android/JNI。
- `--module`、`--resolve-from`、`--node-arg`：Node/TS 解析。
- `--as-json`：TS 泛型参数。
- `--pin-clock`：TS/Python 的时钟固定；Python 侧可后续实现。
- `PyO3`/`napi`/`wasm-bindgen`/`JNI`/`C ABI` 的绑定代码生成。
- `cargo` 共享 target、`crates.toml` 的 crate 映射。

Go 目标新增的扩展参数（rust-anything 没有）：`--runs`、`--timeout`、`--python`、
`--java`、`--javac`。这些应作为 Go 专属参数记录，不宣称与 rust-anything 完全一致。

## 6. 对齐实施顺序

### P0：CLI 契约（先让表面一致）

1. 所有命令的位置参数默认 `.`；增加 `--out/-o`。
2. `analyze` 默认 Markdown；JSON schema 改为 `rust-anything/analyze@1`，增加 `target: "go"`。
3. `bridge` 增加 `--name`（`--package` 别名）、`--keep`、`--batch`。
4. `record` 增加 `--count`（默认 200）、`--inputs`、`--float-tolerance`、
   `--ignore-key-order`、`--from-tests`、`--pin-clock`。
5. `diff` 增加 `--redact`、`--json`、`--ignore-key-order`。
6. `gate`/`map`/`doctor` 增加 `--json`；`map` 增加 `--write`、`--check`、`--crates`。
7. 统一 JSON schema 前缀和检查名映射；文档记录退出码。

### P1：内部函数对齐

1. `mismatch`：JSON path、差异聚类、`--redact`。
2. `risks`：把 31 个风险标题收敛成共享目录，Python/Java 插件只声明适用项。
3. `crates`：建立“库 → Go module”对照表（npm、PyPI、Maven、RubyGems 等）。
4. `harness`：`bench`、`scenarios`、`from-tests`、`pin-clock`。
5. `gate`：error-path 覆盖、known-diffs、coverage、`--json` schema。
6. `recording`：known-diffs、coverage 行。

### P2：缺失命令

`build`、`enable`/`disable`、`shadow`、`report`、`rules`、`clean`、`setup`、`mcp`、
`package`、`app record/replay/shadow/front-door/wire/lift/drift`、`lift`、`wire`、`drift`、
`profile`、`fuzz`、`bench`、`go`。

### P3：更多源语言

TypeScript/JavaScript、C、Ruby、Kotlin、PHP、C#、PowerShell。每种语言需要：
发现/导出、类型方言、录制驱动、diff 驱动、风险目录、保留原因。

## 7. 结论

- **已对齐**：核心闭环的语义、`cases.jsonl` 标记格式、退出码、类型方言、
  源码/用例指纹、gate 的防作弊思路。
- **部分对齐**：CLI 核心命令、内部核心包、错误比较、风险目录。
- **未对齐**：CLI 大部分命令和参数、输出 schema、whole-app、打包、MCP、更多源语言。

要满足“CLI 命令和参数完全对齐，输入输出完全一致”，至少需要完成 P0 和 P1；要满足
“内部函数通过 AST 解析逐包对齐”，需要完成 P1 和 P2，并把本文件的矩阵作为回归检查：
每次新增函数时，同时在 rust-anything 和 golang-anything 两侧更新对应行。

## 8. CodeGraph 配置与索引（v1.6.4）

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

## 9. CodeGraph 符号矩阵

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
| 分析 | `analyze` @ `src/analyze.rs:254`；`analyze_opts` @ `262` | `Analyze` @ `internal/analyze/analyze.go:50`；`summarize` @ `132` | 🟡 语义对齐，缺 whole-app |
| 桥接 | `bridge` @ `src/bridge.rs:1202` | `cmdBridge` @ `internal/cli/cli.go:179`；`WritePort` @ `internal/gotarget/codegen.go:22` | 🟡 只写 `port.go` 桩 |
| 生成用例 | `generate_cases` @ `src/harness.rs:151` | `Generate` @ `internal/cases/gen.go:25` | ✅ |
| 录制 | `record` @ `src/harness.rs:309` | `Record` @ `internal/gotarget/record.go:41` | 🟡 缺 pin/coverage |
| 回放 | `diff` @ `src/harness.rs:1077`；`diff_full` @ `1084` | `Diff` @ `internal/gotarget/diff.go:27`；`diffMain` @ `driver.go:491` | 🟡 缺 path/聚类/redact |
| 门禁 | `gate` @ `src/gate.rs:811` | `Gate` @ `internal/gotarget/gate.go:37` | 🟡 12 项检查 |
| 进程 | `output`/`status`/`limit` @ `src/process.rs` | `Run` @ `internal/proc/proc.go:14` | ✅ |
| 源语言 | `Lang` @ `src/lang/mod.rs:28`，16 个成员 | `Lang` @ `internal/model/types.go:12`，Python/Java 两个常量 | 🟡 只支持两种 |
| Manifest | `Manifest` @ `src/bridge.rs:71`（`load`/`save`/`lib_name`） | `Manifest` @ `internal/model/model.go:74` + `ReadManifest`/`WriteManifest` @ `codegen.go:42/53` | 🟡 方法拆到 gotarget |
| 检查结果 | `Check` @ `src/gate.rs:17` | `Check` @ `internal/gotarget/gate.go:27` | ✅ |
| 风险目录 | `Risk` @ `src/risks.rs:8`，34 个成员 | `Risk` @ `internal/model/model.go:46`（数据）+ `riskPattern`（15+15 条） | 🟡 目录未收敛 |
| 用例行 | `Recorded` @ `src/app.rs:1752`（CLI 录制结构） | `Recorded` @ `internal/cases/gen.go:169`（cases.jsonl 行） | ⚠️ 同名不同义，见 §11 |
| 类型方言 | `ts`/`lang` 的类型映射 | `Type` @ `internal/model/types.go:40`（8 个方法） | 🟡 子集 |
| 参数/函数 | `ts::exports::Param`/`Func` | `model.Param`/`Func` | ✅ 概念对齐 |
| 单元/报告 | `analyze::UnitReport`、`port_map::Port` | `analyze.UnitReport`、`analyze.Port` | ✅ 概念对齐 |
| 指纹 | `recording::fingerprint` @ `src/recording.rs`；`save_fingerprint` @ `73`；`stale` | `SourceHash` @ `record.go:289`；`CasesHash` @ `321` | 🟡 名称不同，语义对齐 |
| 比较 | `mismatch`/`tolerance` 的 `json_numbers_within_tolerance` 等 | `Equal` @ `internal/cases/codec.go`；`Normalize` @ `97`；`Encode` @ `26` | 🟡 无 path/聚类 |
| 语言检测 | `Lang::detect`/`detect_optional` @ `src/lang/mod.rs` | `Detect` @ `internal/analyze/analyze.go:256` | ✅ |
| 端口清单 | `port_map::map` @ `src/port_map.rs` | `Ports` @ `internal/analyze/analyze.go` | 🟡 输出形状不同 |
| Java 发现 | `harness_java` 的编译/运行 | `FindJava` @ `internal/proc/proc.go` | 🟡 概念对应 |

## 10. CodeGraph 调用路径矩阵

| 能力 | rust-anything 的 callees | golang-anything 的 callees | 差异 |
| --- | --- | --- | --- |
| 入口 | `run` → `run_app` → `AppCmd::*` | `Run` → `cmdAnalyze`…`cmdDoctor` | Go 少 16 个命令 |
| 分析 | `analyze` → `analyze_opts`、`Report` | `Analyze` → `Parse`（Python/Java）、`summarize`、`Report` | 语义一致；Go 只有两种源语言 |
| 桥接 | `bridge` → `default_crate_name`、`exported_classes`、`class_reason`、`js_lib_rs`、`with_rayon`、`bridge_c`、`use_typedefs`、`check_keep`、`parse_batches` | `WritePort` → `portSource`、`portGoMod`、`WriteManifest` | 缺导出发现、`--keep`、`--batch`、README |
| 录制 | `record` → `generate_cases`、`save_fingerprint`、`node_coverage`、`pin::*`、`RecordOptions` | `Record` → `Generate`、`WriteCalls`、`CasesHash`、`SourceHash`、`runDriver`、`sameRun`、`ReadRecorded`、`Encode`、`Normalize` | 缺 pin、coverage |
| 回放 | `diff` → `diff_full`、`DiffOutcome`、`DiffOptions` | `Diff` → `diffMain`、`Run`、`countCases`、`ReadManifest`、`SourceHash` | 缺 path/聚类/redact |
| 门禁 | `gate` → `tests_check`、`coverage_line`、`saved_coverage`、`lockfile_check`、`cases_tampered`、`literals_check`、`diff` | `Gate` → `sizeCheck`、`recordingCheck`、`Diff`、`apiCheck`、`literalsCheck`、`panicCheck`、`unsafeCheck`、`testsCheck` | 缺 coverage、lockfile（Cargo 专属） |

## 11. CodeGraph 发现的名称冲突与更正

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

## 12. CodeGraph 结论

- **索引健康**：CodeGraph 已覆盖 Rust 与 Go 两侧，MCP 已连接；CLI 可独立于 MCP 使用。
- **核心闭环**：`analyze`/`bridge`/`record`/`diff`/`gate` 在两侧都有符号，且调用路径可追踪；
  语义对齐已确认，但 Go 侧缺少 `pin`、`coverage`、`path/聚类/redact`、`--keep`/`--batch`。
- **CLI 表面**：Rust 23 个顶层命令 + 7 个 `app` 子命令；Go 7 个顶层命令 + `version/help`。
  “完全对齐”还差 16 个顶层命令和 7 个 `app` 子命令。
- **名称陷阱**：`Recorded`、`Risk`、`Report`、`Port`、`Check`、`Equal` 不能按名字直接配对；
  本文件的 §11 是回归检查时必须先看的表。
- **下一步**：先做 §6 的 P0（CLI 契约）和 P1（mismatch/risks/crates/bench），再用 CodeGraph
  的 `callees` 对比逐项验收；每次新增函数时同时更新 §9–§11。


## 9. 语言适配器进展（2026-11-28）

| 语言 | 状态 | 证据 |
| --- | --- | --- |
| TypeScript/JavaScript | ✅ 86/86 | `internal/lang/ts.go`、`internal/drivers/ts.go`、`TestTSLoop` |
| Python | ✅ 91/91 | `internal/pyparse`、`TestPythonLoop` |
| Ruby | ✅ 90/90 | `internal/lang/ruby.go`、`internal/drivers/ruby.go`、`TestRubyLoop` |
| Java | ✅ 105/105 | `internal/javaparse`、`TestJavaLoop` |
| C | ❌ 待实现 | `--lang c` 明确报“尚不支持” |
| Kotlin | ❌ 待实现 | 同上 |
| PHP | ❌ 待实现 | 同上 |
| C# | ❌ 待实现 | 同上 |
| PowerShell | ❌ 待实现 | 同上 |
| Go | ➖ 用户要求排除 | — |
| Rust | ➖ 目标语言 | — |

`--lang` 与 `record` 的运行时参数已接入；C/Kotlin/PHP/C#/PowerShell 的解析器、录制驱动
和 gate 尚未实现。


## 10. 官方案例验证（当前目标）

| 语言 | 官方案例 | 来源 | 记录用例 | 结果 |
| --- | --- | --- | ---: | --- |
| TypeScript/JavaScript | vercel/ms | commit `4ff48ce`，MIT | 207 | 207/207，gate 通过 |
| TypeScript/JavaScript | Fuse.js `relevance` | commit `edf2fb6`，Apache-2.0 | 3,414 | 3,414/3,414，gate 通过（float 1e-15） |
| Python | CPython 3.13 `colorsys.py` | PSF-2.0 | 246 | 246/246，gate 通过 |
| Java | JDK 21 `Jdk.java` facade | rust-anything 官方案例 | 229 | 229/229，gate 通过 |

测试：`TestOfficialVercelMS`、`TestOfficialFuse`、`TestOfficialColorsys`、`TestOfficialJDK`（无运行时则跳过）。
源码、Go 端口、许可证说明和复现命令见 `testdata/real/README.md`。
