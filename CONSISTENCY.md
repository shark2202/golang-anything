# 一致性矩阵清单（含证据追踪）

本文从三个维度核对 `rust-anything` 与 `golang-anything`：

1. **静态结构**：模块、包、类型、函数的对应关系。
2. **功能契约**：CLI 命令、参数、退出码、输入输出、产物格式。
3. **行为等价**：录制/回放、错误、数值、字符串、容器、并发等语义。

每一行都带 **证据编号**（`[E1]`…`[E30]`），编号在 §5 证据索引中给出
`文件:行号`、CodeGraph 查询、测试或运行命令。证据类型：

| 标记 | 含义 |
| --- | --- |
| `S` | 源码符号（`file:line`，CodeGraph/AST 确认） |
| `C` | CodeGraph 调用路径（`callees`/`callers`） |
| `T` | 测试（`go test` 中的用例） |
| `R` | 实际运行（record/diff/gate 输出） |
| `G` | git 提交/远程仓库 |

状态：✅ 一致；🟡 部分一致；❌ 缺失；➖ 目标语言专属，不适用；⚠️ 同名不同义。

## 0. 结论摘要

| 维度 | 结论 | 证据 |
| --- | --- | --- |
| 静态结构 | 核心闭环的包和函数已建立对应；rust-anything 5.1.0（`e38671a`）的 34 个 CLI 入口全部有 Go 入口，AST 契约真实缺口 0、未映射模块 0 | [E1][E2][E3][E4][E5]–[E18][E30][E42] |
| 功能契约 | 退出码和 `cases.jsonl` 产物一致；CLI 参数/默认值/位置参数缺口 0，15 个 JSON 契约缺口 0；仍有个别字段按目标模型记为 N/A（`NA_AUDIT.md` 逐条给了理由） | [E2][E3][E17][E25][E42] |
| 行为等价 | 四个官方真实案例（vercel/ms 240、Fuse 3,414 + held-out 50、colorsys 246、JDK 392）与四个 fixture（TS 246、Python 252、Ruby 251、Java 299）全部 gate 通过；Acceptance 11/11、Substitutability 32/32 | [E19][E20][E22][E33][E34][E36]–[E39][E43][E44] |
| 总体 | 核心闭环与 Substitutability 主路径已对齐；剩余差距是发布产物、更多源语言和整应用自动映射（见 §7） | §4 清单、[E45] |

## 1. 静态结构矩阵

### 1.1 模块/包

| rust-anything | golang-anything | 公共项（CodeGraph） | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| `src/main.rs` | `main.go` + `internal/cli` | `Cmd`(23)、`AppCmd`(7)、`run`、`run_app` | 🟡 Go 7 命令 + version/help | [E2][E3][E4] |
| `src/lib.rs` | 各包入口 | 模块导出 | 🟡 只导出已实现包 | [E1] |
| `src/analyze.rs` | `internal/analyze` | 15 公共项 | 🟡 whole_app 已嵌入，入口点仍简化 | [E5] |
| `src/bridge.rs` | `internal/gotarget` + `internal/model` | 28 公共项 | 🟡 缺别名解析/`--keep`/`--batch` | [E6][E13] |
| `src/codegen*.rs` | `internal/gotarget/codegen.go` + `driver.go` | ~102 公共项 | 🟡 只有 `port.go` 桩 + diff 驱动 | [E6][E8] |
| `src/harness*.rs` | `internal/cases` + `internal/drivers` + `record.go` | ~67 公共项 | 🟡 缺 bench/场景/陷阱目录 | [E7][E10] |
| `src/gate.rs` | `internal/gotarget/gate.go` | 11 公共项 | 🟡 12 项检查 | [E9][E14] |
| `src/recording.rs` | `record.go` + `model.RecordedFrom` | 12 公共项 | 🟡 缺 known-diffs/coverage | [E18] |
| `src/mismatch.rs` | `internal/cases/codec.go` + 生成驱动 | 18 公共项 | 🟡 缺 path/聚类/redact | [E17] |
| `src/process.rs` | `internal/proc` | 9 公共项 | ✅ | [E11] |
| `src/walk.rs` | `internal/walk` | 6 公共项 | 🟡 `.gitignore`/`.ignore`/仓库根/隐藏文件已对齐 | [E1] |
| `src/lang/mod.rs` | `internal/model` + 两个解析器 | 23 公共项 | 🟡 只支持 Python/Java | [E12] |
| `src/lang/python.rs` | `internal/pyparse` | 9 公共项 | ✅ 核心 | [E5] |
| `src/lang/java.rs` | `internal/javaparse` | 9 公共项 | ✅ 核心 | [E5] |
| `src/lang/ruby.rs` | `internal/lang/ruby.go` + `internal/drivers/ruby.go` | 9 公共项 | ✅ 核心 | [E32] |
| 其余 `src/lang/*.rs`（C、Kotlin、PHP、C#、PowerShell） | — | — | ❌ | [E30] |
| `src/ts/*` | `internal/lang/ts.go` + `internal/drivers/ts.go` | 45 公共项 | 🟡 函数/ESM/CJS 子集 | [E31] |
| `src/risks.rs` | 各语言 `riskPattern` + `internal/risks` | 11 公共项 | 🟡 34 标题 vs 各语言可测启发式；共享目录尚未完全收敛 | [E15] |
| `src/crates.rs` + `crates.toml` | `internal/crates` | 2 公共项 | 🟡 源语言导入 → Go 标准库/模块的对照表；未知库报告 unknown 不猜 | [E42] |
| `src/profile.rs` | `internal/profile` | 11 公共项 | ✅ Python cProfile / Node CPU profile / Java JFR；子进程等待归属，Java 明确标注不支持 | [E42] |
| `src/fuzz.rs` | `internal/gotarget.Fuzz` | 4 公共项 | ✅ 新种子、`--keep`、录制锁与中断恢复 | [E41] |
| `src/shadow.rs` | `internal/switchunit` + `internal/app` | 2 公共项 | ✅ 单元级 shadow 已实现（Python/Java/Node c-shared；Node/TS WASM）；HTTP 整应用 shadow 另在 app | [E30] |
| `src/enable.rs` | `internal/switchunit` | 8 公共项 | ✅ Python/Java/Node c-shared 与 Node/TS WASM：标记块/方法守卫、kill switch、SHA-256 恢复 | [E30] |
| `src/report.rs` + `src/card.rs` | `internal/gotarget.BuildReport` | 8 公共项 | ✅ | Markdown+SVG 与 bench 卡片；`--no-diff` 是 Go 扩展 | [E42] |
| `src/mcp.rs` + `src/mcp_prompts.rs` | `internal/mcp` | 4 公共项 | ✅ | stdio initialize/tools/list/tools/call/prompts/list/prompts/get；prompts 为 port_unit/port_whole_app | [E42] |
| `src/setup.rs` | `internal/setup` | 8 公共项 | ✅ | 项目本地 `.mcp.json`/`.codex/config.toml`；`--dry-run`/`--remove`/`--no-backup`；不写全局 | [E42] |
| `src/package.rs` | `internal/gotarget` | 8 公共项 | ✅ c-shared 库/头文件 + Python ctypes、Java JNA、Node ffi-napi wrapper，以及 wasm 的 `.wasm`/`wasm_exec.cjs` + JS wrapper 安装到显式项目；安装前 ABI/WASM、安装后回放 | [E30] |
| `src/whole_app.rs` + `src/app.rs` + `src/app_shadow.rs` | `internal/wholeapp` + `internal/app` | 31 公共项 | 🟡 whole_app 嵌入 analyze JSON | [E30] |
| `src/lift.rs` + `src/wire.rs` + `src/drift.rs` | `internal/app` | 15 公共项 | 🟡 | lift 严格检查与 `units` 账本、wire handler 适配器分发 + 脚手架回退、drift CLI/HTTP；任意 CLI 自动映射仍未实现 | [E42] |
| `src/front_door*.rs` | `internal/app/frontdoor.go` | 14 公共项 | 🟡 | CLI/HTTP 前门与 `--library` 库包；公共 API 自动映射未实现 | [E42] |
| `src/http.rs` + `src/effects.rs` | `internal/app/http.go` + `effects.go` | 16 公共项 | ✅ | HTTP 录制/回放、effects HTTP/SMTP、effect-response/env、DB reset/dump；MIME、sink 响应规则、浮点容差 | [E42] |
| `src/android*.rs` | — | 13 公共项 | ➖ Android 专属 | [E30] |
| `src/cache.rs` | — | 8 公共项 | ❌ | [E30] |
| `src/error_paths.rs` | — | 6 公共项 | ❌ | [E30] |
| `src/from_tests.rs` | `internal/gotarget.Capture` + `pyparse.HarvestTests` | 3 公共项 | ✅ | `--from-tests -- <command>` 执行测试并用 Python 导入钩子 / TS 源文件捕获块记录真实调用；无命令时 Python 退回静态字面量解析 | [E42] |
| `src/pin.rs` | `internal/pin` + `gotarget.Record`/`Fuzz`/`Diff` | 5 公共项 | 🟡 | Python 与 Node/JS/TS 单元 `--pin-clock`；Java/Ruby 与 HTTP 录制未覆盖 | [E42] |
| `src/js_number.rs` | — | 2 公共项 | ➖ Go 数值映射 | [E30] |
| `src/library.rs` + `src/port_map.rs` + `src/rules.rs` | `internal/analyze.Ports` + `gotarget.Package`/`rules` | 14 公共项 | 🟡 | map/rules/package 已实现；crates 由 `internal/crates` 覆盖 | [E42] |
| `src/doctor.rs` | `internal/cli` 的 `doctor` | 15 公共项 | 🟡 缺 `--json` | [E3] |
| `src/go.rs` | `internal/goflow` | 10 公共项 | 🟡 | 引导式 profile→bridge→record→gate；port.go 仍需用户/agent 编写 | [E42] |

### 1.2 类型/数据结构

| 概念 | rust-anything | golang-anything | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| 源语言 | `Lang` enum @ `src/lang/mod.rs:28`，16 个成员 | `Lang` @ `internal/model/types.go:12`，Python/Java | 🟡 | [E12] |
| 类型方言 | `RType`/`ts` 类型 | `Type` @ `internal/model/types.go:40`，8 个方法 | 🟡 子集 | [E26] |
| 参数 | `ts::exports::Param` | `model.Param` | ✅ 概念 | [E26] |
| 函数 | `ts::exports::Func` | `model.Func` | ✅ 概念 | [E26] |
| 单元 | `analyze`/`report` 的 unit | `model.Unit` | 🟡 | [E26] |
| 报告 | `analyze::Report` @ `src/analyze.rs:113` | `analyze.Report` @ `analyze.go:21` | ✅ | [E5] |
| 单元报告 | `analyze::UnitReport` | `analyze.UnitReport` @ `analyze.go:31` | ✅ | [E5] |
| Manifest | `bridge::Manifest` @ `src/bridge.rs:71`（`load`/`save`/`lib_name`） | `model.Manifest` @ `model/model.go:74` + `ReadManifest`/`WriteManifest` | 🟡 方法拆分 | [E13] |
| 检查结果 | `gate::Check` @ `src/gate.rs:17` | `gotarget.Check` @ `gate.go:27` | ✅ | [E14] |
| 风险 | `risks::Risk` @ `src/risks.rs:8`，34 个成员 | `model.Risk` @ `model/model.go:46` + `riskPattern` | 🟡 | [E15] |
| 录制行 | `app::Recorded` @ `src/app.rs:1752`（CLI 结构） | `cases.Recorded` @ `cases/gen.go:169`（用例行） | ⚠️ 同名不同义 | [E16][E25] |
| 通配 | `app` 的噪声处理 | `cases.Wildcard` | 🟡 | [E17] |
| 不可建模值 | `mismatch`/`js` 的 `$repr` | `cases.Opaque` | 🟡 | [E17] |
| 指纹 | `recording::RecordedFrom` | `model.RecordedFrom` | ✅ | [E18] |
| 端口条目 | `port_map::Port` | `analyze.Port` | 🟡 | [E5] |

### 1.3 核心函数/调用路径

| 能力 | rust-anything | golang-anything | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| 入口 | `run` @ `src/main.rs:856` → `run_app` @ `1750` → `AppCmd::*` | `Run` @ `cli.go:27` → `cmdAnalyze`…`cmdDoctor` | 🟡 | [E2][E3][E4][E23] |
| 分析 | `analyze` @ `src/analyze.rs:254` → `analyze_opts` | `Analyze` @ `analyze.go:50` → `Parse`×2、`summarize` | 🟡 | [E5][E23] |
| 桥接 | `bridge` @ `src/bridge.rs:1202` | `cmdBridge` @ `cli.go:179` + `WritePort` @ `codegen.go:22` | 🟡 | [E6][E23] |
| 生成 | `generate_cases` @ `src/harness.rs:151` | `Generate` @ `cases/gen.go:25` | ✅ | [E10] |
| 录制 | `record` @ `src/harness.rs:309` | `Record` @ `record.go:41` | 🟡 | [E7][E23] |
| 回放 | `diff` @ `src/harness.rs:1077` | `Diff` @ `diff.go:27` + `diffMain` @ `driver.go:491` | 🟡 | [E8][E23] |
| 门禁 | `gate` @ `src/gate.rs:811` | `Gate` @ `gate.go:37` | 🟡 | [E9][E23] |
| 进程 | `output`/`status`/`limit` @ `src/process.rs` | `Run` @ `proc.go:14` | ✅ | [E11] |
| 语言检测 | `Lang::detect` | `Detect` @ `analyze.go:256` | ✅ | [E12] |
| 端口清单 | `port_map::map` | `Ports` @ `analyze.go` | 🟡 | [E5] |

## 2. 功能契约核对

### 2.1 CLI 命令/参数

| 命令 | rust-anything | golang-anything | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| `analyze` | `[root="."] --json --out/-o --lang --whole-app` | `[repo="."] --lang --json --out/-o --whole-app` | ✅ 顶层 JSON（language/summary/packages/dependencies/warnings/schema/target/root/start_here）和 units[] 的 id/status/bridge/wave/deps/exports 等 rust 字段已对齐；units 按源文件夹分组，file_units[] 保留逐文件兼容视图；risks 同时有 rust 的 risk/severity/count/samples 和 Go 的 title/line/text；遍历读取 .gitignore/.ignore/.git/info/exclude 与仓库内生效的全局 exclude（规则相对进程工作目录；不读仓库根以上），混合语言逐语言警告；--whole-app 把 whole_app 嵌入普通 analyze JSON | [E2][E3] |
| `bridge` | `root unit --kind --out/-o --name --force --keep --batch --as-json --allocator` | `bridge <repo> <unit> --lang --out/-o --name --package --force --keep --batch --kind` | 🟡 `--batch` 已对齐；manifest 增加 `target: "go"`；`--kind c-shared` 与 `--kind wasm`（TS/JS）已实现；`--allocator`/`--as-json` ➖ | [E2][E3][E30] |
| `record` | `[crate_dir="."] --count 200 --inputs --module --resolve-from --node-arg --float-tolerance --ignore-key-order --no-ignore-key-order --from-tests --profile --device --pin-clock --no-pin-clock` | `[port-dir="."] --count --inputs --module --resolve-from --node-arg --float-tolerance --ignore-key-order --from-tests --profile --device --pin-clock --no-pin-clock --runs --timeout --node --ruby --python --java --javac` | ✅（不适用项） `--module`/`--resolve-from`/`--node-arg` 仅 TS/JS；`--ignore-key-order` 写入 manifest，`--no-ignore-key-order` 明确报错；`--profile`/`--device` 接受后明确报错 | [E2][E3] |
| `diff` | `[crate_dir="."] --profile --device --jni-libs --module --ignore-key-order --float-tolerance --redact --json --node-arg` | `[port-dir="."] --float-tolerance --redact --json --ignore-key-order --error-messages [--profile host]` | ✅（不适用项） 核心参数；`--ignore-key-order` 接受（map 按 key 比较）；JSON 含 `missing`/`trend` 与空数组；Android/Node 专属参数接受后明确报错 | [E2][E3] |
| `bench` | `[crate_dir="."] --min-ms --resolve-from --json --node-arg` | `[port-dir] --min-ms 200 --resolve-from --node-arg --json --python/--java/--node/--ruby` | ✅（语言子集） 核心参数；JSON 是 rust 的 BenchRow[]；resolve/node 参数仅 TS/JS；需先 record | [E40] |
| `fuzz` | `[crate_dir="."] --cases --seed --time --keep --resolve-from --json --node-arg` | `[port-dir] --cases 200 --seed --time --keep --resolve-from --node-arg --json --python/--java/--node/--ruby` | ✅（语言子集） 核心参数；JSON 用 rust 的 FuzzOutcome 顶层；resolve/node 参数仅 TS/JS；需先 record | [E41] |
| `gate` | `[crate_dir="."] --json --node-arg` | `[port-dir="."] --json` | ✅ `{passed, checks}`，字段 name/passed/detail/fix；失败退出 1；空 checks 为数组；`--node-arg` 明确报错 | [E2][E3] |
| `map` | `repo --crates --write --check --json` | `[repo="."] --crates --json --write --check` | ✅ | [E2][E3] |
| `doctor` | `--json` | `--json` | ✅ | [E2][E3] |
| `build` | `--profile --abi --api --ndk --jni-libs` | `build [dir] --json [--profile host]` | ✅（不适用项） `go build ./...`；Android/profile 参数接受后明确报错 | [E2][E30] |
| `profile` | `--json --lang` | `profile [repo] --timeout --json` | 🟡 Python/Node/Java | [E2][E30] |
| `go` | `--root --agent --function --lang --count --rounds --json` | `go --root --function --lang --count --json` | 🟡 引导式 profile→bridge→record→gate | [E2][E30] |
| `report` | `--out/-o --min-ms --json --node-arg --resolve-from` | `report [port] --no-diff --out/-o --min-ms --resolve-from --node-arg --json` | ✅（语言子集） Markdown+SVG+bench 卡片；嵌套 diff 使用 `total`/`missing` | [E2][E30] |
| `clean` | `--dry-run --force --json` | `clean [repo] --dry-run --json` | 🟡 | [E2][E30] |
| `setup` | `--agent --remove --dry-run --no-backup --json` | `setup --agent ... --repo --dry-run --remove --no-backup --json` | 🟡 项目本地多 agent；覆盖前写 `.golang-anything.bak` | [E2][E30] |
| `rules` | `--add --json` | `rules [repo] --add --json` | 🟡 | [E2][E30] |
| `mcp` | — | `mcp`（stdio） | 🟡 最小工具服务 | [E2][E30] |
| `app` | 7 个子命令 | `app record/replay/drift/front-door/shadow/wire/lift` | 🟡 CLI/HTTP 黑盒闭环已实现 | [E4][E30] |
| `enable`/`disable` | `--only --partial --force --json` / `--json` | `port-dir --json` | ✅（Python/Java/Node c-shared；Node/TS WASM） | [E2][E30] |
| `shadow`（单元） | `--out/-o` | `port-dir --out/-o --force --json` | ✅（Python/Java/Node c-shared；Node/TS WASM） | [E2][E30] |
| `package` | `--name --version --out --fallback --bin --original --dry-run --json` | `package <port-dir> --target DIR [--dry-run] [--json]` | ✅ c-shared 与 wasm 宿主安装；安装前 ABI/WASM、安装后 `cases.jsonl` 回放，缺库/坏 ABI 非零 | [E2][E30] |

### 2.2 输入/输出契约

| 契约 | rust-anything | golang-anything | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| 退出码 | 0/1/2 | 0/1/2 | ✅ | [E21] |
| `analyze` 默认 | Markdown | Markdown | ✅ | [E3] |
| `analyze` JSON | `rust-anything/analyze@1` | `rust-anything/analyze@1` + `target: "go"` | ✅ 顶层 language/summary/packages/dependencies/warnings 与 units[] 形状对齐；units 按源文件夹分组、loc 为逻辑行、risks 形状与排序对齐；file_units[] 额外保留逐文件 Go 字段 | [E5] |
| `bridge` 产物 | `rust/<name>/{Cargo.toml,src/lib.rs,src/port.rs,rust-anything.json}` | `go/<pkg>/{go.mod,port.go,golang-anything.json}` | 🟡 manifest 增加 `target: "go"` | [E6][E13] |
| `record` 产物 | `cases.jsonl` + `recorded-from.json` | 同名同格式 | ✅ | [E7][E18][E19][E20] |
| `record` 默认用例数 | 200/函数 | 200/函数 | ✅ | [E7] |
| `diff` 输出 | `passed/total` + path + 聚类 + `--redact` | `passed/total` + JSON path + 聚类 + `--redact` | ✅ | [E8][E19][E20] |
| `diff --json` | 有 | 有（`total`/`passed`/`failed`/`missing`/`mismatches`/`groups`/`stale_known`/`accepted`/`trend`；空数组不省略；Go 扩展 schema/skipped/sourceChanged/coverage/output） | ✅ | [E8] |
| `gate` 输出 | PASS/FAIL + `--json` | `{passed, checks}`；检查字段 name/passed/detail/fix | ✅ | [E9][E22] |
| 临时目录 | 共享 cargo target | Go 构建缓存 + `.golang-anything` | 🟡 | [E6] |

### 2.3 函数签名契约

| 契约 | 实现 | 状态 | 证据 |
| --- | --- | --- | --- |
| 所有端口函数返回尾部 `error` | `portSource` 生成 `(..., error)` | ✅ | [E6][E27] |
| Python 默认参数展开 | `record_driver.py` 用 `inspect.signature` | ✅ | [E7][E19] |
| TS/JS 默认参数展开 | `ts.go` 解析自包含表达式（字面量、运算、数组/对象、`Math.*` 等确定性内置调用），`record_driver.mjs` 补全省略的尾参；依赖原模块的表达式不生成省略调用 | ✅ | [E7][E33] |
| Java 泛型容器逐元素转换 | `RecordDriver.convertGeneric` | ✅ | [E7][E20] |
| 错误按 `Type: message` 的类型段比较 | 生成驱动的 `errType` | ✅ | [E8][E19] |
| API 签名逐参数/返回类型检查 | `gate.apiCheck` 用 `go/parser` | ✅ | [E9][E27] |
| 类型方言 | `model.Type` + `GoType`/`Zero`/`Bridgeable` | 🟡 子集 | [E26] |
| 不可桥接类型保留 | `Type.Bridgeable`/`Func.Bridgeable` | ✅ | [E26] |

### 2.4 文件/产物契约

| 文件 | 内容 | 状态 | 证据 |
| --- | --- | --- | --- |
| `cases.jsonl` | `{"fn","args","ok"|"err"}`，`$num`/`$bytes`/`$any`/`$repr` 标记 | ✅ | [E17][E19][E20] |
| `recorded-from.json` | `schema`、`lang`、`unit`、`sourceHash`、`casesHash`、`cases`、`recordedAt` | ✅ | [E18] |
| `golang-anything.json` | `schema`、`lang`、`root`、`unit`、`sourceRoot`、`module`、`package`、`goModule`、`sourceLines`、`functions`、`kept` | ✅ | [E13] |
| `port.go` | 头部注释、包名、签名、`errors.New("尚未移植: ...")` | ✅ | [E6][E27] |
| `.golang-anything/` | 录制驱动、diff 模块、测试基线 | ✅ | [E7][E8] |
| `go.mod` | `module golang-anything.local/<pkg>` | ✅ | [E6] |

## 3. 行为等价核对

### 3.1 录制/回放

| 行为 | rust-anything | golang-anything | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| 两次运行去噪 | 是 | 是 | ✅ | [E7][E21] |
| 差异变通配 | 是 | 是 | ✅ | [E7][E21] |
| 源码指纹 | 是 | 是 | ✅ | [E18] |
| 用例指纹 | 是 | 是 | ✅ | [E18] |
| 用例被编辑/删除检测 | 是 | 是 | ✅ | [E9] |
| 浮点容差 | 是 | `--float-tolerance` | ✅ | [E17] |
| NaN/Inf/-0 | 标记 | 标记 | ✅ | [E17] |
| bytes | 标记 | `$bytes` | ✅ | [E17] |
| 孤立代理项 | 标记/跳过 | `$repr` 跳过 | 🟡 | [E17] |
| 不可建模值 | `$repr` | `$repr` | ✅ | [E17] |
| 覆盖行 | 是 | 否 | ❌ | [E9][E30] |
| known-diffs | 是 | 否 | ❌ | [E9][E30] |
| 差异 path/聚类/redact | 是 | 否 | ❌ | [E8][E30] |

### 3.2 语义陷阱

| 语义 | 处理 | 状态 | 证据 |
| --- | --- | --- | --- |
| Unicode 小写/`isalnum` | Python 侧 `strings.ToLower` + `unicode.IsLetter/IsNumber` | 🟡 非 BMP 不同 | [E19] |
| UTF-16 vs rune | Java 侧显式 UTF-16 辅助函数 | ✅ 已测 | [E20] |
| 整数宽度 | Go `int64`/`int32`，生成值限 `int64` | 🟡 超界未覆盖 | [E19] |
| 除法/取模 | 记录用例覆盖负数 | ✅ | [E19] |
| map/哈希顺序 | 两次运行变通配 | ✅ | [E7] |
| 正则 | Go RE2，`analyze` 标风险 | 🟡 无 lookaround | [E15] |
| 时钟/随机 | 未固定 | ❌ | [E30] |
| JSON 往返 | 标记编解码 | ✅ | [E17] |
| 默认参数 | 录制时展开 | ✅ | [E7][E19] |
| 仅关键字参数 | 保留在 Python | ✅ | [E19] |
| 泛型容器 | Java `List<Integer>` 逐元素转换 | ✅ | [E20] |
| 异常 | 按类型段比较 | ✅ | [E8][E19] |
| 并发 | 两次运行去噪 | 🟡 | [E7] |
| 反射/动态类型 | 保留在源语言 | ✅ | [E26] |

### 3.3 验证证据

| 证据 | 结果 | 证据 |
| --- | --- | --- |
| Python fixture | 252/252，gate 通过 | [E19][E22] |
| TypeScript/JavaScript fixture | 246/246，gate 通过 | [E33] |
| Ruby fixture | 251/251，gate 通过 | [E34] |
| Java fixture | 299/299，gate 通过 | [E20][E22] |
| 官方真实案例 | vercel/ms 240、Fuse 3,414（+held-out 50）、colorsys 246、JDK 392，全部 gate 通过 | [E36]–[E39] |
| Acceptance A1–A11 | 11/11 PASS（macOS；Linux Docker `--privileged` 同） | [E43] |
| Substitutability SUB* | 32/32 PASS（Python/Java/Node c-shared 与 WASM） | [E44] |
| `go test -count=1 ./...` | 全绿 | [E21] |
| `go vet ./...` | 通过 | [E21] |
| `gofmt -l .` | 无输出 | [E21] |
| 对齐脚本 | CLI 34 入口缺口 0、AST 缺口 0、schema 缺口 0、alignment PASS | [E42] |
| CodeGraph 索引 | 过期（本仓库的索引早于 5.1.0 对齐）；以 `scripts/ast_contract.py` 的实时解析为准 | [E1] |

## 4. 一致性矩阵清单

### 4.1 静态结构

- [x] 核心闭环包存在：`analyze`、`gotarget`、`cases`、`drivers`、`proc` [E5]–[E11]
- [x] 类型方言：`model.Type` + `GoType`/`Zero`/`Bridgeable` [E26]
- [x] TypeScript/JavaScript、Python、Ruby、Java 解析器 [E5][E31][E32]
- [x] 生成 `port.go` 桩 [E6]
- [x] 生成 diff 驱动 [E8]
- [x] gate 12 项检查 [E9]
- [ ] 其余 5 种源语言（C、Kotlin、PHP、C#、PowerShell） [E30]
- [x] TypeScript/JavaScript、Python、Java、Ruby 的发现/导出/类型解析 [E31][E32]
- [x] `crates.toml` 的 Go module 对照（`internal/crates`）[E42]
- [x] 单元 shadow（Python/Java/Node c-shared；Node/TS WASM）[E30]
- [x] package 安装与回放（Python/Java/Node c-shared；Node/TS wasm）[E30]
- [x] profile/fuzz/report/mcp/setup/whole-app/app/lift/wire/drift（整应用自动映射仍是 🟡）[E42]
- [x] 名称冲突表（`Recorded`/`Risk`/`Report`/`Port`/`Check`/`Equal`）作为回归检查 [E25]

### 4.2 功能契约

- [x] 退出码 0/1/2 [E21]
- [x] `cases.jsonl` 格式 [E17][E19][E20]
- [x] `recorded-from.json` 指纹 [E18]
- [x] `golang-anything.json` manifest [E13]
- [x] `port.go` 签名与错误 [E6][E27]
- [x] API 签名检查 [E27]
- [x] `analyze` 默认 Markdown [E3]
- [x] `analyze` JSON schema 对齐 [E5]
- [x] 默认 `.`、`--out/-o`、`--name`、`--count 200`、`--inputs` [E3]
- [x] `--redact`、`--json`（diff）；`--ignore-key-order`（record 写入 manifest，diff 接受） [E3]
- [x] `map --write/--check/--crates` [E3]
- [x] `doctor --json` [E3]
- [x] 34 个顶层命令 + 7 个 `app` 子命令（CLI_PARITY 缺口 0） [E2][E3][E4][E42]

### 4.3 行为等价

- [x] 两次运行去噪 [E7]
- [x] 通配 [E7]
- [x] 源码/用例指纹 [E18]
- [x] 浮点容差 [E17]
- [x] NaN/Inf/-0/bytes [E17]
- [x] 错误类型比较 [E8][E19]
- [x] Python 默认参数展开 [E7][E19]
- [x] Java 泛型容器转换 [E7][E20]
- [x] TypeScript/JavaScript 与 Ruby 闭环 [E33][E34]
- [x] 四个官方案例（vercel/ms、Fuse.js、colorsys、Jdk） [E36][E37][E38][E39]
- [x] `bench`（进程内计时，TS/Python/Java/Ruby） [E40]
- [x] `fuzz`（新种子、`--keep`） [E41]
- [x] Unicode/UTF-16 用例 [E19][E20]
- [x] map 顺序变通配 [E7]
- [x] 覆盖行（只报告，不因此失败，与 rust 相同） [E9]
- [x] known-diffs（新增/超比例未点名时失败） [E9]
- [x] 差异 path/聚类/redact [E8]
- [x] 时钟/随机固定（`--pin-clock`，Python 与 Node/JS/TS 单元） [E42]
- [x] 并发与句柄（两次运行去噪；同句柄 8 线程 800 次） [E7][E44]
- [x] 真实仓库验证（vercel/ms、Fuse、colorsys、JDK） [E36]–[E39]

### 4.4 工程交付

- [x] README/STATUS/ALIGNMENT/CONSISTENCY [E29]
- [x] 单元测试 + 两条端到端测试 [E21]
- [x] gate 防作弊测试 [E21]
- [x] CodeGraph 索引与 MCP [E1]
- [x] 独立公开仓库与远程 main [E24]
- [x] Linux CI（`go test ./...` + 文档/契约检查）
- [x] Windows CI（`empty --effect-env` 的 env dedup 只在 Windows 可验证）
- [x] macOS 与 Python/JDK 矩阵（`.github/workflows/test.yml` 的 macOS job 跑完整套件；
  Windows job 安装 MinGW 后运行 c-shared/WASM 与相对端口路径回归）
- [x] LICENSE
- [x] 发行配置（GoReleaser + tag 工作流 + Dockerfile；尚未实际打 tag） [E45]
- [x] 版本策略与 CHANGELOG [E45]
- [x] 真实仓库试用报告（`ASSESSMENT.md`、`EVALUATION.md`、`STATUS.md` 官方案例）
- [x] 执行任意源码的沙箱/超时/环境隔离（`--sandbox`、`proc` 超时、sink 环境；Linux bwrap 分支需在容器内跑） [E42]

## 5. 证据索引

### 5.1 源码符号（S/C）

| ID | 类型 | 证据 | 复核命令 |
| --- | --- | --- | --- |
| E1 | C | CodeGraph 索引：927 文件、17,818 节点、67,956 边 | `codegraph status` |
| E2 | S | Rust CLI：`Cmd` @ `src/main.rs:53`（23 个成员）、`run` @ `856`、`run_app` @ `1750` | `codegraph node Cmd --file src/main.rs` |
| E3 | S | Go CLI：`Run` @ `golang-anything/internal/cli/cli.go:27`（7 命令 + version/help）、`cmdAnalyze`…`cmdDoctor` | `codegraph node Run --file golang-anything/internal/cli/cli.go` |
| E4 | S | Rust `AppCmd` @ `src/main.rs:518`（7 个成员） | `codegraph node AppCmd --file src/main.rs` |
| E5 | S | `analyze` @ `src/analyze.rs:254`；`Analyze` @ `internal/analyze/analyze.go:50`；`summarize` @ `132`；`Report` @ `21`；`UnitReport` @ `29`；`Port` @ `200` | `codegraph node Analyze --file golang-anything/internal/analyze/analyze.go` |
| E6 | S | `bridge` @ `src/bridge.rs:1202`；`WritePort` @ `internal/gotarget/codegen.go:22`；`portSource` @ `68`；`WriteManifest` @ `42` | `codegraph node WritePort --file golang-anything/internal/gotarget/codegen.go` |
| E7 | S | `record` @ `src/harness.rs:309`；`Record` @ `internal/gotarget/record.go:41`；`Generate` @ `internal/cases/gen.go:25`；`runDriver` @ `175`；`sameRun` @ `161` | `codegraph callees Record --file golang-anything/internal/gotarget/record.go` |
| E8 | S | `diff` @ `src/harness.rs:1077`；`Diff` @ `internal/gotarget/diff.go:27`；`diffMain` @ `driver.go:491`；`countCases` @ `71` | `codegraph callees Diff --file golang-anything/internal/gotarget/diff.go` |
| E9 | S | `gate` @ `src/gate.rs:811`；`Gate` @ `internal/gotarget/gate.go:37`；`literalsCheck` @ `278`；`testsCheck` @ `482`；`recordingCheck` @ `522`；`sizeCheck` @ `548` | `codegraph callees Gate --file golang-anything/internal/gotarget/gate.go` |
| E10 | S | `generate_cases` @ `src/harness.rs:151`；`Generate` @ `internal/cases/gen.go:25` | `codegraph node Generate --file golang-anything/internal/cases/gen.go` |
| E11 | S | `output`/`status`/`limit` @ `src/process.rs`；`Run` @ `internal/proc/proc.go:14` | `codegraph node Run --file golang-anything/internal/proc/proc.go` |
| E12 | S | `Lang` @ `src/lang/mod.rs:28`（16 个成员）；`Lang` @ `internal/model/types.go:12`；`Detect` @ `internal/analyze/analyze.go:256` | `codegraph node Lang --file src/lang/mod.rs` |
| E13 | S | `Manifest` @ `src/bridge.rs:71`（`load`/`save`/`lib_name`）；`Manifest` @ `internal/model/model.go:74`；`ReadManifest` @ `codegen.go:53` | `codegraph node Manifest --file golang-anything/internal/model/model.go` |
| E14 | S | `Check` @ `src/gate.rs:17`；`Check` @ `internal/gotarget/gate.go:27` | `codegraph node Check --file src/gate.rs` |
| E15 | S | `Risk` @ `src/risks.rs:8`（34 个成员）；`Risk` @ `internal/model/model.go:46`；`riskPatterns` @ `internal/pyparse/parse.go:478` / `internal/javaparse/parse.go:543` | `codegraph node Risk --file src/risks.rs` |
| E16 | S | `Recorded` @ `src/app.rs:1752`（CLI 结构）；`Recorded` @ `internal/cases/gen.go:169`（用例行） | `codegraph node Recorded --file src/app.rs` |
| E17 | S | `Encode`/`Normalize`/`Equal` @ `internal/cases/codec.go:26/97/168`；`Wildcard`/`Opaque` 同文件 | `codegraph node Equal --file golang-anything/internal/cases/codec.go` |
| E18 | S | `SourceHash` @ `internal/gotarget/record.go:289`；`CasesHash` @ `321`；Rust `recording::fingerprint`/`save_fingerprint`/`stale` | `codegraph node CasesHash --file golang-anything/internal/gotarget/record.go` |
| E23 | C | 核心调用路径 | `codegraph callees analyze/bridge/record/diff/gate --file …` |
| E25 | C | 名称冲突：`Recorded`/`Risk`/`Report`/`Port`/`Check`/`Equal` | `codegraph query Recorded`、`codegraph query Risk` 等 |
| E26 | S | 类型方言：`Type` @ `internal/model/types.go:40`；`Param`/`Func`/`Unit` @ `internal/model/model.go` | `codegraph node Type --file golang-anything/internal/model/types.go` |
| E27 | S | `apiCheck` @ `internal/gotarget/gate.go:141`；`signature`/`declSignature` 同文件 | `codegraph node apiCheck --file golang-anything/internal/gotarget/gate.go` |

### 5.2 测试与运行（T/R）

| ID | 类型 | 证据 | 复核命令 |
| --- | --- | --- | --- |
| E19 | R | Python fixture：252/252，gate 通过；覆盖 Unicode、默认参数、负 `maxLength`、`ValueError`；测试 `TestPythonLoop` @ `internal/cli/loop_test.go:202`，端口实现 `pythonPort` @ `:14` | `go test ./internal/cli -run TestPythonLoop`；或 `record /tmp/finalpy` → `diff` → `gate` |
| E20 | R | Java fixture：299/299，gate 通过；覆盖 UTF-16、`List<String>`、`List<Integer>`、`IllegalArgumentException`；测试 `TestJavaLoop` @ `internal/cli/loop_test.go:409`，端口实现 `javaPort` @ `:72` | `go test ./internal/cli -run TestJavaLoop`；或 `record /tmp/finaljava` → `diff` → `gate` |
| E21 | T | `go test -count=1 ./...` 全绿；`go vet ./...`；`gofmt -l .` 无输出；防作弊 `TestGateCheatGuards` @ `internal/cli/loop_test.go:237`、桩失败 `TestPythonStubFails` @ `:219` | 在 `golang-anything/` 执行 |
| E22 | R | gate 12 项检查（fmt/vet/build/test/behavior/api/unsafe/panic/literals/tests/recording/size） | `golang-anything gate /tmp/finalpy`、`/tmp/finaljava` |
| E28 | T | fixture 源码：`testdata/python/textkit/slug.py`、`testdata/java/.../TextKit.java` | `git ls-files testdata` |

### 5.3 仓库与文档（G）

| ID | 类型 | 证据 | 复核命令 |
| --- | --- | --- | --- |
| E24 | G | 公开仓库：https://github.com/shark2202/golang-anything；默认分支 `main`；初始提交 `27881fa` | `gh repo view shark2202/golang-anything --json url,visibility,defaultBranchRef` |
| E29 | G | 文档：`README.md`、`STATUS.md`、`ALIGNMENT.md`、`CONSISTENCY.md` | `git ls-files '*.md'` |
| E30 | S | 缺失命令/源语言的清单来自 `Cmd`/`AppCmd` 与 CodeGraph 符号差集 | `codegraph node Cmd --file src/main.rs`、`codegraph node AppCmd --file src/main.rs` |
| E31 | S | TypeScript/JavaScript 适配器：`internal/lang/ts.go`、`internal/drivers/ts.go`、`testdata/ts` | `go test ./internal/lang -run TestParseTS` |
| E32 | S | Ruby 适配器：`internal/lang/ruby.go`、`internal/drivers/ruby.go`、`testdata/ruby` | `go test ./internal/lang -run TestParseRuby` |
| E33 | R | TypeScript/JavaScript fixture 246/246；`TestTSLoop` @ `internal/cli/lang_loop_test.go` | `go test ./internal/cli -run TestTSLoop` |
| E34 | R | Ruby fixture 251/251；`TestRubyLoop` @ `internal/cli/lang_loop_test.go` | `go test ./internal/cli -run TestRubyLoop` |
| E35 | S | `--lang`/运行时参数：`internal/cli/cli.go`；`internal/lang/lang.go` | `go test ./internal/lang` |
| E36 | R | vercel/ms 240/240；`TestOfficialVercelMS` @ `internal/cli/real_world_test.go`；源码/端口在 `testdata/real/vercel-ms/` | `go test ./internal/cli -run TestOfficialVercelMS` |
| E37 | R | CPython colorsys 246/246；`TestOfficialColorsys` @ `internal/cli/real_world_test.go`；源码/端口在 `testdata/real/python-colorsys/` | `go test ./internal/cli -run TestOfficialColorsys` |
| E38 | R | JDK Jdk.java 392/392；`TestOfficialJDK` @ `internal/cli/real_world_test.go`；源码/端口在 `testdata/real/java-jdk/` | `go test ./internal/cli -run TestOfficialJDK` |
| E39 | R | Fuse.js relevance 3,414/3,414；`TestOfficialFuse` @ `internal/cli/real_world_test.go`；官方 cases/Go 端口在 `testdata/real/fuse/` | `go test ./internal/cli -run TestOfficialFuse` |
| E40 | R | `bench`：`internal/gotarget/bench.go`；驱动 bench 模式在 `internal/drivers/`；`TestOfficialVercelMS`/`TestOfficialColorsys`/`TestOfficialJDK` 末尾运行 `bench --min-ms 10` | `go test ./internal/cli -run 'TestOfficial'` |
| E41 | R | `fuzz`：`internal/gotarget/fuzz.go`、`cases.GenerateFresh`；`TestFuzzKeep` 验证 `--keep` 追加后 gate 失败 | `go test ./internal/cli -run TestFuzzKeep` |
| E42 | R | 对齐脚本：`scripts/cli_parity.py --check`、`schema_parity.py --check`、`ast_contract.py --check`、`cli_flows.py --check`、`alignment_check.py`；34 入口/15 契约/AST 缺口 0 | `python3 scripts/alignment_check.py` |
| E43 | R | Acceptance A1–A11：11/11 PASS（macOS 与 Linux Docker `--privileged` 各重跑） | `python3 scripts/verify_acceptance.py` |
| E44 | R | Substitutability SUB1–SUB19：32/32 PASS（Python/Java/Node c-shared 与 WASM 的 enable/disable/shadow/package） | `python3 scripts/verify_substitutability.py` |
| E45 | G | 发布与文档：`.goreleaser.yaml`、`.github/workflows/release.yml`、`docker/`、`CHANGELOG.md`；尚未实际打 tag | `git tag`、`go build ./...` |

## 6. 如何复现证据

```sh
# 1. 索引
codegraph init -y --local-only
codegraph status

# 2. Rust CLI 与 Go CLI
codegraph node Cmd --file src/main.rs
codegraph node AppCmd --file src/main.rs
codegraph node Run --file golang-anything/internal/cli/cli.go

# 3. 核心符号与调用路径
codegraph node analyze --file src/analyze.rs
codegraph callees Analyze --file golang-anything/internal/analyze/analyze.go
codegraph callees bridge --file src/bridge.rs
codegraph callees WritePort --file golang-anything/internal/gotarget/codegen.go
codegraph callees record --file src/harness.rs
codegraph callees Record --file golang-anything/internal/gotarget/record.go
codegraph callees diff --file src/harness.rs
codegraph callees Diff --file golang-anything/internal/gotarget/diff.go
codegraph callees gate --file src/gate.rs
codegraph callees Gate --file golang-anything/internal/gotarget/gate.go

# 4. 测试与行为
cd golang-anything
gofmt -l .
go vet ./...
go test -count=1 ./...

# 5. 仓库
gh repo view shark2202/golang-anything --json url,visibility,defaultBranchRef
git log --oneline -1
```

## 7. 优先级

| 优先级 | 内容 | 证据 |
| --- | --- | --- |
| P0 已完成 | CLI 契约：34 个入口、默认 `.`、`--out/-o`、`--name`、`--count 200`、`--inputs`、`map --write/--check`、`analyze` Markdown、`--redact`/`--json`、15 个 JSON 契约 | [E2][E3][E42] |
| P1 已收口 | mismatch path/聚类/redact、known-diffs、覆盖行、bench/from-tests/pin-clock、gate 的 behavior/comparison/notes | [E8][E9][E18][E42] |
| P2 已实现 | build、report、rules、clean、setup、mcp、app*、lift/wire/drift、profile、fuzz、bench、go；`package` 与 `enable`/`disable`/单元 shadow 覆盖 c-shared 与 WASM | [E42] |
| P3 剩余 | 更多源语言（C、Kotlin、PHP、C#、PowerShell）；整应用任意 CLI 的自动映射；发布产物实际打 tag；`not_applicable` 的人工逐条复核 | [E30][E45] |

> 说明：核心闭环、Substitutability 主路径与四个官方真实案例已有独立检查器证据；
> 不是“所有平台、所有语言、所有启发式完全等价”。剩余项列在 P3，不应宣称完成。
> 证据编号可直接在 §5 定位到源码行、测试或运行命令。


## 8. 本次新增：TypeScript/JavaScript 与 Ruby

| 语言 | 状态 | 证据 |
| --- | --- | --- |
| TypeScript/JavaScript | ✅ 已验证 246/246 | [E31][E33] |
| Ruby | ✅ 已验证 251/251 | [E32][E34] |
| Python | ✅ 已验证 252/252 | [E19] |
| Java | ✅ 已验证 299/299 | [E20] |
| C | ❌ 待实现 | [E30] |
| Kotlin | ❌ 待实现 | [E30] |
| PHP | ❌ 待实现 | [E30] |
| C# | ❌ 待实现 | [E30] |
| PowerShell | ❌ 待实现 | [E30] |
| Go | ➖ 按用户要求排除 | — |
| Rust | ➖ 目标语言 | — |

本次落地的 CLI 表面：

- `--lang` 接受 `typescript`/`ts`/`javascript`/`js`、`ruby`/`rb`、`python`/`py`、
  `java`、`c`、`kotlin`/`kt`、`php`、`csharp`/`cs`/`c#`、`powershell`/`pwsh`/`ps1`。
- `record` 增加 `--node`、`--ruby`、`--python`、`--java`、`--javac`、`--clang`、`--php`、
  `--pwsh`、`--kotlin`、`--dotnet`。
- `analyze` 自动识别 `.ts/.tsx/.mts/.cts/.js/.jsx/.mjs/.cjs` 和 `.rb`。
- 尚未实现的语言会在 `bridge`/`record` 处明确报“尚不支持”，不会静默产生错误端口。

仍未对齐的部分：

- C、Kotlin、PHP、C#、PowerShell 适配器。
- rust-anything 的 16 个顶层命令和 7 个 `app` 子命令。
- CLI 参数 P0：默认 `.`、`--out/-o`、`--name`、`--count 200`、`--inputs`、
  `map --write/--check`、`analyze` 默认 Markdown、`diff --redact/--json` 已完成。
- 真实仓库验证、Android/真机发行物。Linux/macOS/Windows 的 CI 矩阵与 Python/Node/
  c-shared/WASM 冒烟见 `.github/workflows/test.yml`；缺少 JNA/ffi-napi/Ruby 的宿主跳过。

## 9. 官方案例验证（当前目标）

| 语言 | 官方案例 | 来源 | 记录用例 | 结果 | 证据 |
| --- | --- | --- | ---: | --- | --- |
| TypeScript/JavaScript | vercel/ms | commit `4ff48ce`，MIT | 240 | 240/240，gate 通过 | [E36] |
| TypeScript/JavaScript | Fuse.js `relevance` | commit `edf2fb6`，Apache-2.0 | 3,414 | 3,414/3,414，gate 通过（float 1e-15） | [E39] |
| Python | CPython 3.13 `colorsys.py` | PSF-2.0 | 246 | 246/246，gate 通过 | [E37] |
| Java | JDK 21 `Jdk.java` facade | rust-anything 官方案例 | 392 | 392/392，gate 通过 | [E38] |

选择理由：取 rust-anything 官方真实运行中**最小且覆盖类型/错误/边界最集中**的三个案例。
vercel/ms 覆盖字符串解析、数字格式化、可选参数和 JS 数字格式化；colorsys 覆盖浮点、
元组、除零、NaN/Inf 和 Python `%`；Jdk 覆盖整数基数、溢出、位运算、URL 编码、Base64
和 Java `Double.toString`。Fuse.js、json-server、Prettier、ESLint 留作下一阶段。

复现：`go test ./internal/cli -run TestOfficial`；源码、Go 端口和许可证说明在
`testdata/real/`。

## 严格一致 / 语义一致 / 允许差异

详见 [INVARIANTS.md](INVARIANTS.md) 第 0 节：

- **严格一致**：oracle、录制不可变/指纹、类型方言、可桥接 API、错误不丢、逐用例行为、退出码、无模型调用、失败可见、防作弊、CLI 命令名/必选参数、必选 JSON 字段、整应用 shadow/前门/lift 判据。
- **语义一致**：录制域行为、覆盖、readiness/risk、AST 映射、whole-app、effects/DB 编码、流程图/序列图、组件图/架构图、性能、错误文本。
- **允许差异**：Rust 回桥 vs Go import、trycmd vs JSONL、Go 扩展、FFI/进程拓扑、源语言覆盖、启发式风险/AST、平台 CI（Android/真机；Linux/macOS/Windows 已覆盖）。

判定接口：

```sh
python3 scripts/verify_acceptance.py
python3 scripts/ast_contract.py --check
python3 scripts/cli_parity.py --check
python3 scripts/cli_flows.py --check
```
