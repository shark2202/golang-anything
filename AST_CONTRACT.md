# AST 契约：rust-anything → golang-anything

本文件由 `scripts/ast_contract.py` 生成，只读 rust-anything 的 `src/**/*.rs`，解析 golang-anything 的 `internal/**/*.go`。修改映射时改脚本，不要手改本文件；CI 运行 `python3 scripts/ast_contract.py --check`，并运行 `python3 -m unittest discover -s scripts -p 'test_*.py'`。

解析前先剥离注释与字符串（包括 Rust raw string、Go 反引号模板），避免把生成代码片段当成公共函数；`#[cfg(test)]` 项单独列出并从契约中排除。函数按以下类别计数：

- **name**：去掉分隔符后同名，且不在已知同名不同义表中。
- **semantic**：名称不同但登记了语义等价目标；目标必须真实存在，否则计为缺口。
- **adapted**：目标设计不同但语义已覆盖（如 Go 标准库构建缓存）。
- **not_applicable**：目标模型不需要。
- **internal**：crate 内部辅助，不是契约点。
- **gap**：既无同名导出也无语义等价目标的真实缺口；未实现模块也计入此类。

## 汇总

| 指标 | 数值 |
| --- | ---: |
| Rust 模块（可见） | 155 |
| Rust 公共函数（可见） | 700 |
| Rust 公共类型/项（可见） | 439 |
| 名字匹配（name） | 101 |
| 语义匹配（semantic） | 165 |
| 设计适配（adapted） | 220 |
| 目标不适用（not_applicable） | 163 |
| 内部辅助（internal） | 51 |
| **真实缺口（gap）** | **0** |
| 其中：未实现模块 | 37 个模块 / 0 个公共函数 |
| 测试项（忽略） | 2 |
| Rust 字符串中的代码片段（忽略） | 163 |
| Go 字符串中的代码片段（忽略） | 15 |
| stale 语义别名（必须为 0） | 0 |
| Go 导出函数/方法（按包，含重名） | 349 |
| Go 函数/方法（含未导出） | 1644 |

## 模块映射

| Rust 模块 | 状态 | 公共函数 | 公共项 | Go 包 | name | semantic | adapted | N/A | internal | gap | 说明 |
| --- | --- | ---: | ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `analyze` | mapped | 7 | 9 | `internal/analyze`, `internal/wholeapp` | 2 | 2 | 2 | 0 | 1 | 0 | 单元/风险/起点/整应用 |
| `android` | not_applicable | 7 | 7 | — | 0 | 0 | 0 | 7 | 0 | 0 | Android 目标专属 |
| `android_device` | not_applicable | 3 | 0 | — | 0 | 0 | 0 | 3 | 0 | 0 | Android 设备专属 |
| `app` | mapped | 11 | 17 | `internal/app` | 3 | 5 | 1 | 0 | 2 | 0 | 整应用录制/回放/漂移/文档示例/固定时钟（Python/Node） |
| `app_shadow` | mapped | 1 | 6 | `internal/app` | 1 | 0 | 0 | 0 | 0 | 0 | 整应用 shadow |
| `audit` | mapped | 9 | 5 | `internal/audit` | 9 | 0 | 0 | 0 | 0 | 0 | 审计账本 go/audit.jsonl（字段与 rust audit::Entry 相同） |
| `batch_check` | not_applicable | 11 | 2 | — | 0 | 0 | 0 | 11 | 0 | 0 | Go 的 batch 类在 Go 包内生成并由 go test 编译，没有 Rust batch_check 的生成代码检查/清理 |
| `bridge` | mapped | 33 | 13 | `internal/gotarget`, `internal/model` | 5 | 12 | 9 | 0 | 7 | 0 | 桥接/签名/保留 |
| `cache` | adapted | 6 | 2 | — | 0 | 0 | 6 | 0 | 0 | 0 | Go 使用自身构建缓存 |
| `card` | mapped | 5 | 4 | `internal/gotarget` | 0 | 5 | 0 | 0 | 0 | 0 | 报告卡片 |
| `codegen` | mapped | 15 | 7 | `internal/gotarget` | 0 | 2 | 13 | 0 | 0 | 0 | port.go 桩/驱动 |
| `codegen_batch` | adapted | 6 | 1 | `internal/gotarget` | 0 | 0 | 6 | 0 | 0 | 0 | Go 在 bridge 时生成 Go 批处理类（BatchSource），不生成 Rust 绑定层 |
| `codegen_batch_native` | adapted | 7 | 0 | `internal/gotarget` | 0 | 0 | 7 | 0 | 0 | 0 | Go 在 bridge 时生成 Go 批处理类（BatchSource），不生成 Rust 绑定层 |
| `codegen_c` | not_applicable | 16 | 2 | — | 0 | 0 | 0 | 16 | 0 | 0 | Go 目标不生成 C 绑定 |
| `codegen_csharp` | not_applicable | 9 | 0 | — | 0 | 0 | 0 | 9 | 0 | 0 | Go 目标不生成 C# 绑定 |
| `codegen_ffi` | not_applicable | 3 | 0 | — | 0 | 0 | 0 | 3 | 0 | 0 | Go 目标不生成 FFI 绑定 |
| `codegen_go` | not_applicable | 11 | 0 | — | 0 | 0 | 0 | 11 | 0 | 0 | Go 目标自身就是 Go，不需要再生成 Go 绑定 |
| `codegen_java` | not_applicable | 6 | 4 | — | 0 | 0 | 0 | 6 | 0 | 0 | Go 目标不生成 Java 绑定 |
| `codegen_kotlin` | not_applicable | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 目标不生成 Kotlin 绑定 |
| `codegen_php` | not_applicable | 6 | 0 | — | 0 | 0 | 0 | 6 | 0 | 0 | Go 目标不生成 PHP 绑定 |
| `codegen_powershell` | not_applicable | 4 | 0 | — | 0 | 0 | 0 | 4 | 0 | 0 | Go 目标不生成 PowerShell 绑定 |
| `codegen_py` | not_applicable | 4 | 2 | — | 0 | 0 | 0 | 4 | 0 | 0 | Go 目标不生成 Python 绑定 |
| `codegen_ruby` | not_applicable | 7 | 1 | — | 0 | 0 | 0 | 7 | 0 | 0 | Go 目标不生成 Ruby 绑定 |
| `codegen_swift` | not_applicable | 8 | 1 | — | 0 | 0 | 0 | 8 | 0 | 0 | Swift 源语言尚未实现（当前 Python/Java/TS 等） |
| `codegen_tswire` | not_applicable | 4 | 0 | — | 0 | 0 | 0 | 4 | 0 | 0 | Go 目标不生成 TS wire 绑定 |
| `crates` | mapped | 2 | 0 | `internal/crates` | 2 | 0 | 0 | 0 | 0 | 0 | 库 → Go module 对照表 |
| `doctor` | mapped | 9 | 6 | `internal/cli` | 0 | 1 | 0 | 0 | 8 | 0 | 工具链检查 |
| `drift` | mapped | 1 | 4 | `internal/app` | 1 | 0 | 0 | 0 | 0 | 0 | 漂移检查 |
| `effects` | mapped | 11 | 4 | `internal/app` | 5 | 5 | 1 | 0 | 0 | 0 | HTTP/SMTP/DB effects |
| `enable` | mapped | 10 | 1 | `internal/switchunit` | 3 | 3 | 4 | 0 | 0 | 0 | 原位切换：标记块/方法守卫 + kill switch |
| `error_paths` | mapped | 6 | 4 | `internal/gotarget` | 0 | 4 | 2 | 0 | 0 | 0 | 错误路径/panic 检查 |
| `from_tests` | mapped | 7 | 5 | `internal/pyparse`, `internal/gotarget` | 3 | 0 | 4 | 0 | 0 | 0 | 执行测试命令捕获调用；无命令时静态解析字面量 |
| `front_door` | mapped | 4 | 11 | `internal/app` | 2 | 1 | 1 | 0 | 0 | 0 | CLI/库前门 |
| `front_door_http` | mapped | 2 | 0 | `internal/app` | 0 | 1 | 0 | 0 | 1 | 0 | HTTP 前门 |
| `fuzz` | mapped | 8 | 6 | `internal/gotarget`, `internal/cases` | 1 | 4 | 3 | 0 | 0 | 0 | 新种子输入 |
| `gate` | mapped | 15 | 8 | `internal/gotarget` | 1 | 10 | 2 | 0 | 2 | 0 | 12 项检查 |
| `go` | mapped | 6 | 7 | `internal/goflow` | 0 | 2 | 1 | 0 | 3 | 0 | 引导式热路径闭环 |
| `harness` | mapped | 20 | 11 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 4 | 5 | 4 | 3 | 4 | 0 | 用例生成/录制/回放 |
| `harness_c` | mapped | 5 | 0 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 3 | 0 | 2 | 0 | 0 | 0 | C 用例 |
| `harness_csharp` | mapped | 5 | 0 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 3 | 0 | 2 | 0 | 0 | 0 | C# 用例 |
| `harness_go` | mapped | 6 | 0 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 3 | 0 | 3 | 0 | 0 | 0 | Go 用例 |
| `harness_java` | mapped | 3 | 0 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 3 | 0 | 0 | 0 | 0 | 0 | Java 用例 |
| `harness_kotlin` | mapped | 3 | 0 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 3 | 0 | 0 | 0 | 0 | 0 | Kotlin 用例 |
| `harness_php` | mapped | 5 | 0 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 3 | 0 | 2 | 0 | 0 | 0 | PHP 用例 |
| `harness_powershell` | mapped | 5 | 0 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 3 | 0 | 2 | 0 | 0 | 0 | PowerShell 用例 |
| `harness_py` | mapped | 5 | 1 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 3 | 0 | 2 | 0 | 0 | 0 | Python 用例 |
| `harness_ruby` | mapped | 5 | 0 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 3 | 0 | 2 | 0 | 0 | 0 | Ruby 用例 |
| `harness_swift` | adapted | 5 | 1 | `internal/cases`, `internal/gotarget`, `internal/drivers` | 0 | 0 | 5 | 0 | 0 | 0 | Swift 录制驱动（每用例独立进程，trap 记 error）；bench/coverage 未实现 |
| `http` | mapped | 1 | 3 | `internal/app` | 0 | 1 | 0 | 0 | 0 | 0 | HTTP 录制/回放 |
| `lang` | mapped | 21 | 17 | `internal/lang`, `internal/model` | 3 | 9 | 8 | 0 | 1 | 0 | 语言枚举/类型方言 |
| `lang/c` | not_applicable | 11 | 1 | — | 0 | 0 | 0 | 11 | 0 | 0 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/csharp` | adapted | 10 | 0 | `internal/csparse`, `internal/model` | 0 | 0 | 10 | 0 | 0 | 0 | C# 导出/类型：csparse 与 rust 的 csharp.rs 同口径 |
| `lang/effects` | mapped | 9 | 2 | `internal/lang`, `internal/model` | 0 | 0 | 0 | 9 | 0 | 0 | 语言枚举/类型方言 |
| `lang/go` | not_applicable | 11 | 1 | — | 0 | 0 | 0 | 11 | 0 | 0 | Go 源语言插件对 Go 目标不适用 |
| `lang/java` | mapped | 9 | 0 | `internal/javaparse`, `internal/model` | 1 | 8 | 0 | 0 | 0 | 0 | Java 导出/类型 |
| `lang/kotlin` | not_applicable | 8 | 0 | — | 0 | 0 | 0 | 8 | 0 | 0 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/php` | not_applicable | 7 | 0 | — | 0 | 0 | 0 | 7 | 0 | 0 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/powershell` | not_applicable | 8 | 0 | — | 0 | 0 | 0 | 8 | 0 | 0 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/python` | mapped | 10 | 2 | `internal/pyparse`, `internal/model` | 1 | 7 | 2 | 0 | 0 | 0 | Python 导出/类型 |
| `lang/ruby` | mapped | 8 | 0 | `internal/lang`, `internal/model` | 0 | 8 | 0 | 0 | 0 | 0 | Ruby 导出 |
| `lang/swift` | adapted | 8 | 2 | `internal/swiftparse`, `internal/model` | 0 | 0 | 8 | 0 | 0 | 0 | Swift 顶层函数/类型映射（默认参数、泛型、async、inout、闭包和自定义类型保留） |
| `lang/syntax` | adapted | 9 | 0 | `internal/tsparse` | 0 | 0 | 9 | 0 | 0 | 0 | 共享的纯 Go tree-sitter AST 适配层 |
| `lib` | mapped | 0 | 76 | `internal/cli` | 0 | 0 | 0 | 0 | 0 | 0 | crate 根/入口 |
| `library` | mapped | 0 | 1 | `internal/app` | 0 | 0 | 0 | 0 | 0 | 0 | 库前门 |
| `lift` | mapped | 4 | 5 | `internal/app` | 1 | 0 | 2 | 1 | 0 | 0 | 纯 Go 检查 |
| `mcp` | mapped | 4 | 1 | `internal/mcp` | 1 | 1 | 2 | 0 | 0 | 0 | MCP stdio |
| `mcp_prompts` | mapped | 2 | 0 | `internal/mcp` | 0 | 2 | 0 | 0 | 0 | 0 | MCP prompts |
| `mime` | mapped | 1 | 0 | `internal/app` | 1 | 0 | 0 | 0 | 0 | 0 | SMTP MIME 解析 |
| `mismatch` | mapped | 13 | 4 | `internal/cases` | 0 | 8 | 0 | 0 | 5 | 0 | 值比较/聚类/redact |
| `nested` | not_applicable | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 的各语言解析器直接处理嵌套作用域，没有独立 nested 模块 |
| `obligations` | adapted | 10 | 16 | `internal/obligations` | 0 | 0 | 10 | 0 | 0 | 0 | 义务账本/证据/standing/waive/attest/bind；surface 以 regex 读取 TS/JS 与 Python 的常见声明，其余语言从整应用录制枚举 |
| `obligations/closure` | adapted | 2 | 0 | — | 0 | 0 | 2 | 0 | 0 | 0 | 导入闭包与未知包检测未移植；Go 从整应用录制枚举 |
| `obligations/evidence` | adapted | 6 | 9 | `internal/obligations` | 0 | 0 | 6 | 0 | 0 | 0 | 录制用例到义务的证据链接 |
| `obligations/evidence/bindings` | adapted | 0 | 0 | `internal/obligations` | 0 | 0 | 0 | 0 | 0 | 0 | 录制用例到义务的证据链接 |
| `obligations/evidence/cli` | adapted | 5 | 0 | `internal/obligations` | 0 | 0 | 5 | 0 | 0 | 0 | 录制用例到义务的证据链接 |
| `obligations/evidence/lens` | adapted | 6 | 0 | `internal/obligations` | 0 | 0 | 6 | 0 | 0 | 0 | 录制用例到义务的证据链接 |
| `obligations/evidence/routes` | adapted | 4 | 0 | `internal/obligations` | 0 | 0 | 4 | 0 | 0 | 0 | 录制用例到义务的证据链接 |
| `obligations/evidence/sources` | adapted | 3 | 0 | `internal/obligations` | 0 | 0 | 3 | 0 | 0 | 0 | 录制用例到义务的证据链接 |
| `obligations/evidence/unit` | adapted | 3 | 0 | `internal/obligations` | 0 | 0 | 3 | 0 | 0 | 0 | 录制用例到义务的证据链接 |
| `obligations/facts` | adapted | 2 | 0 | — | 0 | 0 | 2 | 0 | 0 | 0 | surface 检测器的文件事实层未移植；Go 的 regex 扫描直接产出义务 |
| `obligations/gaps` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | 检测缺口分类未移植 |
| `obligations/py_file` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描同一文件；tree-sitter 文件级检测未移植 |
| `obligations/python` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/argparse` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/argv` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/ast` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/click` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/config` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/env` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/expand` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/hand` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/leak` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/libs` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/manifest` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/mounts` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/packages` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/routes` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/scope` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/tests` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/typer` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/standing` | adapted | 5 | 11 | `internal/obligations` | 0 | 0 | 5 | 0 | 0 | 0 | standing、waive/attest 决策与 ADR |
| `obligations/standing/act` | adapted | 2 | 2 | `internal/obligations` | 0 | 0 | 2 | 0 | 0 | 0 | standing、waive/attest 决策与 ADR |
| `obligations/standing/adr` | adapted | 0 | 1 | `internal/obligations` | 0 | 0 | 0 | 0 | 0 | 0 | standing、waive/attest 决策与 ADR |
| `obligations/standing/decisions` | adapted | 3 | 5 | `internal/obligations` | 0 | 0 | 3 | 0 | 0 | 0 | standing、waive/attest 决策与 ADR |
| `obligations/standing/fallbacks` | adapted | 2 | 10 | `internal/obligations` | 0 | 0 | 2 | 0 | 0 | 0 | 前门写逐条 fallback journal；`obligations fallbacks` 分类 refused/recorded/registry/outside/unreadable，可 --write/--inputs；lift 要求 standing |
| `obligations/standing/fallbacks/classify` | adapted | 2 | 0 | `internal/obligations` | 0 | 0 | 2 | 0 | 0 | 0 | 前门写逐条 fallback journal；`obligations fallbacks` 分类 refused/recorded/registry/outside/unreadable，可 --write/--inputs；lift 要求 standing |
| `obligations/standing/fallbacks/entry` | adapted | 7 | 0 | `internal/obligations` | 0 | 0 | 7 | 0 | 0 | 0 | 前门写逐条 fallback journal；`obligations fallbacks` 分类 refused/recorded/registry/outside/unreadable，可 --write/--inputs；lift 要求 standing |
| `obligations/standing/wildcard` | adapted | 0 | 0 | `internal/obligations` | 0 | 0 | 0 | 0 | 0 | 0 | standing、waive/attest 决策与 ADR |
| `obligations/surface` | adapted | 0 | 3 | `internal/obligations` | 0 | 0 | 0 | 0 | 0 | 0 | Family/Obligation/Completeness 模型 |
| `obligations/ts` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/bindings` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/cli` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/constants` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/env` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/imports` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/leak_tests` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/leaks` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/manual` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/mounts` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/packages` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/parsed` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/routes` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/strings` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/syntax` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/tests` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts_file` | unimplemented | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go 以 regex 扫描同一文件；tree-sitter 文件级检测未移植 |
| `package` | adapted | 4 | 6 | `internal/gotarget` | 0 | 0 | 4 | 0 | 0 | 0 | c-shared 库 + 宿主 wrapper 安装到显式项目并回放 |
| `package/cli` | adapted | 0 | 0 | `internal/gotarget` | 0 | 0 | 0 | 0 | 0 | 0 | c-shared 库 + 宿主 wrapper 安装到显式项目并回放 |
| `path_params` | not_applicable | 0 | 0 | — | 0 | 0 | 0 | 0 | 0 | 0 | Go analyze 按源文件夹解析路径参数，没有独立 path_params 模块 |
| `pin` | mapped | 4 | 8 | `internal/pin`, `internal/gotarget` | 0 | 3 | 1 | 0 | 0 | 0 | Python/Node 单元固定时钟/种子 |
| `port_map` | mapped | 6 | 7 | `internal/analyze` | 0 | 4 | 2 | 0 | 0 | 0 | 端口映射 |
| `process` | mapped | 10 | 5 | `internal/proc` | 0 | 6 | 0 | 0 | 4 | 0 | 超时/捕获 |
| `process/drain_io` | mapped | 0 | 0 | `internal/proc` | 0 | 0 | 0 | 0 | 0 | 0 | 超时/捕获 |
| `profile` | mapped | 8 | 11 | `internal/profile` | 3 | 1 | 2 | 1 | 1 | 0 | Python/Node/Java profiler，子进程等待归属（Python/Node） |
| `recording` | mapped | 24 | 9 | `internal/gotarget`, `internal/model` | 0 | 11 | 13 | 0 | 0 | 0 | 源码/用例指纹 |
| `report` | mapped | 1 | 0 | `internal/gotarget` | 0 | 1 | 0 | 0 | 0 | 0 | Markdown/SVG 报告 |
| `risks` | mapped | 10 | 3 | `internal/pyparse`, `internal/javaparse`, `internal/risks` | 2 | 1 | 0 | 0 | 7 | 0 | 风险表 |
| `rules` | mapped | 5 | 2 | `internal/gotarget` | 0 | 3 | 0 | 0 | 2 | 0 | RULES.md |
| `selftest` | mapped | 3 | 5 | `internal/selftest` | 3 | 0 | 0 | 0 | 0 | 0 | 工具自检 |
| `setup` | mapped | 6 | 8 | `internal/setup` | 0 | 1 | 2 | 0 | 3 | 0 | 项目本地 agent 配置 |
| `shadow` | mapped | 1 | 1 | `internal/app` | 1 | 0 | 0 | 0 | 0 | 0 | 影子代理 |
| `spec` | mapped | 7 | 11 | `internal/spec` | 6 | 1 | 0 | 0 | 0 | 0 | new/spec 工作流 |
| `state` | mapped | 8 | 4 | `internal/state` | 8 | 0 | 0 | 0 | 0 | 0 | 端口版本/戳记/保存读取 |
| `tolerance` | mapped | 5 | 1 | `internal/cases` | 0 | 5 | 0 | 0 | 0 | 0 | 浮点容差 |
| `ts` | mapped | 1 | 7 | `internal/lang` | 1 | 0 | 0 | 0 | 0 | 0 | TS 读取/导出 |
| `ts/deps` | mapped | 2 | 2 | `internal/lang` | 0 | 2 | 0 | 0 | 0 | 0 | TS 读取/导出 |
| `ts/discover` | mapped | 2 | 4 | `internal/lang` | 0 | 2 | 0 | 0 | 0 | 0 | TS 读取/导出 |
| `ts/exports` | mapped | 5 | 4 | `internal/lang` | 0 | 4 | 0 | 1 | 0 | 0 | TS 读取/导出 |
| `ts/jsdoc` | mapped | 6 | 2 | `internal/lang` | 0 | 6 | 0 | 0 | 0 | 0 | TS 读取/导出 |
| `ts/scan` | mapped | 2 | 5 | `internal/lang` | 0 | 2 | 0 | 0 | 0 | 0 | TS 读取/导出 |
| `ts/shape` | mapped | 2 | 1 | `internal/lang` | 0 | 2 | 0 | 0 | 0 | 0 | TS 读取/导出 |
| `ts/tsconfig` | mapped | 2 | 1 | `internal/lang` | 0 | 2 | 0 | 0 | 0 | 0 | TS 读取/导出 |
| `walk` | adapted | 7 | 1 | `internal/walk` | 0 | 0 | 7 | 0 | 0 | 0 | `internal/walk` 读取 .gitignore/.ignore（对应 ignore crate 的 parents(false) 与仓库根检查）；file_url_path 等进程辅助不适用 |
| `whole_app` | mapped | 2 | 5 | `internal/wholeapp` | 0 | 2 | 0 | 0 | 0 | 0 | 入口/依赖/分批 |
| `wire` | mapped | 4 | 2 | `internal/app` | 0 | 0 | 0 | 4 | 0 | 0 | 接线桩/二进制 wire |

## 语义匹配（名称不同，语义等价）

| Rust | Go | 依据 |
| --- | --- | --- |
| `analyze::analyze_lang` | `internal/analyze.Analyze` | Go Analyze 按 lang 过滤 |
| `analyze::analyze_opts` | `internal/analyze.Analyze` | 选项由 CLI 传入 Analyze |
| `app::cases_dir` | `internal/app.CasesPath` | cases 目录 |
| `app::load` | `internal/app.LoadConfig` | 读取配置 |
| `app::redacted` | `internal/app.Replay` | 回放结果按形状重写 |
| `app::replay_redacted` | `internal/app.Replay` | redact 回放 |
| `app::shell_split` | `internal/app.SplitCommand` | 拆分命令行 |
| `bridge::after_cut_over` | `internal/model.EndStateAfterCutOver` | 端口匹配后还要做什么 |
| `bridge::bridge` | `internal/gotarget.WritePort` | 生成端口桩与 manifest |
| `bridge::class_reason` | `internal/model.Bridgeable` | 保留原因 |
| `bridge::from_ts` | `internal/model.ParseTSType` | TS 类型注解 → 目标类型 |
| `bridge::js_only_reason` | `internal/model.Bridgeable` | 保留原因 |
| `bridge::lib_name` | `internal/model.LibName` | 端口库/包名 |
| `bridge::load` | `internal/gotarget.ReadManifest` | 读取 manifest |
| `bridge::name` | `internal/model.EndStateName` | end-state 序列化名 |
| `bridge::parse` | `internal/gotarget.ReadManifest` | 读取 manifest，并把相对 root 解析成绝对路径 |
| `bridge::resolve_aliases` | `internal/lang.expandAlias` | 展开类型别名 |
| `bridge::save` | `internal/gotarget.WriteManifest` | 写入 manifest |
| `bridge::ts_functions` | `internal/lang.Parse` | 按语言解析导出函数 |
| `card::fallback_rate` | `internal/gotarget.FallbackRate` | 原始程序回答的用例占比 |
| `card::machine` | `internal/gotarget.Machine` | CPU/核数/系统 |
| `card::markdown` | `internal/gotarget.BuildReport` | 报告卡片 Markdown |
| `card::report` | `internal/gotarget.BuildReport` | 报告卡片 |
| `card::svg` | `internal/gotarget.reportSVG` | 报告 SVG |
| `codegen::parse_port` | `internal/gotarget.apiCheck` | 解析端口签名 |
| `codegen::port_rs` | `internal/gotarget.portSource` | 生成端口桩 |
| `doctor::run` | `internal/cli.cmdDoctor` | 工具链检查命令 |
| `effects::from_args` | `internal/app.ParseEffects` | 解析 --effect 参数 |
| `effects::from_args_with_responses` | `internal/app.ParseEffects` | 解析 effect 响应规则 |
| `effects::merge` | `internal/app.MergeEffects` | 合并已保存与本次 effects |
| `effects::parse` | `internal/app.ParseEffects` | 解析 effects 配置 |
| `effects::start` | `internal/app.StartSinks` | 启动 HTTP/SMTP sink |
| `enable::enable_only` | `internal/switchunit.EnableWith` | 只启用点名的函数 |
| `enable::guard` | `internal/switchunit.EnableWith` | 写入标记块/方法守卫 |
| `enable::guard_cases` | `internal/switchunit.EnableWith` | 只给选中的函数写守卫 |
| `error_paths::checks` | `internal/gotarget.Checks` | error cases/panic 检查 |
| `error_paths::panics` | `internal/gotarget.Panics` | 端口 panic 扫描 |
| `error_paths::raises` | `internal/gotarget.Raises` | 原始程序故意失败处 |
| `error_paths::recorded_errors` | `internal/gotarget.RecordedErrors` | 有失败用例的函数 |
| `front_door::load` | `internal/app.loadWiring` | 读取前门 wiring 配置 |
| `front_door_http::parse` | `internal/app.parseRoute` | 解析 `METHOD /path` 路由 |
| `fuzz::held_out` | `internal/gotarget.Fuzz` | held-out 用 Fuzz 生成新输入并比较 |
| `fuzz::recover_interrupted` | `internal/gotarget.RecoverInterrupted` | 读录制前恢复被中断的 fuzz |
| `fuzz::take` | `internal/gotarget.TakeRecordingLock` | 录制的独占文件锁 |
| `fuzz::take_recovered` | `internal/gotarget.TakeRecordingLock` | 取锁后由 RecoverInterrupted 恢复 |
| `gate::gate_with` | `internal/gotarget.GateStreamWithContext` | 带选项与上下文的 gate |
| `gate::known_diffs_problem` | `internal/gotarget.knownDiffsCheck` | known-diffs 问题文本 |
| `gate::literals_check` | `internal/gotarget.literalsCheck` | 硬编码字面量检查 |
| `gate::panics_check` | `internal/gotarget.Checks` | error cases 与 panic 两项检查 |
| `gate::ported_check` | `internal/gotarget.apiCheck` | 端口函数/签名检查 |
| `gate::runtime_check` | `internal/gotarget.runtimeCheck` | 加载插件/读端口外文件的检查；执行程序由 spawns |
| `gate::rust_checks` | `internal/gotarget.commandCheck` | gofmt/vet/build/test |
| `gate::save_tests_baseline` | `internal/gotarget.testsCheck` | 保存测试基线 |
| `gate::spawns_check` | `internal/gotarget.spawnsCheck` | 端口启动程序的检查 |
| `gate::tests_check` | `internal/gotarget.testsCheck` | 测试数量回退检查 |
| `go::go` | `internal/goflow.Run` | 引导式 profile→bridge→record→gate |
| `go::pick` | `internal/goflow.choose` | 选择最热函数 |
| `harness::diff_full` | `internal/gotarget.Diff` | 完整回放比较 |
| `harness::diff_full_with_counts` | `internal/gotarget.Diff` | 完整回放比较（含计数） |
| `harness::generate_salted` | `internal/cases.GenerateFresh` | 按种子生成新输入 |
| `harness::record_allowing_dropped` | `internal/gotarget.Record` | record --allow-dropped |
| `harness::trap_args` | `internal/cases.Generate` | 语义陷阱语料 |
| `http::free_port` | `internal/app.freePort` | 选择空闲端口 |
| `lang::detect_optional` | `internal/lang.Detect` | 检测可选语言（Go 用 bool 返回） |
| `lang::discover` | `internal/lang.Parse` | 发现模块导出 |
| `lang::exports` | `internal/lang.Parse` | 发现导出函数/类型 |
| `lang::holds_state` | `internal/gotarget.holdsState` | 状态理由是否沿调用链传播 |
| `lang::is_singleton_call` | `internal/javaparse.isSingletonCall` | 单例访问器识别 |
| `lang::lookup` | `internal/model.ParseType` | 按语言查类型 |
| `lang::name` | `internal/model.String` | 语言名称 |
| `lang::resolve` | `internal/model.ParseType` | 解析类型方言 |
| `lang::scan` | `internal/lang.Parse` | 扫描源文件 |
| `lang/java::discover` | `internal/javaparse.Parse` | Java 导出发现 |
| `lang/java::exports` | `internal/javaparse.Parse` | Java 导出函数 |
| `lang/java::java_to_ts` | `internal/model.ParseJavaType` | Java → TS 类型 |
| `lang/java::java_to_ts_param` | `internal/model.ParseJavaType` | Java → TS 参数类型 |
| `lang/java::lookup` | `internal/model.ParseJavaType` | Java 类型查找 |
| `lang/java::package_name` | `internal/javaparse.packageName` | Java 包名 |
| `lang/java::resolve` | `internal/model.ParseJavaType` | Java 类型解析 |
| `lang/java::scan` | `internal/javaparse.Parse` | 扫描 Java 源 |
| `lang/python::discover` | `internal/pyparse.Parse` | Python 导出发现 |
| `lang/python::exports` | `internal/pyparse.Parse` | Python 导出函数 |
| `lang/python::infer_numbers` | `internal/pyparse.inferPythonParams` | 未注解参数在算术/比较中当数字 |
| `lang/python::lookup` | `internal/model.ParsePyType` | Python 类型查找 |
| `lang/python::resolve` | `internal/model.ParsePyType` | Python 类型解析 |
| `lang/python::scan` | `internal/pyparse.Parse` | 扫描 Python 源 |
| `lang/python::to_ts_type` | `internal/model.ParsePyType` | Python → TS 类型 |
| `lang/ruby::discover` | `internal/lang.parseRuby` | Ruby 导出发现 |
| `lang/ruby::exports` | `internal/lang.parseRuby` | Ruby 导出函数 |
| `lang/ruby::lookup` | `internal/model.ParseRubyType` | Ruby 类型查找 |
| `lang/ruby::receiver` | `internal/lang.parseRuby` | 方法接收者 |
| `lang/ruby::resolve` | `internal/model.ParseRubyType` | Ruby 类型解析 |
| `lang/ruby::scan` | `internal/lang.parseRuby` | 扫描 Ruby 源 |
| `lang/ruby::signature` | `internal/lang.parseRuby` | Ruby 签名 |
| `lang/ruby::yard_to_ts` | `internal/model.ParseRubyType` | YARD → TS 类型 |
| `mcp::handle` | `internal/mcp.ServeIO` | 处理一条 MCP 消息 |
| `mcp_prompts::get` | `internal/mcp.GetPrompt` | MCP prompt 内容 |
| `mcp_prompts::list` | `internal/mcp.ListPrompts` | MCP prompts 列表 |
| `mismatch::annotate` | `internal/gotarget.Annotate` | 补上第一个差异的位置 |
| `mismatch::group_mismatches` | `internal/gotarget.GroupMismatches` | 差异聚类 |
| `mismatch::locate_in` | `internal/gotarget.LocateIn` | JSON 值第一个差异路径 |
| `mismatch::locate_value` | `internal/gotarget.LocateValue` | 单元结果第一个差异 |
| `mismatch::redact_diff` | `internal/gotarget.Diff` | 差异按形状脱敏 |
| `mismatch::redact_mismatch` | `internal/app.compareCase` | 单个用例差异脱敏 |
| `mismatch::redact_replay` | `internal/app.Replay` | 回放结果脱敏 |
| `mismatch::replay_groups` | `internal/app.ReplayGroups` | 整应用差异聚类 |
| `pin::apply` | `internal/pin.ApplyEnv` | 把固定值写入环境 |
| `pin::load` | `internal/app.resolvePin` | 读取已保存的 pin |
| `pin::supported` | `internal/gotarget.pinLangSupported` | 语言是否支持固定 |
| `port_map::changed` | `internal/analyze.ChangedPorts` | 源单元已变化的端口数 |
| `port_map::map` | `internal/analyze.Ports` | 扫描已录制端口 |
| `port_map::markdown` | `internal/cli.renderMapMarkdown` | 端口地图 Markdown |
| `port_map::ported_units` | `internal/analyze.Ports` | 已移植单元 |
| `process::limit` | `internal/proc.Run` | 超时限制 |
| `process::output` | `internal/proc.Run` | 捕获输出 |
| `process::sandbox_ready` | `internal/sandbox.Tool` | 沙箱工具探测 |
| `process::status` | `internal/proc.Run` | 运行并取退出码 |
| `process::status_with_input` | `internal/proc.Run` | 带输入运行 |
| `process::wrap` | `internal/sandbox.Wrap` | 把命令放进沙箱 |
| `profile::profile` | `internal/profile.Run` | 运行 profiler |
| `recording::apply_known` | `internal/gotarget.ApplyKnown` | 按 known-diffs 接受差异 |
| `recording::cases_tampered` | `internal/gotarget.recordingCheck` | 用例被编辑检查 |
| `recording::coverage_line` | `internal/gotarget.CoverageLine` | 覆盖摘要行 |
| `recording::fingerprint` | `internal/gotarget.SourceHash` | 源码指纹 |
| `recording::known_diffs` | `internal/gotarget.KnownDiffs` | 读取 known-diffs.jsonl |
| `recording::last_diff` | `internal/gotarget.LastDiff` | 上次回放通过数 |
| `recording::node_coverage` | `internal/gotarget.NodeCoverage` | V8 行覆盖 |
| `recording::save_fingerprint` | `internal/gotarget.SaveFingerprint` | 保存指纹与覆盖 |
| `recording::saved_coverage` | `internal/gotarget.SavedCoverage` | 已保存的覆盖 |
| `recording::stale` | `internal/gotarget.Stale` | 录制是否过期 |
| `recording::track` | `internal/gotarget.Track` | 回放趋势 |
| `report::markdown` | `internal/gotarget.BuildReport` | 生成 Markdown/SVG 报告 |
| `risks::regex_classes_differ` | `internal/risks.FoldsDifferently` | 正则大小写折叠差异 |
| `rules::add` | `internal/gotarget.UpdateRules` | 追加规则 |
| `rules::file` | `internal/gotarget.UpdateRules` | RULES.md 的读写 |
| `rules::load` | `internal/gotarget.UpdateRules` | 读取并去重规则 |
| `setup::setup` | `internal/setup.Apply` | 写项目本地 agent 配置 |
| `spec::new_app` | `internal/spec.New` | new 写出 spec 应用骨架 |
| `tolerance::apply` | `internal/cases.Equal` | 按容差比较值 |
| `tolerance::check` | `internal/cases.Equal` | 按容差比较值 |
| `tolerance::check_bounded` | `internal/gotarget.CheckBoundedTolerance` | 浮点容差定界 |
| `tolerance::line_close` | `internal/app.lineMatches` | 按容差比较行 |
| `tolerance::values_close` | `internal/cases.Equal` | 按容差比较值 |
| `ts/deps::lookup` | `internal/crates.Find` | npm 包 → Go module |
| `ts/deps::package_name` | `internal/lang.PackageSpec` | 裸导入的包部分 |
| `ts/discover::discover` | `internal/lang.DiscoverWorkspace` | 发现包与源文件 |
| `ts/discover::join` | `internal/lang.JoinSource` | 拼接包目录与路径 |
| `ts/exports::declared_functions` | `internal/lang.DeclaredFunctions` | 全部函数声明 |
| `ts/exports::exported_classes` | `internal/lang.ExportedClasses` | 导出类及方法 |
| `ts/exports::exported_functions` | `internal/lang.ExportedFunctions` | 导出函数 |
| `ts/exports::local_types` | `internal/lang.LocalTypes` | 接口与类型别名 |
| `ts/jsdoc::apply_declarations` | `internal/lang.ApplyDeclarations` | 用声明补全类型 |
| `ts/jsdoc::declaration_file` | `internal/lang.DeclarationFile` | 兄弟 .d.ts 声明文件 |
| `ts/jsdoc::leading` | `internal/lang.JSDocLeading` | 读取前导 JSDoc |
| `ts/jsdoc::param` | `internal/lang.Param` | 按名查找 @param |
| `ts/jsdoc::parse` | `internal/lang.ParseJSDoc` | 解析 JSDoc 注释体 |
| `ts/jsdoc::to_ts` | `internal/lang.JSDocToTS` | JSDoc 类型 → TS 类型 |
| `ts/scan::platform_of` | `internal/lang.PlatformOf` | 导入说明符绑定的平台 |
| `ts/scan::scan` | `internal/lang.ScanTS` | 导入/平台/循环/代码行 |
| `ts/shape::parse` | `internal/model.ParseTSType` | 类型文本 → 目标类型 |
| `ts/shape::resolve` | `internal/lang.ResolveShape` | 展开类型别名后解析 |
| `ts/tsconfig::candidates` | `internal/lang.Candidates` | 路径别名的候选文件 |
| `ts/tsconfig::nearest` | `internal/lang.NearestTSConfig` | 最近的 tsconfig 路径别名 |
| `whole_app::declared` | `internal/analyze.DeclaredDependencies` | manifest 声明的运行时依赖 |
| `whole_app::whole_app` | `internal/wholeapp.Analyze` | 整应用计划嵌入 analyze.Report.whole_app |

## 设计适配（语义已覆盖，不计入缺口）

| Rust | 说明 |
| --- | --- |
| `analyze::for_lang` | Go 目标是 Go 本身，没有 napi/PyO3/JNI 等绑定种类 |
| `analyze::read_source` | Go Analyze 直接读源文件并在 parseUnit 里剥离 BOM |
| `app::cli_root_arg` | Go 前门按命令/路由分发，没有 clap root arg |
| `bridge::add_batches` | Go 在 bridge 时由 BatchSource 生成批处理类，没有事后 add_batches |
| `bridge::is_empty` | Go 的别名解析用 map，不需要 AliasIndex 的 is_empty |
| `bridge::len` | Go 的别名解析用 map，不需要 AliasIndex 容量接口 |
| `bridge::match_export_names` | Go 解析导出列表时直接记录别名，不需要回填端口函数名 |
| `bridge::new` | Go 的别名解析用 map，不需要 AliasIndex 容量接口 |
| `bridge::param_type` | Go 在源解析阶段处理 rest/可选参数（Param.Variadic/HasDefault/Optional） |
| `bridge::resolve_aliases_with` | Go 在 model.ParseTSType 与各语言解析器里解析别名 |
| `bridge::rust` | Go 目标直接生成 Go 类型（Type.GoType），不生成 Rust 类型 |
| `bridge::types_in_scope_cached` | Go 解析器每次直接读取导入文件，不做进程内缓存 |
| `codegen::all` | Go 目标写出 port.go 并直接 import，不生成绑定清单 |
| `codegen::cargo_toml` | Go 目标用 go.mod |
| `codegen::ensure_deps` | Go 依赖由 go.mod 管理 |
| `codegen::guard_cjs` | Go 目标没有 CJS 绑定入口 |
| `codegen::has_effects` | Go codegen 不生成读取 effects 的桩；effects 由端口实现决定 |
| `codegen::index_cjs` | Go 目标没有 CJS 绑定入口 |
| `codegen::is_async` | TS 解析阶段把 async 函数留在源语言 |
| `codegen::lib_rs` | Go 端口直接 import，无 Rust 绑定层 |
| `codegen::needs_json` | Go 驱动统一用 encoding/json |
| `codegen::prints` | Go 前门自己决定输出，生成的桩不打印 |
| `codegen::required_deps` | Go 依赖由 go.mod 管理 |
| `codegen::visible` | Go 端口导出的符号就是全部可调用 API，没有可见性分层 |
| `codegen::wire` | Go 驱动统一用 encoding/json，不需要二进制 wire |
| `effects::dump_failure` | Go EventSink.Take 直接生成 dump 文本与失败后缀 |
| `enable::is_supported` | Go 按 manifest 的 kind/lang 判断，没有独立函数 |
| `enable::original_only` | Go 用 GOLANG_ANYTHING_MODE=old / UNIT=original 环境变量保留原实现，不生成原实现的回退层 |
| `enable::select_matching` | Go 在 EnableWith 里按 --only/--partial 选择函数，没有独立函数 |
| `enable::supported` | Go 按 manifest 的 kind/lang 判断，没有独立函数 |
| `error_paths::raise_sites` | Go 的 gate 以录制中的失败用例判定错误路径，没有从源码扫描 raise/throw 位置 |
| `error_paths::reads_raises` | Go 没有按语言的 raise 扫描表；错误路径证据来自录制 |
| `from_tests::capped_notice` | Go 的捕获按函数限 1000 条，但不写按字节截断的提示 |
| `from_tests::format_bytes` | Go 的捕获不使用字节阈值格式化 |
| `from_tests::new` | Go 的测试捕获直接写端口工作目录，没有 Rust 的临时 scope 跟踪器 |
| `from_tests::publish_test_inputs` | Go 的捕获直接写 inputs 文件，不做原子发布 |
| `front_door::kill_switch` | Go 前门用 GOLANG_ANYTHING_NO_FALLBACK/回退日志控制，不生成每单元 kill switch |
| `fuzz::failed` | Go 用 FuzzResult.Failed 字段，没有 HeldOutOutcome 类型 |
| `fuzz::total` | Go 用 FuzzResult.Cases 字段，没有 HeldOutOutcome 类型 |
| `fuzz::unsupported` | Go 在 gate 的 held-out 检查里按语言说明是否运行 |
| `gate::enable_preflight` | Go enable 自己回放检查，不需要 gate 预检 |
| `gate::set_events` | Go gate --json-events 用 emit 回调，没有事件列表 |
| `go::slower_advice` | Go 的 go 流程用 Next 文本给出下一步，不生成 Rust enable/batch 建议 |
| `harness::build` | Go 端口由 go build 构建，无原生包装库 |
| `harness::mostly_threw` | Go 用结果/错误比较，不单独判断 mostly_threw |
| `harness::scenarios` | Go 的 TS 解析只移植函数，不把类当作可移植单元，因此不生成类场景 |
| `harness::scenarios_salted` | Go 的 TS 解析只移植函数，不把类当作可移植单元，因此不生成类场景 |
| `harness_c::build` | Go 端口由 go build 构建，无原生包装库 |
| `harness_c::built_library` | Go 端口由 go build 构建，无原生包装库 |
| `harness_csharp::build` | Go 端口由 go build 构建，无原生包装库 |
| `harness_csharp::built_file` | Go 端口由 go build 构建，无原生包装库 |
| `harness_go::import_path` | Go 源语言对 Go 目标不适用 |
| `harness_go::wrapper_go_mod` | Go 源语言对 Go 目标不适用 |
| `harness_go::wrapper_module` | Go 源语言对 Go 目标不适用 |
| `harness_php::build` | Go 端口由 go build 构建，无原生包装库 |
| `harness_php::built_file` | Go 端口由 go build 构建，无原生包装库 |
| `harness_powershell::build` | Go 端口由 go build 构建，无原生包装库 |
| `harness_powershell::built_file` | Go 端口由 go build 构建，无原生包装库 |
| `harness_py::build` | Go 端口由 go build 构建，无原生包装库 |
| `harness_py::package` | Go 端口由 go build 构建，无 Python 包装包 |
| `harness_ruby::build` | Go 端口由 go build 构建，无原生包装库 |
| `harness_ruby::wrapper_path` | Go 端口由 go build 构建，无 Ruby 包装文件 |
| `lang::is_uses_class` | Go 用 S6 类句柄承载类实例，不使用 rust 的 uses-the-class 理由（目标模型差异） |
| `lang::reads_app_state` | Go 在 javaparse.stateReason 里直接构造理由，没有独立函数 |
| `lang::reads_singleton` | Go 在 javaparse.stateReason 里内联识别单例，没有独立函数 |
| `lang::resolve_cached` | Go 解析器直接解析，不做跨调用缓存 |
| `lang::skip_dirs` | Go 在 walk/analyze 内部维护 skipDirs 表 |
| `lang::skips_dir` | Go 的 analyze 用一套全局跳过名单，C# 额外跳过 bin/obj；没有按语言拆分的 skips_dir |
| `lang::uses_class` | Go 用 S6 类句柄承载类实例，不使用 rust 的 uses-the-class 理由（目标模型差异） |
| `lang::without_bom` | Go 解析器在读取时统一剥离 BOM |
| `lang/python::new` | Go 的 Python 插件没有构造函数分析 |
| `lang/python::resolve_with` | Go 用 model.ParsePyType 直接解析注解 |
| `lift::is_obligation_blocker` | Go 的 lift 以 fallback 计数判定，不解析义务 blocker 文本 |
| `lift::refresh_cases_test` | Go 没有生成 Rust 的 tests/app_cases.rs，lift 不刷新它 |
| `mcp::cancelled` | Go MCP 是同步 stdio 循环，没有取消请求 |
| `mcp::track` | Go MCP 不跟踪进度通知 |
| `obligations/closure::follow` | Go 的 surface 从整应用录制枚举，没有导入闭包分析 |
| `obligations/closure::owns` | Go 的 surface 从整应用录制枚举，没有包归属分析 |
| `obligations/facts::at` | Go 的 surface 从整应用录制枚举，没有文件事实层 |
| `obligations/facts::new` | Go 的 surface 从整应用录制枚举，没有文件事实层 |
| `obligations/standing/fallbacks::run` | Go 的前门只写 fallback 计数日志，lift 直接拒绝非零；没有逐条 fallback 账本 |
| `obligations/standing/fallbacks/classify::blocks` | Go 没有逐条 fallback 分类 |
| `obligations/standing/fallbacks/classify::case_name` | Go 没有逐条 fallback 分类 |
| `obligations/standing/fallbacks/entry::digest` | Go 没有逐条 fallback 条目 |
| `obligations/standing/fallbacks/entry::id` | Go 没有逐条 fallback 条目 |
| `obligations/standing/fallbacks/entry::is_unreadable` | Go 没有逐条 fallback 条目 |
| `obligations/standing/fallbacks/entry::kind_name` | Go 没有逐条 fallback 条目 |
| `obligations/standing/fallbacks/entry::served` | Go 没有逐条 fallback 条目 |
| `obligations/standing/fallbacks/entry::stored_line` | Go 没有逐条 fallback 条目 |
| `obligations/standing/fallbacks/entry::summary` | Go 没有逐条 fallback 条目 |
| `pin::set` | Go 用 pin.Config 与环境变量固定时钟/种子，不写 pinned.json 或 Rust helper |
| `port_map::markdown_with` | Go map 直接输出 Markdown，没有 untrusted 标记 |
| `port_map::untrusted` | Go map 不区分未验证端口 |
| `profile::notes` | Go profile 直接生成 notes 字段，没有独立函数 |
| `profile::profile_for` | Go 的 profile.Run 同时接受 caller/root/command，不拆 profile_for |
| `recording::entry_label` | Go 的 known-diffs 输出不构造这种标签 |
| `recording::is_exact` | Go 用 diffNotes 生成松紧说明 |
| `recording::line` | Go 用 diffNotes/notes 字段生成松紧说明 |
| `recording::listed` | Go 的 known-diffs 读取直接比较 fn/args/actual |
| `recording::messages_line` | Go 的 gate 在 --error-messages 关闭时只比较类型，不打印这行提示 |
| `recording::ok` | Go 用 Compare/Equal 返回布尔 |
| `recording::put_back` | Go fuzz 用临时恢复目录 |
| `recording::put_back_after` | Go fuzz 用临时恢复目录 |
| `recording::python_coverage` | Go 的 coverage 只报告 Node V8 覆盖；Python 覆盖尚未实现 |
| `recording::read` | Go 用 ReadRecordedFrom/KnownDiffs 读取 |
| `recording::refusal` | Go 用 recordingCheck 生成拒绝原因 |
| `recording::save` | Go 用 WriteRecordedFrom |
| `recording::verify` | Go 用 recordingCheck 校验指纹 |
| `setup::launcher` | Go setup 直接写二进制路径，不生成 npx 启动器 |
| `setup::npx_package` | Go 没有 npx 包名 |

## 真实缺口

无。

## 内部辅助（不参与契约比较）

| Rust | 说明 |
| --- | --- |
| `analyze::label` | 报告标签格式化 |
| `app::at` | Problem 构造器；Go 在 compareCase 内联 |
| `app::new` | Problem 构造器；Go 在 compareCase 内联 |
| `bridge::contains_json` | JSON 形状判断 |
| `bridge::label` | 端口标签 |
| `bridge::refresh` | 内部缓存刷新 |
| `bridge::snake_case` | 命名转换 |
| `bridge::substitute_constraints` | 泛型约束替换 |
| `bridge::substitute_json` | JSON 占位替换 |
| `bridge::types_in_scope` | 类型作用域 |
| `doctor::entry_state` | doctor 条目状态文本 |
| `doctor::grade` | doctor 条目评分 |
| `doctor::ok` | doctor 条目状态 |
| `doctor::parse_java_version` | 版本字符串解析 |
| `doctor::parse_version` | 版本字符串解析 |
| `doctor::php_has_ffi` | PHP FFI 探测 |
| `doctor::skill_state` | skill 状态文本 |
| `doctor::text` | doctor 输出格式化 |
| `front_door_http::key` | HTTP 键规范化 |
| `gate::test_counts` | 测试/断言计数 |
| `gate::text` | gate 输出格式化 |
| `go::agent_command` | agent 命令文本 |
| `go::crate_name` | crate 名推断 |
| `go::task` | 任务文本 |
| `harness::bench_rows` | bench 表格行 |
| `harness::per_function_counts` | 按函数统计 |
| `harness::speed_phrase` | 速度描述 |
| `harness::verdict` | 回放结论文本 |
| `lang::registry` | 语言注册表 |
| `mismatch::describe` | 差异描述 |
| `mismatch::hash` | 差异哈希 |
| `mismatch::label` | 差异标签 |
| `mismatch::new` | 差异对象构造 |
| `mismatch::shape` | 值形状 |
| `process::seconds` | 超时秒数格式化 |
| `process::stderr_text` | stderr 文本 |
| `process::stdout_text` | stdout 文本 |
| `process::success` | 退出码判定 |
| `profile::child_summary` | 子进程摘要 |
| `risks::compiled_by` | 风险来源 |
| `risks::regex_folds_differently` | 正则折叠差异说明 |
| `risks::regex_needs_fancy` | 正则特性判断 |
| `risks::severity` | 风险等级 |
| `risks::title` | 风险标题 |
| `risks::uses_regex` | 风险是否涉及正则 |
| `risks::weight` | 风险权重 |
| `rules::repo_of` | 规则所属仓库 |
| `rules::section` | 规则分节 |
| `setup::home` | 配置目录 |
| `setup::name` | 配置文件名 |
| `setup::text` | 配置文本 |

## 名字相同但语义不同（不按 name 匹配）

| Rust | 原因 |
| --- | --- |
| `pin::set` | Rust 写入 pin 文件；Go pin.Set 写环境变量，语义不同 |

## 测试项（`#[cfg(test)]`，已忽略）

- `js_number`：`math_round`（#[cfg(test)] 模块）, `number_to_string`（#[cfg(test)] 模块）

## 字符串中的代码片段（不是公共 API，已忽略）

Rust：
- `bridge`：`arr_length`, `byte_offset`, `index_of`, `last_index_of`, `port`, `slice`, `slice_units`, `str_length`, `units`, `utf16_offset`
- `codegen`：`PathBuf`, `Payload`, `Value`, `as_number`, `from_json`, `from_plain_json`, `fuzzy_score`, `is_undefined`, `js`, `locate`, `merge`, `new`, `number`, `port`, `rank`, `raw`, `sort`, `string_units`, `to_json`, `to_plain_json`, `typed`, `undefined`, `utf16`, `utf16_string`
- `codegen_batch`：`FuzzyScoreIndex`, `JoinedStrings`, `add`, `from_float64`, `from_joined`, `new`, `rank`, `run`, `run_joined`
- `codegen_c`：`CChars`, `new`, `peek`, `port`, `to_bytes`
- `codegen_ffi`：`call_json`, `port`
- `codegen_go`：`echo`, `pong`, `pure_pong`
- `codegen_java`：`echo`, `pong`, `pure_pong`
- `codegen_py`：`FromPy`, `Num`, `ToPy`, `arg`, `argument`, `f`, `from_py`, `given`, `into_py`, `js`, `max`, `min`, `modulo`, `one_a`, `optional_type`, `port`, `pyconv`, `to_py`, `true_div`, `utf16`
- `codegen_ruby`：`arg`, `echo`, `from_rb`, `pong`, `port`, `pure_pong`, `to_rb`
- `codegen_tswire`：`rust_anything_wire_flush`, `rust_anything_wire_in`, `rust_anything_wire_init`, `rust_anything_wire_memory`, `rust_anything_wire_out`
- `error_paths`：`parse_port`
- `front_door`：`ROOT`, `command`, `dispatch`, `report_fallbacks`, `run`, `run_with_stdin`
- `front_door_http`：`Original`, `handle`, `proxy`, `report_fallbacks`, `router`, `shutdown_signal`, `start`, `stop`
- `gate`：`D`, `O`, `SUM`, `T`, `a`, `add`, `b`, `c`, `d`, `f`, `g`, `gpu`, `greet`, `h`, `i`, `label`, `ok`, `open`, `ratio`, `t`, `table`
- `harness`：`f`
- `lift`：`js`
- `pin`：`getrandbits`, `next_u32`, `now_ms`, `now_secs`, `randbelow`, `random`
- `selftest`：`grade`, `half`, `shout`
- `state`：`f`
- `wire`：`MISMATCH`, `Reader`, `Schema`, `Writer`, `bool`, `count`, `f64`, `fn`, `i64`, `list`, `map`, `map16`, `new`, `opt`, `opt_js`, `opt_string`, `read_dyn`, `read_dyn_opt`, `read_value`, `required`, `required_js`, `string`, `string16`, `tag`, `units`, `write_dyn`, `write_value`
Go：
- `internal/app`：`Flush`, `Run`, `Unwrap`, `Write`, `WriteHeader`
- `internal/gotarget`：`GoAsyncCancel`, `GoAsyncPoll`, `GoAsyncStart`, `GoCall`, `GoCancel`, `GoFree`, `GoIterClose`, `GoIterNext`, `GoIterStart`, `GoResume`

## 目标不适用 / 未实现模块

| Rust 模块 | 状态 | 公共函数 | 说明 |
| --- | --- | ---: | --- |
| `android` | not_applicable | 7 | Android 目标专属 |
| `android_device` | not_applicable | 3 | Android 设备专属 |
| `batch_check` | not_applicable | 11 | Go 的 batch 类在 Go 包内生成并由 go test 编译，没有 Rust batch_check 的生成代码检查/清理 |
| `codegen_c` | not_applicable | 16 | Go 目标不生成 C 绑定 |
| `codegen_csharp` | not_applicable | 9 | Go 目标不生成 C# 绑定 |
| `codegen_ffi` | not_applicable | 3 | Go 目标不生成 FFI 绑定 |
| `codegen_go` | not_applicable | 11 | Go 目标自身就是 Go，不需要再生成 Go 绑定 |
| `codegen_java` | not_applicable | 6 | Go 目标不生成 Java 绑定 |
| `codegen_kotlin` | not_applicable | 0 | Go 目标不生成 Kotlin 绑定 |
| `codegen_php` | not_applicable | 6 | Go 目标不生成 PHP 绑定 |
| `codegen_powershell` | not_applicable | 4 | Go 目标不生成 PowerShell 绑定 |
| `codegen_py` | not_applicable | 4 | Go 目标不生成 Python 绑定 |
| `codegen_ruby` | not_applicable | 7 | Go 目标不生成 Ruby 绑定 |
| `codegen_swift` | not_applicable | 8 | Swift 源语言尚未实现（当前 Python/Java/TS 等） |
| `codegen_tswire` | not_applicable | 4 | Go 目标不生成 TS wire 绑定 |
| `lang/c` | not_applicable | 11 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/go` | not_applicable | 11 | Go 源语言插件对 Go 目标不适用 |
| `lang/kotlin` | not_applicable | 8 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/php` | not_applicable | 7 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/powershell` | not_applicable | 8 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `nested` | not_applicable | 0 | Go 的各语言解析器直接处理嵌套作用域，没有独立 nested 模块 |
| `obligations/gaps` | unimplemented | 0 | 检测缺口分类未移植 |
| `obligations/py_file` | unimplemented | 0 | Go 以 regex 扫描同一文件；tree-sitter 文件级检测未移植 |
| `obligations/python` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/argparse` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/argv` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/ast` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/click` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/config` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/env` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/expand` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/hand` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/leak` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/libs` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/manifest` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/mounts` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/packages` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/routes` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/scope` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/tests` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/python/typer` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/bindings` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/cli` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/constants` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/env` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/imports` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/leak_tests` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/leaks` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/manual` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/mounts` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/packages` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/parsed` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/routes` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/strings` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/syntax` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts/tests` | unimplemented | 0 | Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植 |
| `obligations/ts_file` | unimplemented | 0 | Go 以 regex 扫描同一文件；tree-sitter 文件级检测未移植 |
| `path_params` | not_applicable | 0 | Go analyze 按源文件夹解析路径参数，没有独立 path_params 模块 |

## 按函数不适用（目标模型不需要）

| Rust | 说明 |
| --- | --- |
| `harness::build_android` | Android 目标专属 |
| `harness::diff_android` | Android 目标专属 |
| `harness::record_android` | Android 目标专属 |
| `lang/effects::blank` | Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录 |
| `lang/effects::called_param` | Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录 |
| `lang/effects::function_reason` | Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录 |
| `lang/effects::has_value_return` | Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录 |
| `lang/effects::observed` | Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录 |
| `lang/effects::observes` | Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录 |
| `lang/effects::reason` | Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录 |
| `lang/effects::returns_nothing` | Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录 |
| `lang/effects::scan_risks` | Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录 |
| `lift::strip_unit` | Go 端口不生成 Rust 绑定依赖，没有需要剥离的步骤 |
| `profile::use_project_types` | 只对 C/C# 的 typedef/shape 有作用；当前支持语言中无操作 |
| `ts/exports::observed_effects` | Go 不静态分析 TS 的 effects 调用形态；effects 由 app record 的运行记录 |
| `wire::rust_read` | Go 驱动统一用 encoding/json，不需要 Rust 二进制 wire |
| `wire::rust_read_args` | Go 驱动统一用 encoding/json，不需要 Rust 二进制 wire |
| `wire::rust_write` | Go 驱动统一用 encoding/json，不需要 Rust 二进制 wire |
| `wire::schema_expr` | Go 驱动统一用 encoding/json，不需要 Rust 二进制 wire |

## 未映射模块 / 未被映射的 Go 包

未映射模块：无。

未被任何 Rust 模块映射的 Go 包：
- `internal/sandbox`
- `internal/schema`
- `internal/version`

---

对齐验收标准见 [ALIGNMENT_SPEC.md](ALIGNMENT_SPEC.md)，逐命令流程图见 [CLI_FLOWS.md](CLI_FLOWS.md)。
