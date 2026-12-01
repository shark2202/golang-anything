package switchunit

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

const nodeShadowHelpers = `
const __gaNoError = Symbol('no-error');

function __gaMode(sw) {
  if (process.env[sw] === 'original') return 'old';
  return process.env.GOLANG_ANYTHING_MODE || 'shadow';
}

function __gaErrName(e) {
  return e && e.constructor && e.constructor.name ? e.constructor.name : 'Error';
}

function __gaEnc(v) {
  if (v === undefined || v === null) return null;
  const t = typeof v;
  if (t === 'number') {
    if (Number.isNaN(v)) return {'$num': 'NaN'};
    if (v === Infinity) return {'$num': 'Infinity'};
    if (v === -Infinity) return {'$num': '-Infinity'};
    if (Object.is(v, -0)) return {'$num': '-0'};
    return v;
  }
  if (t === 'string' || t === 'boolean') return v;
  if (t === 'bigint') return {'$repr': v.toString() + 'n'};
  if (t === 'function' || t === 'symbol') return {'$repr': t};
  if (typeof Buffer !== 'undefined' && (Buffer.isBuffer(v) || v instanceof Uint8Array)) {
    return {'$bytes': Buffer.from(v).toString('base64')};
  }
  if (Array.isArray(v)) return v.map(__gaEnc);
  if (v instanceof Map) {
    const o = {};
    for (const [k, x] of v) o[String(k)] = __gaEnc(x);
    return o;
  }
  if (v instanceof Set) return {'$repr': 'set'};
  if (t === 'object') {
    const o = {};
    for (const [k, x] of Object.entries(v)) o[k] = __gaEnc(x);
    return o;
  }
  return {'$repr': t};
}

function __gaCanon(v) {
  return JSON.stringify(__gaEnc(v));
}

function __gaShape(v, depth = 0) {
  if (depth > 10) return {type: '<deep>'};
  if (v === null || v === undefined) return {type: 'null'};
  const t = typeof v;
  if (t === 'boolean') return {type: 'bool'};
  if (t === 'number') return {type: Number.isInteger(v) ? 'int' : 'float'};
  if (t === 'bigint') return {type: 'bigint'};
  if (t === 'string') return {type: 'str', len: v.length};
  if (t === 'function' || t === 'symbol') return {type: t};
  if (typeof Buffer !== 'undefined' && (Buffer.isBuffer(v) || v instanceof Uint8Array)) {
    return {type: 'bytes', len: v.length};
  }
  if (Array.isArray(v)) {
    return {type: 'list', len: v.length, items: v.slice(0, 5).map((x) => __gaShape(x, depth + 1))};
  }
  if (v instanceof Map) {
    return {type: 'map', len: v.size, keys: Array.from(v.keys()).map(String).sort()};
  }
  if (v instanceof Set) return {type: 'set', len: v.size};
  if (t === 'object') return {type: 'dict', keys: Object.keys(v).sort()};
  return {type: t};
}

function __gaDiff(want, actual, path = '', out = []) {
  if (out.length >= 20) return out;
  if (want === null || actual === null || typeof want !== typeof actual || Array.isArray(want) !== Array.isArray(actual)) {
    out.push((path || '$') + ':type');
    return out;
  }
  if (Array.isArray(want)) {
    if (want.length !== actual.length) out.push((path || '$') + ':len');
    for (let i = 0; i < want.length && i < actual.length; i++) {
      __gaDiff(want[i], actual[i], path + '[' + i + ']', out);
    }
    return out;
  }
  if (typeof want === 'object') {
    for (const key of Array.from(new Set([...Object.keys(want), ...Object.keys(actual)])).sort()) {
      const child = (path ? path + '.' : '') + key;
      if (!(key in actual)) out.push(child + ':missing');
      else if (!(key in want)) out.push(child + ':extra');
      else __gaDiff(want[key], actual[key], child, out);
    }
    return out;
  }
  if (want !== actual) out.push((path || '$') + ':value');
  return out;
}
`

const nodeShadowCheck = `
function __gaCheck(name, args, expected, expectedErr, actual, actualErr, stats, report) {
  const want = expectedErr !== __gaNoError ? {error: __gaErrName(expectedErr)} : {ok: __gaEnc(expected)};
  const got = actualErr !== __gaNoError ? {error: __gaErrName(actualErr)} : {ok: __gaEnc(actual)};
  if (__gaCanon(want) === __gaCanon(got)) return;
  stats.mismatches++;
  report({
    fn: name,
    args: __gaShape(Array.from(args)),
    expected: expectedErr !== __gaNoError
      ? {type: 'error', errorType: __gaErrName(expectedErr)} : __gaShape(expected),
    actual: actualErr !== __gaNoError
      ? {type: 'error', errorType: __gaErrName(actualErr)} : __gaShape(actual),
    diff: __gaDiff(want, got),
  });
}

function __gaDefaultReport(record, stats) {
  if (stats.mismatches <= 10) {
    console.error('[golang-anything] shadow mismatch', JSON.stringify(record));
  }
}
`

// nodeShadowFunction 生成一个导出函数的 shadow 包装。
func nodeShadowFunction(fn model.Func, esm bool) (string, bool) {
	ok, _ := fn.Bridgeable()
	var b strings.Builder
	prefix := ""
	if esm {
		prefix = "export "
	}
	fmt.Fprintf(&b, "%sfunction %s(...args) {\n", prefix, fn.Name)
	if !ok {
		fmt.Fprintf(&b, "  return __gaLegacy[%s](...args);\n}\n", pyQuote(fn.Name))
		return b.String(), false
	}
	b.WriteString("  const mode = __gaMode(__gaSwitch);\n")
	fmt.Fprintf(&b, "  if (mode === 'old' || __gaNative === null) return __gaLegacy[%s](...args);\n", pyQuote(fn.Name))
	fmt.Fprintf(&b, "  if (mode === 'new') return __gaNative[%s](...args);\n", pyQuote(fn.Name))
	b.WriteString("  let expected, expectedErr = __gaNoError;\n")
	fmt.Fprintf(&b, "  try { expected = __gaLegacy[%s](...args); } catch (e) { expectedErr = e; }\n", pyQuote(fn.Name))
	b.WriteString("  let actual, actualErr = __gaNoError;\n")
	fmt.Fprintf(&b, "  try { actual = __gaNative[%s](...args); } catch (e) { actualErr = e; }\n", pyQuote(fn.Name))
	b.WriteString("  __gaStats.calls++;\n")
	fmt.Fprintf(&b, "  __gaCheck(%s, args, expected, expectedErr, actual, actualErr, __gaStats, __gaReportRecord);\n", pyQuote(fn.Name))
	b.WriteString("  if (expectedErr !== __gaNoError) throw expectedErr;\n  return expected;\n}\n")
	return b.String(), true
}

func shadowNode(m model.Manifest, abs, out string, force bool) (ShadowResult, error) {
	esm, err := gotarget.NodeModuleKind(m)
	if err != nil {
		return ShadowResult{}, err
	}
	if out == "" {
		ext := ".mjs"
		if !esm {
			ext = ".cjs"
		}
		out = filepath.Join(abs, "shadow", m.LibName()+"_shadow"+ext)
	}
	path, err := filepath.Abs(out)
	if err != nil {
		return ShadowResult{}, err
	}
	if _, err := os.Stat(path); err == nil && !force {
		return ShadowResult{}, fmt.Errorf("%s 已存在；先删除或传 --force/--out", path)
	}
	original := filepath.Join(m.Root, filepath.FromSlash(m.Unit))
	wrapper := filepath.Join(abs, gotarget.WrapperDir, filepath.FromSlash(hostWrapperPath(m)))
	if _, err := os.Stat(wrapper); err != nil {
		return ShadowResult{}, fmt.Errorf("缺少宿主 wrapper %s；先运行 bridge --kind %s：%w", wrapper, bridgeKind(m), err)
	}
	var funcs strings.Builder
	var names, skipped []string
	for _, fn := range m.Functions {
		text, bridgeable := nodeShadowFunction(fn, esm)
		funcs.WriteString("\n" + text)
		names = append(names, fn.Name)
		if !bridgeable {
			reason := fn.Kept
			if reason == "" {
				_, reason = fn.Bridgeable()
			}
			skipped = append(skipped, fn.Name+": "+reason)
		}
	}
	if len(names) == 0 {
		return ShadowResult{}, fmt.Errorf("%s 中没有可生成 shadow 的函数", m.Unit)
	}
	var b strings.Builder
	b.WriteString("// 由 golang-anything 生成：原实现回答，Go 实现只做比较（单元级 shadow）。\n")
	b.WriteString("// 默认 shadow；GOLANG_ANYTHING_MODE=new 只跑 Go，=old 只跑原实现；\n")
	b.WriteString("// 差异只记录形状（类型、长度、键、差异路径），不记录值。\n")
	if esm {
		b.WriteString("import { pathToFileURL as __gaPathToFileURL } from 'node:url';\n")
		fmt.Fprintf(&b, "const __gaLegacy = await import(__gaPathToFileURL(%s).href);\n", pyQuote(original))
	} else {
		fmt.Fprintf(&b, "const __gaLegacy = require(%s);\n", pyQuote(original))
	}
	fmt.Fprintf(&b, "const __gaSwitch = %s;\n", pyQuote(SwitchName(m)))
	b.WriteString(nodeShadowHelpers)
	if esm {
		b.WriteString("export const stats = {calls: 0, mismatches: 0};\n")
		b.WriteString("let __gaReport = null;\n")
		b.WriteString("export function onMismatch(handler) { __gaReport = handler; }\n")
	} else {
		b.WriteString("const stats = {calls: 0, mismatches: 0};\n")
		b.WriteString("let __gaReport = null;\n")
		b.WriteString("function onMismatch(handler) { __gaReport = handler; }\n")
	}
	b.WriteString("const __gaStats = stats;\n")
	b.WriteString(nodeShadowCheck)
	b.WriteString("const __gaReportRecord = (record) => { if (__gaReport) __gaReport(record); else __gaDefaultReport(record, __gaStats); };\n")
	if esm {
		b.WriteString("const __gaNative = await (async () => {\n")
		b.WriteString("  const mode = __gaMode(__gaSwitch);\n")
		b.WriteString("  if (mode === 'old') return null;\n")
		fmt.Fprintf(&b, "  const url = __gaPathToFileURL(process.env.GOLANG_ANYTHING_SHADOW_NATIVE || %s);\n", pyQuote(wrapper))
		b.WriteString("  try { return await import(url.href); } catch (e) { if (mode === 'new') throw e; return null; }\n")
		b.WriteString("})();\n")
	} else {
		b.WriteString("const __gaNative = (() => {\n")
		b.WriteString("  const mode = __gaMode(__gaSwitch);\n")
		b.WriteString("  if (mode === 'old') return null;\n")
		fmt.Fprintf(&b, "  try { return require(process.env.GOLANG_ANYTHING_SHADOW_NATIVE || %s); } catch (e) { if (mode === 'new') throw e; return null; }\n", pyQuote(wrapper))
		b.WriteString("})();\n")
	}
	b.WriteString(funcs.String())
	if !esm {
		fmt.Fprintf(&b, "\nmodule.exports = { %s, stats, onMismatch };\n", strings.Join(names, ", "))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ShadowResult{}, err
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return ShadowResult{}, err
	}
	return ShadowResult{
		Schema:    "golang-anything/unit-shadow@1",
		Port:      abs,
		Path:      path,
		Module:    m.Unit,
		Functions: names,
		Skipped:   skipped,
		Switch:    SwitchName(m),
		Mode:      "shadow",
	}, nil
}
