# 架构与组件图

本文件说明两者的**角色对齐**，不是要求节点相同。目标产物不同，组件图/架构图必然不同；
验收标准是“同一阶段的职责、输入输出和失败语义等价”。

## 1. rust-anything 组件图

```mermaid
flowchart LR
    CLI["CLI / clap"] --> AN["analyze"]
    CLI --> BR["bridge / codegen"]
    CLI --> REC["record / harness"]
    CLI --> DIFF["diff / mismatch"]
    CLI --> GATE["gate"]
    CLI --> APP["app: record/replay/shadow/front-door/wire/lift/drift"]
    AN --> STATIC["静态分析: 单元/导出/风险"]
    BR --> PORT["Rust port + 生成绑定"]
    PORT --> BIND["napi / PyO3 / wasm / JNI / C ABI / magnus / PInvoke"]
    BIND <--> ORIG["原语言程序"]
    REC --> ORIG
    REC --> CASES["cases.jsonl + 指纹"]
    DIFF --> PORT
    DIFF --> CASES
    GATE --> PORT
    GATE --> CASES
    APP --> AORIG["原 CLI/HTTP 程序"]
    APP --> APORT["Rust 前门/绑定"]
    APP --> ACASES["rust/app-cases"]
    CLI --> AUX["profile / go / enable / disable / report / package / mcp / setup / rules"]
```

## 2. golang-anything 组件图

```mermaid
flowchart LR
    CLI["CLI / flag"] --> AN["analyze / wholeapp"]
    CLI --> BR["bridge / codegen"]
    CLI --> REC["record / drivers"]
    CLI --> DIFF["diff / generated driver"]
    CLI --> GATE["gate / 12 checks"]
    CLI --> APP["app: record/replay/shadow/front-door/wire/lift/drift"]
    AN --> STATIC["静态分析: 单元/导出/风险/整应用"]
    BR --> PORT["Go port.go"]
    PORT --> IMPORT["直接 Go import；无 FFI"]
    REC --> ORIG["原程序（Python/Java/TS/Ruby）"]
    REC --> CASES["cases.jsonl + 指纹"]
    DIFF --> PORT
    DIFF --> CASES
    GATE --> PORT
    GATE --> CASES
    APP --> AORIG["原 CLI/HTTP 程序"]
    APP --> APORT["Go 前门/回退"]
    APP --> ACASES["go/app-cases"]
    CLI --> BUILD["build / clean"]
```

## 3. 角色映射

| 职责 | rust-anything | golang-anything | 是否要求节点相同 |
| --- | --- | --- | --- |
| 命令入口 | clap | flag | 否；命令/参数语义要求一致 |
| 静态分析 | `analyze` + whole-app | `analyze` + `wholeapp` | 否；输出的入口/依赖/单元语义要求一致 |
| 端口生成 | `bridge` / `codegen` | `bridge` / `gotarget` | 否；API 形状要求一致 |
| 原程序调用 | `harness` / `record` | `record` / `drivers` | 否；录制语义要求一致 |
| 回放 | `diff` + 绑定 | `diff` + 直接 import | 否；逐用例行为要求一致 |
| 门禁 | `gate` | `gate` | 否；检查项角色一致 |
| 整应用 | `app` 7 子命令 | `app` 7 子命令（部分桩） | 否；输入/输出/退出语义要求一致 |
| 外部分发 | package / mcp / setup | package 已实现（c-shared 宿主安装）；mcp/setup 部分 | 否；目标模型不同 |

## 4. 数据流

### 单元端口

```text
源文件 → analyze → bridge(manifest+port 桩) → record(原程序) → cases.jsonl
                                                   ↓
                                        实现 port → diff → gate
```

### 整应用

```text
原程序 → app record → app-cases → app replay（构建）→ 报告
                              ↘ app shadow（HTTP 原程序响应，构建比较）
                              ↘ app front-door（回退壳）→ app wire → app lift
```

## 5. 架构不变量 vs 允许差异

**必须一致：**
- 阶段顺序：分析 → 生成 → 录制 → 实现 → 回放 → 门禁。
- 原始程序是期望来源。
- 录制不可静默修改；指纹可追溯。
- 失败必须非零退出并可定位。

**允许不同：**
- Rust 需要绑定层；Go 直接 import。
- Rust 前门是 clap/axum；Go 前门是 CLI 转发/HTTP 反向代理。
- 案例格式（trycmd vs JSONL）。
- 组件数量、包名、进程拓扑。
- 语言覆盖与命令面。

## 6. 图表验收标准

| 图 | 验收标准 | 证据 |
| --- | --- | --- |
| 流程图 | 每个 rust CLI 有步骤图；关键失败分支存在 | `CLI_FLOWS.md` |
| 序列图 | 每个 CLI 有参与者与消息顺序；与流程图一致 | `CLI_FLOWS.md` |
| 组件图 | 角色映射覆盖 CLI/分析/生成/录制/回放/门禁/整应用 | 本文件 |
| 架构图 | 数据流与控制流阶段一致；允许节点不同 | 本文件 |
| 组件图一致性 | **按角色/接口验收，不按节点名称验收** | 本文件第 3 节 |
| 架构图一致性 | **按阶段/数据流验收，不按进程/FFI 拓扑验收** | 本文件第 4 节 |

新增命令时：先更新 `scripts/cli_flows.py`，再更新本文件的角色映射；CI 检查
`CLI_FLOWS.md` 与 `CLI_PARITY.md` 是否同步。