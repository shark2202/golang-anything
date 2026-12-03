# rust-anything vs golang-anything 不变量

本文只列“必须保持”的不变量，以及两边允许不同的部分。命令级流程见
[CLI_FLOWS.md](CLI_FLOWS.md)；差距矩阵见 [ALIGNMENT.md](ALIGNMENT.md)。

状态：✅ 已满足；🟡 部分满足；➖ 目标模型不适用。


## 0. 严格一致 / 语义一致 / 允许差异

这是维护时的分类规则，不只是描述：

- **严格一致（S）**：不满足就 gate 失败，不能用“近似/启发式”解释。
- **语义一致（M）**：按录制域、行为阈值或角色/接口判定；允许实现不同。
- **允许差异（D）**：目标模型决定，必须记录，不要求对齐。

### 0.1 必须严格一致

| ID | 内容 | 对应既有不变量 |
| --- | --- | --- |
| S1 | 原始程序是唯一 oracle | I1 |
| S2 | 录制不可静默修改；cases/源码指纹完整 | I2/I3 |
| S3 | 共享类型方言与 case 标记格式 | I5 |
| S4 | 可桥接函数 API 签名（参数/返回/error） | I6 |
| S5 | 原程序抛错处端口不 panic/不返回零值 | I7 |
| S6 | 逐用例行为比较；每条 case 参与判定 | I11 |
| S7 | 退出码 0/1/2 语义 | I12 |
| S8 | record/diff/gate/bench 不调用模型 | I13 |
| S9 | 失败必须非零退出，redact 不隐藏失败 | I15 |
| S10 | 防作弊：硬编码值、删除测试、编辑 cases、unsafe/cgo | I10 |
| S11 | CLI 命令名与目标范围内必选参数 | CLI_PARITY |
| S12 | analyze/diff/gate/bench/fuzz/app 的必选 JSON 字段与数组空值形状 | schema tests |
| S13 | 整应用：客户端在 shadow 收原响应；前门回退可见；lift 仅回退 0 可 pure | A3/A4/A5 |
| S14 | 原调用点 API 不变：enable 前后宿主代码/配置只允许 shim 必需变更 | SUB1 |
| S15 | 宿主可稳定加载 Go 端口：C ABI/共享库/wrapper 可用 | SUB2 |
| S16 | enable 后走 Go；disable 后原文件 SHA-256 与 enable 前一致 | SUB4/SUB5 |
| S17 | 单元 shadow：原实现回答，Go 只比较；客户端不得收到 Go 响应 | SUB6 |
| S18 | package 安装后可加载并回放；缺失库/ABI 错误非零 | SUB7 |
| S19 | 不允许空桩假 enable；行为回放失败即 FAIL | SUB11 |
| S20 | 回桥 crate 可含 cgo；纯 port 仍禁止 unsafe/cgo，二者独立 gate | SUB8/S12 |

### 0.2 语义一致

| ID | 内容 | 判定方式 |
| --- | --- | --- |
| M1 | 录制域内行为等价 | cases 全匹配 + gate |
| M2 | 用例生成/陷阱覆盖 | 不要求同一组输入；要求风险覆盖可解释 |
| M3 | readiness/priority/risk | fixture 对照；允许启发式差异 |
| M4 | AST/模块/export 映射 | AST_CONTRACT，允许 N/A/adapted |
| M5 | whole-app 入口/依赖/决策 | 角色/阶段一致，不要求逐字 |
| M6 | effects/DB 编码与比较 | 录制字节/结构一致；平台差异显式 |
| M7 | 流程图/序列图 | 语义/顺序一致，不要求画法相同 |
| M8 | 组件图/架构图 | 角色/接口/数据流一致，不要求节点相同 |
| M9 | 性能/bench | 实测，不要求相同 |
| M10 | 错误消息文本 | 允许不同；`--error-messages` 时才严格 |

### 0.5 可替换性目标（Substitutability）

目标：与 rust-anything 严格一致地支持“原调用方不变，底层替换为 Go”。

- 严格判据：S14–S20 + `SUBSTITUTABILITY_ACCEPTANCE.md` SUB1–SUB12
- 独立检查器：`scripts/verify_substitutability.py`
- 当前状态：`SUBSTITUTABILITY_REPORT.json` 为 **28/28 PASS**（S1–S5；SUB4/5/6 覆盖
  Python/Java/Node c-shared 与 Node/TS WASM 的 enable/disable/shadow，SUB7 覆盖
  Python/Java/Node 安装与回放，SUB8 覆盖 c-shared/WASM 回桥的 `pure` 端口 gate，
  SUB1/2/3/4/5/6/7/8-WASM 覆盖 Go WASM + Node wrapper）
- D1 仅允许“Rust 原生绑定 vs Go C ABI”的传输技术差异；不允许行为/回退语义降级

### 0.3 允许差异

| ID | 差异 | 原因 |
| --- | --- | --- |
| D1 | Rust 原生绑定 vs Go C ABI | 仅传输技术不同；substitutability 契约必须严格一致 |
| D2 | trycmd vs JSONL app-cases | 生态不同 |
| D3 | Go 扩展字段/命令 | 目标需要，文档化 |
| D4 | 组件/进程/FFI 拓扑 | 物理实现不同 |
| D5 | 源语言覆盖 | 适配器进度不同 |
| D6 | 启发式风险/AST | 非 tree-sitter，需显式边界 |
| D7 | 平台 CI（Android/真机） | Linux、macOS、Windows 已由 `.github/workflows/test.yml` 覆盖；Go 目标没有 Android/JNI 绑定 |

### 0.4 判定接口

```sh
python3 scripts/verify_acceptance.py   # S 类可执行门禁
python3 scripts/ast_contract.py --check
python3 scripts/cli_parity.py --check
python3 scripts/cli_flows.py --check
```

M 类不能被“检查器全 PASS”替代；必须逐项引用 fixture/报告/图表。D 类只允许记录，不允许悄悄改变 S/M 语义。

## 1. 共同必须保持的不变量

| ID | 不变量 | 为什么 | golang-anything 状态 | 证据 |
| --- | --- | --- | --- | --- |
| I1 | **原始程序是唯一事实来源**：期望值必须来自运行原程序，不能由端口或文档推断 | 防止端口自证正确 | ✅ | `record`、`cases.jsonl`、`recorded-from.json` |
| I2 | **录制不可静默修改**：`cases.jsonl` 被编辑/删除、源程序在录制后变化，`gate` 必须失败 | 让证明可追溯 | ✅ | `recording` gate |
| I3 | **源码/用例指纹**：录制保存源树与用例哈希；重新录制才更新 | 防止上游变化静默通过 | ✅ | `SourceHash`、`CasesHash` |
| I4 | **两遍运行去噪**：同一用例运行两次；不一致的输出标为 wildcard/unstable，不能伪装成稳定期望 | 处理时间、UUID、顺序等噪声 | ✅ 单元/HTTP；🟡 CLI app 整案 unstable | `record`、`app record` |
| I5 | **共享类型方言**：`string/int/int64/float64/bool/bytes/[]T/map[string]T/opt[T]/any/opaque` | 两边端口可被同一套理解 | ✅ | `internal/model`、`internal/cases` |
| I6 | **可桥接导出 API 形状一致**：Go 端口的参数、返回、`error` 与原始签名一致 | 调用方无感替换/Go 调用方复用 | ✅ 对已桥接函数；🟡 仅简单签名 | `api` gate |
| I7 | **异常/错误不丢**：原程序抛错时端口必须返回错误，不能 panic、log.Fatal 或静默零值 | 错误路径也是行为 | ✅ | `panic` gate、`convPanic` |
| I8 | **不可建模值保留**：`opaque`/`$repr`/复杂类型不能被静默当成基础类型 | 避免假阳性 | ✅ 保留；🟡 `$repr` 回放跳过 | `Bridgeable`、diff skip |
| I9 | **gate 是完成定义**：至少 fmt/vet(或 clippy)、build、test、behavior、api、unsafe、panic、literals、tests、recording、size | “能编译”不等于“移植完成” | ✅ 12 项 Go 检查 | `internal/gotarget/gate.go` |
| I10 | **防作弊**：硬编码录制值、删除测试、编辑 cases、unsafe/cgo 必须被检查 | 防止用录制答案冒充实现 | ✅ | `literals/tests/recording/unsafe` |
| I11 | **行为比较必须逐用例**：不能用一个 happy path 或“看起来对”代替全部录制用例 | 防止选择性验证 | ✅ | `diff`、`behavior` gate |
| I12 | **退出码语义**：0 成功；1 检查/回放失败；2 用法/操作错误 | CI/脚本可依赖 | ✅ | CLI、`gate`、`diff` |
| I13 | **不调用模型**：record/diff/gate/bench 不调用 LLM；agent 只在 `go`/宿主流程中按需出现 | 证明可离线复现 | ✅ | 代码路径、`--agent` 仅显式 |
| I14 | **工作区隔离**：每条用例在临时目录/独立副本运行；`fresh` 文件从快照恢复 | 防止状态泄漏 | ✅ 单元；🟡 整应用部分 | `RunOne`、`app record --fresh` |
| I15 | **报告不隐藏失败**：有差异就非零退出；`redact` 只隐藏值，不隐藏失败 | 失败必须可见 | ✅ | `diff`、`app replay`、`app drift` |

## 2. 整应用额外不变量

| ID | 不变量 | golang-anything 状态 | 证据 |
| --- | --- | --- | --- |
| A1 | `app record` 的期望必须来自运行原 CLI/HTTP 服务，不是构建 | ✅ | `internal/app` |
| A2 | `app replay` 比较 stdout/stderr/exit/文件/effects 或 HTTP status/header/body/effects | ✅ CLI/HTTP | `app replay` |
| A3 | `app shadow` 客户端必须收到**原程序**响应；构建响应只用于比较，差异只记形状 | ✅ HTTP | `app shadow` |
| A4 | `app front-door` 未接线部分必须有可见回退，不能假装已纯 Go | ✅ | `GOLANG_ANYTHING_FALLBACK_LOG` |
| A5 | `app lift` 只有用例全过且回退数为 0 才能报告 pure Go | ✅ 检查；当前 wire 为桩，报告非纯 Go | `app lift` |
| A6 | `app drift` 有原程序变化/构建差异时必须非零退出 | ✅ | `app drift` |
| A7 | HTTP 整应用必须支持 `PORT`/`{port}`、ready 检查和每用例隔离 | ✅ | `startHTTP` |
| A8 | 出站副作用只能到达本地 sink；shadow 的构建必须用两个 sink 且不执行原数据库命令 | ✅ | `SinksForShadow`、`EventSink` |
| A9 | `--db-reset` 在用例/服务器运行前执行；`--db-dump` 在之后追加，二者进入 effects 比较 | ✅ CLI/HTTP | `EventSink.Reset/Take` |

## 3. 允许不同、不应要求相同

这些差异来自目标模型，不是缺陷：

| 维度 | rust-anything | golang-anything | 原因 |
| --- | --- | --- | --- |
| 目标 | Rust + 原生回桥（napi/PyO3/wasm/JNI/...） | 纯 Go 包 | 目标语言不同 |
| 原位替换 | `enable/disable`、shadow、package | Python/Java/Node c-shared 的 enable/disable/shadow；package 安装到显式宿主 | 传输层不同（C ABI）；行为/回退语义一致 |
| 单元范围 | 类/实例方法/复杂类型有路径 | 简单纯函数/静态方法优先 | 桥接面不同 |
| 整应用前端 | Rust clap/axum 前门 + wire/lift | Go CLI/HTTP 前门 + wire 桩 | 前端实现不同 |
| 案例存储 | trycmd 文件树 | `go/app-cases/*.jsonl` | 目标生态不同 |
| JSON schema | `rust-anything/*` | `golang-anything/*` | 前缀/字段不同 |
| 错误消息 | Rust 错误文本 | Go 错误文本；`errorMessages` 可选 | 运行时不同 |
| 性能 | Rust 端口 | Go 端口 | 不能假设同一性能 |
| 命令面 | 23 顶层 + 7 app | 子集 + Go 扩展 `build/clean` | 范围不同 |
| 源语言 | 10 种 | 4 种可用 | 适配器进度不同 |

## 4. 当前未完全满足的不变量

这些是后续必须补的，不应在文档中宣称满足：

1. **I6 全 API 形状**：只有可桥接函数；实例方法、自定义枚举、复杂容器仍被保留。
2. **I8 `$repr`**：diff 跳过不可建模值；没有“严格 opaque”比较。
3. **I9 gate 对标**：Go 用 vet/panic 等替代 clippy/unwrap/error-paths；检查名和 JSON schema 未完全一致。
4. **I14 整应用隔离**：CLI `--fresh`、effects/DB 与 HTTP `fresh`/effects/DB 已覆盖；`app record` 的 README/docs 示例扫描已实现（`--no-docs` 关闭），CLI 与 HTTP（本机 curl）文档里新增、但没有录制用例覆盖的示例都会在 `app drift` 的 `new` 里出现并非零退出（`unrecordedExamples`）。
5. **A3/A5 整应用**：HTTP shadow 构建侧已有 HTTP/SMTP sink 且排除 DB 命令；`app wire` 仍是分发桩，`app lift` 不能自动纯化。
6. **A8/I2/I4 整应用**：app record 的 unstable 处理比单元级弱；effects 文本按案例保存，尚未拆分 noise 字段。
7. **AST 映射**：`AST_CONTRACT.md` 现在先剥离注释/字符串（含 Rust raw string 与 Go 反引号模板）并排除 `#[cfg(test)]`，把函数分为 name、semantic、adapted、not_applicable、internal、gap；语义别名目标必须真实存在，stale 别名会让 `--check` 失败。对 5.1.0 基准真实缺口 0、未映射模块 0；非目标语言（C/Kotlin/PHP/C#/PowerShell/Swift）按目标不适用记录，不应宣称这些语言已对齐。

## 5. 维护协议

修改任一 CLI/行为时，按顺序更新：

1. 修改 `scripts/cli_flows.py` 的命令定义；
2. 运行 `python3 scripts/cli_flows.py` 生成 `CLI_FLOWS.md`；
3. 运行 `python3 scripts/cli_flows.py --check`；
4. 更新本文件的“状态/证据”；
5. 更新 `ALIGNMENT.md` 的逐命令矩阵；
6. 运行 `python3 scripts/ast_contract.py` 并确认 `AST_CONTRACT.md` 同步；
7. 运行：
   ```sh
   go test ./...
   go test ./internal/cli -run TestOfficial -count=1
   ```
8. 对 WikiSkill 等真实端口运行 `scripts/verify.sh`，确保 `gate` 仍通过。

新增不变量时，必须同时给出：
- 触发条件；
- 失败时的表现；
- 证据文件或测试；
- rust-anything 与 golang-anything 的状态。

## 6. 证据索引

- 单元证明：`proof/score-rules`、`proof/codex-identity`
- 整应用证明：`workspace/wikiskill-golang/proof/whole-app`
- 门禁实现：`internal/gotarget/gate.go`
- 录制/回放：`internal/gotarget/record.go`、`diff.go`、`internal/cases`
- 整应用：`internal/app`
- 命令流程：`CLI_FLOWS.md`
- 对齐矩阵：`ALIGNMENT.md`
