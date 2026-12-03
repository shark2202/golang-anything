# 交付状态

日期：2026-12-02  
范围：Python、Java、JS/TS  
原则：声明不是证据；只接受独立检查器运行结果。

## 证据

| 检查 | 结果 | 文件 |
| --- | --- | --- |
| Acceptance A1–A11（2026-12-02，macOS 与 Linux Docker 各重跑） | **11/11 PASS** | `ACCEPTANCE_REPORT.json` |
| Substitutability SUB*（2026-12-02，macOS 与 Linux Docker 各重跑） | **32/32 PASS** | `SUBSTITUTABILITY_REPORT.json` |
| Go 测试 | PASS | `go test ./...` |
| 远端 CI | **Ubuntu / macOS / Windows 全绿**（run `47013876773`，`f25cd28`） | GitHub Actions `test.yml` |
| 官方案例 | PASS | vercel/ms 240、Fuse 3,414、colorsys 246、JDK 392 |
| AST | 对 5.1.0 真实缺口 0、未映射模块 0（对 5.0.1 同样 0） | `AST_CONTRACT.md` |
| 对齐基准 | rust-anything **5.1.0**（`e38671a`）；与 5.0.1（`6617916`）完全对齐 | `ALIGNMENT_BASE.md` |
| CLI parity | 34 个入口，缺失命令 0、缺失参数 0、默认值不一致 0、位置参数不一致 0 | `CLI_PARITY.md` |
| CLI 参数/默认值/位置参数 | 全部一致（见上一行） | `scripts/cli_parity.py --json` |
| JSON schema | 缺口 0（15 个契约） | `SCHEMA_PARITY.md` |
| 对齐汇总 | PASS | `scripts/alignment_check.py` |
| 流程图/序列图 | 35 commands | `CLI_FLOWS.md` |

复现：

```sh
cd /Users/mac/rust-anything/golang-anything
# 本机父目录已快进到基准 e38671a，默认即可；若父目录是别的版本再显式指定。
# export RUST_ANYTHING_ROOT=/path/to/rust-anything-e38671a
python3 scripts/verify_acceptance.py
python3 scripts/verify_substitutability.py
python3 scripts/alignment_check.py --write
```

`alignment_check.py` 同时校验生成文档同步、CLI/AST/JSON schema 缺口为 0、
`STATUS.md` 无过期说法；`.github/workflows/test.yml` 已把它作为 CI 门禁。

## 已交付

- 三语言核心闭环：analyze → bridge → record → diff → gate
- effects HTTP/SMTP、DB reset/dump
- wire/lift 契约级
- Substitutability：
  - Python c-shared / Java JNA / Node ffi-napi / WASM
  - enable/disable（Python/Java/Node c-shared；Node/TS WASM）
  - 单元 shadow（Python/Java/Node c-shared；Node/TS WASM）
  - package（Python/Java/Node/WASM）
  - pure port gate
  - S6 类句柄：实例方法/构造/字段、自定义枚举、复杂容器；`__ga_new`/
    `__ga_method`/`__ga_get`/`__ga_set`/`__ga_retain`/`__ga_release`/
    `__ga_info`/`__ga_stats`；Python/Java/Node（c-shared 与 WASM）wrapper
    保持原类 API；finalizer/Cleaner/`dispose`、引用计数、同句柄串行化
- pin-clock、--from-tests、Java JFR
- analyze 分组/manifest/ignore/risk/whole-app
- macOS/Linux/Windows CI

## 未声明完成

- Linux Docker：`scripts/docker-verify.sh` 端到端 rc=0，Acceptance 11/11、Substitutability 32/32（`--privileged`，bwrap 需要 user namespace）
- Windows 运行时证据需 CI 首次执行（本机仅交叉编译）
- 参数/schema、risk/AST 仍有启发式边界：TS/JS 仅展开自包含默认表达式，依赖原模块
  运行时的默认值仍需调用方显式传参；不要宣称任意参数/schema 完全等价
- C/Kotlin/PHP/PowerShell、Android、发布产物不在当前范围；C# 已支持纯 Go 端口（无宿主 wrapper）
- 发布产物：已提供 GoReleaser + tag 工作流；尚未实际打 tag

## 结论

> 当前 Python/Java/JS-TS/C# 的核心闭环与 Substitutability 主路径已通过独立检查器；不是“所有平台、所有语言、所有启发式完全等价”。C# 只支持纯 Go 端口，范围见 README。
