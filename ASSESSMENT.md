# golang-anything 可用性评估与 rust-anything 对比

- 日期：2026-11-29
- 评估对象：`/Users/mac/rust-anything/golang-anything`，version 0.1.0
- 实测基线：`04ffcce`（SkillAnything 移植与 318 条用例均在此基线上完成）
- 写作时仓库状态：`db0a7f2` 加上未提交的 `app`/`wholeapp` 升级与文档修改
- 参照对象：`/Users/mac/rust-anything`（rust-anything），705 个提交
- 方法：在真实项目 `workspace/SkillAnything` 的 Go 移植中完整使用（analyze、bridge、
  record、diff、gate、fuzz、bench），结合源码阅读和规模统计
- 环境：macOS arm64，Go 1.26.11，Python 3.9.6 / 3.12

## 一、结论

**golang-anything 真实有用，但只在“签名简单、边界清晰的纯函数单元”上符合预期。**

> 基线说明：本报告的实测证据来自 `04ffcce`。写作与提交期间，仓库已推进到 `db0a7f2`
> （gate 路径/literals 修复），工作树另有 `app`/`wholeapp` 升级和文档修改。因此 §4.5、§4.7
> 中“未实现/文档过期”的条目描述的是实测基线；当前工作树已补上 `app shadow`、whole-app
> 和部分文档修正。核心结论（函数级可用、整工程不能只靠 gate、不是 rust-anything 替代品）
> 不随这些改动变化。

- 当**录制回放与门禁证据工具**用：符合预期。它在 SkillAnything 移植中完成了 318 条用例的
  录制/回放和 12 项 gate 检查，并独立发现过真实语义差异。
- 当**自动转换器**用：不符合预期。它只生成桩，绝大多数真实函数因 `Path`、tuple、类方法、
  可变参数等被保留在源语言；端口仍需人/agent 编写。
- 当 **rust-anything 的 Go 对等替代**用：不符合预期，规模、语言覆盖、互操作和工程成熟度
  都差一个层级。

一句话：**方向正确、闭环能跑通的原型；边界诚实但很窄，文档和工程设施拖后腿。**

## 二、本次实测结果

### 2.1 在 SkillAnything 移植中的实际产出

| 步骤 | 结果 |
| --- | --- |
| `golang-anything analyze workspace/SkillAnything` | 列出 17 个单元、就绪度、风险和保留函数 |
| `bridge .../facade.py --out proof` | 11 个纯函数全部桥接成功 |
| `record`（Python 3.12 + `--inputs`） | 318 条用例 |
| `diff` | 318/318 匹配 |
| `gate` | 12/12 通过（fmt、vet、build、test、behavior、api、unsafe、panic、literals、tests、recording、size） |
| 更早的独立 Python fixture 上 `fuzz` | 抓到 `str.upper("ß")`：Python `"SS"` vs Go `"ß"` |

真实项目里，golang-anything 承担的是**纯核心的补充证据**。主要证据是另一套
`tests/compat_test.go` 差异测试（16 组场景，原版 vs Go 命令行）。这个分工本身就说明了它的
能力边界。

### 2.2 规模统计

| 指标 | golang-anything | rust-anything |
| --- | --- | --- |
| 实现行数（非测试） | 约 10,700 行 Go（`internal/`） | 约 76,862 行 Rust（`src/`） |
| 提交数 | 12 | 705 |
| 顶层命令 | 10 个 | 文档称 16 个 |
| `app` 子命令 | 4 个（record/replay/drift/front-door） | 7 个 |
| 源语言 | 4 个可用（TS/JS、Python、Java、Ruby） | 10 个 |
| 测试函数 | 50 个 | 大量（含真实项目回归） |
| CI / LICENSE | 无 / 无 | 有 |

## 三、真实有用的地方

1. **闭环确实成立**：`record` 跑原始程序、`diff` 回放 Go 端口、`gate` 一次性检查 12 项。
   318/318 和 12/12 不是纸面声明，是在 SkillAnything 上实际跑出来的。
2. **拒绝桥接是有效信息**：`bridge` 会列出每个保留函数及原因。它没有假装能处理
   `Path`、tuple、类方法；这让“哪些能证明、哪些只能另测”一开始就清楚。
3. **gate 能挡住一批作弊和回归**：API 签名、`unsafe`、`panic`、硬编码录制值、删除测试、
   编辑 `cases.jsonl`、原始程序变化、体积上限。
4. **fuzz 能发现录制遗漏**：在独立 fixture 上抓到了 Python 与 Go 的 Unicode 大小写差异，
   这正是“录制覆盖不到的地方”应有的价值。
5. **标准库、零依赖、易读易改**：`go build` 即可，适合作为方法验证或二次开发基座。

## 四、不符合预期的地方

### 4.1 TS/JS 的 `T[]` 完全不桥接（确定的 bug）

- `internal/lang/ts.go:856` 的 `joinTokensText` 用空格拼 token，`number[]` 变成
  `number [ ]`。
- `internal/model/typeparse.go:238` 只识别以 `[]` 结尾的类型。
- 实测：`number[]` 参数和 `number[]` 返回值都被保留；`Array<number>` 正常。
- 这是最常见的 TS 写法，直接抵消了 README 类型表里“`T[]` 可桥接”的承诺。

### 4.2 默认用例覆盖面浅

- `internal/cases/gen.go:108` 的字符串语料没有纯数字串。
- 实测 `parse_port(text: str)`：默认 14 条用例全部是错误结果；一个永远返回
  `ValueError` 的桩也能通过 `diff`/`gate`。
- 必须用 `--inputs` 或 `fuzz` 补；这不是文档里容易注意到的前置条件。

### 4.3 gate 假设“端口目录 = 一个单元”

- `goFiles(portDir)` 递归扫描整个目录，`size`/`panic`/`tests` 都按整棵树算。
- 整工程移植时，`size` 上限按 facade 的 113 行计算，必然失败；只能把 manifest 的
  `sourceLines` 改成整个原工程（3,744 行）才符合实际。
- 端口不能放在子模块：`diffGoMod` 生成的临时模块只带一个 `require`/`replace`，依赖模块
  自己的 `replace` 不传递，导致本地依赖无法解析。最终只能把证明端口放到根模块。

### 4.4 `tests` 检查与条件跳过冲突

- `testsCheck` 把源码中任何 `.Skip(` 计入 ignored，且 ignored 不允许增加；基线为 0 时
  永远失败。
- 差异测试里“缺 Python 时跳过”是合理行为，但 gate 无法通过；只能改成硬失败。
- 这是检查器假设过强，不是测试写得不对。

### 4.5 文档自相矛盾/过期（实测基线）

- `STATUS.md:44-45` 说 `bench` 已验证、`fuzz` 已测试，`STATUS.md:85-89` 又把二者列进
  “尚未覆盖”。
- `README.md:160` 说 `--inputs` 待实现，实际已实现（本次实测可用）。
- `README.md:97` 说“叶子函数通常比原语言慢”，实测 Go 在 Python/TS fixture 上快
  1.5x–4.4x；这句话至少应注明适用条件。
- 没有 CI，没有 LICENSE（实测基线；当前工作树已补上 `.github/workflows/test.yml`
  的 Linux/macOS/Windows 矩阵和 LICENSE）。
- 写作期间工作树已修正前两项并补充 app/whole-app 文档；此条保留为基线证据，说明这类
  文档漂移在没有 CI 的仓库里很容易发生。

### 4.6 错误比较与跳过规则

- `diff` 只比较错误类型（第一个冒号之前的文本），不比较消息；错误文本回归发现不了。
- `$repr` 用例直接跳过；无法建模的值不会被验证。

### 4.7 语言与命令覆盖仍很窄

- C、Kotlin、PHP、PowerShell 只接受 `--lang` 名字然后报“尚不支持”；C# 已支持
  public static 方法的 analyze/bridge/record/diff/gate。
- 实测基线时 `app` 只有 CLI 的 record/replay/drift/front-door；写作期间工作树新增
  `app shadow` 和 whole-app（`analyze --whole-app`、`internal/wholeapp`）。
- 仍未实现：`shadow`（单元级）、`wire`、`lift`、`enable`/`disable`、`package`、
  `profile`、`report`、`rules`、MCP、`--pin-clock`、`--from-tests`。
- 无 Android 构建、无报告卡。

### 4.8 与外部运行时的耦合

- `record` 默认用 `python3`。原项目里 6 个脚本在 Python 3.9 下无法导入，录制必须显式传
  `--python /opt/homebrew/bin/python3.12`；否则报错来源会被误认为是工具问题。

## 五、与 rust-anything 对比

| 维度 | rust-anything | golang-anything |
| --- | --- | --- |
| 定位 | 把多语言代码移植为 Rust，并通过 napi/PyO3/wasm/JNI 等桥回原语言 | 把代码移植为纯 Go，无回桥 |
| 规模 | 约 76,862 行 Rust，705 提交 | 约 10,700 行 Go，12 提交 |
| 命令面 | 16 个顶层命令 + 7 个 `app` 子命令 | 10 个顶层命令 + 4 个 `app` 子命令 |
| 源语言 | 10 个：TS/JS、Python、C、Go、Ruby、Java、Kotlin、PHP、C#、PowerShell | 5 个：TS/JS、Python、Java、Ruby、C# |
| 目标互操作 | 可在原语言里原地替换；`enable`/`disable` 有 kill switch | 纯 Go 包；调用方必须已经是 Go |
| 验证深度 | record/diff/gate、fuzz、bench、profile、go、shadow、from-tests、pin-clock、whole-app、app shadow/drift、package、rules、report、MCP | record/diff/gate、fuzz、bench、map、doctor、app record/replay/drift/front-door |
| 真实案例 | ESLint 10,192；Prettier 17,224；ffmpeg 226,447；Fuse 3,414；json-server；C#/PHP/Ruby/C 等 | vercel/ms 240；Fuse 3,414；colorsys 246；JDK 392；C# fixture 406 |
| 工程设施 | 大量 real-world 报告、pitfalls、CI、发布流程 | 4 份文档、无 CI、无 LICENSE、STATUS 与实现有出入 |
| 已知缺陷 | 有（Unicode、浮点、延迟 ACK 等），但写进 pitfalls 并有回归 | TS 数组、浅用例、gate 作用域、文档过期 |

### 5.1 关键差异是目标模型，不是完成度

- **rust-anything 是“替换”**：产物通过桥接回到原语言，调用方可以无感切换，所以有
  `enable`/`disable`、`shadow`、`package`、`lift`、front door。
- **golang-anything 是“重写”**：产物是纯 Go 包。README 说“调用方可以无感切换”，只对本来
  就是 Go 的调用方成立。
- 因此 rust-anything 的 profile、go、Android、MCP、app shadow 等能力，在 Go 目标上要么
  不适用，要么需要重新设计，不能简单按“功能数量”比较。

### 5.2 质量与成熟度

- rust-anything 是产品级工程：705 个提交、覆盖 10 种语言、真实项目回归、CI、发布流程。
- golang-anything 是 0.1.0 原型：核心闭环可用，边界条件、文档一致性、CI/License 都欠缺。
- 两者共享同一套方法论（原始程序是事实来源；录制 → 回放 → gate），所以 golang-anything
  可以看作 rust-anything 方法在 Go 上的轻量实现，而不是替代品。

## 六、适用性判断

| 使用场景 | 是否适合 | 说明 |
| --- | --- | --- |
| 纯函数/静态方法单元的行为证明 | 适合 | 签名简单、类型可桥接时，record/diff/gate 能给出可回放证据 |
| 把单个小库移植为 Go | 基本适合 | 需要人工写端口；复杂签名要写 facade |
| 整工程移植 | 不适合单独使用 | 需额外的命令行级差异测试；gate 的 size/panic 作用域需要调整 |
| 自动转换代码 | 不适合 | 只生成桩 |
| 替代 rust-anything | 不适合 | 语言、互操作、命令面、成熟度差距明显 |
| 作为方法验证/二次开发基座 | 适合 | 标准库、零依赖、代码可读 |

## 七、改进优先级

如果继续投入 golang-anything：

1. **修 TS `T[]` 桥接**：归一化 `\s*\[\s*\]`，补参数和返回值回归测试。
2. **改进默认输入语料**：加入数字串、日期样式、业务形态字符串；或在文档中把
   `--inputs`/fuzz 标为必做步骤。
3. **让 gate 区分单元端口与整工程端口**：`size`/`panic`/`tests` 应有作用域配置；
   `sourceLines` 应支持“整工程”语义。
4. **允许条件跳过**：`tests` 检查应区分“删除测试”和“环境缺失跳过”；否则差异测试无法
   在无 Python 环境下存在。
5. **支持端口模块的本地依赖**：diff 生成的临时模块需要继承端口的 `replace`，或提供
   `--port-module`/workspace 方案。
6. **补 CI、LICENSE、文档一致性**：修正 STATUS/README 与实现不符之处。
7. **明确“重写”而不是“无感替换”**：README 的调用方切换承诺需要限定为 Go 调用方。

## 八、复现与证据

本次评估使用的关键命令：

```sh
cd golang-anything
go build ./... && go test ./...          # 全部通过
go run . analyze ../workspace/SkillAnything
go run . bridge ../workspace/SkillAnything-golang/original \
  ../workspace/SkillAnything-golang/original/facade.py \
  --out ../workspace/SkillAnything-golang/proof --package skillproof --force
go run . record ../workspace/SkillAnything-golang \
  --python /opt/homebrew/bin/python3.12 \
  --inputs ../workspace/SkillAnything-golang/proof/inputs.jsonl
go run . diff ../workspace/SkillAnything-golang     # 318/318
go run . gate ../workspace/SkillAnything-golang     # 12/12
```

SkillAnything 侧的对应证据在：

- `workspace/SkillAnything-golang/GOALS.md`
- `workspace/SkillAnything-golang/STATUS.md`
- `workspace/SkillAnything-golang/EQUIVALENCE.md`
- `workspace/SkillAnything-golang/tests/compat_test.go`

## 九、附注

- 本报告的函数级实测和 318 条用例基线是 `04ffcce`；写作时仓库已推进到 `db0a7f2`
  （gate 路径与 literals 修复），工作树另有 `app`/`wholeapp` 升级。
- 本报告只新增 `ASSESSMENT.md`，未改动 golang-anything 的其他文件；工作树中的其余修改源自
  另一个并行会话，不属于本报告范围。
- 仓库里另有一份 `EVALUATION.md`（未跟踪，来自并行会话），与本报告相互独立。
- “有用/符合预期”的判断基于功能与证据，不基于宣传口径；golang-anything 自己标注为 0.1.0，
  以原型标准衡量，它的核心闭环是成立的。
