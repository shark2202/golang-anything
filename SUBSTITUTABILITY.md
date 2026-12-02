# 可替换性（Substitutability）目标

目标变更：golang-anything 不再只输出纯 Go 包，还要像 rust-anything 一样支持
**原调用方不变，底层实现替换为 Go**。

## 1. 必须满足的判据

| ID | 判据 | 证据 |
| --- | --- | --- |
| SUB1 | 原调用点 API 不变：Python/Java/JS 调用方代码不改 | fixture diff |
| SUB2 | Go 端口通过稳定 ABI 被宿主加载 | 共享库/进程/RPC |
| SUB3 | 宿主调用 Go 与直接调原实现行为一致 | record/diff/gate |
| SUB4 | `enable` 后走 Go，`disable` 后字节级恢复原实现 | 开关测试 |
| SUB5 | shadow：原实现回答，Go 实现比较 | shadow 测试 |
| SUB6 | package：可安装到宿主项目 | 安装回放 |
| SUB7 | 失败可见：加载/ABI/序列化/错误映射失败必须非零 | gate |
| SUB8 | 回桥层不污染纯 Go 端口：port 仍可单独 gate | 双 gate |

## 2. 回桥选型

优先 **C ABI shared library + JSON wire**：

```text
宿主 Python/Java/JS/Ruby/C
        ↓ FFI / JNA / ffi-napi / fiddle
libgolang_anything.so/.dylib/.dll
        ↓ cgo export
Go port（纯逻辑）
```

理由：

- 一个 ABI 覆盖 Python/Java/JS/Ruby/C；
- 不需要每种语言生成原生扩展；
- 可先做通用 JSON wire，再逐步优化标量/容器。

WASM 作为 JS 的第二后端；进程/RPC 作为 fallback。

### 2.1 WASM（S5，仅 JS/TS）

`bridge --kind wasm` 生成：

- `wasm/main.go`：`//go:build js && wasm`，用 `syscall/js` 在 `main` 注册
  `GoCall`/`GoFree` 后阻塞；`GoCall` 与 c-shared 共用同一套 JSON wire
  （`$num`/`$bytes`/`$repr`、错误串 `<异常类>: <消息>`）。
- `wrapper/wasm/<原单元路径>`：保留原导出函数名的 ESM/CJS 门面。它用
  `new WebAssembly.Module` + `new WebAssembly.Instance` 同步实例化，加载
  `wasm_exec.cjs`（构建时从构建所用 GOROOT 的 `lib/wasm` 或 `misc/wasm`
  复制并改名，避开宿主 `package.json` 的 ESM 推断），因此原调用点仍是同步 API。
- `wrapper/wasm/abi_probe.mjs`：未知函数、非法 JSON、参数不足、`GoFree` 循环。
- `build --kind wasm` 产出 `<包名>.wasm` 和 `wasm_exec.cjs`；`gate` 增加
  `wasm` 检查（Node 加载、错误映射、`GoFree`），`pure` 检查确认
  `port.go` 无 cgo/unsafe 且 `wasm/` 的 syscall/js 导出存在。
- `package` 把 `.wasm`、`wasm_exec.cjs` 放到目标项目根目录，把 JS wrapper
  放回原单元路径；安装前跑 WASM 探针，安装后用 `cases.jsonl` 回放。
- 不需要 `ffi-napi`/`ref-napi`；`enable`/`disable`/单元级 `shadow` 与 c-shared 一样
  覆盖 WASM 单元（Node/TS）：开关块动态导入 `wrapper/wasm/<原单元路径>`，kill
  switch、`mode=new` 抛错回退和 SHA-256 字节级恢复语义一致。
- `GoCall`/`GoFree` 是 WASM 实例的全局名，同一 Node 进程只应加载一个 WASM 端口；
  多端口需要分开进程。

### 2.2 不透明句柄协议（S6，类/实例方法/枚举/复杂容器）

c-shared 与 WASM 共用同一套句柄协议；宿主 wrapper 通过同一 `GoCall`
JSON wire 调用保留入口：

| 入口 | 参数 | 结果 |
| --- | --- | --- |
| `__ga_new` | `[class, ...ctorArgs]` | `{"$handle": id, "$class": name}` |
| `__ga_method` | `[handle, method, ...args]` | 方法结果（对象结果再变成句柄） |
| `__ga_get` | `[handle, field]` | 字段值 |
| `__ga_set` | `[handle, field, value]` | `null` |
| `__ga_retain` | `[handle]` | 引用计数 |
| `__ga_release` | `[handle]` | 引用计数；归零时删除注册表项 |
| `__ga_info` | `[handle]` | `{id, class, refs}` |
| `__ga_stats` | `[]` | `{handles, next}` |

规则（实现于 `cabi/handles.go` 生成的 Go 运行时与三个宿主 wrapper）：

- **创建/销毁**：构造成功即获得 1 个引用；`release` 减少引用，归零后句柄
  失效。释放后的调用返回 `ReferenceError: 句柄 N 已释放或不存在`，不是
  未定义行为，句柄 id 永不复用。
- **GC rooting**：注册表强引用 Go 对象，因此 Go GC 不会回收宿主仍持有的
  实例；宿主 finalizer（Python `__del__`/`close`、Node
  `FinalizationRegistry`/`dispose`、Java `Cleaner`/`close`）只是兜底，
  显式 release 才是确定性释放。`__ga_stats` 可用于验证没有泄漏。
- **线程亲和**：句柄是进程级、不绑定宿主线程；任意线程可调用。同一句柄
  上的方法在 Go 入口按句柄互斥串行化，不同句柄可并发。WASM 实例单线程，
  同一 Node 进程只加载一个 WASM 端口。
- **身份 vs 相等**：同一 Go 指针只生成一个 id；宿主按 id 缓存代理，因此
  `a is b` / `a === b` / Java 的 `fromHandle` 缓存保持原语言的身份语义。
  容器按原语言的值相等语义还原（Python list/dict、JS Array/Map、Java
  List/Map），容器里的对象元素仍是句柄而不是快照。
- **自定义枚举**：Go 端口用字符串底层命名类型；wire 上是
  `{"$enum":{"type","member","value"}}`。Python 还原为 `enum.Enum` 成员，
  Java 还原为枚举常量，Node/TS 字符串枚举还原为原运行时字符串值。
- **字段**：Python/Node 用 property/getter 保持 `obj.field` 调用点；Java
  的 public 字段无法拦截，带 public 实例字段的类留在 Java（manifest 的
  `kept` 给出原因），不生成会静默漂移的快照。
- **不完整支持**：继承、重载、静态方法、访问器、可变参数、异步/生成器
  成员会让整个类带 `kept` 原因；Python 退回复用原模块，Node/TS 导出
  一个调用即抛错的桩，Java 原样复制源文件。不会把不支持的行为伪装成
  已桥接。

## 3. 需要新增的模块

- `bridge --kind c-shared`
  - 生成 `cabi.go`：`//export GoCall`、JSON 入参/出参、错误码、内存释放
  - 生成 C 头文件
  - 生成宿主 wrapper：Python ctypes / Java JNA / Node ffi-napi / Ruby fiddle
  - S2 宿主 wrapper 保持原模块路径与签名：
    - Java：`wrapper/java/<包路径>/<类名>.java`，静态方法沿用原签名，JNA
      `Native.load` 加载共享库；`wrapper/java/GolangAnythingAbiProbe.java` 验证
      未知函数/非法 JSON/参数不足的错误映射与 `GoFree`。
    - Node：`wrapper/node/<原单元路径>`（按最近的 `package.json` 生成 ESM 或
      CJS），导出原函数名；`ffi-napi`（或 API 相同的 `@2060.io/ffi-napi`）+
      `ref-napi` 读取 `GoCall` 指针，`GoFree` 释放；`abi_probe.mjs`/`.cjs`
      提供同样的 ABI 探针。
    - JSON wire 复用同一套标记：`$num`（NaN/Infinity/-0）、`$bytes`、`$repr`；
      错误串按 `<异常类>: <消息>` 映射为宿主异常（Java 用
      `Class.forName("java.lang."+name)`，Node 用内建错误构造器）。
- `enable` / `disable`（S3，Python/Java/Node c-shared 单元）
  - Python：`enable <port>` 在单元源文件的 `if __name__ == "__main__"` 之前写入
    标记块，按相对路径加载 `wrapper/<模块>.py`，用 `globals().update` 重绑可桥接
    函数；调用点源码不动。
  - Node/TS/JS：标记块放在 shebang/`"use strict"` 之后，按相对路径加载
    `wrapper/node/<原单元路径>`，把顶层 `function` 声明重绑到 Go wrapper；ESM 用
    动态 `import`，CJS 用 `require`。只重绑顶层函数声明，`const` 箭头函数留在
    原实现并列入 `skipped`。
  - Java：在单元类的每个可桥接 `public static` 方法体开头写入守卫；打开时调用
    同包生成类 `GolangAnything<Class>`（JNA 回桥），加载失败且非 `mode=new`
    时落回原方法体。共享库复制到宿主项目根目录，`disable` 删除。
  - kill switch：`GOLANG_ANYTHING_MODE=old` 或
    `GOLANG_ANYTHING_UNIT_<NAME>=original`；加载失败时默认留在原实现（Java 只
    对 `LinkageError` 回退），`GOLANG_ANYTHING_MODE=new` 则把加载错误抛给调用方。
  - enable 把 enable 前源文件的 SHA-256 写进 `.golang-anything/enable.json`；
    `disable <port>` 删除块/守卫/helper/复制的共享库后核对恢复后的哈希，
    不一致非零退出。
  - 三种宿主都通过重写源文件完成原位切换，原调用点源码不动。
- `shadow`（单元级，S3）
  - `shadow <port> [--out FILE] [--force] [--json]` 生成 drop-in 模块：
    原实现回答，Go 只比较；差异记录形状（类型/长度/键/差异路径），不记录值。
  - Python 生成模块；Node 生成 ESM/CJS 模块（`stats`/`onMismatch`）；Java 生成
    与原类同包的 `<Class>Shadow.java` 和 JNA 回桥类，暴露 `calls`、`mismatches`、
    `records()`、`recordsText()`、`onMismatch(Consumer)`。
  - `GOLANG_ANYTHING_SHADOW_NATIVE` 可把 native 换成一个测试模块/类，用于验证
    分歧路径；默认加载端口 `wrapper/` 或生成的回桥类。
- `package`（S4）
  - `package <port> --target DIR [--dry-run] [--json]` 把 c-shared 端口安装到
    显式宿主项目：共享库和头文件放到项目根目录，Python ctypes / Java JNA /
    Node ffi-napi wrapper 放回原单元路径，调用点不改。
  - 安装前用宿主自己的加载器检查 ABI（未知函数、非法 JSON、参数不足、
    `GoFree`）；安装后用 `cases.jsonl` 回放，键顺序/空白不同不算差异。
  - 缺共享库、坏 ABI、缺录制用例或回放不一致都非零退出；`--dry-run`
    只列出文件。
- gate 扩展
  - `cgo` 只在 bridge crate 允许；port 仍禁止 unsafe/cgo
  - `pure` 检查：c-shared 的 `cabi/` 必须有 `import "C"` 与 `GoCall`/`GoFree`
    导出，而 `portFiles`（`port.go`）不能出现 cgo/unsafe/linkname
  - ABI 加载/错误映射/内存释放检查

## 4. 分阶段

| 阶段 | 内容 | 验收 |
| --- | --- | --- |
| S1 | C ABI + Python ctypes 回桥 | Python 调用方不改，行为一致 |
| S2 | Java JNA / Node ffi-napi | 已验证：`testdata/sub2/{java,ts}`；Java JNA 202 条用例逐行一致、Node ffi-napi 158 条一致；`TestSubstitutabilityS2JavaHost`/`TestSubstitutabilityS2NodeHost`、`scripts/verify_substitutability.py` SUB1/2/3-JAVA 与 SUB1/2/3-NODE PASS |
| S3 | enable/disable + shadow | 已验证：Python（`TestSubstitutabilityS3EnableDisable`/`S3UnitShadow`）、Java（`TestSubstitutabilityS3JavaEnableDisable`/`S3JavaUnitShadow`）、Node（`TestSubstitutabilityS3NodeEnableDisable`/`S3NodeUnitShadow`）；`scripts/verify_substitutability.py` 的 SUB4/SUB5/SUB6 与 SUB4/SUB5/SUB6-JAVA/NODE 均为运行证据（调用点不改、SHA-256 恢复、kill switch、shadow 原实现回答且差异只含形状） |
| S4 | package + 安装回放 | 已验证：`TestSubstitutabilityS4*`；`scripts/verify_substitutability.py` SUB7（Python/Java/Node 安装、调用点不改、缺库和坏 ABI 非零）与 SUB8（gate `pure`：`port.go` 无 cgo/unsafe，`cabi/` 允许 cgo；污染 `port.go` 后 `pure` FAIL）PASS |
| S5 | WASM 后端 | 已验证：`TestSubstitutabilityS5WasmHost`/`S5WasmGate`/`S5Package`/`S5WasmEnableDisable`/`S5WasmUnitShadow`；`scripts/verify_substitutability.py` 的 SUB1/2/3/4/5/6/7/8-WASM 全部 PASS（Go WASM + Node wrapper，158 条用例逐行一致，无 ffi-napi；enable/disable/shadow 与 c-shared 同样验收） |
| S6 | 回调/闭包、async/Promise、生成器 | 已验证：`TestBridgeFeaturesPython`/`Node`/`Wasm`/`Java`；fixture `testdata/bridge/{python,ts,java}`。回调以句柄挂起/恢复（无跨语言函数指针）、异常回到端口、可重入；async 走任务+轮询+取消/超时；生成器是 Go 侧状态机，宿主逐项拉取；diff 用录制的回调轨迹逐次重放并校验调用次数。协议见 [`BRIDGE_PROTOCOL.md`](BRIDGE_PROTOCOL.md) |
| S6 | 类/实例方法/枚举/复杂容器句柄协议 | 已验证：`TestSubstitutabilityS6PythonClasses`（ctypes：原 `app.py` 不改、枚举、字段 property、`dict[str,list[int]]`、错误映射、显式 release、finalizer、8 线程同句柄 800 次串行存款）、`S6NodeWasmClasses`（WASM：同一调用点、`Map<string,number[]>`、枚举、`dispose`/`__ga_stats`）、`S6NodeCSharedClasses`（ffi-napi）、`S6JavaClasses`（JNA：构造/实例方法/枚举/`List<String>`/Cleaner）；`scripts/verify_substitutability.py` 的 SUB16-SUB19 记录独立运行证据 |

## 5. 与当前纯 Go 模型的关系

- 纯 Go 包仍是默认产物。
- 回桥是 `--kind c-shared`（Python/Java/Node）或 `--kind wasm`（Node/TS）的可选产物。
- 不改变现有 `port.go` 的 gate；新增 bridge crate 的独立 gate。

## 6. 与 rust-anything 的严格对齐矩阵

这里的“严格一致”指**命令契约 + 行为语义 + 回退语义**，不是要求 FFI 技术相同。
Go 用 C ABI 作为 Rust 原生绑定的等价传输层。

| 能力 | rust-anything 契约 | golang-anything 必须一致的行为 |
| --- | --- | --- |
| `bridge --kind` | napi/pyo3/wasm/jni/c-abi/... | 必须支持 `c-shared`（Go 的等价回桥），并生成宿主 wrapper/header；JS/TS 还支持 `wasm`（syscall/js + JS wrapper） |
| `enable` | 原调用点切到端口，保留 kill switch | 原调用点 API 不变；enable 后走 Go；失败可回退（Python/Java/Node c-shared 单元；Node/TS WASM 单元同样支持） |
| `disable` | 字节级恢复 | 恢复后文件哈希必须等于 enable 前 |
| `shadow`（单元级） | 原实现回答，端口比较 | 原调用方收到原响应；Go 差异只记录形状 |
| `package` | 打包并安装到宿主 | 安装后可回放；未安装/加载失败非零 |
| `app shadow` | 整应用影子 | 客户端收原响应；构建差异不暴露值 |
| `app front-door` | 回退前门 | 未接线命令可见回退 |
| `app wire` | 单元接命令/路由 | 实际调用单元，不是永远 false 的桩 |
| `app lift` | 回退率 0 才 pure | 严格模式通过 + 回退 0 才报告 pure |
| gate | 端口/绑定独立验收 | port 仍禁止 cgo/unsafe；bridge crate 单独允许并检查 ABI |

## 7. 严格验收（不通过即未对齐）

| ID | 判据 |
| --- | --- |
| SUB9 | `enable` 前后原调用方源码/配置 diff 仅限 shim 必需项；API 不变 |
| SUB10 | `disable` 后原文件 SHA-256 与 enable 前一致 |
| SUB11 | shadow 中原调用方响应字节与直接调原实现一致 |
| SUB12 | package 安装后同一组 cases 回放一致；缺失库/ABI 错误非零 |
| SUB13 | 未接线命令/路由必须产生可见 fallback，不能静默走 Go |
| SUB14 | `lift` 只有在严格回放通过且 fallback 计数 0 时才输 pure |
| SUB15 | 宿主 wrapper 的错误/panic/空值映射可观察，不得吞错 |
| SUB16 | 类句柄：原 Python 类调用点不改，构造/方法/字段/枚举/容器结果与原实现一致；显式释放后句柄报错，finalizer 归零，同句柄并发调用串行化 |
| SUB17 | Node/TS 类句柄：WASM 与 ffi-napi 两条传输都保持原类 API、字符串枚举、`Map<string, T[]>` 容器和身份/`dispose` 语义 |
| SUB18 | Java 类句柄：JNA wrapper 保持构造器和实例方法签名、枚举常量、`List<T>` 容器与 Cleaner 释放；错误映射可观察 |
| SUB19 | 不伪装：不可桥接的成员/类带 `kept` 原因，宿主调用失败可见，不再报告“已移植” |

## 8. 不允许的“近似”

- 只生成空桩却报告 enable 成功
- disable 不恢复原文件
- shadow 让客户端收到 Go 响应
- package 只复制文件不验证加载
- lift 在仍有 fallback 时报告 pure
- 用“文档写了”代替运行验收

这些均为 FAIL。
