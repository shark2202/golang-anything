#!/usr/bin/env python3
"""对比 rust-anything 与 golang-anything 的 CLI 命令清单（静态解析，不运行）。"""
from pathlib import Path
import os, re, sys

ROOT = Path(__file__).resolve().parents[1]
RUST_ROOT = Path(os.environ.get("RUST_ANYTHING_ROOT", ROOT.parent))
RUST = RUST_ROOT / "src" / "main.rs"
GO = ROOT / "internal" / "cli" / "cli.go"

def kebab(name):
    return re.sub(r"(?<!^)(?=[A-Z])", "-", name).lower()

def rust_commands():
    text = RUST.read_text(encoding="utf-8")
    def enum(name):
        m = re.search(r"enum " + name + r"\s*\{(.*?)\n\}", text, re.S)
        if not m:
            raise SystemExit(f"missing enum {name} in {RUST}")
        return [kebab(x) for x in re.findall(r"\n    ([A-Z][A-Za-z0-9_]*)", m.group(1))]
    return enum("Cmd"), enum("AppCmd")

def go_commands():
    text = GO.read_text(encoding="utf-8")
    def switch(fn):
        m = re.search(r"func " + fn + r"\([^)]*\)[^{]*\{(.*?)\n\}", text, re.S)
        if not m:
            return []
        return re.findall(r'case "([^"]+)"', m.group(1))
    return switch("Run"), switch("cmdApp")

rust_top, rust_app = rust_commands()
go_top, go_app = go_commands()
# 目标模型不适用：Go 产物是纯 Go 包，没有 Rust 绑定层/原位替换。
target_na = {
    "refresh": "Go 无生成绑定层；重新 bridge 即可",
}
# Go aliases/automatics
aliases = {"version": {"--version", "version"}, "help": {"help", "--help", "-h"}}
def has(go, name):
    return name in go or any(name in v for v in aliases.values() if name in aliases)

def table(rust, go, title):
    rows = []
    for name in rust:
        if title == "top" and name in target_na:
            rows.append((name, "➖"))
        else:
            rows.append((name, "✅" if has(go, name) else "❌"))
    extras = sorted(set(go) - set(rust))
    return rows, extras

top_rows, top_extra = table(rust_top, go_top, "top")
app_rows, app_extra = table(rust_app, go_app, "app")
missing = [n for n, ok in top_rows + app_rows if ok == "❌"]
na = [n for n, ok in top_rows + app_rows if ok == "➖"]

out = ["# CLI 静态 Parity\n", "由 `golang-anything/scripts/cli_parity.py` 解析 rust-anything 的 clap enum 和 golang-anything 的 CLI switch 生成。只读 rust-anything；所有输出写入 golang-anything。\n"]
out.append("## 顶层命令\n\n| rust-anything | golang-anything |\n| --- | --- |")
for n, ok in top_rows:
    out.append(f"| `{n}` | {ok} |")
if top_extra:
    out.append("\nGo 额外/别名：" + ", ".join(f"`{n}`" for n in top_extra))
out.append("\n## app 子命令\n\n| rust-anything | golang-anything |\n| --- | --- |")
for n, ok in app_rows:
    out.append(f"| `app {n}` | {ok} |")
if app_extra:
    out.append("\nGo 额外/别名：" + ", ".join(f"`{n}`" for n in app_extra))
out.append(f"\n## 结论\n\n缺失：{len(missing)} 个；目标模型不适用：{len(na)} 个。\n")
for n in missing:
    out.append(f"- 缺失：`{n}`" if n in dict(top_rows) else f"- 缺失：`app {n}`")
for n in na:
    out.append(f"- 不适用：`{n}` — {target_na[n]}")
text = "\n".join(out) + "\n"
path = ROOT / "CLI_PARITY.md"
if "--check" in sys.argv:
    if not path.exists() or path.read_text(encoding="utf-8") != text:
        print("CLI_PARITY.md 与静态解析不一致；运行 python3 scripts/cli_parity.py")
        raise SystemExit(1)
else:
    path.write_text(text, encoding="utf-8")
print(f"rust top={len(rust_top)} app={len(rust_app)}; missing={len(missing)}")
