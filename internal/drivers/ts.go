package drivers

// TSRecord 是 TypeScript/JavaScript 的录制驱动。argv：源根目录、单元路径、
// 输入用例、输出用例。它按调用方的方式导入模块（ESM 或 CJS，TS 由
// --experimental-strip-types 处理），记录每次调用返回或抛出的内容。
const TSRecord = `// 由 golang-anything 生成。为 record 运行原始模块。
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { createRequire } from 'node:module';

const argv = process.argv.slice(2);
const benchMode = argv[0] === '--bench';
const sourceRoot = benchMode ? argv[1] : argv[0];
const unit = benchMode ? argv[2] : argv[1];
const casesIn = benchMode ? argv[3] : argv[2];
const out = benchMode ? null : argv[3];
const modulePath = benchMode ? '' : (argv[4] || '');
const defaultsPath = benchMode ? '' : (argv[5] || '');
const minMs = benchMode ? Number(argv[4]) : 0;
const file = modulePath ? path.resolve(modulePath) : path.resolve(sourceRoot, unit);

function dec(v) {
  if (Array.isArray(v)) return v.map(dec);
  if (v && typeof v === 'object') {
    const keys = Object.keys(v);
    if (keys.length === 1 && '$num' in v) {
      const s = v.$num;
      if (s === 'NaN') return NaN;
      if (s === 'Infinity') return Infinity;
      if (s === '-Infinity') return -Infinity;
      if (s === '-0') return -0;
    }
    if (keys.length === 1 && '$bytes' in v) return Buffer.from(v.$bytes, 'base64');
    const o = {};
    for (const [k, x] of Object.entries(v)) o[k] = dec(x);
    return o;
  }
  return v;
}

function enc(v) {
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
  if (typeof v === 'function') {
    if (v.__gaHandle) return {'$callback': v.__gaHandle};
    return {'$repr': String(v)};
  }
  if (typeof v === 'symbol') return {'$repr': String(v)};
  if (Buffer.isBuffer(v) || v instanceof Uint8Array) return {'$bytes': Buffer.from(v).toString('base64')};
  if (Array.isArray(v)) return v.map(enc);
  if (v instanceof Map || v instanceof Set) return {'$repr': String(v)};
  if (typeof v === 'object') {
    const o = {};
    for (const [k, x] of Object.entries(v)) o[k] = enc(x);
    return o;
  }
  return {'$repr': String(v)};
}

let mod;
try {
  mod = await import(pathToFileURL(file).href);
} catch (e) {
  try {
    const req = createRequire(pathToFileURL(file).href);
    mod = { default: req(file) };
  } catch (e2) {
    process.stderr.write('import ' + unit + ' failed: ' + (e && e.stack ? e.stack : e) + '\n');
    process.exit(1);
  }
}

function get(name) {
  if (mod && typeof mod[name] === 'function') return mod[name];
  if (mod && mod.default) {
    if (typeof mod.default[name] === 'function') return mod.default[name];
    if (typeof mod.default === 'function' && mod.default.name === name) return mod.default;
  }
  return undefined;
}

const defaults = (() => {
  if (!defaultsPath) return {};
  try {
    return JSON.parse(fs.readFileSync(defaultsPath, 'utf8'));
  } catch {
    return {};
  }
})();

// Go has no default arguments: fill in omitted trailing parameters with the
// source default so cases.jsonl records the call that actually ran.
function withDefaults(fn, args) {
  const spec = defaults[fn];
  if (!spec) return args;
  const out = args.slice();
  for (const key of Object.keys(spec)) {
    const i = Number(key);
    if (i < out.length) continue;
    out[i] = new Function('return (' + spec[key] + ')')();
  }
  return out;
}

if (benchMode) {
  const groups = new Map();
  const order = [];
  for (const line of fs.readFileSync(casesIn, 'utf8').split('\n')) {
    const text = line.trim();
    if (!text) continue;
    const call = JSON.parse(text);
    const fn = call.fn;
    if (!groups.has(fn)) {
      groups.set(fn, []);
      order.push(fn);
    }
    groups.get(fn).push(dec(call.args || []));
  }
  const minNs = Math.max(1, minMs * 1000000);
  for (const fn of order) {
    const calls = groups.get(fn);
    const f = get(fn);
    if (!f) continue;
    for (const args of calls) {
      try { f(...args); } catch (e) {}
    }
    let n = 0;
    const start = process.hrtime.bigint();
    while (n === 0 || Number(process.hrtime.bigint() - start) < minNs) {
      for (const args of calls) {
        try { f(...args); } catch (e) {}
        n++;
      }
    }
    const ns = Number(process.hrtime.bigint() - start);
    console.log(JSON.stringify({ fn, calls: n, ns }));
  }
  process.exit(0);
}

const lines = fs.readFileSync(casesIn, 'utf8').split('\n');
const outLines = [];
for (const line of lines) {
  const text = line.trim();
  if (!text) continue;
  const call = JSON.parse(text);
  const traces = {};
  function resolveArg(v) {
    if (Array.isArray(v)) return v.map(resolveArg);
    if (v && typeof v === 'object') {
      const keys = Object.keys(v);
      if (keys.length === 1 && '$callback' in v) {
        const handle = String(v.$callback);
        const target = get(handle);
        if (typeof target !== 'function') throw new ReferenceError('callback ' + handle + ' is not defined');
        const wrapper = (...a) => {
          const entry = {args: enc(a)};
          try {
            const r = target(...a);
            if (r && typeof r.then === 'function') {
              throw new TypeError('async callbacks are not supported across the bridge');
            }
            entry.ok = enc(r);
            (traces[handle] = traces[handle] || []).push(entry);
            return r;
          } catch (e) {
            entry.err = (e && e.constructor && e.constructor.name ? e.constructor.name : 'Error') + ': ' +
              (e && e.message !== undefined ? e.message : String(e));
            (traces[handle] = traces[handle] || []).push(entry);
            throw e;
          }
        };
        wrapper.__gaHandle = handle;
        return wrapper;
      }
      const o = {};
      for (const [k, x] of Object.entries(v)) o[k] = resolveArg(x);
      return o;
    }
    return v;
  }
  const callArgs = dec(resolveArg(withDefaults(call.fn, call.args || [])));
  const before = enc(callArgs);
  const caseObj = { fn: call.fn, args: before };
  const fn = get(call.fn);
  if (!fn) {
    caseObj.err = 'ReferenceError: ' + call.fn + ' is not defined';
  } else {
    const originalWrite = process.stdout.write;
    let printed = '';
    process.stdout.write = (chunk, encoding, cb) => {
      printed += typeof chunk === 'string' ? chunk : Buffer.from(chunk).toString(
        typeof encoding === 'string' ? encoding : 'utf8');
      if (typeof encoding === 'function') encoding();
      else if (typeof cb === 'function') cb();
      return true;
    };
    try {
      const kind = fn.constructor && fn.constructor.name;
      let result;
      if (kind === 'AsyncGeneratorFunction') {
        throw new TypeError('async generators are not supported across the bridge');
      }
      if (kind === 'GeneratorFunction') {
        const items = [];
        for (const item of fn(...callArgs)) items.push(enc(item));
        result = {'$iter': items};
      } else {
        result = await fn(...callArgs);
      }
      caseObj.ok = enc(result);
    } catch (e) {
      const name = e && e.constructor && e.constructor.name ? e.constructor.name : 'Error';
      const message = e && e.message !== undefined ? e.message : String(e);
      caseObj.err = name + ': ' + message;
    } finally {
      process.stdout.write = originalWrite;
      caseObj.post = true;
      if (printed) caseObj.stdout = printed;
      const after = enc(callArgs);
      if (JSON.stringify(after) !== JSON.stringify(before)) caseObj.args_after = after;
    }
  }
  if (Object.keys(traces).length) caseObj.callbacks = traces;
  outLines.push(JSON.stringify(caseObj));
}
fs.writeFileSync(out, outLines.join('\n') + (outLines.length ? '\n' : ''));
`
