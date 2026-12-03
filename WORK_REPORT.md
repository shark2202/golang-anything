# 本轮对齐工作记录（2026-12-01）

工作副本：`golang-anything/`（rust-anything `shark2202/dovekie` worktree 内的独立检出，
远程 `github.com/shark2202/golang-anything`）。基线提交 `cb01858`。
**未推送、未合并，未改动 `/Users/mac/rust-anything` 主工作区。**

## 0. 先说清基准（这决定了“缺口是几个”）

对齐门禁全是静态解析：`scripts/cli_parity.py` / `ast_contract.py` / `schema_parity.py`
都在读一份 **rust-anything 源码检出**（默认 `golang-anything/` 的父目录）。
所以缺口数取决于对着哪一版跑，而之前仓库里没有任何地方写下基准：

| 检查 | 对 rust-anything 5.0.1（`main`，`6617916`） | 对 rust-anything 5.1.0（`dovekie`，`e38671a`） |
| --- | --- | --- |
| `cli_parity.py --json` | 30 入口，缺失命令 0，缺失参数 0，未登记扩展 0 | 34 入口，缺失命令 4，缺失参数 7 |
| `schema_parity.py --json` | 15 契约，缺口 0 | 15 契约，缺口 22 |
| `ast_contract.py --json` | 真实缺口 0 | 真实缺口 132（7 个未映射模块） |
| `python3 -m unittest discover -s scripts -p 'test_*.py'` | 46/46 通过 | 44/46（2 条是真实缺口） |

结论：**`golang-anything` 与 rust-anything 5.0.1 已经完全对齐**；与 5.1.0 的差距是
新增的 4 个命令、7 个参数、22 个 JSON 字段、132 个 AST 函数。基准写进了
`ALIGNMENT_BASE.md`，两组数字与复现命令都在里面。

## 1. 提交（7 个，均在本副本自己的仓库里）

| SHA | 内容 |
| --- | --- |
| `013504a` | `--float-tolerance` 按 rust 的 `check_bounded` 定界：必须在 `[0,1)`，高于 `1e-6` 必须点名 `--allow-large-tolerance`（record/diff；app record 也拒绝 `>=1`） |
| `db9abf2` | 重新生成 `AST_CONTRACT.md`（计数器与新增 GoAsync*/GoIter* 函数） |
| `54d5710` | `go --min-cases`（默认 20）：录制里不抛错的用例少于门槛就停下并说清差多少（rust 的 `Stage::Thin`） |
| `b35d730` | 上一轮遗留的未提交工作落盘（bridge 协议、类句柄、schema 校验、from-tests TS 等）+ `bridge --end-state`（写 manifest 的 `end_state`） |
| `7dde9ba` | `gate --json-events`：每得出一个检查就输出一行 JSON，末行 `result`，与 `--json` 互斥（`Gate` 拆成 `GateStream`） |
| `261756f` | `gate --accept-known-diffs N` / `--accept-smaller-recording`：通过的 gate 写 `.golang-anything/gate-baseline.json`，录制缩水或基线后多出来的 known-diffs 没点名就失败 |
| `51efdbb` | 新增 `ALIGNMENT_BASE.md`（基准 pin + 两组数字 + 复现命令）；STATUS/ALIGNMENT/ALIGNMENT_SPEC/DELIVERY 的数字全部标上基准；`cli_parity`/`schema_parity` 没有参考检出时给出可执行说明并以 2 退出（不再抛栈）；`schema_parity` 字段名排序（原来 `--check` 会随机失败）；CI 加一步取参考检出 |

## 2. 红→绿（实际命令与结果）

| 检查 | 之前 | 现在 |
| --- | --- | --- |
| `python3 scripts/ast_contract.py --check` | 1（文档与解析不一致） | **0**（同步） |
| `python3 scripts/cli_parity.py --check` | 1（文档与解析不一致） | **0**（同步） |
| `python3 scripts/schema_parity.py --check` | 1（且因集合顺序随机失败） | **0**，连跑 3 次稳定 |
| `python3 scripts/cli_parity.py --json`（5.1.0）缺失参数 | 14 | **7** |
| `python3 scripts/cli_parity.py --json`（5.0.1）未登记扩展 | 0 → 我新增的 7 个参数会变成 7 | **0**（在 `extra_na` 里按“Go 已实现 5.1.0”登记） |
| `go build ./...` / `go vet ./...` / `gofmt -l .` | 通过 / 通过 / 0 文件 | 同左 |
| `go test ./... -count=1` | 430 通过 | **438 通过**（新增 8 个测试） |
| `python3 -m unittest discover -s scripts`（5.0.1 基准） | 46/46 | **46/46** |
| `python3 -m unittest discover -s scripts`（5.1.0 基准） | 46/46（对着旧基准） | 44/46，2 条真实缺口（见第 3 节） |
| `python3 scripts/alignment_check.py` | 播出“STATUS.md 缺少命令 selftest/log/new/spec” | 不再有这个遗留项；仍 FAIL，原因是下面真实的 4 命令/7 参数/22 字段/132 AST |

新测试：`internal/gotarget/tolerance_test.go`、`internal/cli/tolerance_test.go`、
`internal/gotarget/gate_accept_test.go`、`internal/cli/gate_events_test.go`、
`internal/cli/end_state_test.go`、`internal/goflow/goflow_test.go`（min-cases/countCases）。

## 3. 剩余缺口（对 5.1.0，逐条可复跑）

复跑：`RUST_ANYTHING_ROOT=<5.1.0 检出> python3 scripts/cli_parity.py --json`、
`python3 scripts/schema_parity.py --json`、`python3 scripts/ast_contract.py --json`。

### 3.1 命令（4 个，全部没有同名命令）

| 命令 | 缺什么 |
| --- | --- |
| `log` | 没有审计账本。要先定与 rust `rust/audit.jsonl` 同字段的落盘格式，再挂到 enable/disable/app wire/app lift/gate 上 |
| `selftest` | 没有工具自检命令；等价证据只有 `go test ./...` 与 `doctor` |
| `new` | 没有“先写 spec 再写实现”的脚手架 |
| `spec` | 没有 `approve`/`check` 工作流（依赖 `new` 的 case 格式） |

### 3.2 参数（7 个）

| 参数 | 缺什么 |
| --- | --- |
| `record`/`fuzz`/`app record` 的 `--sandbox` | 要用 sandbox-exec / bwrap 包住原程序（本机 macOS 可测，CI 的 Linux 需要 bwrap） |
| `record --allow-dropped`、`gate --accept-dropped` | Go 的录制把“驱动给出的用例少了”当硬错误，没有丢用例计数；要先有 dropped 计数（`internal/gotarget/record.go` 的 `len(recs) != len(calls)` 分支） |
| `gate --held-out-cases` / `--held-out-seed` | 没有 held-out 检查（用新生成输入再跑原程序与端口，防过拟合）。`internal/cases` 已有生成器可复用，但扰动器与逐语言取值要新写 |

### 3.3 JSON 契约（22 处）

`diff` 缺 `untyped_errors`、`legacy_cases`、`not_rerun`、`notes`、`at`、`port`、`batches`
（且 `schema` 应为可选）；`gate` 缺 `failed`、`behavior`、`comparison`、`notes`
（后三个 rust 是必选）；`app-record` 缺 `no_args`、`skipped_examples`；`fuzz` 缺 `dropped`；
`setup` 缺 `args`、`remove`。
其中 `at`/`port`/`notes`/`gate.failed`/`gate.behavior`/`gate.comparison`/`gate.notes` 有 Go 侧
可直接算出的真实值；`not_rerun`（C 崩溃用例）与 `batches`（rust 的 batch_check 自定义索引检查）
在 Go 目标上没有对应概念，需要在 `scripts/schema_parity.py` 里加一张“目标不适用”表并写理由，
而不是塞空值。

### 3.4 AST（132 个函数 / 7 个模块）

未映射模块：`audit`、`batch_check`、`nested`、`path_params`、`selftest`、`spec`、`state`。
其中 `audit`/`selftest`/`spec` 依赖 3.1 的命令；`state`/`nested`/`path_params`/`batch_check`
需要单独定 Go 侧映射或写“目标不适用”。`scripts/test_ast_contract.py` 的两条失败
（`test_categories_sum_to_visible_functions`、`test_ts_internal_functions_have_real_targets`
的 `ts/exports`）就是这一项的直接表现。

## 4. 需要人决定的一件事

`.github/workflows/test.yml` 原来只 checkout 了本仓库，没有 rust-anything 参考检出，
所以 `cli_parity`/`schema_parity`/`alignment_check` 在 CI 里从来没有真正跑过（抛栈）。
本轮加了一步 `git clone --depth 1 --branch v$RUST_ANYTHING_VERSION ...`，版本固定 5.1.0。
**但 v5.1.0 是否已发布（tag 与 `e38671a` 同源）需要确认**：tag 不存在时这一步会红，
这是诚实的（判不了就是判不了）；若决定继续跟 5.0.1，那三份生成文档要按 5.0.1 重新生成，
`ALIGNMENT_BASE.md` 与 CI 里的版本一起改。

## 5. 本轮（2026-12-02）：补齐 5.1.0

工作副本仍是 `golang-anything/`（dovekie worktree），未推送、未合并。基准 `e38671a`。

### 5.1 提交

| SHA | 内容 |
| --- | --- |
| `d550698` | gate --json 的 failed/behavior/comparison/notes（GateStreamWithContext）；diff 戳记；internal/state；schema 字段级 N/A |
| `8f91d8a` | app-record/fuzz/setup 缺的 JSON 字段；record --allow-dropped 与 gate --accept-dropped（recorded-from.dropped）；门禁假绿修复（cli --check gate 缺口、schema --check gate 缺口、ast 缺参考 rc=2、alignment 现跑 AST） |
| `e346ee8` | 移出跟踪的过期验证方指针 VERIFY_REPORT.md（文件留在磁盘） |
| `c611d28` | internal/audit + `log` 命令；enable/disable/gate/app wire/app lift 写账本 |
| `7cf48d2` | `selftest`：go/gofmt、schema、MCP prompts、Python fixture（正确端口通过、错误端口被拒） |
| `368dc5b` | `new` + `spec approve/check`（用例哈希、standing、done、未决问题） |
| `d49e1c7` | `--sandbox`（macOS sandbox-exec / Linux bwrap）；gate `--held-out-cases`/`--held-out-seed`（TS/JS，其他语言 skip）；cli_parity 解析符号常量 |
| 本文档所在提交 | AST 映射 132→0（audit/state/selftest/spec + 5.1.0 差异分类）、CLI_FLOWS 35 条、STATUS/ALIGNMENT/ALIGNMENT_BASE/DELIVERY 数字更新 |

### 5.2 判据（实际命令与结果）

```
go build ./... && go vet ./... && test -z "$(gofmt -l .)"        rc=0
go test ./... -count=1                                           rc=0
python3 -m unittest discover -s scripts -p 'test_*.py'           46/46 OK
python3 scripts/cli_parity.py --json   {"commands":34,"missing_commands":0,"missing_flags":0,"default_mismatches":0,"positional_mismatches":0,"go_extras":0}
python3 scripts/cli_parity.py --check                            rc=0
python3 scripts/schema_parity.py --json                          gaps 0, contracts 15
python3 scripts/schema_parity.py --check                         rc=0
python3 scripts/ast_contract.py --json                           gap 0, unmapped []
python3 scripts/ast_contract.py --check                          rc=0
python3 scripts/cli_flows.py --check                             rc=0（35 commands）
python3 scripts/consistency_html.py --check                      rc=0
python3 scripts/alignment_check.py                              PASS, rc=0
```

### 5.3 手工抽查（命令与输出）

- `log --json`：`selftest` 跑完后 `go/audit.jsonl` 至少一条；`TestLogCommand` 断言空账本 rc=0、写入后可读。
- `selftest --json`：rc=0；rows = passed go/gofmt/schemas/prompts/good-port-python；caught wrong-port-python（5/5 vs 4 条差异）。
- `new` → `spec approve` → `spec check`：check 前 done=false、approve 后仍 false（用例失败），实现 main 后 done=true（1/1）。
- `gate --held-out-cases 5 --held-out-seed 7`：错误 TS 端口 `held-out failed: 5 of 5 fresh inputs differ (seed 7)`；正确端口 `held-out passed`；Python/Java 端口按 rust 行为 skip。
- `--sandbox`：`internal/sandbox` 测试证明写仓库失败、写 scratch 成功、读仓库成功；`TestRecordSandboxRunsDriver` 用沙箱完成一次 record。

### 5.4 仍未验证 / 明确差距

- `--sandbox` 的 Linux bwrap 分支本机（macOS）无法实跑；CI 上需要 bwrap 才会执行。
- held-out 在测试里已固定 `--held-out-seed 1`；TS fixture 的 `İ` 大小写差异已按 JS（i + combining dot）修正，不再按时钟抽奖。注释形态的 TODO 已被 placeholders 命中。
- CI skip 审计：`scripts/check_skips.py` 精确匹配 `Package::Test`，`*` 前缀必须命中真实测试；空输出/缺文件/白名单死条目都 rc=1；当前真实 skip 调用点 63（62 个 t.Skip + 1 个 t.Skipf，命令见事件）。
- 行为面测试：`TestTSHeldOutCatchesWrongPort`（错误 TS 端口的 held-out 必须红并带 seed 7）、`TestPythonLoop` 断言 gate 写审计账本、`TestAlignDropped`（丢用例后的对齐）、`TestRecordTSCapturesTestCalls`（真实 Node 测试命令捕获）、`TestRecordSandboxRunsDriver`（同一份会写仓库的 Python 源码：不加 --sandbox 能写成，加了被拒绝且仓库无文件；把 sandboxOptions 改成 no-op 时该测试红）。sandbox 包测试另验证写仓库拒绝、写 scratch/读仓库允许、无 loopback 联网失败。
- `selftest` 的 17 条 rust 同 id 植入项：12 条实际植入并由 diff/gate 抓住（no-op/always-throws/exits 的 diff-error/读录制/硬编码表×2/删除录制/删除用例/shells-out×2 的 gate: spawns/known-diffs），5 条未植入、标 known-gap 并写原因（prints/录制外输入/wrong-error-type/legacy/tolerance）；另有 6 条环境与正确端口 passed。确定性清单见 `SELFTEST_MATRIX.md`，数字来自 `selftest --json` 的 counts（caught 12 / known-gap 5 / passed 6）。
- `spec check` 已补 fmt(gofmt)/vet(clippy 对应)/unsafe/placeholders；仍未实现 rust 的 clippy 专属 lint 规则与 trend。
- `profile`/`report`/`map`/`package` 的 JSON 字段仍是 N/A；`ALIGNMENT.md §8` 写了字段差异与前端影响，`NA_AUDIT.md` 把 N/A 分成模块级目标不适用、语义不同与应转缺口候选；本轮 §6 已实现 fuzz 的 3 个恢复函数（现为 185 条 N/A，bridge 状态分析 4 个已实现（§6.1c））。
- not_applicable 209 条逐条理由已写在脚本里，但没有人工逐条复核。
- CI pin 仍按指示未改：tag v5.1.0 = b854acf 与基准 e38671a 不一致，等主人拍板。

## 5.9 检出与历史的归属（2026-12-03 补充）

`/Users/mac/orca/workspaces/rust-anything/dovekie` 是 rust-anything 的一个 git worktree
（分支 `shark2202/dovekie` = `origin/main` = `e38671a`，干净），它只是基准的一份本地
检出，不是基准本身。它里面嵌着 `golang-anything` 的独立 clone（HEAD `61d0d14`，
`origin/main` 仍是 `cb01858`，**34 个提交未推送**）。

这 34 个提交已在本轮 fetch 到主工作区仓库的本地分支：

```sh
git fetch /Users/mac/orca/workspaces/rust-anything/dovekie/golang-anything main:dovekie-line
# dovekie-line = 61d0d14，领先 origin/main 34 个提交（未推送）
```

因此从数据角度，worktree 可以清理；它已在 2026-12-03 经授权删除。删除后本机
`/Users/mac/rust-anything` 已快进到 `e38671a`（保留 `.gitignore` 与 demo fixture 两项
本地改动），默认父目录就是基准，不再需要 `RUST_ANYTHING_ROOT`。
已做的安全清理：本仓库里 `/private/tmp/ga-subst-worktree` 的陈旧 worktree 注册已
`git worktree prune`，无独有提交的 `subst-dynamic-defaults` 分支已删除。
清理步骤（dovekie，确认后执行）：

```sh
git -C /Users/mac/rust-anything worktree remove /Users/mac/orca/workspaces/rust-anything/dovekie
git -C /Users/mac/rust-anything worktree prune
```

## 6. 2026-12-02：主工作区对齐（本轮）

工作副本：`/Users/mac/rust-anything/golang-anything`（主工作区，不是 dovekie 副本）。
起点 `cb01858` + 97 项未提交；基准仍是 **rust-anything 5.1.0 `e38671a`**。本轮不推送、不提交。

### 6.1 做了什么

1. **把 dovekie 的 5.1.0 线合入主工作区的工作树**（`b35d730..61d0d14`，含
   `log`/`selftest`/`new`/`spec`、`--sandbox`、`--allow-dropped`/`--accept-dropped`、
   held-out、audit、state、spawns 检查），同时保留主工作区独有的
   `--batch function:param`：生成 Go 包内并行 `Run`/`Rank` 批处理类，manifest 写
   `batches`；原来“一次 bridge 多个单元”的 Go 扩展改名为 `--units`；dovekie 的
   `--end-state` 保留。两条线现在是同一个命令语义。
2. **语言行为缺口**：
   - `record --count` 原来按全局总数截断，参数多的第一个函数会吃掉全部预算，
     后面的函数一条也录不到。改为**每个函数**的用例数（rust 同义）；
     `TestGenerateCountIsPerFunction`。
   - selftest 内置 fixture 扩成 `add`/`shout`/`half`；`wrong-error-type`
     （diff 比较错误类型）与 `raise-tolerance`（recording 对账）从 known-gap
     变成 caught。
   - 比较设置参与录制对账：manifest 的 `float_tolerance` 与 recorded-from 的
     `loosened` 快照；旧录制没有快照时不误判（`TestOfficialFuse` 因此回绿）。
   - 支持 `manifest.legacy_recording`：没有指纹的旧录制按现状使用，gate 在 notes
     写明；删除 `recorded-from.json` 默认仍失败（rust 的 legacy 规则）。
   - Java JFR profile 有端到端测试（`TestProfileJavaCommand`），
     `LANGUAGE_ALIGNMENT.md` 的“Java profile 未覆盖”已改正。
   - 录制独占锁与中断恢复：`.golang-anything/recording.lock`（Unix `flock`、Windows
     独占 `CreateFile`）让 record/fuzz 两个写者互斥；`--keep` 在跑之前保存副本，
     进程被杀后下一次 `record`/`fuzz`/`diff`/`gate` 读录制前自动换回
     （rust 的 `RecordingLock`/`recover_interrupted`）。
3. **文档与 CI 一致**：官方用例数按本轮实测改为 vercel/ms 240、colorsys 246、
   JDK 392、Fuse 3,414；CLI 34 入口 / 缺失 0、AST 缺口 0、schema 缺口 0、流程图 35；
   CI 的参考检出改为按 **SHA `e38671a`** 取（tag `v5.1.0` 指向 `b854acf`，AST 597 vs
   620，按 tag 跑会红）。

### 6.1b 语言行为加固（同一轮，紧接上节）

- 录制字符串语料补齐 rust 的破坏性输入（`straße`/`İstanbul`/`ΣΊΣΥΦΟΣ`/组合字符/BOM 等）。
- 三语言 fixture 端口改用 `golang.org/x/text/cases`：Go 的 `strings.ToLower/Upper`
  不做 final sigma 与 `ß -> SS`；旧端口在 `ΣΊΣΥΦΟΣ`、`İstanbul` 上被新语料判红。
- 修 colorsys 的浮点结合顺序：`h = 2.0+rc-bc` 写成 `2.0+(rc-bc)` 会差 1 ULP；
  `fuzz --seed 1` 在 7 条新输入上抓到，修后 0 条。
- JDK 的 `toUpperCase(Locale.ROOT)` 用 `cases.Upper` 实现（`ß -> SS`），端口依赖
  固定为 `golang.org/x/text v0.22.0`（`port-go.mod`/`port-go.sum`，离线可构建）。
- 三个官方案例在 gate 后加 `fuzz --cases 40 --seed 1` 冒烟，锁住上述两处回归。
- `bridge` 状态外泄分析：Java 的时钟/默认 locale/单例读取与其调用者留在 Java，
  理由沿调用链传播（`OutsideState*`、`StateThroughCalls*`），并识别 mutable static
  字段读取（排除参数/局部/final）；AST 契约 N/A 213→209。
- Fuse 官方案例复制上游源码（Apache-2.0，`edf2fb6`）并给相对 import 补 `.ts`；
  held-out 从 skip 变为真实运行（3,414/3,414 + 50 条新输入 seed 1）。
- `gate` 增加 `runtime` 检查：拒绝 `plugin.Open`/`syscall.Dlopen` 与读端口外文件；
  AST 把 `gate.runtime_check/spawns_check/known_diffs_problem` 从 adapted 改为
  semantic 映射。
- `record` 拒绝含秘密环境变量值的录制（rust 5.1 的 refuse_recorded_secrets），
  只报名字不报值；旧录制干净时恢复；`--keep` 同样拒绝。
- 状态外泄分析接到 `analyze` 与 `profile`（之前只有 `bridge`）：调用读状态的函数在计划
  和 profile 判定里同样标成保留；`profile.ExportsJudged` 现在直接解析 Java/Python。
- 未标注 JS 的类型补全接到 `bridge`/`analyze`：兄弟 `.d.ts` 优先，其次 JSDoc；
  此前只有 `profile` 调用 `ApplyDeclarations`，bridge 的 `.js` 参数全是 `any`。
- Java 回桥 wire 参数改为 UTF-8 字节 + NUL（JDK 17 + POSIX locale 下 JNA 默认
  编码是 ASCII，emoji/CJK 会被替换）；Docker 内 Java S3 shadow 转绿。
- Linux `--sandbox` 修参数：去掉会盖住 /tmp 下仓库/scratch 的 `--tmpfs /tmp`，
  补 unshare pid/ipc/new-session；Docker（`--privileged`）内 sandbox 测试转绿。
- `selftest` 增加 TS/JS 内置 fixture（19 行）：`differs-outside-recording` 与
  `marked-legacy-recording` 由 `gate --held-out` 抓住；合计 30 caught / 4 known-gap / 8 passed。
- 实测用例数：fixture TS 246 / Python 252 / Ruby 251 / Java 299；
  vercel/ms 240、colorsys 246、JDK 392、Fuse 3,414（均为本机 `record --count 120` 实测）。

### 6.2 判据（本机实跑，macOS arm64，Go 1.26.11，Node 24.21.0，Python 3.9.6，OpenJDK 27）

```
go build ./... && go vet ./... && gofmt -l .            rc=0（无输出）
go test ./... -count=1                                  27 个 ok，rc=0
python3 scripts/alignment_check.py                      对齐检查：通过
python3 -m unittest discover -s scripts -p 'test_*.py'  46/46 OK
go test ./internal/cli -run 'TestTSLoop|TestPythonLoop|TestJavaLoop|TestOfficial'
                                                        TS/Python/Java 闭环 PASS；
                                                        vercel/ms、colorsys、JDK、Fuse PASS
go test ./internal/gotarget -run 'TestRecordingLock|TestRecoverInterrupted|TestGateRestores'
                                                        PASS（写者互斥、被杀后恢复、gate 先恢复）
python3 scripts/verify_acceptance.py                   11/11 PASS（macOS；Linux Docker --privileged 亦 11/11）
python3 scripts/verify_substitutability.py             32/32 PASS（macOS；Linux Docker --privileged 亦 32/32）
RUST_ANYTHING_ROOT=/tmp/ref-e38671a ./scripts/docker-verify.sh
                                                       端到端 rc=0：A1–A11 11/11、SUB* 32/32（Linux 容器）
GitHub Actions run 47013876773（f25cd28）                 Ubuntu / macOS / Windows 三个 job 全绿
GOOS=windows GOARCH=amd64 go build ./... / go vet ./...  OK（Windows 锁实现可编译）
golang-anything selftest --lang python --json           passed=true；caught 14 / known-gap 3 / passed 6
官方用例数（record --count 120，本轮实测）              240 / 246 / 392；Fuse 3,414（随仓库）
```

### 6.3 仍未对齐（明确不写成完成）

- `bridge` 的状态外泄分析（`outside_state*`/`state_through_calls*`，4 个 rust 函数）
  仍未实现；`AST_CONTRACT.md` 的 N/A 审计把它列为能力缺口。
- ~~`fuzz` 的录制锁与中断恢复~~ 本轮已实现：`TakeRecordingLock`（Unix `flock`、
  Windows 独占 `CreateFile`）与 `RecoverInterrupted`；`record`/`fuzz`/`diff`/`gate`
  读录制前会换回被中断的 `--keep` 留下的临时用例。`scripts/ast_contract.py` 已把
  3 个 rust 函数从 N/A 移到 semantic 映射。
- selftest 仍只跑 Python 的内置 fixture；TS 的 held-out 由
  `TestTSHeldOutCatchesWrongPort` 与官方案例 gate 覆盖，但不在 selftest 矩阵里。
- `prints-extra-output` 是 Go 与 rust 共同的已知缺口；非 TS/JS 的
  `differs-outside-recording` 在 rust 也记 Gap。
- `--sandbox` 的 Linux bwrap 分支未在本机实跑（macOS 分支有测试）。

## 7. 2026-12-03 收口：行为证据与文档一致

工作副本：`golang-anything/`（`main` = `origin/main`，起点
`bf1a9dc`）；基准仍是 **rust-anything 5.1.0（`e38671a`）**。本轮不推送、不提交。

### 7.1 改动

| 改动 | 说明 | 测试 |
| --- | --- | --- |
| `record --allow-dropped` 环境变量 | `GOLANG_ANYTHING_ALLOW_DROPPED` 与 rust 的 `RUST_ANYTHING_ALLOW_DROPPED` 都能抬高上限；只能抬高、非法值忽略 | `TestAllowDropped` |
| `gate --json` 数值 | 真实回放的 `behavior.matched/total` 与 `comparison.known_diffs` 固定，不再只校验结构 | `TestGateJSONBehaviorAndComparison` |
| `log` 逐命令 | enable/disable 与 app wire/app lift 都断言审计条目（函数/文件/单元） | `TestSubstitutabilityS3EnableDisable`、`TestAppWireAndLiftWriteAuditLog` |
| `app lift` 的 `units` | 从 wiring.json 的适配器模块名填充，审计里的 lift 条目不再为空 | 同上 |
| `app drift` 的 `new` | 文档里新增、未录制的 CLI 示例列入 `new`（shell 引用），报告与退出码都体现；已录制的不重复报告 | `TestDriftReportsUnrecordedDocsExamples` |
| HTTP curl 示例 | `app record --http` 扫描 README/docs 与 .sh 的本机 curl（方法/头/正文/@file/--json/表单），录成用例；外部主机/未知选项跳过并写入 `skipped_examples`；`app drift` 对 HTTP 同样报 `new` | `TestParseCurlLine`、`TestParseCurlMultipart`、`TestHarvestCurlExamples`、`TestHTTPDocsExamplesAndDrift` |
| 前门命令/选项推断 | `app front-door --json` 的 `commands`/`flags` 从成功用例推断（rust 的 `infer_cli`），不再填录制用例名 | `TestInferCLI`、`TestFrontDoorReportsInferredCLI` |
| 文档扫描范围 | CLI 示例扫描从 README/docs 扩到仓库内四层以内的 Markdown 与 .sh（rust 的 `scan_examples`） | `TestDocsHarvestsShellFiles` |
| setup skill | `setup` 为 claude/codex 安装项目本地 workflow skill（内容相同不重写、`--remove` 删除、`--dry-run` 不落盘），JSON 增加 `skill`/`skill_action` | `TestSetupInstallsWorkflowSkill`、`TestSetupSkillPaths` |
| MCP 工具面 | 28 个工具与 rust 同名同参数，调用映射到同一条 CLI；refresh 明确报不适用 | `TestMCPToolNamesMatchRustSurface`、`TestMCPCallRunsTheCLI`、`TestMCPCallErrors` |
| Fuse held-out | 上游源码随 fixture（`src/`，Apache-2.0，`edf2fb6`，相对 import 补 `.ts`），held-out 真正运行 | `TestOfficialFuse`（3,414 + 50 seed 1） |
| 文档一致 | `CONSISTENCY.md`/`consistency.html`、`ALIGNMENT.md` 的过期 ❌ 改为当前状态；补 E42–E45 证据 | `consistency_html.py --check`、`alignment_check.py` |

### 7.2 判据（本机实跑，macOS arm64，Go 1.26.11）

```
gofmt -l .                                            无输出
go vet ./...                                          rc=0
go test ./... -count=1                                27 个包全绿
python3 scripts/alignment_check.py                    通过（CLI/schema/AST 缺口 0）
python3 scripts/verify_acceptance.py                  11/11 PASS
python3 scripts/verify_substitutability.py            32/32 PASS
```

### 7.3 仍未对齐（更新 §6.3 的过期项）

- `bridge` 状态外泄分析已实现（`OutsideState*`/`StateThroughCalls*`），§6.3 第一条作废。
- `selftest` 已有 TS/JS 内置 fixture；Python 侧的非 TS/JS held-out 与
  `prints-extra-output` 仍是与 rust 相同的已知缺口。
- `mcp` 只暴露 6 个工具（analyze/diff/gate/report/map/doctor）；rust 的
  bridge/record/build/profile/bench/fuzz/shadow/enable/disable/package/log/rules/
  selftest/new/spec_check/app_* 仍未暴露。
- 发布产物（GoReleaser/tag）未实际构建；Android/JNI 与更多源语言按目标不适用。
