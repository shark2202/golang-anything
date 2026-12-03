# golang-anything 评估报告

评估日期：2026-11-29  
评估对象：`/Users/mac/rust-anything/golang-anything`  
Git 基线：`db0a7f2`，工作树包含 `expectedShape` 修复与整应用 `app`/`wholeapp` 升级（见“已知工作树修改”）  
对比对象：`/Users/mac/rust-anything`（rust-anything）

## 1. 结论

**golang-anything 真实有用，函数级闭环与 CLI 整应用闭环均可用，但还不是 rust-anything 的完整等价替代。**

- 作为“把纯函数/导出函数移植到 Go，并用录制行为证明一致”的工具：**符合预期**。
- 作为“CLI/HTTP 整应用黑盒录制、回放、漂移检查、HTTP 影子代理和 CLI Go 前门”的工具：**符合预期**。
- 作为“rust-anything 的完整等价替代”或“一键把任意项目（含 HTTP 服务、实例方法、自动接线）转成 Go”：**不符合预期**。
- 它不是演示玩具：有真实官方案例、可回放用例、gate 门禁和实际项目使用证据；但功能面、语言覆盖和真实世界规模仍明显小于 rust-anything。

一句话定位：

> **golang-anything 是一个真实可用的 Go 函数级移植工具；它继承了 rust-anything 的“原始程序是事实来源”方法论，但远未达到 rust-anything 的功能面和真实世界覆盖度。**

## 2. 实测证据

### 2.1 仓库测试

```sh
cd /Users/mac/rust-anything/golang-anything
go test ./... -count=1
```

结果：全部通过。

```text
ok   golang-anything/internal/cases
ok   golang-anything/internal/cli
ok   golang-anything/internal/gotarget
ok   golang-anything/internal/javaparse
ok   golang-anything/internal/lang
ok   golang-anything/internal/model
ok   golang-anything/internal/pyparse
```

### 2.2 官方案例

```sh
go test ./internal/cli -run 'TestOfficial' -count=1 -v
```

结果：

```text
--- PASS: TestOfficialVercelMS
--- PASS: TestOfficialColorsys
--- PASS: TestOfficialJDK
--- PASS: TestOfficialFuse
ok   golang-anything/internal/cli
```

| 案例 | 用例数 | 结果 |
| --- | ---: | --- |
| vercel/ms | 240 | 240/240，gate 通过 |
| Fuse.js `relevance` | 3,414 | 3,414/3,414，gate 通过（float 1e-15） |
| CPython 3.13 `colorsys.py` | 246 | 246/246，gate 通过 |
| JDK 21 `Jdk.java` facade | 392 | 392/392，gate 通过 |

### 2.3 整应用 CLI/HTTP

新增 `app record/replay/drift/front-door` 和 `analyze --whole-app`。用临时 Python CLI fixture
验证：

```text
app record  7 条用例（no-args/help/version/unknown-flag/unicode/…）
app replay  7/7
front-door  7/7
app drift   原始 7/7 + Go 构建 7/7，无漂移
```

`app record` 会加入语义陷阱、两次运行去噪、标记 unstable；`app front-door` 生成
`go/app`，未接线的命令回退到原程序；`app replay` 比较 stdout/stderr/退出码/文件变化。

### 2.4 实际项目使用：WikiSkill → Go

在 `workspace/wikiskill-golang` 的移植中：

| 单元 | 用例 | 结果 |
| --- | ---: | --- |
| `score_rules.py` | 96 | 96/96，gate 通过 |
| `codex_identity.py` | 54 | 54/54，gate 通过 |

证据目录：

- `workspace/wikiskill-golang/proof/score-rules`
- `workspace/wikiskill-golang/proof/codex-identity`
- `workspace/wikiskill-golang/CONSISTENCY.md`

这说明 golang-anything 不只是“能生成代码”，而是能生成**可回放、可门禁、带源指纹**的 Go 端口。

### 2.5 使用中暴露的真实问题

这些不是文档里的假想问题，而是实际移植时遇到的：

1. **无结果函数的成功返回值被当成空切片**
   - `assert_requested_model` 返回 `None`，diff 却比较 `null != []`。
   - 已在工作树 `internal/gotarget/driver.go` 的 `expectedShape` 中修复：空结果显式视为 `nil`。
   - 这是 rust-anything 语义在 Go 比较器里的一个真实缺口。

2. **错误类型检查依赖字符串前缀**
   - Python 抛 `ValueError`、`ModelIdentityError`；Go 返回 `error`。
   - 端口必须写成 `ValueError: ...` 才能通过 `errType` 检查；否则 diff 会把“错误类型不一致”报出来。
   - 这证明检查有效，但也说明 Go 侧错误建模仍是字符串约定。

3. **Python 动态类型被推断成过窄类型**
   - `score_rules.finite(value)` 被推断成 `float64`，但原函数接受任意值并拒绝非数值。
   - 实际移植时把 manifest 参数改成 `any`，才覆盖 `None`、布尔、字符串的错误分支。
   - 说明自动类型推断需要“动态类型回退”。

4. **关键字参数、`Path`、资源上下文函数被保留**
   - `jsonl.loads_jsonl`（仅关键字参数）、`read_jsonl`（`str | Path`）、`results.verify`（资源上下文）没有进入自动桥接。
   - 这是正确的保守行为，但也意味着“全项目自动转换”不成立。

### 2.7 整应用审计修复（2026-11-29）

- 退出码：操作/用法错误 2；检查失败 1。
- HTTP 录制两遍去噪、normalizer、原仓库运行（无 fresh 时）。
- Shadow 不泄露具体 path/header/body 值，只记 hash/shape。
- 空 cases、无效 `--case`、错误仓库、超时用例不再静默成功。
- 前门拒绝覆盖不同 main.go；`app replay --port`、`app record --no-args/--no-fresh` 等补齐。
- 本轮之后已补齐 effects/DB sink、浮点容差/文件、库前门、`fuzz --keep=all`；完整 wire/lift 仍未实现。

### 2.6 根据 SkillAnything 评估（ASSESSMENT.md）的修复

收到 `ASSESSMENT.md` 后已处理其中可复现的确定问题：

| 问题 | 处理 | 验证 |
| --- | --- | --- |
| TS `number[]` 被 `joinTokensText` 拼成 `number [ ]`，无法桥接 | `ParseTSType` 先归一化 token 间空白的 `[ ]` | `internal/model`、`internal/lang` 回归测试 |
| 默认字符串语料没有纯数字/日期形态，`parse_port` 只录到错误 | 增加 `0`、`-1`、`42`、`3.14`、`00123`、`2024-01-01` | `internal/cases` 语料测试 |
| `tests` gate 把合理的 `.Skip(` 当成“删除测试”，ignored 不允许增加 | 只要求测试/断言数量不减少；忽略数只展示 | `go test ./...` |
| gate 的 size/panic/tests 总是扫描整个端口目录 | 新增 `portFiles` 作用域，可只检查端口自己的文件 | `internal/gotarget` |
| diff 只比较错误类型 | 新增 `errorMessages`/`--error-messages` 可选完整消息比较 | `internal/gotarget` |
| README 的 bench 结论过度概括 | 改为“以实测为准”，不预设 Go 更快/更慢 | 文档 |

仍未处理：

- `portFiles` 需要手动写入 manifest；`bridge` 还没有生成整工程作用域。
- `$repr` 用例仍跳过；错误消息比较是可选而非默认。
- Python 3.12 需要显式 `--python`；工具不会自动发现 Homebrew Python。
- `app wire` 生成 glue 契约，但调用仍需用户/agent 实现；`app lift` 只能验证，不能自动生成 glue。
- Shadow 构建侧已有 HTTP/SMTP sink，DB 命令被排除；原程序保持 live。
- `report` 无 bench 卡片；`mcp` 无完整 prompts；`rules` 无删除/校验；`profile` 已覆盖 Python/Node/Java；
  `setup` 不修改全局配置；`go` 不自动编写 port.go。
- effects/DB sink 已实现；剩余缺口见下节。

## 3. 与 rust-anything 对比

| 维度 | rust-anything | golang-anything |
| --- | --- | --- |
| 目标 | 把应用重写到 Rust，并证明行为不变 | 把函数/导出单元翻译成 Go，并证明行为不变 |
| 源语言 | TS/JS、Python、Go、Ruby、Java、C、Kotlin、PHP、C#、PowerShell；另有 whole-app | 当前实际支持 TS/JS、Python、Java、Ruby、C#（纯 Go 端口） |
| 桥接方式 | napi、PyO3、JNI、magnus、FFI、wasm 等原生绑定 | 直接 Go import；生成 diff 驱动，无 FFI |
| 记录/回放 | 完整闭环；JSON path、redact、coverage、known-diffs、from-tests、pin-clock 等 | 核心闭环；录制、回放、浮点容差、redact/json、bench、fuzz |
| 门禁 | 13 项左右；clippy、ported、unwrap、error-paths 等 | 12 项 Go 专用检查：fmt、vet、build、test、behavior、api、unsafe、panic、literals、tests、recording、size |
| 自动化 | `go`、`profile`、`shadow`、`enable/disable`、`report`、`package`、`app`、`mcp`、`setup` 等 | 核心闭环 + `bench/fuzz/map/doctor` + CLI/HTTP `app record/replay/drift/front-door`、HTTP `shadow`、`app lift` |
| 真实案例规模 | 大量真实项目；单案可达 10k–226k 用例 | 4 个官方回归案例 + 整应用 CLI fixture；单案 7–3,414 用例 |
| 成熟度 | 功能面广，真实世界覆盖深 | 核心语义扎实，但仍是早期、窄范围工具 |

**关键差异不是“谁更好”，而是目标不同：**

- rust-anything 是“重写整个应用”的平台。
- golang-anything 是“重写可桥接函数”的工具链。

## 4. 符合预期的部分

1. **闭环是真实的**
   - `analyze`、`bridge`、`record`、`diff`、`gate`、`bench`、`fuzz`、`map`、`doctor` 都可运行。
   - 录制保存源码/用例指纹，原始程序变化会让 gate 失败。

2. **门禁不是形式主义**
   - API 签名、行为回放、panic、unsafe、硬编码字面量、测试数量、录制完整性、体积都有检查。
   - 实际移植中确实拦住了错误类型、无结果比较等问题。

3. **官方回归有说服力**
   - 240、3,414、246、392 条用例全部通过，不是单个 happy path。

4. **使用方法清晰**
   - 默认位置参数 `.`，`--out/-o`、`--name`、`--count 200`、`--inputs`、`--float-tolerance` 等参数已经可用。
   - `analyze --json`、`diff --redact/--json`、`gate --json`、`map --json` 面向 agent 输出。

## 5. 不符合预期 / 风险

### 5.1 语言与功能面窄

- 支持 TS/JS、Python、Java、Ruby、C#；C# 只覆盖 public static 方法。
- C、Kotlin、PHP、PowerShell 未实现。
- 整应用覆盖 CLI/HTTP 黑盒、HTTP shadow、effects/DB；wire/lift、Android profile、
  打包安装未完全实现。

### 5.2 命令面已补齐，语义差异仍在

顶层命令入口缺失 0（`refresh` 目标不适用）；`enable`、`disable`、`package` 已实现
（S3–S5，`package` 是宿主安装），`record` 的 `--from-tests`、`--pin-clock`、
`--ignore-key-order` 与 `diff` 的 `--redact`、`--json`、差异聚类也已实现。
仍存在的差异是参数语义、默认值和输出 schema 的细节，由 `CLI_PARITY.md`
（`scripts/cli_parity.py --check`）逐项登记；未登记或新增的差异会让对齐检查失败。

### 5.3 只自动桥接纯函数/导出函数

- 整应用 CLI 通过黑盒录制/前门回退解决“先证明行为”，但**不会自动重写**实例方法、
  依赖注入、HTTP 服务或复杂对象模型。
- 类、回调、异步、全局状态、外部资源、动态类型仍需要人工判断或保留在原语言。
- 关键字参数、`Path`、资源上下文函数会被判为不可桥接。
- 这意味着它不能“一键把整个项目自动改写成纯 Go”。

### 5.4 文档漂移已设检查

生成文档（`CLI_PARITY.md`、`CLI_FLOWS.md`、`AST_CONTRACT.md`）由各自的 `--check` 和
`scripts/alignment_check.py` 校验；`STATUS.md` 与文档矛盾、或文档把已实现命令写成
“缺失/未实现”，会让对齐检查失败。历史数字仍以 `STATUS.md` 和实测为准。

### 5.5 跨语言互操作不保证

- 生成的 Go 端口和原语言运行时是两套执行环境。
- 错误类型、JSON 序列化、浮点/时间格式、空值形状都可能有差异。
- 它证明的是“用例行为”，不是“任意输入下完全同构”。

## 6. 建议

### 如果目标是“整应用 CLI 先跑起来”

```sh
golang-anything analyze <repo> --whole-app
golang-anything app record <repo> --inputs app-inputs.jsonl -- python3 cli.py
golang-anything app front-door <repo>
golang-anything app replay <repo> --build ./go/app/app
golang-anything app drift <repo> --build ./go/app/app
```

### 如果目标是“移植纯函数/确定性库”

值得用，推荐流程：

```sh
golang-anything analyze <repo>
golang-anything bridge <repo> <unit> --out ./go/<unit>
golang-anything record ./go/<unit>
# 人工实现 port.go
golang-anything diff ./go/<unit>
golang-anything gate ./go/<unit>
```

### 如果目标是“rust-anything 等价替代”

当前仍不够。需要优先补：

1. 更多语言适配器；
2. HTTP 服务器 whole-app、shadow/wire/lift、自动接线；
3. `profile`、`go`、`shadow`、`enable/disable`、`report`、`package`；
4. JSON path、known-diffs、from-tests、pin-clock；
5. 动态类型回退和更完整的 Python 类型推断；
6. 统一 gate 的 JSON schema 和错误模型；
7. 修复 `ALIGNMENT.md` 文档漂移；
8. 把 `expectedShape` 修复和回归测试提交到上游。

## 7. 最终判定

| 问题 | 回答 |
| --- | --- |
| 真实有用？ | **是**，在函数级 Go 移植和录制证明范围内 |
| 符合预期？ | **有条件符合**：核心闭环符合；全项目/全语言不符合 |
| 和 rust-anything 同一量级？ | **不是**；目标、覆盖面和成熟度都不同 |
| 支持“重写整个应用”吗？ | **部分支持**：CLI/HTTP 黑盒录制/回放/漂移、HTTP shadow、CLI 前门；wire/lift 和自动接线未实现 |
| 可以宣称“rust-anything 的 Go 版”吗？ | **不可以**；应称为“Go 目标、函数级、证据驱动的移植工具” |
| 值得继续投入？ | **值得**；函数级和 CLI 整应用都有真实用途，但应明确“不自动重写 OO/HTTP”的边界 |

## 8. 复现命令

```sh
cd /Users/mac/rust-anything/golang-anything
go test ./... -count=1
go test ./internal/cli -run 'TestOfficial' -count=1 -v

cd /Users/mac/rust-anything/workspace/wikiskill-golang
./scripts/verify.sh

cd proof/score-rules && /tmp/golang-anything gate .
cd ../codex-identity && /tmp/golang-anything gate .
```

## 9. 已知工作树修改

本次升级新增：

- `internal/app`：CLI/HTTP 整应用录制/回放/漂移、HTTP shadow、CLI Go 前门。
- `internal/wholeapp`：整应用入口/依赖/分批/决策计划。
- `internal/cli`：`analyze --whole-app`、`app record/replay/drift/front-door`。
- 测试：`internal/app/app_test.go`、`internal/wholeapp/wholeapp_test.go`。

另外，`internal/gotarget/driver.go` 的 `expectedShape` 已改为：

```go
func expectedShape(got []any) any {
	if len(got) == 0 {
		return nil
	}
	if len(got) == 1 {
		return got[0]
	}
	return got
}
```

原因：无结果函数成功返回时，原实现把空切片当成实际值，导致 `null != []`。该修复是本次 WikiSkill 移植中发现的真实缺陷，建议补一个回归测试后提交上游。
