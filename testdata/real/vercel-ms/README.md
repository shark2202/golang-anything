# vercel/ms

官方 JS/TS 案例：`vercel/ms`，MIT，源码来自
https://github.com/vercel/ms 的 commit `4ff48ce`。

- 单元：`src/index.ts`
- 额外输入：`inputs.jsonl`（来自 rust-anything 的官方案例）
- Go 端口：`port.go`（由 golang-anything 生成签名后实现）

复现：

```sh
golang-anything bridge testdata/real/vercel-ms src/index.ts --out /tmp/ms
cp testdata/real/vercel-ms/port.go /tmp/ms/port.go
golang-anything record /tmp/ms --count 120 --inputs testdata/real/vercel-ms/inputs.jsonl
golang-anything diff /tmp/ms
golang-anything gate /tmp/ms
```
