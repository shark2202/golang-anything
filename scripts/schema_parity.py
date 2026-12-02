#!/usr/bin/env python3
"""对比 rust-anything 的 JSON 输出结构与 golang-anything 的 checked-in schema。

只做顶层字段：rust 的 serde 结构 => Go 的 internal/schema/schemas/*.json。
Go 扩展字段必须在 EXTENSIONS 里登记理由；rust 的字段缺失、或必选/可选不一致都会失败。

用法：
    python3 scripts/schema_parity.py            # 重新生成 SCHEMA_PARITY.md
    python3 scripts/schema_parity.py --check    # 文档与代码不一致时退出 1
    python3 scripts/schema_parity.py --json
    python3 scripts/schema_parity.py --strict   # 有真实缺口时退出 1
"""
from pathlib import Path
import json
import os
import re
import sys

ROOT = Path(__file__).resolve().parents[1]
RUST_ROOT = Path(os.environ.get("RUST_ANYTHING_ROOT", ROOT.parent))
SCHEMAS = ROOT / "internal" / "schema" / "schemas"
DOC = ROOT / "SCHEMA_PARITY.md"

# contract -> (rust 文件, struct, Go 扩展字段及理由)
CONTRACTS = {
    "analyze": ("src/analyze.rs", "Report", {
        "target": "Go 扩展：目标语言",
        "root": "Go 扩展：仓库根",
        "file_units": "Go 扩展：逐文件兼容视图",
    }),
    "diff": ("src/harness.rs", "DiffOutcome", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "skipped": "Go 扩展：跳过计数",
        "sourceChanged": "Go 扩展：原程序指纹变化",
        "coverage": "Go 扩展：原程序行覆盖",
        "output": "Go 扩展：文本输出",
    }),
    "gate": ("src/gate.rs", "GateOutcome", {}),
    "app-record": ("src/app.rs", "RecordOutcome", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "repo": "Go 扩展：仓库根（rust 用 dir）",
        "name": "Go 扩展：应用名",
        "config": "Go 扩展：录制配置路径",
        "cases_file": "Go 扩展：用例文件路径",
    }),
    "app-replay": ("src/app.rs", "ReplayOutcome", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "repo": "Go 扩展：仓库根",
        "command": "Go 扩展：回放命令（rust 用 build）",
        "cases": "Go 扩展：用例数（rust 用 total）",
        "failed": "Go 扩展：失败数",
        "rows": "Go 扩展：逐用例结果",
    }),
    "app-drift": ("src/drift.rs", "DriftOutcome", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "original_changed": "Go 扩展：原程序是否变化",
        "build_failed": "Go 扩展：构建是否失败",
        "original": "Go 扩展：原程序的回放结果",
        "build_result": "Go 扩展：Go 构建的回放结果（rust 的 build 是命令数组）",
    }),
    "app-front-door": ("src/front_door.rs", "FrontDoorOutcome", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "repo": "Go 扩展：仓库根（rust 用 dir）",
        "main": "Go 扩展：生成的入口文件",
    }),
    "app-wire": ("src/front_door.rs", "WireOutcome", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "repo": "Go 扩展：仓库根（rust 用 crate_dir）",
        "wired": "Go 扩展：生成的分发文件",
        "handlers": "Go 扩展：单元适配器列表",
        "scaffold": "Go 扩展：仍有 glue 回退（rust 用 glue_pending）",
        "binary": "Go 扩展：构建出的二进制",
    }),
    "app-lift": ("src/lift.rs", "LiftOutcome", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "repo": "Go 扩展：仓库根",
        "cases": "Go 扩展：用例数",
        "passed": "Go 扩展：通过数",
        "fallback": "Go 扩展：回退数",
        "handlers": "Go 扩展：已接线路由/命令数",
        "scaffold": "Go 扩展：仍有 glue 回退",
        "strictPassed": "Go 扩展：严格回放是否通过",
        "pure": "Go 扩展：是否纯 Go（rust 用 lifted）",
        "report": "Go 扩展：报告路径",
    }),
    "app-shadow": ("src/app_shadow.rs", "ShadowOutcome", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "repo": "Go 扩展：仓库根",
        "listen": "Go 扩展：代理监听端口",
        "effects": "Go 扩展：构建侧副作用数",
        "mismatch_file": "Go 扩展：--keep 的 inputs 文件（rust 用 inputs）",
    }),
}


# ---- rust 词法：跳过注释/字符串 ----

def scan(text, i):
    n = len(text)
    while i < n:
        if text.startswith("//", i):
            j = text.find("\n", i)
            i = n if j < 0 else j + 1
            continue
        if text.startswith("/*", i):
            j = text.find("*/", i + 2)
            i = n if j < 0 else j + 2
            continue
        if text.startswith('r#"', i):
            j = text.find('"#', i + 3)
            i = n if j < 0 else j + 2
            continue
        if text.startswith('r"', i):
            j = text.find('"', i + 2)
            i = n if j < 0 else j + 1
            continue
        return i
    return i


def skip_single(text, i):
    """跳过字符字面量；Rust 的生命周期 'a 不是字符字面量。"""
    if i + 2 < len(text) and text[i + 1] != "\\" and text[i + 2] == "'":
        return i + 3
    if i + 2 < len(text) and text[i + 1] == "\\":
        j = text.find("'", i + 2)
        if 0 < j - i <= 12:
            return j + 1
    return i + 1


def skip_string(text, i):
    q = text[i]
    i += 1
    while i < len(text):
        if text[i] == "\\":
            i += 2
            continue
        if text[i] == q:
            return i + 1
        i += 1
    return i


def match_pair(text, open_index):
    opener = text[open_index]
    closer = {"{": "}", "(": ")", "[": "]"}[opener]
    depth, i = 0, open_index
    while i < len(text):
        i = scan(text, i)
        if i >= len(text):
            break
        c = text[i]
        if c == '"':
            i = skip_string(text, i)
            continue
        if c == "'":
            i = skip_single(text, i)
            continue
        if c == opener:
            depth += 1
        elif c == closer:
            depth -= 1
            if depth == 0:
                return i
        i += 1
    raise ValueError("unbalanced %s" % opener)


def split_top(text, sep):
    out, start, depth, i = [], 0, 0, 0
    while i < len(text):
        i = scan(text, i)
        if i >= len(text):
            break
        c = text[i]
        if c == '"':
            i = skip_string(text, i)
            continue
        if c == "'":
            i = skip_single(text, i)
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


def snake_to(name, style):
    if style == "camelCase":
        head, *rest = name.split("_")
        return head + "".join(w[:1].upper() + w[1:] for w in rest)
    if style == "PascalCase":
        return "".join(w[:1].upper() + w[1:] for w in name.split("_"))
    if style == "kebab-case":
        return name.replace("_", "-")
    if style == "SCREAMING_SNAKE_CASE":
        return name.upper()
    return name


ATTR = re.compile(r"#\[serde\((.*?)\)\]", re.S)


def rust_struct(path, name):
    text = path.read_text(encoding="utf-8")
    m = re.search(r"pub\s+struct\s+%s\b[^{]*\{" % re.escape(name), text)
    if not m:
        return None
    open_at = m.end() - 1
    body = text[open_at + 1:match_pair(text, open_at)]
    # 结构体级 rename_all（在 struct 声明前一行附近找）。
    head = text[max(0, m.start() - 400):m.start()]
    rename_all = None
    for a in ATTR.findall(head):
        rm = re.search(r'rename_all\s*=\s*"([^"]+)"', a)
        if rm:
            rename_all = rm.group(1)
    keys, required, optional, flattened = [], set(), set(), []
    for item in split_top(body, ","):
        fm = re.search(r"(?m)^\s*(?:pub\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([^\n]+)", item)
        if not fm:
            continue
        field = fm.group(1)
        attrs = " ".join(ATTR.findall(item))
        if re.search(r"\b(skip|skip_serializing)\b", attrs) and "skip_serializing_if" not in attrs:
            continue
        if "flatten" in attrs:
            flattened.append(field)
            continue
        key = field
        rn = re.search(r'rename\s*=\s*"([^"]+)"', attrs)
        if rn:
            key = rn.group(1)
        elif rename_all:
            key = snake_to(field, rename_all)
        keys.append(key)
        if "skip_serializing_if" in attrs or re.search(r"\bdefault\b", attrs):
            optional.add(key)
        else:
            required.add(key)
    return {"keys": keys, "required": required, "optional": optional, "flatten": flattened}


# contract -> (go 文件, struct, rust 字段之外的 Go 扩展及理由)；用于还没有
# checked-in JSON schema、但 JSON 形状已按 rust 对齐的命令。
STRUCT_CONTRACTS = {
    "bench": ("internal/gotarget/bench.go", "BenchRow", {
        "origCalls": "Go 扩展：原程序调用次数",
        "origTotalNs": "Go 扩展：原程序总耗时",
        "goCalls": "Go 扩展：Go 端口调用次数",
        "goTotalNs": "Go 扩展：Go 端口总耗时",
    }, "src/harness.rs", "BenchRow"),
    "fuzz": ("internal/gotarget/fuzz.go", "FuzzResult", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "round_details": "Go 扩展：每轮 seed/计数",
    }, "src/fuzz.rs", "FuzzOutcome"),
    "doctor": ("internal/cli/cli.go", "doctorReport", {}, "src/doctor.rs", "Report"),
    "setup": ("internal/setup/setup.go", "Report", {
        "schema": "Go 扩展：版本化 schema 前缀",
        "repo": "Go 扩展：项目目录",
        "results": "Go 扩展：逐 agent 结果",
        "changed": "Go 扩展：是否有写入",
    }, "src/setup.rs", "Report"),
    "rules": ("internal/gotarget/rules.go", "PortRules", {
        "path": "Go 扩展：规则文件路径（rust 用 file）",
    }, "src/rules.rs", "RulesOutcome"),
}

# 语义不同、暂不逐字段比较的命令：写明理由，避免假装已对齐。
NA_CONTRACTS = {
    "profile": "Go 的 profile 输出是独立形状（hot 字段与 rust Hot 不同）",
    "report": "Go report 的 functions 是数量、markdown/svg 是内容；rust 是函数名/路径",
    "map": "Go map 输出 analyze.Ports；rust 是 PORT_MAP 生成器，字段不同",
    "package": "Go package 是宿主安装；rust 是 npm/PyPI/CLI 布局，字段语义不同",
}

# 单个字段在 Go 目标上没有对应概念：写明理由后不算缺口，但必须出现在生成的文档里
# （与 NA_CONTRACTS 一样，是登记过的差异，不是隐藏）。
FIELD_NA = {
    "diff": {
        "untyped_errors": "Go 的录制只保存错误文本，类别由文本前缀推导（errType），没有“没有类别”的录制，恒为 0",
        "legacy_cases": "Go 的录制格式从不保存调用后状态，没有“旧录制”这一档，diff 一直按返回值比较",
        "not_rerun": "Go 目标没有 C 源语言，也没有“原程序崩溃、端口不跑”的用例",
        "batches": "Go 的 --batch 生成多个端口，没有绑定层的自定义 batch 索引检查",
    },
}


def split_na(contract, keys):
    """把登记的“目标不适用”字段从缺口里拿出来，单独返回。"""
    na = FIELD_NA.get(contract, {})
    kept = [k for k in keys if k not in na]
    return kept, na


def na_for(contract, rust_keys):
    return {k: why for k, why in FIELD_NA.get(contract, {}).items() if k in rust_keys}


def go_struct(path, name):
    text = path.read_text(encoding="utf-8")
    m = re.search(r"type\s+%s\s+struct\s*\{" % re.escape(name), text)
    if not m:
        return None
    open_at = m.end() - 1
    body = text[open_at + 1:match_pair(text, open_at)]
    keys, optional = [], set()
    for line in body.splitlines():
        fm = re.match(r'\s*([A-Z][A-Za-z0-9_]*)\s+[^\n]*`json:"([^"]+)"`', line)
        if not fm:
            continue
        tag = fm.group(2)
        if tag == "-":
            continue
        key = tag.split(",")[0]
        keys.append(key)
        if "omitempty" in tag:
            optional.add(key)
    return {"keys": keys, "required": set(keys) - optional, "optional": optional}


def struct_parity():
    rows, gaps = [], []
    for contract, (go_rel, go_name, extensions, rust_rel, rust_name) in STRUCT_CONTRACTS.items():
        rust = rust_struct(RUST_ROOT / rust_rel, rust_name)
        go = go_struct(ROOT / go_rel, go_name)
        if rust is None or go is None:
            gaps.append({"contract": contract, "kind": "struct-not-found"})
            continue
        missing, _ = split_na(contract, [k for k in rust["keys"] if k not in go["keys"]])
        not_required, _ = split_na(
            contract, sorted(k for k in rust["required"] if k not in go["required"]))
        optional_but_required, _ = split_na(
            contract, sorted(k for k in rust["optional"] if k in go["required"]))
        extras = [k for k in go["keys"] if k not in rust["keys"] and k not in extensions]
        rows.append({"contract": contract, "rust": len(rust["keys"]), "go": len(go["keys"]),
                     "missing": missing, "not_required": not_required,
                     "optional_but_required": optional_but_required, "extras": extras,
                     "na": na_for(contract, rust["keys"])})
        for k in missing:
            gaps.append({"contract": contract, "kind": "missing-key", "key": k})
        for k in not_required:
            gaps.append({"contract": contract, "kind": "not-required", "key": k})
        for k in optional_but_required:
            gaps.append({"contract": contract, "kind": "optional-required", "key": k})
        for k in extras:
            gaps.append({"contract": contract, "kind": "unregistered-extra", "key": k})
    return rows, gaps



def go_schema(name):
    path = SCHEMAS / (name + ".json")
    doc = json.loads(path.read_text(encoding="utf-8"))
    return doc.get("properties", {}), set(doc.get("required", []))


def main():
    if not (RUST_ROOT / "src").is_dir():
        reason = (
            "找不到 rust-anything 参考检出：%s/src。把 golang-anything 放在参考检出旁边"
            "（父目录就是 rust-anything），或设置 RUST_ANYTHING_ROOT；对照的版本见 ALIGNMENT_BASE.md。"
            % RUST_ROOT
        )
        if "--json" in sys.argv:
            print(json.dumps({"skipped": True, "reason": reason}, ensure_ascii=False))
        else:
            print(reason)
        return 2
    rows = []
    gaps = []
    for contract, (rel, struct, extensions) in CONTRACTS.items():
        rust = rust_struct(RUST_ROOT / rel, struct)
        if rust is None:
            gaps.append({"contract": contract, "kind": "struct-not-found", "struct": struct})
            continue
        props, required = go_schema(contract)
        missing, _ = split_na(contract, [k for k in rust["keys"] if k not in props])
        not_required, _ = split_na(
            contract, sorted(k for k in rust["required"] if k not in required))
        optional_but_required, _ = split_na(
            contract, sorted(k for k in rust["optional"] if k in required))
        extras = [k for k in props if k not in rust["keys"] and k not in extensions]
        rows.append({
            "contract": contract, "struct": struct, "rust": len(rust["keys"]),
            "go": len(props), "missing": missing, "not_required": not_required,
            "optional_but_required": optional_but_required, "extras": extras,
            "flattened": rust["flatten"],
            "na": na_for(contract, rust["keys"]),
        })
        for k in missing:
            gaps.append({"contract": contract, "kind": "missing-key", "key": k})
        for k in not_required:
            gaps.append({"contract": contract, "kind": "not-required", "key": k})
        for k in optional_but_required:
            gaps.append({"contract": contract, "kind": "optional-required", "key": k})
        for k in extras:
            gaps.append({"contract": contract, "kind": "unregistered-extra", "key": k})

    struct_rows, struct_gaps = struct_parity()
    gaps.extend(struct_gaps)

    out = [
        "# JSON Schema Parity",
        "",
        "由 `scripts/schema_parity.py` 解析 rust-anything 的 serde 结构与 "
        "`internal/schema/schemas/*.json`（以及尚未有 schema 的 Go struct）生成。"
        "只比较顶层字段；Go 扩展必须是登记过的。",
        "",
        "| 契约 | rust 字段 | Go 字段 | 缺失 | 应为必选 | 应为可选 | 未登记扩展 |",
        "| --- | ---: | ---: | --- | --- | --- | --- |",
    ]
    for r in rows:
        out.append("| `%s` | %d | %d | %s | %s | %s | %s |" % (
            r["contract"], r["rust"], r["go"],
            ", ".join("`%s`" % k for k in r["missing"]) or "—",
            ", ".join("`%s`" % k for k in r["not_required"]) or "—",
            ", ".join("`%s`" % k for k in r["optional_but_required"]) or "—",
            ", ".join("`%s`" % k for k in r["extras"]) or "—"))
    out.append("")
    if struct_rows:
        out += ["## 无 schema 的 Go struct", "",
                "| 契约 | rust 字段 | Go 字段 | 缺失 | 应为必选 | 应为可选 | 未登记扩展 |",
                "| --- | ---: | ---: | --- | --- | --- | --- |"]
        for r in struct_rows:
            out.append("| `%s` | %d | %d | %s | %s | %s | %s |" % (
                r["contract"], r["rust"], r["go"],
                ", ".join("`%s`" % k for k in r["missing"]) or "—",
                ", ".join("`%s`" % k for k in r["not_required"]) or "—",
                ", ".join("`%s`" % k for k in r["optional_but_required"]) or "—",
                ", ".join("`%s`" % k for k in r["extras"]) or "—"))
        out.append("")
    for contract, (_, _, extensions) in CONTRACTS.items():
        if extensions:
            out.append("**`%s` 的 Go 扩展**：" % contract)
            for k, why in extensions.items():
                out.append("- `%s`：%s" % (k, why))
            out.append("")
    for contract, (_, _, extensions, _, _) in STRUCT_CONTRACTS.items():
        if extensions:
            out.append("**`%s` 的 Go 扩展**：" % contract)
            for k, why in extensions.items():
                out.append("- `%s`：%s" % (k, why))
            out.append("")
    field_na = [(r["contract"], k, why) for r in rows + struct_rows for k, why in r.get("na", {}).items()]
    if field_na:
        out += ["## 目标不适用的字段", "",
                "| 契约 | 字段 | 原因 |", "| --- | --- | --- |"]
        for contract, key, why in field_na:
            out.append("| `%s` | `%s` | %s |" % (contract, key, why))
        out.append("")
    if NA_CONTRACTS:
        out += ["## 语义不同、暂不逐字段比较", "",
                "| 契约 | 原因 |", "| --- | --- |"]
        for contract, why in NA_CONTRACTS.items():
            out.append("| `%s` | %s |" % (contract, why))
        out.append("")
    out += ["## 结论", "",
            "缺口：%d 个；契约：%d 个。" % (
                len([g for g in gaps if g["kind"] != "struct-not-found"]),
                len(rows) + len(struct_rows)), ""]
    text = "\n".join(out)
    strict = "--strict" in sys.argv
    if "--json" in sys.argv:
        print(json.dumps({"schemas": rows + struct_rows, "na": NA_CONTRACTS, "gaps": gaps},
                         ensure_ascii=False, indent=2))
        return 0 if not strict or not gaps else 1
    if "--check" in sys.argv:
        if not DOC.exists() or DOC.read_text(encoding="utf-8") != text:
            print("SCHEMA_PARITY.md 与静态解析不一致；运行 python3 scripts/schema_parity.py")
            return 1
        if gaps:
            print("JSON 契约仍有缺口：%d 个；见 SCHEMA_PARITY.md" % len(gaps))
            return 1
    else:
        DOC.write_text(text, encoding="utf-8")
    print("schema gaps=%d contracts=%d" % (len(gaps), len(rows) + len(struct_rows)))
    for g in gaps:
        print("  %(contract)s %(kind)s %(key)s" % {"key": g.get("key", ""), **g})
    return 0 if not strict or not gaps else 1


if __name__ == "__main__":
    raise SystemExit(main())
