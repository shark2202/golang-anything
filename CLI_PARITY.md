# CLI 契约 Parity

由 `scripts/cli_parity.py` 解析 rust-anything 的 clap 定义和 golang-anything 的 `flag.NewFlagSet` 注册生成。只读 rust-anything；所有输出写入 golang-anything。

状态：✅ 已对齐；🟡 有差距（见“参数差距”）；❌ 缺失；➖ 目标模型不适用。

## 顶层命令

| rust-anything | golang-anything | 缺失参数 |
| --- | --- | ---: |
| `analyze` | ✅ | 0 |
| `bridge` | ✅ | 0 |
| `refresh` | ➖ | — |
| `record` | ✅ | 0 |
| `build` | ✅ | 0 |
| `diff` | ✅ | 0 |
| `bench` | ✅ | 0 |
| `fuzz` | ✅ | 0 |
| `profile` | ✅ | 0 |
| `go` | ✅ | 0 |
| `enable` | ✅ | 0 |
| `disable` | ✅ | 0 |
| `report` | ✅ | 0 |
| `clean` | ✅ | 0 |
| `shadow` | ✅ | 0 |
| `gate` | ✅ | 0 |
| `selftest` | ✅ | 0 |
| `package` | ✅ | 0 |
| `app` | ✅ | 0 |
| `mcp` | ✅ | 0 |
| `setup` | ✅ | 0 |
| `map` | ✅ | 0 |
| `log` | ✅ | 0 |
| `doctor` | ✅ | 0 |
| `new` | ✅ | 0 |
| `spec` | ✅ | 0 |
| `rules` | ✅ | 0 |

## app 子命令

| rust-anything | golang-anything | 缺失参数 |
| --- | --- | ---: |
| `app record` | ✅ | 0 |
| `app replay` | ✅ | 0 |
| `app shadow` | ✅ | 0 |
| `app front-door` | ✅ | 0 |
| `app wire` | ✅ | 0 |
| `app lift` | ✅ | 0 |
| `app drift` | ✅ | 0 |

## 参数差距

### `app front-door`

| 项 | 差距 |
| --- | --- |
| `--command` | 🟢 Go 已实现后续版本的 --command；对照 5.1.0 基线是扩展 |
| `--force` | 🟢 Go 扩展：覆盖已有 go/app/main.go |

### `app record`

| 项 | 差距 |
| --- | --- |
| `--allow-large-tolerance` | 🟢 Go 已实现后续版本的容差界；对照 5.1.0 基线是扩展 |
| `--no-docs` | 🟢 Go 扩展：不扫描 README/docs 示例 |
| `--no-pin-clock` | 🟢 Go 扩展：清除已保存的 --pin-clock |
| `--pin-clock` | 🟢 Go 扩展：固定 Python/Node CLI 的时钟与随机种子 |

### `bench`

| 项 | 差距 |
| --- | --- |
| `--dotnet` | 🟢 Go 扩展：C# 原程序的 dotnet 路径 |
| `--java` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--node` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--python` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--ruby` | 🟢 Go 扩展：覆盖宿主运行时路径 |

### `bridge`

| 项 | 差距 |
| --- | --- |
| `--allocator` | ➖ Go 目标不生成 Rust 绑定层，没有分配器选择 |
| `--as-json` | ➖ Go 目标没有泛型绑定层，类型参数留在原语言 |
| `--lang` | 🟢 Go 扩展：目标语言选择（Go 插件集不同） |
| `--package` | 🟢 Go 扩展：Go 包名（--name 的别名） |
| `--units` | 🟢 Go 扩展：一次 bridge 多个 unit（rust 用多次 bridge） |

### `build`

| 项 | 差距 |
| --- | --- |
| `--json` | 🟢 Go 扩展：机器可读输出 |
| `--kind` | 🟢 Go 扩展：c-shared/wasm 构建类型 |

### `clean`

| 项 | 差距 |
| --- | --- |
| 位置参数 | 🟢 Go 扩展：clean 可指定仓库目录（rust 只清理共享缓存） |

### `diff`

| 项 | 差距 |
| --- | --- |
| `--error-messages` | 🟢 Go 扩展：同时比较完整错误消息 |

### `fuzz`

| 项 | 差距 |
| --- | --- |
| `--generator` | 🟢 Go 已实现后续版本的 --generator；对照 5.1.0 基线是扩展 |
| `--java` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--javac` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--node` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--python` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--ruby` | 🟢 Go 扩展：覆盖宿主运行时路径 |

### `package`

| 项 | 差距 |
| --- | --- |
| `--bin` | ➖ Go 的 package 不产出 CLI npm 包 |
| `--fallback` | ➖ Go 的 package 不产出 npm 布局，无 fallback 入口 |
| `--name` | ➖ Go 的 package 是宿主安装，不产出注册表包名 |
| `--original` | ➖ Go 的 package 不产出 CLI npm 包 |
| `--out` | ➖ Go 的 package 用 --target 指定宿主目录 |
| `--version` | ➖ Go 的 package 不产出注册表版本 |
| `--ffi-node-modules` | 🟢 Go 扩展：ffi-napi/ref-napi 所在 node_modules |
| `--into` | 🟢 Go 扩展：--target 的别名 |
| `--java` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--javac` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--jna` | 🟢 Go 扩展：JNA jar 路径 |
| `--node` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--python` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--target` | 🟢 Go 扩展：package 的宿主安装目录（语义与 rust 的产包不同） |

### `profile`

| 项 | 差距 |
| --- | --- |
| `--timeout` | 🟢 Go 扩展：workload 超时秒数 |

### `record`

| 项 | 差距 |
| --- | --- |
| `--clang` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--dotnet` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--java` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--javac` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--kotlin` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--messages` | 🟢 Go 已实现后续版本的 --messages；对照 5.1.0 基线是扩展 |
| `--no-messages` | 🟢 Go 已实现后续版本的 --no-messages；对照 5.1.0 基线是扩展 |
| `--node` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--php` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--pwsh` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--python` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--ruby` | 🟢 Go 扩展：覆盖宿主运行时路径 |
| `--runs` | 🟢 Go 扩展：录制稳定性（两次运行去噪） |
| `--swiftc` | 🟢 Go 扩展：Swift 编译器路径（5.1.0 基线没有 Swift 录制参数） |
| `--timeout` | 🟢 Go 扩展：每次驱动运行的超时 |

### `report`

| 项 | 差距 |
| --- | --- |
| `--no-diff` | 🟢 Go 扩展：跳过 diff |

### `setup`

| 项 | 差距 |
| --- | --- |
| `--repo` | 🟢 Go 扩展：项目本地配置目录 |

### `shadow`

| 项 | 差距 |
| --- | --- |
| `--force` | 🟢 Go 扩展：覆盖已有输出文件 |
| `--json` | 🟢 Go 扩展：机器可读输出 |

## 结论

缺失命令：0 个；目标模型不适用（命令）：1 个；缺失参数：0 个；默认值不一致：0 个；位置参数数量不一致：0 个；未登记的 Go 扩展参数：0 个；已登记的差异参数：59 个。

- 不适用：`refresh` — Go 无生成绑定层；重新 bridge 即可
