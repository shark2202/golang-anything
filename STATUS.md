# 状态

哪些功能可用，以及最近一次如何检查。更新于 2026-11-28。

**已验证**：在本仓库自带的 fixture 上端到端跑通（analyze、bridge、record、diff、gate），
机器如下。

## 移植单元

| 语言 | 状态 | 最近一次运行 | 结果 |
| --- | --- | --- | --- |
| TypeScript/JavaScript | 已验证 | `testdata/ts/textkit/slug.ts`，macOS arm64，Node 24.21.0，Go 1.26.11 | 86/86 条用例，gate 通过 |
| Python | 已验证 | `testdata/python/textkit/slug.py`，macOS arm64，Python 3.9.6，Go 1.26.11 | 91/91 条用例，gate 通过 |
| Ruby | 已验证 | `testdata/ruby/textkit/slug.rb`，macOS arm64，Ruby 2.6.10，Go 1.26.11 | 90/90 条用例，gate 通过 |
| Java | 已验证 | `testdata/java/demo/src/main/java/com/example/TextKit.java`，macOS arm64，Homebrew OpenJDK 27，Go 1.26.11 | 105/105 条用例，gate 通过 |

TypeScript 单元覆盖 Unicode 属性正则、默认参数、负 `maxLength` 的 `slice` 语义，以及
`RangeError`。Python 单元覆盖 Unicode 小写和 `isalnum`（重音、CJK、emoji 文本）、空白
切分、默认参数、负 `maxLength` 切片，以及 `ValueError`。Ruby 单元覆盖 YARD 类型、
`module_function`、负索引切片，以及 `ArgumentError`。Java 单元覆盖 UTF-16 字符串长度和
切片、`Character.isLetterOrDigit`、`Locale.ROOT` 小写、`List<String>` 结果、
`List<Integer>` 参数（泛型容器逐元素转换），以及 `IllegalArgumentException`。

## 官方案例（real-world）

| 语言 | 案例 | 来源 | 记录用例 | 结果 |
| --- | --- | --- | ---: | --- |
| TypeScript/JavaScript | vercel/ms | commit `4ff48ce`，MIT | 207 | 207/207，gate 通过 |
| TypeScript/JavaScript | Fuse.js `relevance` | commit `edf2fb6`，Apache-2.0 | 3,414 | 3,414/3,414，gate 通过（float 1e-15） |
| Python | CPython 3.13 `colorsys.py` | PSF-2.0 | 246 | 246/246，gate 通过 |
| Java | JDK 21 `Jdk.java` facade | rust-anything 官方案例 | 229 | 229/229，gate 通过 |

测试：`TestOfficialVercelMS`、`TestOfficialFuse`、`TestOfficialColorsys`、`TestOfficialJDK`；前三者同时运行 `bench --min-ms 10`。选择理由和复现命令见
[`testdata/real/README.md`](testdata/real/README.md)。

## 命令

| 命令 | 状态 | 说明 |
| --- | --- | --- |
| `analyze` | 已验证 | 四种 fixture；默认 Markdown；`--json`；`--out/-o`；默认 `.` |
| `bridge` | 已验证 | 四种 fixture；`-o`、`--name`、`--keep name[:reason]`、`--force`；生成的包能通过 `go build` |
| `record` | 已验证 | 四种 fixture；`--count 200`、`--inputs`、`--float-tolerance`、`--runs`、`--timeout`；展开 Python 默认参数；报告通配；保存源码和用例指纹 |
| `diff` | 已验证 | 四种 fixture；86/86、91/91、90/90 和 105/105；默认 `.`；`--redact`、`--json`；差异列表和汇总 |
| `bench` | 已验证 | vercel/ms、colorsys、Jdk、Ruby fixture；`--min-ms 200`、`--json`；叶子函数通常更慢 |
| `fuzz` | 已测试 | Python fixture；`--cases`、`--seed`、`--time`、`--keep`、`--json`；`TestFuzzKeep` 验证追加后 gate 失败 |
| `gate` | 已验证 | 四种 fixture；默认 `.`；十二项检查；防作弊由测试覆盖 |
| `map` | 已测试 | `analyze.Ports` 扫描已录制端口；`--write` 写 `PORT_MAP.md`；`--check` 录制过期退出 1 |
| `doctor` | 已测试 | 查找 `go`、`python3`、`java`、`javac`；`--json`；报告无法运行的桩 |

## gate 检查

| 检查 | 证明什么 |
| --- | --- |
| `fmt` | `gofmt -l` 没有输出 |
| `vet` | `go vet ./...` 通过 |
| `build` | `go build ./...` 通过 |
| `test` | `go test ./...` 通过 |
| `behavior` | 每一条录制用例都匹配 |
| `api` | 每个可桥接源函数都有 Go 函数，且参数/返回类型与原始签名一致 |
| `unsafe` | 没有 `unsafe`、`import "C"`、`//go:linkname` 或 `//go:noescape` |
| `panic` | 原始程序返回错误处没有 `panic`、`log.Fatal` 或 `os.Exit`，除非标记 `// INFALLIBLE: <原因>` |
| `literals` | 端口中硬编码的录制值少于三个；没有提到录制文件；`// recorded-literal: <原因>` 可放行一个 |
| `tests` | 测试或断言数量不少于上次通过时，忽略数量不多于上次 |
| `recording` | `cases.jsonl` 没有被编辑或删除，原始程序在录制后没有变化 |
| `size` | 端口行数不超过原始程序的 3 倍加 50 |

## 测试

`go test ./...` 覆盖：

- `internal/model`：方言、Python/Java 类型映射、Go 类型、命名。
- `internal/pyparse`：导出、`__all__`、注解、默认值、异步、生成器、可变参数、仅关键字
  参数、风险。
- `internal/javaparse`：public static 方法、数组、泛型、可变参数、`throws`、保留方法
  （实例方法、重载）、嵌套/私有方法、风险。
- `internal/cases`：标记、通配、浮点容差、容器、用例生成、去重。
- `internal/gotarget`：生成的包能构建；保留函数不写出；`--force`。
- `internal/cli`：端到端闭环（Python、Java、TS/JS、Ruby）；三个官方案例；桩失败；gate
  防作弊（三个硬编码录制字面量、`panic`、`unsafe`、删除测试、编辑录制、弱化 API 签名）。

没有 `node`、`ruby`、可运行的 JDK，或 JDK 不在 `PATH` 与 `/opt/homebrew/opt/openjdk/bin`
时，对应闭环跳过。C、Kotlin、PHP、C#、PowerShell 适配器尚未实现；`--lang` 接受名字但会
明确报“尚不支持”。

## 尚未覆盖

`bench`、`shadow`、`enable`、`disable`、`package`、whole-app 前端、C 源、`--pin-clock`、
`--from-tests`、`fuzz`、`profile`、`report`、`rules`、MCP。完整差距和逐包对照见
[ALIGNMENT.md](ALIGNMENT.md)，已知边界见 [README.md](README.md)。
