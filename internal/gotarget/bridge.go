package gotarget

import (
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/model"
	"golang-anything/internal/pin"
	"golang-anything/internal/proc"
)

// BridgeDir 是 c-shared 回桥 crate 的目录名。它是端口模块的子包，
// 因此 cgo/unsafe 只出现在这里，port.go 仍然保持纯 Go。
const BridgeDir = "cabi"

// WrapperDir 是宿主 wrapper 的目录名。
const WrapperDir = "wrapper"

// SharedBuild 是一次 `-buildmode=c-shared` 构建的产物。
type SharedBuild struct {
	Lib    string `json:"lib"`
	Header string `json:"header"`
}

// SharedExt 是当前平台共享库的扩展名。
func SharedExt() string {
	switch runtime.GOOS {
	case "darwin":
		return "dylib"
	case "windows":
		return "dll"
	}
	return "so"
}

// SharedLibName 返回端口共享库的文件名。
func SharedLibName(m model.Manifest) string {
	return "lib" + m.LibName() + "." + SharedExt()
}

// WriteBridge 写出 c-shared 回桥 crate 和宿主 wrapper。只有
// `bridge --kind c-shared` 会调用它；纯 Go 端口不受影响。
func WriteBridge(m model.Manifest, outDir string) error {
	files := map[string]string{
		filepath.ToSlash(filepath.Join(BridgeDir, "cabi.go")):     cabiSource(m),
		filepath.ToSlash(filepath.Join(BridgeDir, "wire.go")):     cabiWire(m),
		filepath.ToSlash(filepath.Join(BridgeDir, "protocol.go")): protocolSource,
	}
	wrapper, err := wrapperFiles(m)
	if err != nil {
		return err
	}
	for rel, text := range wrapper {
		files[rel] = text
	}
	for rel, text := range files {
		if strings.HasSuffix(rel, ".go") {
			formatted, err := format.Source([]byte(text))
			if err != nil {
				return fmt.Errorf("generated %s is not valid Go: %w", rel, err)
			}
			text = string(formatted)
		}
		full := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// BuildShared 在端口目录里运行 go build -buildmode=c-shared，返回库和头文件。
func BuildShared(portDir string) (SharedBuild, error) {
	var out SharedBuild
	// 子进程以 portDir 为工作目录，-o 的相对路径会被再解析一次；先把端口
	// 目录变成绝对路径，库和头文件才落在端口里而不是 portDir/portDir。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return out, err
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return out, err
	}
	if m.Kind != "c-shared" {
		return out, fmt.Errorf("%s 不是 --kind c-shared 端口；先运行 bridge --kind c-shared", portDir)
	}
	lib := filepath.Join(portDir, SharedLibName(m))
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", lib, "./"+BridgeDir)
	cmd.Dir = portDir
	// 替换而不是追加：os.Environ() 里已有的 CGO_ENABLED=0 会先被找到，
	// 让 c-shared 在没有明显原因时失败。
	cmd.Env = pin.Set(pin.Set(os.Environ(), "GOWORK", "off"), "CGO_ENABLED", "1")
	output, err := proc.Run(cmd, 10*time.Minute)
	if err != nil {
		return out, fmt.Errorf("go build -buildmode=c-shared 失败：%v\n%s", err, output)
	}
	header := strings.TrimSuffix(lib, filepath.Ext(lib)) + ".h"
	if _, err := os.Stat(header); err != nil {
		return out, fmt.Errorf("c-shared 没有生成头文件 %s：%v", header, err)
	}
	out.Lib = lib
	out.Header = header
	return out, nil
}

func cabiSource(m model.Manifest) string {
	var b strings.Builder
	fmt.Fprintf(&b, `// 由 golang-anything 生成：C ABI 回桥（-buildmode=c-shared）。
package main

/*
#include <stdlib.h>

static void ga_free(char* p) { free(p); }
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"

	port %s
)

func main() {}

func bridgeJSON(v any) *C.char {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(map[string]any{"err": fmt.Sprintf("%%s: result is not JSON encodable", conversionType)})
	}
	return C.CString(string(b))
}

func bridgeGuard(out **C.char) {
	if r := recover(); r != nil {
		b, _ := json.Marshal(map[string]any{"err": fmt.Sprintf("%%s: panic: %%v", conversionType, r)})
		*out = C.CString(string(b))
	}
}

// GoCall 用 JSON 数组接收参数，返回 {"ok": ...}、{"err": "Type: message"}
// 或 {"call": {...}}（端口要调用宿主回调时）。宿主必须用 GoFree 释放
// 返回的字符串。
//
//export GoCall
func GoCall(fn *C.char, argsJSON *C.char) (out *C.char) {
	defer bridgeGuard(&out)
	if fn == nil {
		return C.CString("{\"err\":\"%s: fn is NULL\"}")
	}
	args := ""
	if argsJSON != nil {
		args = C.GoString(argsJSON)
	}
	return bridgeJSON(bridgeStart(C.GoString(fn), args))
}

// GoResume 把宿主回调的结果送回挂起的调用，返回下一段。
//
//export GoResume
func GoResume(token *C.char, resultJSON *C.char) (out *C.char) {
	defer bridgeGuard(&out)
	reply := ""
	if resultJSON != nil {
		reply = C.GoString(resultJSON)
	}
	return bridgeJSON(bridgeResume(C.GoString(token), reply))
}

// GoCancel 取消一个挂起的回调令牌。
//
//export GoCancel
func GoCancel(token *C.char) *C.char {
	return bridgeJSON(bridgeCancel(C.GoString(token)))
}

// GoAsyncStart 在 goroutine 中开始一次调用并返回任务 id。
//
//export GoAsyncStart
func GoAsyncStart(fn *C.char, argsJSON *C.char) (out *C.char) {
	defer bridgeGuard(&out)
	args := ""
	if argsJSON != nil {
		args = C.GoString(argsJSON)
	}
	return bridgeJSON(bridgeAsyncStart(C.GoString(fn), args))
}

// GoAsyncPoll 等待任务下一段；waitMs 为 0 时不等待。
//
//export GoAsyncPoll
func GoAsyncPoll(id *C.char, waitMs C.int) (out *C.char) {
	defer bridgeGuard(&out)
	return bridgeJSON(bridgeAsyncPoll(C.GoString(id), int(waitMs)))
}

// GoAsyncCancel 取消任务。
//
//export GoAsyncCancel
func GoAsyncCancel(id *C.char) *C.char {
	return bridgeJSON(bridgeAsyncCancel(C.GoString(id)))
}

// GoIterStart 调用生成器函数并保存其状态机，返回 {"ok":{"$iter":id}}。
//
//export GoIterStart
func GoIterStart(fn *C.char, argsJSON *C.char) (out *C.char) {
	defer bridgeGuard(&out)
	args := ""
	if argsJSON != nil {
		args = C.GoString(argsJSON)
	}
	return bridgeJSON(bridgeIterStart(C.GoString(fn), args))
}

// GoIterNext 拉取生成器的下一项，返回 {"ok":value} 或 {"done":true}。
//
//export GoIterNext
func GoIterNext(id *C.char) (out *C.char) {
	defer bridgeGuard(&out)
	return bridgeJSON(bridgeIterNext(C.GoString(id)))
}

// GoIterClose 释放生成器状态机。
//
//export GoIterClose
func GoIterClose(id *C.char) *C.char {
	return bridgeJSON(bridgeIterClose(C.GoString(id)))
}

// GoFree 释放 GoCall 返回的字符串；每个非 NULL 返回值调用一次。
//
//export GoFree
func GoFree(p *C.char) {
	if p != nil {
		C.ga_free(p)
	}
}

`, strconv.Quote(m.GoModule), conversionErrorType(m.Lang))
	b.WriteString(cabiDispatch(m))
	b.WriteString(handleRuntimeSource(m))
	return b.String()
}

func cabiDispatch(m model.Manifest) string {
	var b strings.Builder
	b.WriteString(`func call(s *bridgeSession, fn, argsJSON string) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			if c, ok := r.(convPanic); ok {
				typ := c.typ
				if typ == "" {
					typ = conversionType
				}
				res, err = nil, fmt.Errorf("%s: %s", typ, c.msg)
			} else {
				res, err = nil, fmt.Errorf("%s: panic: %v", conversionType, r)
			}
		}
	}()
	var raw []any
	dec := json.NewDecoder(strings.NewReader(argsJSON))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%s: 参数不是 JSON 数组: %v", conversionType, err)
	}
	args := make([]any, len(raw))
	for i := range raw {
		args[i] = normalize(raw[i])
	}
	switch fn {
`)
	b.WriteString(cabiHandleCases)
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		if fn.Generator {
			// 生成器走 GoIterStart/GoIterNext；同步 GoCall 不把它物化。
			continue
		}
		required := len(fn.Params)
		for i := len(fn.Params) - 1; i >= 0; i-- {
			p := fn.Params[i]
			if p.HasDefault || p.Type.Kind == model.Optional {
				required = i
				continue
			}
			break
		}
		fmt.Fprintf(&b, "\tcase %q:\n", fn.Name)
		fmt.Fprintf(&b, "\t\tif len(args) < %d || len(args) > %d {\n", required, len(fn.Params))
		fmt.Fprintf(&b, "\t\t\treturn nil, fmt.Errorf(\"%%s: 期望 %d..%d 个参数，实际 %%d\", conversionType, len(args))\n", required, len(fn.Params))
		b.WriteString("\t\t}\n")
		fmt.Fprintf(&b, "\t\tfor len(args) < %d {\n\t\t\targs = append(args, nil)\n\t\t}\n", len(fn.Params))
		var callArgs []string
		for i, p := range fn.Params {
			callArgs = append(callArgs, fmt.Sprintf("asWith[%s](s, args[%d])", p.Type.GoType(), i))
		}
		argList := strings.Join(callArgs, ", ")
		switch {
		case len(fn.Results) == 0 && fn.Fallible:
			fmt.Fprintf(&b, "\t\te := port.%s(%s)\n", fn.GoName, argList)
			b.WriteString("\t\tif e != nil {\n\t\t\treturn nil, e\n\t\t}\n")
			b.WriteString("\t\treturn nil, nil\n")
		case len(fn.Results) == 0:
			fmt.Fprintf(&b, "\t\tport.%s(%s)\n", fn.GoName, argList)
			b.WriteString("\t\treturn nil, nil\n")
		default:
			var names []string
			for i := range fn.Results {
				names = append(names, fmt.Sprintf("r%d", i))
			}
			lhs := strings.Join(names, ", ")
			if fn.Fallible {
				fmt.Fprintf(&b, "\t\t%s, e := port.%s(%s)\n", lhs, fn.GoName, argList)
				b.WriteString("\t\tif e != nil {\n\t\t\treturn nil, e\n\t\t}\n")
			} else {
				fmt.Fprintf(&b, "\t\t%s := port.%s(%s)\n", lhs, fn.GoName, argList)
			}
			if len(names) == 1 {
				b.WriteString("\t\treturn " + names[0] + ", nil\n")
			} else {
				b.WriteString("\t\treturn []any{" + strings.Join(names, ", ") + "}, nil\n")
			}
		}
	}
	b.WriteString(`	}
	return nil, fmt.Errorf("%s: 未知函数 %q", conversionType, fn)
}
`)
	b.WriteString(cabiIterDispatch(m))
	fmt.Fprintf(&b, "\nvar conversionType = %q\n", conversionErrorType(m.Lang))
	return b.String()
}

// cabiIterDispatch 生成生成器的启动分派。端口生成器返回
// func() (T, bool, error)，回桥把这个闭包作为迭代器状态保存。
func cabiIterDispatch(m model.Manifest) string {
	var b strings.Builder
	b.WriteString(`func iterCall(s *bridgeSession, fn, argsJSON string) (func() (any, bool, error), error) {
	var raw []any
	dec := json.NewDecoder(strings.NewReader(argsJSON))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%s: 参数不是 JSON 数组: %v", conversionType, err)
	}
	args := make([]any, len(raw))
	for i := range raw {
		args[i] = normalize(raw[i])
	}
	switch fn {
`)
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok || !fn.Generator {
			continue
		}
		required := len(fn.Params)
		for i := len(fn.Params) - 1; i >= 0; i-- {
			p := fn.Params[i]
			if p.HasDefault || p.Type.Kind == model.Optional {
				required = i
				continue
			}
			break
		}
		fmt.Fprintf(&b, "\tcase %q:\n", fn.Name)
		fmt.Fprintf(&b, "\t\tif len(args) < %d || len(args) > %d {\n", required, len(fn.Params))
		fmt.Fprintf(&b, "\t\t\treturn nil, fmt.Errorf(\"%%s: 期望 %d..%d 个参数，实际 %%d\", conversionType, len(args))\n", required, len(fn.Params))
		b.WriteString("\t\t}\n")
		fmt.Fprintf(&b, "\t\tfor len(args) < %d {\n\t\t\targs = append(args, nil)\n\t\t}\n", len(fn.Params))
		var callArgs []string
		for i, p := range fn.Params {
			callArgs = append(callArgs, fmt.Sprintf("asWith[%s](s, args[%d])", p.Type.GoType(), i))
		}
		argList := strings.Join(callArgs, ", ")
		if fn.Fallible {
			fmt.Fprintf(&b, "\t\tnext, e := port.%s(%s)\n", fn.GoName, argList)
			b.WriteString("\t\tif e != nil {\n\t\t\treturn nil, e\n\t\t}\n")
		} else {
			fmt.Fprintf(&b, "\t\tnext := port.%s(%s)\n", fn.GoName, argList)
		}
		fmt.Fprintf(&b, "\t\treturn func() (any, bool, error) {\n\t\t\tif next == nil {\n\t\t\t\treturn nil, false, nil\n\t\t\t}\n\t\t\tv, more, err := next()\n\t\t\tif err != nil || !more {\n\t\t\t\treturn nil, more, err\n\t\t\t}\n\t\t\treturn encode(v), true, nil\n\t\t}, nil\n")
	}
	b.WriteString(`	}
	return nil, fmt.Errorf("%s: 未知生成器 %q", conversionType, fn)
}
`)
	return b.String()
}

func cabiWire(m model.Manifest) string {
	return `package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
)

` + convRuntime + "\n" + wireifySource
}

// wireifySource 是 c-shared 与 WASM 回桥共用的结果标记编码。两份产物看到
// 同一套 $num/$bytes/$repr 语义，避免 JSON 边界上的行为漂移。
const wireifySource = `func wireify(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case []byte:
		return map[string]any{"$bytes": base64.StdEncoding.EncodeToString(x)}
	case float32:
		return wireify(float64(x))
	case float64:
		switch {
		case math.IsNaN(x):
			return map[string]any{"$num": "NaN"}
		case math.IsInf(x, 1):
			return map[string]any{"$num": "Infinity"}
		case math.IsInf(x, -1):
			return map[string]any{"$num": "-Infinity"}
		case x == 0 && math.Signbit(x):
			return map[string]any{"$num": "-0"}
		}
		return x
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = wireify(x[i])
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = wireify(item)
		}
		return out
	}
	return v
}
`

// wrapperFiles 生成宿主 wrapper。Python 单元还原为原模块路径（可用
// PYTHONPATH 前置替换而不改调用点）；Java/TypeScript 单元生成
// JNA/ffi-napi wrapper，放在 wrapper/ 下并保留原始模块路径。
func wrapperFiles(m model.Manifest) (map[string]string, error) {
	if m.Lang == model.Java || m.Lang == model.Ts || m.Lang == model.Csharp {
		files, err := hostWrapperFiles(m)
		if err != nil {
			return nil, err
		}
		if len(files) > 0 {
			return files, nil
		}
	}
	rel := wrapperModulePath(m)
	if rel == "" {
		return nil, fmt.Errorf("无法为 %s 推导宿主模块路径", m.Unit)
	}
	files := map[string]string{
		filepath.ToSlash(filepath.Join(WrapperDir, rel)): wrapperSource(m, rel),
	}
	for _, prefix := range parentPackages(rel) {
		initRel := filepath.ToSlash(filepath.Join(WrapperDir, prefix, "__init__.py"))
		if _, exists := files[initRel]; exists {
			continue
		}
		files[initRel] = packageInit(m, prefix)
	}
	return files, nil
}

func wrapperModulePath(m model.Manifest) string {
	if m.Lang == model.Python && m.Module != "" {
		base := strings.ReplaceAll(m.Module, ".", "/")
		if strings.HasSuffix(filepath.ToSlash(m.Unit), "/__init__.py") || filepath.Base(m.Unit) == "__init__.py" {
			return base + "/__init__.py"
		}
		return base + ".py"
	}
	return m.LibName() + "_bridge.py"
}

// parentPackages 返回模块路径的所有父包目录，从最外层到最内层。
func parentPackages(rel string) []string {
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." || dir == "" || dir == "/" {
		return nil
	}
	parts := strings.Split(dir, "/")
	var out []string
	for i := range parts {
		out = append(out, strings.Join(parts[:i+1], "/"))
	}
	return out
}

func packageInit(m model.Manifest, prefix string) string {
	text := fmt.Sprintf("%q\n", "由 golang-anything 生成的包门面。")
	orig := filepath.Join(m.SourceRoot, filepath.FromSlash(prefix), "__init__.py")
	if b, err := os.ReadFile(orig); err == nil {
		text = string(b)
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
	}
	origDir := filepath.Join(m.SourceRoot, filepath.FromSlash(prefix))
	return text + fmt.Sprintf(`
# golang-anything：保持原始包中未替换的模块仍可导入。
import os as _ga_os
_ga_here = _ga_os.path.dirname(_ga_os.path.abspath(__file__))
_ga_orig = %s
if _ga_os.path.isdir(_ga_orig) and _ga_orig not in __path__:
    __path__.append(_ga_orig)
`, pyQuote(origDir))
}

func wrapperSource(m model.Manifest, rel string) string {
	var b strings.Builder
	module := m.Module
	if module == "" {
		module = m.LibName()
	}
	fmt.Fprintf(&b, `"""由 golang-anything 生成的 ctypes 回桥：保持 %s 的调用点 API。"""
import base64
import builtins
import ctypes
import enum as _enum
import json
import math
import os
import sys
import time
import weakref
import asyncio

_LIB_FILENAME = %s


def _register_callback(fn):
    handle = getattr(fn, "__ga_handle__", None)
    if handle is not None:
        _callbacks[handle] = fn
        return handle
    for key, value in _callbacks.items():
        if value is fn:
            return key
    global _callback_seq
    _callback_seq += 1
    handle = "cb%%d" %% _callback_seq
    _callbacks[handle] = fn
    try:
        fn.__ga_handle__ = handle
    except Exception:
        pass
    return handle


_callback_seq = 0
_callbacks = {}


def _find_library():
    override = os.environ.get("GOLANG_ANYTHING_LIB")
    if override:
        return override
    here = os.path.dirname(os.path.abspath(__file__))
    for _ in range(8):
        candidate = os.path.join(here, _LIB_FILENAME)
        if os.path.exists(candidate):
            return candidate
        parent = os.path.dirname(here)
        if parent == here:
            break
        here = parent
    raise OSError("找不到 %%s；先运行 golang-anything build <port> --kind c-shared" %% _LIB_FILENAME)


_lib = ctypes.CDLL(_find_library())
_lib.GoCall.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
_lib.GoCall.restype = ctypes.c_void_p
_lib.GoFree.argtypes = [ctypes.c_void_p]
_lib.GoFree.restype = None
_lib.GoResume.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
_lib.GoResume.restype = ctypes.c_void_p
_lib.GoCancel.argtypes = [ctypes.c_char_p]
_lib.GoCancel.restype = ctypes.c_void_p
_lib.GoAsyncStart.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
_lib.GoAsyncStart.restype = ctypes.c_void_p
_lib.GoAsyncPoll.argtypes = [ctypes.c_char_p, ctypes.c_int]
_lib.GoAsyncPoll.restype = ctypes.c_void_p
_lib.GoAsyncCancel.argtypes = [ctypes.c_char_p]
_lib.GoAsyncCancel.restype = ctypes.c_void_p
_lib.GoIterStart.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
_lib.GoIterStart.restype = ctypes.c_void_p
_lib.GoIterNext.argtypes = [ctypes.c_char_p]
_lib.GoIterNext.restype = ctypes.c_void_p
_lib.GoIterClose.argtypes = [ctypes.c_char_p]
_lib.GoIterClose.restype = ctypes.c_void_p


def _enc(v):
    if callable(v) and not isinstance(v, type):
        return {"$callback": _register_callback(v)}
    if isinstance(v, _enum.Enum):
        return {"$enum": {"type": type(v).__name__, "member": v.name, "value": v.value}}
    if getattr(v, "_ga_handle", None):
        return {"$handle": v._ga_handle, "$class": v._ga_class}
    if v is None or isinstance(v, bool):
        return v
    if isinstance(v, str):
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
        return [_enc(x) for x in v]
    if isinstance(v, (set, frozenset)):
        return [_enc(x) for x in sorted(v, key=repr)]
    if isinstance(v, dict):
        if all(isinstance(k, str) for k in v):
            return {k: _enc(x) for k, x in v.items()}
        return {"$repr": repr(v)}
    return {"$repr": repr(v)}


def _dec(v):
    if isinstance(v, dict):
        if "$handle" in v:
            return _ga_wrap(v)
        if "$enum" in v:
            return _ga_enum(v["$enum"])
        if len(v) == 1:
            if "$num" in v:
                return {"NaN": float("nan"), "Infinity": float("inf"),
                        "-Infinity": -float("inf"), "-0": -0.0}.get(v["$num"], v)
            if "$bytes" in v:
                return base64.b64decode(v["$bytes"])
            if "$repr" in v:
                return v["$repr"]
        return {k: _dec(x) for k, x in v.items()}
    if isinstance(v, list):
        return [_dec(x) for x in v]
    return v


def _map_error(message):
    typ, sep, rest = message.partition(": ")
    cls = getattr(builtins, typ, None)
    if isinstance(cls, type) and issubclass(cls, Exception):
        try:
            return cls(rest if sep else message)
        except Exception:
            pass
    return RuntimeError(message)


def _raw(ptr, what):
    if not ptr:
        raise RuntimeError("GoCall 返回 NULL：%%s" %% what)
    try:
        return ctypes.string_at(ptr).decode("utf-8")
    finally:
        _lib.GoFree(ptr)


def _segment(ptr, what):
    return json.loads(_raw(ptr, what))


def _run_callback(call):
    handle = call.get("handle")
    fn = _callbacks.get(handle)
    if fn is None:
        return json.dumps({"err": "ReferenceError: 回调句柄 %%r 不存在" %% (handle,)})
    try:
        args = [_dec(a) for a in call.get("args", [])]
        return json.dumps({"ok": _enc(fn(*args))}, ensure_ascii=False, allow_nan=False)
    except BaseException as e:
        return json.dumps({"err": type(e).__name__ + ": " + str(e)}, ensure_ascii=False)


def _drive(obj):
    while isinstance(obj, dict) and "call" in obj:
        call = obj["call"]
        reply = _run_callback(call)
        obj = _segment(_lib.GoResume(call["token"].encode("utf-8"), reply.encode("utf-8")), "GoResume")
    if isinstance(obj, dict) and "err" in obj:
        raise _map_error(obj["err"])
    return obj


def _snapshot(args):
    return json.dumps(_enc(list(args)), ensure_ascii=False, allow_nan=False).encode("utf-8")


def _call(fn, args):
    return _dec(_drive(_segment(_lib.GoCall(fn.encode("utf-8"), _snapshot(args)), fn)).get("ok"))


async def _call_async(fn, args):
    obj = _segment(_lib.GoAsyncStart(fn.encode("utf-8"), _snapshot(args)), fn)
    if "err" in obj:
        raise _map_error(obj["err"])
    task = obj["task"]
    timeout_ms = int(os.environ.get("GOLANG_ANYTHING_TIMEOUT_MS", "0") or 0)
    started = time.monotonic()
    try:
        while True:
            if timeout_ms > 0 and (time.monotonic() - started) * 1000 > timeout_ms:
                _lib.GoAsyncCancel(task.encode("utf-8"))
                raise TimeoutError("golang-anything: 调用超时（%%d ms）" %% timeout_ms)
            obj = _segment(_lib.GoAsyncPoll(task.encode("utf-8"), 25), "GoAsyncPoll")
            if obj.get("pending"):
                await asyncio.sleep(0)
                continue
            obj = _drive(obj)
            if obj.get("done"):
                raise RuntimeError("GoAsyncPoll 返回了生成器结束标记")
            return _dec(obj.get("ok"))
    except asyncio.CancelledError:
        _lib.GoAsyncCancel(task.encode("utf-8"))
        raise


class _GoIterator:
    def __init__(self, fn, args):
        obj = _drive(_segment(_lib.GoIterStart(fn.encode("utf-8"), _snapshot(args)), fn))
        value = _dec(obj.get("ok"))
        if not isinstance(value, dict) or "$iter" not in value:
            raise RuntimeError("GoIterStart 没有返回迭代器句柄")
        self._id = value["$iter"]
        self._closed = False

    def __iter__(self):
        return self

    def __next__(self):
        if self._closed:
            raise StopIteration
        obj = _drive(_segment(_lib.GoIterNext(str(self._id).encode("utf-8")), "GoIterNext"))
        if obj.get("done"):
            self.close()
            raise StopIteration
        return _dec(obj.get("ok"))

    def close(self):
        if not self._closed:
            self._closed = True
            try:
                _lib.GoIterClose(str(self._id).encode("utf-8"))
            except Exception:
                pass

    def __del__(self):
        try:
            self.close()
        except Exception:
            pass


def _generator(fn, args):
    return _GoIterator(fn, args)

`, module, pyQuote(SharedLibName(m)))

	b.WriteString(pyClassRuntime)
	for _, class := range m.Classes {
		if ok, _ := class.Bridgeable(); !ok {
			continue
		}
		b.WriteString(pythonClassSource(class))
	}
	b.WriteString(pythonClassFallback(m))

	if m.Lang == model.Python {
		b.WriteString(originalFallback(m))
	}

	var exported []string
	for _, class := range m.Classes {
		exported = append(exported, class.Name)
	}
	for _, fn := range m.Functions {
		if fn.Kept != "" || !bridgeable(fn) {
			exported = append(exported, fn.Name)
			continue
		}
		exported = append(exported, fn.Name)
		b.WriteString(wrapperFunction(fn))
	}
	for _, fn := range m.Functions {
		if fn.Kept == "" && bridgeable(fn) {
			continue
		}
		b.WriteString(wrapperFallback(m, fn))
	}
	fmt.Fprintf(&b, "\n__all__ = %s\n", pyStringList(exported))
	return b.String()
}

func bridgeable(fn model.Func) bool {
	ok, _ := fn.Bridgeable()
	return ok
}

// originalFallback 让保留在源语言的函数继续调用原始模块，而不是静默消失。
func originalFallback(m model.Manifest) string {
	orig := filepath.Join(m.Root, filepath.FromSlash(m.Unit))
	return fmt.Sprintf(`
_original_module = None


def _original():
    global _original_module
    if _original_module is None:
        import importlib.util
        root = %s
        if root not in sys.path:
            sys.path.append(root)
        spec = importlib.util.spec_from_file_location(
            %s, %s)
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        _original_module = mod
    return _original_module
`, pyQuote(m.SourceRoot), pyQuote("_golang_anything_"+m.LibName()+"_original"), pyQuote(orig))
}

func wrapperFunction(fn model.Func) string {
	var b strings.Builder
	var params, names []string
	for _, p := range fn.Params {
		name := p.Name
		if name == "" {
			name = "arg"
		}
		if p.HasDefault {
			def := p.Default
			if def == "" {
				def = "None"
			}
			params = append(params, name+"="+def)
		} else {
			params = append(params, name)
		}
		names = append(names, name)
	}
	args := "[" + strings.Join(names, ", ") + "]"
	if fn.Generator {
		fmt.Fprintf(&b, "\n\ndef %s(%s):\n", fn.Name, strings.Join(params, ", "))
		fmt.Fprintf(&b, "    return _generator(%s, %s)\n", pyQuote(fn.Name), args)
		return b.String()
	}
	prefix := "def"
	if fn.Async {
		prefix = "async def"
	}
	fmt.Fprintf(&b, "\n\n%s %s(%s):\n", prefix, fn.Name, strings.Join(params, ", "))
	if fn.Async {
		fmt.Fprintf(&b, "    _r = await _call_async(%s, %s)\n", pyQuote(fn.Name), args)
	} else {
		fmt.Fprintf(&b, "    _r = _call(%s, %s)\n", pyQuote(fn.Name), args)
	}
	switch len(fn.Results) {
	case 0:
		b.WriteString("    return None\n")
	case 1:
		b.WriteString("    return _r\n")
	default:
		b.WriteString("    return tuple(_r)\n")
	}
	return b.String()
}

func wrapperFallback(m model.Manifest, fn model.Func) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n\ndef %s(*args, **kwargs):\n", fn.Name)
	if m.Lang == model.Python {
		fmt.Fprintf(&b, "    return getattr(_original(), %s)(*args, **kwargs)\n", pyQuote(fn.Name))
	} else {
		fmt.Fprintf(&b, "    raise NotImplementedError(%s)\n", pyQuote(fn.Name+" 保留在源语言，未接入 c-shared 回桥"))
	}
	return b.String()
}

func pyQuote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return strconv.Quote(s)
	}
	return string(b)
}

func pyStringList(items []string) string {
	var quoted []string
	for _, item := range items {
		quoted = append(quoted, pyQuote(item))
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// abiProbe 是 gate 的 ABI 加载/错误映射/释放检查脚本。
const abiProbe = `import ctypes
import json
import sys

lib_path, fn, required = sys.argv[1], sys.argv[2], int(sys.argv[3])
lib = ctypes.CDLL(lib_path)
lib.GoCall.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
lib.GoCall.restype = ctypes.c_void_p
lib.GoFree.argtypes = [ctypes.c_void_p]
lib.GoFree.restype = None


def call_raw(name, payload):
    ptr = lib.GoCall(name, payload)
    if not ptr:
        raise SystemExit("GoCall 返回 NULL")
    try:
        raw = ctypes.string_at(ptr).decode("utf-8")
    finally:
        lib.GoFree(ptr)
    return json.loads(raw)


def expect_error(name, payload, why):
    result = call_raw(name, payload)
    if "err" not in result:
        raise SystemExit("%s：期望错误，实际 %r" % (why, result))
    return result["err"]


expect_error(b"__golang_anything_missing__", b"[]", "未知函数")
expect_error(fn.encode("utf-8"), b"{not json", "非法 JSON")
if required > 0:
    expect_error(fn.encode("utf-8"), b"[]", "参数不足")
for _ in range(200):
    call_raw(b"__golang_anything_missing__", b"[]")
print("abi ok")
`
