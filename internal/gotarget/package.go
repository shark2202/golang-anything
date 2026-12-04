package gotarget

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/drivers"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// PackageOptions 是 `package` 的可选宿主工具。空字符串时按环境变量和 PATH 查找。
type PackageOptions struct {
	Python      string
	Java        string
	Javac       string
	Node        string
	JNA         string
	NodeModules string
	DryRun      bool
}

// PackageResult 是 `package --json` 的形状。
type PackageResult struct {
	Schema   string   `json:"schema"`
	Port     string   `json:"port"`
	Target   string   `json:"target"`
	Kind     string   `json:"kind"`
	Lang     string   `json:"lang"`
	Host     string   `json:"host"`
	Lib      string   `json:"lib"`
	Header   string   `json:"header,omitempty"`
	Exec     string   `json:"exec,omitempty"`
	Wrapper  []string `json:"wrapper"`
	Files    []string `json:"files"`
	ABI      string   `json:"abi"`
	Replay   string   `json:"replay"`
	Cases    int      `json:"cases"`
	Verified bool     `json:"verified"`
	DryRun   bool     `json:"dryRun,omitempty"`
}

// Package 把 c-shared 端口安装到显式的宿主项目：共享库放到项目根目录，
// 宿主 wrapper 放回原单元路径，调用点不用改。安装前后分别验证 ABI 加载
// 和录制用例回放；缺库、坏 ABI 或回放不一致都返回错误。
func Package(portDir, targetDir string, opts PackageOptions) (PackageResult, error) {
	var res PackageResult
	port, err := filepath.Abs(portDir)
	if err != nil {
		return res, err
	}
	if strings.TrimSpace(targetDir) == "" {
		return res, fmt.Errorf("package 需要显式的宿主项目目录（--target）")
	}
	target, err := filepath.Abs(targetDir)
	if err != nil {
		return res, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return res, fmt.Errorf("宿主项目 %s：%w", target, err)
	}
	if !info.IsDir() {
		return res, fmt.Errorf("宿主项目 %s 不是目录", target)
	}
	m, err := ReadManifest(port)
	if err != nil {
		return res, err
	}
	if m.Kind != "c-shared" && m.Kind != "wasm" {
		return res, fmt.Errorf("%s 不是 --kind c-shared 或 --kind wasm 端口；先运行 bridge（当前 kind=%q）", port, m.Kind)
	}
	switch m.Lang {
	case model.Python, model.Java, model.Ts:
	default:
		return res, fmt.Errorf("package 只支持 Python、Java 和 Node/TS 宿主；%s 是 %s", m.Unit, m.Lang)
	}
	if m.Kind == "wasm" && m.Lang != model.Ts {
		return res, fmt.Errorf("--kind wasm 只支持 Node/TS 宿主；%s 是 %s", m.Unit, m.Lang)
	}

	libSrc := filepath.Join(port, SharedLibName(m))
	headerSrc := strings.TrimSuffix(libSrc, filepath.Ext(libSrc)) + ".h"
	execSrc := ""
	if m.Kind == "wasm" {
		libSrc = filepath.Join(port, WasmName(m))
		headerSrc = ""
		execSrc = filepath.Join(port, WasmExecFile)
	}
	if _, err := os.Stat(libSrc); err != nil {
		if m.Kind == "wasm" {
			return res, fmt.Errorf("缺少 WASM 模块 %s；先运行 golang-anything build %s --kind wasm：%w", libSrc, port, err)
		}
		return res, fmt.Errorf("缺少共享库 %s；先运行 golang-anything build %s --kind c-shared：%w", libSrc, port, err)
	}
	if execSrc != "" {
		if _, err := os.Stat(execSrc); err != nil {
			return res, fmt.Errorf("缺少 %s；先运行 golang-anything build %s --kind wasm：%w", execSrc, port, err)
		}
	}
	wrapperSrc, err := wrapperSourcePath(port, m)
	if err != nil {
		return res, err
	}
	extras, err := wrapperExtras(port, m)
	if err != nil {
		return res, err
	}
	casesPath := filepath.Join(port, "cases.jsonl")
	var expected []byte
	if b, err := os.ReadFile(casesPath); err == nil {
		expected = b
	} else if !opts.DryRun {
		return res, fmt.Errorf("缺少录制用例 %s；先运行 golang-anything record %s：%w", casesPath, port, err)
	}

	res = PackageResult{
		Schema:  "golang-anything/package@1",
		Port:    port,
		Target:  target,
		Kind:    m.Kind,
		Lang:    string(m.Lang),
		Host:    string(m.Lang),
		Lib:     filepath.Join(target, filepath.Base(libSrc)),
		Wrapper: []string{filepath.ToSlash(m.Unit)},
		Cases:   countLines(expected),
		DryRun:  opts.DryRun,
	}
	if headerSrc != "" {
		res.Header = filepath.Join(target, filepath.Base(headerSrc))
	}
	if execSrc != "" {
		res.Exec = filepath.Join(target, filepath.Base(execSrc))
	}
	if opts.DryRun {
		res.Files = []string{filepath.Base(libSrc)}
		if headerSrc != "" {
			if _, err := os.Stat(headerSrc); err == nil {
				res.Files = append(res.Files, filepath.Base(headerSrc))
			}
		}
		if execSrc != "" {
			res.Files = append(res.Files, filepath.Base(execSrc))
		}
		res.Files = append(res.Files, filepath.ToSlash(m.Unit))
		for _, rel := range sortedKeys(extras) {
			if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(rel))); err == nil {
				continue
			}
			res.Files = append(res.Files, filepath.ToSlash(rel))
		}
		return res, nil
	}

	// ABI 在改动宿主项目之前验证，缺库/坏库不会留下半安装状态。
	abiDetail, err := verifyHostABI(m, libSrc, execSrc, opts)
	if err != nil {
		return res, fmt.Errorf("ABI 检查失败：%w", err)
	}
	res.ABI = abiDetail

	installed := []string{}
	copyTo := func(src, rel string) error {
		dst := filepath.Join(target, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := copyFile(src, dst); err != nil {
			return err
		}
		installed = append(installed, filepath.ToSlash(rel))
		return nil
	}
	if err := copyTo(libSrc, filepath.Base(libSrc)); err != nil {
		return res, err
	}
	if headerSrc != "" {
		if _, err := os.Stat(headerSrc); err == nil {
			if err := copyTo(headerSrc, filepath.Base(headerSrc)); err != nil {
				return res, err
			}
		}
	}
	if execSrc != "" {
		if err := copyTo(execSrc, filepath.Base(execSrc)); err != nil {
			return res, err
		}
	}
	if err := copyTo(wrapperSrc, m.Unit); err != nil {
		return res, err
	}
	for _, rel := range sortedKeys(extras) {
		// 已有包初始化文件保持原样；只在宿主缺少它时补上。
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(rel))); err == nil {
			continue
		}
		if err := copyTo(extras[rel], rel); err != nil {
			return res, err
		}
	}
	sort.Strings(installed)
	res.Files = installed

	actual, err := replayInstalled(m, target, res.Lib, casesPath, opts)
	if err != nil {
		return res, fmt.Errorf("安装后回放失败：%w", err)
	}
	if err := compareRecorded(expected, actual); err != nil {
		return res, fmt.Errorf("安装后回放与 cases.jsonl 不一致：%w", err)
	}
	res.Replay = fmt.Sprintf("%d 条用例与录制一致", res.Cases)
	res.Verified = true
	return res, nil
}

// compareRecorded 按 record 的语义比较两份 JSONL，而不是要求键顺序和
// 空白相同；cases.jsonl 是规范化后的紧凑 JSON，宿主驱动写出的行带有自己的
// 键顺序。
func compareRecorded(expected, actual []byte) error {
	want, err := cases.ReadRecorded(bytes.NewReader(expected))
	if err != nil {
		return err
	}
	got, err := cases.ReadRecorded(bytes.NewReader(actual))
	if err != nil {
		return err
	}
	if len(want) != len(got) {
		return fmt.Errorf("用例数不同：want %d, got %d", len(want), len(got))
	}
	for i := range want {
		w, g := want[i], got[i]
		if w.Fn != g.Fn {
			return fmt.Errorf("第 %d 条：want fn %q, got %q", i+1, w.Fn, g.Fn)
		}
		if ok, why := equalValues(w.Args, g.Args); !ok {
			return fmt.Errorf("第 %d 条 %s 参数：%s", i+1, w.Fn, why)
		}
		if ok, why := equalValues(w.Kwargs, g.Kwargs); !ok {
			return fmt.Errorf("第 %d 条 %s 关键字参数：%s", i+1, w.Fn, why)
		}
		switch {
		case w.Err != nil:
			if g.Err == nil {
				return fmt.Errorf("第 %d 条 %s：want 错误 %q，got 结果 %s", i+1, w.Fn, *w.Err, string(g.OK))
			}
			if *w.Err != *g.Err {
				return fmt.Errorf("第 %d 条 %s：want 错误 %q，got %q", i+1, w.Fn, *w.Err, *g.Err)
			}
		case w.HasOK():
			if !g.HasOK() {
				msg := "<nil>"
				if g.Err != nil {
					msg = *g.Err
				}
				return fmt.Errorf("第 %d 条 %s：want 结果，got 错误 %s", i+1, w.Fn, msg)
			}
			if ok, why := cases.Equal(w.Result(), g.Result(), 0); !ok {
				return fmt.Errorf("第 %d 条 %s：%s", i+1, w.Fn, why)
			}
		}
	}
	return nil
}

// equalValues 比较参数数组或对象；nil 与空值按相同处理。
func equalValues(want, got any) (bool, string) {
	if want == nil && got == nil {
		return true, ""
	}
	return cases.Equal(cases.Normalize(want), cases.Normalize(got), 0)
}

// wrapperSourcePath 返回端口内要安装的宿主 wrapper 文件。
func wrapperSourcePath(port string, m model.Manifest) (string, error) {
	var rel string
	switch m.Lang {
	case model.Python:
		rel = filepath.ToSlash(filepath.Join(WrapperDir, wrapperModulePath(m)))
	case model.Java:
		pkg, class, err := splitJavaModule(m.Module)
		if err != nil {
			return "", err
		}
		dir := filepath.ToSlash(filepath.Join(WrapperDir, "java"))
		if pkg != "" {
			dir = filepath.ToSlash(filepath.Join(dir, strings.ReplaceAll(pkg, ".", "/")))
		}
		rel = filepath.ToSlash(filepath.Join(dir, class+".java"))
	case model.Csharp:
		rel = filepath.ToSlash(filepath.Join(WrapperDir, "csharp", "GolangAnything.cs"))
	case model.Ts:
		dir := "node"
		if m.Kind == "wasm" {
			dir = "wasm"
		}
		rel = filepath.ToSlash(filepath.Join(WrapperDir, dir, strings.TrimPrefix(filepath.ToSlash(m.Unit), "/")))
	default:
		return "", fmt.Errorf("package 不支持 %s 宿主", m.Lang)
	}
	path := filepath.Join(port, filepath.FromSlash(rel))
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("缺少宿主 wrapper %s；重新运行 bridge --kind c-shared：%w", path, err)
	}
	return path, nil
}

// wrapperExtras 是 wrapper 目录下需要一起安装的辅助文件：Python 的父包
// __init__.py。目标已有同名文件时不覆盖。
func wrapperExtras(port string, m model.Manifest) (map[string]string, error) {
	out := map[string]string{}
	if m.Lang == model.Java {
		pkg, class, err := splitJavaModule(m.Module)
		if err != nil {
			return out, nil
		}
		for _, declared := range m.Classes {
			if declared.Kind != "enum" || declared.Name == class {
				continue
			}
			if ok, _ := declared.Bridgeable(); !ok {
				continue
			}
			rel := filepath.ToSlash(filepath.Join(WrapperDir, "java"))
			if pkg != "" {
				rel = filepath.ToSlash(filepath.Join(rel, strings.ReplaceAll(pkg, ".", "/")))
			}
			rel = filepath.ToSlash(filepath.Join(rel, declared.Name+".java"))
			src := filepath.Join(port, filepath.FromSlash(rel))
			if _, err := os.Stat(src); err == nil {
				out[filepath.ToSlash(filepath.Join(strings.ReplaceAll(pkg, ".", "/"), declared.Name+".java"))] = src
			}
		}
		return out, nil
	}
	if m.Lang != model.Python {
		return out, nil
	}
	rel := wrapperModulePath(m)
	for _, prefix := range parentPackages(rel) {
		src := filepath.Join(port, WrapperDir, filepath.FromSlash(prefix), "__init__.py")
		if _, err := os.Stat(src); err == nil {
			out[filepath.ToSlash(filepath.Join(prefix, "__init__.py"))] = src
		}
	}
	return out, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

func countLines(b []byte) int {
	n := 0
	for _, line := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(line)) > 0 {
			n++
		}
	}
	return n
}

// verifyHostABI 用宿主自己的加载器加载共享库/WASM，并检查未知函数、非法
// JSON 和参数不足的错误映射以及 GoFree。
func verifyHostABI(m model.Manifest, lib, execPath string, opts PackageOptions) (string, error) {
	fn, required := firstABIFunction(m)
	if fn == "" {
		return "", fmt.Errorf("manifest 中没有可调用的导出函数")
	}
	if m.Kind == "wasm" {
		return verifyWasmABI(lib, execPath, fn, required, opts)
	}
	switch m.Lang {
	case model.Python:
		return verifyPythonABI(lib, fn, required, opts)
	case model.Java:
		return verifyJavaABI(lib, fn, required, opts)
	case model.Ts:
		return verifyNodeABI(lib, fn, required, opts)
	}
	return "", fmt.Errorf("package 不支持 %s 宿主", m.Lang)
}

func packagePythonBin(opts PackageOptions) string {
	if opts.Python != "" {
		return opts.Python
	}
	if path, ok := proc.FindPython(); ok {
		return path
	}
	return "python"
}

func verifyPythonABI(lib, fn string, required int, opts PackageOptions) (string, error) {
	dir, err := os.MkdirTemp("", "golang-anything-package-abi-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "probe.py")
	if err := os.WriteFile(script, []byte(abiProbe), 0o644); err != nil {
		return "", err
	}
	cmd := exec.Command(packagePythonBin(opts), script, lib, fn, strconv.Itoa(required))
	output, err := proc.Run(cmd, 2*time.Minute)
	if err != nil {
		return "", fmt.Errorf("ctypes 加载失败：%v\n%s", err, strings.TrimSpace(output))
	}
	if !strings.Contains(output, "abi ok") {
		return "", fmt.Errorf("ctypes 探针没有报告 abi ok：%s", strings.TrimSpace(output))
	}
	return "ctypes：库加载、错误映射和释放通过", nil
}

func javaBin(opts PackageOptions) (java, javac string, err error) {
	java, javac = opts.Java, opts.Javac
	if java == "" {
		java = os.Getenv("GOLANG_ANYTHING_JAVA")
	}
	if javac == "" {
		javac = os.Getenv("GOLANG_ANYTHING_JAVAC")
	}
	if java != "" && javac != "" {
		return java, javac, nil
	}
	foundJava, foundJavac, ok := proc.FindJava()
	if !ok {
		return "", "", fmt.Errorf("找不到可运行的 JDK（设置 GOLANG_ANYTHING_JAVA/GOLANG_ANYTHING_JAVAC 或 PATH）")
	}
	if java == "" {
		java = foundJava
	}
	if javac == "" {
		javac = foundJavac
	}
	return java, javac, nil
}

func javaClasspath(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + string(os.PathListSeparator) + b
}

func verifyJavaABI(lib, fn string, required int, opts PackageOptions) (string, error) {
	java, javac, err := javaBin(opts)
	if err != nil {
		return "", err
	}
	jna, err := findJNA(opts.JNA)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "golang-anything-package-abi-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "GolangAnythingAbiProbe.java")
	if err := os.WriteFile(src, []byte(javaProbeSource), 0o644); err != nil {
		return "", err
	}
	classes := filepath.Join(dir, "classes")
	if err := os.MkdirAll(classes, 0o755); err != nil {
		return "", err
	}
	cmd := exec.Command(javac, "-encoding", "UTF-8", "-cp", jna, "-d", classes, src)
	output, err := proc.Run(cmd, 2*time.Minute)
	if err != nil {
		return "", fmt.Errorf("编译 JNA 探针失败：%v\n%s", err, strings.TrimSpace(output))
	}
	cmd = exec.Command(java, "-XX:-UsePerfData", "-cp", javaClasspath(classes, jna),
		"GolangAnythingAbiProbe", lib, fn, strconv.Itoa(required))
	cmd.Env = append(os.Environ(), "GOLANG_ANYTHING_LIB="+lib)
	output, err = proc.Run(cmd, 2*time.Minute)
	if err != nil {
		return "", fmt.Errorf("JNA 加载失败：%v\n%s", err, strings.TrimSpace(output))
	}
	if !strings.Contains(output, "abi ok") {
		return "", fmt.Errorf("JNA 探针没有报告 abi ok：%s", strings.TrimSpace(output))
	}
	return "JNA：库加载、错误映射和释放通过", nil
}

func findJNA(override string) (string, error) {
	if override == "" {
		override = os.Getenv("GOLANG_ANYTHING_JNA")
	}
	if override != "" {
		if _, err := os.Stat(override); err != nil {
			return "", fmt.Errorf("GOLANG_ANYTHING_JNA=%s：%w", override, err)
		}
		return override, nil
	}
	var candidates []string
	home, _ := os.UserHomeDir()
	if home != "" {
		matches, _ := filepath.Glob(filepath.Join(home, ".m2", "repository", "net", "java", "dev", "jna", "jna", "*", "jna-*.jar"))
		candidates = append(candidates, matches...)
		// Gradle installs the same artifact under its content-addressed cache;
		// this is the usual source on Windows and on CI images without a
		// system Java directory.
		matches, _ = filepath.Glob(filepath.Join(home, ".gradle", "caches", "modules-2", "files-2.1", "net.java.dev.jna", "jna", "*", "*", "jna-*.jar"))
		candidates = append(candidates, matches...)
	}
	for _, dir := range []string{"/usr/share/java", "/opt/homebrew/share/java", "/usr/local/share/java"} {
		matches, _ := filepath.Glob(filepath.Join(dir, "jna-*.jar"))
		candidates = append(candidates, matches...)
	}
	var usable []string
	for _, path := range candidates {
		if strings.HasSuffix(path, "-sources.jar") {
			continue
		}
		usable = append(usable, path)
	}
	if len(usable) == 0 {
		return "", fmt.Errorf("找不到 JNA jar；设置 GOLANG_ANYTHING_JNA")
	}
	sort.Slice(usable, func(i, j int) bool { return versionParts(usable[i]) > versionParts(usable[j]) })
	return usable[0], nil
}

// versionParts 把一个文件路径里的数字段拼成可比较的版本号。
func versionParts(path string) string {
	base := filepath.Base(path)
	var parts []int
	cur := ""
	for _, r := range base {
		if r >= '0' && r <= '9' {
			cur += string(r)
			continue
		}
		if cur != "" {
			n, _ := strconv.Atoi(cur)
			parts = append(parts, n)
			cur = ""
		}
	}
	if cur != "" {
		n, _ := strconv.Atoi(cur)
		parts = append(parts, n)
	}
	var b strings.Builder
	for _, n := range parts {
		fmt.Fprintf(&b, "%09d.", n)
	}
	return b.String()
}

func packageNodeBin(opts PackageOptions) (string, error) {
	if opts.Node != "" {
		return opts.Node, nil
	}
	if env := os.Getenv("GOLANG_ANYTHING_NODE"); env != "" {
		return env, nil
	}
	path, err := exec.LookPath("node")
	if err != nil {
		return "", fmt.Errorf("找不到 node（设置 GOLANG_ANYTHING_NODE 或 PATH）")
	}
	return path, nil
}

func findNodeModules(override string) (string, error) {
	candidates := []string{override, os.Getenv("GOLANG_ANYTHING_FFI_NODE_MODULES")}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(cwd, ".golang-anything", "ffi", "node_modules"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".golang-anything", "ffi", "node_modules"))
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if ffiPresent(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("找不到 ffi-napi/ref-napi（设置 GOLANG_ANYTHING_FFI_NODE_MODULES，或把它们装进 node_modules）")
}

func ffiPresent(modules string) bool {
	has := func(parts ...string) bool {
		_, err := os.Stat(filepath.Join(append([]string{modules}, parts...)...))
		return err == nil
	}
	ffi := has("ffi-napi", "package.json") || has("@2060.io", "ffi-napi", "package.json")
	ref := has("ref-napi", "package.json") || has("@2060.io", "ref-napi", "package.json")
	return ffi && ref
}

func verifyNodeABI(lib, fn string, required int, opts PackageOptions) (string, error) {
	node, err := packageNodeBin(opts)
	if err != nil {
		return "", err
	}
	modules, err := findNodeModules(opts.NodeModules)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "golang-anything-package-abi-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "abi_probe.mjs")
	if err := os.WriteFile(script, []byte(nodeProbeSource), 0o644); err != nil {
		return "", err
	}
	cmd := exec.Command(node, "--no-warnings", script, lib, fn, strconv.Itoa(required))
	cmd.Env = append(os.Environ(), "NODE_PATH="+modules, "NODE_NO_WARNINGS=1")
	output, err := proc.Run(cmd, 2*time.Minute)
	if err != nil {
		return "", fmt.Errorf("ffi-napi 加载失败：%v\n%s", err, strings.TrimSpace(output))
	}
	if !strings.Contains(output, "abi ok") {
		return "", fmt.Errorf("ffi-napi 探针没有报告 abi ok：%s", strings.TrimSpace(output))
	}
	return "ffi-napi：库加载、错误映射和释放通过", nil
}

func verifyWasmABI(lib, execPath, fn string, required int, opts PackageOptions) (string, error) {
	// 先用 wazero 做不依赖 Node 的结构/ABI 验证，坏模块得到明确错误；运行时
	// 行为仍由宿主 Node 加载 wasm_exec.cjs 后验收。
	abi, err := VerifyWasmABI(lib)
	if err != nil {
		return "", fmt.Errorf("WASM 结构验证失败：%w", err)
	}
	node, err := packageNodeBin(opts)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "golang-anything-package-wasm-abi-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "abi_probe.mjs")
	if err := os.WriteFile(script, []byte(wasmProbeSource), 0o644); err != nil {
		return "", err
	}
	cmd := exec.Command(node, script, lib, fn, strconv.Itoa(required))
	cmd.Env = append(os.Environ(), "NODE_NO_WARNINGS=1", "GOLANG_ANYTHING_WASM_EXEC="+execPath)
	output, err := proc.Run(cmd, 2*time.Minute)
	if err != nil {
		return "", fmt.Errorf("WASM 加载失败：%v\n%s", err, strings.TrimSpace(output))
	}
	if !strings.Contains(output, "abi ok") {
		return "", fmt.Errorf("WASM 探针没有报告 abi ok：%s", strings.TrimSpace(output))
	}
	return "wasm：结构验证（wazero，" + WASMABIDetail(abi) + "）与 Node 运行时探针通过", nil
}

// replayInstalled 用安装到宿主项目的 wrapper 回放录制用例，返回完整的
// JSONL 字节；调用方与 cases.jsonl 逐字节比较。
func replayInstalled(m model.Manifest, target, lib, casesPath string, opts PackageOptions) ([]byte, error) {
	dir, err := os.MkdirTemp("", "golang-anything-package-replay-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "replayed.jsonl")
	switch m.Lang {
	case model.Python:
		driver := filepath.Join(dir, "record_driver.py")
		if err := os.WriteFile(driver, []byte(drivers.PythonRecord), 0o644); err != nil {
			return nil, err
		}
		cmd := exec.Command(packagePythonBin(opts), driver, target, m.Module, casesPath, out)
		cmd.Env = append(os.Environ(),
			"PYTHONPATH="+target,
			"PYTHONIOENCODING=utf-8",
			"PYTHONUTF8=1",
			"CI=1",
			"GOLANG_ANYTHING_LIB="+lib,
		)
		if output, err := proc.Run(cmd, 10*time.Minute); err != nil {
			return nil, fmt.Errorf("Python 回放驱动失败：%v\n%s", err, strings.TrimSpace(output))
		}
	case model.Java:
		java, javac, err := javaBin(opts)
		if err != nil {
			return nil, err
		}
		jna, err := findJNA(opts.JNA)
		if err != nil {
			return nil, err
		}
		driver := filepath.Join(dir, "RecordDriver.java")
		if err := os.WriteFile(driver, []byte(drivers.JavaRecord), 0o644); err != nil {
			return nil, err
		}
		classes := filepath.Join(dir, "classes")
		if err := os.MkdirAll(classes, 0o755); err != nil {
			return nil, err
		}
		wrapper := filepath.Join(target, filepath.FromSlash(m.Unit))
		cmd := exec.Command(javac, "-encoding", "UTF-8", "-cp", jna, "-d", classes, wrapper, driver)
		if output, err := proc.Run(cmd, 10*time.Minute); err != nil {
			return nil, fmt.Errorf("javac 失败：%v\n%s", err, strings.TrimSpace(output))
		}
		cmd = exec.Command(java, "-Dfile.encoding=UTF-8", "-XX:-UsePerfData",
			"-cp", javaClasspath(classes, jna), "RecordDriver", m.Module, casesPath, out)
		cmd.Env = append(os.Environ(), "GOLANG_ANYTHING_LIB="+lib, "CI=1")
		if output, err := proc.Run(cmd, 10*time.Minute); err != nil {
			return nil, fmt.Errorf("Java 回放驱动失败：%v\n%s", err, strings.TrimSpace(output))
		}
	case model.Ts:
		node, err := packageNodeBin(opts)
		if err != nil {
			return nil, err
		}
		driver := filepath.Join(dir, "record_driver.mjs")
		if err := os.WriteFile(driver, []byte(drivers.TSRecord), 0o644); err != nil {
			return nil, err
		}
		nodeArgs := []string{"--no-warnings"}
		switch strings.ToLower(filepath.Ext(m.Unit)) {
		case ".ts", ".mts":
			nodeArgs = append([]string{"--experimental-strip-types"}, nodeArgs...)
		}
		env := append(os.Environ(), "NODE_NO_WARNINGS=1", "CI=1")
		if m.Kind == "wasm" {
			// WASM 后端不需要 ffi-napi；wrapper 从目标根目录向上找到模块。
			env = append(env, "GOLANG_ANYTHING_WASM="+lib)
		} else {
			modules, err := findNodeModules(opts.NodeModules)
			if err != nil {
				return nil, err
			}
			env = append(env, "NODE_PATH="+modules, "GOLANG_ANYTHING_LIB="+lib)
		}
		cmd := exec.Command(node, append(nodeArgs, driver, target, m.Unit, casesPath, out)...)
		cmd.Env = env
		if output, err := proc.Run(cmd, 10*time.Minute); err != nil {
			return nil, fmt.Errorf("Node 回放驱动失败：%v\n%s", err, strings.TrimSpace(output))
		}
	default:
		return nil, fmt.Errorf("package 不支持 %s 宿主", m.Lang)
	}
	return os.ReadFile(out)
}
