package analyze

import (
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang-anything/internal/crates"
	"golang-anything/internal/csparse"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
)

// sourceKind 是一个源文件在移植计划中的用途，对齐 rust-anything 的
// FileKind：测试文件只用于给单元计 direct_tests，UI 文件是 keep。
type sourceKind int

const (
	kindSource sourceKind = iota
	kindTest
	kindUI
)

var testDirNames = map[string]bool{
	"test": true, "tests": true, "__tests__": true, "e2e": true, "spec": true, "specs": true,
}

var uiExts = map[string]bool{".tsx": true, ".jsx": true, ".vue": true, ".svelte": true, ".astro": true}

// classifyFile 按路径和扩展名区分 source / test / ui。规则与
// rust-anything 的发现器一致：测试目录、test_*、*.test.*、*_test、
// *Test.java 等；JS/TS 的 .tsx/.jsx/.vue/.svelte/.astro 是 UI。
func classifyFile(rel string, lang model.Lang) sourceKind {
	rel = filepath.ToSlash(rel)
	origBase := path.Base(rel)
	rel = strings.ToLower(rel)
	base := path.Base(rel)
	dirs := strings.Split(rel, "/")
	if len(dirs) > 0 {
		dirs = dirs[:len(dirs)-1]
	}
	test := false
	for _, dir := range dirs {
		if testDirNames[dir] {
			test = true
			break
		}
	}
	stem := strings.TrimSuffix(base, path.Ext(base))
	if !test {
		switch {
		case strings.HasPrefix(base, "test_"),
			strings.HasSuffix(stem, "_test"),
			strings.HasSuffix(stem, "_spec"),
			strings.Contains(base, ".test."),
			strings.Contains(base, ".spec."),
			strings.HasSuffix(origBase, "Test.java"),
			strings.HasSuffix(origBase, "Tests.java"),
			strings.HasSuffix(origBase, "IT.java"),
			strings.HasSuffix(origBase, "Test.cs"),
			strings.HasSuffix(origBase, "Tests.cs"),
			strings.HasSuffix(origBase, "Tests.swift"):
			test = true
		}
	}
	if test {
		return kindTest
	}
	if lang == model.Ts && uiExts[path.Ext(base)] {
		return kindUI
	}
	return kindSource
}

// importRef 是一次导入。alts 是 `from X import a, b` 里可能构成子模块的
// 候选（X.a、X.b），用于把 `from pkg import mod` 解析到 pkg/mod.py。
type importRef struct {
	spec     string
	alts     []string
	typeOnly bool
}

var (
	pyFromRe   = regexp.MustCompile(`^from\s+([.\w]+)\s+import\s+(.+)$`)
	pyImportRe = regexp.MustCompile(`^import\s+(.+)$`)
	javaImpRe  = regexp.MustCompile(`^import\s+(?:static\s+)?([\w.]+)(\.\*)?\s*;`)
	rubyReqRe  = regexp.MustCompile(`^(?:require_relative|require|load)\s*\(?\s*['"]([^'"]+)['"]`)
)

// importsOf 读取一个文件的导入。没有导入解析器的语言返回 nil。
func importsOf(lang model.Lang, rel string, src []byte) []importRef {
	switch lang {
	case model.Ts:
		facts := langpkg.ScanTS(rel, langpkg.ScriptOf(rel, string(src)))
		out := make([]importRef, 0, len(facts.Imports))
		for _, imp := range facts.Imports {
			out = append(out, importRef{spec: imp.Specifier, typeOnly: imp.TypeOnly})
		}
		return out
	case model.Python:
		return pythonImports(string(src))
	case model.Java:
		return javaImports(string(src))
	case model.Ruby:
		return rubyImports(string(src))
	case model.Csharp:
		var out []importRef
		for _, spec := range csparse.Usings(string(src)) {
			out = append(out, importRef{spec: spec})
		}
		return out
	case model.Swift:
		return swiftImports(string(src))
	}
	return nil
}

// platformsOf 返回 TS/JS 文件直接用到的运行时；其他语言没有运行时平台标记。
func platformsOf(lang model.Lang, rel string, src []byte) []string {
	if lang != model.Ts {
		return nil
	}
	facts := langpkg.ScanTS(rel, langpkg.ScriptOf(rel, string(src)))
	out := make([]string, 0, len(facts.Platforms))
	for _, p := range facts.Platforms {
		out = append(out, string(p))
	}
	return out
}

func pythonImports(source string) []importRef {
	var out []importRef
	for _, raw := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(stripHashComment(raw))
		if line == "" {
			continue
		}
		// `import a; import b` 和缩进在函数内的导入都按语句读。
		for _, stmt := range strings.Split(line, ";") {
			stmt = strings.TrimSpace(stmt)
			if m := pyFromRe.FindStringSubmatch(stmt); len(m) == 3 {
				ref := importRef{spec: m[1]}
				for _, name := range strings.Split(m[2], ",") {
					name = strings.TrimSpace(strings.SplitN(name, " as ", 2)[0])
					if isPyIdent(name) {
						ref.alts = append(ref.alts, m[1]+"."+name)
					}
				}
				out = append(out, ref)
				continue
			}
			if m := pyImportRe.FindStringSubmatch(stmt); len(m) == 2 {
				for _, item := range strings.Split(m[1], ",") {
					spec := strings.TrimSpace(strings.SplitN(strings.TrimSpace(item), " as ", 2)[0])
					if spec != "" {
						out = append(out, importRef{spec: spec})
					}
				}
			}
		}
	}
	return out
}

func isPyIdent(s string) bool {
	if s == "" || s == "*" || s == "(" || s == ")" {
		return false
	}
	for i, r := range s {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

func swiftImports(source string) []importRef {
	var out []importRef
	for _, raw := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		line = strings.TrimPrefix(line, "@testable ")
		if !strings.HasPrefix(line, "import ") {
			continue
		}
		spec := strings.TrimSpace(strings.TrimPrefix(line, "import "))
		if spec != "" {
			out = append(out, importRef{spec: strings.SplitN(spec, ".", 2)[0]})
		}
	}
	return out
}

func javaImports(source string) []importRef {
	var out []importRef
	for _, raw := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n") {
		if m := javaImpRe.FindStringSubmatch(strings.TrimSpace(raw)); len(m) >= 2 {
			out = append(out, importRef{spec: m[1]})
		}
	}
	return out
}

func rubyImports(source string) []importRef {
	var out []importRef
	for _, raw := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "#") {
			continue
		}
		if m := rubyReqRe.FindStringSubmatch(line); len(m) == 2 {
			if strings.Contains(m[1], "#{") {
				continue
			}
			if strings.Contains(line, "require_relative") {
				out = append(out, importRef{spec: "./" + m[1]})
			} else {
				out = append(out, importRef{spec: m[1]})
			}
		}
	}
	return out
}

func stripHashComment(line string) string {
	inSingle, inDouble := false, false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble {
				return line[:i]
			}
		}
	}
	return line
}

// resolution 是导入指向的目标。
type resolution struct {
	unit     int
	internal bool
	external string
	platform bool
	resolved bool
}

// testSource 是用于给单元计 direct_tests 的测试文件。
type testSource struct {
	rel     string
	lang    model.Lang
	imports []importRef
	// hits 是测试直接导入的源单元索引，用于把测试计入被测试的包。
	hits []int
}

// resolver 把源语言的导入解析到单元或外部包。
type resolver struct {
	units   []unitMeta
	byPath  map[string]int
	pyMod   map[string]int
	javaMod map[string]int
	csMod   map[string]int
}

type unitMeta struct {
	rel       string
	lang      model.Lang
	module    string
	platforms []string
	imports   []importRef
}

func newResolver(units []unitMeta) *resolver {
	r := &resolver{
		units:   units,
		byPath:  map[string]int{},
		pyMod:   map[string]int{},
		javaMod: map[string]int{},
		csMod:   map[string]int{},
	}
	for i, u := range units {
		r.byPath[strings.ToLower(u.rel)] = i
		switch u.lang {
		case model.Python:
			r.pyMod[u.module] = i
		case model.Java:
			r.javaMod[u.module] = i
		case model.Csharp:
			if u.module != "" {
				r.csMod[u.module] = i
			}
		}
	}
	return r
}

// resolve 解析 from 文件里的 spec。typeOnly 由调用方决定是否计入依赖。
func (r *resolver) resolve(from string, u unitMeta, ref importRef) resolution {
	switch u.lang {
	case model.Ts:
		return r.resolveTS(from, ref.spec)
	case model.Python:
		return r.resolvePython(from, ref)
	case model.Java:
		return r.resolveJava(ref.spec)
	case model.Ruby:
		return r.resolveRuby(from, ref.spec)
	case model.Csharp:
		return r.resolveCsharp(ref.spec)
	case model.Swift:
		return r.resolveSwift(from, ref.spec)
	}
	return resolution{}
}

func (r *resolver) resolveTS(from, spec string) resolution {
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") || spec == "." || spec == ".." {
		if i, ok := r.tsPath(from, spec); ok {
			return resolution{unit: i, internal: true, resolved: true}
		}
		return resolution{}
	}
	if langpkg.PlatformOf(spec) != "" {
		return resolution{platform: true}
	}
	return resolution{external: langpkg.PackageSpec(spec), resolved: true}
}

func (r *resolver) tsPath(from, spec string) (int, bool) {
	dir := path.Dir(from)
	base := normalizePath(path.Join(dir, spec))
	if base == "" {
		return 0, false
	}
	var candidates []string
	candidates = append(candidates, base)
	for _, pair := range [][2]string{
		{".js", ".ts"}, {".js", ".tsx"}, {".jsx", ".tsx"}, {".mjs", ".mts"}, {".cjs", ".cts"},
	} {
		if strings.HasSuffix(base, pair[0]) {
			candidates = append(candidates, strings.TrimSuffix(base, pair[0])+pair[1])
		}
	}
	for _, ext := range []string{"ts", "tsx", "mts", "cts", "js", "jsx", "mjs", "cjs", "vue", "svelte", "astro"} {
		candidates = append(candidates, base+"."+ext, base+"/index."+ext)
	}
	for _, c := range candidates {
		if i, ok := r.byPath[strings.ToLower(c)]; ok {
			return i, true
		}
	}
	return 0, false
}

func (r *resolver) resolvePython(from string, ref importRef) resolution {
	spec := ref.spec
	if strings.HasPrefix(spec, ".") {
		base := pyBaseModule(from, spec)
		candidates := []string{base}
		for _, alt := range ref.alts {
			candidates = append(candidates, pyBaseModule(from, alt))
		}
		for _, c := range candidates {
			if c == "" {
				continue
			}
			if i, ok := r.pyFile(c); ok {
				return resolution{unit: i, internal: true, resolved: true}
			}
		}
		return resolution{}
	}
	candidates := []string{spec}
	candidates = append(candidates, ref.alts...)
	for _, c := range candidates {
		if i, ok := r.pyMod[c]; ok {
			return resolution{unit: i, internal: true, resolved: true}
		}
		if i, ok := r.pyFile(c); ok {
			return resolution{unit: i, internal: true, resolved: true}
		}
	}
	top := strings.SplitN(spec, ".", 2)[0]
	if pythonStdlib[top] {
		return resolution{platform: true}
	}
	return resolution{external: normalizedPythonName(top), resolved: true}
}

// pyFile 把一个点分模块或相对模块路径换算成文件，尝试普通文件和包。
func (r *resolver) pyFile(module string) (int, bool) {
	p := strings.ReplaceAll(module, ".", "/")
	for _, base := range []string{p, "src/" + p} {
		for _, candidate := range []string{base + ".py", base + "/__init__.py"} {
			if i, ok := r.byPath[strings.ToLower(candidate)]; ok {
				return i, true
			}
		}
	}
	return 0, false
}

// pyBaseModule 把 from 文件的目录与带前导点的相对模块合成点分模块。
func pyBaseModule(from, spec string) string {
	dots := 0
	for dots < len(spec) && spec[dots] == '.' {
		dots++
	}
	dir := path.Dir(from)
	// 一个点留在当前包；每多一个点上升一层。
	for i := 1; i < dots; i++ {
		if dir == "." || dir == "" {
			return ""
		}
		dir = path.Dir(dir)
	}
	parts := []string{}
	if dir != "." && dir != "" {
		parts = strings.Split(dir, "/")
	}
	rest := strings.ReplaceAll(spec[dots:], ".", "/")
	if rest != "" {
		parts = append(parts, strings.Split(rest, "/")...)
	}
	return strings.Join(parts, ".")
}

func (r *resolver) resolveJava(spec string) resolution {
	first := strings.SplitN(spec, ".", 2)[0]
	if first == "java" || first == "javax" || first == "jdk" || first == "sun" || strings.HasPrefix(spec, "com.sun.") {
		return resolution{platform: true}
	}
	if i, ok := r.javaModule(spec); ok {
		return resolution{unit: i, internal: true, resolved: true}
	}
	external := spec
	if p, ok := crates.LongestPrefix("java", spec); ok {
		external = p
	} else {
		parts := strings.Split(spec, ".")
		if len(parts) > 2 {
			external = strings.Join(parts[:2], ".")
		}
	}
	return resolution{external: external, resolved: true}
}

// javaModule 解析 `import a.b.C`（类）和 `import a.b.*`（包）。
func (r *resolver) javaModule(spec string) (int, bool) {
	if i, ok := r.javaMod[spec]; ok {
		return i, true
	}
	// static 导入可能多带成员名：a.b.C.method -> a.b.C。
	parts := strings.Split(spec, ".")
	for end := len(parts) - 1; end >= 2; end-- {
		candidate := strings.Join(parts[:end], ".")
		if i, ok := r.javaMod[candidate]; ok {
			return i, true
		}
	}
	prefix := spec + "."
	for name, i := range r.javaMod {
		if strings.HasPrefix(name, prefix) {
			return i, true
		}
	}
	// 后备：按源文件路径解析，兼容没有 public class 的单元。
	p := strings.ReplaceAll(spec, ".", "/")
	for _, base := range []string{p, "src/main/java/" + p, "src/" + p} {
		if i, ok := r.byPath[strings.ToLower(base+".java")]; ok {
			return i, true
		}
	}
	return 0, false
}

var swiftSystemModules = map[string]bool{
	"Swift": true, "Foundation": true, "FoundationEssentials": true, "FoundationNetworking": true,
	"Dispatch": true, "Darwin": true, "Glibc": true, "Musl": true, "WinSDK": true,
	"CoreFoundation": true, "os": true, "Combine": true, "Observation": true, "RegexBuilder": true,
	"Synchronization": true, "XCTest": true, "Testing": true,
}

func (r *resolver) resolveSwift(from, spec string) resolution {
	if swiftSystemModules[spec] {
		return resolution{platform: true}
	}
	spec = strings.SplitN(spec, ".", 2)[0]
	for base := spec; base != ""; base = path.Dir(base) {
		prefix := "Sources/" + base + "/"
		for name, i := range r.byPath {
			if strings.HasPrefix(name, strings.ToLower(prefix)) {
				return resolution{unit: i, internal: true, resolved: true}
			}
		}
		if base == path.Dir(from) || base == "." {
			break
		}
	}
	external := spec
	if p, ok := crates.LongestPrefix("swift", spec); ok {
		external = p
	}
	return resolution{external: external, resolved: true}
}

func (r *resolver) resolveCsharp(spec string) resolution {
	first := strings.SplitN(spec, ".", 2)[0]
	if first == "System" || strings.HasPrefix(spec, "Microsoft.CSharp") || strings.HasPrefix(spec, "Microsoft.VisualBasic") {
		return resolution{platform: true}
	}
	if i, ok := r.csModule(spec); ok {
		return resolution{unit: i, internal: true, resolved: true}
	}
	external := spec
	if p, ok := crates.LongestPrefix("csharp", spec); ok {
		external = p
	} else {
		parts := strings.Split(spec, ".")
		if len(parts) > 2 {
			external = strings.Join(parts[:2], ".")
		}
	}
	return resolution{external: external, resolved: true}
}

// csModule 解析 `using Acme.Text`（命名空间）与 `using Acme.Text.Slug`
// （类型）：先按完整命名空间，再逐段去掉成员名，最后按前缀匹配子命名空间。
func (r *resolver) csModule(spec string) (int, bool) {
	if i, ok := r.csMod[spec]; ok {
		return i, true
	}
	parts := strings.Split(spec, ".")
	for end := len(parts) - 1; end >= 1; end-- {
		candidate := strings.Join(parts[:end], ".")
		if i, ok := r.csMod[candidate]; ok {
			return i, true
		}
	}
	prefix := spec + "."
	for name, i := range r.csMod {
		if strings.HasPrefix(name, prefix) {
			return i, true
		}
	}
	p := strings.ReplaceAll(spec, ".", "/")
	for _, base := range []string{p + ".cs", "src/" + p + ".cs"} {
		if i, ok := r.byPath[strings.ToLower(base)]; ok {
			return i, true
		}
	}
	return 0, false
}

func (r *resolver) resolveRuby(from, spec string) resolution {
	if strings.HasPrefix(spec, "./") {
		dir := path.Dir(from)
		candidate := strings.TrimSuffix(normalizePath(path.Join(dir, spec)), ".rb") + ".rb"
		if i, ok := r.byPath[strings.ToLower(candidate)]; ok {
			return resolution{unit: i, internal: true, resolved: true}
		}
		return resolution{}
	}
	for _, base := range []string{spec, "lib/" + spec} {
		candidate := strings.TrimSuffix(base, ".rb") + ".rb"
		if i, ok := r.byPath[strings.ToLower(candidate)]; ok {
			return resolution{unit: i, internal: true, resolved: true}
		}
	}
	if rubyStdlib[spec] || rubyStdlib[strings.SplitN(spec, "/", 2)[0]] {
		return resolution{platform: true}
	}
	return resolution{external: strings.SplitN(spec, "/", 2)[0], resolved: true}
}

// normalizePath 合并 . 与 ..；越过根时返回空串。
func normalizePath(p string) string {
	var parts []string
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		switch part {
		case "", ".":
		case "..":
			if len(parts) == 0 {
				return ""
			}
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "/")
}

// waves 按强连通分量给单元分层：一个单元排在它导入的所有单元之后。
// 返回每个单元的 wave 和它所在的分量。
func waves(edges [][]int) ([]int, [][]int) {
	n := len(edges)
	index := make([]int, n)
	low := make([]int, n)
	onStack := make([]bool, n)
	for i := range index {
		index[i] = -1
	}
	var stack []int
	next := 0
	var components [][]int
	var visit func(v int)
	visit = func(v int) {
		index[v] = next
		low[v] = next
		next++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range edges[v] {
			if index[w] < 0 {
				visit(w)
				if low[w] < low[v] {
					low[v] = low[w]
				}
			} else if onStack[w] && index[w] < low[v] {
				low[v] = index[w]
			}
		}
		if index[v] == low[v] {
			var component []int
			for len(stack) > 0 {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				component = append(component, w)
				if w == v {
					break
				}
			}
			components = append(components, component)
		}
	}
	for v := 0; v < n; v++ {
		if index[v] < 0 {
			visit(v)
		}
	}
	wave := make([]int, n)
	members := make([][]int, n)
	for _, component := range components {
		w := 0
		for _, v := range component {
			for _, dep := range edges[v] {
				if !containsInt(component, dep) && wave[dep]+1 > w {
					w = wave[dep] + 1
				}
			}
		}
		for _, v := range component {
			wave[v] = w
			members[v] = append([]int(nil), component...)
		}
	}
	return wave, members
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// topologicalOrder 是 Kahn 算法；环里的节点按索引顺序追加。
func topologicalOrder(deps [][]int) []int {
	n := len(deps)
	remaining := make([]int, n)
	for i, d := range deps {
		remaining[i] = len(d)
	}
	done := make([]bool, n)
	var order []int
	for {
		next := -1
		for i := 0; i < n; i++ {
			if !done[i] && remaining[i] == 0 {
				next = i
				break
			}
		}
		if next < 0 {
			break
		}
		done[next] = true
		order = append(order, next)
		for i, d := range deps {
			if !done[i] && containsInt(d, next) {
				remaining[i]--
			}
		}
	}
	for i := 0; i < n; i++ {
		if !done[i] {
			order = append(order, i)
		}
	}
	return order
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// pythonStdlib 是 Python 标准库的常见顶层模块；命中时不算外部依赖。
var pythonStdlib = map[string]bool{
	"__future__": true, "__main__": true, "abc": true, "argparse": true, "array": true,
	"ast": true, "asyncio": true, "base64": true, "binascii": true, "bisect": true,
	"builtins": true, "bz2": true, "calendar": true, "cmath": true, "codecs": true,
	"collections": true, "concurrent": true, "configparser": true, "contextlib": true,
	"contextvars": true, "copy": true, "csv": true, "ctypes": true, "curses": true,
	"dataclasses": true, "datetime": true, "decimal": true, "difflib": true, "dis": true,
	"email": true, "enum": true, "errno": true, "faulthandler": true, "fcntl": true,
	"filecmp": true, "fileinput": true, "fnmatch": true, "fractions": true, "ftplib": true,
	"functools": true, "gc": true, "getopt": true, "getpass": true, "gettext": true,
	"glob": true, "graphlib": true, "gzip": true, "hashlib": true, "heapq": true,
	"hmac": true, "html": true, "http": true, "imaplib": true, "importlib": true,
	"inspect": true, "io": true, "ipaddress": true, "itertools": true, "json": true,
	"keyword": true, "linecache": true, "locale": true, "logging": true, "lzma": true,
	"mailbox": true, "marshal": true, "math": true, "mimetypes": true, "mmap": true,
	"multiprocessing": true, "numbers": true, "operator": true, "optparse": true,
	"os": true, "pathlib": true, "pdb": true, "pickle": true, "pkgutil": true,
	"platform": true, "plistlib": true, "pprint": true, "profile": true, "pstats": true,
	"pty": true, "queue": true, "random": true, "re": true, "readline": true,
	"reprlib": true, "resource": true, "sched": true, "secrets": true, "select": true,
	"selectors": true, "shelve": true, "shlex": true, "shutil": true, "signal": true,
	"site": true, "smtplib": true, "socket": true, "socketserver": true, "sqlite3": true,
	"ssl": true, "stat": true, "statistics": true, "string": true, "stringprep": true,
	"struct": true, "subprocess": true, "symtable": true, "sys": true, "sysconfig": true,
	"tabnanny": true, "tarfile": true, "tempfile": true, "termios": true, "textwrap": true,
	"threading": true, "time": true, "timeit": true, "tkinter": true, "token": true,
	"tokenize": true, "trace": true, "traceback": true, "tracemalloc": true, "types": true,
	"typing": true, "unicodedata": true, "unittest": true, "urllib": true, "uuid": true,
	"venv": true, "warnings": true, "wave": true, "weakref": true, "webbrowser": true,
	"xml": true, "xmlrpc": true, "zipapp": true, "zipfile": true, "zipimport": true,
	"zlib": true, "zoneinfo": true,
}

// rubyStdlib 是 Ruby 标准库和默认 gem；require 命中时不算外部依赖。
var rubyStdlib = map[string]bool{
	"json": true, "set": true, "time": true, "date": true, "securerandom": true,
	"digest": true, "base64": true, "erb": true, "fileutils": true, "pathname": true,
	"tempfile": true, "stringio": true, "strscan": true, "uri": true, "open3": true,
	"optparse": true, "logger": true, "yaml": true, "psych": true, "csv": true,
	"bigdecimal": true, "forwardable": true, "singleton": true, "observer": true,
	"English": true, "shellwords": true, "zlib": true, "socket": true, "timeout": true,
	"benchmark": true, "pp": true, "prettyprint": true, "ostruct": true, "open-uri": true,
	"tmpdir": true, "etc": true, "io/console": true, "monitor": true, "weakref": true,
	"objspace": true, "ripper": true, "coverage": true, "openssl": true, "cgi": true,
	"rbconfig": true, "net/http": true, "net/smtp": true, "net/https": true,
}
