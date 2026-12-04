# 当前语言覆盖对齐

范围：**Python、Java、JavaScript/TypeScript、C#、Swift**。Ruby 作为额外适配器保留；C、Kotlin、PHP、PowerShell 不在当前目标。

## 状态

| 语言 | 发现/分析 | bridge | record | diff | gate | 官方/真实案例 |
| --- | --- | --- | --- | --- | --- | --- |
| Python | ✅ | ✅ | ✅ | ✅ | ✅ | CPython `colorsys` 246/246；WikiSkill 96/96、54/54 |
| Java | ✅ | ✅ | ✅ | ✅ | ✅ | JDK facade 392/392 |
| JS/TS | ✅ | ✅ | ✅ | ✅ | ✅ | vercel/ms 240/240；Fuse 3,414/3,414 |
| C# | ✅ | ✅（纯 Go） | ✅ | ✅ | ✅ | `testdata/csharp` 406/406 |

## 已验证行为

```text
TestTSLoop                  PASS
TestPythonLoop              PASS
TestJavaLoop                PASS
TestCSharpLoop              PASS
TestOfficialVercelMS        PASS
TestOfficialColorsys        PASS
TestOfficialJDK             PASS
TestOfficialFuse            PASS
```

## 当前边界

- Python：仅关键字参数、`Path`、资源上下文函数会被保留；不是全部自动桥接。
- Java：实例方法、重载、自定义枚举/类保留；需要 static facade 才能进入录制。
- JS/TS：`T[]` 与 `Array<T>` 均可桥接；异步/生成器/泛型/可变参数按规则保留。
  默认参数只展开自包含表达式（字面量、运算、数组/对象、确定性内置调用）；依赖原模块
  运行时的默认值需显式传参。WASM 后端的 enable/disable/单元 shadow 与 c-shared 一致。
- C#：只有 public 类的 public static 方法进入单元；实例方法、泛型、async、`ref`/`out`/`in`、
  `params`、委托、元组、`decimal`、`char` 和自定义 record/class 类型保留。支持纯 Go 和
  c-shared P/Invoke wrapper；`enable`/`disable`/`shadow`、`package`、held-out 不适用。
- Swift：只覆盖顶层函数和基础类型；默认参数、泛型、async/inout/闭包/Set/Character/
  Foundation/自定义类型保留。trap 与端口返回的 `trap: ...` 错误按类型匹配；没有 effects、
  bench/profile/coverage、c-shared 和 held-out。
- 四种语言都要求 original runtime 可用；缺失时对应测试跳过（C# 需要 .NET SDK）。
- 端口做 Unicode 大小写时用 `golang.org/x/text/cases`（`cases.Lower/Upper(language.Und)`）：
  Go 标准库的 `strings.ToLower/ToUpper` 不做 final sigma（`ΣΊΣΥΦΟΣ` -> `σίσυφος`）和
  `ß -> SS` 的上下文映射；本仓库的 fixture 端口因此固定依赖 x/text v0.22.0。
- 浮点移植要按原语言的结合顺序写（`2.0+rc-bc` 是 `(2.0+rc)-bc`）；`fuzz` 用新种子
  抓到了 colorsys 的 1 ULP 差异。
- 行为等价只覆盖录制域；不等于任意输入等价。
- `go` 是引导式；`profile` 为 Python/Node/Java（Java 用 JFR，且 JFR 不归属子进程等待）。

## 验收命令

```sh
cd /Users/mac/rust-anything/golang-anything
go test ./internal/cli -run 'TestTSLoop|TestPythonLoop|TestJavaLoop|TestCSharpLoop|TestOfficial' -count=1 -v
```

## 与 rust-anything 的对应

- 四种语言的核心闭环 `analyze → bridge → record → diff → gate` 已对齐。
- 目标模型差异（Go 纯包 vs Rust 原生回桥）仍保留。
- 完整参数/schema、effects、wire/lift、内部 AST 自动映射不在本文件宣称完成。

## 当前目标完成定义

本目标限定为“当前语言覆盖（Python、Java、JS/TS、C#）的核心移植闭环对齐”，验收项如下，全部通过：

1. 四种语言都能 `analyze → bridge → record → diff → gate`。
2. 四种语言 fixture 闭环通过：`TestPythonLoop`、`TestJavaLoop`、`TestTSLoop`、`TestCSharpLoop`。
3. 官方案例通过：vercel/ms、Fuse、colorsys、JDK。
4. 类型方言、保留原因、错误形状、录制/回放/gate 语义一致。
5. CLI 命令入口 parity：`missing=0`。
6. 流程图/序列图 35 个入口同步。

## 范围外（不计入本目标）

以下属于全工具全维度对齐，不是“当前语言覆盖”的验收项：

- SMTP/DB sink、effects 全量
- rust-anything 全部参数/JSON schema
- 内部模块 AST 自动映射
- C/Kotlin/PHP/PowerShell
- `go` 自动编写 port.go
