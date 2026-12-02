package gotarget

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// WithOwnInputs 返回 record 要读的输入文件：own 的行在前，captured 在后。
// 没有 own 时直接用 captured。合并文件写在端口的工作目录里。
func WithOwnInputs(portDir, own, captured string) (string, error) {
	if own == "" {
		return captured, nil
	}
	text, err := os.ReadFile(own)
	if err != nil {
		return "", err
	}
	if len(text) > 0 && text[len(text)-1] != '\n' {
		text = append(text, '\n')
	}
	rest, err := os.ReadFile(captured)
	if err != nil {
		return "", err
	}
	text = append(text, rest...)
	dir := filepath.Join(portDir, WorkDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	combined := filepath.Join(dir, "record-inputs.jsonl")
	if err := os.WriteFile(combined, text, 0o644); err != nil {
		return "", err
	}
	return combined, nil
}

// capturePerFunction 是每个函数保留的捕获调用数：足够覆盖一套测试，又不至于把
// cases.jsonl 撑大。
const capturePerFunction = 1000

// CaptureResult 是一次 `record --from-tests -- <command>` 的结果。
type CaptureResult struct {
	// Inputs 是写出的 `--inputs` 文件，一行一个 {"fn","args","kwargs"}。
	Inputs      string
	PerFunction map[string]int
	TestsPassed bool
}

// Capture 运行单元自己的测试命令，并把测试执行期间对导出函数的调用保存成
// `--inputs` 格式。它真的执行测试：Python 通过 sitecustomize 导入钩子在模块加载后
// 包裹导出函数；静态字面量解析留在没有测试命令的兼容路径里，不能替代这里。
func Capture(portDir string, command []string, timeout time.Duration) (CaptureResult, error) {
	var res CaptureResult
	if len(command) == 0 {
		return res, errors.New("需要测试命令，例如 record <port> --from-tests -- pytest")
	}
	// 测试命令以源的根目录为工作目录，钩子目录和捕获文件的相对路径会被
	// 再解析一次；先把端口目录变成绝对路径。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return res, err
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return res, err
	}
	root := m.Root
	if root == "" {
		root = m.SourceRoot
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return res, err
	}
	if m.Lang == model.Ts {
		return captureTS(m, portDir, root, command, timeout)
	}
	if m.Lang != model.Python {
		return res, fmt.Errorf("执行测试命令捕获目前只支持 TS/JS 与 Python 单元，%s 单元不支持；静态字面量路径仍可用", m.Lang)
	}
	var exported []string
	set := map[string]bool{}
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); ok && !set[fn.Name] {
			set[fn.Name] = true
			exported = append(exported, fn.Name)
		}
	}
	if len(exported) == 0 {
		return res, errors.New("没有可捕获的导出函数")
	}
	sort.Strings(exported)
	if m.Unit == "" {
		return res, errors.New("manifest 缺少 unit，无法定位要包裹的模块")
	}
	unit := m.Unit
	if !filepath.IsAbs(unit) {
		unit = filepath.Join(root, filepath.FromSlash(unit))
	}
	unit, err = filepath.Abs(unit)
	if err != nil {
		return res, err
	}
	if real, err := filepath.EvalSymlinks(unit); err == nil {
		unit = real
	}
	work := filepath.Join(portDir, WorkDir)
	hookDir := filepath.Join(work, "from-tests")
	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		return res, err
	}
	if err := os.WriteFile(filepath.Join(hookDir, "sitecustomize.py"), []byte(pythonCaptureHook), 0o644); err != nil {
		return res, err
	}
	raw := filepath.Join(work, "test-calls.raw.jsonl")
	_ = os.Remove(raw)
	want, err := json.Marshal(map[string][]string{unit: exported})
	if err != nil {
		return res, err
	}
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = root
	cmd.Env = captureEnv(hookDir, raw, string(want))
	output, runErr := proc.Run(cmd, timeout)
	if _, statErr := os.Stat(raw); statErr != nil {
		return res, fmt.Errorf("测试命令没有加载捕获钩子（模块 %s 可能没有被导入，或 sitecustomize 被禁用）：%v\n%s",
			m.Module, runErr, output)
	}
	res.TestsPassed = runErr == nil
	inputs, per, err := filterCaptured(raw, set)
	if err != nil {
		return res, err
	}
	res.Inputs = inputs
	res.PerFunction = per
	return res, nil
}

// captureEnv 保留调用方的环境变量，但替换 PYTHONPATH，让本次的 sitecustomize 先被
// 导入，同时保留调用方原来的导入路径。
func captureEnv(hookDir, raw, want string) []string {
	var env []string
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "PYTHONPATH=") {
			continue
		}
		env = append(env, item)
	}
	pyPath := hookDir
	if existing := os.Getenv("PYTHONPATH"); existing != "" {
		pyPath += string(os.PathListSeparator) + existing
	}
	return append(env,
		"PYTHONPATH="+pyPath,
		"GOLANG_ANYTHING_CAPTURE="+raw,
		"GOLANG_ANYTHING_CAPTURE_FUNCS="+want,
		"PYTHONDONTWRITEBYTECODE=1",
		"CI=1",
	)
}

// filterCaptured 只保留导出函数的调用，按整行去重，再按函数限流，写出
// test-inputs.jsonl。
func filterCaptured(raw string, exported map[string]bool) (string, map[string]int, error) {
	data, err := os.ReadFile(raw)
	if err != nil {
		return "", nil, err
	}
	seen := map[string]bool{}
	per := map[string]int{}
	var out strings.Builder
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var call struct {
			Fn     string          `json:"fn"`
			Args   json.RawMessage `json:"args"`
			Kwargs json.RawMessage `json:"kwargs"`
		}
		if json.Unmarshal([]byte(line), &call) != nil {
			continue
		}
		if !exported[call.Fn] || len(call.Args) == 0 || call.Args[0] != '[' {
			continue
		}
		if seen[line] {
			continue
		}
		if per[call.Fn] >= capturePerFunction {
			continue
		}
		seen[line] = true
		per[call.Fn]++
		out.WriteString(line)
		out.WriteByte('\n')
	}
	inputs := filepath.Join(filepath.Dir(raw), "test-inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(out.String()), 0o644); err != nil {
		return "", nil, err
	}
	return inputs, per, nil
}

// pythonCaptureHook 在模块加载后包裹导出函数，把每次调用的名字与能还原成
// JSON 的参数追加到 GOLANG_ANYTHING_CAPTURE。不能还原的值（函数、自定义对象、
// 非字符串键的 dict）让整条调用跳过，而不是伪造一个参数。
const pythonCaptureHook = `# golang-anything record --from-tests: wraps the unit's functions when their module loads.
import base64
import functools
import importlib.abc
import importlib.machinery
import inspect
import json
import math
import os
import sys

_BIG = 2 ** 53
_OUT = os.environ.get("GOLANG_ANYTHING_CAPTURE")
_WANT = json.loads(os.environ.get("GOLANG_ANYTHING_CAPTURE_FUNCS") or "{}")
_COUNT = {}
if _OUT:
    open(_OUT, "a", encoding="utf-8").close()


def _enc(v):
    if v is None or isinstance(v, bool):
        return v, True
    if isinstance(v, str):
        try:
            v.encode("utf-8")
        except UnicodeEncodeError:
            return None, False
        return v, True
    if isinstance(v, int):
        if -_BIG < v < _BIG:
            return v, True
        return None, False
    if isinstance(v, float):
        if math.isnan(v):
            return {"$num": "NaN"}, True
        if math.isinf(v):
            return {"$num": "Infinity" if v > 0 else "-Infinity"}, True
        return v, True
    if isinstance(v, (bytes, bytearray)):
        return {"$bytes": base64.b64encode(bytes(v)).decode("ascii")}, True
    if isinstance(v, (list, tuple)):
        out = []
        for item in v:
            value, ok = _enc(item)
            if not ok:
                return None, False
            out.append(value)
        return out, True
    if isinstance(v, dict):
        out = {}
        for key, item in v.items():
            if not isinstance(key, str):
                return None, False
            value, ok = _enc(item)
            if not ok:
                return None, False
            out[key] = value
        return out, True
    return None, False


def _wrap(name, orig):
    try:
        sig = inspect.signature(orig)
    except (TypeError, ValueError):
        sig = None

    @functools.wraps(orig)
    def wrapped(*args, **kwargs):
        n = _COUNT.get(name, 0)
        if n < 1000 and sig is not None:
            try:
                bound = sig.bind(*args, **kwargs)
                values, ok = _enc(list(bound.args))
                if ok:
                    case = {"fn": name, "args": values}
                    if bound.kwargs:
                        kws, ok = _enc(dict(bound.kwargs))
                        if not ok:
                            raise ValueError("kwargs")
                        case["kwargs"] = kws
                    line = json.dumps(case, ensure_ascii=False, allow_nan=False)
                    with open(_OUT, "a", encoding="utf-8") as f:
                        f.write(line + "\n")
                    _COUNT[name] = n + 1
            except Exception:
                pass
        return orig(*args, **kwargs)

    return wrapped


class _Loader(importlib.abc.Loader):
    def __init__(self, inner, names):
        self.inner = inner
        self.names = names

    def create_module(self, spec):
        return self.inner.create_module(spec)

    def exec_module(self, module):
        self.inner.exec_module(module)
        for name in self.names:
            orig = getattr(module, name, None)
            if callable(orig):
                setattr(module, name, _wrap(name, orig))


class _Finder(importlib.abc.MetaPathFinder):
    def find_spec(self, fullname, path, target=None):
        spec = importlib.machinery.PathFinder.find_spec(fullname, path)
        if spec is None or spec.origin is None or spec.loader is None:
            return None
        names = _WANT.get(os.path.realpath(spec.origin))
        if not names:
            return None
        spec.loader = _Loader(spec.loader, names)
        return spec


if _OUT and _WANT:
    sys.meta_path.insert(0, _Finder())
`
