# 对齐基准（这个仓库在跟哪个 rust-anything 对齐）

对齐门禁的判据全部是**静态解析**：`scripts/cli_parity.py`、`scripts/ast_contract.py`、
`scripts/schema_parity.py` 都去读一份 rust-anything 源码检出（默认是 `golang-anything/`
的父目录，可用 `RUST_ANYTHING_ROOT` 指定）。所以"缺口是 0 还是有 4 个命令"取决于**对着
哪个版本**跑。基准必须写下来，否则同一个仓库会给出两个都"正确"的结论。

## 1. 基准

| 项 | 值 |
| --- | --- |
| 上游 | <https://github.com/erkamyaman/rust-anything> |
| 被对齐的版本 | **rust-anything 5.1.0**，commit `e38671a`（在 `origin/main` 上；取法见下） |
| 上一版基准 | rust-anything 5.0.1（`main`，commit `6617916`）——`golang-anything` 到此为止已经完全对齐 |
| 复现（5.1.0 基准） | `RUST_ANYTHING_ROOT=<5.1.0 检出> python3 scripts/cli_parity.py --json` |
| 复现（5.0.1 基准） | `RUST_ANYTHING_ROOT=<5.0.1 检出> python3 scripts/cli_parity.py --json` |

仓库里 `CLI_PARITY.md`、`AST_CONTRACT.md`、`SCHEMA_PARITY.md` 是用 **5.1.0 基准**生成的。

## 2. 两个基准下的数字（同一份 Go 代码）

| 检查 | 对 5.0.1（main，6617916） | 对 5.1.0（e38671a） |
| --- | --- | --- |
| `cli_parity.py --json` | 30 个入口，缺失命令 0、缺失参数 0、未登记扩展 0 | 34 个入口，缺失命令 0、缺失参数 0、默认值不一致 0、位置参数不一致 0 |
| `schema_parity.py --json` | 15 个契约，缺口 0 | 15 个契约，缺口 0 |
| `ast_contract.py --json` | 真实缺口 0 | 真实缺口 0，未映射模块 0 |
| 对 5.0.1 跑时的"Go 多出来的参数" | 0（本仓库已对齐 5.0.1） | — |

也就是说：**`golang-anything` 与 rust-anything 5.0.1 和 5.1.0 的静态契约（CLI/JSON/AST）都已是 0 缺口；
剩余差异是 app 语义、打包和真实项目证据规模。** 任何"缺口 0"的说法都必须带上是哪个基准。

## 3. 为什么 CI 里这条门禁现在跑不起来

`.github/workflows/test.yml` 只 checkout 了 `golang-anything` 自己，没有 rust-anything
参考检出。于是 `scripts/cli_parity.py`、`scripts/schema_parity.py`、
`scripts/alignment_check.py` 在 CI 里找不到 `<父目录>/src/main.rs`：

- 现在它们会打印"找不到 rust-anything 参考检出……见 ALIGNMENT_BASE.md"并以 2 退出，
  不再抛 Python 栈（`scripts/ast_contract.py` 一直是把这种情况当"跳过"、退出 0，
  所以它那条会静默通过——`scripts/alignment_check.py` 读的是文档里的数字）。
- 想让它真的能判，CI 必须先取参考检出，并且取到**和生成文档时同一个版本**。

CI 里需要的一步（`test` job，`actions/checkout` 之后）：

```yaml
      # 对齐门禁要一份 rust-anything 参考检出（放在父目录）；提交必须与 ALIGNMENT_BASE.md 一致。
      - name: Check out the rust-anything reference
        env:
          RUST_ANYTHING_SHA: "e38671affffbd46b5fa59170aa7c9a0f1ca6b9d0"
        run: |
          git init -q ../rust-anything
          git -C ../rust-anything remote add origin https://github.com/erkamyaman/rust-anything.git
          git -C ../rust-anything fetch --depth 1 origin "$RUST_ANYTHING_SHA"
          git -C ../rust-anything checkout -q FETCH_HEAD
```

按提交而不是按 tag：`v5.1.0` 这个 tag 指向 `b854acf`（Release 5.1.0），与本文件声明的
基准 `e38671a` 不是同一个提交，AST 函数数 597 vs 620，按 tag 跑 `ast_contract.py --check`
会红。`e38671a` 在 `origin/main` 上，按 SHA fetch 可行。参考检出可以是任意一份干净的
`e38671a` 副本（`git archive e38671a`、`git fetch --depth 1 origin <sha>` 或 CI 的 clone），
**不要**把某个本地 worktree 的路径当成基准本身。**不能两头都算通过。**

本机的父目录 `/Users/mac/rust-anything` 已快进到 `e38671a`（保留 `.gitignore` 与
`demo/fixtures/go-strkit-rs/bench/main.go` 两项本地改动；上游没改这两个文件），
所以默认直接跑 `python3 -m unittest discover -s scripts` 就是 46/46。若父目录不是
`e38671a`（例如仍是 5.0.1 的 `6617916`），映射表会报 `stale table entries`——那是
基准不匹配，不是代码失败；设置 `RUST_ANYTHING_ROOT=<干净的 e38671a 检出>` 后重跑。

## 4. 本文档的维护

换基准时同时做三件事，否则门禁会给出互相矛盾的结论：
1. 改本文件的"被对齐的版本"；
2. 用新基准重新生成 `CLI_PARITY.md`、`AST_CONTRACT.md`、`SCHEMA_PARITY.md`；
3. 改 CI 里的 `RUST_ANYTHING_SHA`。
