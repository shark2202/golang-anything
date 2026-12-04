#!/usr/bin/env python3
"""生成 rust-anything → golang-anything 的 AST 契约表。

只读 rust-anything 的 src/**/*.rs，先做词法剥离（注释、字符串、字符字面量），
再解析公共模块/函数/类型；解析 golang-anything internal/**/*.go 的导出项。按模块
映射表做三类匹配并分类报告：

- ``name``：去掉分隔符后同名，且不是已知的“同名不同义”；
- ``semantic``：名称不同但显式登记了语义等价目标（目标必须真实存在，否则记为缺口）；
- ``gap``：既没有同名导出，也没有语义等价目标，是真实缺口。

同时区分 ``adapted``（目标设计不同但语义已覆盖）、``not_applicable``（目标不适用）、
``unimplemented``（应当实现但尚未实现，计入真实缺口）、``internal``（crate 内部辅助，
不是契约点）和 ``test``（测试项，忽略）。字符串里的代码片段单独统计，不当作
源仓库的公共函数。

独立检出本仓库时（父目录没有 rust-anything/src）无法判定：--check 与 --json 都以 2 退出。
"""
from __future__ import annotations

import json
import os
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
RUST = Path(os.environ.get("RUST_ANYTHING_ROOT", ROOT.parent))
RUST_SRC = RUST / "src"
GO_SRC = ROOT / "internal"
OUT = ROOT / "AST_CONTRACT.md"

MAPPED = "mapped"
ADAPTED = "adapted"
NA = "not_applicable"
UNIMPLEMENTED = "unimplemented"

# Rust 模块 → (Go 包, 说明, 状态)。
# 状态为 MAPPED 时逐函数比较；ADAPTED 表示语义已由不同设计覆盖；NA 表示目标模型
# 不需要；UNIMPLEMENTED 是应实现但尚未实现，函数计入真实缺口。
MAPPING = {
    "lang/python": (["internal/pyparse", "internal/model"], "Python 导出/类型", MAPPED),
    "lang/java": (["internal/javaparse", "internal/model"], "Java 导出/类型", MAPPED),
    "lang/ts": (["internal/lang", "internal/model"], "TS/JS 导出", MAPPED),
    "lang/ruby": (["internal/lang", "internal/model"], "Ruby 导出", MAPPED),
    "audit": (["internal/audit"], "审计账本 go/audit.jsonl（字段与 rust audit::Entry 相同）", MAPPED),
    "state": (["internal/state"], "端口版本/戳记/保存读取", MAPPED),
    "selftest": (["internal/selftest"], "工具自检", MAPPED),
    "spec": (["internal/spec"], "new/spec 工作流", MAPPED),
    "batch_check": ([], "Go 的 batch 类在 Go 包内生成并由 go test 编译，没有 Rust batch_check 的生成代码检查/清理", NA),
    "nested": ([], "Go 的各语言解析器直接处理嵌套作用域，没有独立 nested 模块", NA),
    "path_params": ([], "Go analyze 按源文件夹解析路径参数，没有独立 path_params 模块", NA),
    "lang/swift": (["internal/swiftparse", "internal/model"], "Swift 顶层函数/类型映射（默认参数、泛型、async、inout、闭包和自定义类型保留）", ADAPTED),
    "codegen_swift": ([], "Swift 源语言尚未实现（当前 Python/Java/TS 等）", NA),
    "harness_swift": (["internal/cases", "internal/gotarget", "internal/drivers"], "Swift 录制驱动（每用例独立进程，trap 记 error）；bench/coverage 未实现", ADAPTED),
    "lang": (["internal/lang", "internal/model"], "语言枚举/类型方言", MAPPED),
    "lang/syntax": (["internal/tsparse"], "共享的纯 Go tree-sitter AST 适配层", ADAPTED),
    "ts": (["internal/lang"], "TS 读取/导出", MAPPED),
    "analyze": (["internal/analyze", "internal/wholeapp"], "单元/风险/起点/整应用", MAPPED),
    "whole_app": (["internal/wholeapp"], "入口/依赖/分批", MAPPED),
    "app_shadow": (["internal/app"], "整应用 shadow", MAPPED),
    "app": (["internal/app"], "整应用录制/回放/漂移/文档示例/固定时钟（Python/Node）", MAPPED),
    "effects": (["internal/app"], "HTTP/SMTP/DB effects", MAPPED),
    "http": (["internal/app"], "HTTP 录制/回放", MAPPED),
    "mime": (["internal/app"], "SMTP MIME 解析", MAPPED),
    "front_door_http": (["internal/app"], "HTTP 前门", MAPPED),
    "front_door": (["internal/app"], "CLI/库前门", MAPPED),
    "lift": (["internal/app"], "纯 Go 检查", MAPPED),
    "wire": (["internal/app"], "接线桩/二进制 wire", MAPPED),
    "drift": (["internal/app"], "漂移检查", MAPPED),
    "shadow": (["internal/app"], "影子代理", MAPPED),
    "bridge": (["internal/gotarget", "internal/model"], "桥接/签名/保留", MAPPED),
    "codegen": (["internal/gotarget"], "port.go 桩/驱动", MAPPED),
    # 绑定生成器为 Rust 端口生成其他语言的绑定；Go 目标直接生成 Go 代码，
    # 不走这些绑定层，所以整模块不适用。
    "codegen_batch": (["internal/gotarget"], "Go 在 bridge 时生成 Go 批处理类（BatchSource），不生成 Rust 绑定层", ADAPTED),
    "codegen_batch_native": (["internal/gotarget"], "Go 在 bridge 时生成 Go 批处理类（BatchSource），不生成 Rust 绑定层", ADAPTED),
    "codegen_c": ([], "Go 目标不生成 C 绑定", NA),
    "codegen_csharp": ([], "Go 目标不生成 C# 绑定", NA),
    "codegen_ffi": ([], "Go 目标不生成 FFI 绑定", NA),
    "codegen_go": ([], "Go 目标自身就是 Go，不需要再生成 Go 绑定", NA),
    "codegen_java": ([], "Go 目标不生成 Java 绑定", NA),
    "codegen_kotlin": ([], "Go 目标不生成 Kotlin 绑定", NA),
    "codegen_php": ([], "Go 目标不生成 PHP 绑定", NA),
    "codegen_powershell": ([], "Go 目标不生成 PowerShell 绑定", NA),
    "codegen_py": ([], "Go 目标不生成 Python 绑定", NA),
    "codegen_ruby": ([], "Go 目标不生成 Ruby 绑定", NA),
    "codegen_tswire": ([], "Go 目标不生成 TS wire 绑定", NA),
    "harness": (["internal/cases", "internal/gotarget", "internal/drivers"], "用例生成/录制/回放", MAPPED),
    "harness_c": (["internal/cases", "internal/gotarget", "internal/drivers"], "C 用例", MAPPED),
    "harness_csharp": (["internal/cases", "internal/gotarget", "internal/drivers"], "C# 用例", MAPPED),
    "harness_go": (["internal/cases", "internal/gotarget", "internal/drivers"], "Go 用例", MAPPED),
    "harness_java": (["internal/cases", "internal/gotarget", "internal/drivers"], "Java 用例", MAPPED),
    "harness_kotlin": (["internal/cases", "internal/gotarget", "internal/drivers"], "Kotlin 用例", MAPPED),
    "harness_php": (["internal/cases", "internal/gotarget", "internal/drivers"], "PHP 用例", MAPPED),
    "harness_powershell": (["internal/cases", "internal/gotarget", "internal/drivers"], "PowerShell 用例", MAPPED),
    "harness_py": (["internal/cases", "internal/gotarget", "internal/drivers"], "Python 用例", MAPPED),
    "harness_ruby": (["internal/cases", "internal/gotarget", "internal/drivers"], "Ruby 用例", MAPPED),
    "gate": (["internal/gotarget"], "12 项检查", MAPPED),
    "recording": (["internal/gotarget", "internal/model"], "源码/用例指纹", MAPPED),
    "mismatch": (["internal/cases"], "值比较/聚类/redact", MAPPED),
    "process": (["internal/proc"], "超时/捕获", MAPPED),
    "tolerance": (["internal/cases"], "浮点容差", MAPPED),
    "risks": (["internal/pyparse", "internal/javaparse", "internal/risks"], "风险表", MAPPED),
    "profile": (["internal/profile"], "Python/Node/Java profiler，子进程等待归属（Python/Node）", MAPPED),
    "fuzz": (["internal/gotarget", "internal/cases"], "新种子输入", MAPPED),
    "report": (["internal/gotarget"], "Markdown/SVG 报告", MAPPED),
    "card": (["internal/gotarget"], "报告卡片", MAPPED),
    "mcp_prompts": (["internal/mcp"], "MCP prompts", MAPPED),
    "mcp": (["internal/mcp"], "MCP stdio", MAPPED),
    "setup": (["internal/setup"], "项目本地 agent 配置", MAPPED),
    "port_map": (["internal/analyze"], "端口映射", MAPPED),
    "rules": (["internal/gotarget"], "RULES.md", MAPPED),
    "library": (["internal/app"], "库前门", MAPPED),
    "doctor": (["internal/cli"], "工具链检查", MAPPED),
    "go": (["internal/goflow"], "引导式热路径闭环", MAPPED),
    "lib": (["internal/cli"], "crate 根/入口", MAPPED),
    "from_tests": (["internal/pyparse", "internal/gotarget"], "执行测试命令捕获调用；无命令时静态解析字面量", MAPPED),
    "pin": (["internal/pin", "internal/gotarget"], "Python/Node 单元固定时钟/种子", MAPPED),
    "obligations": (["internal/obligations"], "义务账本/证据/standing/waive/attest/bind；surface 以 regex 读取 TS/JS 与 Python 的常见声明，其余语言从整应用录制枚举", ADAPTED),
    "obligations/evidence": (["internal/obligations"], "录制用例到义务的证据链接", ADAPTED),
    "obligations/standing": (["internal/obligations"], "standing、waive/attest 决策与 ADR", ADAPTED),
    "obligations/standing/fallbacks": (["internal/obligations"], "前门写逐条 fallback journal；`obligations fallbacks` 分类 refused/recorded/registry/outside/unreadable，可 --write/--inputs；lift 要求 standing", ADAPTED),
    "obligations/surface": (["internal/obligations"], "Family/Obligation/Completeness 模型", ADAPTED),
    "obligations/ts": ([], "Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植", UNIMPLEMENTED),
    "obligations/ts_file": ([], "Go 以 regex 扫描同一文件；tree-sitter 文件级检测未移植", UNIMPLEMENTED),
    "obligations/python": ([], "Go 以 regex 扫描 common forms（surface.go）；tree-sitter 检测器未移植", UNIMPLEMENTED),
    "obligations/py_file": ([], "Go 以 regex 扫描同一文件；tree-sitter 文件级检测未移植", UNIMPLEMENTED),
    "obligations/facts": ([], "surface 检测器的文件事实层未移植；Go 的 regex 扫描直接产出义务", ADAPTED),
    "obligations/closure": ([], "导入闭包与未知包检测未移植；Go 从整应用录制枚举", ADAPTED),
    "obligations/gaps": ([], "检测缺口分类未移植", UNIMPLEMENTED),
    "walk": (["internal/walk"], "`internal/walk` 读取 .gitignore/.ignore（对应 ignore crate 的 parents(false) 与仓库根检查）；file_url_path 等进程辅助不适用", ADAPTED),
    "cache": ([], "Go 使用自身构建缓存", ADAPTED),
    "crates": (["internal/crates"], "库 → Go module 对照表", MAPPED),
    "error_paths": (["internal/gotarget"], "错误路径/panic 检查", MAPPED),
    # 当前只支持 Python、Java 与 JS/TS 源语言；其余插件不在本轮范围内，按目标
    # 不适用处理，不当作真实缺口。
    "lang/c": ([], "非当前支持语言（仅 Python/Java/JS-TS）", NA),
    "lang/kotlin": ([], "非当前支持语言（仅 Python/Java/JS-TS）", NA),
    "lang/php": ([], "非当前支持语言（仅 Python/Java/JS-TS）", NA),
    "lang/csharp": (["internal/csparse", "internal/model"], "C# 导出/类型：csparse 与 rust 的 csharp.rs 同口径", ADAPTED),
    "lang/powershell": ([], "非当前支持语言（仅 Python/Java/JS-TS）", NA),
    "lang/go": ([], "Go 源语言插件对 Go 目标不适用", NA),
    "android": ([], "Android 目标专属", NA),
    "android_device": ([], "Android 设备专属", NA),
    "enable": (["internal/switchunit"], "原位切换：标记块/方法守卫 + kill switch", MAPPED),
    "disable": ([], "Go 无原位替换", NA),
    "package": (["internal/gotarget"], "c-shared 库 + 宿主 wrapper 安装到显式项目并回放", ADAPTED),
    "js_number": ([], "仅测试模块；Go 直接用 int64/float64", NA),
}

# module -> fn -> (Go 包, Go 符号, 说明)。目标可以是未导出符号：Go 包本身位于
# internal/ 下，未导出符号仍是包内契约的现实实现。生成时会校验目标真实存在。
SEMANTIC_ALIASES = {
    "analyze": {
        "analyze_lang": ("internal/analyze", "Analyze", "Go Analyze 按 lang 过滤"),
        "analyze_opts": ("internal/analyze", "Analyze", "选项由 CLI 传入 Analyze"),
    },
    "whole_app": {
        "whole_app": ("internal/wholeapp", "Analyze", "整应用计划嵌入 analyze.Report.whole_app"),
        "declared": ("internal/analyze", "DeclaredDependencies", "manifest 声明的运行时依赖"),
    },
    "app": {
        "cases_dir": ("internal/app", "CasesPath", "cases 目录"),
        "load": ("internal/app", "LoadConfig", "读取配置"),
        "shell_split": ("internal/app", "SplitCommand", "拆分命令行"),
        "redacted": ("internal/app", "Replay", "回放结果按形状重写"),
        "replay_redacted": ("internal/app", "Replay", "redact 回放"),
    },
    "bridge": {
        "parse": ("internal/gotarget", "ReadManifest", "读取 manifest，并把相对 root 解析成绝对路径"),
        "outside_state": ("internal/gotarget", "OutsideState", "扫描仓库里读时钟/默认 locale/单例的函数"),
        "outside_state_calls": ("internal/gotarget", "OutsideStateCalls", "取单元真正调用到的状态函数"),
        "state_through_calls": ("internal/gotarget", "StateThroughCalls", "状态理由沿单元内调用链传播"),
        "state_through_calls_with": ("internal/gotarget", "StateThroughCallsWith", "跨单元的状态理由传播"),
    },
    "enable": {
        "guard": ("internal/switchunit", "EnableWith", "写入标记块/方法守卫"),
        "guard_cases": ("internal/switchunit", "EnableWith", "只给选中的函数写守卫"),
        "enable_only": ("internal/switchunit", "EnableWith", "只启用点名的函数"),
    },
    "fuzz": {
        "recover_interrupted": ("internal/gotarget", "RecoverInterrupted", "读录制前恢复被中断的 fuzz"),
        "take": ("internal/gotarget", "TakeRecordingLock", "录制的独占文件锁"),
        "take_recovered": ("internal/gotarget", "TakeRecordingLock", "取锁后由 RecoverInterrupted 恢复"),
    },
    "bridge": {
        "parse": ("internal/gotarget", "ReadManifest", "读取 manifest，并把相对 root 解析成绝对路径"),
        "bridge": ("internal/gotarget", "WritePort", "生成端口桩与 manifest"),
        "class_reason": ("internal/model", "Bridgeable", "保留原因"),
        "from_ts": ("internal/model", "ParseTSType", "TS 类型注解 → 目标类型"),
        "js_only_reason": ("internal/model", "Bridgeable", "保留原因"),
        "lib_name": ("internal/model", "LibName", "端口库/包名"),
        "load": ("internal/gotarget", "ReadManifest", "读取 manifest"),
        "resolve_aliases": ("internal/lang", "expandAlias", "展开类型别名"),
        "save": ("internal/gotarget", "WriteManifest", "写入 manifest"),
        "ts_functions": ("internal/lang", "Parse", "按语言解析导出函数"),
    },
    "effects": {
        "from_args": ("internal/app", "ParseEffects", "解析 --effect 参数"),
        "from_args_with_responses": ("internal/app", "ParseEffects", "解析 effect 响应规则"),
        "merge": ("internal/app", "MergeEffects", "合并已保存与本次 effects"),
        "parse": ("internal/app", "ParseEffects", "解析 effects 配置"),
        "start": ("internal/app", "StartSinks", "启动 HTTP/SMTP sink"),
    },
    "front_door": {
        "load": ("internal/app", "loadWiring", "读取前门 wiring 配置"),
    },
    "front_door_http": {
        "parse": ("internal/app", "parseRoute", "解析 `METHOD /path` 路由"),
    },
    "http": {
        "free_port": ("internal/app", "freePort", "选择空闲端口"),
    },
    "gate": {
        "literals_check": ("internal/gotarget", "literalsCheck", "硬编码字面量检查"),
        "ported_check": ("internal/gotarget", "apiCheck", "端口函数/签名检查"),
        "rust_checks": ("internal/gotarget", "commandCheck", "gofmt/vet/build/test"),
        "save_tests_baseline": ("internal/gotarget", "testsCheck", "保存测试基线"),
        "tests_check": ("internal/gotarget", "testsCheck", "测试数量回退检查"),
    },
    "harness": {
        "diff_full": ("internal/gotarget", "Diff", "完整回放比较"),
        "diff_full_with_counts": ("internal/gotarget", "Diff", "完整回放比较（含计数）"),
        "generate_salted": ("internal/cases", "GenerateFresh", "按种子生成新输入"),
        "trap_args": ("internal/cases", "Generate", "语义陷阱语料"),
    },
    "lang": {
        "detect_optional": ("internal/lang", "Detect", "检测可选语言（Go 用 bool 返回）"),
        "holds_state": ("internal/gotarget", "holdsState", "状态理由是否沿调用链传播"),
        "is_singleton_call": ("internal/javaparse", "isSingletonCall", "单例访问器识别"),
        "discover": ("internal/lang", "Parse", "发现模块导出"),
        "exports": ("internal/lang", "Parse", "发现导出函数/类型"),
        "lookup": ("internal/model", "ParseType", "按语言查类型"),
        "name": ("internal/model", "String", "语言名称"),
        "resolve": ("internal/model", "ParseType", "解析类型方言"),
        "scan": ("internal/lang", "Parse", "扫描源文件"),
    },
    "lang/java": {
        "discover": ("internal/javaparse", "Parse", "Java 导出发现"),
        "exports": ("internal/javaparse", "Parse", "Java 导出函数"),
        "java_to_ts": ("internal/model", "ParseJavaType", "Java → TS 类型"),
        "java_to_ts_param": ("internal/model", "ParseJavaType", "Java → TS 参数类型"),
        "lookup": ("internal/model", "ParseJavaType", "Java 类型查找"),
        "package_name": ("internal/javaparse", "packageName", "Java 包名"),
        "resolve": ("internal/model", "ParseJavaType", "Java 类型解析"),
        "scan": ("internal/javaparse", "Parse", "扫描 Java 源"),
    },
    "lang/python": {
        "discover": ("internal/pyparse", "Parse", "Python 导出发现"),
        "exports": ("internal/pyparse", "Parse", "Python 导出函数"),
        "infer_numbers": ("internal/pyparse", "inferPythonParams", "未注解参数在算术/比较中当数字"),
        "lookup": ("internal/model", "ParsePyType", "Python 类型查找"),
        "resolve": ("internal/model", "ParsePyType", "Python 类型解析"),
        "scan": ("internal/pyparse", "Parse", "扫描 Python 源"),
        "to_ts_type": ("internal/model", "ParsePyType", "Python → TS 类型"),
    },
    "lang/ruby": {
        "discover": ("internal/lang", "parseRuby", "Ruby 导出发现"),
        "exports": ("internal/lang", "parseRuby", "Ruby 导出函数"),
        "lookup": ("internal/model", "ParseRubyType", "Ruby 类型查找"),
        "receiver": ("internal/lang", "parseRuby", "方法接收者"),
        "resolve": ("internal/model", "ParseRubyType", "Ruby 类型解析"),
        "scan": ("internal/lang", "parseRuby", "扫描 Ruby 源"),
        "signature": ("internal/lang", "parseRuby", "Ruby 签名"),
        "yard_to_ts": ("internal/model", "ParseRubyType", "YARD → TS 类型"),
    },
    "mcp": {
        "handle": ("internal/mcp", "ServeIO", "处理一条 MCP 消息"),
    },
    "mcp_prompts": {
        "get": ("internal/mcp", "GetPrompt", "MCP prompt 内容"),
        "list": ("internal/mcp", "ListPrompts", "MCP prompts 列表"),
    },
    "ts/deps": {
        "lookup": ("internal/crates", "Find", "npm 包 → Go module"),
        "package_name": ("internal/lang", "PackageSpec", "裸导入的包部分"),
    },
    "ts/discover": {
        "discover": ("internal/lang", "DiscoverWorkspace", "发现包与源文件"),
        "join": ("internal/lang", "JoinSource", "拼接包目录与路径"),
    },
    "ts/exports": {
        "declared_functions": ("internal/lang", "DeclaredFunctions", "全部函数声明"),
        "exported_classes": ("internal/lang", "ExportedClasses", "导出类及方法"),
        "exported_functions": ("internal/lang", "ExportedFunctions", "导出函数"),
        "local_types": ("internal/lang", "LocalTypes", "接口与类型别名"),
    },
    "ts/scan": {
        "platform_of": ("internal/lang", "PlatformOf", "导入说明符绑定的平台"),
        "scan": ("internal/lang", "ScanTS", "导入/平台/循环/代码行"),
    },
    "ts/shape": {
        "parse": ("internal/model", "ParseTSType", "类型文本 → 目标类型"),
        "resolve": ("internal/lang", "ResolveShape", "展开类型别名后解析"),
    },
    "ts/tsconfig": {
        "candidates": ("internal/lang", "Candidates", "路径别名的候选文件"),
        "nearest": ("internal/lang", "NearestTSConfig", "最近的 tsconfig 路径别名"),
    },
    "ts/jsdoc": {
        "apply_declarations": ("internal/lang", "ApplyDeclarations", "用声明补全类型"),
        "declaration_file": ("internal/lang", "DeclarationFile", "兄弟 .d.ts 声明文件"),
        "leading": ("internal/lang", "JSDocLeading", "读取前导 JSDoc"),
        "param": ("internal/lang", "Param", "按名查找 @param"),
        "parse": ("internal/lang", "ParseJSDoc", "解析 JSDoc 注释体"),
        "to_ts": ("internal/lang", "JSDocToTS", "JSDoc 类型 → TS 类型"),
    },
    "pin": {
        "apply": ("internal/pin", "ApplyEnv", "把固定值写入环境"),
        "load": ("internal/app", "resolvePin", "读取已保存的 pin"),
        "supported": ("internal/gotarget", "pinLangSupported", "语言是否支持固定"),
    },
    "port_map": {
        "changed": ("internal/analyze", "ChangedPorts", "源单元已变化的端口数"),
        "map": ("internal/analyze", "Ports", "扫描已录制端口"),
        "markdown": ("internal/cli", "renderMapMarkdown", "端口地图 Markdown"),
        "ported_units": ("internal/analyze", "Ports", "已移植单元"),
    },
    "report": {
        "markdown": ("internal/gotarget", "BuildReport", "生成 Markdown/SVG 报告"),
    },
    "recording": {
        "apply_known": ("internal/gotarget", "ApplyKnown", "按 known-diffs 接受差异"),
        "cases_tampered": ("internal/gotarget", "recordingCheck", "用例被编辑检查"),
        "coverage_line": ("internal/gotarget", "CoverageLine", "覆盖摘要行"),
        "fingerprint": ("internal/gotarget", "SourceHash", "源码指纹"),
        "known_diffs": ("internal/gotarget", "KnownDiffs", "读取 known-diffs.jsonl"),
        "last_diff": ("internal/gotarget", "LastDiff", "上次回放通过数"),
        "node_coverage": ("internal/gotarget", "NodeCoverage", "V8 行覆盖"),
        "save_fingerprint": ("internal/gotarget", "SaveFingerprint", "保存指纹与覆盖"),
        "saved_coverage": ("internal/gotarget", "SavedCoverage", "已保存的覆盖"),
        "stale": ("internal/gotarget", "Stale", "录制是否过期"),
        "track": ("internal/gotarget", "Track", "回放趋势"),
    },
    "rules": {
        "add": ("internal/gotarget", "UpdateRules", "追加规则"),
        "load": ("internal/gotarget", "UpdateRules", "读取并去重规则"),
    },
    "setup": {
        "setup": ("internal/setup", "Apply", "写项目本地 agent 配置"),
    },
    "tolerance": {
        "apply": ("internal/cases", "Equal", "按容差比较值"),
        "check": ("internal/cases", "Equal", "按容差比较值"),
        "line_close": ("internal/app", "lineMatches", "按容差比较行"),
        "values_close": ("internal/cases", "Equal", "按容差比较值"),
    },
    "doctor": {
        "run": ("internal/cli", "cmdDoctor", "工具链检查命令"),
    },
    "go": {
        "go": ("internal/goflow", "Run", "引导式 profile→bridge→record→gate"),
        "pick": ("internal/goflow", "choose", "选择最热函数"),
    },
    "card": {
        "fallback_rate": ("internal/gotarget", "FallbackRate", "原始程序回答的用例占比"),
        "machine": ("internal/gotarget", "Machine", "CPU/核数/系统"),
        "markdown": ("internal/gotarget", "BuildReport", "报告卡片 Markdown"),
        "report": ("internal/gotarget", "BuildReport", "报告卡片"),
        "svg": ("internal/gotarget", "reportSVG", "报告 SVG"),
    },
    "profile": {
        "profile": ("internal/profile", "Run", "运行 profiler"),
    },
    "codegen": {
        "parse_port": ("internal/gotarget", "apiCheck", "解析端口签名"),
        "port_rs": ("internal/gotarget", "portSource", "生成端口桩"),
    },
    "mismatch": {
        "annotate": ("internal/gotarget", "Annotate", "补上第一个差异的位置"),
        "group_mismatches": ("internal/gotarget", "GroupMismatches", "差异聚类"),
        "locate_in": ("internal/gotarget", "LocateIn", "JSON 值第一个差异路径"),
        "locate_value": ("internal/gotarget", "LocateValue", "单元结果第一个差异"),
        "redact_diff": ("internal/gotarget", "Diff", "差异按形状脱敏"),
        "redact_mismatch": ("internal/app", "compareCase", "单个用例差异脱敏"),
        "redact_replay": ("internal/app", "Replay", "回放结果脱敏"),
        "replay_groups": ("internal/app", "ReplayGroups", "整应用差异聚类"),
    },
    "error_paths": {
        "checks": ("internal/gotarget", "Checks", "error cases/panic 检查"),
        "panics": ("internal/gotarget", "Panics", "端口 panic 扫描"),
        "raises": ("internal/gotarget", "Raises", "原始程序故意失败处"),
        "recorded_errors": ("internal/gotarget", "RecordedErrors", "有失败用例的函数"),
    },
    "process": {
        "limit": ("internal/proc", "Run", "超时限制"),
        "output": ("internal/proc", "Run", "捕获输出"),
        "status": ("internal/proc", "Run", "运行并取退出码"),
        "status_with_input": ("internal/proc", "Run", "带输入运行"),
    },
}

# module -> fn -> 说明。crate 内部辅助：为跨模块复用而 pub，不是对外契约点。
INTERNAL_HELPERS = {
    "analyze": {"label": "报告标签格式化"},
    "app": {
        "at": "Problem 构造器；Go 在 compareCase 内联",
        "new": "Problem 构造器；Go 在 compareCase 内联",
    },
    "bridge": {
        "contains_json": "JSON 形状判断",
        "label": "端口标签",
        "refresh": "内部缓存刷新",
        "snake_case": "命名转换",
        "substitute_constraints": "泛型约束替换",
        "substitute_json": "JSON 占位替换",
        "types_in_scope": "类型作用域",
    },
    "doctor": {
        "entry_state": "doctor 条目状态文本",
        "grade": "doctor 条目评分",
        "ok": "doctor 条目状态",
        "parse_java_version": "版本字符串解析",
        "parse_version": "版本字符串解析",
        "php_has_ffi": "PHP FFI 探测",
        "skill_state": "skill 状态文本",
        "text": "doctor 输出格式化",
    },
    "front_door_http": {"key": "HTTP 键规范化"},
    "gate": {
        "test_counts": "测试/断言计数",
        "text": "gate 输出格式化",
    },
    "go": {
        "agent_command": "agent 命令文本",
        "crate_name": "crate 名推断",
        "task": "任务文本",
    },
    "harness": {
        "bench_rows": "bench 表格行",
        "per_function_counts": "按函数统计",
        "speed_phrase": "速度描述",
        "verdict": "回放结论文本",
    },
    "lang": {"registry": "语言注册表"},
    "mismatch": {
        "describe": "差异描述",
        "hash": "差异哈希",
        "label": "差异标签",
        "new": "差异对象构造",
        "shape": "值形状",
    },
    "process": {
        "seconds": "超时秒数格式化",
        "stderr_text": "stderr 文本",
        "stdout_text": "stdout 文本",
        "success": "退出码判定",
    },
    "profile": {"child_summary": "子进程摘要"},
    "risks": {
        "compiled_by": "风险来源",
        "regex_folds_differently": "正则折叠差异说明",
        "regex_needs_fancy": "正则特性判断",
        "severity": "风险等级",
        "title": "风险标题",
        "uses_regex": "风险是否涉及正则",
        "weight": "风险权重",
    },
    "rules": {
        "repo_of": "规则所属仓库",
        "section": "规则分节",
    },
    "setup": {
        "home": "配置目录",
        "name": "配置文件名",
        "text": "配置文本",
    },
}

# module -> fn -> 说明。名字归一化后相同但语义不同，不能算匹配。
NAME_EXCLUSIONS = {
    "pin": {"set": "Rust 写入 pin 文件；Go pin.Set 写环境变量，语义不同"},
}

# module -> fn -> 说明。按函数标记“目标设计不同”，不进入缺口。
ADAPTED_FUNCTIONS = {
    "error_paths": {
        "raise_sites": "Go 的 gate 以录制中的失败用例判定错误路径，没有从源码扫描 raise/throw 位置",
        "reads_raises": "Go 没有按语言的 raise 扫描表；错误路径证据来自录制",
    },
    "from_tests": {
        "capped_notice": "Go 的捕获按函数限 1000 条，但不写按字节截断的提示",
        "format_bytes": "Go 的捕获不使用字节阈值格式化",
        "new": "Go 的测试捕获直接写端口工作目录，没有 Rust 的临时 scope 跟踪器",
        "publish_test_inputs": "Go 的捕获直接写 inputs 文件，不做原子发布",
    },
    "lang": {
        "skips_dir": "Go 的 analyze 用一套全局跳过名单，C# 额外跳过 bin/obj；没有按语言拆分的 skips_dir",
    },
    "lift": {
        "is_obligation_blocker": "Go 的 lift 以 fallback 计数判定，不解析义务 blocker 文本",
        "refresh_cases_test": "Go 没有生成 Rust 的 tests/app_cases.rs，lift 不刷新它",
    },
    "obligations/closure": {
        "follow": "Go 的 surface 从整应用录制枚举，没有导入闭包分析",
        "owns": "Go 的 surface 从整应用录制枚举，没有包归属分析",
    },
    "obligations/facts": {
        "at": "Go 的 surface 从整应用录制枚举，没有文件事实层",
        "new": "Go 的 surface 从整应用录制枚举，没有文件事实层",
    },
    "obligations/standing/fallbacks": {
        "run": "Go 的前门只写 fallback 计数日志，lift 直接拒绝非零；没有逐条 fallback 账本",
    },
    "obligations/standing/fallbacks/classify": {
        "blocks": "Go 没有逐条 fallback 分类",
        "case_name": "Go 没有逐条 fallback 分类",
    },
    "obligations/standing/fallbacks/entry": {
        "digest": "Go 没有逐条 fallback 条目",
        "id": "Go 没有逐条 fallback 条目",
        "is_unreadable": "Go 没有逐条 fallback 条目",
        "kind_name": "Go 没有逐条 fallback 条目",
        "served": "Go 没有逐条 fallback 条目",
        "stored_line": "Go 没有逐条 fallback 条目",
        "summary": "Go 没有逐条 fallback 条目",
    },
    "profile": {
        "profile_for": "Go 的 profile.Run 同时接受 caller/root/command，不拆 profile_for",
    },
    "recording": {
        "entry_label": "Go 的 known-diffs 输出不构造这种标签",
        "listed": "Go 的 known-diffs 读取直接比较 fn/args/actual",
        "messages_line": "Go 的 gate 在 --error-messages 关闭时只比较类型，不打印这行提示",
        "python_coverage": "Go 的 coverage 只报告 Node V8 覆盖；Python 覆盖尚未实现",
    },
    "analyze": {
        "for_lang": "Go 目标是 Go 本身，没有 napi/PyO3/JNI 等绑定种类",
    },
    "bridge": {
        "match_export_names": "Go 解析导出列表时直接记录别名，不需要回填端口函数名",
        "param_type": "Go 在源解析阶段处理 rest/可选参数（Param.Variadic/HasDefault/Optional）",
        "rust": "Go 目标直接生成 Go 类型（Type.GoType），不生成 Rust 类型",
    },
    "harness": {
        "build": "Go 端口由 go build 构建，无原生包装库",
        "scenarios": "Go 的 TS 解析只移植函数，不把类当作可移植单元，因此不生成类场景",
        "scenarios_salted": "Go 的 TS 解析只移植函数，不把类当作可移植单元，因此不生成类场景",
    },
    "front_door": {
        "kill_switch": "Go 前门用 GOLANG_ANYTHING_NO_FALLBACK/回退日志控制，不生成每单元 kill switch",
    },
    "pin": {
        "set": "Go 用 pin.Config 与环境变量固定时钟/种子，不写 pinned.json 或 Rust helper",
    },
    "go": {
        "slower_advice": "Go 的 go 流程用 Next 文本给出下一步，不生成 Rust enable/batch 建议",
    },
    "harness_c": {
        "build": "Go 端口由 go build 构建，无原生包装库",
        "built_library": "Go 端口由 go build 构建，无原生包装库",
    },
    "harness_csharp": {
        "build": "Go 端口由 go build 构建，无原生包装库",
        "built_file": "Go 端口由 go build 构建，无原生包装库",
    },
    "harness_php": {
        "build": "Go 端口由 go build 构建，无原生包装库",
        "built_file": "Go 端口由 go build 构建，无原生包装库",
    },
    "harness_powershell": {
        "build": "Go 端口由 go build 构建，无原生包装库",
        "built_file": "Go 端口由 go build 构建，无原生包装库",
    },
    "harness_py": {
        "build": "Go 端口由 go build 构建，无原生包装库",
        "package": "Go 端口由 go build 构建，无 Python 包装包",
    },
    "harness_ruby": {
        "build": "Go 端口由 go build 构建，无原生包装库",
        "wrapper_path": "Go 端口由 go build 构建，无 Ruby 包装文件",
    },
    "codegen": {
        "all": "Go 目标写出 port.go 并直接 import，不生成绑定清单",
        "cargo_toml": "Go 目标用 go.mod",
        "ensure_deps": "Go 依赖由 go.mod 管理",
        "guard_cjs": "Go 目标没有 CJS 绑定入口",
        "index_cjs": "Go 目标没有 CJS 绑定入口",
        "is_async": "TS 解析阶段把 async 函数留在源语言",
        "lib_rs": "Go 端口直接 import，无 Rust 绑定层",
        "needs_json": "Go 驱动统一用 encoding/json",
        "required_deps": "Go 依赖由 go.mod 管理",
        "wire": "Go 驱动统一用 encoding/json，不需要二进制 wire",
    },
    "harness_go": {
        "import_path": "Go 源语言对 Go 目标不适用",
        "wrapper_go_mod": "Go 源语言对 Go 目标不适用",
        "wrapper_module": "Go 源语言对 Go 目标不适用",
    },
}

# module -> fn -> 说明。目标模型不需要这些操作，不进入缺口。
NOT_APPLICABLE_FUNCTIONS = {

    "harness": {
        "build_android": "Android 目标专属",
        "diff_android": "Android 目标专属",
        "record_android": "Android 目标专属",
    },
    "lift": {
        "strip_unit": "Go 端口不生成 Rust 绑定依赖，没有需要剥离的步骤",
    },
    "profile": {
        "use_project_types": "只对 C/C# 的 typedef/shape 有作用；当前支持语言中无操作",
    },
    "wire": {
        "rust_read": "Go 驱动统一用 encoding/json，不需要 Rust 二进制 wire",
        "rust_read_args": "Go 驱动统一用 encoding/json，不需要 Rust 二进制 wire",
        "rust_write": "Go 驱动统一用 encoding/json，不需要 Rust 二进制 wire",
        "schema_expr": "Go 驱动统一用 encoding/json，不需要 Rust 二进制 wire",
    },
}

PUB_FN = re.compile(r"\bpub\s+(?:async\s+)?(?:unsafe\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)", re.M)
PUB_ITEM = re.compile(
    r"\bpub\s+(?:(?:struct|enum|trait|type|const|static|mod|union)\s+([A-Za-z_][A-Za-z0-9_]*))",
    re.M,
)
GO_FUNC = re.compile(r"^func\s+(?:\([^)]*\)\s*)?([A-Z][A-Za-z0-9_]*)", re.M)
GO_FUNC_ALL = re.compile(r"^func\s+(?:\([^)]*\)\s*)?([A-Za-z_][A-Za-z0-9_]*)", re.M)
GO_TYPE = re.compile(r"^type\s+([A-Z][A-Za-z0-9_]*)", re.M)
GO_PKG = re.compile(r"^package\s+([A-Za-z_][A-Za-z0-9_]*)", re.M)
CFG_TEST = re.compile(r"#\[cfg\(test\)\]\s*")
MOD_DECL = re.compile(r"mod\s+([A-Za-z_][A-Za-z0-9_]*)")


# --- rust-anything 5.1.0 additions: aliases and explicit target differences ---------------
_EXTRA_ALIASES = {
    "bridge": {
        "name": ("internal/model", "EndStateName", "end-state 序列化名"),
        "after_cut_over": ("internal/model", "EndStateAfterCutOver", "端口匹配后还要做什么"),
    },
    "gate": {
        "gate_with": ("internal/gotarget", "GateStreamWithContext", "带选项与上下文的 gate"),
        "panics_check": ("internal/gotarget", "Checks", "error cases 与 panic 两项检查"),
        "known_diffs_problem": ("internal/gotarget", "knownDiffsCheck", "known-diffs 问题文本"),
        "runtime_check": ("internal/gotarget", "runtimeCheck", "加载插件/读端口外文件的检查；执行程序由 spawns"),
        "spawns_check": ("internal/gotarget", "spawnsCheck", "端口启动程序的检查"),
    },
    "fuzz": {
        "held_out": ("internal/gotarget", "Fuzz", "held-out 用 Fuzz 生成新输入并比较"),
    },
    "harness": {
        "record_allowing_dropped": ("internal/gotarget", "Record", "record --allow-dropped"),
    },
    "process": {
        "sandbox_ready": ("internal/sandbox", "Tool", "沙箱工具探测"),
        "wrap": ("internal/sandbox", "Wrap", "把命令放进沙箱"),
    },
    "risks": {
        "regex_classes_differ": ("internal/risks", "FoldsDifferently", "正则大小写折叠差异"),
    },
    "rules": {
        "file": ("internal/gotarget", "UpdateRules", "RULES.md 的读写"),
    },
    "spec": {
        "new_app": ("internal/spec", "New", "new 写出 spec 应用骨架"),
    },
    "tolerance": {
        "check_bounded": ("internal/gotarget", "CheckBoundedTolerance", "浮点容差定界"),
    },
}
_EXTRA_ADAPTED = {
    "enable": {
        "original_only": "Go 用 GOLANG_ANYTHING_MODE=old / UNIT=original 环境变量保留原实现，不生成原实现的回退层",
        "select_matching": "Go 在 EnableWith 里按 --only/--partial 选择函数，没有独立函数",
        "is_supported": "Go 按 manifest 的 kind/lang 判断，没有独立函数",
        "supported": "Go 按 manifest 的 kind/lang 判断，没有独立函数",
    },
    "analyze": {"read_source": "Go Analyze 直接读源文件并在 parseUnit 里剥离 BOM"},
    "app": {"cli_root_arg": "Go 前门按命令/路由分发，没有 clap root arg"},
    "bridge": {
        "add_batches": "Go 在 bridge 时由 BatchSource 生成批处理类，没有事后 add_batches",
        "new": "Go 的别名解析用 map，不需要 AliasIndex 容量接口",
        "len": "Go 的别名解析用 map，不需要 AliasIndex 容量接口",
        "is_empty": "Go 的别名解析用 map，不需要 AliasIndex 的 is_empty",
        "resolve_aliases_with": "Go 在 model.ParseTSType 与各语言解析器里解析别名",
        "types_in_scope_cached": "Go 解析器每次直接读取导入文件，不做进程内缓存",
    },
    "codegen": {
        "has_effects": "Go codegen 不生成读取 effects 的桩；effects 由端口实现决定",
        "prints": "Go 前门自己决定输出，生成的桩不打印",
        "visible": "Go 端口导出的符号就是全部可调用 API，没有可见性分层",
    },
    "effects": {"dump_failure": "Go EventSink.Take 直接生成 dump 文本与失败后缀"},
    "fuzz": {
        "failed": "Go 用 FuzzResult.Failed 字段，没有 HeldOutOutcome 类型",
        "total": "Go 用 FuzzResult.Cases 字段，没有 HeldOutOutcome 类型",
        "unsupported": "Go 在 gate 的 held-out 检查里按语言说明是否运行",
    },
    "gate": {
        "enable_preflight": "Go enable 自己回放检查，不需要 gate 预检",
        "set_events": "Go gate --json-events 用 emit 回调，没有事件列表",
    },
    "harness": {"mostly_threw": "Go 用结果/错误比较，不单独判断 mostly_threw"},
    "lang": {
        "is_uses_class": "Go 用 S6 类句柄承载类实例，不使用 rust 的 uses-the-class 理由（目标模型差异）",
        "reads_app_state": "Go 在 javaparse.stateReason 里直接构造理由，没有独立函数",
        "reads_singleton": "Go 在 javaparse.stateReason 里内联识别单例，没有独立函数",
        "resolve_cached": "Go 解析器直接解析，不做跨调用缓存",
        "skip_dirs": "Go 在 walk/analyze 内部维护 skipDirs 表",
        "uses_class": "Go 用 S6 类句柄承载类实例，不使用 rust 的 uses-the-class 理由（目标模型差异）",
        "without_bom": "Go 解析器在读取时统一剥离 BOM",
    },
    "lang/python": {
        "new": "Go 的 Python 插件没有构造函数分析",
        "resolve_with": "Go 用 model.ParsePyType 直接解析注解",
    },
    "mcp": {
        "cancelled": "Go MCP 是同步 stdio 循环，没有取消请求",
        "track": "Go MCP 不跟踪进度通知",
    },
    "port_map": {
        "markdown_with": "Go map 直接输出 Markdown，没有 untrusted 标记",
        "untrusted": "Go map 不区分未验证端口",
    },
    "profile": {"notes": "Go profile 直接生成 notes 字段，没有独立函数"},
    "recording": {
        "is_exact": "Go 用 diffNotes 生成松紧说明",
        "line": "Go 用 diffNotes/notes 字段生成松紧说明",
        "ok": "Go 用 Compare/Equal 返回布尔",
        "put_back": "Go fuzz 用临时恢复目录",
        "put_back_after": "Go fuzz 用临时恢复目录",
        "read": "Go 用 ReadRecordedFrom/KnownDiffs 读取",
        "refusal": "Go 用 recordingCheck 生成拒绝原因",
        "save": "Go 用 WriteRecordedFrom",
        "verify": "Go 用 recordingCheck 校验指纹",
    },
    "setup": {
        "launcher": "Go setup 直接写二进制路径，不生成 npx 启动器",
        "npx_package": "Go 没有 npx 包名",
    },
}
_EXTRA_NA = {
    "lang/effects": {
        "blank": "Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录",
        "called_param": "Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录",
        "function_reason": "Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录",
        "has_value_return": "Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录",
        "observed": "Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录",
        "observes": "Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录",
        "reason": "Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录",
        "returns_nothing": "Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录",
        "scan_risks": "Go 不静态分析 effects 调用形态；effects 由 app record 的运行记录",
    },
    "ts/exports": {"observed_effects": "Go 不静态分析 TS 的 effects 调用形态；effects 由 app record 的运行记录"},
}
for _mod, _m in _EXTRA_ALIASES.items():
    SEMANTIC_ALIASES.setdefault(_mod, {}).update(_m)
for _mod, _m in _EXTRA_ADAPTED.items():
    ADAPTED_FUNCTIONS.setdefault(_mod, {}).update(_m)
for _mod, _m in _EXTRA_NA.items():
    NOT_APPLICABLE_FUNCTIONS.setdefault(_mod, {}).update(_m)



def _blank(text: str) -> str:
    """用空格替换文本，保留换行，避免破坏行首锚点。"""
    return "".join(ch if ch == "\n" else " " for ch in text)


def _ident_before(text: str, i: int) -> bool:
    return i > 0 and (text[i - 1].isalnum() or text[i - 1] == "_")


def _raw_string_end(text: str, i: int) -> int | None:
    """``i`` 位于 ``r``：返回 ``r#*"..."#*`` 结束后的下标。"""
    n = len(text)
    j = i + 1
    hashes = 0
    while j < n and text[j] == "#":
        hashes += 1
        j += 1
    if j >= n or text[j] != '"':
        return None
    close = '"' + "#" * hashes
    k = text.find(close, j + 1)
    return None if k < 0 else k + len(close)


def _char_literal_end(text: str, i: int) -> int | None:
    """``i`` 位于单引号：是字符字面量则返回结束下标，是生命周期则返回 None。"""
    n = len(text)
    if i + 1 >= n:
        return None
    if text[i + 1] == "\\":
        j = i + 2
        while j < n and j < i + 12:
            if text[j] == "'":
                return j + 1
            if text[j] == "\n":
                return None
            j += 1
        return None
    if i + 2 < n and text[i + 2] == "'":
        return i + 3
    return None


def strip_rust_code(text: str) -> str:
    """去掉 Rust 注释、字符串与字符字面量，保留换行。

    生成代码片段常写在多行 raw string 里；不剥离会把模板里的 ``pub fn`` 当成源
    仓库的公共函数。字符字面量单独处理，生命周期（``'a``）不受影响。
    """
    out = []
    i = 0
    n = len(text)
    while i < n:
        c = text[i]
        if text[i : i + 2] == "//":
            j = text.find("\n", i)
            j = n if j < 0 else j
            out.append(_blank(text[i:j]))
            i = j
        elif text[i : i + 2] == "/*":
            depth = 1
            j = i + 2
            while j < n and depth:
                pair = text[j : j + 2]
                if pair == "/*":
                    depth += 1
                    j += 2
                elif pair == "*/":
                    depth -= 1
                    j += 2
                else:
                    j += 1
            out.append(_blank(text[i:j]))
            i = j
        elif c == "r" and not _ident_before(text, i):
            k = _raw_string_end(text, i)
            if k is None:
                out.append(c)
                i += 1
            else:
                out.append(_blank(text[i:k]))
                i = k
        elif c == "b" and not _ident_before(text, i):
            # 字节 raw string / 字节字符串。
            if i + 1 < n and text[i + 1] == "r":
                k = _raw_string_end(text, i + 1)
                if k is None:
                    out.append(c)
                    i += 1
                else:
                    out.append(_blank(text[i:k]))
                    i = k
            elif i + 1 < n and text[i + 1] == '"':
                j = i + 2
                while j < n:
                    if text[j] == "\\":
                        j += 2
                        continue
                    if text[j] == '"':
                        j += 1
                        break
                    j += 1
                out.append(_blank(text[i:j]))
                i = j
            else:
                out.append(c)
                i += 1
        elif c == "'":
            k = _char_literal_end(text, i)
            if k is None:
                out.append(c)
                i += 1
            else:
                out.append(_blank(text[i:k]))
                i = k
        elif c == '"':
            j = i + 1
            while j < n:
                if text[j] == "\\":
                    j += 2
                    continue
                if text[j] == '"':
                    j += 1
                    break
                j += 1
            out.append(_blank(text[i:j]))
            i = j
        else:
            out.append(c)
            i += 1
    return "".join(out)


def _brace_end(text: str, open_index: int) -> int:
    depth = 0
    i = open_index
    n = len(text)
    while i < n:
        if text[i] == "{":
            depth += 1
        elif text[i] == "}":
            depth -= 1
            if depth == 0:
                return i + 1
        i += 1
    return n


def strip_test_items(code: str) -> tuple[str, list[str], set[str]]:
    """去掉 ``#[cfg(test)]`` 项，返回 (剩余代码, 测试中的 pub fn 名, 测试模块名)。

    ``code`` 应已由 :func:`strip_rust_code` 去掉字符串与注释。
    """
    out: list[str] = []
    ignored: list[str] = []
    test_modules: set[str] = set()
    i = 0
    n = len(code)
    while True:
        match = CFG_TEST.search(code, i)
        if match is None:
            out.append(code[i:])
            break
        out.append(code[i : match.start()])
        out.append(_blank(code[match.start() : match.end()]))
        j = match.end()
        while j < n and code[j].isspace():
            out.append(code[j])
            j += 1
        decl = MOD_DECL.match(code, j)
        if decl:
            name = decl.group(1)
            k = decl.end()
            while k < n and code[k].isspace():
                k += 1
            if k < n and code[k] == "{":
                end = _brace_end(code, k)
                ignored.extend(PUB_FN.findall(code[j:end]))
                out.append(_blank(code[j:end]))
                i = end
                continue
            if k < n and code[k] == ";":
                test_modules.add(name)
                out.append(_blank(code[j : k + 1]))
                i = k + 1
                continue
        # 属性落在单个项上：跳到分号或匹配的右花括号。
        semi = code.find(";", j)
        brace = code.find("{", j)
        if brace < 0 or (0 <= semi < brace):
            end = n if semi < 0 else semi + 1
        else:
            end = _brace_end(code, brace)
        ignored.extend(PUB_FN.findall(code[j:end]))
        out.append(_blank(code[j:end]))
        i = end
    return "".join(out), ignored, test_modules


def strip_go_code(text: str) -> str:
    """去掉 Go 注释、字符串与 rune 字面量，保留换行。

    生成器把模板写在反引号 raw string 里；不剥离会把模板里的 ``func Run`` 当成
    internal/app 的导出函数。
    """
    out = []
    i = 0
    n = len(text)
    while i < n:
        c = text[i]
        if text[i : i + 2] == "//":
            j = text.find("\n", i)
            j = n if j < 0 else j
            out.append(_blank(text[i:j]))
            i = j
        elif text[i : i + 2] == "/*":
            j = text.find("*/", i + 2)
            j = n if j < 0 else j + 2
            out.append(_blank(text[i:j]))
            i = j
        elif c == "`":
            j = text.find("`", i + 1)
            j = n if j < 0 else j + 1
            out.append(_blank(text[i:j]))
            i = j
        elif c == '"':
            j = i + 1
            while j < n:
                if text[j] == "\\":
                    j += 2
                    continue
                if text[j] == '"':
                    j += 1
                    break
                j += 1
            out.append(_blank(text[i:j]))
            i = j
        elif c == "'":
            j = i + 1
            while j < n:
                if text[j] == "\\":
                    j += 2
                    continue
                if text[j] == "'":
                    j += 1
                    break
                j += 1
            out.append(_blank(text[i:j]))
            i = j
        else:
            out.append(c)
            i += 1
    return "".join(out)


def module_name(path: Path) -> str:
    rel = path.relative_to(RUST_SRC).with_suffix("")
    parts = list(rel.parts)
    if parts and parts[-1] in ("mod", "lib", "main"):
        parts = parts[:-1]
    return "/".join(parts) if parts else "lib"


def test_only_module_names() -> set[str]:
    """``#[cfg(test)] mod x;`` 声明为测试模块，其文件不参与公共契约。"""
    names: set[str] = set()
    candidates = sorted(RUST_SRC.rglob("mod.rs")) + [RUST_SRC / "lib.rs"]
    for path in candidates:
        if not path.is_file():
            continue
        _, _, mods = strip_test_items(strip_rust_code(path.read_text(encoding="utf-8", errors="replace")))
        names |= mods
    return names


def rust_modules():
    """返回 (模块表, 测试项, 生成片段项)。

    模块表：name -> {files, fns, items}，只含真实公共项。
    测试项/生成片段项：[(模块, 名称, 原因)]，供报告透明列出。
    """
    modules: dict[str, dict] = {}
    test_items: list[tuple[str, str, str]] = []
    generated_items: list[tuple[str, str, str]] = []
    if not RUST_SRC.is_dir():
        return modules, test_items, generated_items
    excluded = test_only_module_names()
    for path in sorted(RUST_SRC.rglob("*.rs")):
        name = module_name(path)
        raw = path.read_text(encoding="utf-8", errors="replace")
        after_strings = strip_rust_code(raw)
        code, cfg_test_fns, _ = strip_test_items(after_strings)
        if name in excluded or name.split("/")[-1] in excluded:
            for fn in sorted(set(PUB_FN.findall(after_strings))):
                test_items.append((name, fn, "#[cfg(test)] 模块"))
            continue
        for fn in cfg_test_fns:
            test_items.append((name, fn, "#[cfg(test)]"))
        # raw 里也包含字符串中的模板 ``pub fn``；它们不是源仓库的公共函数。
        raw_fns = set(PUB_FN.findall(raw))
        fns = set(PUB_FN.findall(code))
        for fn in sorted(raw_fns - fns - set(cfg_test_fns)):
            generated_items.append((name, fn, "字符串中的代码片段"))
        raw_items = set(PUB_ITEM.findall(raw))
        items = set(PUB_ITEM.findall(code))
        for item in sorted(raw_items - items):
            generated_items.append((name, item, "字符串中的代码片段"))
        entry = modules.setdefault(name, {"files": [], "fns": set(), "items": set()})
        entry["files"].append(str(path.relative_to(RUST_SRC)))
        entry["fns"].update(fns)
        entry["items"].update(items)
    return modules, test_items, generated_items


def go_packages():
    """返回 (包表, 生成片段项)。

    包表：路径 -> {package, fns(导出), all_fns(含未导出), types}。
    """
    packages: dict[str, dict] = {}
    generated: list[tuple[str, str]] = []
    if not GO_SRC.is_dir():
        return packages, generated
    for path in sorted(GO_SRC.rglob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        raw = path.read_text(encoding="utf-8", errors="replace")
        code = strip_go_code(raw)
        match = GO_PKG.search(code)
        name = match.group(1) if match else path.parent.name
        rel = str(path.parent.relative_to(ROOT)).replace("\\", "/")
        entry = packages.setdefault(rel, {"package": name, "fns": set(), "all_fns": set(), "types": set()})
        raw_fns = set(GO_FUNC.findall(raw))
        entry["fns"].update(GO_FUNC.findall(code))
        entry["all_fns"].update(GO_FUNC_ALL.findall(code))
        entry["types"].update(GO_TYPE.findall(code))
        for fn in sorted(raw_fns - set(GO_FUNC.findall(code))):
            generated.append((rel, fn))
    return packages, generated


def normalize(name: str) -> str:
    compact = re.sub(r"[^A-Za-z0-9]", "", name).lower()
    return compact


def mapping_for(module: str):
    if module in MAPPING:
        return MAPPING[module]
    for key in sorted(MAPPING, key=len, reverse=True):
        if module.startswith(key + "_") or module.startswith(key + "/"):
            return MAPPING[key]
    head = module.split("/")[0]
    if head in MAPPING:
        return MAPPING[head]
    return (None, "未映射", None)


def _go_symbol(go: dict, package: str, name: str) -> bool:
    info = go.get(package)
    return bool(info and name in info["all_fns"])


def classify(module: str, fn: str, packages, status, go) -> tuple[str, str]:
    """返回 (类别, 说明)。类别见模块文档。"""
    key = (module, fn)
    if status == NA:
        return "not_applicable", ""
    if status == UNIMPLEMENTED:
        return "gap", "模块未实现"
    if status == ADAPTED:
        return "adapted", ""
    if key[0] in NOT_APPLICABLE_FUNCTIONS and fn in NOT_APPLICABLE_FUNCTIONS[key[0]]:
        return "not_applicable", NOT_APPLICABLE_FUNCTIONS[key[0]][fn]
    if key[0] in ADAPTED_FUNCTIONS and fn in ADAPTED_FUNCTIONS[key[0]]:
        return "adapted", ADAPTED_FUNCTIONS[key[0]][fn]
    if key[0] in INTERNAL_HELPERS and fn in INTERNAL_HELPERS[key[0]]:
        return "internal", INTERNAL_HELPERS[key[0]][fn]
    alias = SEMANTIC_ALIASES.get(module, {}).get(fn)
    if alias:
        pkg, symbol, reason = alias
        if _go_symbol(go, pkg, symbol):
            return "semantic", f"{pkg}.{symbol}：{reason}"
        return "gap", f"语义目标不存在：{pkg}.{symbol}"
    if key[0] in NAME_EXCLUSIONS and fn in NAME_EXCLUSIONS[key[0]]:
        return "gap", NAME_EXCLUSIONS[key[0]][fn]
    exported: set[str] = set()
    for pkg in packages or []:
        if pkg in go:
            exported |= go[pkg]["fns"]
    if normalize(fn) in {normalize(n) for n in exported}:
        return "name", ""
    return "gap", ""


def _module_rows(rust, go):
    rows = []
    for module in sorted(rust):
        info = rust[module]
        packages, note, status = mapping_for(module)
        counts = {k: 0 for k in ("name", "semantic", "adapted", "not_applicable", "internal", "gap")}
        semantic_rows = []
        gaps = []
        reasons = {}
        for fn in sorted(info["fns"]):
            category, detail = classify(module, fn, packages, status, go)
            counts[category] += 1
            if category == "semantic":
                semantic_rows.append((fn, detail))
            elif category == "gap":
                gaps.append(fn)
                if detail:
                    reasons[fn] = detail
        rows.append(
            {
                "module": module,
                "fns": len(info["fns"]),
                "items": len(info["items"]),
                "packages": packages or [],
                "note": note,
                "status": status,
                "counts": counts,
                "semantic": semantic_rows,
                "gaps": gaps,
                "gap_reasons": reasons,
            }
        )
    return rows


def build_data():
    rust, test_items, rust_generated = rust_modules()
    go, go_generated = go_packages()
    rows = _module_rows(rust, go)
    totals = {k: 0 for k in ("name", "semantic", "adapted", "not_applicable", "internal", "gap")}
    for row in rows:
        for key, value in row["counts"].items():
            totals[key] += value
    stale = []
    for module, aliases in SEMANTIC_ALIASES.items():
        for fn, (pkg, symbol, _) in aliases.items():
            if not _go_symbol(go, pkg, symbol):
                stale.append(f"{module}::{fn} -> {pkg}.{symbol}")
    data = {
        "summary": {
            "rust_modules": len(rust),
            "rust_fns": sum(len(info["fns"]) for info in rust.values()),
            "rust_items": sum(len(info["items"]) for info in rust.values()),
            "go_packages": len(go),
            "go_exported_fns": sum(len(info["fns"]) for info in go.values()),
            "go_all_fns": sum(len(info["all_fns"]) for info in go.values()),
            "unimplemented_modules": sum(1 for r in rows if r["status"] == UNIMPLEMENTED),
            "unimplemented_fns": sum(r["fns"] for r in rows if r["status"] == UNIMPLEMENTED),
            "test_items": len(test_items),
            "rust_generated": len(rust_generated),
            "go_generated": len(go_generated),
            "stale_aliases": len(stale),
            **totals,
        },
        "totals": totals,
        "modules": rows,
        "test_items": sorted(test_items),
        "rust_generated": sorted(rust_generated),
        "go_generated": sorted(go_generated),
        "stale_aliases": sorted(stale),
        "unmapped_modules": [r["module"] for r in rows if r["status"] is None],
        "go_paths": sorted(go),
    }
    return data


def build_markdown(data) -> str:
    s = data["summary"]
    totals = data["totals"]
    lines = []
    lines.append("# AST 契约：rust-anything → golang-anything\n")
    lines.append(
        "本文件由 `scripts/ast_contract.py` 生成，只读 rust-anything 的 `src/**/*.rs`，"
        "解析 golang-anything 的 `internal/**/*.go`。修改映射时改脚本，不要手改本文件；"
        "CI 运行 `python3 scripts/ast_contract.py --check`，并运行 "
        "`python3 -m unittest discover -s scripts -p 'test_*.py'`。\n"
    )
    lines.append(
        "解析前先剥离注释与字符串（包括 Rust raw string、Go 反引号模板），避免把生成代码"
        "片段当成公共函数；`#[cfg(test)]` 项单独列出并从契约中排除。函数按以下类别计数：\n"
    )
    lines.append(
        "- **name**：去掉分隔符后同名，且不在已知同名不同义表中。\n"
        "- **semantic**：名称不同但登记了语义等价目标；目标必须真实存在，否则计为缺口。\n"
        "- **adapted**：目标设计不同但语义已覆盖（如 Go 标准库构建缓存）。\n"
        "- **not_applicable**：目标模型不需要。\n"
        "- **internal**：crate 内部辅助，不是契约点。\n"
        "- **gap**：既无同名导出也无语义等价目标的真实缺口；未实现模块也计入此类。\n"
    )
    lines.append("## 汇总\n")
    lines.append("| 指标 | 数值 |")
    lines.append("| --- | ---: |")
    lines.append(f"| Rust 模块（可见） | {s['rust_modules']} |")
    lines.append(f"| Rust 公共函数（可见） | {s['rust_fns']} |")
    lines.append(f"| Rust 公共类型/项（可见） | {s['rust_items']} |")
    lines.append(f"| 名字匹配（name） | {totals['name']} |")
    lines.append(f"| 语义匹配（semantic） | {totals['semantic']} |")
    lines.append(f"| 设计适配（adapted） | {totals['adapted']} |")
    lines.append(f"| 目标不适用（not_applicable） | {totals['not_applicable']} |")
    lines.append(f"| 内部辅助（internal） | {totals['internal']} |")
    lines.append(f"| **真实缺口（gap）** | **{totals['gap']}** |")
    lines.append(
        f"| 其中：未实现模块 | {s['unimplemented_modules']} 个模块 / "
        f"{s['unimplemented_fns']} 个公共函数 |"
    )
    lines.append(f"| 测试项（忽略） | {s['test_items']} |")
    lines.append(f"| Rust 字符串中的代码片段（忽略） | {s['rust_generated']} |")
    lines.append(f"| Go 字符串中的代码片段（忽略） | {s['go_generated']} |")
    lines.append(f"| stale 语义别名（必须为 0） | {s['stale_aliases']} |")
    lines.append(f"| Go 导出函数/方法（按包，含重名） | {s['go_exported_fns']} |")
    lines.append(f"| Go 函数/方法（含未导出） | {s['go_all_fns']} |")
    lines.append("")
    lines.append("## 模块映射\n")
    lines.append(
        "| Rust 模块 | 状态 | 公共函数 | 公共项 | Go 包 | name | semantic | adapted | N/A | internal | gap | 说明 |"
    )
    lines.append("| --- | --- | ---: | ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |")
    for row in data["modules"]:
        c = row["counts"]
        packages = ", ".join(f"`{p}`" for p in row["packages"]) or "—"
        lines.append(
            f"| `{row['module']}` | {row['status']} | {row['fns']} | {row['items']} | {packages} | "
            f"{c['name']} | {c['semantic']} | {c['adapted']} | {c['not_applicable']} | "
            f"{c['internal']} | {c['gap']} | {row['note']} |"
        )
    lines.append("")
    lines.append("## 语义匹配（名称不同，语义等价）\n")
    semantic_rows = [(r["module"], fn, detail) for r in data["modules"] for fn, detail in r["semantic"]]
    if not semantic_rows:
        lines.append("无。\n")
    else:
        lines.append("| Rust | Go | 依据 |")
        lines.append("| --- | --- | --- |")
        for module, fn, detail in semantic_rows:
            target, _, reason = detail.partition("：")
            lines.append(f"| `{module}::{fn}` | `{target}` | {reason} |")
        lines.append("")
    lines.append("## 设计适配（语义已覆盖，不计入缺口）\n")
    adapted_rows = [
        (module, fn, reason)
        for module, entries in ADAPTED_FUNCTIONS.items()
        for fn, reason in entries.items()
    ]
    if not adapted_rows:
        lines.append("无。\n")
    else:
        lines.append("| Rust | 说明 |")
        lines.append("| --- | --- |")
        for module, fn, reason in sorted(adapted_rows):
            lines.append(f"| `{module}::{fn}` | {reason} |")
        lines.append("")
    lines.append("## 真实缺口\n")
    gap_rows = [r for r in data["modules"] if r["gaps"]]
    if not gap_rows:
        lines.append("无。\n")
    else:
        lines.append("以下函数既无同名导出，也无已登记的语义等价目标；需要实现或人工确认后补映射：\n")
        for row in gap_rows:
            shown = ", ".join(f"`{name}`" for name in row["gaps"][:20])
            if len(row["gaps"]) > 20:
                shown += f" …（共 {len(row['gaps'])}）"
            suffix = f"（{row['note']}）" if row["status"] == UNIMPLEMENTED else ""
            lines.append(f"- `{row['module']}`{suffix}：{shown}")
            detailed = [(n, r) for n, r in row["gap_reasons"].items() if r and r != "模块未实现"]
            for name, reason in detailed[:20]:
                lines.append(f"  - `{name}`：{reason}")
        lines.append("")
    lines.append("## 内部辅助（不参与契约比较）\n")
    internal_rows = []
    for module, entries in INTERNAL_HELPERS.items():
        for fn, reason in entries.items():
            internal_rows.append((module, fn, reason))
    if not internal_rows:
        lines.append("无。\n")
    else:
        lines.append("| Rust | 说明 |")
        lines.append("| --- | --- |")
        for module, fn, reason in sorted(internal_rows):
            lines.append(f"| `{module}::{fn}` | {reason} |")
        lines.append("")
    lines.append("## 名字相同但语义不同（不按 name 匹配）\n")
    excluded_rows = [(m, fn, reason) for m, entries in NAME_EXCLUSIONS.items() for fn, reason in entries.items()]
    if not excluded_rows:
        lines.append("无。\n")
    else:
        lines.append("| Rust | 原因 |")
        lines.append("| --- | --- |")
        for module, fn, reason in sorted(excluded_rows):
            lines.append(f"| `{module}::{fn}` | {reason} |")
        lines.append("")
    lines.append("## 测试项（`#[cfg(test)]`，已忽略）\n")
    if not data["test_items"]:
        lines.append("无。\n")
    else:
        by_module: dict[str, list[tuple[str, str]]] = {}
        for module, fn, reason in data["test_items"]:
            by_module.setdefault(module, []).append((fn, reason))
        for module in sorted(by_module):
            names = ", ".join(f"`{fn}`（{reason}）" for fn, reason in sorted(by_module[module]))
            lines.append(f"- `{module}`：{names}")
        lines.append("")
    lines.append("## 字符串中的代码片段（不是公共 API，已忽略）\n")
    if not data["rust_generated"] and not data["go_generated"]:
        lines.append("无。\n")
    else:
        if data["rust_generated"]:
            by_module = {}
            for module, fn, _ in data["rust_generated"]:
                by_module.setdefault(module, []).append(fn)
            lines.append("Rust：")
            for module in sorted(by_module):
                lines.append(f"- `{module}`：{', '.join(f'`{n}`' for n in sorted(set(by_module[module])))}")
        if data["go_generated"]:
            lines.append("Go：")
            by_pkg = {}
            for pkg, fn in data["go_generated"]:
                by_pkg.setdefault(pkg, []).append(fn)
            for pkg in sorted(by_pkg):
                lines.append(f"- `{pkg}`：{', '.join(f'`{n}`' for n in sorted(set(by_pkg[pkg])))}")
        lines.append("")
    lines.append("## 目标不适用 / 未实现模块\n")
    special = [r for r in data["modules"] if r["status"] in (NA, UNIMPLEMENTED)]
    if not special:
        lines.append("无。\n")
    else:
        lines.append("| Rust 模块 | 状态 | 公共函数 | 说明 |")
        lines.append("| --- | --- | ---: | --- |")
        for row in special:
            lines.append(f"| `{row['module']}` | {row['status']} | {row['fns']} | {row['note']} |")
        lines.append("")
    lines.append("## 按函数不适用（目标模型不需要）\n")
    na_rows = [
        (module, fn, reason)
        for module, entries in NOT_APPLICABLE_FUNCTIONS.items()
        for fn, reason in entries.items()
    ]
    if not na_rows:
        lines.append("无。\n")
    else:
        lines.append("| Rust | 说明 |")
        lines.append("| --- | --- |")
        for module, fn, reason in sorted(na_rows):
            lines.append(f"| `{module}::{fn}` | {reason} |")
        lines.append("")
    lines.append("## 未映射模块 / 未被映射的 Go 包\n")
    if not data["unmapped_modules"]:
        lines.append(f"未映射模块：无。\n")
    else:
        lines.append("未映射模块：" + ", ".join(f"`{m}`" for m in data["unmapped_modules"]) + "\n")
    mapped_go = set()
    for row in data["modules"]:
        mapped_go.update(row["packages"])
    go_paths = sorted(
        p for p in data.get("go_paths", []) if p not in mapped_go
    )
    if not go_paths:
        lines.append("未被任何 Rust 模块映射的 Go 包：无。\n")
    else:
        lines.append("未被任何 Rust 模块映射的 Go 包：")
        for pkg in go_paths:
            lines.append(f"- `{pkg}`")
        lines.append("")
    lines.append("---\n")
    lines.append("对齐验收标准见 [ALIGNMENT_SPEC.md](ALIGNMENT_SPEC.md)，逐命令流程图见 [CLI_FLOWS.md](CLI_FLOWS.md)。\n")
    return "\n".join(lines)


def build() -> str:
    if not RUST_SRC.is_dir():
        return (
            "# AST 契约\n\n"
            "父目录没有 `rust-anything/src`（独立检出）。本表在同时检出两个仓库时生成；"
            "`scripts/ast_contract.py --check` 在缺少源码时无法判定，以 2 退出。\n"
        )
    return build_markdown(build_data())


def main() -> int:
    if not RUST_SRC.is_dir():
        reason = "父目录没有 rust-anything/src（独立检出）"
        if "--json" in sys.argv:
            print(json.dumps({"skipped": True, "reason": reason}, ensure_ascii=False))
        else:
            print(f"SKIPPED：无法判定 AST 契约，{reason}；设置 RUST_ANYTHING_ROOT 后重跑")
        return 2
    data = build_data()
    if "--json" in sys.argv:
        print(json.dumps(data, ensure_ascii=False, indent=2))
        if data["stale_aliases"]:
            print("存在 stale 语义别名", file=sys.stderr)
            return 1
        return 0
    text = build_markdown(data)
    if "--check" in sys.argv:
        if data["stale_aliases"]:
            print("存在 stale 语义别名：", file=sys.stderr)
            for item in data["stale_aliases"]:
                print(f"  {item}", file=sys.stderr)
            return 1
        if not OUT.exists() or OUT.read_text(encoding="utf-8") != text:
            print(f"{OUT.name} 与 scripts/ast_contract.py 不一致；运行 python3 scripts/ast_contract.py")
            return 1
        print(f"{OUT.name} 已同步")
        return 0
    OUT.write_text(text, encoding="utf-8")
    print(f"wrote {OUT.name}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
