# JSON Schema Parity

由 `scripts/schema_parity.py` 解析 rust-anything 的 serde 结构与 `internal/schema/schemas/*.json`（以及尚未有 schema 的 Go struct）生成。只比较顶层字段；Go 扩展必须是登记过的。

| 契约 | rust 字段 | Go 字段 | 缺失 | 应为必选 | 应为可选 | 未登记扩展 |
| --- | ---: | ---: | --- | --- | --- | --- |
| `analyze` | 9 | 12 | — | — | — | — |
| `diff` | 17 | 17 | — | — | — | — |
| `gate` | 6 | 6 | — | — | — | — |
| `app-record` | 16 | 21 | — | — | — | — |
| `app-replay` | 8 | 14 | — | — | — | — |
| `app-drift` | 7 | 12 | — | — | — | — |
| `app-front-door` | 8 | 11 | — | — | — | — |
| `app-wire` | 10 | 16 | — | — | — | — |
| `app-lift` | 8 | 18 | — | — | — | — |
| `app-shadow` | 6 | 11 | — | — | — | — |

## 无 schema 的 Go struct

| 契约 | rust 字段 | Go 字段 | 缺失 | 应为必选 | 应为可选 | 未登记扩展 |
| --- | ---: | ---: | --- | --- | --- | --- |
| `bench` | 6 | 10 | — | — | — | — |
| `fuzz` | 10 | 12 | — | — | — | — |
| `doctor` | 1 | 1 | — | — | — | — |
| `setup` | 6 | 10 | — | — | — | — |
| `rules` | 4 | 5 | — | — | — | — |

**`analyze` 的 Go 扩展**：
- `target`：Go 扩展：目标语言
- `root`：Go 扩展：仓库根
- `file_units`：Go 扩展：逐文件兼容视图

**`diff` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `skipped`：Go 扩展：跳过计数
- `sourceChanged`：Go 扩展：原程序指纹变化
- `coverage`：Go 扩展：原程序行覆盖
- `output`：Go 扩展：文本输出

**`app-record` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `repo`：Go 扩展：仓库根（rust 用 dir）
- `name`：Go 扩展：应用名
- `config`：Go 扩展：录制配置路径
- `cases_file`：Go 扩展：用例文件路径

**`app-replay` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `repo`：Go 扩展：仓库根
- `command`：Go 扩展：回放命令（rust 用 build）
- `cases`：Go 扩展：用例数（rust 用 total）
- `failed`：Go 扩展：失败数
- `rows`：Go 扩展：逐用例结果

**`app-drift` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `original_changed`：Go 扩展：原程序是否变化
- `build_failed`：Go 扩展：构建是否失败
- `original`：Go 扩展：原程序的回放结果
- `build_result`：Go 扩展：Go 构建的回放结果（rust 的 build 是命令数组）

**`app-front-door` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `repo`：Go 扩展：仓库根（rust 用 dir）
- `main`：Go 扩展：生成的入口文件

**`app-wire` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `repo`：Go 扩展：仓库根（rust 用 crate_dir）
- `wired`：Go 扩展：生成的分发文件
- `handlers`：Go 扩展：单元适配器列表
- `scaffold`：Go 扩展：仍有 glue 回退（rust 用 glue_pending）
- `binary`：Go 扩展：构建出的二进制

**`app-lift` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `repo`：Go 扩展：仓库根
- `cases`：Go 扩展：用例数
- `passed`：Go 扩展：通过数
- `fallback`：Go 扩展：回退数
- `handlers`：Go 扩展：已接线路由/命令数
- `scaffold`：Go 扩展：仍有 glue 回退
- `strictPassed`：Go 扩展：严格回放是否通过
- `pure`：Go 扩展：是否纯 Go（rust 用 lifted）
- `report`：Go 扩展：报告路径

**`app-shadow` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `repo`：Go 扩展：仓库根
- `listen`：Go 扩展：代理监听端口
- `effects`：Go 扩展：构建侧副作用数
- `mismatch_file`：Go 扩展：--keep 的 inputs 文件（rust 用 inputs）

**`bench` 的 Go 扩展**：
- `origCalls`：Go 扩展：原程序调用次数
- `origTotalNs`：Go 扩展：原程序总耗时
- `goCalls`：Go 扩展：Go 端口调用次数
- `goTotalNs`：Go 扩展：Go 端口总耗时

**`fuzz` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `round_details`：Go 扩展：每轮 seed/计数

**`setup` 的 Go 扩展**：
- `schema`：Go 扩展：版本化 schema 前缀
- `repo`：Go 扩展：项目目录
- `results`：Go 扩展：逐 agent 结果
- `changed`：Go 扩展：是否有写入

**`rules` 的 Go 扩展**：
- `path`：Go 扩展：规则文件路径（rust 用 file）

## 目标不适用的字段

| 契约 | 字段 | 原因 |
| --- | --- | --- |
| `diff` | `untyped_errors` | Go 的录制只保存错误文本，类别由文本前缀推导（errType），没有“没有类别”的录制，恒为 0 |
| `diff` | `legacy_cases` | Go 的录制格式从不保存调用后状态，没有“旧录制”这一档，diff 一直按返回值比较 |
| `diff` | `not_rerun` | Go 目标没有 C 源语言，也没有“原程序崩溃、端口不跑”的用例 |
| `diff` | `batches` | Go 的 --batch 生成多个端口，没有绑定层的自定义 batch 索引检查 |

## 语义不同、暂不逐字段比较

| 契约 | 原因 |
| --- | --- |
| `profile` | Go 的 profile 输出是独立形状（hot 字段与 rust Hot 不同） |
| `report` | Go report 的 functions 是数量、markdown/svg 是内容；rust 是函数名/路径 |
| `map` | Go map 输出 analyze.Ports；rust 是 PORT_MAP 生成器，字段不同 |
| `package` | Go package 是宿主安装；rust 是 npm/PyPI/CLI 布局，字段语义不同 |

## 结论

缺口：0 个；契约：15 个。
