// Package wholeapp 生成整应用移植计划：入口、依赖、分批和需要用户决定的问题。
//
// `analyze --whole-app` 把计划嵌入普通 analyze JSON 的 `whole_app` 字段，
// 与 rust-anything 的 Report.whole_app 相同；这里不再定义独立 schema。
package wholeapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"golang-anything/internal/analyze"
	"golang-anything/internal/model"
	walkpkg "golang-anything/internal/walk"
)

// Analyze 运行普通 analyze，再把整应用计划放到 report.WholeApp。
func Analyze(root string, lang model.Lang) (analyze.Report, error) {
	report, err := analyze.Analyze(root, lang)
	if err != nil {
		return analyze.Report{}, err
	}
	report.WholeApp = Build(root, lang, report)
	return report, nil
}

// Build 根据一个已经完成的 analyze 报告生成整应用计划。
func Build(root string, lang model.Lang, report analyze.Report) *analyze.WholeApp {
	root, err := filepath.Abs(root)
	if err != nil {
		root = report.Root
	}
	if lang == "" {
		lang = reportLang(report)
	}
	entries := entryPoints(root, lang, report)
	shape := "library"
	for _, e := range entries {
		if e.Kind == "server" {
			shape = "server"
			break
		}
		if e.Kind == "cli" {
			shape = "cli"
		}
	}
	if shape == "library" {
		entries = append(entries, libraryEntries(root, report)...)
	}
	deps := dependencies(root, lang, report)
	ps := pieces(report)
	if entries == nil {
		entries = []analyze.WholeAppEntryPoint{}
	}
	if deps == nil {
		deps = []analyze.WholeAppDependency{}
	}
	if ps == nil {
		ps = []analyze.WholeAppPiece{}
	}
	dec := decisions(shape, entries, report, deps, ps, root, lang)
	if dec == nil {
		dec = []analyze.WholeAppDecision{}
	}
	return &analyze.WholeApp{
		Shape:        shape,
		EntryPoints:  entries,
		Dependencies: deps,
		Pieces:       ps,
		Decisions:    dec,
	}
}

// reportLang 把 analyze 的 rust 序列化语言名转回 model.Lang。
func reportLang(report analyze.Report) model.Lang {
	switch report.Language {
	case "ts":
		return model.Ts
	case "python":
		return model.Python
	case "java":
		return model.Java
	case "ruby":
		return model.Ruby
	case "c":
		return model.C
	case "go":
		return model.Go
	case "kotlin":
		return model.Kotlin
	case "php":
		return model.Php
	case "csharp":
		return model.Csharp
	case "powershell":
		return model.Powershell
	}
	return model.Lang(report.Language)
}

var (
	serverRe = regexp.MustCompile(`WebApplication\.Create(?:Slim)?Builder|\bHttpListener\(|\.UseKestrel\(|\$_SERVER\[\s*['"]REQUEST_(?:METHOD|URI)|\$_(?:GET|POST)\[|\.listen\(|createServer\(|ListenAndServe|HTTPServer\(|HttpServer\.create|uvicorn\.run|\bapp\.run\(|SpringApplication\.run|TCPServer\.new|WEBrick::HTTPServer|Sinatra::Base|FastAPI\(|Flask\(|\bexpress\(\)|\blisten\(\s*\w+\s*,\s*\w+\s*\)|\bserve\(\s*listener`)
	gemExeRe = regexp.MustCompile(`executables\s*=\s*(?:\[([^\]]*)\]|%w[\[(]([^\])]*)[\])])`)
)

func mainRe(lang model.Lang) *regexp.Regexp {
	pattern := ""
	switch lang {
	case model.Ts:
		pattern = `^#!.*\bnode\b`
	case model.Python:
		pattern = `(?m)^\s*if\s+__name__\s*==\s*['"]__main__['"]`
	case model.Go:
		pattern = `(?m)^func\s+main\s*\(\s*\)`
	case model.C:
		pattern = `(?m)\bint\s+main\s*\(`
	case model.Ruby:
		pattern = `(?m)^#!.*\bruby\b|\bARGV\b|__FILE__\s*==\s*\$0`
	case model.Java:
		pattern = `(?m)public\s+static\s+void\s+main\s*\(`
	case model.Kotlin:
		pattern = `(?m)\bfun\s+main\s*\(`
	case model.Php:
		pattern = `(?m)^#!.*\bphp\b|\$argv\b|PHP_SAPI\s*===?\s*['"]cli['"]`
	case model.Csharp:
		pattern = `(?m)\bstatic\s+(?:async\s+)?(?:void|int|Task(?:<int>)?)\s+Main\s*\(`
	case model.Powershell:
		pattern = `(?mi)^#!.*\bpwsh\b|\$args\b|^\s*param\s*\(`
	}
	if pattern == "" {
		return nil
	}
	return regexp.MustCompile(pattern)
}

func read(root, rel string) string {
	data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	return string(data)
}

// entryPoints 合并清单与代码发现的入口；清单覆盖同一路径的代码入口。
func entryPoints(root string, lang model.Lang, report analyze.Report) []analyze.WholeAppEntryPoint {
	var out []analyze.WholeAppEntryPoint
	out = append(out, manifestEntries(root, lang)...)
	for _, found := range codeEntries(root, lang, report) {
		covered := false
		for _, e := range out {
			if e.Kind != found.Kind {
				continue
			}
			if e.Path == found.Path || strings.HasPrefix(found.Path, e.Path+"/") {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, found)
		}
	}
	return out
}

func manifestEntries(root string, lang model.Lang) []analyze.WholeAppEntryPoint {
	var out []analyze.WholeAppEntryPoint
	for _, bin := range packageBinEntries(root) {
		out = append(out, analyze.WholeAppEntryPoint{
			Kind: "cli", Path: bin.path, Name: bin.name, Evidence: "package.json `bin`",
		})
	}
	out = append(out, pyprojectEntries(root)...)
	if lang == model.Go {
		if entries, err := os.ReadDir(filepath.Join(root, "cmd")); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					out = append(out, analyze.WholeAppEntryPoint{
						Kind: "cli", Path: "cmd/" + e.Name(), Name: e.Name(), Evidence: "a `cmd/` folder",
					})
				}
			}
		}
	}
	if lang == model.Php {
		out = append(out, phpEntries(root)...)
	}
	if lang == model.Csharp {
		out = append(out, csharpEntries(root)...)
	}
	if lang == model.Ruby {
		out = append(out, gemspecEntries(root)...)
	}
	return out
}

type packageBin struct {
	name string
	path string
}

// packageBinEntries reads package.json's `bin` in the order the file writes
// it, as rust-anything's serde_json Value does (the crate enables
// preserve_order). A map would lose that order.
func packageBinEntries(root string) []packageBin {
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return nil
	}
	var pkg struct {
		Name string          `json:"name"`
		Bin  json.RawMessage `json:"bin"`
	}
	if json.Unmarshal(data, &pkg) != nil || len(pkg.Bin) == 0 {
		return nil
	}
	name := pkg.Name
	if name == "" {
		name = "app"
	}
	switch pkg.Bin[0] {
	case '"':
		var path string
		if json.Unmarshal(pkg.Bin, &path) != nil {
			return nil
		}
		return []packageBin{{name: shortName(name), path: strings.TrimPrefix(path, "./")}}
	case '{':
		dec := json.NewDecoder(strings.NewReader(string(pkg.Bin)))
		if _, err := dec.Token(); err != nil {
			return nil
		}
		var out []packageBin
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return out
			}
			var value any
			if dec.Decode(&value) != nil {
				return out
			}
			out = append(out, packageBin{name: text(key), path: strings.TrimPrefix(text(value), "./")})
		}
		return out
	}
	return nil
}

func shortName(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

// hasElectron reports whether package.json declares Electron as a dependency.
func hasElectron(root string) bool {
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Dependencies    map[string]any `json:"dependencies"`
		DevDependencies map[string]any `json:"devDependencies"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return false
	}
	if _, ok := pkg.Dependencies["electron"]; ok {
		return true
	}
	_, ok := pkg.DevDependencies["electron"]
	return ok
}

// pyprojectEntries reads [project.scripts] and [tool.poetry.scripts] with the
// TOML library, keeping the document order of script names (which may contain
// spaces or quotes). The textual reader remains the fallback for invalid TOML.
func pyprojectEntries(root string) []analyze.WholeAppEntryPoint {
	data, err := os.ReadFile(filepath.Join(root, "pyproject.toml"))
	if err != nil {
		return nil
	}
	var doc map[string]any
	md, err := toml.Decode(string(data), &doc)
	if err != nil {
		return pyprojectEntriesLegacy(root)
	}
	var out []analyze.WholeAppEntryPoint
	for _, key := range md.Keys() {
		var name string
		switch {
		case len(key) == 3 && key[0] == "project" && key[1] == "scripts":
			name = key[2]
		case len(key) == 4 && key[0] == "tool" && key[1] == "poetry" && key[2] == "scripts":
			name = key[3]
		default:
			continue
		}
		value, ok := tomlValueAt(doc, key...)
		target, _ := value.(string)
		if !ok || target == "" {
			continue
		}
		out = append(out, analyze.WholeAppEntryPoint{
			Kind: "cli", Path: target, Name: name, Evidence: "pyproject.toml scripts",
		})
	}
	return out
}

func tomlValueAt(doc map[string]any, keys ...string) (any, bool) {
	var value any = doc
	for _, key := range keys {
		table, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = table[key]
		if !ok {
			return nil, false
		}
	}
	return value, true
}

// pyprojectEntriesLegacy is the hand-written text reader kept as a fallback
// for manifests the strict TOML decoder rejects.
func pyprojectEntriesLegacy(root string) []analyze.WholeAppEntryPoint {
	data, err := os.ReadFile(filepath.Join(root, "pyproject.toml"))
	if err != nil {
		return nil
	}
	var out []analyze.WholeAppEntryPoint
	section := ""
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(stripTomlComment(raw))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		if section != "project.scripts" && section != "tool.poetry.scripts" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		name := unquoteToml(strings.TrimSpace(key))
		target := unquoteToml(strings.TrimSpace(value))
		if name != "" && target != "" {
			out = append(out, analyze.WholeAppEntryPoint{
				Kind: "cli", Path: target, Name: name, Evidence: "pyproject.toml scripts",
			})
		}
	}
	return out
}

// stripTomlComment removes a `#` comment outside a string.
func stripTomlComment(line string) string {
	var quote byte
	esc := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '#':
			return line[:i]
		}
	}
	return line
}

// unquoteToml unwraps a basic ("..." with escapes) or literal ('...') TOML
// string. An unquoted value is returned as written.
func unquoteToml(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if v, err := strconv.Unquote(s); err == nil {
			return v
		}
		return s[1 : len(s)-1]
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	return s
}

func gemspecEntries(root string) []analyze.WholeAppEntryPoint {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".gemspec" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, e.Name()))
		if err != nil {
			continue
		}
		m := gemExeRe.FindStringSubmatch(string(data))
		if len(m) == 0 {
			continue
		}
		names := m[1]
		if names == "" {
			names = m[2]
		}
		var out []analyze.WholeAppEntryPoint
		for _, name := range strings.FieldsFunc(names, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\n' || r == '\t'
		}) {
			name = strings.Trim(name, `"'`)
			if name != "" {
				out = append(out, analyze.WholeAppEntryPoint{
					Kind: "cli", Path: "exe/" + name, Name: name, Evidence: "gemspec `executables`",
				})
			}
		}
		return out
	}
	return nil
}

func phpEntries(root string) []analyze.WholeAppEntryPoint {
	var out []analyze.WholeAppEntryPoint
	if data, err := os.ReadFile(filepath.Join(root, "composer.json")); err == nil {
		var doc map[string]any
		if json.Unmarshal(data, &doc) == nil {
			if bins, ok := doc["bin"].([]any); ok {
				for _, b := range bins {
					path, _ := b.(string)
					if path != "" {
						out = append(out, analyze.WholeAppEntryPoint{
							Kind: "cli", Path: strings.TrimPrefix(path, "./"),
							Name: shortName(path), Evidence: "composer.json `bin`",
						})
					}
				}
			}
		}
	}
	for _, front := range []string{"public/index.php", "web/index.php", "index.php"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(front))); err == nil {
			out = append(out, analyze.WholeAppEntryPoint{
				Kind: "server", Path: front, Evidence: "`" + front + "`, a front controller: serve it with `php -S`",
			})
			break
		}
	}
	return out
}

func csharpEntries(root string) []analyze.WholeAppEntryPoint {
	var out []analyze.WholeAppEntryPoint
	_ = walkpkg.Walk(root, func(name string) bool {
		return name == "bin" || name == "obj" || name == "node_modules"
	}, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".csproj" {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		dir := filepath.ToSlash(filepath.Dir(rel))
		if dir == "." {
			dir = "."
		}
		name := strings.TrimSuffix(filepath.Base(rel), ".csproj")
		data, _ := os.ReadFile(p)
		switch {
		case strings.Contains(string(data), "Microsoft.NET.Sdk.Web"):
			out = append(out, analyze.WholeAppEntryPoint{
				Kind: "server", Path: dir, Name: name,
				Evidence: "`" + rel + "` uses the web SDK",
			})
		case strings.Contains(string(data), "<OutputType>Exe</OutputType>"):
			out = append(out, analyze.WholeAppEntryPoint{
				Kind: "cli", Path: dir, Name: name,
				Evidence: "`" + rel + "` builds an executable",
			})
		}
		return nil
	})
	return out
}

// codeEntries 读取已分析单元的源码，找 main 或服务器启动。
func codeEntries(root string, lang model.Lang, report analyze.Report) []analyze.WholeAppEntryPoint {
	main := mainRe(lang)
	if main == nil && lang != model.Go {
		return nil
	}
	files := map[string]bool{}
	for _, u := range report.Units {
		for _, f := range u.Files {
			files[f] = true
		}
	}
	if lang == model.Go {
		_ = walkpkg.Walk(root, func(string) bool { return false }, func(p string, d os.DirEntry, err error) error {
			if err == nil && d != nil && !d.IsDir() && filepath.Ext(p) == ".go" {
				if rel, err := filepath.Rel(root, p); err == nil {
					rel = filepath.ToSlash(rel)
					if !strings.Contains("/"+rel+"/", "/vendor/") {
						files[rel] = true
					}
				}
			}
			return nil
		})
	}
	var paths []string
	for f := range files {
		paths = append(paths, f)
	}
	sort.Strings(paths)
	var out []analyze.WholeAppEntryPoint
	for _, file := range paths {
		src := read(root, file)
		if lang == model.Go && !strings.Contains(src, "package main") {
			continue
		}
		line := func(at int) int { return strings.Count(src[:at], "\n") + 1 }
		if m := serverRe.FindStringIndex(src); m != nil {
			out = append(out, analyze.WholeAppEntryPoint{
				Kind: "server", Path: file,
				Evidence: "`" + strings.TrimSpace(src[m[0]:m[1]]) + "` at " + file + ":" + itoa(line(m[0])),
			})
			continue
		}
		if main != nil {
			if m := main.FindStringIndex(src); m != nil {
				out = append(out, analyze.WholeAppEntryPoint{
					Kind: "cli", Path: file,
					Evidence: "`" + strings.TrimSpace(src[m[0]:m[1]]) + "` at " + file + ":" + itoa(line(m[0])),
				})
			}
		}
	}
	return out
}

func libraryEntries(root string, report analyze.Report) []analyze.WholeAppEntryPoint {
	if len(report.Packages) == 0 {
		name := filepath.Base(root)
		if name == "" || name == "." {
			name = "root"
		}
		return []analyze.WholeAppEntryPoint{{
			Kind: "library", Path: ".", Name: name,
			Evidence: "no main and no server: the package's public API",
		}}
	}
	out := make([]analyze.WholeAppEntryPoint, 0, len(report.Packages))
	for _, p := range report.Packages {
		path := p.Dir
		if path == "" {
			path = "."
		}
		out = append(out, analyze.WholeAppEntryPoint{
			Kind: "library", Path: path, Name: p.Name,
			Evidence: "no main and no server: the package's public API",
		})
	}
	return out
}

// dependencies 合并导入的依赖与清单声明；同一对照表行的拼写合成一条。
func dependencies(root string, lang model.Lang, report analyze.Report) []analyze.WholeAppDependency {
	declared := declaredNames(root, lang)
	imported := map[string]bool{}
	for _, u := range report.Units {
		for _, name := range u.ExternalDeps {
			imported[name] = true
		}
	}
	union := map[string]bool{}
	for name := range declared {
		union[name] = true
	}
	for name := range imported {
		union[name] = true
	}
	key := func(name string) (int, string) {
		if m := analyze.CrateFor(lang, name); m != nil {
			return m.Row, ""
		}
		return -1, name
	}
	type joined struct {
		dep  analyze.WholeAppDependency
		keys map[string]bool
	}
	byRow := map[int]*joined{}
	byName := map[string]*joined{}
	for name := range union {
		row, plain := key(name)
		var j *joined
		if row >= 0 {
			j = byRow[row]
			if j == nil {
				j = &joined{keys: map[string]bool{}}
				byRow[row] = j
			}
		} else {
			j = byName[plain]
			if j == nil {
				j = &joined{keys: map[string]bool{}}
				byName[plain] = j
			}
		}
		j.keys[name] = true
		j.dep.Declared = j.dep.Declared || declared[name]
	}
	for name := range imported {
		row, plain := key(name)
		j := byName[plain]
		if row >= 0 {
			j = byRow[row]
		}
		j.keys[name] = true
	}
	var out []analyze.WholeAppDependency
	for _, j := range byRow {
		out = append(out, finishDependency(j.dep, j.keys, declared, lang))
	}
	for _, j := range byName {
		out = append(out, finishDependency(j.dep, j.keys, declared, lang))
	}
	// used_by：一个单元只计一次。
	for i := range out {
		for _, u := range report.Units {
			hit := false
			for _, name := range u.ExternalDeps {
				if containsString(out[i].Names, name) || out[i].Name == name {
					hit = true
					break
				}
			}
			if hit {
				out[i].UsedBy++
			}
		}
	}
	rank := func(fit string) int {
		switch fit {
		case "none":
			return 0
		case "unknown":
			return 1
		case "partial":
			return 2
		default:
			return 3
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if rank(out[i].Fit) != rank(out[j].Fit) {
			return rank(out[i].Fit) < rank(out[j].Fit)
		}
		if out[i].UsedBy != out[j].UsedBy {
			return out[i].UsedBy > out[j].UsedBy
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func finishDependency(dep analyze.WholeAppDependency, keys map[string]bool, declared map[string]bool, lang model.Lang) analyze.WholeAppDependency {
	names := make([]string, 0, len(keys))
	for name := range keys {
		names = append(names, name)
	}
	sort.Strings(names)
	dep.Names = names
	dep.Name = names[0]
	for _, name := range names {
		if declared[name] {
			dep.Name = name
			break
		}
	}
	if match := analyze.CrateFor(lang, dep.Name); match != nil {
		dep.Crates = &match.Crates
		dep.GoModule = match.Crates
		dep.Fit = string(match.Fit)
		dep.Note = match.Note
	} else if match := analyze.CrateFor(lang, names[0]); match != nil {
		dep.Crates = &match.Crates
		dep.GoModule = match.Crates
		dep.Fit = string(match.Fit)
		dep.Note = match.Note
	} else {
		dep.Fit = "unknown"
	}
	return dep
}

// declaredNames 读取清单声明的运行时依赖，排除同一工作区里的其他包。
func declaredNames(root string, lang model.Lang) map[string]bool {
	out := map[string]bool{}
	if lang == model.Go {
		if data, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
			for _, name := range goRequires(string(data)) {
				out[name] = true
			}
		}
	}
	for _, name := range analyze.DeclaredDependencies(root, lang) {
		out[name] = true
	}
	return out
}

// goRequires 读取 require 块和单行 require，跳过 `// indirect`。
func goRequires(text string) []string {
	var out []string
	inBlock := false
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if i := strings.Index(line, "//"); i >= 0 {
			if strings.Contains(line[i:], "indirect") {
				line = ""
			} else {
				line = strings.TrimSpace(line[:i])
			}
		}
		if line == "" {
			continue
		}
		if inBlock {
			if line == ")" {
				inBlock = false
				continue
			}
			if name := firstField(line); name != "" {
				out = append(out, name)
			}
			continue
		}
		if strings.HasPrefix(line, "require (") {
			inBlock = true
			continue
		}
		if strings.HasPrefix(line, "require ") {
			if name := firstField(strings.TrimPrefix(line, "require ")); name != "" {
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	return out
}

func firstField(line string) string {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// pieces 把互相导入的单元合成一批：环里的单元必须一起移植。
func pieces(report analyze.Report) []analyze.WholeAppPiece {
	var movable []analyze.UnitReport
	index := map[string]int{}
	for _, u := range report.Units {
		if u.Status == "keep" {
			continue
		}
		index[u.ID] = len(movable)
		movable = append(movable, u)
	}
	edges := make([][]int, len(movable))
	for i, u := range movable {
		for _, dep := range u.InternalDeps {
			if j, ok := index[dep]; ok {
				edges[i] = append(edges[i], j)
			}
		}
	}
	_, members := analyze.Waves(edges)
	seen := map[string]bool{}
	var out []analyze.WholeAppPiece
	for i, u := range movable {
		group := members[i]
		if len(group) == 0 {
			group = []int{i}
		}
		sort.Ints(group)
		ids := make([]string, 0, len(group))
		loc := 0
		for _, j := range group {
			ids = append(ids, movable[j].ID)
			loc += movable[j].LOC
		}
		key := strings.Join(ids, "\x00")
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, analyze.WholeAppPiece{Wave: u.Wave, Units: ids, LOC: loc, Tangled: len(ids) > 1})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Wave != out[j].Wave {
			return out[i].Wave < out[j].Wave
		}
		return strings.Join(out[i].Units, ",") < strings.Join(out[j].Units, ",")
	})
	return out
}

func decisions(shape string, entries []analyze.WholeAppEntryPoint, report analyze.Report, deps []analyze.WholeAppDependency, ps []analyze.WholeAppPiece, root string, lang model.Lang) []analyze.WholeAppDecision {
	var out []analyze.WholeAppDecision
	ask := func(topic, question, recommendation string) {
		out = append(out, analyze.WholeAppDecision{
			ID: "D" + itoa(len(out)+1), Topic: topic,
			Question: question, Recommendation: recommendation,
		})
	}
	var named []string
	for _, e := range entries {
		if e.Name != "" {
			named = append(named, e.Name+" ("+e.Path+")")
		} else {
			named = append(named, e.Path)
		}
	}
	ask("shape",
		"The app is a "+shape+", entered through "+strings.Join(named, ", ")+". Port every entry point, in that shape?",
		map[string]string{
			"server":  "Yes: a Go HTTP front door (`app front-door`) takes the server over first",
			"cli":     "Yes: a Go CLI front door (`app front-door`) takes every command over first",
			"library": "Yes: the Go package's public API becomes the library's front door",
		}[shape])
	if lang == model.Ts && hasElectron(root) {
		ask("desktop shell",
			"This is an Electron app. Its main process is Node code that can move to Go; its windows are web pages. Port the main-process logic and keep the web UI?",
			"Yes: port the main process piece by piece and keep the renderer as it is. Whether the UI later moves to Wails (the same web UI on a Go backend) is a separate choice, made once the logic is Go")
	}
	for _, u := range report.Units {
		if u.Status != "keep" {
			continue
		}
		note := "no Go equivalent"
		if len(u.Notes) > 0 {
			note = strings.TrimSuffix(u.Notes[0], ".")
		}
		ask("keep "+u.ID,
			u.ID+" stays in the source language ("+note+"). What replaces it in the Go app, or does it stay outside?",
			"Keep it outside the Go app, behind the front door, and decide its replacement once the rest is Go")
	}
	for _, u := range report.Units {
		if u.Status != "blocked" {
			continue
		}
		note := "see its risks"
		if len(u.Notes) > 0 {
			note = strings.TrimSuffix(u.Notes[0], ".")
		}
		ask("blocked "+u.ID,
			u.ID+" is blocked: "+note+". Rework that part in Go, or keep the unit outside?",
			"Research the blocker first; then port it with the piece that uses it")
	}
	for _, dep := range deps {
		users := "declared, no unit imports it"
		switch dep.UsedBy {
		case 1:
			users = "used by 1 unit"
		case 0:
		default:
			users = "used by " + itoa(dep.UsedBy) + " units"
		}
		note := strings.TrimSuffix(dep.Note, ".")
		switch dep.Fit {
		case "none":
			detail := ""
			if note != "" {
				detail = "; " + note
			}
			ask("dependency "+dep.Name,
				"No Go module does what "+dep.Name+" does ("+users+detail+"). Reimplement what the app uses, or drop the feature?",
				"Reimplement only the part the app uses, proved by its recorded cases")
		case "unknown":
			ask("dependency "+dep.Name,
				"Which Go module replaces "+dep.Name+" ("+users+")?",
				"Research it against primary sources into go/research/"+strings.NewReplacer("/", "-", ":", "-").Replace(dep.Name)+".md before porting what uses it")
		case "partial":
			target := "?"
			if dep.Crates != nil {
				target = *dep.Crates
			}
			detail := ""
			if note != "" {
				detail = "; " + note
			}
			ask("dependency "+dep.Name,
				dep.Name+" maps to "+target+" only in part ("+users+detail+"). Use it?",
				"Use "+target+", and record cases for the behavior it does not cover")
		}
	}
	for _, p := range ps {
		if !p.Tangled {
			continue
		}
		ask("tangled units",
			strings.Join(p.Units, ", ")+" import each other ("+itoa(p.LOC)+" lines). Port them as one piece?",
			"Yes: one piece in wave "+itoa(p.Wave)+", no glue between its parts")
	}
	return out
}

// RenderMarkdown 把整应用计划渲染为 Markdown。
func RenderMarkdown(report analyze.Report) string {
	plan := report.WholeApp
	if plan == nil {
		return "# Whole-app port plan\n\nNo whole-app plan was built.\n"
	}
	var b strings.Builder
	b.WriteString("# Whole-app port plan\n\n")
	b.WriteString("- Root: `" + report.Root + "`\n")
	b.WriteString("- Language: `" + report.Language + "`\n")
	b.WriteString("- Shape: `" + plan.Shape + "`\n\n")
	b.WriteString("## Entry points\n\n")
	if len(plan.EntryPoints) == 0 {
		b.WriteString("No entry point found; treat the repository as a library.\n")
	}
	for _, e := range plan.EntryPoints {
		b.WriteString("- `" + e.Kind + "` `" + e.Path + "`")
		if e.Name != "" {
			b.WriteString(" (" + e.Name + ")")
		}
		b.WriteString(" — " + e.Evidence + "\n")
	}
	b.WriteString("\n## Dependencies\n\n")
	if len(plan.Dependencies) == 0 {
		b.WriteString("No declared dependency found.\n")
	}
	for _, d := range plan.Dependencies {
		b.WriteString("- `" + d.Name + "` — " + d.Fit)
		if d.Crates != nil {
			b.WriteString(" -> `" + *d.Crates + "`")
		}
		if d.Note != "" {
			b.WriteString(". " + d.Note)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n## Port pieces\n\n")
	for _, p := range plan.Pieces {
		b.WriteString("- wave " + itoa(p.Wave) + ": `" + strings.Join(p.Units, "`, `") + "` (" + itoa(p.LOC) + " LOC)\n")
	}
	b.WriteString("\n## Decisions\n\n")
	for _, d := range plan.Decisions {
		b.WriteString("### " + d.ID + " — " + d.Topic + "\n\n")
		b.WriteString("Q: " + d.Question + "\n\n")
		b.WriteString("Recommended: " + d.Recommendation + "\n\n")
	}
	return b.String()
}

func containsString(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}
