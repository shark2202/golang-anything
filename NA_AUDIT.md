# N/A 审计（rust-anything 5.1.0）

本文件把 AST 契约里的 not_applicable（共 185 条）分成三类：目标模型不适用、语义不同（已有运行时证据）、应转为缺口。判据以 `scripts/ast_contract.py` 的映射与理由为准；本文件不是通过声明。

## 1. 模块级目标不适用（不做对应实现）

| 模块 | 条数 | 理由 |
| --- | ---: | --- |
| `android` | 7 | Android 目标专属 |
| `android_device` | 3 | Android 设备专属 |
| `batch_check` | 11 | Go 的 batch 类在 Go 包内生成并由 go test 编译，没有 Rust batch_check 的生成代码检查/清理 |
| `codegen_c` | 16 | Go 目标不生成 C 绑定 |
| `codegen_csharp` | 9 | Go 目标不生成 C# 绑定 |
| `codegen_ffi` | 3 | Go 目标不生成 FFI 绑定 |
| `codegen_go` | 11 | Go 目标自身就是 Go，不需要再生成 Go 绑定 |
| `codegen_java` | 6 | Go 目标不生成 Java 绑定 |
| `codegen_kotlin` | 0 | Go 目标不生成 Kotlin 绑定 |
| `codegen_php` | 6 | Go 目标不生成 PHP 绑定 |
| `codegen_powershell` | 4 | Go 目标不生成 PowerShell 绑定 |
| `codegen_py` | 4 | Go 目标不生成 Python 绑定 |
| `codegen_ruby` | 7 | Go 目标不生成 Ruby 绑定 |
| `codegen_swift` | 8 | Swift 源语言尚未实现（当前 Python/Java/TS 等） |
| `codegen_tswire` | 4 | Go 目标不生成 TS wire 绑定 |
| `harness_swift` | 5 | Swift 源语言尚未实现（当前 Python/Java/TS 等） |
| `lang/c` | 11 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/csharp` | 10 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/go` | 11 | Go 源语言插件对 Go 目标不适用 |
| `lang/kotlin` | 8 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/php` | 6 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/powershell` | 8 | 非当前支持语言（仅 Python/Java/JS-TS） |
| `lang/swift` | 8 | Swift 源语言尚未实现（当前 Python/Java/TS 等） |
| `nested` | 0 | Go 的各语言解析器直接处理嵌套作用域，没有独立 nested 模块 |
| `path_params` | 0 | Go analyze 按源文件夹解析路径参数，没有独立 path_params 模块 |

合计：166 条。这些是 Android/JNI、Rust 绑定 codegen、非当前源语言（C/Kotlin/PHP/C#/PowerShell/Go/Swift）等目标模型差异；Go 目标不需要对应实现。

## 2. 函数级 N/A：语义不同，已有运行时证据（不转缺口）

| 模块::函数 | 理由 |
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

合计：19 条。这些函数是 rust 的静态分析辅助（effects 调用形态、跨函数状态、RecordingLock、TS effects）；Go 用 app record 的运行时记录或串行 CLI 覆盖同一目的，没有同名静态分析。

## 3. 已转实现的能力缺口

| 模块::函数 | 实现 |
| --- | --- |
| `bridge::outside_state / outside_state_calls / state_through_calls / state_through_calls_with` | `internal/gotarget/state.go` 的 `OutsideState`/`OutsideStateCalls`/`StateThroughCalls`/`StateThroughCallsWith`：扫描同语言文件，把「读时钟/默认 locale/单例」的理由沿调用链传播，`bridge` 据此把函数留在源语言（`TestBridgeKeepsStateReadersAndCallers`）。Go 的类句柄承载类实例状态，所以 `uses the class` 不再阻塞。 |
| `fuzz::recover_interrupted / take / take_recovered` | `internal/gotarget` 的 `TakeRecordingLock`（flock / Windows 独占 CreateFile）与 `RecoverInterrupted`（被中断的 `--keep` 留下的临时用例在下次读录制前换回）。 |

`scripts/ast_contract.py` 把这些函数从 N/A 移到映射，目标真实存在
（`stale_aliases` 为空）。Java 的 static mutable field 读取检测也已补上
（`javaparse.staticFieldReason`，排除参数/局部变量与 final 字段）。

同轮按目标模型重新分类了三组“名义 N/A”：

- `enable`（10）：Go 有原位替换（`internal/switchunit` 的标记块/方法守卫 +
  kill switch），`enable`/`is_enabled`/`disable` 同名映射，`guard`/`guard_cases`/
  `enable_only` 语义映射到 `EnableWith`，其余 4 个按 Go 设计记为 adapted。
- `codegen_batch` / `codegen_batch_native`（6+7）：Go 在 `bridge --batch` 时由
  `BatchSource` 生成自己的批处理类，只是不生成 Rust 绑定层，记为 adapted。
- `bridge::add_batches`：没有事后追加，批处理类在 bridge 时生成，记为 adapted。

## 3b. 剩余应转缺口候选

无。原候选里的 bridge 状态分析 4 个函数与 fuzz 恢复 3 个函数均已实现。

## 4. 统计口径

- not_applicable 总数：185（`ast_contract.py --json` 的 summary）
- 模块级目标不适用：166
- 函数级语义不同：19
- 已转实现的 capability：bridge 状态分析 4 个、fuzz 恢复 3 个；另有 enable 10、
  batch codegen 13、bridge.add_batches 1 按目标模型改为 mapped/adapted

生成方式：读取 `scripts/ast_contract.py` 的 MAPPING/NOT_APPLICABLE_FUNCTIONS 与 `ast_contract.py --json` 的计数；没有手改 CST。
