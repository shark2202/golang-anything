# 官方案例选择（当前目标：TypeScript/JavaScript、Python、Java）

这些案例来自 rust-anything 的真实运行记录；这里选的是**最小、覆盖类型/错误/边界
最集中**的三个，作为 golang-anything 的回归基线。

| 源语言 | 案例 | 来源 | 规模 | 记录用例 | 结果 |
| --- | --- | --- | --- | ---: | --- |
| TypeScript/JavaScript | vercel/ms | https://github.com/vercel/ms commit `4ff48ce`，MIT | 245 行，4 个导出函数 | 240 | **240/240**，gate 通过 |
| TypeScript/JavaScript | Fuse.js `relevance` | https://github.com/krisk/Fuse commit `edf2fb6`，Apache-2.0（源码随 fixture） | 适配器 + 上游 `src/` + 3,414 条官方用例 | 3,414 | **3,414/3,414**，gate 通过（float 1e-15）；held-out 50 条（seed 1）通过 |
| Python | CPython 3.13 `Lib/colorsys.py` | CPython 3.13，PSF-2.0 | 167 行，6 个函数 | 246 | **246/246**，gate 通过 |
| Java | JDK 21 facade `original/Jdk.java` | rust-anything `demo/real-world/java-jdk-rs`（MIT OR Apache-2.0） | 56 行，11 个方法 | 392 | **392/392**，gate 通过 |

## 选择理由

- **vercel/ms**：真实 npm 库；覆盖字符串解析、数字格式化、可选参数、非法参数错误，
  以及 JS 数字到字符串的边界（`-0`、`NaN`、`1e308`）。`inputs.jsonl` 来自 rust-anything
  的官方记录，包含 149 条额外输入。
- **colorsys**：真实标准库代码；覆盖浮点运算、元组返回、除零、NaN/Inf、Python `%` 和
  一元负零；原函数无注解，golang-anything 从函数体推断数值参数。
- **Jdk.java**：真实 JDK 行为门面；覆盖整数基数转换、溢出、`floorMod`、位反转、
  UTF-8 URL 编码、Base64、Java `Double.toString` 和 `Locale.ROOT` 大写。
- **Fuse.js `relevance`**：官方 3,414 条用例；覆盖 Bitap 搜索、UTF-16、大小写、
  变音符号 NFD、field norm、浮点评分和非法 options。Go `math.Pow` 与 Rust `powf`
  有 1 ULP 差异，以 `1e-15` 相对容差复核。

未放入的官方案例：json-server、Prettier、ESLint（规模更大，留作下一阶段）。

## 复现

每个目录都有原始源码、`port.go`（Go 端口）、许可证说明和复现命令。测试：

```sh
go test ./internal/cli -run TestOfficial
```

没有 `node`、`python3` 或可运行 JDK 时，对应测试跳过。
