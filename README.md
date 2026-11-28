# golang-anything

把 Python 和 Java 翻译成 Go，并用录制行为证明端口仍然一致。

`golang-anything` 遵循与 [rust-anything](https://github.com/erkamyaman/rust-anything) 相同的原则：
原始程序始终是事实来源。`record` 在生成或指定的边界输入上运行原始程序，保存每次调用返回或
抛出的结果；`diff` 用 Go 端口回放每一条用例；`gate` 是完成定义。只要还有一条录制用例不
匹配，就不能声称移植完成。

Go 端口保留原始程序的函数、参数和错误形状，因此 `diff` 能逐函数比较，调用方可以无感切换。

## 状态

| 源语言 | 状态 | 最近一次运行 | 结果 |
| --- | --- | --- | --- |
| TypeScript/JavaScript | 已验证 | `testdata/ts/textkit/slug.ts`（Node 24.21，macOS arm64） | 86/86 条用例，gate 通过 |
| Python | 已验证 | `testdata/python/textkit/slug.py`（Python 3.9.6，macOS arm64） | 91/91 条用例，gate 通过 |
| Ruby | 已验证 | `testdata/ruby/textkit/slug.rb`（Ruby 2.6.10，macOS arm64） | 90/90 条用例，gate 通过 |
| Java | 已验证 | `testdata/java/.../TextKit.java`（OpenJDK 27，macOS arm64） | 105/105 条用例，gate 通过 |

**当前目标语言：TypeScript/JavaScript、Python、Java。** Ruby 作为额外适配器保留；
C、Kotlin、PHP、C#、PowerShell 不在当前目标，`--lang` 接受名字但会明确报“尚不支持”。

`analyze`、`bridge`、`record`、`diff`、`gate`、`map` 对当前目标语言都可用；`record` 和
`diff` 需要源语言运行时（`node`、`python3`，或可运行的 JDK）；`analyze` 和 `bridge`
是纯 Go，无需运行时。

当前目标的 CLI 已对齐：默认位置参数 `.`、`--out/-o`、`--name`、`--keep`、`--count`
（默认 200）、`--inputs`、`--float-tolerance`、`diff --redact/--json`、
`map --write/--check`、`doctor --json`，`analyze` 默认输出 Markdown、`--json` 输出机器
可读报告。`--ignore-key-order` 被接受但无操作（Go 的 map 本就按 key 比较）。

精确命令和结果见 [STATUS.md](STATUS.md)。与 rust-anything 的命令、参数、内部包和函数
对齐情况见 [ALIGNMENT.md](ALIGNMENT.md)。

## 构建

```sh
cd golang-anything
go build -o golang-anything .
```

只使用 Go 标准库，没有外部依赖需要下载。

## 快速开始

```sh
# 1. 看仓库里有什么、从哪里开始
./golang-anything analyze ../my-repo

# 2. 生成带 port.go 桩和 golang-anything.json 的 Go 模块
./golang-anything bridge ../my-repo src/textkit/slug.py --out ./go/slug

# 3. 在生成的边界用例上运行原始程序
./golang-anything record ./go/slug

# 4. 实现 ./go/slug/port.go，然后用 Go 端口回放每一条用例
./golang-anything diff ./go/slug

# 5. 计时与模糊测试（可选）
./golang-anything bench ./go/slug
./golang-anything fuzz ./go/slug --cases 200 --time 10 --keep

# 6. 一次跑完所有检查
./golang-anything gate ./go/slug
```

`analyze --json`、`diff`、`gate --json`、`map --json` 面向 agent 输出机器可读结果。

## 闭环

| 步骤 | 命令 | 作用 |
| --- | --- | --- |
| 计划 | `analyze <repo>` | 单元、导出函数、带 `file:line` 的风险、就绪度、优先级和建议起点。 |
| 桥接 | `bridge <repo> <unit>` | 写出 `go.mod`、带原始签名的 `port.go` 和 `golang-anything.json`；非空目录需 `--force`。 |
| 录制 | `record <port-dir>` | 按参数类型生成边界用例，在原始运行时里跑两遍，写 `cases.jsonl`；两次不一致的值变成通配符并列出。 |
| 移植 | （由 agent 完成） | 实现 `port.go`。 |
| 回放 | `diff <port-dir>` | 按调用方的方式调用 Go 端口，回放每一条用例，报告用例和第一个差异。 |
| 计时 | `bench <port-dir>` | 在原始运行时和 Go 端口进程内分别计时，报告每条函数的 ns/call 和加速比；需要先 `record`。 |
| 模糊测试 | `fuzz <port-dir>` | 用新种子生成输入，跑原始程序并用 Go 端口比较，找出录制遗漏；`--keep` 追加失败用例。 |
| 门禁 | `gate <port-dir>` | gofmt、vet、build、test、干净回放、原始 API、无 `unsafe`/cgo、原始程序返回错误处无 `panic`、无硬编码录制值、测试未减少、录制未被编辑、体积上限。 |

录制同时保存指纹：原始程序所在目录的文件和 `cases.jsonl` 都取哈希。原始程序变化后，`diff`
会警告，`gate` 会失败，直到重新 `record`，因此上游变化不会静默通过。

## 官方案例

当前目标语言各选了一个 rust-anything 官方真实案例作为回归基线：

| 语言 | 官方案例 | 来源 | 记录用例 | 结果 |
| --- | --- | --- | ---: | --- |
| TypeScript/JavaScript | vercel/ms | commit `4ff48ce`，MIT | 207 | 207/207，gate 通过 |
| TypeScript/JavaScript | Fuse.js `relevance` | commit `edf2fb6`，Apache-2.0 | 3,414 | 3,414/3,414，gate 通过（float 1e-15） |
| Python | CPython 3.13 `colorsys.py` | PSF-2.0 | 246 | 246/246，gate 通过 |
| Java | JDK 21 `Jdk.java` facade | rust-anything 官方案例 | 229 | 229/229，gate 通过 |

`bench` 已在 vercel/ms、colorsys、Jdk 和 Ruby fixture 上验证；叶子函数通常比原语言慢，
这与 rust-anything 对 Go/Java 的结论一致。官方 Fuse 用例未在本地重新录制，因此不参与
原实现计时。

源码、Go 端口、许可证说明和复现命令见 [testdata/real/README.md](testdata/real/README.md)。
测试：`go test ./internal/cli -run TestOfficial`。

## 跨到 Go 的类型

| Python | Java | 方言 | Go |
| --- | --- | --- | --- |
| `str` | `String`、`CharSequence` | `string` | `string` |
| `int` | `int`、`short`、`byte`、装箱类型 | `int` / `int32` | `int64` / `int32` |
| — | `long`、`Long` | `int64` | `int64` |
| `float` | `double`、`Double` | `float64` | `float64` |
| — | `float`、`Float` | `float32` | `float32` |
| `bool` | `boolean`、`Boolean` | `bool` | `bool` |
| `bytes`、`bytearray` | `byte[]` | `bytes` | `[]byte` |
| `list[T]`、`List[T]`、`Sequence[T]` | `T[]`、`List<T>`、`Collection<T>` | `[]T` | `[]T` |
| `dict[str, T]`、`Dict[...]` | `Map<String, T>` | `map[string]T` | `map[string]T` |
| `Optional[T]`、`T \| None` | `Optional<T>` | `opt[T]` | `*T` |
| `Any`、`object` | `Object` | `any` | `any` |
| 其他 | `Set`、`char`、自定义类型 | `opaque:T` | 保留在源语言 |

每个移植函数都返回尾部 `error`，因为两种源语言都可能抛异常。录制错误写成
`Type: message`；`diff` 比较类型（第一个冒号之前的文本），不比较消息，除非消息就是整个
字符串。请用 `fmt.Errorf("ValueError: %s", detail)` 返回：裸 `errors.New("...")` 会
把自己的文本当成类型，无法匹配。

Python 默认参数由录制器展开，因为 Go 没有默认参数：Go 签名包含全部参数，`record` 保存
实际调用。

## 保留在源语言

`bridge` 会列出每个保留函数及原因。目前包括：

- Python：`async def`、生成器（`yield`）、可变参数（`*args`、`**kwargs`）、仅关键字参数
  （裸 `*`）、属性、重载签名，以及桥接无法承载的类型注解。只支持模块级函数；类和实例方法
  保留。
- Java：实例方法、构造函数、嵌套类型、重载、可变参数，以及参数或返回值不在类型表中的
  public static 方法（自定义类、`Set`、`char`、方法级泛型）。只支持 public class 的
  public static 方法。

## 录制格式

`cases.jsonl` 是逐行 JSON，每行一次调用：

```json
{"fn":"slugify","args":["Hello, World!",42],"ok":"hello-world"}
{"fn":"truncate","args":["abc",-1],"err":"ValueError: limit must not be negative"}
```

JSON 无法表达 NaN、Infinity、-0 或 bytes，所以值使用标记，与 rust-anything 相同：
`{"$num":"NaN"}`、`{"$num":"Infinity"}`、`{"$num":"-Infinity"}`、`{"$num":"-0"}`、
`{"$bytes":"<base64>"}`。两次录制运行不一致的值是 `{"$any":true}`，匹配任意值；
`record` 会列出这些函数，让哈希顺序、时钟或并发差异可见，而不是被静默固定。桥接无法建模
的结果（Java `Set`、包含孤立代理项的字符串）写成 `{"$repr":"..."}`；`diff` 跳过这些
用例，而不是判失败。

## 已知边界

- **没人录制过的输入就是上限。** 生成器覆盖空字符串、非 ASCII、emoji、空白、整数边界、
  `NaN`/`±Inf`/`-0`、空和短列表/映射，以及默认值。真实生产输入会找到它遗漏的情况；
  请用 `--inputs`（待实现）或手写用例补充。
- **Python `int` 无界，Go 的 `int64` 有界。** 生成值保持在 `int64` 范围内。
- **Java `char` 是 UTF-16 码元，Go 的 `rune` 是码点。** Java 按码元遍历；按 rune 遍历的
  端口在非 BMP 文本上会不同。孤立代理项录制为 opaque 并跳过。
- **Go 的 `regexp` 是 RE2**：没有 lookaround 和反向引用，`\w`/`\b`/`\d` 以及非 ASCII
  大小写不敏感匹配与 Python、Java 不同。`analyze` 会标出正则。
- **映射和哈希顺序**：录制两遍；差异变成通配符。端口仍必须产出录制中的行，只有在录制
  允许时才可换序。
- **浮点**默认精确匹配；传 `--float-tolerance` 才允许误差；NaN、Infinity 和 -0 按值比较。
- **无法建模的值**（自定义类、集合、孤立代理项）录制为 `$repr`，`diff` 跳过。
- **尚未实现**：C、Kotlin、PHP、C#、PowerShell 适配器；`bench`、`shadow`、`enable`、
  `disable`、`package`、whole-app 前端、`--pin-clock`、`--from-tests`、`fuzz`、`profile`、
  `report`、`rules`、MCP；以及 rust-anything 的 16 个顶层命令和 7 个 `app` 子命令。
  完整差距见 [ALIGNMENT.md](ALIGNMENT.md)。
- **Python 导入**：`record` 把源根目录加入 `sys.path`，再按点分模块名导入（`src/` 布局
  会自动找到 `src/`）。导入布局特殊的仓库可能需要调整 `golang-anything.json` 里的
  `sourceRoot`。

## 目录结构

```
golang-anything/
  main.go
  internal/model/     方言类型、函数、manifest、命名转换
  internal/pyparse/   Python 发现（顶层 def、注解、默认值、风险）
  internal/javaparse/ Java 发现（public static 方法、类型、风险）
  internal/lang/      TypeScript/JavaScript、Ruby 适配器与注册表
  internal/cases/     边界用例生成、标记编解码、比较
  internal/drivers/   Python 和 Java 录制驱动（固定模板）
  internal/gotarget/  端口代码生成、record/diff 编排、gate
  internal/analyze/   单元、就绪度、优先级、端口清单
  internal/cli/       命令
  testdata/           Python 和 Java fixture
```

## 测试

```sh
go test ./...
```

测试覆盖类型映射、两种解析器、标记编解码、生成包、两条端到端闭环，以及 gate 的防作弊
（硬编码录制值、删除测试、编辑录制、`panic`、`unsafe`、弱化 API 签名）。没有可运行 JDK
时 Java 闭环跳过。

## 与 rust-anything 的对齐

完整矩阵见 [ALIGNMENT.md](ALIGNMENT.md)：CLI 命令/参数/输入输出，以及通过 AST 解析出的
内部包/函数逐项对照。功能契约、行为等价和交付清单见 [CONSISTENCY.md](CONSISTENCY.md)；
自包含的 HTML 版本见 [consistency.html](consistency.html)（状态徽章、证据编号跳转、搜索与过滤）。
核心闭环的语义已经对齐；CLI 表面和大量命令仍是部分实现。
