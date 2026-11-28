# 一致性矩阵清单

本文从三个维度核对 `rust-anything` 与 `golang-anything`：

1. **静态结构**：模块、包、类型、函数的对应关系。
2. **功能契约**：CLI 命令、参数、退出码、输入输出、产物格式。
3. **行为等价**：录制/回放、错误、数值、字符串、容器、并发等语义。

证据来源：CodeGraph v1.6.4 索引（Rust 532 个文件、Go 32 个文件，17,818 节点、
67,956 边）与两侧的 AST/CLI 解析。完整逐项矩阵见 [ALIGNMENT.md](ALIGNMENT.md)。

状态：✅ 一致；🟡 部分一致；❌ 缺失；➖ 目标语言专属，不适用；⚠️ 同名不同义。

## 0. 结论摘要

| 维度 | 结论 | 证据 |
| --- | --- | --- |
| 静态结构 | 核心闭环的包和函数已建立对应；CLI 表面和大部分命令缺失 | CodeGraph 符号矩阵 |
| 功能契约 | 退出码和 `cases.jsonl` 产物一致；参数、默认值、JSON schema 未完全一致 | CLI/AST 解析 |
| 行为等价 | 核心闭环在 fixture 上 91/91、105/105；真实仓库未验证 | `go test`、gate |
| 总体 | **核心闭环可用，未达到完全对齐** | 本文 §4 清单 |

## 1. 静态结构矩阵

### 1.1 模块/包

| rust-anything | golang-anything | 公共项（CodeGraph） | 状态 |
| --- | --- | --- | --- |
| `src/main.rs` | `main.go` + `internal/cli` | `Cmd`(23)、`AppCmd`(7)、`run`、`run_app` | 🟡 Go 7 命令 + version/help |
| `src/lib.rs` | 各包入口 | 模块导出 | 🟡 只导出已实现包 |
| `src/analyze.rs` | `internal/analyze` | 15 公共项 | 🟡 缺 whole-app/入口点/依赖图 |
| `src/bridge.rs` | `internal/gotarget` + `internal/model` | 28 公共项 | 🟡 缺别名解析/`--keep`/`--batch` |
| `src/codegen*.rs` | `internal/gotarget/codegen.go` + `driver.go` | ~102 公共项 | 🟡 只有 `port.go` 桩 + diff 驱动 |
| `src/harness*.rs` | `internal/cases` + `internal/drivers` + `record.go` | ~67 公共项 | 🟡 缺 bench/场景/陷阱目录 |
| `src/gate.rs` | `internal/gotarget/gate.go` | 11 公共项 | 🟡 12 项检查 |
| `src/recording.rs` | `record.go` + `model.RecordedFrom` | 12 公共项 | 🟡 缺 known-diffs/coverage |
| `src/mismatch.rs` | `internal/cases/codec.go` + 生成驱动 | 18 公共项 | 🟡 缺 path/聚类/redact |
| `src/process.rs` | `internal/proc` | 9 公共项 | ✅ |
| `src/walk.rs` | 标准库 `filepath.WalkDir` | 6 公共项 | 🟡 跳过规则分散 |
| `src/lang/mod.rs` | `internal/model` + 两个解析器 | 23 公共项 | 🟡 只支持 Python/Java |
| `src/lang/python.rs` | `internal/pyparse` | 9 公共项 | ✅ 核心 |
| `src/lang/java.rs` | `internal/javaparse` | 9 公共项 | ✅ 核心 |
| 其余 `src/lang/*.rs` | — | 72 公共项 | ❌ |
| `src/ts/*` | — | 45 公共项 | ❌ |
| `src/risks.rs` | `pyparse`/`javaparse` 风险表 | 11 公共项 | 🟡 34 标题 vs 30 条 |
| `src/crates.rs` + `crates.toml` | — | 2 公共项 | ❌ |
| `src/profile.rs` | — | 11 公共项 | ❌ |
| `src/fuzz.rs` | — | 4 公共项 | ❌ |
| `src/shadow.rs` | — | 2 公共项 | ❌ |
| `src/enable.rs` | — | 8 公共项 | ❌ |
| `src/report.rs` + `src/card.rs` | — | 8 公共项 | ❌ |
| `src/mcp.rs` + `src/mcp_prompts.rs` | — | 4 公共项 | ❌ |
| `src/setup.rs` | — | 8 公共项 | ❌ |
| `src/package.rs` | — | 8 公共项 | ❌ |
| `src/whole_app.rs` + `src/app.rs` + `src/app_shadow.rs` | — | 31 公共项 | ❌ |
| `src/lift.rs` + `src/wire.rs` + `src/drift.rs` | — | 15 公共项 | ❌ |
| `src/front_door*.rs` | — | 14 公共项 | ❌ |
| `src/http.rs` + `src/effects.rs` | — | 16 公共项 | ❌ |
| `src/android*.rs` | — | 13 公共项 | ➖ Android 专属 |
| `src/cache.rs` | — | 8 公共项 | ❌ |
| `src/error_paths.rs` | — | 6 公共项 | ❌ |
| `src/from_tests.rs` | — | 3 公共项 | ❌ |
| `src/pin.rs` | — | 5 公共项 | ❌ |
| `src/js_number.rs` | — | 2 公共项 | ➖ Go 数值映射 |
| `src/library.rs` + `src/port_map.rs` + `src/rules.rs` | — | 14 公共项 | ❌ |
| `src/doctor.rs` | `internal/cli` 的 `doctor` | 15 公共项 | 🟡 缺 `--json` |
| `src/go.rs` | — | 10 公共项 | ❌ |

### 1.2 类型/数据结构

| 概念 | rust-anything | golang-anything | 状态 |
| --- | --- | --- | --- |
| 源语言 | `Lang` enum @ `src/lang/mod.rs:28`，16 个成员 | `Lang` @ `internal/model/types.go:12`，Python/Java | 🟡 |
| 类型方言 | `RType`/`ts` 类型 | `Type` @ `internal/model/types.go:40`，8 个方法 | 🟡 子集 |
| 参数 | `ts::exports::Param` | `model.Param` | ✅ 概念 |
| 函数 | `ts::exports::Func` | `model.Func` | ✅ 概念 |
| 单元 | `analyze`/`report` 的 unit | `model.Unit` | 🟡 |
| 报告 | `analyze::Report` @ `src/analyze.rs:113` | `analyze.Report` @ `analyze.go:21` | ✅ |
| 单元报告 | `analyze::UnitReport` | `analyze.UnitReport` @ `analyze.go:31` | ✅ |
| Manifest | `bridge::Manifest` @ `src/bridge.rs:71`（`load`/`save`/`lib_name`） | `model.Manifest` @ `model/model.go:74` + `ReadManifest`/`WriteManifest` | 🟡 方法拆分 |
| 检查结果 | `gate::Check` @ `src/gate.rs:17` | `gotarget.Check` @ `gate.go:27` | ✅ |
| 风险 | `risks::Risk` @ `src/risks.rs:8`，34 个成员 | `model.Risk` @ `model/model.go:46` + `riskPattern` | 🟡 |
| 录制行 | `app::Recorded` @ `src/app.rs:1752`（CLI 结构） | `cases.Recorded` @ `cases/gen.go:169`（用例行） | ⚠️ 同名不同义 |
| 通配 | `app` 的噪声处理 | `cases.Wildcard` | 🟡 |
| 不可建模值 | `mismatch`/`js` 的 `$repr` | `cases.Opaque` | 🟡 |
| 指纹 | `recording::RecordedFrom` | `model.RecordedFrom` | ✅ |
| 端口条目 | `port_map::Port` | `analyze.Port` | 🟡 |

### 1.3 核心函数/调用路径

| 能力 | rust-anything | golang-anything | 状态 |
| --- | --- | --- | --- |
| 入口 | `run` @ `src/main.rs:856` → `run_app` @ `1750` → `AppCmd::*` | `Run` @ `cli.go:27` → `cmdAnalyze`…`cmdDoctor` | 🟡 |
| 分析 | `analyze` @ `src/analyze.rs:254` → `analyze_opts` | `Analyze` @ `analyze.go:50` → `Parse`×2、`summarize` | 🟡 |
| 桥接 | `bridge` @ `src/bridge.rs:1202` | `cmdBridge` @ `cli.go:179` + `WritePort` @ `codegen.go:22` | 🟡 |
| 生成 | `generate_cases` @ `src/harness.rs:151` | `Generate` @ `cases/gen.go:25` | ✅ |
| 录制 | `record` @ `src/harness.rs:309` | `Record` @ `record.go:41` | 🟡 |
| 回放 | `diff` @ `src/harness.rs:1077` | `Diff` @ `diff.go:27` + `diffMain` @ `driver.go:491` | 🟡 |
| 门禁 | `gate` @ `src/gate.rs:811` | `Gate` @ `gate.go:37` | 🟡 |
| 进程 | `output`/`status`/`limit` @ `src/process.rs` | `Run` @ `proc.go:14` | ✅ |
| 语言检测 | `Lang::detect` | `Detect` @ `analyze.go:256` | ✅ |
| 端口清单 | `port_map::map` | `Ports` @ `analyze.go` | 🟡 |

## 2. 功能契约核对

### 2.1 CLI 命令/参数

| 命令 | rust-anything | golang-anything | 状态 |
| --- | --- | --- | --- |
| `analyze` | `--json --out/-o --lang --whole-app` | `--lang --json` | 🟡 缺 `--out/-o`、`--whole-app`、默认 `.` |
| `bridge` | `--kind --out/-o --name --force --keep --batch --as-json --allocator` | `--lang --out --package --force` | 🟡 缺 `--name`、`--keep`、`--batch`、`-o` |
| `record` | `--count 200 --inputs --module --resolve-from --node-arg --float-tolerance --ignore-key-order --no-ignore-key-order --from-tests --profile --device --pin-clock --no-pin-clock` | `--runs --timeout --python --java --javac` | 🟡 缺 `--count`、`--inputs`、`--float-tolerance` 等 |
| `diff` | `--profile --device --jni-libs --module --ignore-key-order --float-tolerance --redact --json --node-arg` | `--float-tolerance` | 🟡 缺 `--redact`、`--json` |
| `gate` | `--json --node-arg` | `--json` | 🟡 检查名/schema |
| `map` | `--crates --write --check --json` | `--json` | 🟡 |
| `doctor` | `--json` | — | 🟡 |
| `build` | `--profile --abi --api --ndk --jni-libs` | — | ❌ |
| `bench` | `--min-ms --resolve-from --json --node-arg` | — | ❌ |
| `fuzz` | `--cases --seed --time --keep --resolve-from --json --node-arg` | — | ❌ |
| `profile` | `--json --lang` | — | ❌ |
| `go` | `--root --agent --function --lang --count --rounds --json` | — | ❌ |
| `enable`/`disable` | `--only --partial --force --json` / `--json` | — | ❌ |
| `report` | `--out/-o --min-ms --json --node-arg --resolve-from` | — | ❌ |
| `clean` | `--dry-run --force --json` | — | ❌ |
| `shadow` | `--out/-o` | — | ❌ |
| `package` | `--name --version --out --fallback --bin --original --dry-run --json` | — | ❌ |
| `app` | 7 个子命令 | — | ❌ |
| `mcp`/`setup`/`rules` | 各自参数 | — | ❌ |

### 2.2 输入/输出契约

| 契约 | rust-anything | golang-anything | 状态 |
| --- | --- | --- | --- |
| 退出码 | 0/1/2 | 0/1/2 | ✅ |
| `analyze` 默认 | Markdown | 人类可读表格 | ❌ |
| `analyze` JSON | `rust-anything/analyze@1` | `golang-anything/analyze@1` | 🟡 |
| `bridge` 产物 | `rust/<name>/{Cargo.toml,src/lib.rs,src/port.rs,rust-anything.json}` | `go/<pkg>/{go.mod,port.go,golang-anything.json}` | 🟡 |
| `record` 产物 | `cases.jsonl` + `recorded-from.json` | 同名同格式 | ✅ |
| `record` 默认用例数 | 200/函数 | 固定 150 | ❌ |
| `diff` 输出 | `passed/total` + path + 聚类 + `--redact` | `passed/total` + 用例号 + want/got | 🟡 |
| `diff --json` | 有 | 无 | ❌ |
| `gate` 输出 | PASS/FAIL + `--json` | PASS/FAIL + `--json` | 🟡 检查名/字段 |
| 临时目录 | 共享 cargo target | Go 构建缓存 + `.golang-anything` | 🟡 |

### 2.3 函数签名契约

| 契约 | 实现 | 状态 |
| --- | --- | --- |
| 所有端口函数返回尾部 `error` | `portSource` 生成 `(..., error)` | ✅ |
| Python 默认参数展开 | `record_driver.py` 用 `inspect.signature` | ✅ |
| Java 泛型容器逐元素转换 | `RecordDriver.convertGeneric` | ✅ |
| 错误按 `Type: message` 的类型段比较 | 生成驱动的 `errType` | ✅ |
| API 签名逐参数/返回类型检查 | `gate.apiCheck` 用 `go/parser` | ✅ |
| 类型方言 | `model.Type` + `GoType`/`Zero`/`Bridgeable` | 🟡 子集 |
| 不可桥接类型保留 | `Type.Bridgeable`/`Func.Bridgeable` | ✅ |

### 2.4 文件/产物契约

| 文件 | 内容 | 状态 |
| --- | --- | --- |
| `cases.jsonl` | `{"fn","args","ok"|"err"}`，`$num`/`$bytes`/`$any`/`$repr` 标记 | ✅ |
| `recorded-from.json` | `schema`、`lang`、`unit`、`sourceHash`、`casesHash`、`cases`、`recordedAt` | ✅ |
| `golang-anything.json` | `schema`、`lang`、`root`、`unit`、`sourceRoot`、`module`、`package`、`goModule`、`sourceLines`、`functions`、`kept` | ✅ |
| `port.go` | 头部注释、包名、签名、`errors.New("尚未移植: ...")` | ✅ |
| `.golang-anything/` | 录制驱动、diff 模块、测试基线 | ✅ |
| `go.mod` | `module golang-anything.local/<pkg>` | ✅ |

## 3. 行为等价核对

### 3.1 录制/回放

| 行为 | rust-anything | golang-anything | 状态 |
| --- | --- | --- | --- |
| 两次运行去噪 | 是 | 是 | ✅ |
| 差异变通配 | 是 | 是 | ✅ |
| 源码指纹 | 是 | 是 | ✅ |
| 用例指纹 | 是 | 是 | ✅ |
| 用例被编辑/删除检测 | 是 | 是 | ✅ |
| 浮点容差 | 是 | `--float-tolerance` | ✅ |
| NaN/Inf/-0 | 标记 | 标记 | ✅ |
| bytes | 标记 | `$bytes` | ✅ |
| 孤立代理项 | 标记/跳过 | `$repr` 跳过 | 🟡 |
| 不可建模值 | `$repr` | `$repr` | ✅ |
| 覆盖行 | 是 | 否 | ❌ |
| known-diffs | 是 | 否 | ❌ |
| 差异 path/聚类/redact | 是 | 否 | ❌ |

### 3.2 语义陷阱

| 语义 | 处理 | 状态 |
| --- | --- | --- |
| Unicode 小写/`isalnum` | Python 侧 `strings.ToLower` + `unicode.IsLetter/IsNumber` | 🟡 非 BMP 不同 |
| UTF-16 vs rune | Java 侧显式 UTF-16 辅助函数 | ✅ 已测 |
| 整数宽度 | Go `int64`/`int32`，生成值限 `int64` | 🟡 超界未覆盖 |
| 除法/取模 | 记录用例覆盖负数 | ✅ |
| map/哈希顺序 | 两次运行变通配 | ✅ |
| 正则 | Go RE2，`analyze` 标风险 | 🟡 无 lookaround |
| 时钟/随机 | 未固定 | ❌ |
| JSON 往返 | 标记编解码 | ✅ |
| 默认参数 | 录制时展开 | ✅ |
| 仅关键字参数 | 保留在 Python | ✅ |
| 泛型容器 | Java `List<Integer>` 逐元素转换 | ✅ |
| 异常 | 按类型段比较 | ✅ |
| 并发 | 两次运行去噪 | 🟡 |
| 反射/动态类型 | 保留在源语言 | ✅ |

### 3.3 验证证据

| 证据 | 结果 |
| --- | --- |
| Python fixture | 91/91，gate 通过 |
| Java fixture | 105/105，gate 通过 |
| `go test -count=1 ./...` | 全绿 |
| `go vet ./...` | 通过 |
| `gofmt -l .` | 无输出 |
| CodeGraph 索引 | 927 文件，17,818 节点，67,956 边 |

## 4. 一致性矩阵清单

### 4.1 静态结构

- [x] 核心闭环包存在：`analyze`、`gotarget`、`cases`、`drivers`、`proc`
- [x] 类型方言：`model.Type` + `GoType`/`Zero`/`Bridgeable`
- [x] Python/Java 解析器
- [x] 生成 `port.go` 桩
- [x] 生成 diff 驱动
- [x] gate 12 项检查
- [ ] 其余 7 种源语言
- [ ] `ts/*` 等价物
- [ ] `crates.toml` 的 Go module 对照
- [ ] profile/fuzz/shadow/report/mcp/setup/package/whole-app/app/lift/wire/drift
- [ ] 名称冲突表（`Recorded`/`Risk`/`Report`/`Port`/`Check`/`Equal`）作为回归检查

### 4.2 功能契约

- [x] 退出码 0/1/2
- [x] `cases.jsonl` 格式
- [x] `recorded-from.json` 指纹
- [x] `golang-anything.json` manifest
- [x] `port.go` 签名与错误
- [x] API 签名检查
- [ ] `analyze` 默认 Markdown
- [ ] `analyze` JSON schema 对齐
- [ ] 默认 `.`、`--out/-o`、`--name`、`--count 200`、`--inputs`
- [ ] `--redact`、`--json`（diff）、`--ignore-key-order`
- [ ] `map --write/--check/--crates`
- [ ] `doctor --json`
- [ ] 16 个顶层命令 + 7 个 `app` 子命令

### 4.3 行为等价

- [x] 两次运行去噪
- [x] 通配
- [x] 源码/用例指纹
- [x] 浮点容差
- [x] NaN/Inf/-0/bytes
- [x] 错误类型比较
- [x] Python 默认参数展开
- [x] Java 泛型容器转换
- [x] Unicode/UTF-16 用例
- [x] map 顺序变通配
- [ ] 覆盖行
- [ ] known-diffs
- [ ] 差异 path/聚类/redact
- [ ] 时钟/随机固定
- [ ] 并发压力验证
- [ ] 真实仓库验证

### 4.4 工程交付

- [x] README/STATUS/ALIGNMENT/CONSISTENCY
- [x] 单元测试 + 两条端到端测试
- [x] gate 防作弊测试
- [x] CodeGraph 索引与 MCP
- [ ] CI（Linux/Windows/macOS + Python/JDK 矩阵）
- [ ] LICENSE
- [ ] 发行物（二进制、Homebrew/npm）
- [ ] 版本策略与 CHANGELOG
- [ ] 真实仓库试用报告
- [ ] 安全评估（执行任意源码的沙箱/超时/环境隔离）

## 5. 优先级

| 优先级 | 内容 |
| --- | --- |
| P0 | CLI 契约：默认 `.`、`--out/-o`、`--name`、`--count 200`、`--inputs`、`--redact`、`--json`、`map --write/--check`、`analyze` Markdown/schema |
| P1 | 内部函数：mismatch path/聚类/redact、风险目录收敛、Go module 对照表、bench/from-tests/pin-clock、gate error-paths/known-diffs/coverage |
| P2 | 缺失命令：build、enable/disable、shadow、report、rules、clean、setup、mcp、package、app*、lift/wire/drift、profile、fuzz、bench、go |
| P3 | 更多源语言：TS/JS、C、Ruby、Kotlin、PHP、C#、PowerShell |

> 说明：行为等价目前只证明了两条 fixture 闭环；真实仓库、并发、跨平台和覆盖行仍未验证。
> 本清单是“当前状态”，不是“已完成”的宣称。
