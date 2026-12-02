# 回桥协议：回调、异步与生成器

本文是 `bridge --kind c-shared|wasm` 在**回调/闭包、async/Promise、生成器**上的
协议说明与验收边界。它扩展 [`SUBSTITUTABILITY.md`](SUBSTITUTABILITY.md) 的
S1–S5；纯 Go 端口不受影响。

## 1. 能力矩阵

| 能力 | Python (ctypes) | Node (ffi-napi) | Node (WASM) | Java (JNA) | 说明 |
| --- | --- | --- | --- | --- | --- |
| 同步回调 / 闭包 | 是 | 是 | 是 | 是（单抽象方法接口） | 调用点传入的宿主函数不复制、不序列化 |
| 回调异常传播 | 是 | 是 | 是 | 是 | 宿主异常成为端口 `error` |
| 回调重入 | 是 | 是 | 是 | 是 | 回调里可再次调用同一个端口 |
| async / Promise | `async def` + awaitable | `Promise` | `Promise` | `CompletableFuture` | Go 端口仍是同步函数 |
| 取消 | asyncio 任务取消 | `.cancel()` | `.cancel()` | `CompletableFuture.cancel(true)` | 协作式 |
| 超时 | `GOLANG_ANYTHING_TIMEOUT_MS` | 同左 | 同左 | 同左 | 到点调用 GoAsyncCancel |
| 生成器 | 迭代器（`for`/`next`） | `Generator` | `Generator` | `Iterator`/`Iterable`/`Stream` | 状态机在 Go |
| 异步生成器 | 否（保留） | 否（保留） | 否（保留） | 否（保留） | 明确 `kept`，不伪造 |

“保留”表示 analyze/bridge 继续把函数留在源语言，并写入 `kept` 原因；
`gate` 的 `api` 检查不会要求端口实现它。

## 2. 传输：挂起会话，而不是跨语言函数指针

c-shared 与 WASM 使用同一套 JSON wire 和同一段 Go 运行时：

```text
宿主 wrapper ──GoCall(fn, argsJSON)──────────────▶ Go 端口 goroutine
     ▲                                                   │
     │  ◀── {"call":{token,handle,args}} ────────────────┘ 端口调用宿主回调
     │
     └──GoResume(token, {"ok":...}|{"err":...})──▶ 同一 goroutine 继续
     ▲                                                   │
     └──── {"ok":...} / {"err":"Type: message"} ◀────────┘
```

- **没有 C/JS 函数指针**：宿主回调只在宿主自己的调用栈上执行；C ABI 只传
  JSON 字符串。
- 一次调用是一个 **session**：token 映射到 session，session 持有 `events`
  （Go → 宿主的请求）和 `resume`（宿主 → Go 的结果）。挂起期间 goroutine、
  回调闭包和待处理请求都在 registry 里，Go GC 不会回收。
- **重入**：回调里再次调用端口会产生新的 session/token；父子会话互不覆盖。
- **线程亲和**：Go 侧回调由端口 goroutine 发起；宿主侧执行回调的线程由宿主
  决定（同步调用是调用线程，Java async 是轮询线程）。协议不要求同线程。
- **异常**：宿主回调抛异常 → wrapper 返回 `{"err":"Type: message"}` →
  Go 回调用 `error` 返回；端口不处理时，错误继续作为调用的错误结果。panic
  在 Go 侧恢复为错误 JSON，绝不越过 ABI。

### 2.1 回调的 JSON 形式

宿主把可调用对象编码成句柄：

```json
{"$callback": "cb3"}
```

Go 端口收到的是 `func(...) (..., error)`（见 `model.Type.GoType`）。端口调用
该函数时：

```json
{"call": {"token": "cb7", "handle": "cb3", "args": [42]}}
```

宿主查表调用原函数，回复：

```json
{"ok": 84}
```

或

```json
{"err": "RangeError: callback failed"}
```

回调参数和结果仍使用既有标记：`$num`（NaN/±Infinity/-0）、`$bytes`、
`$repr`。回调签名的 Go 类型**总是**以 `error` 结尾，因此宿主异常的传播在
类型层面可见。

### 2.2 异步任务

```text
GoAsyncStart(fn,args) -> {"task":"task1"}
GoAsyncPoll(id, waitMs) -> {"pending":true}
                         | {"call":{...}}       (调用回调，随后 GoResume)
                         | {"ok":...} | {"err":...}
GoAsyncCancel(id)      -> {"ok":true}
```

- 端口函数在 goroutine 中运行；Go 侧仍是同步实现，宿主 wrapper 负责
  Promise / awaitable / CompletableFuture。
- `GOLANG_ANYTHING_TIMEOUT_MS` 控制整体超时；到点调用 `GoAsyncCancel`，
  宿主以超时错误结束。
- 取消是**协作式**的：尚未开始或正等待宿主回调的任务会立即结束；端口里
  已经在执行的纯计算无法被抢占（Go 没有安全抢占点）。文档和测试都按此
  声明，不声称强取消。
- Promise 取消：Node/WASM 返回的 Promise 额外带 `.cancel()`；Python 取消
  asyncio 任务；Java `CompletableFuture.cancel(true)`。

### 2.3 生成器状态机

```text
GoIterStart(fn,args) -> {"ok":{"$iter":"iter1"}}
GoIterNext(id)       -> {"ok":value} | {"done":true} | {"call":{...}}
GoIterClose(id)      -> {"ok":true}
```

- Go 端口生成器返回 `func() (T, bool, error)`：`bool=false` 表示流结束。
  闭包捕获状态机；回桥只保存句柄。宿主每次拉一项，不物化整个序列。
- 回调可以在生成器内部发生：`GoIterNext`/`GoIterStart` 同样返回 `call`
  段，`GoResume` 继续同一项。
- 宿主迭代器：Python `__iter__/__next__/close`，JS `next/return/throw/
  [Symbol.iterator]/close`，Java `Iterator`（`Iterable` 与 `Stream` 由
  wrapper 适配）。
- **限制**：生成器必须是有限的；录制/回放边界会物化序列，自动生成用例
  跳过生成器（`n` 可能极大），因此生成器用例必须通过 `--inputs` 给出有界
  参数。异步生成器不桥接。

### 2.4 diff 回放中的回调

diff 没有宿主可调用，因此 record 为每个回调记录轨迹：

```json
{"fn":"apply_twice","args":[3,{"$callback":"_double"}],"ok":12,
 "callbacks":{"_double":[{"args":[3],"ok":6},{"args":[6],"ok":12}]}}
```

Go 回放按 handle 依次取轨迹：

- 参数必须与录制逐项相等（数字按 int/float 语义比较）；
- 返回录制的结果或错误；
- 端口调用次数多于/少于录制都会判失败（少调用 = 轨迹未消费）。

这使回调行为进入 `gate behavior`，而不是只验证“函数能跑”。

## 3. 宿主 wrapper 细节

### Python (ctypes)

- 可调用参数在 `_enc` 里注册为句柄；`_run_callback` 解码参数、调用、编码
  结果/异常。
- `async def` wrapper 用 `_call_async` 轮询 `GoAsyncPoll`；取消时调用
  `GoAsyncCancel`。
- 生成器 wrapper 返回 `_GoIterator`，`__del__`/`close` 释放句柄。

### Node / WASM

- c-shared 用 ffi-napi 的 `Library` 声明全部 `Go*` 函数；WASM 用
  `syscall/js` 注册同名全局函数。
- `__gaDrive` 处理 `call` 段；`__gaCallAsync` 返回 Promise；生成器返回
  带 `next/return/throw/[Symbol.iterator]` 的对象。
- 回调必须是同步函数；返回 Promise 的回调会得到明确的
  `TypeError: async callbacks are not supported across the bridge`。

### Java (JNA)

- 参数类型保留原函数式接口（`Function`、`BiFunction`、`Consumer`、
  `Supplier`、`Predicate`、`UnaryOperator`、`BinaryOperator`、`Runnable`、
  `Callable`、`Comparator`），wrapper 用 `callbackRef` 显式编码。
- 回调调用用反射找到唯一抽象方法；lambda/Proxy 的 default 方法不会被误判。
- `CompletableFuture` 由守护线程轮询；`cancel` 转发 `GoAsyncCancel`。
- `Iterator` 包装成拉取式迭代器；`Iterable`/`Stream` 在方法返回处适配。
- 自定义函数式接口只要满足“单一抽象方法”、参数/返回类型可桥接即可；
  多抽象方法接口保留在 Java（`kept`），不伪造。

## 4. 明确不支持的组合

- 异步生成器（`async def ... yield` / `AsyncGenerator`）——保留。
- 无限生成器的录制/自动用例——需要 `--inputs` 且有界；不静默截断。
- 异步回调（宿主回调返回 Promise/CompletableFuture）——报错，不猜测同步值。
- 回调里的宿主对象若无法 JSON 化——按既有 `$repr`/`opaque` 语义处理，不假装
  可比较。
- Python 任意精度整数超出 Go `int64` 的部分——端口按 `int64` 语义；测试用
  边界输入显式覆盖，不声称任意精度。

## 5. 验收证据

| 测试 | 覆盖 |
| --- | --- |
| `TestBridgeFeaturesPython` | ctypes 回调/异常、`async def`、生成器、录制+diff+gate |
| `TestBridgeFeaturesNode` | ffi-napi 同上 |
| `TestBridgeFeaturesWasm` | Go WASM 同上（无原生插件） |
| `TestBridgeFeaturesJava` | JNA 函数式接口、CompletableFuture、Iterator、调用点与录制回放 |

fixture: `testdata/bridge/{python,ts,java}`；每个 fixture 的 `inputs.jsonl`
给出回调用例和有界生成器用例。
