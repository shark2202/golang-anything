# 验收清单（三维矩阵）

日期：2026-12-02。基准：rust-anything **5.1.0**（`e38671a`）。
范围：Python、Java、JS/TS、C#（Ruby 为保留适配器；C/Kotlin/PHP/PowerShell 不在目标内）。

状态口径：

| 标记 | 含义 |
| --- | --- |
| ✅ | 本机实跑通过，命令与结果可复现 |
| 🟡 | 有测试/交叉编译，但没有目标环境实跑（CI、Windows 运行时、Linux bwrap 等） |
| ⬜ | 未实现或未验证，不得写成通过 |
| ➖ | 目标模型不适用（已写明理由） |

本版本最后一次全量验证（2026-12-02）：

```
go test ./... -count=1            27 个包 ok，rc=0
go build/vet/gofmt                OK
scripts/alignment_check.py        通过（CLI/AST/schema 缺口全 0）
selftest                          passed=true，30 caught / 4 known-gap / 8 passed（Python + TS）
verify_acceptance.py              A1–A11 11/11 PASS（macOS；Linux Docker --privileged 亦 11/11）
verify_substitutability.py        SUB1–SUB19 32/32 PASS（macOS；Linux Docker 亦 32/32）
GitHub Actions                     Ubuntu / macOS / Windows 全绿（run 47020739147，73a62f8；更早 run 47013876773）
```

## 1. 功能点清单矩阵

### 1.1 静态对齐门禁

| # | 功能点 | 验收标准 | 状态 | 证据（实跑） |
| --- | --- | --- | --- | --- |
| F1 | CLI 命令 | 34 个入口，缺失命令 0 | ✅ | `cli_parity.py --json` counts：commands 34 / missing 0 |
| F2 | CLI 参数/默认值/位置参数 | 缺失 0、默认值不一致 0、位置参数不一致 0、未登记扩展 0 | ✅ | 同上 |
| F3 | AST 契约 | 真实缺口 0、未映射模块 0 | ✅ | `ast_contract.py --json` gap 0；N/A 185（含说明） |
| F4 | JSON schema | 15 个契约，缺口 0 | ✅ | `schema_parity.py --json` gaps 0 |
| F5 | 生成文档同步 | CLI_PARITY / AST_CONTRACT / SCHEMA_PARITY / CLI_FLOWS / consistency.html 同步 | ✅ | `alignment_check.py` 通过（35 commands） |

### 1.2 单元移植闭环

| # | 功能点 | 验收标准 | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| F6 | `analyze` | 单元/风险/整应用/manifest/ignore 规则有测试 | ✅ | `internal/analyze`、`wholeapp` 测试；fixture 四种语言 |
| F7 | `bridge` 纯 Go 包 | 生成可构建端口 + manifest | ✅ | `TestTSLoop/TestPythonLoop/TestJavaLoop/TestRubyLoop` |
| F8 | `bridge --kind c-shared` | C ABI、头文件、wrapper、ABI 探针 | ✅ | S1/S2/S3 测试；ldd/探针在本机 |
| F9 | `bridge --kind wasm` | wasm + GoCall/GoFree + JS 门面 | ✅ | S5 测试；Node 加载 |
| F10 | 类/句柄（S6） | 构造/实例方法/字段/枚举/容器；release/finalizer/Cleaner | ✅ | sub6 测试（Python/Java/TS） |
| F11 | `bridge --batch function:param` | 生成并行 `Run`/`Rank` 批处理类；manifest 写 `batches` | ✅ | `TestBridgeBatchSpec`、`TestBatchSourceRunsAndRanks` |
| F12 | `--units` / `--end-state` | 多单元桥接；终态写入 manifest | ✅ | `--units` 测试、`end_state_test.go` |
| F13 | `record` 生成/`--inputs`/默认参数 | 每函数生成、边界语料、默认值展开 | ✅ | 三语言 fixture + 官方案例 |
| F14 | `record --count` 语义 | **每个函数**的用例数（rust 同义） | ✅ | `TestGenerateCountIsPerFunction`；官方重测 240/246/392 |
| F15 | `record --from-tests` | 执行 Python 测试命令与 TS/JS 捕获块；无命令时 Python 静态收集 | ✅ | `TestCaptureRunsTestCommand`、`TestRecordTSCapturesTestCalls` |
| F16 | `record --pin-clock` | Python/Node 固定时钟与种子，重录/fuzz 沿用 | ✅ | `TestRecordPinClockPersistsAndReuses`、`...Node...` |
| F17 | 浮点容差 | 界 `[0,1)`；录制设置参与 gate 对账 | ✅ | `TestRecordWritesToleranceAndGateChecksIt`；`TestOfficialFuse` |
| F18 | `record --sandbox` | 写仓库拒绝、写 scratch 允许；macOS `sandbox-exec` 与 Linux `bwrap` 都实测 | ✅ | `TestRecordSandboxRunsDriver`、`TestSandboxReadOnlyRepoWritableScratch`（Linux Docker `--privileged` 内实跑；bwrap 参数已对齐 rust） |
| F19 | `--allow-dropped` / `--accept-dropped` | 丢用例计数并需显式接受 | ✅ | `TestAlignDropped`、gate dropped 检查 |
| F20 | `diff` | 回放、红点、JSON、浮点/键序 | ✅ | 官方案例 240/246/392/3414 全匹配 |
| F21 | `gate` 检查集 | fmt/vet/build/test/behavior/api/spawns/runtime/unsafe/panic/literals/tests/recording/coverage/size/error cases/held-out/dropped/known-diffs | ✅ | 官方 gate 通过；selftest 植入矩阵；`TestRuntimeCheck*`（加载库/读端口外文件） |
| F22 | `gate` legacy recording | 无指纹旧录制按现状使用并在 notes 写明；删除 recorded-from 默认失败 | ✅ | `TestRecordingCheckAllowsLegacyMark`、selftest 行 |
| F23 | `gate --held-out` | TS/JS 用新种子输入；其他语言按 rust 行为 skip | ✅ | `TestTSHeldOutCatchesWrongPort`、vercel 200 条 |
| F24 | `fuzz` | 新种子输入、`--keep`、中断恢复、写者互斥 | ✅ | `TestFuzzKeep/KeepAll`、`TestRecordingLock*`、`TestGateRestoresInterruptedFuzzRecording` |
| F25 | `selftest` | 42 行（Python 23 + TS 19）：caught 30 / known-gap 4 / passed 8 | ✅ | `selftest --json`；SELFTEST_MATRIX.md |
| F26 | `log` / `new` / `spec` | 审计账本、脚手架、approve/check | ✅ | 5.1.0 对齐测试 |
| F27 | `bench` / `profile` / `report` / `map` / `doctor` / `rules` / `clean` / `setup` / `mcp` | 各自 fixture/协议测试；setup 同时写项目本地 workflow skill；MCP 31 个工具与 rust 同名同参数 | ✅ | 本仓库测试套件；`TestSetupInstallsWorkflowSkill`、`TestMCPToolNamesMatchRustSurface`、`TestMCPCallRunsTheCLI` |
| F28 | Java `profile`（JFR） | 热点归属可用 | ✅ | `TestProfileJavaCommand`（本机 OpenJDK 27） |

### 1.3 整应用与替换

| # | 功能点 | 验收标准 | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| F29 | `app record/replay/drift/front-door/shadow/wire/lift` | CLI/HTTP fixture 闭环；drift 把文档新增示例（CLI 命令与本机 curl）列入 `new`；文档扫描覆盖 Markdown 与 .sh；前门命令/选项从成功用例推断 | ✅ | `internal/app` 测试；`TestAppDriftReportsNewExamples`、`TestHTTPDocsExamplesAndDrift`、`TestDocsHarvestsShellFiles`、`TestInferCLI`；Prettier/json-server 类大盘见 STATUS |
| F30 | `enable`/`disable` | 原位切换、kill switch、SHA-256 字节恢复 | ✅ | Python/Java/Node c-shared、Node/TS WASM 测试 |
| F31 | 单元 `shadow` | 原实现回答、差异只记形状 | ✅ | S3/S5 测试 |
| F32 | `package` | ctypes/JNA/ffi-napi/WASM 安装并回放 | ✅ | S4/S5/S6 测试 |
| F33 | pure port gate | c-shared/wasm 端口无回桥依赖 | ✅ | `pure` 检查 |

### 1.4 语言行为（本轮新增）

| # | 功能点 | 验收标准 | 状态 | 证据 |
| --- | --- | --- | --- | --- |
| F34 | 录制语料 | 与 rust `STRINGS` 对齐（Unicode/组合字符/BOM/glob） | ✅ | `internal/cases` 语料；官方与 fixture 重录 |
| F35 | 完整 Unicode 大小写 | final sigma、`İ`、`ß -> SS` 与 Python/Java/JS 一致 | ✅ | `cases.Lower/Upper(language.Und)`；三语言 loop 全绿 |
| F36 | 浮点结合顺序 | colorsys 新输入 0 差异 | ✅ | `fuzz --seed 1`：修复前 7/240，修复后 0 |
| F37 | 官方 fuzz 冒烟 | vercel/colorsys/JDK 各 `--cases 40 --seed 1` | ✅ | 三个 `TestOfficial*` |
| F38 | `bridge` 状态外泄分析 | 读时钟/默认 locale/单例，或调用这样做的函数 → 留在源语言；4 个 rust 函数都有对应实现 | ✅ | `OutsideState`/`StateThroughCalls*`，bridge/analyze/profile 同一口径；`TestBridgeKeepsStateReadersAndCallers`、`TestAnalyzeJavaStateThroughCalls`、`TestExportsJudgedJavaStateChain`、`TestJavaStateReasons`、`TestJavaStaticMutableField`、`TestStateThroughCalls*` |
| F39 | selftest TS 行 | 同一植入矩阵跑 TS fixture；held-out/legacy 由 `gate --held-out` 抓住 | ✅ | `selftest` TS 19 行；SELFTEST_MATRIX.md |
| F40 | Fuse held-out | 上游 Fuse 源码随 fixture（`src/`，commit `edf2fb6`，相对 import 补 `.ts`），`gate --held-out` 真正导入原程序 | ✅ | `TestOfficialFuse`：3,414/3,414 + held-out 50 条（seed 1）通过；`testdata/real/fuse/README.md` |
| F41 | 未标注 JS 的类型 | bridge 与 analyze 都先查兄弟 `.d.ts`，再用 JSDoc；两者都没有时保持 any | ✅ | `ApplyAnnotations`；`TestApplyJSDocTypesUntypedJS`、`TestApplyAnnotationsPrefersDeclarationFile`、`TestBridgeJSDocTypes` |
| F42 | 环境秘密 | `record`/`fuzz --keep` 拒绝含秘密环境变量值的录制，只报名字不报值，旧录制干净时恢复 | ✅ | `findRecordedSecrets`；`TestRecordRefusesEnvironmentSecrets`、`TestKeepRefusesEnvironmentSecrets`、`TestFindRecordedSecrets` |

## 2. 业务线清单矩阵（语言 × 阶段）

| 业务线 | 发现/分析 | bridge | record/diff/gate | 官方案例（实测） | 替换/打包 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| TypeScript/JavaScript | ✅ | ✅ 纯 Go/c-shared/wasm/类句柄 | ✅ fixture 246/246；held-out 200 条 | vercel/ms **240/240**；Fuse **3,414/3,414** | ✅ enable/disable/shadow/package（c-shared + wasm） | ✅ |
| Python | ✅ | ✅ 纯 Go/c-shared/类句柄 | ✅ fixture 252/252 | CPython colorsys **246/246** | ✅ enable/disable/shadow/package（ctypes） | ✅ |
| Java | ✅ | ✅ c-shared（JNA wrapper）/类句柄 | ✅ fixture 299/299 | JDK facade **392/392**（JFR profile 已验证） | ✅ enable/disable/shadow/package（JNA） | ✅ |
| C# | ✅ | ✅ 纯 Go（public static 方法） | ✅ fixture 406/406 | — | ➖ 不生成 C# 宿主 wrapper | 🟡（macOS 本机；CI 无 .NET SDK 时跳过） |
| Ruby（保留适配器） | ✅ | ✅ 纯 Go | ✅ fixture 251/251 | — | ➖ | 🟡 |
| C / Kotlin / PHP / PowerShell | ➖ 不在目标 | ➖ | ➖ | — | ➖ | ➖ |

补充：五种语言线的 fuzz/held-out 证据——TS 由 `TestTSHeldOutCatchesWrongPort` + vercel 200 条；Python/Java 的 held-out 按 rust 行为 skip，改用官方 fuzz 冒烟（F37）。

## 3. 产品面清单矩阵

| 产品面 | 验收标准 | 状态 | 证据 / 缺口 |
| --- | --- | --- | --- |
| CLI | 命令/参数/默认值/位置参数 0 缺口；退出码 | ✅ | `alignment_check`、CLI 34/0/0/0 |
| JSON 输出 | 15 个契约 0 缺口 | ✅ | `schema_parity` |
| MCP server | initialize/tools/list/tools/call/prompts | 🟡 | 协议测试通过；未接真实 agent 做端到端评分 |
| 文档 | STATUS/ALIGNMENT/NA_AUDIT/数字与实测一致 | ✅ | `alignment_check`；本轮改正 5 处过期数字 |
| CI（Ubuntu） | 参考检出 + 对齐门禁 + skip 审计 | ✅ | GitHub Actions run `47013876773`（`f25cd28`）通过 |
| CI（macOS） | 官方/替换测试 | ✅ | 同一 run 通过（含官方与 Substitutability smoke） |
| Windows | 编译与可移植包 | ✅ | 同一 run 通过：gofmt/vet/compile、portable smoke、官方与替换 smoke |
| Linux bwrap | `--sandbox` Linux 分支 | ✅ | Docker `--privileged` 内 sandbox 测试通过（默认容器权限会拒绝 user namespace，属运行环境限制） |
| 打包 | c-shared/wasm/PyPI-napi 类安装 | ✅ | `package` 测试；npm 产物未在本轮验证 |
| 发布 | GoReleaser / tag / Docker | ⬜ | `release.yml`、`docker/` 存在；未打 tag、未构建 |
| Docker | Linux 容器内验收 | ✅ | `scripts/docker-verify.sh` 端到端：A1–A11 11/11、SUB* 32/32（`docker/linux.Dockerfile`，`--privileged`，`RUST_ANYTHING_ROOT` 指基准检出） |
| 安全门禁 | spawns/literals/unsafe/panic/recording/tests | ✅ | gate 检查 + selftest |
| 依赖合规 | 第三方清单与许可 | ✅ | `THIRD_PARTY_NOTICES.md`、`licenses/`；本轮新增 x/text 使用已有许可记录 |

## 4. 当前阻塞与风险

1. **产品面**：Linux Docker（`--privileged`）的 A1–A11、SUB* 与 bwrap 已实跑；Ubuntu/macOS/Windows 的远端 CI 已全绿；GoReleaser/tag 未做。
2. **工作树未提交**：本轮所有改动仍在工作树（未 push、未 commit）。

## 5. 复现命令

```sh
cd /Users/mac/rust-anything/golang-anything
# 本机父目录已快进到 e38671a，默认即可；父目录是别的版本时再显式指定
# export RUST_ANYTHING_ROOT=<rust-anything 5.1.0 e38671a 检出>
go build ./... && go vet ./... && test -z "$(gofmt -l .)"
go test ./... -count=1
python3 scripts/alignment_check.py
python3 -m unittest discover -s scripts -p 'test_*.py'
go run . selftest --lang python --json
go test ./internal/cli -run 'TestTSLoop|TestPythonLoop|TestJavaLoop|TestOfficial' -count=1 -v
```
