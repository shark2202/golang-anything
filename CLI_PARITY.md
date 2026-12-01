# CLI 静态 Parity

由 `golang-anything/scripts/cli_parity.py` 解析 rust-anything 的 clap enum 和 golang-anything 的 CLI switch 生成。只读 rust-anything；所有输出写入 golang-anything。

## 顶层命令

| rust-anything | golang-anything |
| --- | --- |
| `analyze` | ✅ |
| `bridge` | ✅ |
| `refresh` | ➖ |
| `record` | ✅ |
| `build` | ✅ |
| `diff` | ✅ |
| `bench` | ✅ |
| `fuzz` | ✅ |
| `profile` | ✅ |
| `go` | ✅ |
| `enable` | ✅ |
| `disable` | ✅ |
| `report` | ✅ |
| `clean` | ✅ |
| `shadow` | ✅ |
| `gate` | ✅ |
| `package` | ✅ |
| `app` | ✅ |
| `mcp` | ✅ |
| `setup` | ✅ |
| `map` | ✅ |
| `doctor` | ✅ |
| `rules` | ✅ |

Go 额外/别名：`help`, `version`

## app 子命令

| rust-anything | golang-anything |
| --- | --- |
| `app record` | ✅ |
| `app replay` | ✅ |
| `app shadow` | ✅ |
| `app front-door` | ✅ |
| `app wire` | ✅ |
| `app lift` | ✅ |
| `app drift` | ✅ |

## 结论

缺失：0 个；目标模型不适用：1 个。

- 不适用：`refresh` — Go 无生成绑定层；重新 bridge 即可
