// Child-process waits at function level.
//
// A blocking call (Node's execSync/spawnSync, Python's subprocess.run/os.system) shows up in a
// CPU profile as time spent in the call, but not as a reason. This file installs a small hook
// for the profiled run, measures each blocking call's wall time, and charges it to the user
// functions on the stack. Java's JFR execution samples do not expose blocked time, so Java is
// reported as unsupported instead of guessed.
package profile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ChildProcess 是一个用户函数等待的子进程调用。
type ChildProcess struct {
	Command  string  `json:"command,omitempty"`
	File     string  `json:"file"`
	Line     int     `json:"line,omitempty"`
	Function string  `json:"function"`
	MS       float64 `json:"ms"`
}

type waitFrame struct {
	File string `json:"file"`
	Name string `json:"name"`
	Line int    `json:"line"`
}

type childWait struct {
	MS      float64     `json:"ms"`
	Command string      `json:"command,omitempty"`
	Frames  []waitFrame `json:"frames"`
}

// readChildWaits 读取钩子写出的 JSONL。损坏的行跳过：钩子只是辅助信息，不能因此
// 让 profile 失败。
func readChildWaits(path string) []childWait {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var waits []childWait
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var w childWait
		if json.Unmarshal([]byte(line), &w) == nil && w.MS > 0 && len(w.Frames) > 0 {
			waits = append(waits, w)
		}
	}
	return waits
}

// annotateWaits 把等待时间记到同名同文件的 Hot 上，并返回等待明细。等待按栈上的
// 每个用户函数各记一次（包含式），与 profile 的 cumMs 口径一致。
func annotateWaits(hot []Hot, waits []childWait, repo string) []ChildProcess {
	type key struct{ file, name string }
	byKey := map[key][]int{}
	for i := range hot {
		if hot[i].File == "" || strings.HasPrefix(hot[i].Name, "<") {
			continue
		}
		byKey[key{absFile(hot[i].File, repo), hot[i].Name}] = append(byKey[key{absFile(hot[i].File, repo), hot[i].Name}], i)
	}
	waitsMS := make([]float64, len(hot))
	var procs []ChildProcess
	for _, w := range waits {
		seen := map[key]bool{}
		for _, f := range w.Frames {
			if f.File == "" || f.Name == "" || strings.HasPrefix(f.Name, "<") {
				continue
			}
			k := key{absFile(f.File, repo), f.Name}
			if seen[k] {
				continue
			}
			seen[k] = true
			for _, i := range byKey[k] {
				waitsMS[i] += w.MS
			}
		}
		// 明细里的“发起调用的函数”是栈上最靠近调用的用户帧。
		if w.Frames[0].File != "" {
			procs = append(procs, ChildProcess{
				Command: w.Command, File: w.Frames[0].File, Line: w.Frames[0].Line,
				Function: w.Frames[0].Name, MS: w.MS,
			})
		}
	}
	for i := range hot {
		if waitsMS[i] <= 0 {
			continue
		}
		denom := hot[i].CumMS
		if denom <= 0 {
			denom = hot[i].SelfMS
		}
		if denom <= 0 {
			continue
		}
		pct := 100 * waitsMS[i] / denom
		if pct < 1 {
			continue
		}
		if pct > 100 {
			pct = 100
		}
		hot[i].ChildPct = &pct
	}
	sort.SliceStable(procs, func(i, j int) bool {
		if procs[i].MS != procs[j].MS {
			return procs[i].MS > procs[j].MS
		}
		if procs[i].File != procs[j].File {
			return procs[i].File < procs[j].File
		}
		return procs[i].Line < procs[j].Line
	})
	return procs
}

// absFile 把 profiler 与钩子给出的路径变成可比较的绝对真实路径。cpuprofile 用
// file:// URL，cProfile 可能给相对路径。
func absFile(file, repo string) string {
	file = strings.TrimPrefix(file, "file://")
	file = strings.ReplaceAll(file, "\\", "/")
	if !filepath.IsAbs(file) {
		file = filepath.Join(repo, file)
	}
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	}
	return filepath.Clean(file)
}

// pythonWaitHook 在站点初始化时包裹会阻塞等待子进程的 Python 调用。用线程本地深度
// 只记录最外层调用，避免 subprocess.run 内部的 Popen.wait/communicate 重复计时。
const pythonWaitHook = `# golang-anything profile: measures waits on child processes.
import atexit
import json
import os
import subprocess
import sys
import sysconfig
import threading
import time

_OUT = os.environ.get("GOLANG_ANYTHING_CHILD_WAITS")
_HOOK = os.path.realpath(__file__)
_WAITS = []
_LOCK = threading.Lock()
_DEPTH = threading.local()
_ROOTS = set()
for _key in ("stdlib", "platstdlib"):
    try:
        _ROOTS.add(os.path.realpath(sysconfig.get_paths()[_key]))
    except Exception:
        pass
for _p in sys.path:
    if _p and ("site-packages" in _p or "dist-packages" in _p):
        try:
            _ROOTS.add(os.path.realpath(_p))
        except Exception:
            pass


def _depth():
    return getattr(_DEPTH, "n", 0)


def _user(file):
    if not file or file.startswith("<") or file.startswith("~"):
        return False
    path = os.path.realpath(file)
    if path == _HOOK:
        return False
    for root in _ROOTS:
        if path == root or path.startswith(root + os.sep):
            return False
    return True


def _frames():
    frames = []
    seen = set()
    f = sys._getframe(1)
    while f is not None:
        file = f.f_code.co_filename
        if _user(file):
            path = os.path.realpath(file)
            key = (path, f.f_code.co_name)
            if key not in seen:
                seen.add(key)
                frames.append({"file": path, "name": f.f_code.co_name, "line": f.f_lineno})
        f = f.f_back
    return frames


def _command(args, kwargs):
    try:
        first = kwargs.get("args")
        if first is None and args:
            first = args[0]
        if isinstance(first, str):
            parts = first.split()
            return parts[0] if parts else first
        if isinstance(first, (list, tuple)) and first:
            return str(first[0])
    except Exception:
        pass
    return ""


def _record(ms, args, kwargs):
    frames = _frames()
    if not frames:
        return
    item = {"ms": ms, "frames": frames}
    command = _command(args, kwargs)
    if command:
        item["command"] = command
    with _LOCK:
        _WAITS.append(item)


def _wrap(orig, name):
    def wrapped(*args, **kwargs):
        depth = _depth()
        _DEPTH.n = depth + 1
        start = time.perf_counter()
        try:
            return orig(*args, **kwargs)
        finally:
            _DEPTH.n = depth
            if depth == 0:
                _record((time.perf_counter() - start) * 1000.0, args, kwargs)
    wrapped.__name__ = getattr(orig, "__name__", name)
    wrapped.__doc__ = getattr(orig, "__doc__", None)
    return wrapped


def _patch(module, names):
    for name in names:
        orig = getattr(module, name, None)
        if callable(orig):
            setattr(module, name, _wrap(orig, name))


if _OUT:
    _patch(subprocess, ["run", "call", "check_call", "check_output", "getoutput", "getstatusoutput"])
    for _name in ("wait", "communicate", "__exit__"):
        _orig = getattr(subprocess.Popen, _name, None)
        if callable(_orig):
            setattr(subprocess.Popen, _name, _wrap(_orig, _name))
    if callable(getattr(os, "system", None)):
        os.system = _wrap(os.system, "system")

    def _dump():
        if not _WAITS:
            return
        try:
            with open(_OUT, "w", encoding="utf-8") as f:
                for item in _WAITS:
                    f.write(json.dumps(item, ensure_ascii=False, allow_nan=False) + "\n")
        except Exception:
            pass

    atexit.register(_dump)
`

// nodeWaitHook 包裹 Node 的同步子进程调用。栈用 V8 的调用点对象读取，只保留用户
// 文件（排除 node: 内部模块与 node_modules）。每次调用同步追加，进程被信号结束时
// 也不丢。
const nodeWaitHook = `'use strict'
const fs = require('node:fs')
const path = require('node:path')
const cp = require('node:child_process')
const url = require('node:url')

const out = process.env.GOLANG_ANYTHING_CHILD_WAITS
const hook = __filename
let depth = 0

function isUser(file) {
  if (!file || file.startsWith('node:') || file.startsWith('internal/') || file.startsWith('<')) return false
  if (file.startsWith('file://')) {
    try { file = url.fileURLToPath(file) } catch {}
  }
  if (file.includes('/node_modules/') || file.includes('\\node_modules\\')) return false
  try { if (path.resolve(file) === path.resolve(hook)) return false } catch {}
  return true
}

function frames() {
  const err = new Error()
  Error.captureStackTrace(err, frames)
  const found = []
  const seen = new Set()
  for (const line of (err.stack || '').split('\n').slice(1)) {
    const m = line.match(/^\s*at (?:(.+?) )?\(?(.+?):(\d+):(\d+)\)?$/)
    if (!m) continue
    let file = m[2]
    if (file.startsWith('file://')) {
      try { file = url.fileURLToPath(file) } catch {}
    }
    if (!isUser(file)) continue
    const name = m[1] || '(anonymous)'
    const key = file + '\0' + name
    if (seen.has(key)) continue
    seen.add(key)
    found.push({ file, name, line: Number(m[3]) })
  }
  return found
}

function wrap(name, orig) {
  if (typeof orig !== 'function') return orig
  const wrapped = function(...args) {
    depth++
    const start = process.hrtime.bigint()
    try {
      return orig.apply(this, args)
    } finally {
      depth--
      if (depth === 0 && out) {
        const ms = Number(process.hrtime.bigint() - start) / 1e6
        const stack = frames()
        if (stack.length) {
          const first = args[0]
          let command
          if (typeof first === 'string') command = first.split(/\s+/)[0]
          else if (Array.isArray(first) && first.length) command = String(first[0])
          try {
            const item = { ms, frames: stack }
            if (command) item.command = command
            fs.appendFileSync(out, JSON.stringify(item) + '\n')
          } catch {}
        }
      }
    }
  }
  Object.defineProperty(wrapped, 'name', { value: name })
  return wrapped
}

if (out) {
  for (const name of ['execSync', 'execFileSync', 'spawnSync']) {
    cp[name] = wrap(name, cp[name])
  }
}
`

// writeWaitHook 把对应语言的钩子写到 dir，返回钩子路径（可能为空）。
func writeWaitHook(lang, dir string) (string, error) {
	switch lang {
	case "python":
		path := filepath.Join(dir, "sitecustomize.py")
		return path, os.WriteFile(path, []byte(pythonWaitHook), 0o644)
	case "node":
		path := filepath.Join(dir, "golang-anything-waits.js")
		return path, os.WriteFile(path, []byte(nodeWaitHook), 0o644)
	}
	return "", nil
}
