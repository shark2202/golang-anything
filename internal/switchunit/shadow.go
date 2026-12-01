package switchunit

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

// ShadowResult 是一次单元级 shadow 生成的结果。
type ShadowResult struct {
	Schema    string   `json:"schema"`
	Port      string   `json:"port"`
	Path      string   `json:"path"`
	Generated []string `json:"generated,omitempty"`
	Module    string   `json:"module"`
	Functions []string `json:"functions"`
	Skipped   []string `json:"skipped,omitempty"`
	Switch    string   `json:"switch"`
	Mode      string   `json:"mode"`
}

const shadowTemplate = `"""由 golang-anything 生成：原实现回答，Go 实现只做比较（单元级 shadow）。

GOLANG_ANYTHING_MODE=old 只运行原实现；shadow（默认）原实现回答、Go 比较；
new 只运行 Go。GOLANG_ANYTHING_UNIT_<NAME>=original 让本单元回到原实现。
差异只记录形状（类型、长度、键和差异路径），不记录值；用 on_mismatch 替换默认报告。
"""
import base64
import importlib
import importlib.util
import json
import math
import os
import sys

_MODE = os.environ.get("GOLANG_ANYTHING_MODE", "shadow")
if os.environ.get(@@SWITCH@@) == "original":
    _MODE = "old"

_SOURCE_ROOT = @@SOURCE_ROOT@@
_MODULE = @@MODULE@@
_NATIVE = @@NATIVE@@


def _load_legacy():
    if _SOURCE_ROOT not in sys.path:
        sys.path.insert(0, _SOURCE_ROOT)
    previous = os.environ.get(@@SWITCH@@)
    os.environ[@@SWITCH@@] = "original"
    try:
        return importlib.import_module(_MODULE)
    finally:
        if previous is None:
            os.environ.pop(@@SWITCH@@, None)
        else:
            os.environ[@@SWITCH@@] = previous


_legacy = _load_legacy()
_native = None
if _MODE != "old":
    try:
        _path = os.environ.get("GOLANG_ANYTHING_SHADOW_NATIVE", _NATIVE)
        _spec = importlib.util.spec_from_file_location(@@ALIAS@@, _path)
        if _spec is None or _spec.loader is None:
            raise ImportError(_path)
        _module = importlib.util.module_from_spec(_spec)
        _spec.loader.exec_module(_module)
        _native = _module
    except Exception as _error:
        if _MODE == "new":
            raise
        print("[golang-anything] Go module not loaded; shadow runs the original only:",
              _error, file=sys.stderr)

stats = {"calls": 0, "mismatches": 0}


def _default_report(record):
    if stats["mismatches"] <= 10:
        print("[golang-anything] shadow mismatch",
              json.dumps(record, ensure_ascii=False), file=sys.stderr)


_report = _default_report


def on_mismatch(handler):
    """替换默认报告函数（默认把前 10 条形状差异写到 stderr）。"""
    global _report
    _report = handler


def _enc(v):
    if v is None or isinstance(v, bool):
        return v
    if isinstance(v, str):
        return v
    if isinstance(v, int):
        return v if -(2 ** 53) <= v <= 2 ** 53 else {"$int": str(v)}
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
        return [_enc(x) for x in v]
    if isinstance(v, (set, frozenset)):
        return {"$repr": "set(" + repr(sorted(v, key=repr)) + ")"}
    if isinstance(v, dict):
        if all(isinstance(k, str) for k in v):
            return {k: _enc(x) for k, x in v.items()}
        return {"$repr": repr(v)}
    return {"$repr": repr(v)}


def _canon(v):
    return json.dumps(_enc(v), sort_keys=True, ensure_ascii=False, separators=(",", ":"))


def _shape(v, depth=0):
    """值的形状：类型、长度、字典键；从不包含字符串/数字等具体值。"""
    if depth > 10:
        return {"type": "<deep>"}
    if v is None:
        return {"type": "null"}
    if isinstance(v, bool):
        return {"type": "bool"}
    if isinstance(v, int):
        return {"type": "int"}
    if isinstance(v, float):
        return {"type": "float"}
    if isinstance(v, str):
        return {"type": "str", "len": len(v)}
    if isinstance(v, (bytes, bytearray)):
        return {"type": "bytes", "len": len(v)}
    if isinstance(v, (list, tuple)):
        return {"type": "list", "len": len(v),
                "items": [_shape(x, depth + 1) for x in v[:5]]}
    if isinstance(v, (set, frozenset)):
        return {"type": "set", "len": len(v)}
    if isinstance(v, dict):
        return {"type": "dict", "keys": sorted(str(k) for k in v)}
    return {"type": type(v).__name__}


def _diff(want, actual, path="", out=None):
    """比较编码后的值，只返回形状差异的路径，不返回值。"""
    if out is None:
        out = []
    if len(out) >= 20:
        return out
    if type(want) is not type(actual):
        out.append((path or "$") + ":type")
    elif isinstance(want, dict):
        for key in sorted(set(want) | set(actual)):
            child = (path + "." if path else "") + str(key)
            if key not in actual:
                out.append(child + ":missing")
            elif key not in want:
                out.append(child + ":extra")
            else:
                _diff(want[key], actual[key], child, out)
    elif isinstance(want, list):
        if len(want) != len(actual):
            out.append((path or "$") + ":len")
        for index, (left, right) in enumerate(zip(want, actual)):
            _diff(left, right, path + "[" + str(index) + "]", out)
    elif want != actual:
        out.append((path or "$") + ":value")
    return out


def _check(name, args, kwargs, expected, run):
    stats["calls"] += 1
    try:
        got = run()
    except (KeyboardInterrupt, SystemExit):
        raise
    except BaseException as error:
        actual = {"error": type(error).__name__}
        actual_shape = {"type": "error", "errorType": type(error).__name__}
    else:
        actual = {"ok": _enc(got)}
        actual_shape = _shape(got)
    want = {"ok": _enc(expected)}
    if _canon(want) != _canon(actual):
        stats["mismatches"] += 1
        _report({
            "fn": name,
            "args": _shape(list(args)),
            "expected": _shape(expected),
            "actual": actual_shape,
            "diff": _diff(want, actual),
        })

@@FUNCTIONS@@
__all__ = @@ALL@@
`

// Shadow 生成单元级 shadow：调用方导入它代替原模块/类，原实现回答，Go 只比较。
func Shadow(portDir, out string, force bool) (ShadowResult, error) {
	m, abs, err := load(portDir)
	if err != nil {
		return ShadowResult{}, err
	}
	switch m.Lang {
	case model.Python:
		return shadowPython(m, abs, out, force)
	case model.Ts:
		return shadowNode(m, abs, out, force)
	case model.Java:
		return shadowJava(m, abs, out, force)
	}
	return ShadowResult{}, fmt.Errorf("shadow 不支持 %s", m.Lang)
}

// shadowPython 生成 Python drop-in 模块。
func shadowPython(m model.Manifest, abs, out string, force bool) (ShadowResult, error) {
	if m.Module == "" {
		return ShadowResult{}, fmt.Errorf("%s 没有点分模块名，无法生成 shadow 导入", m.Unit)
	}
	wrapper := filepath.Join(abs, gotarget.WrapperDir, filepath.FromSlash(wrapperModulePath(m)))
	if _, err := os.Stat(wrapper); err != nil {
		return ShadowResult{}, fmt.Errorf("缺少宿主 wrapper %s；先运行 bridge --kind c-shared：%w", wrapper, err)
	}
	names, skipped := bridgeableNames(m)
	if len(names) == 0 {
		return ShadowResult{}, fmt.Errorf("%s 中没有可比较的函数（%s）", m.Unit, strings.Join(skipped, "; "))
	}
	reserved := map[string]bool{}
	for _, name := range []string{
		"stats", "on_mismatch", "_legacy", "_native", "_check", "_enc", "_canon",
		"_shape", "_diff", "_report", "_default_report", "_load_legacy",
		"_MODE", "_SOURCE_ROOT", "_MODULE", "_NATIVE",
	} {
		reserved[name] = true
	}
	for _, name := range names {
		if reserved[name] {
			return ShadowResult{}, fmt.Errorf("函数名 %s 与 shadow 模块的公开名字冲突；重命名源函数或先不用单元级 shadow", name)
		}
	}
	path := out
	if path == "" {
		path = filepath.Join(abs, "shadow", m.LibName()+"_shadow.py")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return ShadowResult{}, err
	}
	if _, err := os.Stat(path); err == nil && !force {
		return ShadowResult{}, fmt.Errorf("%s 已存在；先删除或传 --force/--out", path)
	}
	var functions strings.Builder
	for _, fn := range m.Functions {
		ok, _ := fn.Bridgeable()
		if !ok {
			functions.WriteString(fmt.Sprintf(`

def %s(*args, **kwargs):
    return getattr(_legacy, %s)(*args, **kwargs)
`, fn.Name, pyQuote(fn.Name)))
			continue
		}
		functions.WriteString(fmt.Sprintf(`

def %s(*args, **kwargs):
    legacy = getattr(_legacy, %s)
    if _MODE == "old" or _native is None:
        return legacy(*args, **kwargs)
    if _MODE == "new":
        return getattr(_native, %s)(*args, **kwargs)
    expected = legacy(*args, **kwargs)
    _check(%s, args, kwargs, expected,
           lambda: getattr(_native, %s)(*args, **kwargs))
    return expected
`, fn.Name, pyQuote(fn.Name), pyQuote(fn.Name), pyQuote(fn.Name), pyQuote(fn.Name)))
	}
	all := append(append([]string{}, names...), "stats", "on_mismatch")
	sort.Strings(all)
	text := strings.NewReplacer(
		"@@SWITCH@@", pyQuote(SwitchName(m)),
		"@@SOURCE_ROOT@@", pyQuote(m.SourceRoot),
		"@@MODULE@@", pyQuote(m.Module),
		"@@NATIVE@@", pyQuote(wrapper),
		"@@ALIAS@@", pyQuote("_golang_anything_shadow_native_"+ident(m.LibName())),
		"@@FUNCTIONS@@", strings.TrimRight(functions.String(), "\n"),
		"@@ALL@@", pyNameList(all),
	).Replace(shadowTemplate)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ShadowResult{}, err
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return ShadowResult{}, err
	}
	return ShadowResult{
		Schema:    "golang-anything/unit-shadow@1",
		Port:      abs,
		Path:      path,
		Module:    m.Module,
		Functions: names,
		Skipped:   skipped,
		Switch:    SwitchName(m),
		Mode:      "shadow",
	}, nil
}
