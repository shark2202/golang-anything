// Package pin 固定 Python 与 Node/JS/TS 程序的挂钟与随机种子，让两次录制
// 看到同一个时刻。app record（CLI）和单元 record 共用这里的钩子与持久化值。
package pin

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var pythonProgramRe = regexp.MustCompile(`^python(?:\d+(?:\.\d+)?)?$`)

var nodePrograms = map[string]bool{"node": true, "nodejs": true}

// nodeExtensions 是能启动 Node 的脚本扩展名（直接执行带 shebang 的脚本，
// 或 node 的第二个词）。
var nodeExtensions = map[string]bool{
	".js": true, ".mjs": true, ".cjs": true, ".jsx": true,
	".ts": true, ".mts": true, ".cts": true, ".tsx": true,
}

// Config 是要固定的时刻和种子。JSON 字段由 app 配置和
// recorded-from.json 共用。
type Config struct {
	NowMS int64  `json:"now_ms"`
	Seed  uint32 `json:"seed"`
}

// Default 是固定的 2023-11-14T22:13:20Z 与种子 1。
func Default() *Config {
	return &Config{NowMS: 1_700_000_000_000, Seed: 1}
}

// Clone 复制配置，避免调用方改到已保存的值。
func Clone(cfg *Config) *Config {
	if cfg == nil {
		return nil
	}
	copy := *cfg
	return &copy
}

// NodeHookFile 是 Prepare 写进临时目录的 Node 预加载模块。
const NodeHookFile = "node_pin.cjs"

// Prepare 把 Python 的 sitecustomize 钩子和 Node 的预加载模块写到临时目录；
// 返回的目录同时用于 PYTHONPATH 与 NODE_OPTIONS。
func Prepare(cfg *Config) (string, func(), error) {
	noop := func() {}
	if cfg == nil {
		return "", noop, nil
	}
	dir, err := os.MkdirTemp("", "golang-anything-pin-*")
	if err != nil {
		return "", noop, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if err := os.WriteFile(filepath.Join(dir, "sitecustomize.py"), []byte(Hook), 0o644); err != nil {
		cleanup()
		return "", noop, err
	}
	if err := os.WriteFile(filepath.Join(dir, NodeHookFile), []byte(NodeHook), 0o644); err != nil {
		cleanup()
		return "", noop, err
	}
	return dir, cleanup, nil
}

// ApplyEnv 把固定时钟/种子写入命令环境；PYTHONPATH 前置钩子目录。
func ApplyEnv(env []string, cfg *Config, dir string) []string {
	if cfg == nil {
		return env
	}
	env = ApplyVars(env, cfg)
	if dir != "" {
		path := dir
		if old, ok := Value(env, "PYTHONPATH"); ok && old != "" {
			path += string(os.PathListSeparator) + old
		}
		env = Set(env, "PYTHONPATH", path)
		env = Set(env, "PYTHONDONTWRITEBYTECODE", "1")
	}
	return env
}

// ApplyNodeEnv 把固定时钟/种子写入命令环境；NODE_OPTIONS 前置 --require
// 预加载模块，并保留调用方已有的 NODE_OPTIONS。
func ApplyNodeEnv(env []string, cfg *Config, dir string) []string {
	if cfg == nil {
		return env
	}
	env = ApplyVars(env, cfg)
	if dir != "" {
		opt := nodeRequireOption(filepath.Join(dir, NodeHookFile))
		options := opt
		if old, ok := Value(env, "NODE_OPTIONS"); ok && old != "" {
			if strings.Contains(old, opt) {
				options = old
			} else {
				options += " " + old
			}
		}
		env = Set(env, "NODE_OPTIONS", options)
	}
	return env
}

// ApplyVars 只写两种语言都能读取的固定值（Go 端口也读这些变量）。
func ApplyVars(env []string, cfg *Config) []string {
	env = Set(env, "GOLANG_ANYTHING_NOW_MS", strconv.FormatInt(cfg.NowMS, 10))
	env = Set(env, "GOLANG_ANYTHING_SEED", strconv.FormatUint(uint64(cfg.Seed), 10))
	return Set(env, "TZ", "UTC")
}

// nodeRequireOption 生成可以放进 NODE_OPTIONS 的 --require 片段。Node 自己
// 切分这个字符串，路径里的空格用双引号保留。
func nodeRequireOption(path string) string {
	path = filepath.ToSlash(path)
	path = strings.ReplaceAll(path, `"`, `\"`)
	return `--require "` + path + `"`
}

// Value 读取环境变量列表中的最后一个值。
func Value(env []string, key string) (string, bool) {
	prefix := key + "="
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], prefix) {
			return strings.TrimPrefix(env[i], prefix), true
		}
	}
	return "", false
}

// Set 替换或追加一个环境变量。
func Set(env []string, key, value string) []string {
	prefix := key + "="
	out := env[:0]
	for _, item := range env {
		if !strings.HasPrefix(item, prefix) {
			out = append(out, item)
		}
	}
	return append(out, prefix+value)
}

// IsPythonRun 判断命令是否启动 Python：解释器在前两位，或第二个词是
// .py 脚本。
func IsPythonRun(run []string) bool {
	for i := 0; i < len(run) && i < 2; i++ {
		if isPythonProgram(run[i]) {
			return true
		}
	}
	return len(run) > 1 && strings.HasSuffix(strings.ToLower(run[1]), ".py")
}

func isPythonProgram(program string) bool {
	base := strings.ToLower(filepath.Base(program))
	base = strings.TrimSuffix(base, ".exe")
	return pythonProgramRe.MatchString(base)
}

// IsNodeRun 判断命令是否启动 Node：解释器在前两位，或第一个词本身就是
// JS/TS 脚本（直接执行带 shebang 的脚本）。bun、deno 和 npx 不算，它们不
// 保证加载 NODE_OPTIONS 的 --require。
func IsNodeRun(run []string) bool {
	if len(run) == 0 {
		return false
	}
	if nodeExtensions[strings.ToLower(filepath.Ext(run[0]))] {
		return true
	}
	for i := 0; i < len(run) && i < 2; i++ {
		if isNodeProgram(run[i]) {
			return true
		}
	}
	return false
}

func isNodeProgram(program string) bool {
	base := strings.ToLower(filepath.Base(program))
	base = strings.TrimSuffix(base, ".exe")
	return nodePrograms[base]
}

// Hook 由 Python 的 site 模块自动导入。它固定挂钟时间、datetime 与 random
// 模块的默认种子；time.monotonic、os.urandom、secrets、uuid 和 random.Random()
// 不固定，见 README 的限制说明。它还会继续执行被它遮住的用户 sitecustomize。
const Hook = `# Written by golang-anything record --pin-clock; loaded through PYTHONPATH.
import datetime as _datetime
import importlib.util as _importlib_util
import os as _os
import random as _random
import sys as _sys
import time as _time

_NOW_MS = int(_os.environ.get("GOLANG_ANYTHING_NOW_MS", "1700000000000"))
_SEED = int(_os.environ.get("GOLANG_ANYTHING_SEED", "1"))
_NOW_SECS = _NOW_MS / 1000.0

# Wall clock and the helpers that read it without an argument.
_time.time = lambda: _NOW_SECS
_time.time_ns = lambda: _NOW_MS * 1000000
_real_localtime = _time.localtime
for _name in ("localtime", "gmtime"):
    _real = getattr(_time, _name)
    setattr(_time, _name, (lambda secs=None, _real=_real: _real(_NOW_SECS if secs is None else secs)))
_real_ctime = _time.ctime
_time.ctime = lambda secs=None: _real_ctime(_NOW_SECS if secs is None else secs)
_real_asctime = _time.asctime
_time.asctime = lambda t=None: _real_asctime(_real_localtime(_NOW_SECS) if t is None else t)
_real_strftime = _time.strftime
_time.strftime = lambda fmt, t=None: _real_strftime(fmt, _real_localtime(_NOW_SECS) if t is None else t)
if hasattr(_time, "tzset"):
    _time.tzset()

# datetime.now/utcnow/today and date.today read the pinned instant. The datetime
# subclass also inherits the pinned date class so isinstance(x, datetime.date) holds.
_RealDatetime = _datetime.datetime
_RealDate = _datetime.date


class _PinnedDate(_RealDate):
    @classmethod
    def today(cls):
        return cls.fromtimestamp(_NOW_SECS)


class _PinnedDatetime(_PinnedDate, _RealDatetime):
    @classmethod
    def now(cls, tz=None):
        return cls.fromtimestamp(_NOW_SECS, tz)

    @classmethod
    def utcnow(cls):
        return cls.utcfromtimestamp(_NOW_SECS)

    @classmethod
    def today(cls):
        return cls.fromtimestamp(_NOW_SECS)


_datetime.date = _PinnedDate
_datetime.datetime = _PinnedDatetime

# Seed the module-level Mersenne Twister. Explicit seeds still work; a no-argument
# seed() (which would read os.urandom) uses the recording seed instead.
_random.seed(_SEED)
_real_seed = _random.seed


def _pinned_seed(a=None, version=2):
    return _real_seed(_SEED if a is None else a, version)


_random.seed = _pinned_seed

# Run the sitecustomize this file shadows, if one exists later on sys.path.
_here = _os.path.dirname(_os.path.abspath(__file__))
for _entry in list(_sys.path):
    try:
        _dir = _os.path.abspath(_entry or _os.getcwd())
    except Exception:
        continue
    if _dir == _here:
        continue
    _candidate = _os.path.join(_dir, "sitecustomize.py")
    if not _os.path.isfile(_candidate):
        continue
    _spec = _importlib_util.spec_from_file_location("sitecustomize", _candidate)
    if _spec is not None and _spec.loader is not None:
        _module = _importlib_util.module_from_spec(_spec)
        _spec.loader.exec_module(_module)
    break
`

// NodeHook 由 NODE_OPTIONS=--require 预加载。它固定 Date.now()、无参数的
// new Date()/Date() 和 Math.random()；带参数的 new Date(x) 仍返回 x，
// Date.parse/UTC 和已有的定时器、performance.now 不固定，见 README 的
// 限制说明。
const NodeHook = `// Written by golang-anything record --pin-clock; loaded through NODE_OPTIONS=--require.
const NOW_MS = Number(process.env.GOLANG_ANYTHING_NOW_MS || '1700000000000');
let seed = Number(process.env.GOLANG_ANYTHING_SEED || '1') >>> 0;
process.env.TZ = 'UTC';

const RealDate = globalThis.Date;
function PinnedDate(...args) {
  if (new.target === undefined) {
    return new RealDate(NOW_MS).toString();
  }
  if (args.length === 0) args = [NOW_MS];
  return Reflect.construct(RealDate, args, new.target);
}
PinnedDate.prototype = RealDate.prototype;
Object.defineProperty(PinnedDate.prototype, 'constructor', {
  value: PinnedDate, writable: true, configurable: true,
});
Object.defineProperty(PinnedDate, 'name', { value: 'Date' });
PinnedDate.now = () => NOW_MS;
PinnedDate.parse = RealDate.parse;
PinnedDate.UTC = RealDate.UTC;
globalThis.Date = PinnedDate;

// mulberry32：同一个种子给出同一串随机数。
Math.random = function () {
  seed = (seed + 0x6D2B79F5) >>> 0;
  let t = seed;
  t = Math.imul(t ^ (t >>> 15), t | 1);
  t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};
`
