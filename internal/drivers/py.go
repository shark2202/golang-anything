// Package drivers 保存 record 运行的源语言程序。它们是固定模板：
// 用例文件给出函数名和参数，因此无需按单元生成。
package drivers

// PythonRecord 是 Python 的录制驱动。argv：源根目录、点分模块名、
// 参数为源根目录、点分模块名、输入用例、输出用例。它按调用方的方式导入模块，并记录每次
// 记录每次调用返回或抛出的内容。
const PythonRecord = `# 由 golang-anything 生成。为 record 运行原始模块。
import asyncio
import base64
import contextlib
import importlib
import inspect
import io
import json
import math
import os
import sys
import types


def dec(v):
    if isinstance(v, dict):
        if len(v) == 1 and "$num" in v:
            s = v["$num"]
            if s == "NaN":
                return float("nan")
            if s == "Infinity":
                return float("inf")
            if s == "-Infinity":
                return -float("inf")
            if s == "-0":
                return -0.0
        if len(v) == 1 and "$bytes" in v:
            return base64.b64decode(v["$bytes"])
        return {k: dec(x) for k, x in v.items()}
    if isinstance(v, list):
        return [dec(x) for x in v]
    return v


def enc(v):
    handle = getattr(v, "__ga_handle__", None) if callable(v) else None
    if handle is not None:
        return {"$callback": handle}
    if v is None or isinstance(v, bool):
        return v
    if isinstance(v, str):
        if any(0xD800 <= ord(ch) <= 0xDFFF for ch in v):
            return {"$repr": repr(v)}
        return v
    if isinstance(v, int):
        return v
    if isinstance(v, float):
        if math.isnan(v):
            return {"$num": "NaN"}
        if math.isinf(v):
            return {"$num": "Infinity" if v > 0 else "-Infinity"}
        if v == 0.0 and math.copysign(1.0, v) < 0:
            return {"$num": "-0"}
        return v
    if isinstance(v, (bytes, bytearray)):
        return {"$bytes": base64.b64encode(bytes(v)).decode("ascii")}
    if isinstance(v, (list, tuple)):
        return [enc(x) for x in v]
    if isinstance(v, (set, frozenset)):
        return {"$repr": "set(" + repr(sorted(v, key=repr)) + ")"}
    if isinstance(v, dict):
        if all(isinstance(k, str) for k in v):
            return {k: enc(x) for k, x in v.items()}
        return {"$repr": repr(v)}
    return {"$repr": repr(v)}


def coverage_start():
    out_dir = os.environ.get("GOLANG_ANYTHING_COVERAGE") or os.environ.get("RUST_ANYTHING_COVERAGE")
    files_path = os.environ.get("GOLANG_ANYTHING_COVERAGE_FILES") or os.environ.get("RUST_ANYTHING_COVERAGE_FILES")
    if not out_dir or not files_path:
        return None
    try:
        watched_files = {os.path.realpath(f) for f in json.load(open(files_path, encoding="utf-8"))}
    except (OSError, ValueError):
        return None
    hit = {f: set() for f in watched_files}
    names = {}

    def watched(filename):
        if filename not in names:
            real = os.path.realpath(filename) if filename and filename[0] != "<" else None
            names[filename] = real if real in hit else None
        return names[filename]

    def trace(frame, event, arg):
        if event == "line":
            f = watched(frame.f_code.co_filename)
            if f is not None:
                hit[f].add(frame.f_lineno)
        return trace

    def executable(path):
        try:
            code = compile(open(path, encoding="utf-8").read(), path, "exec")
        except (OSError, SyntaxError):
            return set()
        lines, todo = set(), [code]
        while todo:
            c = todo.pop()
            if hasattr(c, "co_lines"):
                lines.update(n for _, _, n in c.co_lines() if n is not None and n > 0)
            else:  # Python before 3.10
                import dis
                lines.update(n for _, n in dis.findlinestarts(c) if n is not None and n > 0)
            todo.extend(k for k in c.co_consts if isinstance(k, types.CodeType))
        return lines

    total = {f: executable(f) for f in watched_files}
    reported = [set()]
    sys.settrace(trace)

    def save():
        reached = sum(len(hit[f]) for f in hit)
        if reached == reported[0] and reported[0]:
            return
        reported[0] = reached
        report = {}
        for f in watched_files:
            report[f] = {"lines": sorted(total[f]), "reached": sorted(hit[f] & total[f])}
        try:
            os.makedirs(out_dir, exist_ok=True)
            with open(os.path.join(out_dir, "python-%d.json" % os.getpid()), "w", encoding="utf-8") as fh:
                json.dump(report, fh)
        except OSError:
            pass

    import atexit
    atexit.register(save)
    return save


def main():
    source_root, module, cases_in, cases_out = sys.argv[1:5]
    save_coverage = coverage_start()
    sys.path.insert(0, source_root)
    try:
        mod = importlib.import_module(module)
    except BaseException as e:
        sys.stderr.write("导入 %s 失败：%s：%s\n" % (module, type(e).__name__, e))
        sys.exit(1)
    with open(cases_in, encoding="utf-8") as f, open(cases_out, "w", encoding="utf-8") as out:
        for line in f:
            line = line.strip()
            if not line:
                continue
            call = json.loads(line)
            fn = call["fn"]
            args = dec(call.get("args", []))
            kwargs = dec(call.get("kwargs", {}))
            case = {"fn": fn, "args": call.get("args", [])}
            if kwargs:
                case["kwargs"] = call["kwargs"]
            traces = {}
            printed = io.StringIO()
            full = None
            try:
                func = getattr(mod, fn)

                def resolve(v):
                    if isinstance(v, dict) and len(v) == 1 and "$callback" in v:
                        handle = v["$callback"]
                        target = getattr(mod, handle)

                        def wrapper(*a, **kw):
                            entry = {"args": enc(list(a))}
                            try:
                                r = target(*a, **kw)
                            except BaseException as e:
                                entry["err"] = type(e).__name__ + ": " + str(e)
                                traces.setdefault(handle, []).append(entry)
                                raise
                            entry["ok"] = enc(r)
                            traces.setdefault(handle, []).append(entry)
                            return r

                        wrapper.__ga_handle__ = handle
                        return wrapper
                    if isinstance(v, list):
                        return [resolve(x) for x in v]
                    if isinstance(v, dict):
                        return {k: resolve(x) for k, x in v.items()}
                    return v

                args = [resolve(a) for a in args]
                kwargs = {k: resolve(v) for k, v in kwargs.items()}
                # Go has no default arguments: record the effective call, defaults included.
                try:
                    bound = inspect.signature(func).bind(*args, **kwargs)
                    bound.apply_defaults()
                    full = []
                    for name, p in inspect.signature(func).parameters.items():
                        if p.kind is inspect.Parameter.VAR_POSITIONAL:
                            full.extend(bound.arguments.get(name, ()))
                        elif p.kind is inspect.Parameter.VAR_KEYWORD:
                            continue
                        else:
                            full.append(bound.arguments[name])
                    case["args"] = enc(full)
                except (TypeError, ValueError):
                    pass
                with contextlib.redirect_stdout(printed):
                    if inspect.isasyncgenfunction(func):
                        async def drain():
                            return [enc(x) async for x in func(*args, **kwargs)]
                        result = {"$iter": asyncio.run(drain())}
                    elif inspect.isgeneratorfunction(func):
                        result = {"$iter": [enc(x) for x in func(*args, **kwargs)]}
                    elif inspect.iscoroutinefunction(func):
                        result = asyncio.run(func(*args, **kwargs))
                    else:
                        result = func(*args, **kwargs)
                case["ok"] = enc(result)
            except BaseException as e:
                case["err"] = type(e).__name__ + ": " + str(e)
            finally:
                # 调用写出的标准输出和调用后的参数也是行为；Go 端口的 diff
                # 在 post 为真时比较它们。
                case["post"] = True
                text = printed.getvalue()
                if text:
                    case["stdout"] = text
                try:
                    after = enc(full) if full is not None else enc(args)
                    if json.dumps(after, sort_keys=True) != json.dumps(case["args"], sort_keys=True):
                        case["args_after"] = after
                except (TypeError, ValueError):
                    pass
                if traces:
                    case["callbacks"] = traces
            out.write(json.dumps(case, ensure_ascii=False, allow_nan=False) + "\n")
            if save_coverage:
                save_coverage()


def bench():
    import time
    source_root, module, cases_in, min_ms = sys.argv[2:6]
    sys.path.insert(0, source_root)
    try:
        mod = importlib.import_module(module)
    except BaseException as e:
        sys.stderr.write("import %s failed: %s: %s\n" % (module, type(e).__name__, e))
        sys.exit(1)
    groups = {}
    with open(cases_in, encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            call = json.loads(line)
            groups.setdefault(call["fn"], []).append(dec(call.get("args", [])))
    min_ns = max(1, int(float(min_ms) * 1000000))
    for fn, calls in groups.items():
        func = getattr(mod, fn)
        for args in calls:
            try:
                func(*args)
            except BaseException:
                pass
        n = 0
        start = time.perf_counter_ns()
        while n == 0 or time.perf_counter_ns() - start < min_ns:
            for args in calls:
                try:
                    func(*args)
                except BaseException:
                    pass
                n += 1
        elapsed = time.perf_counter_ns() - start
        print(json.dumps({"fn": fn, "calls": n, "ns": elapsed}))


if len(sys.argv) > 1 and sys.argv[1] == "--bench":
    bench()
else:
    main()
`
