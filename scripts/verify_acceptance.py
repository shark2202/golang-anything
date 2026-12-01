#!/usr/bin/env python3
"""独立验收检查器：默认不通过；运行命令，记录证据。"""
import json, subprocess, sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REPORT = ROOT / "ACCEPTANCE_REPORT.json"

def run(name, cmd, cwd=ROOT):
    p = subprocess.run(cmd, cwd=cwd, text=True, capture_output=True)
    out = (p.stdout + p.stderr).strip()
    return {"id": name, "cmd": " ".join(cmd), "code": p.returncode,
            "passed": p.returncode == 0, "tail": out[-1200:]}

checks = []
checks.append(run("A1", ["gofmt", "-l", "."]))
# gofmt prints files but exits 0; empty output is required.
checks[-1]["passed"] = checks[-1]["code"] == 0 and checks[-1]["tail"] == ""
checks[-1]["tail"] = checks[-1]["tail"] or "(empty)"
checks.append(run("A2", ["go", "vet", "./..."]))
checks.append(run("A3", ["go", "test", "./...", "-count=1"]))
checks.append(run("A4", ["go", "test", "./internal/cli", "-run", "TestOfficial", "-count=1"]))
checks.append(run("A5", ["python3", "scripts/cli_parity.py", "--check"]))
checks.append(run("A6", ["python3", "scripts/cli_flows.py", "--check"]))
checks.append(run("A7", ["python3", "scripts/ast_contract.py", "--check"]))
checks.append(run("A8", ["python3", "-m", "unittest", "discover", "-s", "scripts", "-p", "test_*.py"]))
checks.append(run("A9", ["go", "test", "./internal/...", "-run",
    "TestTSPostfixArrays|TestExitCodeContract|TestHTTPRecordReplay|TestHTTPShadow|TestWireAndLiftBecomePure|TestAppRecordDocsAndPinFlags|TestSchemaParity", "-count=1"]))
checks.append(run("A10", ["go", "test", "./internal/schema", "-count=1"]))
docs = ["INVARIANTS.md", "ARCHITECTURE.md", "ESSENCE.html", "MANUAL.html", "ALIGNMENT_SPEC.md"]
missing = [d for d in docs if not (ROOT / d).is_file()]
checks.append({"id": "A11", "cmd": "test -f docs", "code": 0 if not missing else 1,
               "passed": not missing, "tail": "missing: " + ", ".join(missing) if missing else "all present"})

failed = [c for c in checks if not c["passed"]]
print(f"{'ID':<4} {'RESULT':<7} COMMAND")
for c in checks:
    print(f"{c['id']:<4} {'PASS' if c['passed'] else 'FAIL':<7} {c['cmd']}")
    if not c["passed"]:
        print("     " + c["tail"].replace("\n", "\n     "))
REPORT.write_text(json.dumps({"schema": "golang-anything/acceptance@1",
    "passed": not failed, "checks": checks}, indent=2, ensure_ascii=False) + "\n")
print(f"\n{len(checks)-len(failed)}/{len(checks)} PASS; report: {REPORT}")
sys.exit(0 if not failed else 1)
