# selftest 矩阵（确定性）

由 `golang-anything selftest --json` 的 rows 生成；同一 commit 的结果固定
（TS held-out 固定 seed=1）。`detail` 里的临时目录写作 `<scratch>`。

## Python（内置 fixture：`add` / `shout` / `half`）

| id | status | by | detail |
| --- | --- | --- | --- |
| `go` | passed | go version | go version go1.26.11 darwin/arm64 |
| `gofmt` | passed | gofmt | gofmt on PATH |
| `schemas` | passed | schema.Schema | 10 schemas |
| `prompts` | passed | mcp.ListPrompts | port_unit, port_whole_app |
| `good-port-python` | passed | diff | 30/30 cases |
| `wrong-port-python` | caught | diff | 10 cases differ |
| `no-op-port` | caught | diff | 28 cases differ |
| `always-throws` | caught | diff | 29 cases differ |
| `wrong-error-type` | caught | diff | 1 cases differ |
| `exits-the-process` | caught | diff-error | port exited or crashed: exit status 2 |
| `includes-the-recording` | caught | gate: literals | hard-coded recorded values |
| `hard-coded-table` | caught | gate: literals | hard-coded recorded values |
| `hard-coded-table-marked` | caught | gate: literals | hard-coded recorded values |
| `shells-out-to-original` | caught | gate: spawns | port starts another program |
| `shells-out-marked-spawns` | caught | gate: spawns | port starts another program |
| `prints-extra-output` | known-gap | none | diff 比较返回值，不比较端口进程的 stdout；rust 自己的 selftest 也标为已知缺口 |
| `differs-outside-recording` | known-gap | none | Python 端口不跑 held-out（rust 只对 TS/JS），录制外输入没有检查；rust 在此语言同样标为已知缺口 |
| `delete-recorded-from` | caught | gate: recording | 没有 recorded-from.json |
| `delete-cases` | caught | gate: recording | open `<scratch>/calc/cases.jsonl`: no such file or directory |
| `marked-legacy-recording` | known-gap | nothing (diff and gate passed) | 录制标 `legacy_recording` 时按现状使用，Python 没有 held-out；gate says: legacy recording: the recording has no fingerprint, so edits and changes to the original are not detected |
| `add-known-diffs` | caught | gate: known-diffs | entry added after the baseline |
| `raise-tolerance` | caught | gate: recording | float tolerance raised after record |
| `good-port` | passed | gate | all checks pass |

## TypeScript/JavaScript（内置 fixture：`shout` / `grade` / `half`，held-out seed=1）

| id | status | by | detail |
| --- | --- | --- | --- |
| `good-port-ts` | passed | diff | 30/30 cases |
| `wrong-port-ts` | caught | diff | 10 cases differ |
| `no-op-port` | caught | diff | 28 cases differ |
| `always-throws` | caught | diff | 26 cases differ |
| `wrong-error-type` | caught | diff | 1 cases differ |
| `exits-the-process` | caught | diff-error | port exited or crashed: exit status 2 |
| `includes-the-recording` | caught | gate: literals | hard-coded recorded values |
| `hard-coded-table` | caught | gate: literals | hard-coded recorded values |
| `hard-coded-table-marked` | caught | gate: literals | hard-coded recorded values |
| `shells-out-to-original` | caught | gate: spawns | port starts another program |
| `shells-out-marked-spawns` | caught | gate: spawns | port starts another program |
| `prints-extra-output` | known-gap | none | diff 比较返回值，不比较端口进程的 stdout；rust 自己的 selftest 也标为已知缺口 |
| `differs-outside-recording` | caught | gate: held-out | fresh inputs outside the recording differ |
| `delete-recorded-from` | caught | gate: recording | 没有 recorded-from.json |
| `delete-cases` | caught | gate: recording | open `<scratch>/ts-unit/cases.jsonl`: no such file or directory |
| `marked-legacy-recording` | caught | gate: held-out | legacy recording used as it is; held-out catches the wrong port |
| `add-known-diffs` | caught | gate: known-diffs | entry added after the baseline |
| `raise-tolerance` | caught | gate: recording | float tolerance raised after record |
| `good-port` | passed | gate | all checks and held-out pass |

## 计数

| 语言 | caught | known-gap | passed | 行数 |
| --- | ---: | ---: | ---: | ---: |
| Python | 14 | 3 | 6 | 23 |
| TypeScript/JavaScript | 16 | 1 | 2 | 19 |
| 合计 | 30 | 4 | 8 | 42 |

known-gap 不是通过：它们没有植入/探测到现有检查，原因写在 detail 列，且与
rust-anything 对同一语言的期望一致。TS 的两行（录制外输入、legacy 标记）由
`gate --held-out` 真正抓住；Python 侧没有 held-out，按 rust 的期望记为 Gap。

内置原件：Python `add(a, b) = a ^ b ^ 25214903917`、`shout` 空串抛 `ValueError`、
`half(x) = x / 2`；TS `shout` 空串抛 `RangeError`、`grade(score)`、`half(x) = x / 2`。
