package lang

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang-anything/internal/model"
	"golang-anything/internal/tsparse"
	walkpkg "golang-anything/internal/walk"
)

// ScriptOf 返回一个文件作为 TS 的代码：普通文件是全文；.vue/.svelte/.astro
// 组件只保留 <script> 块，块外的文本变成空行，报告的行号因此不变。
func ScriptOf(path, text string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".vue" && ext != ".svelte" && ext != ".astro" {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	rest := text
	for {
		open := strings.Index(rest, "<script")
		if open < 0 {
			break
		}
		out.WriteString(onlyNewlines(rest[:open]))
		afterOpen := rest[open:]
		tagEnd := strings.IndexByte(afterOpen, '>')
		if tagEnd < 0 {
			break
		}
		out.WriteString(onlyNewlines(afterOpen[:tagEnd+1]))
		body := afterOpen[tagEnd+1:]
		close := strings.Index(body, "</script>")
		if close < 0 {
			close = len(body)
		}
		out.WriteString(body[:close])
		// 同一行上的两个块（<script>a</script><script>b</script>）不能把正文粘
		// 在一起；换行又会把后面的块下移一行，所以用空格分开。
		if !strings.HasSuffix(body[:close], "\n") {
			out.WriteByte(' ')
		}
		rest = body[close:]
		rest = strings.TrimPrefix(rest, "</script>")
	}
	return out.String()
}

func onlyNewlines(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// JoinSource 拼接包目录和文件路径，使用正斜杠；空目录直接返回 rest。
func JoinSource(dir, rest string) string {
	if dir == "" {
		return rest
	}
	return dir + "/" + rest
}

// PackageSpec 是裸导入说明符的包部分：@scope/name/sub -> @scope/name，
// name/sub -> name。
func PackageSpec(specifier string) string {
	parts := strings.SplitN(specifier, "/", 3)
	first := parts[0]
	if !strings.HasPrefix(first, "@") {
		return first
	}
	if len(parts) < 2 {
		return specifier
	}
	return first + "/" + parts[1]
}

// ---- 工作区发现 ----

// FileKind 表示一个源文件的用途。
type FileKind string

const (
	FileSource FileKind = "source"
	FileTest   FileKind = "test"
	FileUI     FileKind = "ui"
)

// Package 是一个含 package.json 的文件夹。
type Package struct {
	Name    string
	Dir     string // 相对根目录，正斜杠；根目录为空
	SrcRoot string // 存在 dir/src 时为它，否则为 dir
	Deps    []string
	DevDeps []string
}

// SourceFile 是工作区里的一个源文件。
type SourceFile struct {
	Path    string
	Package int
	Kind    FileKind
}

// Workspace 是发现到的包与源文件。
type Workspace struct {
	Packages []Package
	Files    []SourceFile
}

var skipDirs = map[string]bool{
	"node_modules": true, "dist": true, "build": true, "out": true, "target": true,
	"coverage": true, "fixtures": true, "__fixtures__": true, "__snapshots__": true,
	"playground": true, "examples": true,
}

var sourceExts = map[string]bool{"ts": true, "mts": true, "cts": true, "js": true, "mjs": true, "cjs": true}
var uiExts = map[string]bool{"tsx": true, "jsx": true, "vue": true, "svelte": true, "astro": true}
var testDirs = map[string]bool{"test": true, "tests": true, "__tests__": true, "e2e": true}

// DiscoverWorkspace 找到 root 下的 package.json 和源文件。
func DiscoverWorkspace(root string) (Workspace, error) {
	var manifests []string
	var candidates []struct {
		path string
		kind FileKind
	}
	err := walkpkg.Walk(root, func(name string) bool { return skipDirs[name] }, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == "package.json" || strings.HasSuffix(rel, "/package.json") {
			manifests = append(manifests, rel)
			return nil
		}
		if kind, ok := classifySource(rel); ok {
			candidates = append(candidates, struct {
				path string
				kind FileKind
			}{rel, kind})
		}
		return nil
	})
	if err != nil {
		return Workspace{}, err
	}
	packages := make([]Package, 0, len(manifests))
	for _, rel := range manifests {
		pkg, err := readPackage(root, rel)
		if err != nil {
			return Workspace{}, err
		}
		packages = append(packages, pkg)
	}
	hasRoot := false
	for _, p := range packages {
		if p.Dir == "" {
			hasRoot = true
			break
		}
	}
	if !hasRoot {
		abs, _ := filepath.Abs(root)
		packages = append(packages, Package{
			Name:    filepath.Base(abs),
			Dir:     "",
			SrcRoot: srcRootFor(root, ""),
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Dir < packages[j].Dir })
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].path < candidates[j].path })
	files := make([]SourceFile, 0, len(candidates))
	for _, c := range candidates {
		files = append(files, SourceFile{
			Path:    c.path,
			Package: owningPackage(packages, c.path),
			Kind:    c.kind,
		})
	}
	return Workspace{Packages: packages, Files: files}, nil
}

func classifySource(rel string) (FileKind, bool) {
	name := rel
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		name = rel[i+1:]
	}
	if strings.HasSuffix(name, ".d.ts") || strings.HasSuffix(name, ".d.mts") || strings.HasSuffix(name, ".d.cts") {
		return "", false
	}
	if strings.Contains(name, ".config.") || strings.HasPrefix(name, ".") {
		return "", false
	}
	ext := ""
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		ext = name[i+1:]
	}
	isTest := strings.Contains(name, ".test.") || strings.Contains(name, ".spec.")
	for _, part := range strings.Split(rel, "/") {
		if testDirs[part] {
			isTest = true
		}
	}
	switch {
	case sourceExts[ext]:
		if isTest {
			return FileTest, true
		}
		return FileSource, true
	case uiExts[ext]:
		if isTest {
			return FileTest, true
		}
		return FileUI, true
	}
	return "", false
}

func readPackage(root, rel string) (Package, error) {
	text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return Package{}, err
	}
	var raw struct {
		Name                 string         `json:"name"`
		Dependencies         map[string]any `json:"dependencies"`
		PeerDependencies     map[string]any `json:"peerDependencies"`
		OptionalDependencies map[string]any `json:"optionalDependencies"`
		DevDependencies      map[string]any `json:"devDependencies"`
	}
	if err := json.Unmarshal(text, &raw); err != nil {
		return Package{}, err
	}
	dir := strings.TrimSuffix(rel, "package.json")
	dir = strings.TrimSuffix(dir, "/")
	name := raw.Name
	if name == "" {
		if dir == "" {
			name = "root"
		} else {
			name = dir
		}
	}
	deps := keysOf(raw.Dependencies, raw.PeerDependencies, raw.OptionalDependencies)
	return Package{
		Name:    name,
		Dir:     dir,
		SrcRoot: srcRootFor(root, dir),
		Deps:    deps,
		DevDeps: keysOf(raw.DevDependencies),
	}, nil
}

func keysOf(maps ...map[string]any) []string {
	var out []string
	for _, m := range maps {
		for k := range m {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func srcRootFor(root, dir string) string {
	src := JoinSource(dir, "src")
	if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(src))); err == nil && info.IsDir() {
		return src
	}
	return dir
}

func owningPackage(packages []Package, path string) int {
	best, bestLen := 0, -1
	for i, p := range packages {
		if p.Dir != "" && !strings.HasPrefix(path, p.Dir+"/") {
			continue
		}
		if len(p.Dir) > bestLen {
			best, bestLen = i, len(p.Dir)
		}
	}
	return best
}

// ---- 平台与导入扫描 ----

// Platform 是文件直接依赖的运行时。
type Platform string

const (
	PlatformNode    Platform = "node"
	PlatformBrowser Platform = "browser"
	PlatformEditor  Platform = "editor"
	PlatformUI      Platform = "ui"
)

var nodeBuiltins = map[string]bool{
	"assert": true, "async_hooks": true, "buffer": true, "child_process": true,
	"cluster": true, "console": true, "constants": true, "crypto": true, "dgram": true,
	"diagnostics_channel": true, "dns": true, "domain": true, "events": true, "fs": true,
	"http": true, "http2": true, "https": true, "inspector": true, "module": true,
	"net": true, "os": true, "path": true, "perf_hooks": true, "process": true,
	"punycode": true, "querystring": true, "readline": true, "repl": true, "stream": true,
	"string_decoder": true, "sys": true, "timers": true, "tls": true, "trace_events": true,
	"tty": true, "url": true, "util": true, "v8": true, "vm": true, "wasi": true,
	"worker_threads": true, "zlib": true,
}

var uiPackages = map[string]bool{
	"vue": true, "react": true, "react-dom": true, "preact": true, "solid-js": true,
	"svelte": true, "nuxt": true, "#app": true, "#imports": true, "vue-router": true,
}

// PlatformOf 是导入说明符绑定的平台；不绑定任何平台时返回空串。Node 子路径
// （stream/web、util/types）是同一个内建模块，按包根判断。
func PlatformOf(specifier string) Platform {
	root := specifier
	if i := strings.IndexByte(root, '/'); i >= 0 {
		root = root[:i]
	}
	switch {
	case strings.HasPrefix(specifier, "node:") || nodeBuiltins[root]:
		return PlatformNode
	case specifier == "vscode":
		return PlatformEditor
	case uiPackages[specifier]:
		return PlatformUI
	}
	return ""
}

// Import 是文件里的一次导入。
type Import struct {
	Specifier string
	TypeOnly  bool
	Dynamic   bool
}

// FileFacts 是一个文件的导入、平台、风险、循环数和有效代码行。
type FileFacts struct {
	Loc       int
	Imports   []Import
	Platforms []Platform
	Risks     []model.Risk
	Loops     int
}

var (
	browserGlobals = []string{"window", "document", "navigator", "localStorage", "sessionStorage", "location", "HTMLElement"}
	nodeGlobals    = []string{"process", "Buffer", "__dirname", "__filename"}
)

// ScanTS 收集一个 TS/JS 文件的导入、平台与循环，永不失败。
func ScanTS(path, source string) FileFacts {
	facts := FileFacts{Loc: model.LogicalLines(source, model.Ts)}
	facts.Risks = tsRisks(strings.Split(source, "\n"))
	platforms := map[Platform]bool{}
	for _, imp := range scanImports(source) {
		facts.Imports = append(facts.Imports, imp)
		if p := PlatformOf(imp.Specifier); p != "" {
			platforms[p] = true
		}
	}
	for _, word := range browserGlobals {
		if containsWord(source, word) {
			platforms[PlatformBrowser] = true
		}
	}
	for _, word := range nodeGlobals {
		if containsWord(source, word) {
			platforms[PlatformNode] = true
		}
	}
	for p := range platforms {
		facts.Platforms = append(facts.Platforms, p)
	}
	sort.Slice(facts.Platforms, func(i, j int) bool { return facts.Platforms[i] < facts.Platforms[j] })
	for _, t := range tsLex(source) {
		if t.text == "for" || t.text == "while" {
			facts.Loops++
		}
	}
	return facts
}

func containsWord(source, word string) bool {
	for i := 0; ; {
		j := strings.Index(source[i:], word)
		if j < 0 {
			return false
		}
		j += i
		before := j == 0 || !isTSIdentPart(source[j-1])
		after := j+len(word) >= len(source) || !isTSIdentPart(source[j+len(word)])
		if before && after {
			return true
		}
		i = j + len(word)
	}
}

// scanImports 读取模块说明符。优先用 tree-sitter AST；语法错误时退回原
// token 扫描器，保证不完整的文件仍能报出依赖。
func scanImports(source string) []Import {
	if file, err := tsparse.Parse(tsparse.TypeScript, []byte(source)); err == nil {
		defer file.Close()
		if !file.HasError() {
			parsed := file.TSImports()
			out := make([]Import, 0, len(parsed))
			for _, imp := range parsed {
				out = append(out, Import{Specifier: imp.Specifier, TypeOnly: imp.TypeOnly, Dynamic: imp.Dynamic})
			}
			return out
		}
	}
	return scanImportsLex(source)
}

func scanImportsLex(source string) []Import {
	toks := tsLex(source)
	var out []Import
	seen := map[Import]bool{}
	add := func(spec string, typeOnly, dynamic bool) {
		if spec == "" {
			return
		}
		imp := Import{spec, typeOnly, dynamic}
		if !seen[imp] {
			seen[imp] = true
			out = append(out, imp)
		}
	}
	for i := 0; i < len(toks); i++ {
		switch toks[i].text {
		case "import":
			if i+1 < len(toks) && toks[i+1].text == "(" {
				if i+2 < len(toks) && (toks[i+2].kind == tsString || toks[i+2].kind == tsTemplate) {
					add(stringLit(toks[i+2].text), false, true)
				}
				continue
			}
			typeOnly := i+1 < len(toks) && toks[i+1].text == "type"
			for j := i + 1; j < len(toks); j++ {
				if toks[j].text == "from" && j+1 < len(toks) && toks[j+1].kind == tsString {
					add(stringLit(toks[j+1].text), typeOnly, false)
					break
				}
				if toks[j].text == ";" || toks[j].text == "(" || toks[j].text == "=" {
					break
				}
			}
		case "export":
			typeOnly := i+1 < len(toks) && toks[i+1].text == "type"
			for j := i + 1; j < len(toks); j++ {
				if toks[j].text == "from" && j+1 < len(toks) && toks[j+1].kind == tsString {
					add(stringLit(toks[j+1].text), typeOnly, false)
					break
				}
				if toks[j].text == ";" || toks[j].text == "{" {
					break
				}
			}
		case "require":
			if i+2 < len(toks) && toks[i+1].text == "(" && toks[i+2].kind == tsString {
				add(stringLit(toks[i+2].text), false, true)
			}
		}
	}
	return out
}

func stringLit(text string) string {
	if len(text) >= 2 {
		return text[1 : len(text)-1]
	}
	return text
}

// ExportedFunctions 是一个 TS/JS 文件的导出函数。
func ExportedFunctions(relPath string, src []byte) []model.Func {
	return parseTS(relPath, src).Funcs
}

// ---- 类型形状 ----

// ParseShape 把 TS 源码里写的类型解析成目标方言类型。
func ParseShape(text string) model.Type {
	return model.ParseTSType(strings.TrimSpace(text))
}

// ResolveShape 展开顶层类型别名后解析一个具名类型；接口按对象处理。
func ResolveShape(text string, types []LocalType) model.Type {
	trimmed := strings.TrimSpace(text)
	for _, t := range types {
		if t.Name != trimmed {
			continue
		}
		if t.Alias {
			return model.ParseTSType(strings.TrimSpace(t.Text))
		}
		if i := strings.IndexByte(t.Text, '{'); i >= 0 {
			return model.ParseTSType(strings.TrimSpace(t.Text[i:]))
		}
	}
	return model.ParseTSType(trimmed)
}
