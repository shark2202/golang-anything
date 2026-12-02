package switchunit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang-anything/internal/cases"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

// SwitchName 是单元的 kill switch 环境变量名，例如 GOLANG_ANYTHING_UNIT_SLUG。
// 与 GOLANG_ANYTHING_MODE=old 一样，只影响本单元。
func SwitchName(m model.Manifest) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(m.LibName()) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return "GOLANG_ANYTHING_UNIT_" + b.String()
}

// sourceFile 返回单元的源文件绝对路径。
func sourceFile(m model.Manifest) string {
	return filepath.Join(m.Root, filepath.FromSlash(m.Unit))
}

// load 读取端口 manifest，并拒绝无法原位切换的单元。
func load(portDir string) (model.Manifest, string, error) {
	abs, err := filepath.Abs(portDir)
	if err != nil {
		return model.Manifest{}, "", err
	}
	m, err := gotarget.ReadManifest(abs)
	if err != nil {
		return model.Manifest{}, "", err
	}
	switch m.Lang {
	case model.Python, model.Java, model.Ts:
	default:
		return model.Manifest{}, "", fmt.Errorf("enable/disable 支持 Python、Java 和 Node/TS 单元：%s 是 %s", m.Unit, m.Lang)
	}
	// c-shared 覆盖 Python/Java/Node；wasm 只覆盖 Node/TS（syscall/js 回桥）。
	switch m.Kind {
	case "c-shared":
	case "wasm":
		if m.Lang != model.Ts {
			return model.Manifest{}, "", fmt.Errorf("--kind wasm 只支持 TypeScript/JavaScript 单元：%s 是 %s", m.Unit, m.Lang)
		}
	default:
		return model.Manifest{}, "", fmt.Errorf("%s 不是 --kind c-shared 或 --kind wasm 端口；先运行 bridge --kind c-shared|wasm（当前 kind=%q）", abs, m.Kind)
	}
	if hostWrapperPath(m) == "" {
		return model.Manifest{}, "", fmt.Errorf("无法为 %s 推导宿主 wrapper 路径", m.Unit)
	}
	return m, abs, nil
}

// bridgeKind 是端口回桥产物名，用于提示先运行哪条 bridge 命令。
func bridgeKind(m model.Manifest) string {
	if m.Kind == "wasm" {
		return "wasm"
	}
	return "c-shared"
}

// hostWrapperPath 返回端口 wrapper/ 下与原单元路径对应的宿主 wrapper
// （相对路径，不含 wrapper 目录本身）。
func hostWrapperPath(m model.Manifest) string {
	switch m.Lang {
	case model.Python:
		return wrapperModulePath(m)
	case model.Java:
		pkg, class, err := gotarget.SplitJavaModule(m.Module)
		if err != nil {
			return ""
		}
		dir := "java"
		if pkg != "" {
			dir += "/" + strings.ReplaceAll(pkg, ".", "/")
		}
		return dir + "/" + class + ".java"
	case model.Ts:
		unit := strings.TrimPrefix(filepath.ToSlash(m.Unit), "/")
		if unit == "" {
			return ""
		}
		// c-shared 的 ffi-napi 门面在 wrapper/node/ 下；WASM 的 JS 门面在
		// wrapper/wasm/ 下。两者都保留原单元路径，调用点不用改。
		if m.Kind == "wasm" {
			return "wasm/" + unit
		}
		return "node/" + unit
	}
	return ""
}

// wrapperModulePath 返回 Python 单元在 wrapper/ 下的模块相对路径。它与
// gotarget 生成 wrapper 时使用的路径一致；这里自己推导，避免和并行的 S2
// 宿主 wrapper 改动互相影响。
func wrapperModulePath(m model.Manifest) string {
	if m.Lang != model.Python || m.Module == "" {
		return ""
	}
	base := strings.ReplaceAll(m.Module, ".", "/")
	if strings.HasSuffix(filepath.ToSlash(m.Unit), "/__init__.py") || filepath.Base(m.Unit) == "__init__.py" {
		return base + "/__init__.py"
	}
	return base + ".py"
}

// bridgeableNames 返回会切到 Go 的函数名和留在原实现的函数说明。
func bridgeableNames(m model.Manifest) (names, skipped []string) {
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); ok {
			names = append(names, fn.Name)
			continue
		}
		reason := fn.Kept
		if reason == "" {
			_, reason = fn.Bridgeable()
		}
		if reason == "" {
			reason = "kept in the original"
		}
		skipped = append(skipped, fn.Name+": "+reason)
	}
	return names, skipped
}

func pyQuote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return fmt.Sprintf("%q", s)
	}
	return string(b)
}

func pyNameList(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = pyQuote(name)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// blockSource 生成 enable 块。relWrapper 是源文件目录到 wrapper 文件的相对路径；
// at 是源文件目录到端口目录的相对路径，只出现在提示注释里。
func blockSource(pkg, ident, switchName, relWrapper, at string, names []string) string {
	start, end := marker(pkg, at)
	function := "_golang_anything_" + ident
	alias := function + "_wrapper"
	template := `@@START@@
def @@FUNCTION@@():
    import importlib.util
    import os
    if os.environ.get("GOLANG_ANYTHING_MODE") == "old" or os.environ.get(@@SWITCH@@) == "original":
        return
    path = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), @@WRAPPER@@))
    try:
        spec = importlib.util.spec_from_file_location(@@ALIAS@@, path)
        if spec is None or spec.loader is None:
            raise ImportError(path)
        native = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(native)
    except Exception:
        if os.environ.get("GOLANG_ANYTHING_MODE") == "new":
            raise
        return
    globals().update({name: getattr(native, name) for name in @@NAMES@@})


@@FUNCTION@@()
del @@FUNCTION@@
@@END@@
`
	replacer := strings.NewReplacer(
		"@@START@@", start,
		"@@END@@", end,
		"@@FUNCTION@@", function,
		"@@SWITCH@@", pyQuote(switchName),
		"@@WRAPPER@@", pyQuote(filepath.ToSlash(relWrapper)),
		"@@ALIAS@@", pyQuote(alias),
		"@@NAMES@@", pyNameList(names),
	)
	return replacer.Replace(template)
}

// EnableOptions 与 rust-anything 的 enable 参数对齐：
//   - Only 只切换列出的函数；
//   - Partial 只切换录制用例全部匹配的函数；
//   - Force 跳过录制检查。
type EnableOptions struct {
	Only    []string
	Partial bool
	Force   bool
}

// Enable 在单元源文件中写入一个标记块，把可桥接函数切到 Go 回桥。
// 原调用点不修改；GOLANG_ANYTHING_MODE=old 或单元 kill switch 为 original 时
// 保留原实现。重复运行会替换块而不是叠加。
func Enable(portDir string) (Result, error) {
	return EnableWith(portDir, EnableOptions{})
}

// EnableWith 是 Enable 的完整版本，对齐 rust-anything 的 --only/--partial/--force。
func EnableWith(portDir string, opts EnableOptions) (Result, error) {
	if opts.Partial && (len(opts.Only) > 0 || opts.Force) {
		return Result{}, fmt.Errorf("--partial 不能与 --only 或 --force 同时使用")
	}
	m, abs, err := load(portDir)
	if err != nil {
		return Result{}, err
	}
	wrapper := filepath.Join(abs, gotarget.WrapperDir, filepath.FromSlash(hostWrapperPath(m)))
	if _, err := os.Stat(wrapper); err != nil {
		return Result{}, fmt.Errorf("缺少宿主 wrapper %s；先运行 bridge --kind %s：%w", wrapper, bridgeKind(m), err)
	}
	lib := filepath.Join(abs, gotarget.SharedLibName(m))
	if m.Kind == "wasm" {
		// WASM 端口没有共享库；宿主 wrapper 通过 GOLANG_ANYTHING_WASM 或
		// 向上查找定位 .wasm，构建同时产出 wasm_exec.cjs。
		lib = filepath.Join(abs, gotarget.WasmName(m))
		if _, err := os.Stat(lib); err != nil {
			return Result{}, fmt.Errorf("缺少 WASM 模块 %s；先运行 build %s --kind wasm：%w", lib, abs, err)
		}
		exec := filepath.Join(abs, gotarget.WasmExecFile)
		if _, err := os.Stat(exec); err != nil {
			return Result{}, fmt.Errorf("缺少 %s；先运行 build %s --kind wasm：%w", exec, abs, err)
		}
	} else if _, err := os.Stat(lib); err != nil {
		return Result{}, fmt.Errorf("缺少共享库 %s；先运行 build %s --kind c-shared：%w", lib, abs, err)
	}

	names, baseSkipped := bridgeableNames(m)
	if len(names) == 0 {
		return Result{}, fmt.Errorf("%s 中没有可切换到 Go 的函数（%s）", m.Unit, strings.Join(baseSkipped, "; "))
	}

	var selected, skipped []string
	switch {
	case opts.Partial || (len(opts.Only) > 0 && !opts.Force):
		diff, counts, err := diffWithCounts(abs)
		if err != nil {
			return Result{}, fmt.Errorf("回放失败：%w", err)
		}
		selected, skipped, err = selectMatching(m, names, diff, counts, opts.Only)
		if err != nil {
			return Result{}, err
		}
	case len(opts.Only) > 0:
		// --force --only：跳过录制检查，只校验名字。
		var unknown []string
		for _, name := range opts.Only {
			if !contains(names, name) {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) > 0 {
			return Result{}, fmt.Errorf("unknown export(s) in %s: %s (exports: %s)",
				m.LibName(), strings.Join(unknown, ", "), strings.Join(names, ", "))
		}
		selected = unique(opts.Only)
	default:
		if !opts.Force {
			diff, err := gotarget.Diff(abs, 0, false)
			if err != nil {
				return Result{}, fmt.Errorf("回放失败：%w", err)
			}
			if diff.Failed > 0 || len(diff.Missing) > 0 {
				return Result{}, fmt.Errorf(
					"%d/%d recorded cases match; switch it on once they all do (golang-anything diff shows them), or pass --partial / --only / --force",
					diff.Passed, diff.Cases)
			}
		}
	}

	switch m.Lang {
	case model.Python:
		return enablePython(m, abs, wrapper, lib, selected, skipped)
	case model.Java:
		return enableJava(m, abs, wrapper, lib, selected, skipped)
	case model.Ts:
		return enableNode(m, abs, wrapper, lib, selected, skipped)
	}
	return Result{}, fmt.Errorf("enable 不支持 %s", m.Lang)
}

// diffWithCounts 回放录制用例，并给出每个函数的总用例数与失败数。
func diffWithCounts(abs string) (gotarget.DiffResult, map[string][2]int, error) {
	d, err := gotarget.Diff(abs, 0, false)
	if err != nil {
		return d, nil, err
	}
	// counts[fn] = {失败数, 总数}。
	counts := map[string][2]int{}
	if b, err := os.ReadFile(filepath.Join(abs, "cases.jsonl")); err == nil {
		if recs, err := cases.ReadRecorded(bytes.NewReader(b)); err == nil {
			for _, c := range recs {
				v := counts[c.Fn]
				v[1]++
				counts[c.Fn] = v
			}
		}
	}
	for _, mm := range d.Mismatches {
		v := counts[mm.Fn]
		v[0]++
		counts[mm.Fn] = v
	}
	return d, counts, nil
}

// selectMatching 与 rust-anything 的 select_matching 同义：
// --only 校验列出的函数；否则（--partial）选出录制用例全部匹配的函数。
func selectMatching(m model.Manifest, all []string, d gotarget.DiffResult, counts map[string][2]int, only []string) (selected, skipped []string, err error) {
	status := func(name string) (bool, string) {
		if contains(d.Missing, name) {
			return false, name + ": missing from the Go module, kept in the original"
		}
		v := counts[name]
		total, failed := v[1], v[0]
		if total == 0 {
			return false, name + ": no recorded cases, kept in the original"
		}
		if failed > 0 {
			return false, fmt.Sprintf("%s: %d/%d match, kept in the original", name, total-failed, total)
		}
		return true, ""
	}
	if len(only) > 0 {
		var unknown, failures []string
		for _, name := range only {
			if !contains(all, name) {
				unknown = append(unknown, name)
				continue
			}
			if contains(selected, name) {
				continue
			}
			if ok, reason := status(name); ok {
				selected = append(selected, name)
			} else {
				failures = append(failures, reason)
			}
		}
		if len(unknown) > 0 {
			return nil, nil, fmt.Errorf("unknown export(s) in %s: %s (exports: %s)",
				m.LibName(), strings.Join(unknown, ", "), strings.Join(all, ", "))
		}
		if len(failures) > 0 {
			return nil, nil, fmt.Errorf(
				"requested function(s) do not match all recorded cases (%s); pass --force to switch them on anyway",
				strings.Join(failures, "; "))
		}
		for _, name := range all {
			if !contains(selected, name) {
				skipped = append(skipped, name+": not selected (--only), kept in the original")
			}
		}
		return selected, skipped, nil
	}
	for _, name := range all {
		if ok, reason := status(name); ok {
			selected = append(selected, name)
		} else {
			skipped = append(skipped, reason)
		}
	}
	if len(selected) == 0 {
		return nil, nil, fmt.Errorf("no functions in %s have all recorded cases matching (%s)",
			m.LibName(), strings.Join(skipped, "; "))
	}
	return selected, skipped, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func unique(list []string) []string {
	var out []string
	for _, s := range list {
		if !contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// filterNames 按 selected 过滤（nil 表示全部），保持原顺序。
func filterNames(names, selected []string) []string {
	if selected == nil {
		return names
	}
	var out []string
	for _, n := range names {
		if contains(selected, n) {
			out = append(out, n)
		}
	}
	return out
}

// Disable 删除 enable 写入的内容。若 enable 留下的状态文件记录了 enable 前的
// SHA-256，恢复后的哈希必须一致，否则报错，证明不是字节级恢复。
func Disable(portDir string) (Result, error) {
	m, abs, err := load(portDir)
	if err != nil {
		return Result{}, err
	}
	switch m.Lang {
	case model.Python:
		return disablePython(m, abs)
	case model.Java:
		return disableJava(m, abs)
	case model.Ts:
		return disableNode(m, abs)
	}
	return Result{}, fmt.Errorf("disable 不支持 %s", m.Lang)
}

// IsEnabled 报告源文件中是否还有该单元的 enable 块。
func IsEnabled(portDir string) (bool, error) {
	m, _, err := load(portDir)
	if err != nil {
		return false, err
	}
	text, err := os.ReadFile(sourceFile(m))
	if err != nil {
		return false, err
	}
	switch m.Lang {
	case model.Java:
		return hasJavaGuards(string(text), m.LibName()), nil
	default:
		_, _, _, ok := findBlock(string(text), m.LibName())
		return ok, nil
	}
}

func enablePython(m model.Manifest, abs, wrapper, libPath string, selected []string, extraSkipped []string) (Result, error) {
	names, skipped := bridgeableNames(m)
	names = filterNames(names, selected)
	skipped = append(skipped, extraSkipped...)
	if len(names) == 0 {
		return Result{}, fmt.Errorf("%s 中没有可切换到 Go 的函数（%s）", m.Unit, strings.Join(skipped, "; "))
	}
	_ = libPath
	path := sourceFile(m)
	info, err := os.Stat(path)
	if err != nil {
		return Result{}, err
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	text := string(original)
	base, _ := removeBlock(text, m.LibName())
	dir := filepath.Dir(path)
	relWrapper, err := filepath.Rel(dir, wrapper)
	if err != nil {
		return Result{}, fmt.Errorf("无法从 %s 定位 %s：%w", path, wrapper, err)
	}
	relPort, err := filepath.Rel(dir, abs)
	if err != nil {
		return Result{}, fmt.Errorf("无法从 %s 定位 %s：%w", path, abs, err)
	}
	block := blockSource(m.LibName(), ident(m.LibName()), SwitchName(m), relWrapper, relPort, names)
	edited := insertBlock(base, block)
	result := Result{
		Schema:       "golang-anything/switch@1",
		Port:         abs,
		On:           true,
		Lang:         string(m.Lang),
		Package:      m.LibName(),
		Files:        []string{path},
		Functions:    names,
		Skipped:      skipped,
		Switch:       SwitchName(m),
		BeforeSHA256: map[string]string{path: sha256Hex([]byte(base))},
		AfterSHA256:  map[string]string{path: sha256Hex([]byte(edited))},
	}
	if edited != text {
		if err := os.WriteFile(path, []byte(edited), info.Mode().Perm()); err != nil {
			return Result{}, err
		}
	}
	st, _ := readState(abs)
	st.Lang = string(m.Lang)
	st.Package = m.LibName()
	st.Switch = SwitchName(m)
	st.Files = []stateEntry{{Path: path, BeforeSHA256: result.BeforeSHA256[path]}}
	st.Helper = nil
	st.Copied = nil
	if err := writeState(abs, st); err != nil {
		return Result{}, err
	}
	return result, nil
}

func disablePython(m model.Manifest, abs string) (Result, error) {
	path := sourceFile(m)
	info, err := os.Stat(path)
	if err != nil {
		return Result{}, err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	restored, found := removeBlock(string(text), m.LibName())
	result := baseDisableResult(m, abs)
	if !found {
		result.Detail = "单元未启用；源文件未修改"
		return result, nil
	}
	return finishDisable(m, abs, path, info, string(text), restored, result)
}

// baseDisableResult 是 disable 的公共外壳。
func baseDisableResult(m model.Manifest, abs string) Result {
	return Result{
		Schema:       "golang-anything/switch@1",
		Port:         abs,
		On:           false,
		Lang:         string(m.Lang),
		Package:      m.LibName(),
		Switch:       SwitchName(m),
		BeforeSHA256: map[string]string{},
		AfterSHA256:  map[string]string{},
	}
}

// finishDisable 写回恢复后的源文件并核对 enable 前记录的 SHA-256。
func finishDisable(m model.Manifest, abs, path string, info os.FileInfo, before, restored string, result Result) (Result, error) {
	if restored != before {
		if err := os.WriteFile(path, []byte(restored), info.Mode().Perm()); err != nil {
			return Result{}, err
		}
	}
	result.Files = []string{path}
	result.Restored = true
	result.AfterSHA256[path] = sha256Hex([]byte(restored))
	if st, ok := readState(abs); ok {
		for _, f := range st.Files {
			if f.Path != path {
				continue
			}
			result.BeforeSHA256[path] = f.BeforeSHA256
			result.Verified = result.AfterSHA256[path] == f.BeforeSHA256
			if !result.Verified {
				return Result{}, fmt.Errorf("disable 没有恢复 %s 的原始字节：恢复后 SHA-256 %s，enable 前 %s",
					path, result.AfterSHA256[path], f.BeforeSHA256)
			}
		}
		cleanState(abs, st, &result)
	}
	return result, nil
}

// cleanState 删除 enable 生成的辅助文件和复制的共享库，最后删除状态文件。
func cleanState(abs string, st enableState, result *Result) {
	for _, path := range st.Helper {
		if err := os.Remove(path); err == nil {
			result.Generated = append(result.Generated, path)
		}
	}
	for _, path := range st.Copied {
		_ = os.Remove(path)
	}
	result.Generated = sortedUnique(result.Generated)
	_ = os.Remove(filepath.Join(abs, stateDir, stateFile))
}

func sortedUnique(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	sort.Strings(paths)
	out := paths[:1]
	for _, p := range paths[1:] {
		if p != out[len(out)-1] {
			out = append(out, p)
		}
	}
	return out
}

// ident 把包名变成 Python 标识符片段。
func ident(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
			b.WriteRune(r)
		case r >= '0' && r <= '9' && i > 0:
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "unit"
	}
	return b.String()
}
