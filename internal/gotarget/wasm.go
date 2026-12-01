package gotarget

import (
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang-anything/internal/model"
	"golang-anything/internal/pin"
	"golang-anything/internal/proc"
)

// WASM 后端（S5）：把 Go 端口编成 GOOS=js GOARCH=wasm，用 syscall/js 暴露
// GoCall/GoFree，再由保留原模块路径的 JS wrapper 加载。它不需要 ffi-napi，
// 因此 Node 调用点没有原生插件安装步骤。
const (
	WasmDir      = "wasm"
	WasmExecFile = "wasm_exec.cjs"
)

// WasmBuild 是一次 `GOOS=js GOARCH=wasm` 构建的产物。
type WasmBuild struct {
	Wasm string `json:"wasm"`
	Exec string `json:"exec"`
}

// WasmName 返回端口 WASM 模块的文件名。
func WasmName(m model.Manifest) string {
	return m.LibName() + ".wasm"
}

// WriteWasmBridge 写出 WASM 回桥 crate 和 JS wrapper。只有
// `bridge --kind wasm` 会调用它；纯 Go 端口不受影响。
func WriteWasmBridge(m model.Manifest, outDir string) error {
	if m.Lang != model.Ts {
		return fmt.Errorf("--kind wasm 只支持 TypeScript/JavaScript 单元：%s 是 %s", m.Unit, m.Lang)
	}
	files := map[string]string{
		filepath.ToSlash(filepath.Join(WasmDir, "main.go")): wasmSource(m),
	}
	wrapper, err := wasmWrapperFiles(m)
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

// BuildWasm 在端口目录里构建 WASM，并把匹配的 wasm_exec.cjs 放到模块旁边。
func BuildWasm(portDir string) (WasmBuild, error) {
	var out WasmBuild
	// 子进程以 portDir 为工作目录，-o 的相对路径会被再解析一次；先把端口
	// 目录变成绝对路径，.wasm 才落在端口里而不是 portDir/portDir。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return out, err
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return out, err
	}
	if m.Kind != "wasm" {
		return out, fmt.Errorf("%s 不是 --kind wasm 端口；先运行 bridge --kind wasm", portDir)
	}
	if _, err := os.Stat(filepath.Join(portDir, WasmDir, "main.go")); err != nil {
		return out, fmt.Errorf("缺少 %s/%s/main.go；重新运行 bridge --kind wasm：%w", portDir, WasmDir, err)
	}
	wasm := filepath.Join(portDir, WasmName(m))
	cmd := exec.Command("go", "build", "-o", wasm, "./"+WasmDir)
	cmd.Dir = portDir
	// 替换而不是追加：宿主的 GOOS/GOARCH/CGO_ENABLED 不能泄漏进交叉构建。
	cmd.Env = pin.Set(os.Environ(), "GOOS", "js")
	cmd.Env = pin.Set(cmd.Env, "GOARCH", "wasm")
	cmd.Env = pin.Set(cmd.Env, "CGO_ENABLED", "0")
	cmd.Env = pin.Set(cmd.Env, "GOWORK", "off")
	output, err := proc.Run(cmd, 10*time.Minute)
	if err != nil {
		return out, fmt.Errorf("GOOS=js GOARCH=wasm go build 失败：%v\n%s", err, output)
	}
	if _, err := os.Stat(wasm); err != nil {
		return out, fmt.Errorf("WASM 构建没有生成 %s：%v", wasm, err)
	}
	execPath, err := installWasmExec(portDir)
	if err != nil {
		return out, err
	}
	out.Wasm = wasm
	out.Exec = execPath
	return out, nil
}

// installWasmExec 从构建所用的 GOROOT 复制 wasm_exec.js，并命名为 .cjs，
// 这样无论宿主项目的 package.json 是不是 "type": "module" 都能 require。
// Go 1.24 起文件从 misc/wasm 移到 lib/wasm，两个位置都检查。
func installWasmExec(portDir string) (string, error) {
	cmd := exec.Command("go", "env", "GOROOT")
	cmd.Env = pin.Set(os.Environ(), "GOWORK", "off")
	goroot, err := proc.Run(cmd, time.Minute)
	if err != nil {
		return "", fmt.Errorf("go env GOROOT 失败：%v", err)
	}
	goroot = strings.TrimSpace(goroot)
	var candidates []string
	for _, dir := range []string{"lib/wasm", "misc/wasm"} {
		candidates = append(candidates, filepath.Join(goroot, filepath.FromSlash(dir), "wasm_exec.js"))
	}
	var source string
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			source = candidate
			break
		}
	}
	if source == "" {
		return "", fmt.Errorf("找不到 GOROOT 的 wasm_exec.js；检查 %s/lib/wasm 或 misc/wasm", goroot)
	}
	b, err := os.ReadFile(source)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(portDir, WasmExecFile)
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}

func wasmSource(m model.Manifest) string {
	var b strings.Builder
	fmt.Fprintf(&b, `// 由 golang-anything 生成：WASM 回桥（GOOS=js GOARCH=wasm）。
//go:build js && wasm

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"

	"syscall/js"

	port %s
)

// main 注册 GoCall/GoFree 后阻塞；注册发生在 go.run() 第一次 resume 时，
// 因此 JS wrapper 在 go.run() 返回后可以同步调用。
func main() {
	js.Global().Set("GoCall", js.FuncOf(goCall))
	js.Global().Set("GoFree", js.FuncOf(goFree))
	select {}
}

// goCall 用 JSON 数组接收参数，返回 {"ok": ...} 或 {"err": "Type: message"}。
// panic 也映射成错误 JSON，绝不越过 JS 边界。
func goCall(this js.Value, args []js.Value) (out any) {
	defer func() {
		if r := recover(); r != nil {
			b, _ := json.Marshal(map[string]any{"err": fmt.Sprintf("%%s: panic: %%v", conversionType, r)})
			out = string(b)
		}
	}()
	if len(args) < 2 {
		b, _ := json.Marshal(map[string]any{"err": fmt.Sprintf("%%s: GoCall 期望 2 个字符串参数，实际 %%d", conversionType, len(args))})
		return string(b)
	}
	fn := args[0].String()
	argsJSON := args[1].String()
	res, err := call(fn, argsJSON)
	payload := map[string]any{}
	if err != nil {
		payload["err"] = err.Error()
	} else {
		payload["ok"] = wireify(encode(res))
	}
	b, merr := json.Marshal(payload)
	if merr != nil {
		b, _ = json.Marshal(map[string]any{"err": fmt.Sprintf("%%s: result is not JSON encodable", conversionType)})
	}
	return string(b)
}

// goFree 是 ABI 形状的一部分。WASM 内存由运行时 GC 管理，因此它是空操作；
// 宿主仍可像 c-shared 一样在每次 GoCall 后调用它。
func goFree(this js.Value, args []js.Value) any {
	return nil
}

`, fmt.Sprintf("%q", m.GoModule))
	b.WriteString(cabiDispatch(m))
	b.WriteString("\n")
	b.WriteString(convRuntime)
	b.WriteString("\n")
	b.WriteString(wireifySource)
	return b.String()
}

// ---------------------------------------------------------------------------
// JS wrapper

func wasmWrapperFiles(m model.Manifest) (map[string]string, error) {
	unit := strings.TrimPrefix(filepath.ToSlash(m.Unit), "/")
	if unit == "" {
		return nil, fmt.Errorf("TypeScript 单元没有路径，无法生成 WASM wrapper")
	}
	esm, err := nodeModuleKind(m)
	if err != nil {
		return nil, err
	}
	text, err := wasmWrapperSource(m, esm)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		filepath.ToSlash(filepath.Join(WrapperDir, "wasm", unit)):            text,
		filepath.ToSlash(filepath.Join(WrapperDir, "wasm", "abi_probe.mjs")): wasmProbeSource,
	}, nil
}

func wasmWrapperSource(m model.Manifest, esm bool) (string, error) {
	var b strings.Builder
	b.WriteString("// 由 golang-anything 生成：Go WASM 回桥，保持 ")
	b.WriteString(m.Unit)
	b.WriteString(" 的调用点 API。\n")
	if esm {
		b.WriteString(nodeESMPrelude)
	} else {
		b.WriteString(nodeCJSPrelude)
	}
	b.WriteString(strings.ReplaceAll(wasmRuntime, "@WASM@", jsQuote(WasmName(m))))
	for _, fn := range m.Functions {
		if fn.Kept != "" || !bridgeable(fn) {
			continue
		}
		b.WriteString(nodeFunction(fn, esm))
	}
	var names []string
	for _, fn := range m.Functions {
		if fn.Kept == "" && bridgeable(fn) {
			names = append(names, fn.Name)
		}
	}
	if esm {
		fmt.Fprintf(&b, "\nexport default { %s };\n", strings.Join(names, ", "))
	} else {
		fmt.Fprintf(&b, "\nmodule.exports = { %s };\n", strings.Join(names, ", "))
	}
	return b.String(), nil
}

// wasmRuntime 复用 ffi-napi wrapper 的 JSON 标记编码/错误映射，只替换传输层：
// WebAssembly 同步实例化，GoCall/GoFree 是 syscall/js 注册的全局函数。
const wasmRuntime = `
const __gaWasmName = @WASM@;

function __gaFindWasm() {
  const override = process.env.GOLANG_ANYTHING_WASM;
  if (override) return override;
  let dir = __gaHere;
  for (let i = 0; i < 8; i++) {
    const candidate = path.join(dir, __gaWasmName);
    if (fs.existsSync(candidate)) return candidate;
    const parent = path.dirname(dir);
    if (parent === dir) break;
    dir = parent;
  }
  throw new Error('找不到 ' + __gaWasmName + '；先运行 golang-anything build <port> --kind wasm，或设置 GOLANG_ANYTHING_WASM');
}

function __gaLoadWasm() {
  const wasmPath = __gaFindWasm();
  if (globalThis.__gaWasmProgram === wasmPath && typeof globalThis.GoCall === 'function') return;
  const execPath = process.env.GOLANG_ANYTHING_WASM_EXEC || path.join(path.dirname(wasmPath), 'wasm_exec.cjs');
  if (!fs.existsSync(execPath)) {
    throw new Error('找不到 ' + execPath + '；重新运行 golang-anything build <port> --kind wasm，或设置 GOLANG_ANYTHING_WASM_EXEC');
  }
  require(execPath);
  if (typeof globalThis.Go !== 'function') {
    throw new Error(execPath + ' 没有定义 Go；确认它是构建该 WASM 的 Go 版本附带的 wasm_exec.js');
  }
  const go = new globalThis.Go();
  const bytes = fs.readFileSync(wasmPath);
  try {
    const module = new WebAssembly.Module(bytes);
    const instance = new WebAssembly.Instance(module, go.importObject);
    const running = go.run(instance);
    if (running && typeof running.catch === 'function') {
      running.catch((e) => { globalThis.__gaWasmRunError = e; });
    }
  } catch (e) {
    throw new Error('加载 Go WASM 失败（' + wasmPath + '）：' + (e && e.message ? e.message : String(e)));
  }
  globalThis.__gaWasmProgram = wasmPath;
  if (typeof globalThis.GoCall !== 'function') {
    throw new Error('Go WASM 没有注册 GoCall；重新运行 golang-anything build <port> --kind wasm');
  }
}

__gaLoadWasm();

function __gaEnc(v) {
  if (v === undefined || v === null) return null;
  if (typeof v === 'number') {
    if (Number.isNaN(v)) return {'$num': 'NaN'};
    if (v === Infinity) return {'$num': 'Infinity'};
    if (v === -Infinity) return {'$num': '-Infinity'};
    if (Object.is(v, -0)) return {'$num': '-0'};
    return v;
  }
  if (typeof v === 'bigint') return {'$repr': v.toString() + 'n'};
  if (typeof v === 'string' || typeof v === 'boolean') return v;
  if (typeof v === 'function' || typeof v === 'symbol') return {'$repr': String(v)};
  if (typeof Buffer !== 'undefined' && (Buffer.isBuffer(v) || v instanceof Uint8Array)) {
    return {'$bytes': Buffer.from(v).toString('base64')};
  }
  if (Array.isArray(v)) return v.map(__gaEnc);
  if (v instanceof Map) {
    const o = {};
    for (const [k, x] of v) o[String(k)] = __gaEnc(x);
    return o;
  }
  if (v instanceof Set) return {'$repr': String(v)};
  if (typeof v === 'object') {
    const o = {};
    for (const [k, x] of Object.entries(v)) o[k] = __gaEnc(x);
    return o;
  }
  return {'$repr': String(v)};
}

function __gaDec(v) {
  if (Array.isArray(v)) return v.map(__gaDec);
  if (v && typeof v === 'object') {
    const keys = Object.keys(v);
    if (keys.length === 1) {
      if ('$num' in v) {
        const s = v.$num;
        if (s === 'NaN') return NaN;
        if (s === 'Infinity') return Infinity;
        if (s === '-Infinity') return -Infinity;
        if (s === '-0') return -0;
      }
      if ('$bytes' in v) return Buffer.from(v.$bytes, 'base64');
      if ('$repr' in v) return v.$repr;
    }
    const o = {};
    for (const [k, x] of Object.entries(v)) o[k] = __gaDec(x);
    return o;
  }
  return v;
}

function __gaError(message) {
  const sep = message.indexOf(': ');
  const name = sep >= 0 ? message.slice(0, sep) : message;
  const rest = sep >= 0 ? message.slice(sep + 2) : message;
  const table = {Error, TypeError, RangeError, SyntaxError, EvalError, ReferenceError, URIError};
  const C = Object.prototype.hasOwnProperty.call(table, name) ? table[name] : Error;
  return new C(rest);
}

function __gaCall(fn, args) {
  if (globalThis.__gaWasmRunError) throw globalThis.__gaWasmRunError;
  const raw = globalThis.GoCall(fn, JSON.stringify(__gaEnc(args)));
  if (typeof raw !== 'string') throw new Error('GoCall 返回了非字符串：' + typeof raw);
  const obj = JSON.parse(raw);
  if (obj && Object.prototype.hasOwnProperty.call(obj, 'err')) throw __gaError(obj.err);
  return __gaDec(obj.ok);
}
`

const wasmProbeSource = `// 由 golang-anything 生成：WASM ABI 加载/错误映射/GoFree 探针。
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const [wasmPath, fn, requiredText] = process.argv.slice(2);
const required = Number(requiredText);
const execPath = process.env.GOLANG_ANYTHING_WASM_EXEC || path.join(path.dirname(wasmPath), 'wasm_exec.cjs');
if (!fs.existsSync(execPath)) throw new Error('缺少 ' + execPath);
require(execPath);
const go = new globalThis.Go();
const module = new WebAssembly.Module(fs.readFileSync(wasmPath));
const instance = new WebAssembly.Instance(module, go.importObject);
const running = go.run(instance);
if (running && typeof running.catch === 'function') running.catch(() => {});

function raw(name, payload) {
  const out = globalThis.GoCall(name, payload);
  if (typeof out !== 'string') throw new Error('GoCall 返回了非字符串');
  return out;
}

function expectError(name, payload, why) {
  const result = raw(name, payload);
  if (!result.includes('"err"')) throw new Error(why + '：期望错误，实际 ' + result);
}

expectError('__golang_anything_missing__', '[]', '未知函数');
expectError(fn, '{not json', '非法 JSON');
if (required > 0) expectError(fn, '[]', '参数不足');
for (let i = 0; i < 200; i++) raw('__golang_anything_missing__', '[]');
if (typeof globalThis.GoFree !== 'function') throw new Error('缺少 GoFree');
globalThis.GoFree(0);
console.log('abi ok');
`
