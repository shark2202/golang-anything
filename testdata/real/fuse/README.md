# Fuse.js relevance

官方 JS/TS 案例：Fuse.js 的 `relevance`（Fuse.js 为 Apache-2.0，
https://github.com/krisk/Fuse commit `edf2fb6`）。适配器与 Rust 参考端口来自
rust-anything 的 `demo/real-world/fuse-rs`；这里使用其官方 `cases.jsonl`
（3,414 条）作为行为基线，不再重新录制。

- 单元：`src/rust/relevance.ts`（Fuse.js 适配器）
- 记录用例：`cases.jsonl`（官方；`error` 已转换为 `err: TypeError: ...`）
- Go 端口：`port.go` + `nfd.go`（NFD 表由 Python `unicodedata` 生成）
- 浮点：Go `math.Pow` 与 Rust `powf` 有 1 ULP 差异，官方用例以 `1e-15`
  相对容差复核。

`cases.jsonl` 来自 rust-anything 的官方记录。上游 Fuse.js **源码**（`src/`，commit
`edf2fb6`，Apache-2.0，见同目录 `LICENSE`）现在一并复制到本目录，只把相对 import
补上 `.ts` 扩展名（Node 的 ESM 解析器不补扩展名，目录 import 指向 `index.ts`），
没有改行为。这样 `gate --held-out` 能真正导入原程序：50 条新输入（seed 1）与端口一致。
