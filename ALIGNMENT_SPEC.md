# 对齐目标与验收标准

本文回答“怎样才算 rust-anything vs golang-anything 对齐”。结论先行：

- **不是源码/组件/节点逐一同构。**
- 共同目标是：同一套“原始程序是事实来源”的方法论，在 Go 目标上产生可验收的等价阶段。
- 对齐分五层；每层有独立验收证据，不能用一个 gate 通过代替全部。

## 1. 对齐层级

| 层级 | 名称 | 要求 | 当前状态 |
| --- | --- | --- | --- |
| L0 | 不变条件 | 共享不变量成立；允许差异被明确记录 | 🟡 见 `INVARIANTS.md` |
| L1 | 功能契约 | CLI 命令、参数、输入/输出、退出码一致 | ✅ 基准见 `ALIGNMENT_BASE.md`：对照 rust-anything 5.1.0（`e38671a`）34 入口、缺失命令/参数 0、15 个 JSON 契约 0 缺口（`CLI_PARITY.md`、`SCHEMA_PARITY.md`）；退出码表已有 |
| L2 | 静态/AST 映射 | 模块、导出、函数、类型、内部包有可追踪映射 | ✅ 对 5.1.0 真实缺口 0、未映射模块 0（N/A 185 有理由），`--check` 在 CI |
| L3 | 行为等价 | 每个已桥接单元/整应用有录制回放证据 | 🟡 官方 4 案例 + 2 单元 + WikiSkill |
| L4 | 工程运营 | CI、版本、发布、真实项目回归、文档同步 | 🟡 CI/版本已加，发布链未完成 |

## 2. 各层验收标准

### L0 不变量

必须全部满足：

- 原始程序是期望来源（I1）。
- 录制不可静默修改（I2/I3）。
- 两次运行噪声必须显式处理（I4）。
- 类型方言/API 形状/错误路径/opaque 不被静默改写（I5–I8）。
- gate 与防作弊检查成立（I9/I10）。
- 逐用例比较、退出码、无模型调用、隔离、失败可见（I11–I15）。
- 整应用 A1–A7。

验收：`INVARIANTS.md` 中每条有状态和证据；未满足项必须显式列出。

### L1 功能契约

对每个 rust-anything CLI：

1. 命令存在或明确标记 `➖`（目标模型不适用）。
2. 参数集合有逐项对照。
3. 输入/输出 schema、退出码有对照。
4. 缺失项必须在 `ALIGNMENT.md` 有差距说明。

自动检查：

```sh
python3 scripts/cli_parity.py --check
```

当前：rust 23 个顶层命令入口齐全；`refresh/enable/disable/shadow` 标为 `➖`（Rust 绑定层专属；Go 用 c-shared 的 enable/disable/shadow 覆盖）；`package` 已实现 c-shared 宿主安装；`go` 是引导式闭环。7 个 app 子命令均已有入口，但 `wire/lift` 仍是桩。

**L1 完成条件**：缺失命令 = 0（允许 `➖` 的除外），参数/输出/退出码逐项通过。

### L2 静态/AST 映射

至少要求：

- CLI：从 rust clap `Cmd`/`AppCmd` 和 Go switch 静态解析（已自动）。
- 源语言：模块/文件/导出函数/类型/保留原因可追踪。
- 内部包：rust 模块 → Go 包/函数有矩阵；不能只靠名字猜。
- 差异：任何缺失/改名/合并必须有记录。

验收：

```sh
python3 scripts/cli_parity.py --check
python3 scripts/cli_flows.py --check
```

当前：`scripts/ast_contract.py` 自动生成并分类（name / semantic / adapted / not_applicable / internal / gap），语义别名目标由 `--check` 和 `scripts/test_ast_contract.py` 校验，stale 别名会让检查失败。未实现模块和真实缺口仍列在 `AST_CONTRACT.md`，不因分类而隐藏。

**L2 完成条件**：内部映射有自动检查；新增/删除源函数会让检查失败或要求更新矩阵。

### L3 行为等价

分三级，不能混称：

1. **录制级**：该单元/整应用有 `cases` 且 `diff` 全过、`gate` 过。
2. **测试级**：只有 Go 测试/手工对照，没有录制。
3. **未验证**：没有行为证据。

验收：

```sh
golang-anything gate <port>
golang-anything diff <port>
golang-anything app replay <repo>
scripts/verify.sh
```

当前：

- 录制级：vercel/ms 240、Fuse 3,414、colorsys 246、JDK 392；WikiSkill `score_rules` 96、`codex_identity` 54。
- 整应用：WikiSkill CLI 3/3；HTTP fixture 3/3。
- 其余是测试级或未验证，不得称为行为等价。

**L3 完成条件**：目标范围内每个可桥接单元和每个 app 命令都有录制级证据；未桥接项明确标记。

### L4 工程运营

- CI 运行 `go test ./...`、`cli_flows --check`、`cli_parity --check`。
- 版本/CHANGELOG 可见。
- 真实项目回归（至少一个外部项目 + 官方案例）。
- 文档（CLI 流程、不变量、架构）与代码同步。
- 发布/打包链（如需要）。

当前：CI、版本、CHANGELOG 已有；发布/打包、完整真实项目回归未完成。

## 3. 图表一致性怎么验收

### 流程图 / 序列图

**要求语义一致，不要求像素/节点名一致。**

- 每个 rust CLI 必须有流程图和序列图。
- 图中的阶段顺序必须匹配实际命令：
  `analyze → bridge → record → diff → gate`（或该命令的真实阶段）。
- 失败分支（错误、非零退出、回退、差异）必须在图中可见。
- 由 `scripts/cli_flows.py` 生成，`--check` 防止文档漂移。

当前：31 个入口全部有流程图/序列图（`CLI_FLOWS.md`）。

### 组件图

**按角色/接口验收，不按节点名称验收。**

必须覆盖：

- CLI
- 静态分析
- 端口生成
- 原程序录制
- 回放
- 门禁
- 整应用
- 外部工具（profile/package/mcp 等，若存在）

允许不同：

- Rust 的绑定层 vs Go 的直接 import。
- 进程/FFI 拓扑。
- 包名和文件结构。

### 架构图

**按阶段/数据流验收，不按物理拓扑验收。**

- 原始程序 → 录制 → cases → 回放 → gate 的数据流必须等价。
- 分析 → 生成 → 实现 → 验证的控制流必须等价。
- Rust 的 napi/PyO3/... 与 Go 的直接 import 可以不同；只要“原程序是期望来源”和“门禁定义完成”成立。

## 4. 总体验收门

| 门 | 命令 | 通过条件 |
| --- | --- | --- |
| G0 文档 | `test -f INVARIANTS.md && test -f ARCHITECTURE.md && test -f ALIGNMENT_SPEC.md` | 文件存在 |
| G1 CLI 契约 | `python3 scripts/cli_parity.py --check` | 生成物同步；缺失项报告 |
| G2 流程图 | `python3 scripts/cli_flows.py --check` | 31 个入口同步 |
| G3 静态测试 | `go test ./...` | 全部通过 |
| G4 官方案例 | `go test ./internal/cli -run TestOfficial` | 4 个案例通过 |
| G5 单元证明 | `gate proof/score-rules proof/codex-identity` | 96/96、54/54 |
| G6 整应用 | WikiSkill `scripts/verify.sh` | 前门 3/3、drift 通过 |
| G7 不变量 | `INVARIANTS.md` | 未满足项显式列出 |

**注意**：G1 当前会报告缺失命令，不会因为“报告生成成功”就说明 L1 完成；L1 的完成条件是缺失项清零或标为 `➖`。

## 5. 当前等级结论

```text
L0 不变量：🟡 部分（未满足项已列）
L1 功能契约：🟡 命令入口齐全；5 个目标不适用；参数/输出和 wire/lift 仍部分
L2 静态：🟡 CLI 自动；内部映射手工
L3 行为：🟡 录制级只覆盖官方案例/两个单元/WikiSkill CLI
L4 运营：🟡 CI/版本有；发布链/广度不足
```

因此不能说“rust-anything 与 golang-anything 已完全一致”。可以说：

> 核心方法论、共同不变量、CLI 流程/序列图、函数级录制回放和 CLI/HTTP 整应用黑盒阶段已对齐；
> 功能面、内部 AST 映射、语言覆盖、发布链和完整行为证据仍未对齐。

## 6. 相关文档

- `ESSENCE.html`：第一性原理与本体论（替换等价 vs 观测等价）

- `INVARIANTS.md`：共同/整应用不变量与允许差异
- `CLI_FLOWS.md`：31 个 CLI 的流程图/序列图
- `CLI_PARITY.md`：CLI 静态解析缺失清单
- `ARCHITECTURE.md`：组件图/架构图与角色映射
- `ALIGNMENT.md`：逐命令、逐参数、逐包矩阵
- `EVALUATION.md`：真实使用评估