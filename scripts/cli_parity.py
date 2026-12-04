#!/usr/bin/env python3
"""对比 rust-anything 与 golang-anything 的 CLI 契约（静态解析，不运行）。

不只是命令名：每个命令的位置参数、长/短参数、默认值、是否可重复都会被解析，
差异写进 CLI_PARITY.md。rust-anything 只读；所有输出写入 golang-anything。

用法：
    python3 scripts/cli_parity.py            # 重新生成 CLI_PARITY.md
    python3 scripts/cli_parity.py --check    # 文档与代码不一致时退出 1
    python3 scripts/cli_parity.py --json     # 只打印机器可读的差距汇总
    python3 scripts/cli_parity.py --strict   # 存在缺失参数/默认值不一致时退出 1
"""
from pathlib import Path
import json
import os
import re
import sys

ROOT = Path(__file__).resolve().parents[1]
RUST_ROOT = Path(os.environ.get("RUST_ANYTHING_ROOT", ROOT.parent))
RUST = RUST_ROOT / "src" / "main.rs"
GO = ROOT / "internal" / "cli" / "cli.go"
DOC = ROOT / "CLI_PARITY.md"


def kebab(name):
    return re.sub(r"(?<!^)(?=[A-Z])", "-", name).lower()


# ---- 词法扫描：跳过注释与字符串，避免把说明文字里的 { } , 当成结构 ----

def scan(text, i):
    """返回 (index, kind)，指向注释或字符串之后，或下一个非空白字符。"""
    n = len(text)
    while i < n:
        c = text[i]
        if c == "/" and i + 1 < n and text[i + 1] == "/":
            j = text.find("\n", i)
            i = n if j < 0 else j + 1
            continue
        if c == "/" and i + 1 < n and text[i + 1] == "*":
            j = text.find("*/", i + 2)
            i = n if j < 0 else j + 2
            continue
        return i
    return i


def skip_string(text, i):
    if text[i] == '"':
        i += 1
        while i < len(text):
            if text[i] == "\\":
                i += 2
                continue
            if text[i] == '"':
                return i + 1
            i += 1
        return i
    if text[i] == "'":
        # 字符字面量；Rust 生命周期不是这里的目标，遇到单引号直接跳过到下一个引号。
        i += 1
        while i < len(text) and text[i] != "'":
            if text[i] == "\\":
                i += 1
            i += 1
        return i + 1
    return i


def match_pair(text, open_index):
    """open_index 指向开括号，返回闭括号下标（跳过注释/字符串）。"""
    pairs = {"{": "}", "(": ")", "[": "]"}
    opener = text[open_index]
    closer = pairs[opener]
    depth = 0
    i = open_index
    while i < len(text):
        i = scan(text, i)
        if i >= len(text):
            break
        c = text[i]
        if c in "\"'":
            i = skip_string(text, i)
            continue
        if c == opener:
            depth += 1
        elif c == closer:
            depth -= 1
            if depth == 0:
                return i
        i += 1
    raise ValueError("unbalanced %s at %d" % (opener, open_index))


def split_top(text, sep):
    """按 depth 0 的 sep 切分，忽略注释/字符串/括号内。"""
    out, start, depth = [], 0, 0
    i = 0
    while i < len(text):
        i = scan(text, i)
        if i >= len(text):
            break
        c = text[i]
        if c in "\"'":
            i = skip_string(text, i)
            continue
        if c in "([{<":
            depth += 1
        elif c in ")]}>":
            depth = max(0, depth - 1)
        elif c == sep and depth == 0:
            out.append(text[start:i])
            start = i + 1
        i += 1
    out.append(text[start:])
    return out


def strip_comments(text):
    out, i = [], 0
    while i < len(text):
        j = scan(text, i)
        out.append(text[i:j])
        if j >= len(text):
            break
        if text[j] in "\"'":
            k = skip_string(text, j)
            out.append(text[j:k])
            i = k
        else:
            out.append(text[j])
            i = j + 1
    return "".join(out)


# ---- rust-anything：clap 定义 ----

def rust_enums():
    text = RUST.read_text(encoding="utf-8")
    result = {}
    for name in ("Cmd", "AppCmd"):
        m = re.search(r"enum\s+%s\s*\{" % name, text)
        if not m:
            raise SystemExit("missing enum %s in %s" % (name, RUST))
        start = m.end() - 1
        end = match_pair(text, start)
        result[name] = parse_rust_variants(text, start + 1, end)
    return result


def parse_rust_variants(text, start, end):
    body = text[start:end]
    items = []
    i = 0
    while i < len(body):
        i = scan(body, i)
        if i >= len(body):
            break
        m = re.match(r"([A-Z][A-Za-z0-9_]*)", body[i:])
        if not m:
            i += 1
            continue
        name = m.group(1)
        after = i + len(name)
        j = after
        while j < len(body) and body[j].isspace():
            j += 1
        if j >= len(body):
            break
        if body[j] == "{":
            close = match_pair(body, j)
            items.append((name, body[j + 1:close]))
            i = close + 1
        elif body[j] == ",":
            items.append((name, ""))
            i = j + 1
        else:
            i = j
    return items


def arg_attrs(item):
    """item 里的 #[arg(...)] 文本，已合并多行。没有则返回 None。"""
    found = []
    for m in re.finditer(r"#\[arg\(", item):
        open_at = m.end() - 1
        close = match_pair(item, open_at)
        found.append(item[open_at + 1:close])
    return " ".join(found) if found else None


_const_cache = {}


def rust_const(name):
    """把 default_value_t = path::CONST 解析成源码里的数字常量。"""
    if name in _const_cache:
        return _const_cache[name]
    value = None
    src = RUST_ROOT / "src"
    if src.is_dir():
        pattern = re.compile(r"\b(?:pub\s+)?const\s+" + re.escape(name) + r"\s*:[^=]+=\s*(\d+)\s*;")
        for path in sorted(src.rglob("*.rs")):
            try:
                m = pattern.search(path.read_text(encoding="utf-8"))
            except OSError:
                continue
            if m:
                value = m.group(1)
                break
    _const_cache[name] = value
    return value


def rust_default(attr):
    m = re.search(r'default_value\s*=\s*"((?:[^"\\]|\\.)*)"', attr)
    if m:
        return m.group(1)
    m = re.search(r"default_value_t\s*=\s*([^,)\s]+)", attr)
    if m:
        # 枚举默认值：Profile::Host -> host，Allocator::Mimalloc -> mimalloc。
        enum = re.match(r"[A-Za-z_][A-Za-z0-9_]*::([A-Z][A-Za-z0-9_]*)$", m.group(1))
        if enum:
            return kebab(enum.group(1))
        last = m.group(1).rsplit("::", 1)[-1]
        if re.match(r"^[A-Z][A-Z0-9_]*$", last):
            resolved = rust_const(last)
            if resolved is not None:
                return resolved
        return m.group(1)
    return None


def without_attrs(item):
    """去掉 #[arg(...)] / #[command(...)] / 文档注释，只留字段声明。"""
    out, i = [], 0
    while i < len(item):
        i = scan(item, i)
        if i >= len(item):
            break
        if item.startswith("#[", i):
            close = match_pair(item, i + 1)
            i = close + 1
            continue
        out.append(item[i])
        i += 1
    return "".join(out)


def parse_rust_command(body):
    flags, positionals = {}, []
    for item in split_top(body, ","):
        if not item.strip():
            continue
        attr = arg_attrs(item)
        # 字段声明：去掉属性后，唯一的 `ident: Type`。
        fm = None
        for fm2 in re.finditer(r"(?m)^\s*([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([^\n]+)", without_attrs(item)):
            fm = fm2
        if not fm:
            continue
        field, typ = fm.group(1), fm.group(2).strip()
        if "subcommand" in item or field == "command" and "Box<AppCmd>" in typ:
            continue
        if attr is None:
            # clap 里没有 #[arg] 的字段就是位置参数。
            positionals.append({"name": field.replace("_", "-"), "default": None,
                                "required": False, "last": False})
            continue
        has_long = re.search(r"\blong\b", attr) is not None
        short_m = re.search(r"short\s*=\s*'([^'])'", attr)
        if not has_long:
            positionals.append({
                "name": kebab(field),
                "default": rust_default(attr),
                "required": "required = true" in attr,
                "last": "last = true" in attr,
            })
            continue
        long_m = re.search(r'long\s*=\s*"([^"]+)"', attr)
        name = long_m.group(1) if long_m else field.replace("_", "-")
        flags[name] = {
            "field": field,
            "short": short_m.group(1) if short_m else ("?" if re.search(r"\bshort\b", attr) else None),
            "default": rust_default(attr),
            "repeat": "Vec<" in typ,
            "optional_value": "default_missing_value" in attr,
            "value_name": (re.search(r'value_name\s*=\s*"([^"]+)"', attr) or [None, None])[1],
        }
    return {"flags": flags, "positionals": positionals}


def rust_commands():
    enums = rust_enums()
    top = {kebab(name): parse_rust_command(body) for name, body in enums["Cmd"]}
    app = {kebab(name): parse_rust_command(body) for name, body in enums["AppCmd"]}
    return top, app


# ---- golang-anything：flag.NewFlagSet 注册 ----

GO_REG = re.compile(
    r"fs\.(String|Bool|Int|Int64|Float64|Duration|StringSlice|Var|Func)(?:Var)?"
    r"\(\s*(?:&?([A-Za-z_][A-Za-z0-9_]*)\s*,\s*)?"
    r'"([^"]+)"'
    r"(?:\s*,\s*([^,)]*))?"
)


def norm_default(raw):
    if raw is None:
        return None
    raw = raw.strip()
    if not raw:
        return None
    if raw.startswith('"') and raw.endswith('"'):
        return raw[1:-1]
    if re.match(r"^-?\d+(\.\d+)?$", raw):
        return raw
    if raw in ("true", "false"):
        return raw
    return None


def go_commands():
    text = GO.read_text(encoding="utf-8")
    sets = {}
    anchors = list(re.finditer(r'flag\.NewFlagSet\("([^"]+)"', text))
    for idx, m in enumerate(anchors):
        name = m.group(1)
        start = m.end()
        end = anchors[idx + 1].start() if idx + 1 < len(anchors) else len(text)
        chunk = text[start:end]
        flags = {}
        aliases = {}
        for r in GO_REG.finditer(chunk):
            typ, target, flag, default = r.group(1), r.group(2), r.group(3), r.group(4)
            entry = {
                "type": typ,
                "target": target,
                "default": norm_default(default) if typ not in ("Var", "Func") else None,
                "repeat": typ in ("Var", "Func"),
            }
            flags[flag] = entry
            if target:
                aliases.setdefault(target, []).append(flag)
        # 共享目标的多个注册是别名：保留名字最长的那个作为长参数，单字母作为短参数。
        for target, names in aliases.items():
            if len(names) < 2:
                continue
            names = sorted(names, key=len, reverse=True)
            long_name = names[0]
            short_name = names[-1] if len(names[-1]) == 1 else None
            for n in names:
                if n != long_name:
                    flags[n]["alias_of"] = long_name
                flags[long_name]["short"] = short_name
        sets[name] = {"flags": flags, "positionals": go_positionals(chunk)}
    return sets


def go_switch_commands():
    """顶层 switch 里的命令名（没有 FlagSet 的命令，如 mcp，也要算存在）。"""
    text = GO.read_text(encoding="utf-8")
    out = set()
    for fn in ("Run", "cmdApp"):
        m = re.search(r"func " + fn + r"\([^)]*\)[^{]*\{(.*?)\n\}", text, re.S)
        if not m:
            continue
        for name in re.findall(r'case "([^"]+)"', m.group(1)):
            if name in ("help", "version", "--help", "-h", "--version", "-V"):
                continue
            out.add(name)
    return out


def go_positionals(chunk):
    """从 fs.NArg()/fs.Arg(i) 推断位置参数数量（用于报告，不判定名字）。"""
    idx = set()
    for m in re.finditer(r"fs\.Arg\((\d+)\)", chunk):
        idx.add(int(m.group(1)))
    checks = []
    for m in re.finditer(r"fs\.NArg\(\)\s*(>=|>|==|!=|<=|<)\s*(\d+)", chunk):
        checks.append((m.group(1), int(m.group(2))))
    return sorted(idx), checks


def go_positional_count(pos):
    idx, checks = pos
    candidates = [max(idx) + 1] if idx else []
    for op, n in checks:
        # `NArg() > 1` 表示最多 1 个位置参数；`!= 2`/`== 2`/`>= 2` 表示 2 个。
        if op in (">", ">=", "==", "!=", "<="):
            candidates.append(n)
        elif op == "<":
            candidates.append(max(0, n - 1))
    return max(candidates) if candidates else 0


# ---- 对比 ----

def compare(rust_top, rust_app, go_sets, go_switch):
    # 命令入口：FlagSet 名单 + 顶层 switch（后者覆盖没有 flag 的命令，如 mcp）。
    go_top = {name for name in go_sets if not name.startswith("app ")} | go_switch
    rows, gaps = [], []
    for name, spec in rust_top.items():
        if name in target_na:
            rows.append((name, "➖", None))
            continue
        if name not in go_top:
            rows.append((name, "❌", None))
            gaps.append({"command": name, "kind": "missing-command"})
            continue
        rows.append((name, "✅", spec))
        gaps.extend(compare_flags(name, spec, go_sets.get(name)))
    app_rows = []
    for name, spec in rust_app.items():
        set_name = "app " + name
        if set_name not in go_sets:
            app_rows.append((name, "❌", None))
            gaps.append({"command": set_name, "kind": "missing-command"})
            continue
        app_rows.append((name, "✅", spec))
        gaps.extend(compare_flags(set_name, spec, go_sets.get(set_name)))
    return rows, app_rows, gaps


# Go 位置参数的扩展：写明理由，不算计数不一致。
positional_extra = {
    "clean": "Go 扩展：clean 可指定仓库目录（rust 只清理共享缓存）",
}


def compare_flags(command, spec, go):
    if not go:
        return []
    gaps = []
    rflags, gflags = spec["flags"], go["flags"]
    rust_pos = [p for p in spec["positionals"] if not p["last"]]
    go_pos = go_positional_count(go["positionals"])
    if command in positional_extra:
        gaps.append({"command": command, "kind": "na-positional",
                     "reason": positional_extra[command]})
    elif len(rust_pos) != go_pos:
        gaps.append({
            "command": command, "kind": "positional-count",
            "rust": len(rust_pos), "go": go_pos,
            "names": ", ".join(p["name"] for p in rust_pos) or "（无）",
        })
    for name in sorted(rflags):
        r = rflags[name]
        if (command, name) in flag_na:
            gaps.append({"command": command, "kind": "na-flag", "flag": name,
                         "reason": flag_na[(command, name)]})
            continue
        g = gflags.get(name)
        if g is None:
            gaps.append({"command": command, "kind": "missing-flag", "flag": name})
            continue
        if r["default"] is not None and g["default"] is not None and r["default"] != g["default"]:
            gaps.append({
                "command": command, "kind": "default",
                "flag": name, "rust": r["default"], "go": g["default"],
            })
    for name in sorted(set(gflags) - set(rflags)):
        g = gflags[name]
        if g.get("alias_of"):
            continue
        if name in extra_na.get(command, {}):
            gaps.append({"command": command, "kind": "na-extra", "flag": name,
                         "reason": extra_na[command][name]})
        else:
            gaps.append({"command": command, "kind": "go-extra", "flag": name})
    return gaps


# 目标模型不适用：Go 产物是纯 Go 包，没有 Rust 绑定层/原位替换。
target_na = {
    "refresh": "Go 无生成绑定层；重新 bridge 即可",
}

# 单个 rust 参数在 Go 目标上不适用：写明理由，不再算缺口。
flag_na = {
    ("bridge", "allocator"): "Go 目标不生成 Rust 绑定层，没有分配器选择",
    ("bridge", "as-json"): "Go 目标没有泛型绑定层，类型参数留在原语言",
    ("package", "name"): "Go 的 package 是宿主安装，不产出注册表包名",
    ("package", "version"): "Go 的 package 不产出注册表版本",
    ("package", "out"): "Go 的 package 用 --target 指定宿主目录",
    ("package", "fallback"): "Go 的 package 不产出 npm 布局，无 fallback 入口",
    ("package", "bin"): "Go 的 package 不产出 CLI npm 包",
    ("package", "original"): "Go 的 package 不产出 CLI npm 包",
}

# Go 扩展参数：有意差异，写明理由，不算“未登记”。
extra_na = {
    # Go 已经实现到 rust-anything 5.1.0：对着更早的检出（5.0.1）跑时，下面是 Go 侧多出来的
    # 参数，不是未登记扩展。哪个基准对应哪一组数字见 ALIGNMENT_BASE.md。
    "go": {
        "min-cases": "Go 已实现 5.1.0 的 --min-cases；对照 5.0.1 时 rust 还没有它",
    },
    "gate": {
        "accept-known-diffs": "Go 已实现 5.1.0 的接受判断；对照 5.0.1 时 rust 还没有它",
        "accept-smaller-recording": "Go 已实现 5.1.0 的接受判断；对照 5.0.1 时 rust 还没有它",
        "json-events": "Go 已实现 5.1.0 的逐条事件输出；对照 5.0.1 时 rust 还没有它",
    },
    "record": {
        "messages": "Go 已实现后续版本的 --messages；对照 5.1.0 基线是扩展",
        "no-messages": "Go 已实现后续版本的 --no-messages；对照 5.1.0 基线是扩展",
        "runs": "Go 扩展：录制稳定性（两次运行去噪）",
        "allow-large-tolerance": "Go 已实现 5.1.0 的容差界；对照 5.0.1 时 rust 还没有它",
        "timeout": "Go 扩展：每次驱动运行的超时",
        "python": "Go 扩展：覆盖宿主运行时路径",
        "java": "Go 扩展：覆盖宿主运行时路径",
        "javac": "Go 扩展：覆盖宿主运行时路径",
        "node": "Go 扩展：覆盖宿主运行时路径",
        "ruby": "Go 扩展：覆盖宿主运行时路径",
        "clang": "Go 扩展：覆盖宿主运行时路径",
        "php": "Go 扩展：覆盖宿主运行时路径",
        "pwsh": "Go 扩展：覆盖宿主运行时路径",
        "kotlin": "Go 扩展：覆盖宿主运行时路径",
        "dotnet": "Go 扩展：覆盖宿主运行时路径",
        "swiftc": "Go 扩展：Swift 编译器路径（5.1.0 基线没有 Swift 录制参数）",
    },
    "fuzz": {
        "generator": "Go 已实现后续版本的 --generator；对照 5.1.0 基线是扩展",
        "python": "Go 扩展：覆盖宿主运行时路径",
        "java": "Go 扩展：覆盖宿主运行时路径",
        "javac": "Go 扩展：覆盖宿主运行时路径",
        "node": "Go 扩展：覆盖宿主运行时路径",
        "ruby": "Go 扩展：覆盖宿主运行时路径",
    },
    "bench": {
        "dotnet": "Go 扩展：C# 原程序的 dotnet 路径",
        "python": "Go 扩展：覆盖宿主运行时路径",
        "java": "Go 扩展：覆盖宿主运行时路径",
        "javac": "Go 扩展：覆盖宿主运行时路径",
        "node": "Go 扩展：覆盖宿主运行时路径",
        "ruby": "Go 扩展：覆盖宿主运行时路径",
    },
    "package": {
        "target": "Go 扩展：package 的宿主安装目录（语义与 rust 的产包不同）",
        "into": "Go 扩展：--target 的别名",
        "python": "Go 扩展：覆盖宿主运行时路径",
        "java": "Go 扩展：覆盖宿主运行时路径",
        "javac": "Go 扩展：覆盖宿主运行时路径",
        "node": "Go 扩展：覆盖宿主运行时路径",
        "jna": "Go 扩展：JNA jar 路径",
        "ffi-node-modules": "Go 扩展：ffi-napi/ref-napi 所在 node_modules",
    },
    "bridge": {
        "lang": "Go 扩展：目标语言选择（Go 插件集不同）",
        "end-state": "Go 已实现 5.1.0 的 --end-state；对照 5.0.1 时 rust 还没有它",
        "package": "Go 扩展：Go 包名（--name 的别名）",
        "units": "Go 扩展：一次 bridge 多个 unit（rust 用多次 bridge）",
    },
    "build": {
        "kind": "Go 扩展：c-shared/wasm 构建类型",
        "json": "Go 扩展：机器可读输出",
    },
    "diff": {
        "error-messages": "Go 扩展：同时比较完整错误消息",
        "allow-large-tolerance": "Go 已实现 5.1.0 的容差界；对照 5.0.1 时 rust 还没有它",
    },
    "profile": {
        "timeout": "Go 扩展：workload 超时秒数",
    },
    "report": {
        "no-diff": "Go 扩展：跳过 diff",
    },
    "shadow": {
        "force": "Go 扩展：覆盖已有输出文件",
        "json": "Go 扩展：机器可读输出",
    },
    "app record": {
        "allow-large-tolerance": "Go 已实现后续版本的容差界；对照 5.1.0 基线是扩展",
        "no-docs": "Go 扩展：不扫描 README/docs 示例",
        "pin-clock": "Go 扩展：固定 Python/Node CLI 的时钟与随机种子",
        "no-pin-clock": "Go 扩展：清除已保存的 --pin-clock",
    },
    "setup": {
        "repo": "Go 扩展：项目本地配置目录",
    },
    "obligations": {
        "evidence": "Go 扩展：证据子模式（与 rust 的 --evidence 对应；解析器未把它认成 Rust 参数）",
    },
    "app front-door": {
        "force": "Go 扩展：覆盖已有 go/app/main.go",
        "command": "Go 已实现后续版本的 --command；对照 5.1.0 基线是扩展",
    },
}


def render(rust_top, rust_app, go_sets, go_switch):
    rows, app_rows, gaps = compare(rust_top, rust_app, go_sets, go_switch)
    out = [
        "# CLI 契约 Parity",
        "",
        "由 `scripts/cli_parity.py` 解析 rust-anything 的 clap 定义和 golang-anything 的 "
        "`flag.NewFlagSet` 注册生成。只读 rust-anything；所有输出写入 golang-anything。",
        "",
        "状态：✅ 已对齐；🟡 有差距（见“参数差距”）；❌ 缺失；➖ 目标模型不适用。",
        "",
        "## 顶层命令",
        "",
        "| rust-anything | golang-anything | 缺失参数 |",
        "| --- | --- | ---: |",
    ]
    for name, status, spec in rows:
        n = sum(1 for g in gaps if g["command"] == name and g["kind"] in ("missing-flag", "default", "positional-count"))
        out.append("| `%s` | %s | %s |" % (name, status, "—" if status in ("➖", "❌") else n))
    out += [
        "",
        "## app 子命令",
        "",
        "| rust-anything | golang-anything | 缺失参数 |",
        "| --- | --- | ---: |",
    ]
    for name, status, spec in app_rows:
        cmd = "app " + name
        n = sum(1 for g in gaps if g["command"] == cmd and g["kind"] in ("missing-flag", "default", "positional-count"))
        out.append("| `app %s` | %s | %s |" % (name, status, "—" if status in ("➖", "❌") else n))
    out += ["", "## 参数差距", ""]
    if not gaps:
        out.append("无。")
    else:
        by_cmd = {}
        for g in gaps:
            by_cmd.setdefault(g["command"], []).append(g)
        for cmd in sorted(by_cmd):
            out.append("### `%s`" % cmd)
            out.append("")
            out.append("| 项 | 差距 |")
            out.append("| --- | --- |")
            for g in by_cmd[cmd]:
                if g["kind"] == "missing-flag":
                    out.append("| `--%s` | rust 有，golang 没有 |" % g["flag"])
                elif g["kind"] == "default":
                    out.append("| `--%s` 默认值 | rust `%s` / golang `%s` |" % (
                        g["flag"], g["rust"], g["go"]))
                elif g["kind"] == "positional-count":
                    out.append("| 位置参数 | rust %d 个（%s）/ golang 推断 %d 个 |" % (
                        g["rust"], g["names"], g["go"]))
                elif g["kind"] == "na-positional":
                    out.append("| 位置参数 | 🟢 %s |" % g["reason"])
                elif g["kind"] == "go-extra":
                    out.append("| `--%s` | Go 扩展（rust 没有；需登记为有意差异） |" % g["flag"])
                elif g["kind"] == "na-flag":
                    out.append("| `--%s` | ➖ %s |" % (g["flag"], g["reason"]))
                elif g["kind"] == "na-extra":
                    out.append("| `--%s` | 🟢 %s |" % (g["flag"], g["reason"]))
                elif g["kind"] == "missing-command":
                    out.append("| 命令 | rust 有，golang 没有 |")
            out.append("")
    missing_cmd = [g["command"] for g in gaps if g["kind"] == "missing-command"]
    missing_flag = [g for g in gaps if g["kind"] == "missing-flag"]
    defaults = [g for g in gaps if g["kind"] == "default"]
    positionals = [g for g in gaps if g["kind"] == "positional-count"]
    extras = [g for g in gaps if g["kind"] == "go-extra"]
    na_flags = [g for g in gaps if g["kind"] in ("na-flag", "na-extra")]
    out += [
        "## 结论",
        "",
        "缺失命令：%d 个；目标模型不适用（命令）：%d 个；缺失参数：%d 个；"
        "默认值不一致：%d 个；位置参数数量不一致：%d 个；未登记的 Go 扩展参数：%d 个；"
        "已登记的差异参数：%d 个。" % (
            len(missing_cmd), len(target_na), len(missing_flag), len(defaults),
            len(positionals), len(extras), len(na_flags)),
        "",
    ]
    for name, reason in target_na.items():
        out.append("- 不适用：`%s` — %s" % (name, reason))
    return "\n".join(out) + "\n", gaps


def missing_reference():
    """没有 rust-anything 参考检出时说清怎么办，而不是抛栈。"""
    reason = (
        "找不到 rust-anything 参考检出：%s/src/main.rs。把 golang-anything 放在参考检出旁边"
        "（父目录就是 rust-anything），或设置 RUST_ANYTHING_ROOT；对照的版本见 ALIGNMENT_BASE.md。"
        % RUST_ROOT
    )
    if "--json" in sys.argv:
        print(json.dumps({"skipped": True, "reason": reason}, ensure_ascii=False))
    else:
        print(reason)
    return 2


def main():
    if not RUST.exists():
        return missing_reference()
    rust_top, rust_app = rust_commands()
    go_sets = go_commands()
    go_switch = go_switch_commands()
    text, gaps = render(rust_top, rust_app, go_sets, go_switch)
    counts = {
        "commands": len(rust_top) + len(rust_app),
        "missing_commands": sum(1 for g in gaps if g["kind"] == "missing-command"),
        "missing_flags": sum(1 for g in gaps if g["kind"] == "missing-flag"),
        "default_mismatches": sum(1 for g in gaps if g["kind"] == "default"),
        "positional_mismatches": sum(1 for g in gaps if g["kind"] == "positional-count"),
        "go_extras": sum(1 for g in gaps if g["kind"] == "go-extra"),
    }
    commands = list(rust_top) + ["app " + n for n in rust_app]
    if "--json" in sys.argv:
        print(json.dumps({"counts": counts, "commands": commands, "gaps": gaps},
                         ensure_ascii=False, indent=2))
        return 0
    if "--check" in sys.argv:
        if not DOC.exists() or DOC.read_text(encoding="utf-8") != text:
            print("CLI_PARITY.md 与静态解析不一致；运行 python3 scripts/cli_parity.py")
            return 1
    else:
        DOC.write_text(text, encoding="utf-8")
    print(json.dumps(counts, ensure_ascii=False))
    real = (counts["missing_commands"] or counts["missing_flags"]
            or counts["default_mismatches"] or counts["positional_mismatches"])
    # 造一个已知缺口：--check 与 --strict 都必须失败，不能只看文档是否同步。
    if real and ("--check" in sys.argv or "--strict" in sys.argv):
        print("CLI 契约仍有缺口：缺失命令 %d、缺失参数 %d、默认值 %d、位置参数 %d" % (
            counts["missing_commands"], counts["missing_flags"],
            counts["default_mismatches"], counts["positional_mismatches"]))
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
