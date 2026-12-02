package gotarget

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// tsCaptureBlock 追加到源文件末尾，包裹已声明的导出函数。测试运行器通过
// 自己的模块系统加载源码，外部 Node 钩子看不到调用，所以与 rust-anything
// 一样直接改源文件，运行结束再从备份恢复。
const tsCaptureBlock = `// golang-anything record --from-tests: removed when the tests finish.
/* c8 ignore start */
/* istanbul ignore next */
{
  const __gaFs = globalThis.process?.getBuiltinModule?.('node:fs')
  const __gaOut = globalThis.process?.env?.GOLANG_ANYTHING_CAPTURE
  const __gaCount = new globalThis.Map()
  const __gaEnc = (v) => {
    if (v === undefined) return { $undefined: true }
    if (v === null) return null
    const t = typeof v
    if (t === 'number') {
      if (globalThis.Number.isNaN(v)) return { $num: 'NaN' }
      if (v === globalThis.Infinity) return { $num: 'Infinity' }
      if (v === -globalThis.Infinity) return { $num: '-Infinity' }
      if (globalThis.Object.is(v, -0)) return { $num: '-0' }
      return v
    }
    if (t === 'bigint') return { $repr: v.toString() + 'n' }
    if (t === 'string' || t === 'boolean') return v
    if (t === 'function') return { $repr: globalThis.String(v) }
    if (t === 'symbol') return { $repr: globalThis.String(v) }
    if (globalThis.Array.isArray(v)) return v.map(__gaEnc)
    try { return globalThis.JSON.parse(globalThis.JSON.stringify(v)) } catch { return { $repr: globalThis.String(v) } }
  }
  const __gaWrap = (name, orig) => {
    if (!__gaFs || !__gaOut || typeof orig !== 'function') return orig
    const wrapped = function (...args) {
      const n = __gaCount.get(name) ?? 0
      if (n < 5000) {
        __gaCount.set(name, n + 1)
        try { __gaFs.appendFileSync(__gaOut, globalThis.JSON.stringify({ fn: name, args: globalThis.Array.from(args, __gaEnc) }) + '\n') } catch {}
      }
      return new.target ? globalThis.Reflect.construct(orig, args, new.target) : orig.apply(this, args)
    }
    if (typeof exports === 'object' && exports !== null) {
      for (const key of [name, 'default']) if (exports[key] === orig) exports[key] = wrapped
    }
    return wrapped
  }
__GA_WRAPS__}
/* c8 ignore stop */
`

const tsBackupSuffix = ".golang-anything-backup"

func captureTS(m model.Manifest, portDir, root string, command []string, timeout time.Duration) (CaptureResult, error) {
	var res CaptureResult
	exported := map[string]bool{}
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); ok {
			exported[fn.Name] = true
		}
	}
	if len(exported) == 0 {
		return res, errors.New("没有可捕获的导出函数")
	}
	work := filepath.Join(portDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return res, err
	}
	raw := filepath.Join(work, "test-calls.raw.jsonl")
	_ = os.Remove(raw)
	restore, err := instrumentTS(m, root, raw)
	if err != nil {
		return res, err
	}
	defer restore()

	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"GOLANG_ANYTHING_CAPTURE="+raw,
		"CI=1",
	)
	output, runErr := proc.Run(cmd, timeout)
	if _, statErr := os.Stat(raw); statErr != nil {
		return res, fmt.Errorf("测试命令没有调用导出函数（%s）：%v\n%s", m.Module, runErr, output)
	}
	res.TestsPassed = runErr == nil
	inputs, per, err := filterCaptured(raw, exported)
	if err != nil {
		return res, err
	}
	res.Inputs = inputs
	res.PerFunction = per
	return res, nil
}

// instrumentTS 为每个含导出函数声明的文件追加捕获块，返回恢复函数。
func instrumentTS(m model.Manifest, root, raw string) (func(), error) {
	byFile := map[string][]string{}
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); ok {
			byFile[m.Unit] = append(byFile[m.Unit], fn.Name)
		}
	}
	files := make([]string, 0, len(byFile))
	for file := range byFile {
		files = append(files, file)
	}
	sort.Strings(files)
	var backedUp []string
	restore := func() {
		for _, path := range backedUp {
			backup := path + tsBackupSuffix
			if err := copyFile(backup, path); err == nil {
				_ = os.Remove(backup)
			}
		}
	}
	// 上一次运行被 kill 时可能留下备份；先恢复，避免在已插桩的文件上再插桩。
	for _, file := range files {
		path := filepath.Join(root, filepath.FromSlash(file))
		restoreStaleTSBackup(path)
	}
	for _, file := range files {
		path := filepath.Join(root, filepath.FromSlash(file))
		text, err := os.ReadFile(path)
		if err != nil {
			return restore, err
		}
		var names []string
		for _, name := range byFile[file] {
			re := regexp.MustCompile(`\bfunction\s*\*?\s*` + regexp.QuoteMeta(name) + `\s*[<(]`)
			if re.Match(text) {
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			continue
		}
		if err := copyFile(path, path+tsBackupSuffix); err != nil {
			return restore, err
		}
		backedUp = append(backedUp, path)
		var wraps strings.Builder
		for _, name := range names {
			fmt.Fprintf(&wraps, "  %s = __gaWrap(%q, %s)\n", name, name, name)
		}
		block := strings.ReplaceAll(tsCaptureBlock, "__GA_WRAPS__", wraps.String())
		prefix := ""
		switch {
		case strings.HasSuffix(file, ".ts"), strings.HasSuffix(file, ".tsx"), strings.HasSuffix(file, ".mts"):
			prefix = "// @ts-nocheck\n"
		}
		if !strings.HasSuffix(string(text), "\n") {
			text = append(text, '\n')
		}
		instrumented := append([]byte(prefix), text...)
		instrumented = append(instrumented, []byte(block)...)
		if err := os.WriteFile(path, instrumented, 0o644); err != nil {
			return restore, err
		}
	}
	return restore, nil
}

func restoreStaleTSBackup(path string) {
	backup := path + tsBackupSuffix
	if _, err := os.Stat(backup); err == nil {
		if err := copyFile(backup, path); err == nil {
			_ = os.Remove(backup)
		}
	}
}
