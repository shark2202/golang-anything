# Fuse.js relevance

官方 JS/TS 案例：Fuse.js 的 `relevance`（Fuse.js 为 Apache-2.0，
https://github.com/krisk/Fuse commit `edf2fb6`）。适配器与 Rust 参考端口来自
rust-anything 的 `demo/real-world/fuse-rs`；这里使用其官方 `cases.jsonl`
（3,414 条）作为行为基线，不再重新录制。

- 单元：`relevance.ts`（Fuse.js 适配器）
- 记录用例：`cases.jsonl`（官方；`error` 已转换为 `err: TypeError: ...`）
- Go 端口：`port.go` + `nfd.go`（NFD 表由 Python `unicodedata` 生成）
- 浮点：Go `math.Pow` 与 Rust `powf` 有 1 ULP 差异，官方用例以 `1e-15`
  相对容差复核。

`cases.jsonl` 来自 rust-anything 的官方记录；原始 Fuse.js 源码未复制到本仓库。
