# Substitutability 验收判据

独立检查器：`scripts/verify_substitutability.py`  
默认：**FAIL**。任一项未实现或无法执行，整体 FAIL。

| ID | 判据 | 检查 |
| --- | --- | --- |
| SUB1 | 原调用点 API 不变 | fixture enable 前后 API diff |
| SUB2 | Go 端口可被宿主加载 | `bridge --kind c-shared` + 共享库加载 |
| SUB3 | 宿主调用 Go 与原实现行为一致 | cases 回放 |
| SUB4 | `enable` 切换到 Go | Python/Java/Node c-shared 与 Node/TS WASM：不改调用点运行 `enable`；`mode=new` + 坏库/坏 WASM 非零（证明走 Go），好库/好 WASM 输出与原实现一致；kill switch 回到原实现；重复 enable 幂等 |
| SUB5 | `disable` 字节级恢复 | Python/Java/Node c-shared 与 Node/TS WASM：比较 enable 前/disable 后的 SHA-256，并重跑原实现；Java 的 helper 与复制的共享库被删除；WASM 先确认 `.wasm`/`wasm_exec.cjs` |
| SUB6 | 单元 shadow：原实现回答 | Python/Java/Node c-shared 与 Node/TS WASM：真实 Go `calls>0`、`mismatches=0`；分歧 native 客户端仍收原实现、差异记录只含形状；kill switch 不比较 |
| SUB7 | package 安装后可回放 | Python/Java/Node：安装到显式 `--target`，宿主 ABI 探针、`cases.jsonl` 回放、调用点输出一致；缺库/坏 ABI 非零 |
| SUB8 | pure port gate | c-shared 的 `cabi/` 与 WASM 的 `wasm/` 允许回桥；`port.go` 仍无 cgo/unsafe；gate `pure` PASS；污染 `port.go` 后 `pure` FAIL |
| SUB9 | lift 仅 fallback=0 才 pure | 严格回放 |
| SUB10 | 错误/panic/空值映射不吞错 | 边界 fixture |
| SUB11 | 无空桩假 enable | 行为回放 |
| SUB12 | 无文档代替验收 | 检查器运行证据 |
| SUB16 | 类句柄：Python 原调用点不变 | `testdata/sub6/python`：`app.py` 不改，原实现与 ctypes wrapper 输出逐字节一致；枚举、字段 property、`dict[str,list[int]]`、`ValueError` 映射 |
| SUB17 | 句柄生命周期/线程 | 显式 `release` 后调用 `ReferenceError`；finalizer 回收后 `__ga_stats().handles` 归零；8 线程对同一句柄各 100 次 `deposit` 结果为 800（串行化） |
| SUB18 | Node/TS 类句柄（WASM 与 ffi-napi） | `testdata/sub6/ts`：同一 `app.mjs` 在 WASM 与 ffi-napi 下输出一致；字符串枚举、`Map<string,number[]>`、`dispose`、身份比较 |
| SUB19 | Java 类句柄（JNA） | `testdata/sub6/java`：`App.java` 不改，构造器/实例方法/枚举/`List<String>`/Cleaner 输出一致；`IllegalArgumentException` 可观察 |
| SUB20 | 不伪装不支持的行为 | manifest 的 `kept` 含继承/重载/静态/访问器/可变参数等原因；Python 复用原模块、Node 桩调用即抛错、Java 原样源文件 |

类句柄判据（S6）由 `TestSubstitutabilityS6*` 与检查器 `SUB16`–`SUB19`
记录；宿主运行时缺失时 FAIL，不用文档替代。检查器直接运行三个宿主的
未修改调用点，不依赖 Go 测试。

WASM（S5）沿用同一组判据，检查器用带 `-WASM` 后缀的独立条目记录证据：
`SUB1-WASM`（调用点不变）、`SUB2-WASM`（WASM 加载与 gate `wasm`）、
`SUB3-WASM`（录制回放）、`SUB4/5/6-WASM`（enable/disable/单元 shadow）、
`SUB7-WASM`（安装到宿主并回放）、`SUB8-WASM`（gate `pure` 与污染负例）。

S3 的宿主条目独立记录运行证据：`SUB4/SUB5/SUB6-JAVA`（JNA 与
`testdata/sub2/java`：App.java 不改、方法守卫、helper 与共享库复制/删除、
mode=new 坏库非零、shadow 客户端收原实现）与 `SUB4/SUB5/SUB6-NODE`
（ffi-napi 与 `testdata/sub2/ts`：app.mjs 不改、num.ts 开关块、SHA-256 恢复、
shadow `stats`/`onMismatch`）。宿主运行时缺失时这些条目 FAIL，不会因文档
或 `package` 的旧证据而置 PASS。

## 判定

- 只有全部 PASS 才能声明“与 rust-anything substitutability 严格一致”。
- S1（SUB1-SUB3）、S2（SUB1/2/3-JAVA 与 SUB1/2/3-NODE）、S3（SUB4-SUB6 与
  SUB4/5/6-JAVA、SUB4/5/6-NODE、SUB4/5/6-WASM）、S4（SUB7/SUB8）与
  S5（SUB1/2/3/4/5/6/7/8-WASM）当前 PASS；检查器 28/28。
- S5 证据不是文档：`testdata/sub5/ts` 用 `bridge --kind wasm` 生成
  `wasm/main.go`（`//go:build js && wasm`，`syscall/js` 注册 `GoCall`/`GoFree`）
  和保持原模块路径的 JS wrapper；`build --kind wasm` 产出 `.wasm` 与
  `wasm_exec.cjs`。检查器运行未修改的 `app.mjs`、WASM ABI 探针（未知函数/
  非法 JSON/参数不足/`GoFree`）和 158 条录制用例回放；`package` 把 `.wasm`、
  `wasm_exec.cjs` 与 wrapper 装进项目后再次回放，缺 WASM 和坏 WASM 都非零；
  `SUB8-WASM` 要求污染 `port.go` 后 gate `pure` 从 PASS 变为 FAIL。
- S3 证据不是文档：`testdata/sub2/java` 上 `enable` 在 `Numbers.java` 每个
  `public static` 方法体写守卫并在同包生成 JNA helper，`App.java` 不改；默认运行
  Go，`GOLANG_ANYTHING_UNIT_NUMBERS=original` 或 `MODE=old` 跑原方法体，
  `MODE=new` + 坏库非零；`disable` 恢复 `Numbers.java` 的 SHA-256 并删除 helper
  和复制的 `libnumbers.dylib`。`testdata/sub2/ts` 上 `enable` 在 `textkit/num.ts`
  写标记块并重绑顶层函数声明，`app.mjs` 不改；`disable` 恢复原字节。两宿主的
  shadow 都让客户端收到原实现，分歧 native 只记录类型/长度/键/差异路径。
- S4 证据不是文档：`package` 把库和 wrapper 装进 `testdata/sub1`、`testdata/sub2/java`
  与 `testdata/sub2/ts` 的副本，安装后用宿主 ABI 探针和 126/202/158 条录制用例回放；
  同一份副本上的原调用点 stdout 与安装前一致。缺库和坏 ABI 都返回非零。
  `SUB8` 读取 `testdata/sub1` 端口的 `port.go`/`cabi/cabi.go`，并复制端口把
  `import "C"` 写进 `port.go`，要求 gate `pure` 从 PASS 变为 FAIL。
- S2 证据不是文档：`testdata/sub2/java` 用 JNA 编译并回放 202 条用例，
  `testdata/sub2/ts` 用 ffi-napi 回放 158 条；两宿主各自运行原始调用点与 wrapper
  调用点的 stdout，并各自跑一次 ABI 探针（未知函数/非法 JSON/参数不足/释放）。
- 每修复一项，删除对应“未实现”分支并保留回归检查。
