#!/usr/bin/env python3
"""生成 rust-anything 每个 CLI 的流程图/序列图，并标注 golang-anything 现状。"""
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[1]
C = []
def add(name, purpose, go, note, flow, seq):
    C.append(dict(name=name, purpose=purpose, go=go, note=note, flow=flow, seq=seq))

add("analyze", "扫描源仓库，给每个单元的函数、风险、就绪度和建议起点；--whole-app 再给入口、依赖、分批与决策。", "🟡", "核心已实现；遍历读取 .gitignore/.ignore/.git/info/exclude（与 ignore crate 的 parents(false) 一致；不读仓库根以上与全局 gitignore），混合语言按每种语言给出警告；JSON 顶层 schema/target/start_here 与 units[] 的 id/status/bridge/exports 等字段已对齐，并保留 Go 的 path/lang/lines/functions；--whole-app 把 `whole_app` 嵌进普通 analyze JSON，与 rust-anything 的 Report.whole_app 同形。",
    ["解析 root/--lang/--whole-app", "遍历源文件并识别语言", "逐单元提取导出、类型、风险", "计算 readiness/priority/start_here", "whole-app：入口、依赖、pieces、decisions", "渲染 Markdown 或 JSON；可选 --out"],
    [("U","C","analyze repo [--whole-app]"),("C","F","扫描源文件"),("F","C","文件列表"),("C","C","解析导出/风险/就绪度"),("C","F","可选读 manifest/依赖"),("C","R","输出 Markdown/JSON")])
add("bridge", "为一个单元生成 Rust/Go 桩、manifest 和后续移植入口；不可桥接的导出保留并说明原因。", "🟡", "基础桥接、--keep、--batch function:param（生成 Go 包内的并行 Run/Rank 批处理类）与 --units（一次多个单元）已实现；状态外泄分析（时钟/默认 locale/单例/static 字段，理由沿调用链传播）已实现；未标注 JS 先查兄弟 .d.ts、再用 JSDoc；manifest 增加 target=go；--kind c-shared（C ABI）与 --kind wasm（syscall/js 暴露 GoCall/GoFree，JS wrapper 不需要 ffi-napi）已实现；--as-json/--allocator 为目标模型 N/A。",
    ["定位 unit 与源根", "解析导出与类型", "过滤可桥接项；--keep 覆盖保留", "生成 port 桩/go.mod/manifest", "输出已移植与保留清单"],
    [("U","C","bridge repo unit"),("C","F","读源文件"),("C","C","解析/过滤导出"),("C","C","生成签名与 manifest"),("C","F","写端口目录"),("C","R","打印下一步")])
add("refresh", "源文件签名变化后，刷新已生成端口的签名/绑定，不重写用户实现。", "➖", "Go 端口无生成绑定层；用 bridge 重新生成或手改 manifest。",
    ["读 manifest 与端口", "重新解析源文件", "比较签名", "重写生成部分；保留实现", "报告变化"],
    [("U","C","refresh port"),("C","F","读 manifest/源码"),("C","C","比较旧/新签名"),("C","F","更新生成代码"),("C","R","报告变化")])
add("record", "为每个可桥接函数生成/读取输入，运行原程序两遍，保存返回或异常；不一致的值变通配。", "🟡", "已实现 count/inputs/float-tolerance/from-tests/pin-clock（Python 与 Node/JS/TS）、--allow-dropped、--sandbox；--from-tests 带 `-- <command>` 时执行测试（Python sitecustomize，TS/JS 源文件捕获块），不带命令时仅 Python 退回静态字面量解析；--ignore-key-order 写入 manifest；--module/--resolve-from/--node-arg 只用于 TS/JS，其他语言明确报错；--profile/--device 接受后明确报错（Go 无 Android/JNI 绑定）。",
    ["加载 manifest", "生成边界输入/陷阱/--inputs/--from-tests（执行命令或静态字面量）", "可选 --pin-clock 包装 Python/Node 驱动", "两遍运行原程序", "规范化差异；生成通配", "写 cases.jsonl + 指纹（含 pinClock）"],
    [("U","C","record port"),("C","F","读 manifest"),("C","C","生成用例/陷阱/测试调用"),("C","S","运行原程序 #1/#2"),("S","C","输出/异常"),("C","C","规范化与去噪"),("C","F","写 cases/recorded-from")])
add("build", "按 profile 构建端口；Android 还要生成 JNI 库并检查入口/对齐。", "🟡", "Go 等价 build 已加；--kind c-shared 产出共享库/头文件，--kind wasm 产出 .wasm 和 wasm_exec.cjs；--profile android、--abi/--api/--ndk/--jni-libs 接受后明确报错（Go 无 Android/JNI 绑定）。",
    ["读 manifest/参数", "选择 host 或 android profile", "构建端口/绑定", "Android：生成 jniLibs、检查入口与 16KB 对齐", "输出产物"],
    [("U","C","build port --profile"),("C","F","读 manifest"),("C","P","构建端口"),("P","C","产物/错误"),("C","R","报告产物")])
add("diff", "用端口回放录制用例，比较返回/异常/差异；支持 known-diffs、redact、JSON 和停滞提示。", "🟡", "核心回放、JSON path/聚类、redact 已实现；JSON 用 total/missing 并与 Rust 字段对齐，空 missing/mismatches 输出数组；--ignore-key-order 接受（Go map 本就按键比较）；--profile/--device/--jni-libs/--module/--node-arg 接受后明确报错。",
    ["校验 tolerance/manifest", "加载 cases", "构建并运行回放驱动", "逐条比较；分组/known-diffs/停滞", "输出报告；有失败退出 1"],
    [("U","C","diff port"),("C","F","读 cases/manifest"),("C","P","运行端口回放"),("P","C","比较结果"),("C","C","分组/known-diffs/停滞"),("C","R","报告/JSON")])
add("bench", "在原运行时和端口进程内分别计时，报告每函数 ns/call 与加速比。", "🟡", "已实现 --resolve-from/--node-arg（TS/JS；其他语言明确报错）；语言子集。",
    ["加载 cases", "原运行时进程内计时", "端口进程内计时", "计算 ns/call、speedup", "输出表/JSON"],
    [("U","C","bench port"),("C","F","读 cases"),("C","S","原实现计时"),("C","P","端口计时"),("C","R","输出对比")])
add("fuzz", "生成新种子输入，跑原程序得到期望，再用端口回放；--keep 把失败用例写回录制。", "🟡", "已实现核心与 --keep=all；沿用 recorded-from 的 pinClock（Python 与 Node/JS/TS）；写者由 recording.lock 互斥，--keep 的临时用例在中断后由下一次 record/fuzz/diff/gate 恢复；--resolve-from/--node-arg 只用于 TS/JS，其他语言明确报错。",
    ["读 manifest/cases", "生成 fresh 输入", "原程序运行", "端口回放比较", "--keep/--keep=all 追加用例", "输出轮次/种子"],
    [("U","C","fuzz port --seed"),("C","C","生成 fresh 输入"),("C","S","原程序运行"),("C","P","端口回放"),("C","C","比较"),("C","F","可选 keep"),("C","R","报告")])
add("profile", "运行真实 workload，采集 profiler，按热点函数排序并给移植建议。", "🟡", "Python cProfile/Node CPU profile/Java JFR 已实现；Python/Node 会把子进程等待归属到函数（childPct/MostlyWaits），Java 的 JFR 不暴露阻塞等待，明确标注不支持。",
    ["启动 workload", "按语言选择 profiler", "采集调用栈/耗时与子进程等待", "聚合热点并归属等待", "输出建议"],
    [("U","C","profile repo -- cmd"),("C","S","运行 workload"),("S","C","profiler 数据"),("C","C","聚合热点"),("C","R","热点/建议")])
add("go", "自动热路径闭环：profile 选函数 → bridge/record → agent 写端口 → diff/gate → 决定启用。", "🟡", "引导式 profile→bridge→record→gate 已实现；port.go 仍需用户/agent 编写。",
    ["profile 找热点", "选择可桥接函数", "bridge + record", "agent 实现 port", "build/diff/gate", "enable 或保留/报告"],
    [("U","C","go --agent -- workload"),("C","S","profile"),("C","C","选函数"),("C","F","bridge/record"),("C","A","请求 agent 移植"),("A","C","port"),("C","G","gate"),("C","R","启用建议")])
add("enable", "把原调用点/模块切到端口，保留 kill switch 和回退。", "✅", "Python/Java/Node c-shared 单元：Python 写模块标记块并重绑函数；Node/TS 写块并重绑顶层函数声明（ESM 动态 import / CJS require）；Java 在 public static 方法体写守卫并生成同包 JNA helper；调用点不改；GOLANG_ANYTHING_MODE=old 或 GOLANG_ANYTHING_UNIT_<NAME>=original 保留原实现；重复运行只替换块/守卫。",
    ["定位端口和源单元", "读 manifest 与已构建 wrapper/共享库", "在源文件写 enable 标记块/方法守卫", "保留 kill switch 与原实现", "报告切换状态"],
    [("U","C","enable port"),("C","F","读 manifest/wrapper"),("C","F","写标记块与 SHA-256 状态"),("C","R","切换完成")])
add("disable", "恢复原实现，字节级还原被替换的文件。", "✅", "删除 enable 标记块/方法守卫；用 enable 记录的 SHA-256 核对恢复后的文件，不一致非零退出；Java 同时删除 helper 和复制的共享库。",
    ["定位端口和源单元", "删除标记块/守卫", "核对恢复后 SHA-256", "报告字节一致"],
    [("U","C","disable port"),("C","F","读 manifest/标记块"),("C","F","恢复源文件"),("C","R","字节级确认")])
add("report", "汇总 bench/diff/gate/状态，生成 Markdown/SVG 报告卡。", "🟡", "Markdown+SVG 与 bench 卡片已实现；--min-ms/--resolve-from/--node-arg（TS/JS）。",
    ["读取端口结果", "聚合 bench/diff/gate", "渲染 Markdown/SVG", "写出报告"],
    [("U","C","report port"),("C","F","读结果"),("C","C","聚合"),("C","F","写报告卡"),("C","R","路径")])
add("clean", "清理端口构建缓存/临时目录；--dry-run 只列出。", "🟡", "Go clean 删除 .golang-anything；无 --force。",
    ["扫描缓存目录", "dry-run 列出或确认删除", "删除", "报告释放项"],
    [("U","C","clean --dry-run"),("C","F","扫描缓存"),("C","F","删除/列出"),("C","R","结果")])
add("shadow", "并行运行原程序和端口，代理请求/命令，原实现回答，端口结果只比较并记录差异。", "✅", "单元级 shadow：Python 模块、Node ESM/CJS 模块、Java 同包 <Class>Shadow.java + JNA 回桥；原实现回答、Go 比较，差异只记录形状（类型/长度/键/路径）；整应用 HTTP shadow 另见 app shadow。",
    ["读端口 manifest/源模块", "生成 shadow 模块", "导入时加载原实现与 Go", "原实现响应；Go 比较", "记录形状差异/统计"],
    [("U","C","shadow port"),("C","F","读 manifest/源码"),("C","S","加载原实现"),("C","P","加载 Go 端口"),("U","C","调用 shadow 模块"),("C","S","原实现响应"),("C","P","Go 比较"),("C","R","形状差异日志")])
add("gate", "完成定义：格式、lint/vet、构建、测试、行为、API、unsafe、panic、字面量、测试基线、录制完整性、体积。", "🟡", "Go 检查：fmt/vet/build/test/回放/API/spawns/runtime/unsafe/pure/panic/literals/tests/recording/known-diffs/error cases/held-out/coverage/size、dropped；c-shared 另有 abi，wasm 另有 wasm；--json 输出 passed/failed/behavior/comparison/notes/checks，失败退出 1；--accept-known-diffs/--accept-smaller-recording/--accept-dropped/--held-out-cases/--held-out-seed 已实现；--node-arg 明确报错。",
    ["读 manifest/端口", "运行 fmt/vet/build/test", "回放行为", "API/unsafe/panic/literals/tests/recording/size", "输出 PASS/FAIL；有失败退出 1"],
    [("U","C","gate port"),("C","F","读端口"),("C","C","运行 12 项检查"),("C","R","PASS/FAIL")])
add("package", "打包绑定库或 CLI 前端，安装并回放。", "✅", "c-shared 端口：把共享库/头文件放到显式 --target 项目根目录，把 Python ctypes / Java JNA / Node ffi-napi wrapper 放回原单元路径；--kind wasm 端口安装 .wasm、wasm_exec.cjs 和 JS wrapper；安装前验证 ABI/WASM 加载，安装后用 cases.jsonl 回放，缺库/坏 ABI/回放不一致非零退出。",
    ["读 manifest/wrapper/共享库", "验证宿主 ABI 加载", "复制库到头文件与宿主 wrapper", "用录制用例回放安装后的调用点", "报告文件/ABI/回放"],
    [("U","C","package port --target DIR"),("C","F","读 manifest/wrapper/lib"),("C","P","ABI 探针"),("C","F","安装库与 wrapper"),("C","S","安装后宿主回放"),("C","R","文件/回放结果")])
add("app", "整应用子命令分发。", "🟡", "record/replay/drift/front-door/shadow/wire/lift 已部分实现；effects/DB 已接入 CLI/HTTP。",
    ["解析 app 子命令", "加载 app-cases 配置", "分发到 record/replay/shadow/front-door/wire/lift/drift", "输出结果"],
    [("U","C","app <sub>"),("C","C","分发"),("C","F","读写 app-cases"),("C","R","结果")])
add("mcp", "通过 MCP stdio 暴露工具/提示，供宿主 agent 调用。", "🟡", "最小 stdio 工具服务（analyze/diff/gate/report/map/doctor）；prompts（port_unit/port_whole_app）已实现，取消/进度通知等完整协议未覆盖。",
    ["启动 stdio server", "读取 JSON-RPC", "路由 tools/prompts", "返回结果"],
    [("A","C","MCP initialize/tools"),("C","C","JSON-RPC 路由"),("C","A","响应")])
add("setup", "检测并注册宿主 agent 的 MCP/技能配置，支持 remove/backup。", "🟡", "项目本地 claude/cursor/codex MCP 配置已实现；--agent 可重复/逗号分隔，--no-backup 跳过 .golang-anything.bak；不修改全局配置。",
    ["检测宿主", "读取现有配置", "备份并写入", "验证", "报告"],
    [("U","C","setup --agent"),("C","A","检测"),("C","F","备份/写配置"),("C","R","结果")])
add("map", "扫描端口/manifest，列出映射、上游变化，支持 --write/--check/--crates。", "🟡", "已实现基础 map 与 --crates 额外目录。",
    ["扫描端口", "读 manifest/上游哈希", "比较变化", "写 PORT_MAP 或 check 退出"],
    [("U","C","map repo"),("C","F","扫描端口"),("C","C","比较"),("C","F","写/检查"),("C","R","结果")])
add("doctor", "检查工具链、运行时和 agent 是否可用。", "✅", "已实现。",
    ["检查 go/node/python/ruby/java 等", "检查 agent/MCP", "输出可用性"],
    [("U","C","doctor"),("C","C","探测工具链"),("C","R","报告")])
add("rules", "维护移植规则（RULES.md），供 go/MCP 提示使用。", "🟡", "--add/列出已实现；无删除/校验/agent 集成。",
    ["读规则", "add 新规则；去重/校验", "写回", "报告"],
    [("U","C","rules --add"),("C","F","读/写 RULES.md"),("C","R","结果")])
add("app record", "录制整应用 CLI/HTTP：文档示例、--inputs、陷阱，运行两遍，保存输出/状态/文件/effects。", "🟡", "CLI/HTTP + effects(http/smtp)、effect-env/response、db-reset/dump、float-tolerance/float-file、--sandbox 已实现；README.md/docs/**/*.md 示例扫描（--no-docs）与 Python/Node CLI --pin-clock 已实现；--from-tests 未实现。",
    ["解析命令或 HTTP 模式", "扫描文档示例/inputs/陷阱并去重", "启动/运行原程序两遍", "规范化、文件/副作用/DB 快照", "写 app-cases"],
    [("U","C","app record"),("C","F","读文档/inputs/配置"),("C","S","原程序 #1/#2"),("C","C","规范化/去噪"),("C","F","写 app-cases")])
add("app replay", "用构建回放 app-cases；比较 stdout/stderr/exit/文件、effects 或 HTTP 响应，输出报告。", "🟡", "CLI/HTTP 已实现；--port/effects/浮点容差已接入；回放沿用配置的 pinClock（Python/Node）。",
    ["读 app-cases", "启动构建", "逐用例运行/发请求", "比较输出/文件/effects/HTTP", "写报告；失败退出 1"],
    [("U","C","app replay"),("C","F","读 cases"),("C","P","启动/运行构建"),("C","C","比较"),("C","F","写报告"),("C","R","结果")])
add("app shadow", "整应用影子：客户端请求原程序，构建同时收到请求，差异只记录形状。", "🟡", "HTTP shadow；构建出站 HTTP/SMTP 走本地 sink，DB 命令被排除；原始程序保持 live。",
    ["启动原程序/构建", "监听代理", "请求发给两边", "客户端收原响应", "比较/记录/keep"],
    [("U","H","请求代理"),("H","S","原程序"),("H","P","构建"),("H","C","比较"),("C","R","差异日志")])
add("app front-door", "生成 Go 前门：CLI 原样转发/库包，HTTP 反向代理；未接线部分回退原程序。", "🟡", "CLI/HTTP 前门与 --library 库包已实现。",
    ["读录制命令", "生成 go/app main/frontdoor/wired 桩", "构建", "回放 app-cases", "报告回退率"],
    [("U","C","app front-door"),("C","F","读配置"),("C","F","写前门"),("C","P","构建"),("C","S","回退"),("C","R","回放")])
add("app wire", "把单元接线进前门：gate、生成 glue/路由/kill switch，构建并回放。", "🟡", "单元通过 //golang-anything:handle|route 暴露适配器时生成真实分发；无适配器入口保留 wired_impl.go 脚手架回退。",
    ["解析 unit/命令/路由", "可选 gate unit", "扫描单元 handler 契约", "生成 wired.go 分发；未适配入口写 glue 桩", "构建前门", "回放 app-cases"],
    [("U","C","app wire"),("C","G","gate unit"),("C","F","扫描 handler 契约"),("C","F","写 wired.go/wiring.json"),("C","P","构建"),("C","R","回放")])
add("app lift", "检查回退率 0 和单元 gate，移除回退/kill switch，变成纯端口并回放。", "🟡", "严格模式已实现；回退 0、无 scaffold 时在副本上真正 lift：删除 wired_impl.go、写纯 Go main、构建并回放，通过后写回并留 LIFTED 标记。",
    ["读前门/cases", "读 wiring.json 的适配器", "回放并统计 fallback", "检查单元 gate", "移除回退/开关（若支持）", "回放纯端口"],
    [("U","C","app lift"),("C","F","读 wiring.json"),("C","P","回放前门"),("C","C","统计 fallback/gate"),("C","F","纯化/报告"),("C","R","结果")])
add("app drift", "检查录制是否仍描述原程序、文档示例是否漏录、构建是否漂移；写 drift 报告。", "🟡", "CLI/HTTP 原始/构建漂移已实现；文档示例扫描未实现。",
    ["回放原程序", "扫描文档示例", "回放构建", "比较/写 drift 报告", "有变化退出 1"],
    [("U","C","app drift"),("C","S","回放原程序"),("C","F","扫描文档"),("C","P","回放构建"),("C","R","drift 报告")])
add("help/version", "clap 自动生成帮助和版本。", "✅", "已实现。",
    ["解析 help/version", "渲染用法/版本"],
    [("U","C","--help / --version"),("C","R","文本")])

add("log", "按时间顺序列出审计账本：enable/disable/app wire/app lift/gate 的每一次改动。", "✅", "读取 go/audit.jsonl；Entry 字段与 rust-anything 的 rust/audit.jsonl 相同（time/command/change/unit/crate/crate_dir/functions/files/forced/selection/skipped_gate/cases/gate/routes/units/version/commit/notes）；--json 带 schema。",
    ["读 go/audit.jsonl", "逐行解析；坏行计入 unreadable", "按追加顺序列出", "输出文本或 JSON"],
    [("U","C","log [repo]"),("C","F","读 audit.jsonl"),("C","C","解析条目"),("C","R","文本/JSON")])
add("selftest", "检查检查本身：工具链、schema、MCP prompts、内置 fixture 的 bridge/record/diff。", "🟡", "go/gofmt、schema 编译、MCP prompts、Python 与 TS/JS 两套内置 fixture（正确端口通过、错误端口被拒；TS held-out 抓住录制外输入与 legacy 标记）；42 行：caught 30 / known-gap 4 / passed 8；--lang/--only/--keep/--strict/--json；缺运行时记 skipped。",
    ["探测 go/gofmt", "编译 checked-in schema", "检查 MCP prompts", "内置 Python/TS fixture：bridge/record，正确端口通过、错误端口被拒", "汇总 rows/not_run"],
    [("U","C","selftest"),("C","C","工具链/schema/prompts"),("C","S","Python/TS fixture"),("C","R","rows/JSON")])
add("new", "在空目录里搭一个新应用：SPEC/cases 与可构建的 Go main。", "✅", "写出 go.mod/main.go、spec/SPEC.md、spec/RULES.md、spec/cases（hello 示例）与 .gitignore；spec check 可立即运行。",
    ["校验目录为空/可建", "写 Go 骨架与 spec 文件", "写 hello 用例", "报告文件清单"],
    [("U","C","new <dir>"),("C","F","写 go.mod/main.go/spec"),("C","R","文件清单")])
add("spec", "用户批准用例；check 判定应用是否完成。", "🟡", "spec approve 记录每条用例的哈希；spec check 构建并回放用例，要求全部批准且通过、无未决问题；fmt/vet/unsafe/placeholders 检查已实现，clippy 专属 lint 与 trend 未实现。",
    ["读 spec/cases", "approve：哈希并写 spec/approved.json", "check：构建、回放每条用例", "standing approved/changed/draft", "done = 全部批准且通过、无未决问题"],
    [("U","C","spec approve|check"),("C","F","读 cases/SPEC"),("C","P","构建并运行"),("C","C","比较/standing"),("C","R","done/next")])


def flow_md(entry):
    nodes = entry["flow"]
    lines = ["```mermaid", "flowchart TD"]
    for i, label in enumerate(nodes):
        lines.append(f'    n{i}["{label}"]')
    for i in range(len(nodes)-1):
        lines.append(f"    n{i} --> n{i+1}")
    lines.append("```")
    return "\n".join(lines)

def seq_md(entry):
    lines = ["```mermaid", "sequenceDiagram", "    participant U as 用户/宿主", "    participant C as CLI", "    participant F as 文件系统", "    participant S as 原程序", "    participant P as Go/Rust 端口", "    participant R as 报告/终端", "    participant A as Agent/宿主", "    participant H as HTTP 代理", "    participant G as Gate"]
    for a,b,m in entry["seq"]:
        lines.append(f"    {a}->>{b}: {m}")
    lines.append("```")
    return "\n".join(lines)

out = []
out.append("# rust-anything CLI 流程图与交互序列图\n")
out.append("本文件由 `golang-anything/scripts/cli_flows.py` 生成，作为 golang-anything 的对齐基线。生成器只读取 rust-anything 的 CLI 定义，所有输出写入 golang-anything；不修改 rust-anything。修改流程时改生成器，不要手改生成结果。\n")
out.append("状态：✅ 已对齐；🟡 部分；❌ 未实现；➖ 目标模型不适用。\n")
out.append("## 命令清单\n")
out.append("| 命令 | golang-anything | 说明 |")
out.append("| --- | --- | --- |")
for e in C:
    out.append(f"| `{e['name']}` | {e['go']} | {e['note']} |")
out.append("\n")
for i,e in enumerate(C,1):
    out.append(f"## {i}. `{e['name']}`\n")
    out.append(e["purpose"] + "\n")
    out.append(f"**golang-anything**：{e['go']} — {e['note']}\n")
    out.append("### 逻辑流程\n")
    out.append(flow_md(e)+"\n")
    out.append("### 交互序列\n")
    out.append(seq_md(e)+"\n")
out.append("\n---\n\n必须保持的不变量见 [INVARIANTS.md](INVARIANTS.md)；对齐验收标准见 [ALIGNMENT_SPEC.md](ALIGNMENT_SPEC.md)。\n")
text = "\n".join(out)
path = ROOT / "CLI_FLOWS.md"
if "--check" in sys.argv:
    if not path.exists() or path.read_text(encoding="utf-8") != text:
        print("CLI_FLOWS.md 与生成器不一致；运行 python3 scripts/cli_flows.py")
        raise SystemExit(1)
    print(f"CLI_FLOWS.md 已同步（{len(C)} commands）")
else:
    path.write_text(text, encoding="utf-8")
    print(f"wrote CLI_FLOWS.md ({len(C)} commands)")
