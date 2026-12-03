#!/usr/bin/env python3
"""统计 `go test -json` 里被 skip 的测试；白名单之外以 1 退出。

用法：python3 scripts/check_skips.py go-test.json [--allow-file scripts/skip_allow.txt]
白名单每行是一个完整的 `Package::Test`；以 `*` 结尾时按前缀匹配。条目是否存在
由静态扫描仓库决定（与本次运行观测到什么无关）：不存在的条目 rc=1；真实存在但
本次没跑到的条目只打印「本次未覆盖」，不影响 rc，`--partial` 时标注部分输入。
`#` 后写原因。空文件/没有一条 pass 视为没有证据，rc≠0。
"""
from pathlib import Path
import json
import re
import sys


def fail(message):
    print(message, file=sys.stderr)
    return 1


def module_name(root):
    for line in (root / "go.mod").read_text(encoding="utf-8").splitlines():
        if line.startswith("module "):
            return line.split(None, 1)[1].strip()
    return ""


def existing_tests(root):
    """静态列出仓库里真实存在的 Package::Test；不依赖本次运行覆盖了哪些包。"""
    mod = module_name(root)
    tests = set()
    for path in (root / "internal").rglob("*_test.go"):
        rel = path.parent.relative_to(root).as_posix()
        pkg = mod + "/" + rel if rel != "." else mod
        for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
            m = re.match(r"func (Test\w+)\(", line)
            if m:
                tests.add(pkg + "::" + m.group(1))
    return tests


def matches(entry, test):
    return test == entry if not entry.endswith("*") else test.startswith(entry[:-1])


def main():
    if len(sys.argv) < 2:
        return fail("用法：check_skips.py go-test.json [--allow-file PATH]")
    path = Path(sys.argv[1])
    if not path.is_file():
        return fail("找不到 go test 的 JSON 输出：%s（go test -json > 文件）" % path)
    allow = []
    if "--allow-file" in sys.argv:
        allow_path = Path(sys.argv[sys.argv.index("--allow-file") + 1])
        if not allow_path.is_file():
            return fail("找不到白名单：%s" % allow_path)
        for line in allow_path.read_text(encoding="utf-8").splitlines():
            line = line.split("#", 1)[0].strip()
            if line:
                allow.append(line)
    skips, observed, passes = set(), set(), 0
    failures = 0
    failed = []
    outputs = {}
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        test = event.get("Test")
        if test:
            observed.add(event.get("Package", "") + "::" + test)
        if event.get("Action") == "output" and test:
            key = event.get("Package", "") + "::" + test
            outputs.setdefault(key, []).append(event.get("Output", ""))
        if event.get("Action") == "pass":
            passes += 1
        if event.get("Action") == "fail":
            failures += 1
            name = event.get("Package", "")
            if test:
                name += "::" + test
            failed.append(name or "(unknown)")
        if event.get("Action") == "skip" and test:
            skips.add(event.get("Package", "") + "::" + test)
    if passes == 0:
        return fail("没有一条 pass 测试事件：空输出或测试没有真正运行，不能当作通过")
    existing = existing_tests(Path.cwd())
    matched_allow = set()
    dead = []
    for entry in allow:
        hits = [test for test in existing if matches(entry, test)]
        if not hits:
            dead.append(entry)
        matched_allow.update(test for test in observed if matches(entry, test))
    if dead:
        return fail("白名单条目不存在，请删除：%s" % ", ".join(dead))
    # 静态存在但本次没有跑到的条目：不是死条目，只报告范围。
    unobserved = sorted({
        test for entry in allow for test in existing
        if matches(entry, test) and test not in observed
    })
    partial = "--partial" in sys.argv
    if unobserved:
        print("本次未覆盖（%s，不是死条目）：%s" % (
            "部分输入" if partial else "输入里没有这些包", ", ".join(unobserved)))
    skips = sorted(skips)
    allowed = [s for s in skips if s in matched_allow]
    unexpected = [s for s in skips if s not in matched_allow]
    print("skipped: %d (allowed %d, unexpected %d)" % (len(skips), len(allowed), len(unexpected)))
    for skip in skips:
        print(("  ok   " if skip in matched_allow else "  FAIL ") + skip)
    if failures:
        print("failures: %d events; fix the failing tests first" % failures, file=sys.stderr)
        for name in failed:
            print("  FAIL " + name, file=sys.stderr)
            for line in outputs.get(name, [])[-15:]:
                print("    " + line.rstrip(), file=sys.stderr)
        return 1
    if unexpected:
        return fail("UNEXPECTED SKIPS: %d; add the exact Package::Test to scripts/skip_allow.txt with a reason or make it run" % len(unexpected))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
