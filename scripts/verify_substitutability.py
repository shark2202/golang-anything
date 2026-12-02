#!/usr/bin/env python3
"""Substitutability independent checker.

SUB1-SUB3 are the S1 deliverable (c-shared C ABI + Python ctypes host).
SUB4-SUB6 are the S3 deliverable: enable routes the unchanged call site to the
Go wrapper, the kill switch keeps the original, disable restores the original
file byte for byte, and unit-level shadow answers with the original while Go
only compares (shape-only diffs). SUB7 installs the c-shared library and host
wrapper into an explicit project and replays after install; SUB8 checks that
the c-shared bridge keeps cgo in cabi/ while port.go stays pure Go.
The *-WASM checks are S5: bridge --kind wasm emits a GOOS=js GOARCH=wasm
module exposing GoCall/GoFree through syscall/js, a JS wrapper at the original
module path loads it without ffi-napi, gate's wasm/pure checks pass, and
package installs the module plus loader and replays the recorded cases.
SUB4/5/6-WASM additionally route the unchanged call site through the WASM
wrapper (enable/disable) and compare in shadow, the same way as c-shared.
"""
import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
BIN = Path(__import__("os").environ.get("GOLANG_ANYTHING_BIN", ROOT / "golang-anything"))
REPORT = ROOT / "SUBSTITUTABILITY_REPORT.json"
FIXTURE = ROOT / "testdata" / "sub1"

def run(cmd, cwd=ROOT, env=None):
    p = subprocess.run(cmd, cwd=str(cwd), text=True, capture_output=True, env=env)
    return p.returncode, (p.stdout + p.stderr).strip()

def run_json(cmd, cwd=ROOT, env=None):
    code, out = run(cmd, cwd=cwd, env=env)
    start, end = out.find("{"), out.rfind("}")
    if start < 0 or end < start:
        return code, None, out
    try:
        return code, json.loads(out[start:end + 1]), out
    except ValueError:
        return code, None, out

def clean_env(python_path=None, extra=None):
    """Environment without inherited kill switches or PYTHONPATH."""
    env = dict(os.environ)
    for key in list(env):
        if key.startswith("GOLANG_ANYTHING_"):
            env.pop(key)
    env.pop("PYTHONPATH", None)
    if python_path is not None:
        env["PYTHONPATH"] = python_path
    if extra:
        env.update(extra)
    return env

def ensure_xtext(port):
    """The fixture port uses golang.org/x/text for full Unicode lowercasing;
    bridge writes a minimal go.mod, so add the pinned requirement and sums."""
    impl = port / "port.go"
    if not impl.exists() or "golang.org/x/text" not in impl.read_text(encoding="utf-8"):
        return
    mod = port / "go.mod"
    text = mod.read_text(encoding="utf-8")
    if "golang.org/x/text" not in text:
        mod.write_text(text.rstrip() + "\n\nrequire golang.org/x/text v0.22.0\n", encoding="utf-8")
    (port / "go.sum").write_text(
        "golang.org/x/text v0.22.0 h1:bofq7m3/HAFvbF51jz3Q9wLg3jkvSPuiZu/pD1XwgtM=\n"
        "golang.org/x/text v0.22.0/go.mod h1:YRoo4H8PVmsu+E3Ou7cqLVH8oXWIHVoX0jqUWALQhfY=\n",
        encoding="utf-8")

def sha256(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()

def run_parts(cmd, cwd=ROOT, env=None):
    """Like run(), but keeps stdout and stderr apart: host runtimes write
    loader warnings to stderr and only stdout is the call-site behavior."""
    p = subprocess.run(cmd, cwd=str(cwd), text=True, capture_output=True, env=env)
    return p.returncode, p.stdout, p.stderr

def host_env(extra=None):
    env = clean_env()
    env.pop("PYTHONPATH", None)
    if extra:
        env.update(extra)
    return env

def find_java():
    homes = [os.environ.get("JAVA_HOME", "")]
    homes += [
        "/opt/homebrew/opt/openjdk", "/usr/local/opt/openjdk",
        "/opt/homebrew/opt/openjdk@21", "/usr/local/opt/openjdk@21",
        "/opt/homebrew/opt/openjdk@17", "/usr/local/opt/openjdk@17",
    ]
    pairs = []
    for home in homes:
        if home:
            pairs.append((str(Path(home) / "bin" / "java"), str(Path(home) / "bin" / "javac")))
    java_path = shutil.which("java")
    javac_path = shutil.which("javac")
    if java_path and javac_path:
        pairs.append((java_path, javac_path))
    seen = set()
    for java, javac in pairs:
        key = (java, javac)
        if key in seen:
            continue
        seen.add(key)
        if not (Path(java).is_file() or shutil.which(java)):
            continue
        if not (Path(javac).is_file() or shutil.which(javac)):
            continue
        if run([java, "-version"])[0] == 0 and run([javac, "-version"])[0] == 0:
            return java, javac
    return None

def find_jna():
    override = os.environ.get("GOLANG_ANYTHING_JNA")
    if override and Path(override).is_file():
        return Path(override)
    candidates = []
    for base in [Path.home() / ".m2" / "repository" / "net" / "java" / "dev" / "jna" / "jna",
                 Path("/usr/share/java"), Path("/opt/homebrew/share/java"),
                 Path("/usr/local/share/java")]:
        if base.is_dir():
            for path in base.rglob("jna-*.jar"):
                if not path.name.endswith("-sources.jar"):
                    candidates.append(path)
    def version(path):
        parts = [int(x) for x in path.stem.replace("jna-", "").split(".") if x.isdigit()]
        return parts
    candidates.sort(key=version, reverse=True)
    return candidates[0] if candidates else None

def ffi_present(node_modules):
    node_modules = Path(node_modules)
    ffi = node_modules / "ffi-napi" / "package.json"
    fork = node_modules / "@2060.io" / "ffi-napi" / "package.json"
    ref = node_modules / "ref-napi" / "package.json"
    ref_fork = node_modules / "@2060.io" / "ref-napi" / "package.json"
    return (ffi.is_file() or fork.is_file()) and (ref.is_file() or ref_fork.is_file())

def find_ffi_node_modules():
    """Locate a node_modules tree with ffi-napi/ref-napi. The maintained
    @2060.io fork is accepted because upstream ffi-napi 4.0.3 cannot build on
    current Node; both expose the same API. Install once into a cache when
    neither is present (the installer is not what provides the evidence)."""
    candidates = [os.environ.get("GOLANG_ANYTHING_FFI_NODE_MODULES"),
                  str(ROOT / ".golang-anything" / "ffi" / "node_modules"),
                  str(Path.home() / ".golang-anything" / "ffi" / "node_modules")]
    for candidate in candidates:
        if candidate and ffi_present(candidate):
            return Path(candidate)
    npm = shutil.which("npm")
    if not npm:
        return None
    target = Path.home() / ".golang-anything" / "ffi"
    target.mkdir(parents=True, exist_ok=True)
    cache = target / ".npm-cache"
    cache.mkdir(parents=True, exist_ok=True)
    code, out = run([npm, "install", "--prefix", str(target), "--no-audit", "--no-fund",
                     "--no-save", "--cache", str(cache), "@2060.io/ffi-napi"])
    modules = target / "node_modules"
    return modules if code == 0 and ffi_present(modules) else None

def find_node():
    node = os.environ.get("GOLANG_ANYTHING_NODE") or shutil.which("node")
    if node and run([node, "-v"])[0] == 0:
        return node
    return None

def first_abi_function(manifest):
    for fn in manifest.get("functions", []):
        if fn.get("kept"):
            continue
        params = fn.get("params") or []
        required = len(params)
        for param in reversed(params):
            typ = param.get("type", "")
            if param.get("hasDefault") or typ.startswith("opt["):
                required -= 1
            else:
                break
        return fn.get("name", ""), required
    return "", 0

def shared_lib(port, manifest):
    ext = "dll" if os.name == "nt" else "dylib" if sys.platform == "darwin" else "so"
    name = "lib" + manifest["package"].replace("-", "_") + "." + ext
    return Path(port) / name

def wasm_module(port, manifest):
    return Path(port) / (manifest["package"].replace("-", "_") + ".wasm")

def copy_host_tree(source, target):
    shutil.copytree(ROOT / "testdata" / "sub2" / source, target)

def add_host_failures(host, reason):
    for check_id, label in host_check_names(host):
        add(check_id, label, False, reason)

def host_check_names(host):
    return [
        ("SUB1-" + host, "调用点 API 不变（%s）" % host),
        ("SUB2-" + host, "稳定 ABI 加载（%s）" % host),
        ("SUB3-" + host, "宿主行为一致（%s）" % host),
    ]

def s3_host_check_names(host):
    return [
        ("SUB4-" + host, "enable（%s）" % host),
        ("SUB5-" + host, "disable 字节级恢复（%s）" % host),
        ("SUB6-" + host, "unit shadow（%s）" % host),
    ]

def add_s3_host_failures(host, reason):
    for check_id, label in s3_host_check_names(host):
        add(check_id, label, False, reason)

checks = []
def add(i, name, ok, detail):
    checks.append({"id": i, "name": name, "passed": bool(ok),
                   "detail": detail})

def check_by_name(outcome, name):
    if not outcome:
        return None
    for item in outcome.get("checks", []):
        if item.get("name") == name:
            return item
    return None

NODE_BASELINE_CLIENT = """import { add, concat, utf16Length, sumList, divide, failIfNegative } from './textkit/num.ts';
const values = [add(2, 3), concat('héllo, ', '世界😀'), utf16Length('a😀b'), sumList([1, -2, 3]), divide(1, 0), divide(0, 0)];
let error = null;
try { failIfNegative(-1); } catch (e) { error = e.constructor.name + ': ' + e.message; }
console.log(JSON.stringify({values, error}));
"""

NODE_SHADOW_CLIENT = """import { pathToFileURL } from 'node:url';
const mod = await import(pathToFileURL(process.argv[2]).href);
const records = [];
mod.onMismatch((r) => records.push(r));
const values = [mod.add(2, 3), mod.concat('héllo, ', '世界😀'), mod.utf16Length('a😀b'), mod.sumList([1, -2, 3]), mod.divide(1, 0), mod.divide(0, 0)];
let error = null;
try { mod.failIfNegative(-1); } catch (e) { error = e.constructor.name + ': ' + e.message; }
console.log(JSON.stringify({values, error, calls: mod.stats.calls, mismatches: mod.stats.mismatches, records}));
"""

NODE_FAKE = """export function add() { return "GO-DIVERGED-ADD"; }
export function concat() { return "GO-DIVERGED-CONCAT"; }
export function utf16Length() { return 999; }
export function sumList() { return 999; }
export function divide() { return -999; }
export function failIfNegative() { return "GO-DIVERGED-NEG"; }
"""

WASM_BASELINE_CLIENT = """import { add, concat, utf16Length, sumList, divide, failIfNegative } from './textkit/wasm.ts';
const values = [add(2, 3), concat('héllo, ', '世界😀'), utf16Length('a😀b'), sumList([1, -2, 3]), divide(1, 0), divide(0, 0)];
let error = null;
try { failIfNegative(-1); } catch (e) { error = e.constructor.name + ': ' + e.message; }
console.log(JSON.stringify({values, error}));
"""

WASM_SHADOW_CLIENT = """import { pathToFileURL } from 'node:url';
const mod = await import(pathToFileURL(process.argv[2]).href);
const records = [];
mod.onMismatch((r) => records.push(r));
const values = [mod.add(2, 3), mod.concat('héllo, ', '世界😀'), mod.utf16Length('a😀b'), mod.sumList([1, -2, 3]), mod.divide(1, 0), mod.divide(0, 0)];
let error = null;
try { mod.failIfNegative(-1); } catch (e) { error = e.constructor.name + ': ' + e.message; }
console.log(JSON.stringify({values, error, calls: mod.stats.calls, mismatches: mod.stats.mismatches, records}));
"""

WASM_FAKE = """export function add() { return "GO-DIVERGED-ADD"; }
export function concat() { return "GO-DIVERGED-CONCAT"; }
export function utf16Length() { return 999; }
export function sumList() { return 999; }
export function divide() { return -999; }
export function failIfNegative() { return "GO-DIVERGED-NEG"; }
"""

def verify_node_s3(work, repo, port, manifest, lib, node, modules):
    unit = repo / "textkit" / "num.ts"
    app = repo / "app.mjs"
    unit_before, app_before = sha256(unit), sha256(app)
    node_args = [node, "--experimental-strip-types", "--no-warnings"]
    clean = host_env({"NODE_NO_WARNINGS": "1"})
    code_o, out_o, _ = run_parts(node_args + ["app.mjs"], cwd=repo, env=clean)
    baseline = out_o
    ecode, ejson, eout = run_json([BIN, "enable", str(port), "--json"])
    switch = (ejson or {}).get("switch", "")
    go_env = host_env({"NODE_PATH": str(modules), "NODE_NO_WARNINGS": "1"})
    gcode, gout, gerr = run_parts(node_args + ["app.mjs"], cwd=repo, env=go_env)
    missing = work / "missing" / lib.name
    bad_env = host_env({"NODE_PATH": str(modules), "NODE_NO_WARNINGS": "1",
                        "GOLANG_ANYTHING_MODE": "new",
                        "GOLANG_ANYTHING_LIB": str(missing)})
    bcode, bout, _ = run_parts(node_args + ["app.mjs"], cwd=repo, env=bad_env)
    kill_env = host_env({"NODE_NO_WARNINGS": "1", "GOLANG_ANYTHING_LIB": str(missing)})
    if switch:
        kill_env[switch] = "original"
    kcode, kout, _ = run_parts(node_args + ["app.mjs"], cwd=repo, env=kill_env)
    first = unit.read_bytes()
    run([BIN, "enable", str(port)])
    repeat = unit.read_bytes() == first
    enable_ok = (code_o == 0 and ecode == 0 and ejson is not None
                 and sha256(app) == app_before and sha256(unit) != unit_before
                 and gcode == 0 and gout == baseline
                 and bcode != 0 and kcode == 0 and kout == baseline and repeat)
    add("SUB4-NODE", "enable（Node ffi-napi）", enable_ok,
        "enable 退出码 %d；app.mjs %s；num.ts 已写入开关块；Go 输出与原实现%s；"
        "mode=new+坏库 退出码 %d（证明走 Go）；%s=original 回到原实现%s；重复 enable %s" % (
            ecode, "未改" if sha256(app) == app_before else "被改",
            "一致" if gout == baseline else "不同", bcode, switch or "(无开关)",
            "一致" if kout == baseline else "不同", "只留一个块" if repeat else "叠加了"))
    dcode, djson, dout = run_json([BIN, "disable", str(port), "--json"])
    restored = sha256(unit) == unit_before
    ncode, nout, _ = run_parts(node_args + ["app.mjs"], cwd=repo, env=clean)
    disable_ok = (dcode == 0 and bool((djson or {}).get("restored")) and restored
                  and sha256(app) == app_before and ncode == 0 and nout == baseline)
    add("SUB5-NODE", "disable 字节级恢复（Node ffi-napi）", disable_ok,
        "disable 退出码 %d；num.ts SHA-256 %s（enable 前 %s）；app.mjs %s；关闭后输出与原实现%s" % (
            dcode, "一致" if restored else "不同", unit_before,
            "未改" if sha256(app) == app_before else "被改",
            "一致" if nout == baseline else "不同"))

    shadow = work / "num_shadow.mjs"
    scode, sout = run([BIN, "shadow", str(port), "--out", str(shadow), "--json"])
    baseline_client = repo / "s3_baseline_client.mjs"
    baseline_client.write_text(NODE_BASELINE_CLIENT, encoding="utf-8")
    bcode2, bout2, _ = run_parts(node_args + [str(baseline_client)], cwd=repo, env=clean)
    try:
        parsed = json.loads(bout2.strip().splitlines()[-1])
        baseline_values = parsed.get("values")
        baseline_error = parsed.get("error")
    except (ValueError, IndexError):
        baseline_values = baseline_error = None
    client = work / "s3_shadow_client.mjs"
    client.write_text(NODE_SHADOW_CLIENT, encoding="utf-8")

    def shadow_run(extra):
        code, out, err = run_parts(node_args + [str(client), str(shadow)],
                                   cwd=work, env=host_env(extra))
        try:
            return code, json.loads(out.strip().splitlines()[-1]), out
        except (ValueError, IndexError):
            return code, None, out + err

    rcode, real, rout = shadow_run({"NODE_NO_WARNINGS": "1", "NODE_PATH": str(modules)})
    fake = work / "s3_fake_native.mjs"
    fake.write_text(NODE_FAKE, encoding="utf-8")
    fcode, fake_res, fout = shadow_run({"NODE_NO_WARNINGS": "1",
                                        "GOLANG_ANYTHING_SHADOW_NATIVE": str(fake)})
    killed_extra = {"NODE_NO_WARNINGS": "1",
                    "GOLANG_ANYTHING_SHADOW_NATIVE": str(work / "missing.mjs")}
    if switch:
        killed_extra[switch] = "original"
    kcode2, killed, kout2 = shadow_run(killed_extra)
    records_json = json.dumps((fake_res or {}).get("records", []), ensure_ascii=False)
    shape_only = not any(secret in records_json for secret in
                         ["GO-DIVERGED", "héllo", "世界", "a😀b"])
    shadow_ok = (scode == 0 and bcode2 == 0 and baseline_values is not None
                 and rcode == 0 and real is not None
                 and real.get("values") == baseline_values
                 and real.get("error") == baseline_error
                 and real.get("calls", 0) > 0 and real.get("mismatches") == 0
                 and fcode == 0 and fake_res is not None
                 and fake_res.get("values") == baseline_values
                 and fake_res.get("mismatches", 0) > 0 and shape_only
                 and kcode2 == 0 and killed is not None
                 and killed.get("calls") == 0 and killed.get("values") == baseline_values)
    add("SUB6-NODE", "unit shadow（Node ffi-napi）", shadow_ok,
        "shadow %s；真实 Go：calls=%s mismatches=%s、客户端收原实现%s；"
        "分歧 native：mismatches=%s、客户端仍收原实现%s、差异%s值；kill switch calls=%s" % (
            shadow.name, (real or {}).get("calls"), (real or {}).get("mismatches"),
            "一致" if (real or {}).get("values") == baseline_values else "不同",
            (fake_res or {}).get("mismatches"),
            "一致" if (fake_res or {}).get("values") == baseline_values else "不同",
            "不含" if shape_only else "含", (killed or {}).get("calls")))
    if scode != 0:
        checks[-1]["detail"] += "；shadow 生成失败：" + sout[-300:]

def verify_java_s3(work, repo, port, manifest, lib, java, jna):
    unit = repo / "demo" / "src" / "main" / "java" / "com" / "example" / "Numbers.java"
    app = repo / "demo" / "src" / "main" / "java" / "com" / "example" / "App.java"
    unit_before, app_before = sha256(unit), sha256(app)
    switch = ""

    def sources(roots):
        out = []
        for root in roots:
            out.extend(str(p) for p in Path(root).rglob("*.java"))
        return out

    def compile_to(classes, roots):
        classes.mkdir(parents=True, exist_ok=True)
        cmd = [java[1], "-encoding", "UTF-8", "-d", str(classes)]
        if jna:
            cmd += ["-cp", str(jna)]
        return run_parts(cmd + sources(roots))

    def run_app(classes, env):
        cp = str(classes) + (os.pathsep + str(jna) if jna else "")
        return run_parts([java[0], "-Dfile.encoding=UTF-8", "-XX:-UsePerfData",
                          "-cp", cp, "com.example.App"], env=env)

    baseline_classes = work / "s3-java-orig"
    ccode, cout, cerr = compile_to(baseline_classes, [repo])
    ocode, oout, oerr = run_app(baseline_classes, host_env())
    baseline = oout
    ecode, ejson, eout = run_json([BIN, "enable", str(port), "--json"])
    switch = (ejson or {}).get("switch", "")
    helper = unit.parent / "GolangAnythingNumbers.java"
    copied = repo / lib.name
    enabled_classes = repo / ".ga-s3-classes"
    ecompile, ecompout, ecomperr = compile_to(enabled_classes, [repo])
    gcode, gout, gerr = run_app(enabled_classes, host_env())
    missing = work / "missing" / lib.name
    bad_code, bad_out, bad_err = run_app(enabled_classes, host_env(
        {"GOLANG_ANYTHING_MODE": "new", "GOLANG_ANYTHING_LIB": str(missing)}))
    kill_env = host_env({"GOLANG_ANYTHING_LIB": str(missing)})
    if switch:
        kill_env[switch] = "original"
    kcode, kout, kerr = run_app(enabled_classes, kill_env)
    first = unit.read_bytes()
    run([BIN, "enable", str(port)])
    repeat = unit.read_bytes() == first
    enable_ok = (ccode == 0 and ocode == 0 and ecode == 0 and ejson is not None
                 and sha256(app) == app_before and helper.is_file() and copied.is_file()
                 and ecompile == 0 and gcode == 0 and gout == baseline
                 and bad_code != 0 and kcode == 0 and kout == baseline and repeat)
    detail = ("enable 退出码 %d；App.java %s；方法守卫与 JNA helper %s；共享库%s；"
              "Go 输出与原实现%s；mode=new+坏库 退出码 %d（证明走 Go）；%s=original 回到原实现%s；"
              "重复 enable %s" % (
                  ecode, "未改" if sha256(app) == app_before else "被改",
                  "已生成" if helper.is_file() else "缺失",
                  "已复制" if copied.is_file() else "缺失",
                  "一致" if gout == baseline else "不同", bad_code, switch or "(无开关)",
                  "一致" if kout == baseline else "不同", "只留一个守卫" if repeat else "叠加了"))
    if ecompile != 0:
        detail += "；javac：" + (ecompout + ecomperr)[-300:]
    add("SUB4-JAVA", "enable（Java JNA）", enable_ok, detail)

    dcode, djson, dout = run_json([BIN, "disable", str(port), "--json"])
    restored = sha256(unit) == unit_before
    off_classes = work / "s3-java-off"
    off_compile, off_out, off_err = compile_to(off_classes, [repo])
    off_code, off_stdout, off_stderr = run_app(off_classes, host_env())
    disable_ok = (dcode == 0 and bool((djson or {}).get("restored")) and restored
                  and sha256(app) == app_before and not helper.exists() and not copied.exists()
                  and off_compile == 0 and off_code == 0 and off_stdout == baseline)
    add("SUB5-JAVA", "disable 字节级恢复（Java JNA）", disable_ok,
        "disable 退出码 %d；Numbers.java SHA-256 %s（enable 前 %s）；App.java %s；"
        "helper %s；复制的共享库 %s；关闭后输出与原实现%s" % (
            dcode, "一致" if restored else "不同", unit_before,
            "未改" if sha256(app) == app_before else "被改",
            "已删除" if not helper.exists() else "仍在",
            "已删除" if not copied.exists() else "仍在",
            "一致" if off_stdout == baseline else "不同"))

    shadow_dir = work / "s3-java-shadow"
    shadow_dir.mkdir(parents=True, exist_ok=True)
    shadow_src = shadow_dir / "NumbersShadow.java"
    scode, sout = run([BIN, "shadow", str(port), "--out", str(shadow_src), "--json"])
    native_src = shadow_dir / "NumbersShadowNative.java"
    (shadow_dir / "ShadowClient.java").write_text(JAVA_SHADOW_CLIENT, encoding="utf-8")
    (shadow_dir / "NumbersShadowFake.java").write_text(JAVA_SHADOW_FAKE, encoding="utf-8")
    classes = work / "s3-java-shadow-classes"
    compile_shadow, compout, comperr = compile_to(classes, [repo, shadow_dir])

    def shadow_run(env):
        return run_parts([java[0], "-Dfile.encoding=UTF-8", "-XX:-UsePerfData",
                          "-cp", str(classes) + os.pathsep + str(jna),
                          "com.example.ShadowClient"], env=env)

    def split_stats(text):
        if "CALLS=" not in text:
            return None, None, text
        values, rest = text.split("CALLS=", 1)
        calls, rest = rest.split("\n", 1)
        if "MISMATCHES=" not in rest:
            return values, None, rest
        after = rest.split("MISMATCHES=", 1)[1]
        mismatches, _, records = after.partition("\n")
        return values, (calls.strip(), mismatches.strip()), records

    lib_env = host_env({"GOLANG_ANYTHING_LIB": str(lib)})
    rcode, rout, rerr = shadow_run(lib_env)
    real_values, real_stats, real_records = split_stats(rout)
    fcode, fout, ferr = shadow_run(host_env({
        "GOLANG_ANYTHING_LIB": str(lib),
        "GOLANG_ANYTHING_SHADOW_NATIVE": "com.example.NumbersShadowFake"}))
    fake_values, fake_stats, fake_records = split_stats(fout)
    killed_extra = {"GOLANG_ANYTHING_LIB": str(missing),
                    "GOLANG_ANYTHING_SHADOW_NATIVE": "com.example.MissingFake"}
    if switch:
        killed_extra[switch] = "original"
    kcode2, kout2, kerr2 = shadow_run(host_env(killed_extra))
    killed_values, killed_stats, killed_records = split_stats(kout2)
    newcode, newout, newerr = shadow_run(host_env({
        "GOLANG_ANYTHING_MODE": "new",
        "GOLANG_ANYTHING_SHADOW_NATIVE": "com.example.NumbersShadowFake"}))
    forbidden = ["GO-DIVERGED", "héllo", "世界", "a😀b", "9999"]
    shape_only = not any(secret in (fake_records or "") for secret in forbidden)
    real_calls = int(real_stats[0]) if real_stats else 0
    fake_mismatches = int(fake_stats[1]) if fake_stats else 0
    killed_calls = int(killed_stats[0]) if killed_stats else -1
    shadow_ok = (scode == 0 and compile_shadow == 0 and rcode == 0
                 and real_values == baseline and real_calls > 0
                 and real_stats and real_stats[1] == "0"
                 and fcode == 0 and fake_values == baseline and fake_mismatches > 0
                 and shape_only and kcode2 == 0 and killed_values == baseline
                 and killed_calls == 0
                 and newcode == 0 and newout.startswith("99991\n"))
    add("SUB6-JAVA", "unit shadow（Java JNA）", shadow_ok,
        "shadow %s；真实 Go：calls=%s mismatches=%s、客户端收原实现%s；"
        "分歧 native：mismatches=%d、客户端仍收原实现%s、差异%s值；kill switch calls=%s" % (
            shadow_src.name, real_calls, real_stats[1] if real_stats else "?",
            "一致" if real_values == baseline else "不同", fake_mismatches,
            "一致" if fake_values == baseline else "不同",
            "不含" if shape_only else "含", killed_calls))
    if scode != 0:
        checks[-1]["detail"] += "；shadow 生成失败：" + sout[-300:]
    elif compile_shadow != 0:
        checks[-1]["detail"] += "；javac：" + (compout + comperr)[-300:]
    elif newcode != 0 or not newout.startswith("99991"):
        checks[-1]["detail"] += "；mode=new：" + (newout + newerr)[-300:]

JAVA_SHADOW_CLIENT = """package com.example;

import java.util.Arrays;

public final class ShadowClient {
    private ShadowClient() {}

    public static void main(String[] args) {
        System.out.println(NumbersShadow.add(2, 3));
        System.out.println(NumbersShadow.mulLong(10000000000L, 3));
        System.out.println(NumbersShadow.concat("héllo, ", "世界😀"));
        System.out.println(NumbersShadow.utf16Length("a😀b"));
        System.out.println(NumbersShadow.sumList(Arrays.asList(1, -2, 3)));
        System.out.println(NumbersShadow.isEven(-4));
        System.out.println(NumbersShadow.isEven(-3));
        try {
            System.out.println(NumbersShadow.divide(1, 0));
        } catch (ArithmeticException e) {
            System.out.println(e.getClass().getSimpleName() + ": " + e.getMessage());
        }
        System.out.println("CALLS=" + NumbersShadow.calls);
        System.out.println("MISMATCHES=" + NumbersShadow.mismatches);
        System.out.print(NumbersShadow.recordsText());
    }
}
"""

JAVA_SHADOW_FAKE = """package com.example;

import java.util.List;

public final class NumbersShadowFake {
    private NumbersShadowFake() {}
    public static int add(int a, int b) { return 99991; }
    public static long mulLong(long a, long b) { return 99992L; }
    public static String concat(String a, String b) { return "GO-DIVERGED-CONCAT"; }
    public static int utf16Length(String text) { return 99993; }
    public static int sumList(List<Integer> xs) { return 99994; }
    public static int divide(int a, int b) { return 99995; }
    public static boolean isEven(int x) { return false; }
}
"""

if not BIN.exists():
    add("SUB0", "binary", False, "golang-anything binary missing; build first")
    add("SUB7", "package", False, "没有可执行文件")
    add("SUB8", "pure port gate", False, "没有可执行文件")
else:
    python = shutil.which("python3")
    work = Path(tempfile.mkdtemp(prefix="ga-subst-"))
    repo = work / "repo"
    port = work / "port"
    shutil.copytree(FIXTURE, repo)
    shutil.copy(FIXTURE / "port.go", work / "port-impl.go")

    pre = {}
    pre["bridge"] = run([BIN, "bridge", repo, "textkit/slug.py",
                         "--kind", "c-shared", "--out", port])
    shutil.copy(work / "port-impl.go", port / "port.go")
    ensure_xtext(port)
    pre["record"] = run([BIN, "record", port]) if pre["bridge"][0] == 0 else (1, "bridge failed")
    pre["build"] = run([BIN, "build", port, "--kind", "c-shared"]) if pre["record"][0] == 0 else (1, "record failed")

    app = repo / "app.py"
    app_hash = sha256(app)
    baseline = ""
    pre_ok = python and pre["build"][0] == 0
    if pre_ok:
        code, baseline = run([python, app], cwd=work, env=clean_env(str(repo)))
        pre_ok = code == 0
    original_out = bridged_out = ""
    if pre_ok:
        code, original_out = run([python, app], cwd=work,
                                 env=clean_env(str(repo)))
        code2, bridged_out = run([python, app], cwd=work,
                                 env=clean_env(str(port / "wrapper") + os.pathsep + str(repo)))
        same_app = original_out == bridged_out and code == 0 and code2 == 0
        unchanged = sha256(app) == app_hash
        add("SUB1", "调用点 API 不变", same_app and unchanged,
            "app.py %s；原实现与 Go 回桥输出%s" % (
                "未修改" if unchanged else "被修改",
                "一致" if original_out == bridged_out else "不同"))
    else:
        add("SUB1", "调用点 API 不变", False,
            "前置失败：" + (pre["build"][1] or "缺少 python3")[-600:])

    # Gate 的 ABI 检查加载共享库，验证未知函数/非法 JSON/参数不足的错误映射和释放。
    gate_json = None
    behavior_ok, behavior_detail = False, "没有 behavior 检查"
    if pre["build"][0] == 0:
        code, out = run([BIN, "gate", port, "--json"])
        try:
            gate_json = json.loads(out)
        except ValueError:
            gate_json = None
    if gate_json:
        by_name = {c["name"]: c for c in gate_json.get("checks", [])}
        abi = by_name.get("abi", {})
        add("SUB2", "稳定 ABI 加载", abi.get("passed", False),
            abi.get("detail", "没有 abi 检查"))
        behavior = by_name.get("behavior", {})
        behavior_ok = behavior.get("passed", False)
        behavior_detail = behavior.get("detail", "没有 behavior 检查")
    else:
        reason = "gate 未运行：" + (pre["build"][1] or "没有 JSON 输出")[-600:]
        add("SUB2", "稳定 ABI 加载", False, reason)
        behavior_detail = reason

    # 每条录制用例分别交给原模块和 ctypes wrapper，比较完整结果行。
    replay_ok, replay_detail = False, "录制未完成"
    if python and pre["record"][0] == 0 and pre["build"][0] == 0:
        driver = port / ".golang-anything" / "record_driver.py"
        cases = port / "cases.jsonl"
        orig = work / "orig.jsonl"
        bridged = work / "go.jsonl"
        run([python, driver, repo, "textkit.slug", cases, orig],
            cwd=work, env=clean_env(str(repo)))
        run([python, driver, port / "wrapper", "textkit.slug", cases, bridged],
            cwd=work, env=clean_env(str(port / "wrapper")))
        if orig.exists() and bridged.exists():
            replay_ok = orig.read_bytes() == bridged.read_bytes()
            replay_detail = "%d 条用例逐行%s" % (
                len(cases.read_text().splitlines()),
                "一致" if replay_ok else "不一致")
    add("SUB3", "宿主行为一致", behavior_ok and replay_ok,
        "%s；%s" % (behavior_detail, replay_detail))

    # ------------------------------------------------------------------
    # S2: the same c-shared port through Java JNA and Node ffi-napi.
    # Each host gets its own copy of a fixture whose call site is unchanged;
    # the wrapper is swapped in at the original module path.
    # ------------------------------------------------------------------
    def prepare_host(source, unit):
        hwork = Path(tempfile.mkdtemp(prefix="ga-subst-%s-" % source))
        hrepo = hwork / "repo"
        hport = hwork / "port"
        copy_host_tree(source, hrepo)
        bridge = run([BIN, "bridge", hrepo, unit, "--kind", "c-shared", "--out", hport])
        if bridge[0] != 0:
            return hwork, hrepo, hport, None, "bridge 失败：" + bridge[1][-500:]
        shutil.copy(ROOT / "testdata" / "sub2" / source / "port.go", hport / "port.go")
        record = run([BIN, "record", hport])
        if record[0] != 0:
            return hwork, hrepo, hport, None, "record 失败：" + record[1][-500:]
        build = run([BIN, "build", hport, "--kind", "c-shared"])
        if build[0] != 0:
            return hwork, hrepo, hport, None, "build 失败：" + build[1][-500:]
        manifest = json.loads((hport / "golang-anything.json").read_text(encoding="utf-8"))
        return hwork, hrepo, hport, manifest, ""

    java = find_java()
    jna = find_jna()
    if java and jna:
        jwork, jrepo, jport, jmanifest, jfail = prepare_host(
            "java", "demo/src/main/java/com/example/Numbers.java")
        jlib = shared_lib(jport, jmanifest) if jmanifest else None
        japp = jrepo / "demo/src/main/java/com/example/App.java"
        japp_hash = sha256(japp)
        jdriver = jport / ".golang-anything" / "java" / "RecordDriver.java"
        jwrapper = jport / "wrapper" / "java" / "com" / "example" / "Numbers.java"
        junit = Path("demo/src/main/java/com/example/Numbers.java")
        classes_orig = jwork / "classes-orig"
        classes_wrap = jwork / "classes-wrap"
        app_orig = app_wrap = None
        compile_detail = ""
        if not jfail:
            for label, root, classes, cp in [
                    ("原始", jrepo, classes_orig, ""),
                    ("wrapper", jwork / "wrap-repo", classes_wrap, str(jna))]:
                if label == "wrapper":
                    shutil.copytree(jrepo, root)
                    shutil.copy(jwrapper, root / junit)
                sources = [str(p) for p in root.rglob("*.java")]
                sources.append(str(jdriver))
                classes.mkdir()
                cmd = [java[1], "-encoding", "UTF-8", "-d", str(classes)]
                if cp:
                    cmd += ["-cp", cp]
                code, out, err = run_parts(cmd + sources)
                if code != 0:
                    compile_detail += "%s javac 失败：%s\n" % (label, (out + err)[-400:])
                    break
            else:
                env = host_env({"GOLANG_ANYTHING_LIB": str(jlib)})
                java_args = [java[0], "-Dfile.encoding=UTF-8", "-XX:-UsePerfData"]
                code_o, out_o, _ = run_parts(java_args + ["-cp", str(classes_orig), "com.example.App"], env=env)
                code_w, out_w, err_w = run_parts(
                    java_args + ["-cp", str(classes_wrap) + os.pathsep + str(jna), "com.example.App"], env=env)
                app_orig, app_wrap = out_o, out_w
                app_ok = code_o == 0 and code_w == 0 and out_o == out_w and sha256(japp) == japp_hash
                add("SUB1-JAVA", "调用点 API 不变（Java JNA）", app_ok,
                    "App.java %s；原实现与 JNA 回桥 stdout %s（%d/%d 字节）%s" % (
                        "未修改" if sha256(japp) == japp_hash else "被修改",
                        "一致" if out_o == out_w else "不同", len(out_o), len(out_w),
                        ("；" + compile_detail) if compile_detail else ""))
                # Raw ABI probe: unknown function, bad JSON, too few args, free loop.
                probe_classes = jwork / "probe-classes"
                probe_classes.mkdir()
                code, out, err = run_parts([java[1], "-encoding", "UTF-8", "-cp", str(jna),
                                            "-d", str(probe_classes),
                                            str(jport / "wrapper" / "java" / "GolangAnythingAbiProbe.java")])
                fn, required = first_abi_function(jmanifest)
                if code == 0:
                    code, out, err = run_parts(
                        [java[0], "-XX:-UsePerfData", "-cp",
                         str(probe_classes) + os.pathsep + str(jna),
                         "GolangAnythingAbiProbe", str(jlib), fn, str(required)], env=env)
                probe_detail = (out + (("\n" + err) if code != 0 else "")).strip()
                add("SUB2-JAVA", "稳定 ABI 加载（Java JNA）",
                    code == 0 and "abi ok" in out,
                    "JNA probe（%s）：%s" % (Path(str(jna)).name,
                                            probe_detail[-400:] or "无输出"))
                # Same recorded cases through RecordDriver, original vs wrapper.
                replay = {}
                replay_ok, replay_detail = False, "驱动未运行"
                if code == 0:
                    for label, classes, cp in [
                            ("orig", classes_orig, ""),
                            ("wrap", classes_wrap, str(jna))]:
                        out_path = jwork / (label + ".jsonl")
                        code_r, out_r, err_r = run_parts(
                            [java[0], "-Dfile.encoding=UTF-8", "-XX:-UsePerfData",
                             "-cp", str(classes) + ((os.pathsep + cp) if cp else ""),
                             "RecordDriver", jmanifest["module"],
                             str(jport / "cases.jsonl"), str(out_path)], env=env)
                        if code_r != 0:
                            replay_detail = "%s 驱动失败：%s" % (label, (out_r + err_r)[-400:])
                            break
                        replay[label] = out_path.read_bytes()
                    else:
                        replay_ok = replay["orig"] == replay["wrap"]
                        replay_detail = "%d 条用例逐行%s" % (
                            len((jport / "cases.jsonl").read_text(encoding="utf-8").splitlines()),
                            "一致" if replay_ok else "不一致")
                add("SUB3-JAVA", "宿主行为一致（Java JNA）", replay_ok, replay_detail)
        else:
            add_host_failures("JAVA", jfail)
    else:
        reason = "缺少可运行 JDK 或 JNA jar（设置 JAVA_HOME/GOLANG_ANYTHING_JNA）"
        add_host_failures("JAVA", reason)

    node = find_node()
    ffi_modules = find_ffi_node_modules()
    if node and ffi_modules:
        nwork, nrepo, nport, nmanifest, nfail = prepare_host("ts", "textkit/num.ts")
        nlib = shared_lib(nport, nmanifest) if nmanifest else None
        nunit = Path("textkit/num.ts")
        nwrapper = nport / "wrapper" / "node" / "textkit" / "num.ts"
        ndriver = nport / ".golang-anything" / "record_driver.mjs"
        napp = nrepo / "app.mjs"
        napp_hash = sha256(napp)
        node_args = [node, "--experimental-strip-types", "--no-warnings"]
        base_env = host_env({"NODE_PATH": str(ffi_modules),
                             "GOLANG_ANYTHING_LIB": str(nlib),
                             "NODE_NO_WARNINGS": "1"})
        replay_ok, replay_detail = False, "驱动未运行"
        app_ok, app_detail = False, ""
        probe_ok, probe_detail = False, "探针未运行"
        if not nfail:
            wrap_repo = nwork / "wrap-repo"
            shutil.copytree(nrepo, wrap_repo)
            shutil.copy(nwrapper, wrap_repo / nunit)
            code_o, out_o, _ = run_parts(node_args + ["app.mjs"], cwd=nrepo, env=base_env)
            code_w, out_w, err_w = run_parts(node_args + ["app.mjs"], cwd=wrap_repo, env=base_env)
            app_ok = code_o == 0 and code_w == 0 and out_o == out_w and sha256(napp) == napp_hash
            app_detail = "app.mjs %s；原实现与 ffi-napi 回桥 stdout %s" % (
                "未修改" if sha256(napp) == napp_hash else "被修改",
                "一致" if out_o == out_w else "不同")
            probe = nport / "wrapper" / "node" / "abi_probe.mjs"
            fn, required = first_abi_function(nmanifest)
            code_p, out_p, err_p = run_parts(
                node_args + [str(probe), str(nlib), fn, str(required)], env=base_env)
            probe_ok = code_p == 0 and "abi ok" in out_p
            ffi_pkg = ffi_modules / "ffi-napi"
            ffi_label = "ffi-napi"
            if not (ffi_pkg / "package.json").is_file():
                ffi_pkg = ffi_modules / "@2060.io" / "ffi-napi"
                ffi_label = "@2060.io/ffi-napi"
            try:
                ffi_version = json.loads((ffi_pkg / "package.json").read_text(encoding="utf-8")).get("version", "?")
            except (OSError, ValueError):
                ffi_version = "?"
            probe_detail = "%s@%s probe：%s" % (
                ffi_label, ffi_version, (out_p + (("\n" + err_p) if code_p != 0 else "")).strip()[-400:] or "无输出")
            replay = {}
            for label, root in [("orig", nrepo), ("wrap", wrap_repo)]:
                out_path = nwork / (label + ".jsonl")
                code_r, out_r, err_r = run_parts(
                    node_args + [str(ndriver), str(root), str(nunit),
                                 str(nport / "cases.jsonl"), str(out_path)], env=base_env)
                if code_r != 0:
                    replay_detail = "%s 驱动失败：%s" % (label, (out_r + err_r)[-400:])
                    break
                replay[label] = out_path.read_bytes()
            else:
                replay_ok = replay["orig"] == replay["wrap"]
                replay_detail = "%d 条用例逐行%s" % (
                    len((nport / "cases.jsonl").read_text(encoding="utf-8").splitlines()),
                    "一致" if replay_ok else "不一致")
        else:
            app_detail = probe_detail = replay_detail = nfail
        add("SUB1-NODE", "调用点 API 不变（Node ffi-napi）", app_ok, app_detail)
        add("SUB2-NODE", "稳定 ABI 加载（Node ffi-napi）", probe_ok, probe_detail)
        add("SUB3-NODE", "宿主行为一致（Node ffi-napi）", replay_ok, replay_detail)
    else:
        reason = "缺少 node 或 ffi-napi/ref-napi（设置 GOLANG_ANYTHING_FFI_NODE_MODULES）"
        add_host_failures("NODE", reason)

    # ------------------------------------------------------------------
    # S3: enable / disable / unit shadow, with running evidence only.
    # ------------------------------------------------------------------
    slug = repo / "textkit" / "slug.py"
    slug_before = sha256(slug)
    missing_lib = str(work / "missing" / ("libslug." + ("dll" if os.name == "nt" else "dylib" if sys.platform == "darwin" else "so")))
    enable_ok, enable_detail = False, "前置失败"
    enable_json = None
    if pre_ok:
        code, enable_json, out = run_json([BIN, "enable", port, "--json"])
        switch = (enable_json or {}).get("switch", "")
        unchanged = sha256(app) == app_hash
        # Without the wrapper on PYTHONPATH, only the enable block can reach Go.
        bad_code, bad_out = run([python, app], cwd=work, env=clean_env(
            str(repo), {"GOLANG_ANYTHING_MODE": "new", "GOLANG_ANYTHING_LIB": missing_lib}))
        routed = bad_code != 0 and ("OSError" in bad_out or "找不到" in bad_out)
        go_code, go_out = run([python, app], cwd=work, env=clean_env(
            str(repo), {"GOLANG_ANYTHING_MODE": "new"}))
        kill_code, kill_out = run([python, app], cwd=work, env=clean_env(
            str(repo), {switch: "original", "GOLANG_ANYTHING_LIB": missing_lib}))
        enable_ok = (code == 0 and enable_json is not None and unchanged and routed
                     and go_code == 0 and go_out == original_out
                     and kill_code == 0 and kill_out == original_out)
        enable_detail = ("enable 退出码 %d；app.py %s；mode=new+坏库 退出码 %d（证明走 Go）；"
                         "Go 输出与原实现%s；%s=original 回到原实现%s" % (
                             code, "未改" if unchanged else "被改", bad_code,
                             "一致" if go_out == original_out else "不同", switch or "(无开关)",
                             "一致" if kill_out == original_out else "不同"))
    else:
        enable_detail = "前置失败：" + (pre["build"][1] or "缺少 python3")
    add("SUB4", "enable", enable_ok, enable_detail)

    disable_ok, disable_detail = False, "前置失败"
    if pre_ok and enable_ok:
        code, disable_json, out = run_json([BIN, "disable", port, "--json"])
        after = sha256(slug)
        app_same = sha256(app) == app_hash
        normal_code, normal_out = run([python, app], cwd=work, env=clean_env(str(repo)))
        restored_flag = bool((disable_json or {}).get("restored"))
        disable_ok = (code == 0 and restored_flag and after == slug_before
                      and app_same and normal_code == 0 and normal_out == original_out)
        disable_detail = ("disable 退出码 %d；slug.py SHA-256 %s（enable 前 %s）；"
                          "app.py %s；关闭后输出与原实现%s" % (
                              code, "一致" if after == slug_before else "不同", slug_before,
                              "未改" if app_same else "被改",
                              "一致" if normal_out == original_out else "不同"))
    else:
        disable_detail = "前置失败：enable 未通过或构建失败"
    add("SUB5", "disable 字节级恢复", disable_ok, disable_detail)

    # Unit-level shadow: the original answers, Go is compared, diffs are shapes.
    shadow_ok, shadow_detail = False, "前置失败"
    if python and pre["build"][0] == 0 and disable_ok:
        shadow_path = work / "slug_shadow.py"
        shadow_code, shadow_out = run([BIN, "shadow", port, "--out", shadow_path, "--json"])
        client = work / "shadow_client.py"
        client.write_text(
            'import importlib.util, json, sys\n'
            'spec = importlib.util.spec_from_file_location("ga_shadow", sys.argv[1])\n'
            'module = importlib.util.module_from_spec(spec)\n'
            'spec.loader.exec_module(module)\n'
            'records = []\n'
            'module.on_mismatch(records.append)\n'
            'values = [module.slugify("Hello, World!"), module.truncate("abcdef", 3),\n'
            '          module.word_count("one two   three")]\n'
            'print(json.dumps({"values": values, "calls": module.stats["calls"],\n'
            '                  "mismatches": module.stats["mismatches"], "records": records},\n'
            '                 ensure_ascii=False))\n', encoding="utf-8")
        baseline_client = work / "baseline_client.py"
        baseline_client.write_text(
            'import json\n'
            'from textkit import slug\n'
            'print(json.dumps([slug.slugify("Hello, World!"), slug.truncate("abcdef", 3),\n'
            '                  slug.word_count("one two   three")], ensure_ascii=False))\n', encoding="utf-8")
        b_code, b_out = run([python, baseline_client], cwd=work, env=clean_env(str(repo)))
        try:
            baseline_values = json.loads(b_out.splitlines()[-1])
        except (ValueError, IndexError):
            baseline_values = None

        def shadow_run(extra):
            code, out = run([python, client, shadow_path], cwd=work,
                            env=clean_env(None, extra))
            try:
                return code, json.loads(out.splitlines()[-1]), out
            except (ValueError, IndexError):
                return code, None, out

        code, real, real_out = shadow_run({})
        fake = work / "fake_native.py"
        fake.write_text(
            'def slugify(*args, **kwargs):\n    return "GO-DIVERGED-SLUG"\n'
            'def truncate(*args, **kwargs):\n    return "GO-DIVERGED-TRUNC"\n'
            'def word_count(*args, **kwargs):\n    return 999\n', encoding="utf-8")
        fake_code, fake_res, _ = shadow_run({"GOLANG_ANYTHING_SHADOW_NATIVE": str(fake)})
        killed_code, killed, _ = shadow_run({
            "GOLANG_ANYTHING_UNIT_SLUG": "original",
            "GOLANG_ANYTHING_SHADOW_NATIVE": str(work / "missing.py")})
        records_json = json.dumps((fake_res or {}).get("records", []), ensure_ascii=False)
        shape_only = not any(secret in records_json for secret in
                             ["GO-DIVERGED", "Hello, World!", "hello-world", "abc..."])
        shadow_ok = (shadow_code == 0 and b_code == 0 and baseline_values is not None
                     and code == 0 and real is not None
                     and real.get("values") == baseline_values
                     and real.get("calls", 0) > 0 and real.get("mismatches") == 0
                     and fake_code == 0 and fake_res is not None
                     and fake_res.get("values") == baseline_values
                     and fake_res.get("mismatches", 0) > 0 and shape_only
                     and killed_code == 0 and killed is not None
                     and killed.get("calls") == 0
                     and killed.get("values") == baseline_values)
        shadow_detail = ("shadow %s；真实 Go：calls=%s mismatches=%s、客户端收原实现%s；"
                         "分歧 native：mismatches=%s、客户端仍收原实现%s、差异%s值；"
                         "kill switch calls=%s" % (
                             shadow_path.name,
                             (real or {}).get("calls"),
                             (real or {}).get("mismatches"),
                             "一致" if (real or {}).get("values") == baseline_values else "不同",
                             (fake_res or {}).get("mismatches"),
                             "一致" if (fake_res or {}).get("values") == baseline_values else "不同",
                             "不含" if shape_only else "含",
                             (killed or {}).get("calls")))
        if shadow_code != 0:
            shadow_detail += "；shadow 生成失败：" + shadow_out[-400:]
    else:
        shadow_detail = "前置失败：disable 未通过或构建失败"
    add("SUB6", "unit shadow", shadow_ok, shadow_detail)

    # ------------------------------------------------------------------
    # S3 on the native hosts: the same enable/disable/shadow contract for
    # Java JNA and Node ffi-napi, with running evidence only.
    # ------------------------------------------------------------------
    java_ready = bool(java and jna and "jfail" in dir() and not jfail
                      and "jmanifest" in dir() and jmanifest and "jlib" in dir() and jlib)
    if java_ready:
        verify_java_s3(jwork, jrepo, jport, jmanifest, jlib, java, jna)
    else:
        reason = "缺少可运行 JDK/JNA 或 S2 前置失败"
        if "jfail" in dir() and jfail:
            reason = jfail
        add_s3_host_failures("JAVA", reason)

    node_ready = bool(node and ffi_modules and "nfail" in dir() and not nfail
                      and "nmanifest" in dir() and nmanifest and "nlib" in dir() and nlib)
    if node_ready:
        verify_node_s3(nwork, nrepo, nport, nmanifest, nlib, node, ffi_modules)
    else:
        reason = "缺少 node/ffi-napi 或 S2 前置失败"
        if "nfail" in dir() and nfail:
            reason = nfail
        add_s3_host_failures("NODE", reason)

    # ------------------------------------------------------------------
    # S4 / SUB7: install the c-shared library and host wrapper into an
    # explicit project, then replay with the unchanged call site. Missing
    # library and broken ABI must exit nonzero.
    # ------------------------------------------------------------------
    sub7_ok = True
    sub7_detail = []

    pman = {}
    if (port / "golang-anything.json").is_file():
        try:
            pman = json.loads((port / "golang-anything.json").read_text(encoding="utf-8"))
        except ValueError:
            pman = {}
    py_lib_name = Path(shared_lib(port, pman)).name if pman else ""

    py_ok = False
    py_detail = "前置失败"
    if pre_ok and python and py_lib_name:
        pkg_target = work / "package-target"
        shutil.copytree(repo, pkg_target)
        pcode, pjson, pout = run_json(
            [BIN, "package", str(port), "--target", str(pkg_target), "--json"],
            cwd=work, env=clean_env())
        app_code, app_out = run([python, str(pkg_target / "app.py")],
                                cwd=work, env=clean_env(str(pkg_target)))
        wrapper = pkg_target / pman.get("unit", "textkit/slug.py")

        missing_port = work / "package-missing-port"
        shutil.copytree(port, missing_port)
        (missing_port / py_lib_name).unlink()
        missing_code, missing_out = run(
            [BIN, "package", str(missing_port), "--target", str(pkg_target)])

        bad_port = work / "package-bad-abi-port"
        shutil.copytree(port, bad_port)
        (bad_port / py_lib_name).write_bytes(b"not a shared library")
        bad_code, bad_out = run(
            [BIN, "package", str(bad_port), "--target", str(pkg_target)])

        py_ok = (pcode == 0 and pjson is not None and pjson.get("verified")
                 and pjson.get("abi") and pjson.get("replay")
                 and wrapper.is_file()
                 and app_code == 0 and app_out == original_out
                 and missing_code != 0 and bad_code != 0)
        py_detail = ("Python：安装退出码 %d、verified=%s、调用点输出%s；"
                     "缺库退出码 %d；坏 ABI 退出码 %d" % (
                         pcode, (pjson or {}).get("verified"),
                         "一致" if app_out == original_out else "不同",
                         missing_code, bad_code))
        if pcode != 0:
            py_detail += "；" + pout[-300:]
    sub7_ok = sub7_ok and py_ok
    sub7_detail.append(py_detail)

    # Java JNA host.
    java_ok = False
    java_detail = "未运行（缺少 JDK/JNA 或 S2 前置失败）"
    if java and jna and "jfail" in locals() and not jfail and app_orig is not None:
        jpkg_target = jwork / "package-target"
        shutil.copytree(jrepo, jpkg_target)
        jpcode, jpjson, jpout = run_json(
            [BIN, "package", str(jport), "--target", str(jpkg_target), "--json"],
            cwd=jwork, env=host_env({"GOLANG_ANYTHING_JNA": str(jna)}))
        jav_out = None
        jout = jerr = rerr = ""
        jclasses = jwork / "package-classes"
        jclasses.mkdir(exist_ok=True)
        jsources = [str(p) for p in jpkg_target.rglob("*.java")]
        jcode, jout, jerr = run_parts(
            [java[1], "-encoding", "UTF-8", "-cp", str(jna), "-d", str(jclasses)] + jsources)
        if jcode == 0:
            jenv = host_env({"GOLANG_ANYTHING_LIB": str(jpkg_target / jlib.name)})
            rcode, rout, rerr = run_parts(
                [java[0], "-Dfile.encoding=UTF-8", "-XX:-UsePerfData",
                 "-cp", str(jclasses) + os.pathsep + str(jna), "com.example.App"], env=jenv)
            if rcode == 0:
                jav_out = rout
        java_ok = (jpcode == 0 and jpjson is not None and jpjson.get("verified")
                   and jav_out == app_orig)
        java_detail = ("Java：安装退出码 %d、verified=%s、调用点输出%s" % (
            jpcode, (jpjson or {}).get("verified"),
            "一致" if jav_out == app_orig else "不同"))
        if jpcode != 0:
            java_detail += "；" + jpout[-300:]
        elif jav_out != app_orig:
            java_detail += "；javac/App：" + (jout + jerr + rerr)[-300:]
    elif java and jna:
        java_detail = "未运行（S2 的原始调用点输出不可用）"
    sub7_ok = sub7_ok and java_ok
    sub7_detail.append(java_detail)

    # Node ffi-napi host.
    node_ok = False
    node_detail = "未运行（缺少 node/ffi-napi 或 S2 前置失败）"
    if node and ffi_modules and "nfail" in locals() and not nfail:
        npkg_target = nwork / "package-target"
        shutil.copytree(nrepo, npkg_target)
        np_env = clean_env(None, {
            "NODE_PATH": str(ffi_modules),
            "GOLANG_ANYTHING_FFI_NODE_MODULES": str(ffi_modules),
            "NODE_NO_WARNINGS": "1",
        })
        npcode, npjson, npout = run_json(
            [BIN, "package", str(nport), "--target", str(npkg_target), "--json"],
            cwd=nwork, env=np_env)
        orig_code, orig_out, _ = run_parts(
            node_args + ["app.mjs"], cwd=nrepo,
            env=host_env({"NODE_PATH": str(ffi_modules), "NODE_NO_WARNINGS": "1"}))
        pkg_code, pkg_out, pkg_err = run_parts(
            node_args + ["app.mjs"], cwd=npkg_target,
            env=host_env({"NODE_PATH": str(ffi_modules), "NODE_NO_WARNINGS": "1"}))
        node_ok = (npcode == 0 and npjson is not None and npjson.get("verified")
                   and orig_code == 0 and pkg_code == 0 and pkg_out == orig_out)
        node_detail = ("Node：安装退出码 %d、verified=%s、调用点输出%s" % (
            npcode, (npjson or {}).get("verified"),
            "一致" if pkg_out == orig_out else "不同"))
        if npcode != 0:
            node_detail += "；" + npout[-300:]
        elif pkg_code != 0 or pkg_out != orig_out:
            node_detail += "；node：" + pkg_err[-300:]
    sub7_ok = sub7_ok and node_ok
    sub7_detail.append(node_detail)
    add("SUB7", "package", sub7_ok, "；".join(sub7_detail))

    # ------------------------------------------------------------------
    # SUB8: the c-shared bridge may use cgo in cabi/, but the pure Go port
    # files must still have no cgo/unsafe. Gate's `pure` check is the
    # independent evidence, and contaminating port.go must fail it.
    # ------------------------------------------------------------------
    pure = check_by_name(gate_json, "pure") if gate_json else None
    unsafe_check = check_by_name(gate_json, "unsafe") if gate_json else None
    port_src = (port / "port.go").read_text(encoding="utf-8") if (port / "port.go").is_file() else ""
    bridge_path = port / "cabi" / "cabi.go"
    bridge_src = bridge_path.read_text(encoding="utf-8") if bridge_path.is_file() else ""
    port_clean = not any(token in port_src for token in
                         ['import "C"', '"unsafe"', "//go:linkname"])
    bridge_cgo = ('import "C"' in bridge_src and "//export GoCall" in bridge_src
                  and "//export GoFree" in bridge_src)
    neg_ok = False
    neg_detail = "未运行"
    if (port / "port.go").is_file():
        pure_bad = work / "pure-bad-port"
        if pure_bad.exists():
            shutil.rmtree(pure_bad)
        shutil.copytree(port, pure_bad)
        (pure_bad / "port.go").write_text(port_src + '\nimport "C"\n', encoding="utf-8")
        neg_code, neg_json, neg_out = run_json([BIN, "gate", str(pure_bad), "--json"])
        neg_pure = check_by_name(neg_json, "pure")
        neg_ok = (neg_code != 0 and neg_pure is not None and not neg_pure.get("passed"))
        neg_detail = "污染 port.go 后 gate 退出码 %d、pure %s" % (
            neg_code, "FAIL" if (neg_pure and not neg_pure.get("passed")) else "未失败")
    sub8_ok = bool(pure and pure.get("passed")) and bool(unsafe_check and unsafe_check.get("passed")) \
        and port_clean and bridge_cgo and neg_ok
    add("SUB8", "pure port gate", sub8_ok,
        "gate pure=%s、unsafe=%s；port.go %s cgo/unsafe；cabi/ 回桥 cgo=%s；%s" % (
            "PASS" if pure and pure.get("passed") else "FAIL",
            "PASS" if unsafe_check and unsafe_check.get("passed") else "FAIL",
            "无" if port_clean else "含",
            "允许" if bridge_cgo else "缺失",
            neg_detail))

    # ------------------------------------------------------------------
    # S5 / WASM: bridge --kind wasm, the JS wrapper at the original module
    # path, gate's wasm/pure checks, and package install + replay. There is
    # no FFI here: Node loads Go's WASM module through wasm_exec.cjs.
    # ------------------------------------------------------------------
    wasm_fixture = ROOT / "testdata" / "sub5" / "ts"
    wwork = Path(tempfile.mkdtemp(prefix="ga-subst-wasm-"))
    wrepo = wwork / "repo"
    wport = wwork / "port"
    shutil.copytree(wasm_fixture, wrepo)
    wmanifest = {}
    wfail = ""
    wbuild = run([BIN, "bridge", wrepo, "textkit/wasm.ts", "--kind", "wasm", "--out", wport])
    if wbuild[0] != 0:
        wfail = "bridge 失败：" + wbuild[1][-500:]
    else:
        shutil.copy(wasm_fixture / "port.go", wport / "port.go")
        wbuild = run([BIN, "record", wport])
        if wbuild[0] != 0:
            wfail = "record 失败：" + wbuild[1][-500:]
        else:
            wbuild = run([BIN, "build", wport, "--kind", "wasm"])
            if wbuild[0] != 0:
                wfail = "build 失败：" + wbuild[1][-500:]
            else:
                wmanifest = json.loads((wport / "golang-anything.json").read_text(encoding="utf-8"))
    wn = find_node()
    wnode_args = [wn, "--experimental-strip-types", "--no-warnings"] if wn else []
    wasm_path = wasm_module(wport, wmanifest) if wmanifest else None
    wasm_exec = wport / "wasm_exec.cjs"
    wasm_env = host_env({"NODE_NO_WARNINGS": "1"})
    if wasm_path:
        wasm_env["GOLANG_ANYTHING_WASM"] = str(wasm_path)
        wasm_env["GOLANG_ANYTHING_WASM_EXEC"] = str(wasm_exec)

    wrap_repo = wwork / "wrap-repo"
    wasm_out_orig = ""
    wasm_app_ok, wasm_app_detail = False, wfail or "未运行"
    if not wfail and wn:
        shutil.copytree(wrepo, wrap_repo)
        wwrapper = wport / "wrapper" / "wasm" / "textkit" / "wasm.ts"
        shutil.copy(wwrapper, wrap_repo / "textkit" / "wasm.ts")
        wapp = wrepo / "app.mjs"
        wapp_hash = sha256(wapp)
        code_o, out_o, _ = run_parts(wnode_args + ["app.mjs"], cwd=wrepo,
                                     env=host_env({"NODE_NO_WARNINGS": "1"}))
        code_w, out_w, err_w = run_parts(wnode_args + ["app.mjs"], cwd=wrap_repo,
                                         env=wasm_env)
        wasm_out_orig = out_o
        wasm_app_ok = (code_o == 0 and code_w == 0 and out_o == out_w
                       and sha256(wapp) == wapp_hash)
        wasm_app_detail = "app.mjs %s；原实现与 WASM 回桥 stdout %s（%d/%d 字节）%s" % (
            "未修改" if sha256(wapp) == wapp_hash else "被修改",
            "一致" if out_o == out_w else "不同", len(out_o), len(out_w),
            ("" if code_w == 0 else "；" + err_w[-300:]))
    elif not wn:
        wasm_app_detail = "缺少 node"
    add("SUB1-WASM", "调用点 API 不变（Go WASM）", wasm_app_ok, wasm_app_detail)

    wgate_json = None
    if not wfail:
        code, out = run([BIN, "gate", str(wport), "--json"])
        try:
            wgate_json = json.loads(out)
        except ValueError:
            wgate_json = None
    wasm_check = check_by_name(wgate_json, "wasm") if wgate_json else None
    wprobe_ok, wprobe_detail = False, wfail or "未运行"
    if not wfail and wn:
        probe = wport / "wrapper" / "wasm" / "abi_probe.mjs"
        fn, required = first_abi_function(wmanifest)
        code_p, out_p, err_p = run_parts(
            wnode_args + [str(probe), str(wasm_path), fn, str(required)], env=wasm_env)
        wprobe_ok = code_p == 0 and "abi ok" in out_p
        wprobe_detail = (out_p + (("\n" + err_p) if code_p != 0 else "")).strip()[-400:] or "无输出"
    add("SUB2-WASM", "稳定 ABI 加载（Go WASM）",
        bool(wasm_check and wasm_check.get("passed")) and wprobe_ok,
        "gate wasm=%s；%s probe：%s" % (
            "PASS" if wasm_check and wasm_check.get("passed") else "FAIL",
            "WASM" if wn else "缺少 node", wprobe_detail))

    wreplay_ok, wreplay_detail = False, wfail or "未运行"
    if not wfail and wn:
        wdriver = wport / ".golang-anything" / "record_driver.mjs"
        wcases = wport / "cases.jsonl"
        wfiles = {}
        for label, root, env in [
                ("orig", wrepo, host_env({"NODE_NO_WARNINGS": "1"})),
                ("wasm", wrap_repo, wasm_env)]:
            out_path = wwork / (label + ".jsonl")
            code_r, out_r, err_r = run_parts(
                wnode_args + [str(wdriver), str(root), "textkit/wasm.ts",
                              str(wcases), str(out_path)], env=env)
            if code_r != 0:
                wreplay_detail = "%s 驱动失败：%s" % (label, (out_r + err_r)[-400:])
                break
            wfiles[label] = out_path.read_bytes()
        else:
            wreplay_ok = wfiles["orig"] == wfiles["wasm"]
            wreplay_detail = "%d 条用例逐行%s" % (
                len(wcases.read_text(encoding="utf-8").splitlines()),
                "一致" if wreplay_ok else "不一致")
    add("SUB3-WASM", "宿主行为一致（Go WASM）", wreplay_ok, wreplay_detail)

    # S3 on the WASM backend: enable writes the kill-switch block into the
    # original unit and rebinds its top-level functions to the WASM wrapper.
    # The call site stays unchanged; disable restores the original bytes.
    wunit = wrepo / "textkit" / "wasm.ts"
    wapp = wrepo / "app.mjs"
    wunit_before, wapp_before = sha256(wunit), sha256(wapp)
    wenable_ok, wenable_detail = False, wfail or "未运行"
    wdisable_ok, wdisable_detail = False, wfail or "未运行"
    if not wfail and wn:
        wecode, wejson, weout = run_json([BIN, "enable", str(wport), "--json"])
        wswitch = (wejson or {}).get("switch", "")
        wgcode, wgout, wgerr = run_parts(wnode_args + ["app.mjs"], cwd=wrepo, env=wasm_env)
        wmissing = wwork / "wasm-missing" / (wasm_path.name if wasm_path else "missing.wasm")
        wbad_env = host_env({"NODE_NO_WARNINGS": "1", "GOLANG_ANYTHING_MODE": "new",
                             "GOLANG_ANYTHING_WASM": str(wmissing)})
        wbcode, wbout, _ = run_parts(wnode_args + ["app.mjs"], cwd=wrepo, env=wbad_env)
        wkill_env = host_env({"NODE_NO_WARNINGS": "1", "GOLANG_ANYTHING_WASM": str(wmissing)})
        if wswitch:
            wkill_env[wswitch] = "original"
        wkcode, wkout, _ = run_parts(wnode_args + ["app.mjs"], cwd=wrepo, env=wkill_env)
        wfirst = wunit.read_bytes()
        run([BIN, "enable", str(wport)])
        wrepeat = wunit.read_bytes() == wfirst
        wenable_ok = (wecode == 0 and wejson is not None
                      and sha256(wapp) == wapp_before and sha256(wunit) != wunit_before
                      and wgcode == 0 and wgout == wasm_out_orig
                      and wbcode != 0 and wkcode == 0 and wkout == wasm_out_orig and wrepeat)
        wenable_detail = (
            "enable 退出码 %d；app.mjs %s；wasm.ts 已写入开关块；Go 输出与原实现%s；"
            "mode=new+坏 WASM 退出码 %d（证明走 Go）；%s=original 回到原实现%s；重复 enable %s" % (
                wecode, "未改" if sha256(wapp) == wapp_before else "被改",
                "一致" if wgout == wasm_out_orig else "不同", wbcode, wswitch or "(无开关)",
                "一致" if wkout == wasm_out_orig else "不同",
                "只留一个块" if wrepeat else "叠加了"))
        if wgcode != 0:
            wenable_detail += "；Go 运行失败：" + wgerr[-300:]
        wdcode, wdjson, wdout = run_json([BIN, "disable", str(wport), "--json"])
        wrestored = sha256(wunit) == wunit_before
        wncode, wnout, _ = run_parts(wnode_args + ["app.mjs"], cwd=wrepo,
                                     env=host_env({"NODE_NO_WARNINGS": "1"}))
        wdisable_ok = (wdcode == 0 and bool((wdjson or {}).get("restored")) and wrestored
                       and sha256(wapp) == wapp_before and wncode == 0
                       and wnout == wasm_out_orig)
        wdisable_detail = (
            "disable 退出码 %d；wasm.ts SHA-256 %s（enable 前 %s）；app.mjs %s；关闭后输出与原实现%s" % (
                wdcode, "一致" if wrestored else "不同", wunit_before,
                "未改" if sha256(wapp) == wapp_before else "被改",
                "一致" if wnout == wasm_out_orig else "不同"))
    add("SUB4-WASM", "enable（Go WASM）", wenable_ok, wenable_detail)
    add("SUB5-WASM", "disable 字节级恢复（Go WASM）", wdisable_ok, wdisable_detail)

    wshadow_ok, wshadow_detail = False, wfail or "未运行"
    if not wfail and wn:
        wshadow = wwork / "wasm_shadow.mjs"
        wscode, wsout = run([BIN, "shadow", str(wport), "--out", str(wshadow), "--json"])
        wbaseline_client = wrepo / "s3_wasm_baseline_client.mjs"
        wbaseline_client.write_text(WASM_BASELINE_CLIENT, encoding="utf-8")
        wb2code, wb2out, _ = run_parts(
            wnode_args + [str(wbaseline_client)], cwd=wrepo,
            env=host_env({"NODE_NO_WARNINGS": "1"}))
        try:
            wparsed = json.loads(wb2out.strip().splitlines()[-1])
            wbaseline_values = wparsed.get("values")
            wbaseline_error = wparsed.get("error")
        except (ValueError, IndexError):
            wbaseline_values = wbaseline_error = None
        wclient = wwork / "s3_wasm_shadow_client.mjs"
        wclient.write_text(WASM_SHADOW_CLIENT, encoding="utf-8")

        def wasm_shadow_run(extra):
            code, out, err = run_parts(wnode_args + [str(wclient), str(wshadow)],
                                       cwd=wwork, env=host_env(extra))
            try:
                return code, json.loads(out.strip().splitlines()[-1]), out
            except (ValueError, IndexError):
                return code, None, out + err

        wrcode, wreal, wrout = wasm_shadow_run(
            {"NODE_NO_WARNINGS": "1", "GOLANG_ANYTHING_WASM": str(wasm_path)})
        wfake = wwork / "s3_wasm_fake_native.mjs"
        wfake.write_text(WASM_FAKE, encoding="utf-8")
        wfcode, wfake_res, wfout = wasm_shadow_run(
            {"NODE_NO_WARNINGS": "1", "GOLANG_ANYTHING_SHADOW_NATIVE": str(wfake)})
        wkill_extra = {"NODE_NO_WARNINGS": "1",
                       "GOLANG_ANYTHING_SHADOW_NATIVE": str(wwork / "missing.mjs")}
        if wswitch:
            wkill_extra[wswitch] = "original"
        wk2code, wkilled, wkout2 = wasm_shadow_run(wkill_extra)
        wrecords_json = json.dumps((wfake_res or {}).get("records", []), ensure_ascii=False)
        wshape_only = not any(secret in wrecords_json for secret in
                              ["GO-DIVERGED", "héllo", "世界", "a😀b"])
        wshadow_ok = (wscode == 0 and wb2code == 0 and wbaseline_values is not None
                      and wrcode == 0 and wreal is not None
                      and wreal.get("values") == wbaseline_values
                      and wreal.get("error") == wbaseline_error
                      and wreal.get("calls", 0) > 0 and wreal.get("mismatches") == 0
                      and wfcode == 0 and wfake_res is not None
                      and wfake_res.get("values") == wbaseline_values
                      and wfake_res.get("mismatches", 0) > 0 and wshape_only
                      and wk2code == 0 and wkilled is not None
                      and wkilled.get("calls") == 0
                      and wkilled.get("values") == wbaseline_values)
        wshadow_detail = (
            "shadow %s；真实 Go：calls=%s mismatches=%s、客户端收原实现%s；"
            "分歧 native：mismatches=%s、客户端仍收原实现%s、差异%s值；kill switch calls=%s" % (
                wshadow.name, (wreal or {}).get("calls"), (wreal or {}).get("mismatches"),
                "一致" if (wreal or {}).get("values") == wbaseline_values else "不同",
                (wfake_res or {}).get("mismatches"),
                "一致" if (wfake_res or {}).get("values") == wbaseline_values else "不同",
                "不含" if wshape_only else "含", (wkilled or {}).get("calls")))
        if wscode != 0:
            wshadow_detail += "；shadow 生成失败：" + wsout[-300:]
    add("SUB6-WASM", "unit shadow（Go WASM）", wshadow_ok, wshadow_detail)

    wpackage_ok, wpackage_detail = False, wfail or "未运行"
    if not wfail and wn:
        wpkg_target = wwork / "package-target"
        shutil.copytree(wrepo, wpkg_target)
        wpcode, wpjson, wpout = run_json(
            [BIN, "package", str(wport), "--target", str(wpkg_target), "--json"],
            cwd=wwork, env=host_env())
        wpkg_code, wpkg_out, wpkg_err = run_parts(
            wnode_args + ["app.mjs"], cwd=wpkg_target,
            env=host_env({"NODE_NO_WARNINGS": "1"}))

        wmissing = wwork / "wasm-missing-port"
        shutil.copytree(wport, wmissing)
        (wmissing / wasm_path.name).unlink()
        wmissing_code, _ = run(
            [BIN, "package", str(wmissing), "--target", str(wpkg_target)])

        wbad = wwork / "wasm-bad-port"
        shutil.copytree(wport, wbad)
        (wbad / wasm_path.name).write_bytes(b"not a wasm module")
        wbad_code, _ = run(
            [BIN, "package", str(wbad), "--target", str(wpkg_target)])
        wpackage_ok = (wpcode == 0 and wpjson is not None and wpjson.get("verified")
                       and wpjson.get("abi") and wpjson.get("replay")
                       and wpkg_code == 0 and wpkg_out == wasm_out_orig
                       and wmissing_code != 0 and wbad_code != 0)
        wpackage_detail = ("WASM：安装退出码 %d、verified=%s、调用点输出%s；"
                           "缺 WASM 退出码 %d；坏 WASM 退出码 %d" % (
                               wpcode, (wpjson or {}).get("verified"),
                               "一致" if wpkg_out == wasm_out_orig else "不同",
                               wmissing_code, wbad_code))
        if wpcode != 0:
            wpackage_detail += "；" + wpout[-300:]
    add("SUB7-WASM", "package（Go WASM）", wpackage_ok, wpackage_detail)

    wpure = check_by_name(wgate_json, "pure") if wgate_json else None
    wport_src = (wport / "port.go").read_text(encoding="utf-8") if (wport / "port.go").is_file() else ""
    wbridge_src = (wport / "wasm" / "main.go").read_text(encoding="utf-8") if (wport / "wasm" / "main.go").is_file() else ""
    wport_clean = not any(token in wport_src for token in
                          ['import "C"', '"unsafe"', "//go:linkname"])
    # 生成器把 GoCall/GoFree 放进一张注册表（js.Global().Set("GoCall", ...) 的
    # 旧写法已改），两种形态都算：文件必须有 js && wasm、syscall/js 和两个名字。
    wbridge_ok = ("//go:build js && wasm" in wbridge_src
                  and '"syscall/js"' in wbridge_src
                  and '"GoCall"' in wbridge_src
                  and '"GoFree"' in wbridge_src)
    wneg_ok, wneg_detail = False, "未运行"
    if (wport / "port.go").is_file():
        wpure_bad = wwork / "wasm-pure-bad"
        if wpure_bad.exists():
            shutil.rmtree(wpure_bad)
        shutil.copytree(wport, wpure_bad)
        (wpure_bad / "port.go").write_text(wport_src + '\nimport "C"\n', encoding="utf-8")
        wneg_code, wneg_json, wneg_out = run_json([BIN, "gate", str(wpure_bad), "--json"])
        wneg_pure = check_by_name(wneg_json, "pure")
        wneg_ok = (wneg_code != 0 and wneg_pure is not None and not wneg_pure.get("passed"))
        wneg_detail = "污染 port.go 后 gate 退出码 %d、pure %s" % (
            wneg_code, "FAIL" if (wneg_pure and not wneg_pure.get("passed")) else "未失败")
    add("SUB8-WASM", "pure port gate（Go WASM）",
        bool(wpure and wpure.get("passed")) and wport_clean and wbridge_ok and wneg_ok,
        "gate pure=%s；port.go %s cgo/unsafe；wasm/ 回桥 syscall/js=%s；%s" % (
            "PASS" if wpure and wpure.get("passed") else "FAIL",
            "无" if wport_clean else "含", "允许" if wbridge_ok else "缺失", wneg_detail))

# ---------------------------------------------------------------------------
# S6: opaque handle protocol for classes, instance methods, custom enums and
# complex containers. Each host runs the unchanged call site against the
# generated wrapper; the Python check also exercises release/finalizer/thread
# rules. A missing host runtime is a FAIL, never a documentation pass.

cwork = Path(tempfile.mkdtemp(prefix="ga-subst-classes-"))
python_bin = shutil.which("python3") or shutil.which("python")
node_bin = find_node()

PY_CLASS_LIFECYCLE = '''import gc
import threading
import wallet
from wallet import Wallet


def stats():
    return wallet._ga_stats()["handles"]


base = stats()
w = Wallet("x", 5)
h = w._ga_handle
print("refs", wallet._ga_info(h)["refs"])
w.close()
try:
    w.balance
except ReferenceError:
    print("released True")
else:
    print("released False")
print("stats_back", stats() == base)


def churn():
    for _ in range(40):
        Wallet("t").deposit(1)


churn()
gc.collect()
print("finalized", stats() == base)
w = Wallet("t")
threads = [threading.Thread(target=lambda: [w.deposit(1) for _ in range(100)]) for _ in range(8)]
for thread in threads:
    thread.start()
for thread in threads:
    thread.join()
print("concurrent", w.balance)
w.close()
gc.collect()
print("done", stats() == base)
'''
PY_CLASS_LIFECYCLE_WANT = '''refs 1
released True
stats_back True
finalized True
concurrent 800
done True'''

NODE_CLASS_LIFECYCLE = '''import { Wallet } from './textkit/wallet.ts';
const stats = () => JSON.parse(globalThis.GoCall('__ga_stats', '[]')).ok.handles;
const base = stats();
let released = false;
const w = new Wallet('x', 5);
w.dispose();
try {
  w.balance();
} catch (e) {
  released = e.constructor.name === 'ReferenceError';
}
console.log('released', released);
console.log('stats_back', stats() === base);
const held = Array.from({ length: 20 }, () => new Wallet('h'));
console.log('held', stats() - base === 20);
for (const item of held) item.dispose();
console.log('drained', stats() === base);
'''
NODE_CLASS_LIFECYCLE_WANT = '''released true
stats_back true
held true
drained true'''


def class_python_check():
    if not python_bin:
        return False, "没有 python3/python"
    repo = cwork / "py" / "repo"
    port = cwork / "py" / "port"
    shutil.copytree(ROOT / "testdata" / "sub6" / "python", repo)
    code, out = run([BIN, "bridge", str(repo), "wallet.py", "--kind", "c-shared", "--out", str(port)])
    if code != 0:
        return False, "bridge 退出码 %d：%s" % (code, out[-300:])
    shutil.copy(repo / "port.go", port / "port.go")
    code, out = run([BIN, "build", str(port), "--kind", "c-shared"])
    if code != 0:
        return False, "build 退出码 %d：%s" % (code, out[-300:])
    orig_code, orig_out, _ = run_parts([python_bin, str(repo / "app.py")], cwd=repo, env=clean_env())
    wrap_env = clean_env(str(port / "wrapper") + os.pathsep + str(repo))
    wrap_code, wrap_out, _ = run_parts([python_bin, str(repo / "app.py")], cwd=repo, env=wrap_env)
    lifecycle = cwork / "py" / "lifecycle.py"
    lifecycle.write_text(PY_CLASS_LIFECYCLE, encoding="utf-8")
    life_code, life_out, life_err = run_parts([python_bin, str(lifecycle)], cwd=cwork / "py",
                                              env=clean_env(str(port / "wrapper")))
    life_ok = life_code == 0 and life_out.strip() == PY_CLASS_LIFECYCLE_WANT
    ok = (orig_code == 0 and wrap_code == 0 and orig_out == wrap_out and life_ok
          and "Currency.EUR True" in wrap_out and "ValueError: insufficient funds" in wrap_out)
    detail = ("app.py 未改；原实现与 ctypes 输出%s；枚举/字段/容器/错误映射%s；"
              "生命周期(refs/release/finalizer/8线程=800)%s" % (
                  "一致" if orig_out == wrap_out else "不同",
                  "到达" if ok else "不完整",
                  "通过" if life_ok else "失败：" + (life_out + life_err)[-200:]))
    return ok, detail


def class_node_checks():
    if not node_bin:
        return False, "没有 node"
    node_args = [node_bin, "--experimental-strip-types", "--no-warnings"]
    repo = cwork / "node" / "repo"
    port = cwork / "node" / "port"
    shutil.copytree(ROOT / "testdata" / "sub6" / "ts", repo)
    code, out = run([BIN, "bridge", str(repo), "textkit/wallet.ts", "--kind", "wasm", "--out", str(port)])
    if code != 0:
        return False, "WASM bridge 退出码 %d：%s" % (code, out[-300:])
    shutil.copy(repo / "port.go", port / "port.go")
    code, out = run([BIN, "build", str(port), "--kind", "wasm"])
    if code != 0:
        return False, "WASM build 退出码 %d：%s" % (code, out[-300:])
    manifest = json.loads((port / "golang-anything.json").read_text(encoding="utf-8"))
    wasm = port / (manifest["package"].replace("-", "_") + ".wasm")
    exec_path = port / "wasm_exec.cjs"
    wasm_env = host_env({"GOLANG_ANYTHING_WASM": str(wasm),
                         "GOLANG_ANYTHING_WASM_EXEC": str(exec_path),
                         "NODE_NO_WARNINGS": "1"})
    orig_code, orig_out, _ = run_parts(node_args + ["app.mjs"], cwd=repo,
                                       env=clean_env(extra={"NODE_NO_WARNINGS": "1"}))
    wrap_repo = cwork / "node" / "wrap"
    shutil.copytree(repo, wrap_repo)
    shutil.copy(port / "wrapper" / "wasm" / "textkit" / "wallet.ts", wrap_repo / "textkit" / "wallet.ts")
    wrap_code, wrap_out, wrap_err = run_parts(node_args + ["app.mjs"], cwd=wrap_repo, env=wasm_env)
    lifecycle = wrap_repo / "lifecycle.mjs"
    lifecycle.write_text(NODE_CLASS_LIFECYCLE, encoding="utf-8")
    life_code, life_out, life_err = run_parts(node_args + ["lifecycle.mjs"], cwd=wrap_repo, env=wasm_env)
    life_ok = life_code == 0 and life_out.strip() == NODE_CLASS_LIFECYCLE_WANT
    wasm_ok = (orig_code == 0 and wrap_code == 0 and orig_out == wrap_out and life_ok
               and "usd true" in wrap_out and "eur true" in wrap_out
               and "RangeError: insufficient funds" in wrap_out)

    ffi_ok, ffi_detail = False, "未运行"
    modules = find_ffi_node_modules()
    if modules:
        fport = cwork / "node" / "ffi-port"
        code, out = run([BIN, "bridge", str(repo), "textkit/wallet.ts", "--kind", "c-shared", "--out", str(fport)])
        if code == 0:
            shutil.copy(repo / "port.go", fport / "port.go")
            code, out = run([BIN, "build", str(fport), "--kind", "c-shared"])
        if code == 0:
            fmanifest = json.loads((fport / "golang-anything.json").read_text(encoding="utf-8"))
            lib = shared_lib(fport, fmanifest)
            fwrap = cwork / "node" / "ffi-wrap"
            shutil.copytree(repo, fwrap)
            shutil.copy(fport / "wrapper" / "node" / "textkit" / "wallet.ts", fwrap / "textkit" / "wallet.ts")
            fenv = host_env({"NODE_PATH": str(modules), "GOLANG_ANYTHING_LIB": str(lib),
                             "NODE_NO_WARNINGS": "1"})
            fcode, fout, ferr = run_parts(node_args + ["app.mjs"], cwd=fwrap, env=fenv)
            ffi_ok = fcode == 0 and fout == orig_out
            ffi_detail = "ffi-napi 输出%s" % ("一致" if ffi_ok else "不同：" + (fout + ferr)[-200:])
        else:
            ffi_detail = "ffi-napi bridge/build 退出码 %d：%s" % (code, out[-200:])
    else:
        ffi_detail = "缺少 ffi-napi"
    ok = wasm_ok and ffi_ok
    detail = ("WASM：app.mjs 未改、输出%s、枚举/Map/dispose/身份%s；%s" % (
        "一致" if orig_out == wrap_out else "不同",
        "通过" if life_ok else "失败",
        ffi_detail))
    return ok, detail


def class_java_check():
    found = find_java()
    jna = find_jna()
    if not found:
        return False, "没有可运行的 JDK"
    if not jna:
        return False, "没有 JNA jar（设置 GOLANG_ANYTHING_JNA）"
    java, javac = found
    repo = cwork / "java" / "repo"
    port = cwork / "java" / "port"
    shutil.copytree(ROOT / "testdata" / "sub6" / "java", repo)
    code, out = run([BIN, "bridge", str(repo), "demo/src/main/java/com/example/Wallet.java",
                     "--kind", "c-shared", "--out", str(port)])
    if code != 0:
        return False, "bridge 退出码 %d：%s" % (code, out[-300:])
    shutil.copy(repo / "port.go", port / "port.go")
    code, out = run([BIN, "build", str(port), "--kind", "c-shared"])
    if code != 0:
        return False, "build 退出码 %d：%s" % (code, out[-300:])
    manifest = json.loads((port / "golang-anything.json").read_text(encoding="utf-8"))
    lib = shared_lib(port, manifest)
    wrap_repo = cwork / "java" / "wrap"
    shutil.copytree(repo, wrap_repo)
    for name in ["Wallet.java", "Currency.java"]:
        shutil.copy(port / "wrapper" / "java" / "com" / "example" / name,
                    wrap_repo / "demo" / "src" / "main" / "java" / "com" / "example" / name)

    def compile_tree(root, classes, with_jna):
        classes.mkdir(parents=True, exist_ok=True)
        sources = [str(p) for p in root.rglob("*.java")]
        args = [javac, "-encoding", "UTF-8", "-d", str(classes)]
        if with_jna:
            args += ["-cp", str(jna)]
        args += sources
        return run(args)

    orig_classes = cwork / "java" / "classes-orig"
    wrap_classes = cwork / "java" / "classes-wrap"
    ocode, oout = compile_tree(repo, orig_classes, False)
    wcode, wout = compile_tree(wrap_repo, wrap_classes, True)
    if ocode != 0 or wcode != 0:
        return False, "javac 失败：%s" % ((oout if ocode else wout)[-400:])
    env = host_env({"GOLANG_ANYTHING_LIB": str(lib)})
    jargs = ["-Dfile.encoding=UTF-8", "-XX:-UsePerfData"]
    ocode, oout, _ = run_parts([java] + jargs + ["-cp", str(orig_classes), "com.example.App"], env=env)
    wcode, wout, werr = run_parts([java] + jargs + [
        "-cp", str(wrap_classes) + os.pathsep + str(jna), "com.example.App"], env=env)
    ok = (ocode == 0 and wcode == 0 and oout == wout
          and "IllegalArgumentException: insufficient funds" in wout
          and "EUR true" in wout)
    return ok, ("App.java 未改；原实现与 JNA 输出%s；枚举/List/Cleaner%s；错误映射%s" % (
        "一致" if oout == wout else "不同",
        "通过" if ok else "不完整",
        "到达" if "IllegalArgumentException" in wout else "缺失"))


ok, detail = class_python_check()
add("SUB16", "类句柄（Python ctypes）", ok, detail)
lifecycle_ok = ok and "生命周期" in detail and "通过" in detail
add("SUB17", "句柄 release/finalizer/线程", lifecycle_ok, detail)
ok, detail = class_node_checks()
add("SUB18", "类句柄（Node WASM + ffi-napi）", ok, detail)
ok, detail = class_java_check()
add("SUB19", "类句柄（Java JNA）", ok, detail)

failed = [c for c in checks if not c["passed"]]
print(f"{'ID':<5} {'RESULT':<6} CHECK")
for c in checks:
    print(f"{c['id']:<5} {'PASS' if c['passed'] else 'FAIL':<6} {c['name']}: {c['detail']}")
REPORT.write_text(json.dumps({"schema": "golang-anything/substitutability@1",
    "passed": not failed, "checks": checks}, indent=2, ensure_ascii=False) + "\n")
print(f"\n{len(checks)-len(failed)}/{len(checks)} PASS; report: {REPORT}")
sys.exit(0 if not failed else 1)
