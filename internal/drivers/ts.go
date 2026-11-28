package drivers

// TSRecord 是 TypeScript/JavaScript 的录制驱动。argv：源根目录、单元路径、
// 输入用例、输出用例。它按调用方的方式导入模块（ESM 或 CJS，TS 由
// --experimental-strip-types 处理），记录每次调用返回或抛出的内容。
const TSRecord = `// 由 golang-anything 生成。为 record 运行原始模块。
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { createRequire } from 'node:module';

const [sourceRoot, unit, casesIn, out] = process.argv.slice(2);
const file = path.resolve(sourceRoot, unit);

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
  if (typeof v === 'function' || typeof v === 'symbol') return {'$repr': String(v)};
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

const lines = fs.readFileSync(casesIn, 'utf8').split('\n');
const outLines = [];
for (const line of lines) {
  const text = line.trim();
  if (!text) continue;
  const call = JSON.parse(text);
  const caseObj = { fn: call.fn, args: call.args || [] };
  const fn = get(call.fn);
  if (!fn) {
    caseObj.err = 'ReferenceError: ' + call.fn + ' is not defined';
  } else {
    try {
      const result = fn(...dec(call.args || []));
      caseObj.ok = enc(result);
    } catch (e) {
      const name = e && e.constructor && e.constructor.name ? e.constructor.name : 'Error';
      const message = e && e.message !== undefined ? e.message : String(e);
      caseObj.err = name + ': ' + message;
    }
  }
  outLines.push(JSON.stringify(caseObj));
}
fs.writeFileSync(out, outLines.join('\n') + (outLines.length ? '\n' : ''));
`
