#!/usr/bin/env python3
"""汇总 golang-anything 与 rust-anything 的对齐证据，并在漂移时失败。

检查：
  1. 生成文档与代码同步：CLI_PARITY.md、CLI_FLOWS.md、AST_CONTRACT.md；
  2. CLI 契约无缺口（命令、参数、默认值、未登记扩展）；
  3. AST 契约的真实缺口为 0；
  4. STATUS.md 有为每个 rust-anything 顶层命令记录状态；
  5. 已知过期说法：文档说某命令“缺少”，但 STATUS.md 已标为已验证/已测试。

用法：python3 scripts/alignment_check.py [--json] [--write]
"""
from pathlib import Path
import json
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
SCRIPTS = ROOT / "scripts"


def run(args):
    p = subprocess.run([sys.executable] + args, cwd=str(ROOT),
                       stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    return p.returncode, p.stdout.strip()


def cli_parity():
    code, out = run([str(SCRIPTS / "cli_parity.py"), "--json"])
    try:
        data = json.loads(out)
    except json.JSONDecodeError:
        return {"error": out}, False
    return data, code == 0


def ast_report():
    """现跑 ast_contract.py --json，而不是读 AST_CONTRACT.md 里的数字。"""
    code, out = run([str(SCRIPTS / "ast_contract.py"), "--json"])
    try:
        data = json.loads(out)
    except json.JSONDecodeError:
        return {"rc": code, "gap": None, "unmapped": [], "error": out}
    summary = data.get("summary", {})
    return {
        "rc": code,
        "gap": summary.get("gap"),
        "unmapped": data.get("unmapped_modules", []),
        "error": None,
    }


def status_commands():
    text = (ROOT / "STATUS.md").read_text(encoding="utf-8")
    rows = {}
    for m in re.finditer(r"(?m)^\|\s*`([^`]+)`\s*\|\s*([^|]+)\|", text):
        name, status = m.group(1).strip(), m.group(2).strip()
        if name.startswith("app "):
            rows[name] = status
        elif " " not in name:
            rows[name] = status
    return rows


def stale_claims(rows, parity_commands):
    """文档说“缺少 X”，但 STATUS 已把 X 标为已验证/已测试。"""
    findings = []
    for name in ("EVALUATION.md", "ALIGNMENT.md"):
        path = ROOT / name
        if not path.exists():
            continue
        text = path.read_text(encoding="utf-8")
        for m in re.finditer(r"缺少((?:\s*`[^`]+`[\s、，,和]*)+)", text):
            for cmd in re.findall(r"`([^`]+)`", m.group(1)):
                status = rows.get(cmd)
                if status and ("已验证" in status or "已测试" in status):
                    findings.append({
                        "file": name, "command": cmd, "status": status,
                        "text": m.group(0).strip(),
                    })
        # 旧文档把已实现的能力列为“未实现/仍是桩”。
        for m in re.finditer(r"`(enable|disable|package)`\s*(?:等)?[^。\n]{0,40}(?<!不再)(?<!不)(缺失|未实现|仍是桩)", text):
            cmd = m.group(1)
            status = rows.get(cmd)
            if status and ("已验证" in status or "已测试" in status):
                findings.append({
                    "file": name, "command": cmd, "status": status,
                    "text": m.group(0).strip(),
                })
    return findings


def main():
    checks = {}
    code, out = run([str(SCRIPTS / "cli_parity.py"), "--check"])
    checks["CLI_PARITY.md"] = {"passed": code == 0, "detail": out}
    code, out = run([str(SCRIPTS / "cli_flows.py"), "--check"])
    checks["CLI_FLOWS.md"] = {"passed": code == 0, "detail": out}
    code, out = run([str(SCRIPTS / "ast_contract.py"), "--check"])
    checks["AST_CONTRACT.md"] = {"passed": code == 0, "detail": out}
    code, out = run([str(SCRIPTS / "schema_parity.py"), "--check"])
    checks["SCHEMA_PARITY.md"] = {"passed": code == 0, "detail": out}

    parity, parity_ok = cli_parity()
    counts = parity.get("counts", {})
    command_list = parity.get("commands", [])
    code, out = run([str(SCRIPTS / "schema_parity.py"), "--json"])
    try:
        schema_report = json.loads(out)
    except json.JSONDecodeError:
        schema_report = {"gaps": [{"kind": "error"}]}
    schema_gaps = len(schema_report.get("gaps", []))
    ast = ast_report()
    gap = ast["gap"]
    rows = status_commands()
    missing_status = [c for c in command_list
                      if c not in rows and c not in ("refresh",) and not c.startswith("app ")]
    stale = stale_claims(rows, command_list)

    ok = all(c["passed"] for c in checks.values()) and parity_ok
    ok = ok and counts.get("missing_commands", 0) == 0
    ok = ok and counts.get("missing_flags", 0) == 0
    ok = ok and counts.get("default_mismatches", 0) == 0
    ok = ok and counts.get("positional_mismatches", 0) == 0
    ok = ok and counts.get("go_extras", 0) == 0
    ok = (ok and ast["rc"] == 0 and gap == 0 and not ast["unmapped"]
          and schema_gaps == 0 and not missing_status and not stale)

    report = {
        "schema": "golang-anything/alignment@1",
        "ok": ok,
        "generated_docs": checks,
        "cli": counts,
        "ast_gap": gap,
        "ast_unmapped": ast["unmapped"],
        "ast_rc": ast["rc"],
        "schema_gap": schema_gaps,
        "status_missing": missing_status,
        "stale_claims": stale,
    }
    if "--json" in sys.argv:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print("对齐检查：%s" % ("通过" if ok else "失败"))
        for name, c in checks.items():
            print("  %s：%s" % (name, "同步" if c["passed"] else c["detail"]))
        print("  CLI：缺失命令 %s，缺失参数 %s，默认值不一致 %s，未登记扩展 %s" % (
            counts.get("missing_commands"), counts.get("missing_flags"),
            counts.get("default_mismatches"), counts.get("go_extras")))
        print("  AST 真实缺口：%s；未映射模块：%s；rc=%s" % (
            gap, ", ".join(ast["unmapped"]) or "无", ast["rc"]))
        print("  JSON schema 缺口：%s" % schema_gaps)
        if missing_status:
            print("  STATUS.md 缺少命令：%s" % ", ".join(missing_status))
        for s in stale:
            print("  过期说法：%s 说 `%s` 缺失/未实现，但 STATUS 是“%s”" % (
                s["file"], s["command"], s["status"]))
    if "--write" in sys.argv:
        (ROOT / "ALIGNMENT_REPORT.json").write_text(
            json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
