# 交付状态

日期：2026-11-30  
范围：Python、Java、JS/TS  
原则：声明不是证据；只接受独立检查器运行结果。

## 证据

| 检查 | 结果 | 文件 |
| --- | --- | --- |
| Acceptance A1–A10 | **10/10 PASS** | `ACCEPTANCE_REPORT.json` |
| Substitutability SUB* | **28/28 PASS** | `SUBSTITUTABILITY_REPORT.json` |
| Go 测试 | PASS | `go test ./...` |
| 官方案例 | PASS | vercel/ms 214、Fuse 3,414、colorsys 246、JDK 229 |
| AST | 当前语言 gap 0 | `AST_CONTRACT.md` |
| CLI parity | missing 0 | `CLI_PARITY.md` |
| 流程图/序列图 | 31 commands | `CLI_FLOWS.md` |

复现：

```sh
cd /Users/mac/rust-anything/golang-anything
python3 scripts/verify_acceptance.py
python3 scripts/verify_substitutability.py
```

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
- pin-clock、--from-tests、Java JFR
- analyze 分组/manifest/ignore/risk/whole-app
- macOS/Linux/Windows CI

## 未声明完成

- Linux Docker：Acceptance 11/11、Substitutability 28/28（容器内真实运行）
- Windows 运行时证据需 CI 首次执行（本机仅交叉编译）
- 参数/schema、risk/AST 仍有启发式边界：TS/JS 仅展开自包含默认表达式，依赖原模块
  运行时的默认值仍需调用方显式传参；不要宣称任意参数/schema 完全等价
- C/Kotlin/PHP/C#/PowerShell、Android、发布产物不在当前范围
- 发布产物：已提供 GoReleaser + tag 工作流；尚未实际打 tag

## 结论

> 当前 Python/Java/JS-TS 的核心闭环与 Substitutability 主路径已通过独立检查器；不是“所有平台、所有语言、所有启发式完全等价”。
