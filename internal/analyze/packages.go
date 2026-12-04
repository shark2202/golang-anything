package analyze

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"golang-anything/internal/model"
	walkpkg "golang-anything/internal/walk"
)

// packageInfo 是一个源包：package.json、pyproject/setup、pom/Gradle 或
// Gemfile/gemspec 发现，没有清单时是仓库根目录。rust-anything 用清单给它
// 命名；这里只读取移植计划需要的名称、目录、源码根和依赖名。
type packageInfo struct {
	Name    string
	Dir     string
	SrcRoot string
	Deps    []string
	DevDeps []string
}

// discoverPackages 扫描仓库清单并按目录建立包。总是存在一个根包，所有
// 不在更具体包里的文件都归它。
func discoverPackages(root string, lang model.Lang) []packageInfo {
	byDir := map[string]*packageInfo{}
	_ = walkpkg.Walk(root, skipDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		dir := pathDir(rel)
		name := filepath.Base(rel)
		if !isManifestFor(lang, name) {
			return nil
		}
		pkg, ok := byDir[dir]
		if !ok {
			pkg = &packageInfo{
				Name: manifestDefaultName(root, dir, lang),
				Dir:  dir,
			}
			byDir[dir] = pkg
		}
		readManifest(filepath.Join(root, filepath.FromSlash(rel)), name, pkg)
		return nil
	})
	if _, ok := byDir[""]; !ok {
		byDir[""] = &packageInfo{Name: filepath.Base(root)}
	}
	var out []packageInfo
	for _, pkg := range byDir {
		pkg.SrcRoot = defaultSrcRoot(root, pkg.Dir, lang)
		if lang == model.Python {
			// requirements.txt 属于包目录，即使这个包没有 pyproject/setup
			// 清单（根包兜底时也要读）。-r/--requirement 相对本文件解析。
			req := filepath.Join(root, filepath.FromSlash(joinPath(pkg.Dir, "requirements.txt")))
			pkg.Deps = append(pkg.Deps, requirementsFrom(req, map[string]bool{})...)
			pkg.Deps = dedupeSorted(pkg.Deps)
			pkg.DevDeps = dedupeSorted(pkg.DevDeps)
		}
		out = append(out, *pkg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out
}

func pathDir(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[:i]
	}
	return ""
}

// DeclaredDependencies 是清单声明的运行时依赖，排除同一工作区里的其他包
// （一个包依赖另一个包时，它不是外部依赖）。whole-app 计划复用它。
func DeclaredDependencies(root string, lang model.Lang) []string {
	packages := discoverPackages(root, lang)
	workspace := map[string]bool{}
	for _, p := range packages {
		if p.Name != "" {
			workspace[p.Name] = true
		}
	}
	seen := map[string]bool{}
	for _, p := range packages {
		for _, dep := range p.Deps {
			if dep == "" || workspace[dep] {
				continue
			}
			seen[dep] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func isManifestFor(lang model.Lang, name string) bool {
	switch lang {
	case model.Ts:
		return name == "package.json"
	case model.Python:
		return name == "pyproject.toml" || name == "setup.py" || name == "setup.cfg" ||
			name == "environment.yml" || name == "environment.yaml"
	case model.Java, model.Kotlin:
		return name == "pom.xml" || name == "build.gradle" || name == "build.gradle.kts"
	case model.Ruby:
		return name == "Gemfile" || strings.HasSuffix(name, ".gemspec")
	case model.Csharp:
		return strings.HasSuffix(strings.ToLower(name), ".csproj")
	case model.Swift:
		return name == "Package.swift"
	}
	return false
}

func manifestDefaultName(root, dir string, lang model.Lang) string {
	if dir != "" {
		return dir
	}
	if base := filepath.Base(root); base != "" && base != "." {
		return base
	}
	return "root"
}

func defaultSrcRoot(root, dir string, lang model.Lang) string {
	join := func(rest string) string { return joinPath(dir, rest) }
	exists := func(rel string) bool {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		return err == nil && info.IsDir()
	}
	switch lang {
	case model.Java, model.Kotlin:
		if exists(join("src/main/java")) {
			return join("src/main/java")
		}
		if exists(join("src")) {
			return join("src")
		}
	case model.Ruby:
		if exists(join("lib")) {
			return join("lib")
		}
	case model.Csharp:
		// C# 源文件分布在项目目录下，没有固定的 src 子目录。
		return dir
	case model.Swift:
		if exists(join("Sources")) {
			return join("Sources")
		}
	default:
		if exists(join("src")) {
			return join("src")
		}
	}
	return dir
}

func readManifest(path, name string, pkg *packageInfo) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	text := string(data)
	switch name {
	case "package.json":
		readPackageJSON(text, pkg)
	case "pyproject.toml":
		readPyproject(text, filepath.Dir(path), pkg)
	case "setup.py":
		readSetupPy(text, filepath.Dir(path), pkg)
	case "setup.cfg":
		readSetupCfg(text, pkg)
		readSetupCfgExtras(text, pkg)
	case "environment.yml", "environment.yaml":
		readCondaEnvironment(text, pkg)
	case "pom.xml":
		readPom(text, pkg)
	case "build.gradle", "build.gradle.kts":
		readGradle(text, pkg, gradleCatalog(filepath.Dir(path)))
		if settings, err := os.ReadFile(filepath.Join(filepath.Dir(path), "settings.gradle")); err == nil {
			readGradleName(string(settings), pkg)
		}
		if settings, err := os.ReadFile(filepath.Join(filepath.Dir(path), "settings.gradle.kts")); err == nil {
			readGradleName(string(settings), pkg)
		}
	case "Gemfile":
		deps, dev := gemNames(text)
		pkg.Deps = append(pkg.Deps, deps...)
		pkg.DevDeps = append(pkg.DevDeps, dev...)
	default:
		if strings.HasSuffix(strings.ToLower(name), ".csproj") {
			readCsharpProject(path, text, pkg)
		} else if name == "Package.swift" {
			readSwiftPackage(text, pkg)
		} else if strings.HasSuffix(name, ".gemspec") {
			pkg.Name = strings.TrimSuffix(name, ".gemspec")
			deps, dev := gemNames(text)
			pkg.Deps = append(pkg.Deps, deps...)
			pkg.DevDeps = append(pkg.DevDeps, dev...)
		}
	}
}

// readCsharpProject 读取 .csproj：AssemblyName、运行时 PackageReference
// 与 ProjectReference。构建期工具包（Source Link、分析器、测试 SDK 等）和
// PrivateAssets="all" 的引用不算运行时依赖。
func readCsharpProject(path, text string, pkg *packageInfo) {
	text = stripXMLComments(text)
	stem := filepath.Base(path)
	stem = strings.TrimSuffix(stem, filepath.Ext(stem))
	if name := xmlElement(text, "AssemblyName"); name != "" {
		pkg.Name = name
	} else if stem != "" {
		pkg.Name = stem
	}
	for _, tag := range xmlTags(text, "PackageReference") {
		name := xmlAttr(tag, "Include")
		if name == "" || strings.Contains(tag, "Condition") {
			continue
		}
		if strings.EqualFold(xmlAttr(tag, "PrivateAssets"), "all") || csharpBuildOnly(name) {
			continue
		}
		if csharpTestPackage(name) {
			pkg.DevDeps = append(pkg.DevDeps, name)
			continue
		}
		pkg.Deps = append(pkg.Deps, name)
	}
}

func stripXMLComments(text string) string {
	for {
		start := strings.Index(text, "<!--")
		if start < 0 {
			return text
		}
		end := strings.Index(text[start+4:], "-->")
		if end < 0 {
			return text[:start]
		}
		text = text[:start] + text[start+4+end+3:]
	}
}

// xmlTags 返回每个 <tag>...</tag> 或 <tag .../> 的开标签文本（含属性），
// 边解析边跳过注释（调用前已去掉）。
func xmlTags(text, tag string) []string {
	var out []string
	for {
		start := strings.Index(text, "<"+tag)
		if start < 0 {
			return out
		}
		rest := text[start+len(tag)+1:]
		if rest == "" {
			return out
		}
		// `<PackageReferenceUpdate` 不是 `<PackageReference`。
		if c := rest[0]; c != ' ' && c != '\t' && c != '\r' && c != '\n' && c != '>' && c != '/' {
			text = rest
			continue
		}
		text = text[start:]
		end := strings.Index(text, ">")
		if end < 0 {
			return out
		}
		out = append(out, text[:end+1])
		text = text[end+1:]
	}
}

func xmlAttr(tag, name string) string {
	for _, marker := range []string{name + `="`, name + `='`} {
		if i := strings.Index(tag, marker); i >= 0 {
			quote := marker[len(marker)-1]
			rest := tag[i+len(marker):]
			if j := strings.IndexByte(rest, quote); j >= 0 {
				return strings.TrimSpace(rest[:j])
			}
		}
	}
	return ""
}

func xmlElement(text, tag string) string {
	open := "<" + tag + ">"
	start := strings.Index(text, open)
	if start < 0 {
		return ""
	}
	rest := text[start+len(open):]
	end := strings.Index(rest, "</"+tag+">")
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:end])
}

func csharpTestPackage(name string) bool {
	for _, p := range []string{"xunit", "nunit", "mstest.testframework", "microsoft.net.test.sdk"} {
		if strings.HasPrefix(strings.ToLower(name), p) {
			return true
		}
	}
	return false
}

func csharpBuildOnly(name string) bool {
	lower := strings.ToLower(name)
	for _, p := range []string{
		"microsoft.sourcelink.", "microsoft.netframework.referenceassemblies",
		"microsoft.netcore.app.ref", "microsoft.aspnetcore.app.ref",
		"microsoft.codeanalysis.netanalyzers", "microsoft.codeanalysis.publicapianalyzers",
		"microsoft.codeanalysis.bannedapianalyzers", "stylecop.analyzers",
		"nerdbank.gitversioning", "minver", "coverlet.", "roslynator.",
		"sonaranalyzer.", "microsoft.build.", "netstandard.library",
	} {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

var swiftPackageNameRe = regexp.MustCompile(`name\s*:\s*"([^"]+)"`)
var swiftPackageURLRe = regexp.MustCompile(`\.package\s*\(\s*(?:name\s*:\s*"[^"]+"\s*,\s*)?url\s*:\s*"([^"]+)"`)

func readSwiftPackage(text string, pkg *packageInfo) {
	if m := swiftPackageNameRe.FindStringSubmatch(text); len(m) > 1 && pkg.Name == "" {
		pkg.Name = m[1]
	}
	for _, m := range swiftPackageURLRe.FindAllStringSubmatch(text, -1) {
		url := strings.TrimSuffix(m[1], "/")
		name := url[strings.LastIndex(url, "/")+1:]
		name = strings.TrimSuffix(name, ".git")
		if name != "" {
			pkg.Deps = append(pkg.Deps, name)
		}
	}
}

func readPackageJSON(text string, pkg *packageInfo) {
	var doc map[string]any
	if json.Unmarshal([]byte(text), &doc) != nil {
		return
	}
	if name, ok := doc["name"].(string); ok && name != "" {
		pkg.Name = name
	} else if pkg.Dir == "" {
		// rust-anything 的 read_package 在 package.json 没有 name 时用 "root"。
		pkg.Name = "root"
	} else {
		pkg.Name = pkg.Dir
	}
	for _, field := range []string{"dependencies", "peerDependencies", "optionalDependencies"} {
		if deps, ok := doc[field].(map[string]any); ok {
			for name := range deps {
				pkg.Deps = append(pkg.Deps, name)
			}
		}
	}
	if deps, ok := doc["devDependencies"].(map[string]any); ok {
		for name := range deps {
			pkg.DevDeps = append(pkg.DevDeps, name)
		}
	}
	sort.Strings(pkg.Deps)
	sort.Strings(pkg.DevDeps)
}

var pyNameRe = regexp.MustCompile(`(?m)^\s*name\s*=\s*["']([^"']+)["']`)

// attrRequirements statically reads a setuptools `attr = "module.NAME"`
// dynamic dependency: the named module is read as source and its top-level
// `NAME = [...]` literal is used. Nothing is imported or executed.
func attrRequirements(dir, attr string) []string {
	if dir == "" {
		return nil
	}
	dot := strings.LastIndexByte(attr, '.')
	if dot <= 0 || dot == len(attr)-1 {
		return nil
	}
	module, name := attr[:dot], attr[dot+1:]
	base := strings.ReplaceAll(module, ".", "/")
	candidates := []string{
		filepath.Join(dir, filepath.FromSlash(base+".py")),
		filepath.Join(dir, filepath.FromSlash(base+"/__init__.py")),
		filepath.Join(dir, "src", filepath.FromSlash(base+".py")),
		filepath.Join(dir, "src", filepath.FromSlash(base+"/__init__.py")),
	}
	assign := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(name) + `\s*(?::[^=\n]+)?=\s*[\[(]`)
	for _, file := range candidates {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		code := withoutHashComments(string(data))
		for _, loc := range assign.FindAllStringIndex(code, -1) {
			if body, _, ok := pythonBracketBody(code, loc[1]-1); ok {
				return setupListItems(body)
			}
		}
	}
	return nil
}

// pythonStringLiterals reads Python string literals in a source fragment,
// keeping the opposite quote and escaped quotes inside the value. A marker
// such as `"pywin32; sys_platform == 'win32'"` therefore stays one literal.
func pythonStringLiterals(code string) []string {
	var out []string
	for i := 0; i < len(code); {
		c := code[i]
		if c != '\'' && c != '"' {
			i++
			continue
		}
		quote := c
		i++
		var b strings.Builder
		for i < len(code) {
			if code[i] == '\\' && i+1 < len(code) {
				b.WriteByte(code[i+1])
				i += 2
				continue
			}
			if code[i] == quote {
				i++
				break
			}
			b.WriteByte(code[i])
			i++
		}
		out = append(out, b.String())
	}
	return out
}

// setupListItems reads the quoted requirements in a Python list literal body.
func setupListItems(body string) []string {
	var out []string
	for _, spec := range pythonStringLiterals(body) {
		if dep := requirementName(spec); dep != "" {
			out = append(out, dep)
		}
	}
	return out
}

func readSetupPy(text, dir string, pkg *packageInfo) {
	if m := pyNameRe.FindStringSubmatch(text); len(m) == 2 && m[1] != "" {
		pkg.Name = normalizedPythonName(m[1])
	}
	code := withoutHashComments(text)
	// setup.py 常常先写变量再传给 setup()：`REQS = [...]` 后
	// `install_requires=REQS`。读取字面量列表/字典变量，不执行代码。
	lists := map[string][]string{}
	for _, m := range regexp.MustCompile(`(?m)^\s*([A-Za-z_]\w*)\s*=\s*\[`).FindAllStringSubmatchIndex(code, -1) {
		if body, _, ok := pythonBracketBody(code, m[1]-1); ok {
			name := code[m[2]:m[3]]
			lists[name] = append(lists[name], setupListItems(body)...)
		}
	}
	dicts := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^\s*([A-Za-z_]\w*)\s*=\s*\{`).FindAllStringSubmatchIndex(code, -1) {
		if body, _, ok := pythonBracketBody(code, m[1]-1); ok {
			dicts[code[m[2]:m[3]]] = body
		}
	}
	// `REQS = open("requirements.txt").read().splitlines()` is a common
	// static form; the file is read, the expression is not evaluated.
	fileVars := map[string][]string{}
	if dir != "" {
		for _, m := range regexp.MustCompile(`(?m)^\s*([A-Za-z_]\w*)\s*=\s*(?:open|io\.open)\(\s*["']([^"']+)["'][^)]*\)\s*\.\s*read\(\)\s*\.\s*splitlines\(\)`).FindAllStringSubmatch(code, -1) {
			fileVars[m[1]] = append(fileVars[m[1]], requirementsFrom(filepath.Join(dir, filepath.FromSlash(m[2])), map[string]bool{})...)
		}
	}
	// `install_requires=read_requirements("requirements.txt")` 是静态可读的
	// 常见动态形式；其它函数调用或表达式不执行。
	if dir != "" {
		for _, m := range regexp.MustCompile(`install_requires\s*=\s*[A-Za-z_]\w*\s*\(\s*["']([^"']+)["']`).FindAllStringSubmatch(code, -1) {
			pkg.Deps = append(pkg.Deps, requirementsFrom(filepath.Join(dir, filepath.FromSlash(m[1])), map[string]bool{})...)
		}
	}
	// 每个 setup() 关键字参数：列表字面量、变量名或字典字面量/变量。
	argRe := regexp.MustCompile(`\b(install_requires|extras_require|tests_require|setup_requires)\s*=\s*`)
	for _, m := range argRe.FindAllStringSubmatchIndex(code, -1) {
		key := code[m[2]:m[3]]
		pos := m[1]
		target := &pkg.Deps
		if key != "install_requires" {
			target = &pkg.DevDeps
		}
		if pos < len(code) && code[pos] == '[' {
			if body, _, ok := pythonBracketBody(code, pos); ok {
				*target = append(*target, setupListItems(body)...)
			}
			continue
		}
		if pos < len(code) && code[pos] == '{' {
			if body, _, ok := pythonBracketBody(code, pos); ok {
				pkg.DevDeps = append(pkg.DevDeps, extrasRequirements(body)...)
			}
			continue
		}
		if w := regexp.MustCompile(`^[A-Za-z_]\w*`).FindString(code[pos:]); w != "" {
			if key == "extras_require" {
				pkg.DevDeps = append(pkg.DevDeps, extrasRequirements(dicts[w])...)
			} else {
				*target = append(*target, lists[w]...)
				*target = append(*target, fileVars[w]...)
			}
		}
	}
	pkg.Deps = dedupeSorted(pkg.Deps)
	pkg.DevDeps = dedupeSorted(pkg.DevDeps)
}

// extrasRequirements reads the optional-dependency groups in a Python dict
// literal body: `"dev": ["pytest"], ...`.
func extrasRequirements(body string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`["'][^"']*["']\s*:\s*\[`).FindAllStringIndex(body, -1) {
		if inner, _, ok := pythonBracketBody(body, m[1]-1); ok {
			out = append(out, setupListItems(inner)...)
		}
	}
	return out
}

// pythonBracketBody returns the contents of the `[`, `{` or `(` at open,
// respecting quoted strings, so a requirement's `[extras]` does not end an
// array.
func pythonBracketBody(code string, open int) (string, int, bool) {
	if open < 0 || open >= len(code) || (code[open] != '[' && code[open] != '{' && code[open] != '(') {
		return "", open, false
	}
	stack := []byte{code[open]}
	var quote byte
	esc := false
	for i := open + 1; i < len(code); i++ {
		c := code[i]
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
		case '[', '{', '(':
			stack = append(stack, c)
		case ']':
			if len(stack) > 0 && stack[len(stack)-1] == '[' {
				stack = stack[:len(stack)-1]
			}
		case '}':
			if len(stack) > 0 && stack[len(stack)-1] == '{' {
				stack = stack[:len(stack)-1]
			}
		case ')':
			if len(stack) > 0 && stack[len(stack)-1] == '(' {
				stack = stack[:len(stack)-1]
			}
		}
		if len(stack) == 0 {
			return code[open+1 : i], i + 1, true
		}
	}
	return "", open, false
}

// withoutHashComments strips Python `#` comments without touching strings.
func withoutHashComments(text string) string {
	var b strings.Builder
	var quote byte
	esc := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quote != 0 {
			b.WriteByte(c)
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
			b.WriteByte(c)
		case '#':
			for i < len(text) && text[i] != '\n' {
				i++
			}
			if i < len(text) {
				b.WriteByte('\n')
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func readSetupCfg(text string, pkg *packageInfo) {
	section := ""
	inRequires := false
	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "[") {
			section = strings.Trim(trimmed, "[]")
			inRequires = false
			continue
		}
		indented := len(raw) > 0 && (raw[0] == ' ' || raw[0] == '\t')
		if section == "metadata" {
			if name, value, ok := strings.Cut(trimmed, "="); ok && strings.TrimSpace(name) == "name" {
				pkg.Name = normalizedPythonName(strings.TrimSpace(value))
			}
		}
		if section != "options" {
			continue
		}
		if !inRequires {
			if name, value, ok := strings.Cut(trimmed, "="); ok && strings.TrimSpace(name) == "install_requires" {
				// `install_requires = requests>=2` on one line declares one
				// requirement; an empty value starts the multi-line block.
				if dep := requirementName(strings.TrimSpace(value)); dep != "" {
					pkg.Deps = append(pkg.Deps, dep)
				} else if strings.TrimSpace(value) == "" {
					inRequires = true
				}
			}
			continue
		}
		if indented {
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			// `requests>=2` 里的 `=` 是版本约束，不是新的键。
			if dep := requirementName(trimmed); dep != "" {
				pkg.Deps = append(pkg.Deps, dep)
			}
			continue
		}
		inRequires = false
	}
	pkg.Deps = dedupeSorted(pkg.Deps)
}

// readSetupCfgExtras reads setup.cfg's `[options.extras_require]` groups
// (optional dependencies): `dev = pytest` or an indented requirement list.
func readSetupCfgExtras(text string, pkg *packageInfo) {
	section := ""
	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "[") {
			section = strings.Trim(trimmed, "[]")
			continue
		}
		if section != "options.extras_require" || trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indented := len(raw) > 0 && (raw[0] == ' ' || raw[0] == '\t')
		if !indented {
			if _, value, ok := strings.Cut(trimmed, "="); ok {
				if dep := requirementName(strings.TrimSpace(value)); dep != "" {
					pkg.DevDeps = append(pkg.DevDeps, dep)
				}
			}
			continue
		}
		if dep := requirementName(trimmed); dep != "" {
			pkg.DevDeps = append(pkg.DevDeps, dep)
		}
	}
	pkg.DevDeps = dedupeSorted(pkg.DevDeps)
}

func readPom(text string, pkg *packageInfo) {
	withoutComments := regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(text, "")
	props := pomProperties(withoutComments)
	if m := regexp.MustCompile(`(?s)<artifactId>\s*([^<]+?)\s*</artifactId>`).FindStringSubmatch(withoutComments); len(m) == 2 {
		pkg.Name = strings.TrimSpace(m[1])
		props["project.artifactId"] = pkg.Name
	}
	if m := regexp.MustCompile(`(?s)<groupId>\s*([^<]+?)\s*</groupId>`).FindStringSubmatch(withoutComments); len(m) == 2 {
		props["project.groupId"] = strings.TrimSpace(m[1])
	}
	blocks := regexp.MustCompile(`(?s)<dependency>(.*?)</dependency>`).FindAllStringSubmatch(withoutComments, -1)
	for _, block := range blocks {
		group := resolvePom(xmlTag(block[1], "groupId"), props)
		artifact := resolvePom(xmlTag(block[1], "artifactId"), props)
		if group == "" || artifact == "" {
			continue
		}
		name := group + ":" + artifact
		if xmlTag(block[1], "scope") == "test" {
			pkg.DevDeps = append(pkg.DevDeps, name)
		} else {
			pkg.Deps = append(pkg.Deps, name)
		}
	}
	pkg.Deps = dedupeSorted(pkg.Deps)
	pkg.DevDeps = dedupeSorted(pkg.DevDeps)
}

// pomProperties reads the `<properties>` names a pom defines, so dependency
// coordinates written as `${gson.version}` or `${project.groupId}` resolve.
func pomProperties(text string) map[string]string {
	out := map[string]string{}
	m := regexp.MustCompile(`(?s)<properties>(.*?)</properties>`).FindStringSubmatch(text)
	if len(m) != 2 {
		return out
	}
	for _, tag := range regexp.MustCompile(`(?s)<([A-Za-z0-9_.-]+)>\s*([^<]*?)\s*</[A-Za-z0-9_.-]+>`).FindAllStringSubmatch(m[1], -1) {
		out[tag[1]] = tag[2]
	}
	return out
}

func xmlTag(block, tag string) string {
	re := regexp.MustCompile(`(?s)<` + tag + `>\s*([^<]+?)\s*</` + tag + `>`)
	m := re.FindStringSubmatch(block)
	if len(m) != 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}

var pomPropertyRe = regexp.MustCompile(`\$\{([^}]+)\}`) // resolvePom substitutes `${name}` from props; an unknown name stays as written.
func resolvePom(value string, props map[string]string) string {
	return pomPropertyRe.ReplaceAllStringFunc(value, func(m string) string {
		name := m[2 : len(m)-1]
		if v, ok := props[name]; ok {
			return v
		}
		return m
	})
}

var gradleDepRe = regexp.MustCompile(`\b(implementation|api|compile|compileOnly|runtimeOnly|testImplementation|testCompile|testRuntimeOnly|androidTestImplementation)\s*\(?\s*['"]([^:'"\s]+:[^:'"\s]+)`)
var gradleAddRe = regexp.MustCompile(`\badd\s*\(\s*["'](implementation|api|compile|compileOnly|runtimeOnly|testImplementation|testCompile|testRuntimeOnly|androidTestImplementation)["']\s*,\s*["']([^"']+)["']`)
var gradleGroupNameRe = regexp.MustCompile(`\b(implementation|api|compile|compileOnly|runtimeOnly|testImplementation|testCompile|testRuntimeOnly|androidTestImplementation)\s*\(\s*(?:group\s*[:=]\s*["']([^"']+)["']\s*,\s*name\s*[:=]\s*["']([^"']+)["']|name\s*[:=]\s*["']([^"']+)["']\s*,\s*group\s*[:=]\s*["']([^"']+)["'])`)
var gradleCatalogRefRe = regexp.MustCompile(`\b(implementation|api|compile|compileOnly|runtimeOnly|testImplementation|testCompile|testRuntimeOnly|androidTestImplementation)\s*\(\s*(?:platform|enforcedPlatform)?\s*\(?\s*(libs\.[A-Za-z0-9_.]+)`)
var gradlePluginAliasRe = regexp.MustCompile(`\balias\s*\(\s*(libs\.plugins\.[A-Za-z0-9_.]+)\s*\)`)

func readGradle(text string, pkg *packageInfo, catalog gradleVersionCatalog) {
	code := withoutSlashComments(text)
	add := func(config, coord string) {
		coord = coordinate(coord)
		if coord == "" {
			return
		}
		if strings.HasPrefix(config, "test") || strings.HasPrefix(config, "androidTest") {
			pkg.DevDeps = append(pkg.DevDeps, coord)
		} else {
			pkg.Deps = append(pkg.Deps, coord)
		}
	}
	for _, m := range gradleDepRe.FindAllStringSubmatch(code, -1) {
		add(m[1], m[2])
	}
	for _, m := range gradleAddRe.FindAllStringSubmatch(code, -1) {
		add(m[1], m[2])
	}
	for _, m := range gradleGroupNameRe.FindAllStringSubmatch(code, -1) {
		if m[2] != "" {
			add(m[1], m[2]+":"+m[3])
		} else {
			add(m[1], m[5]+":"+m[4])
		}
	}
	for _, m := range gradleCatalogRefRe.FindAllStringSubmatch(code, -1) {
		for _, coord := range catalog.lookup(m[2]) {
			add(m[1], coord)
		}
	}
	// plugins { alias(libs.plugins.kotlin) } applies a build plugin. Plugins
	// are build-time rather than runtime dependencies, so they join DevDeps.
	for _, m := range gradlePluginAliasRe.FindAllStringSubmatch(code, -1) {
		if id := catalog.plugin(m[1]); id != "" {
			pkg.DevDeps = append(pkg.DevDeps, id)
		}
	}
	pkg.Deps = dedupeSorted(pkg.Deps)
	pkg.DevDeps = dedupeSorted(pkg.DevDeps)
}

// coordinate keeps `group:artifact` from a Maven coordinate, dropping a version.
func coordinate(s string) string {
	parts := strings.Split(s, ":")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return parts[0] + ":" + parts[1]
}

// gradleVersionCatalog is the subset of gradle/libs.versions.toml that names
// dependencies: libraries, bundles of libraries, and plugin ids.
type gradleVersionCatalog struct {
	libraries map[string]string
	bundles   map[string][]string
	plugins   map[string]string
}

// lookup resolves a `libs.foo.bar` accessor. Accessors join alias segments
// with `-` (`foo.bar` -> `foo-bar`). A bundle prefix expands to every library
// it lists, so one `implementation(libs.bundles.x)` can add several deps.
func (c gradleVersionCatalog) lookup(ref string) []string {
	alias := strings.TrimPrefix(ref, "libs.")
	if strings.HasPrefix(alias, "plugins.") {
		return nil // a plugin id is not a library coordinate
	}
	if strings.HasPrefix(alias, "bundles.") {
		if names, ok := bundleValue(c.bundles, strings.TrimPrefix(alias, "bundles.")); ok {
			var out []string
			for _, name := range names {
				if coord, ok := catalogValue(c.libraries, name); ok {
					out = append(out, coord)
				}
			}
			return out
		}
		return nil
	}
	if coord, ok := catalogValue(c.libraries, alias); ok {
		return []string{coord}
	}
	return nil
}

// plugin resolves a `libs.plugins.foo` accessor to a plugin id.
func (c gradleVersionCatalog) plugin(ref string) string {
	alias := strings.TrimPrefix(strings.TrimPrefix(ref, "libs."), "plugins.")
	if id, ok := catalogValue(c.plugins, alias); ok {
		return id
	}
	return ""
}

func catalogValue(values map[string]string, alias string) (string, bool) {
	if value, ok := values[alias]; ok {
		return value, true
	}
	if value, ok := values[strings.ReplaceAll(alias, ".", "-")]; ok {
		return value, true
	}
	value, ok := values[strings.ReplaceAll(alias, "-", ".")]
	return value, ok
}

func bundleValue(values map[string][]string, alias string) ([]string, bool) {
	if value, ok := values[alias]; ok {
		return value, true
	}
	if value, ok := values[strings.ReplaceAll(alias, ".", "-")]; ok {
		return value, true
	}
	value, ok := values[strings.ReplaceAll(alias, "-", ".")]
	return value, ok
}

// gradleCatalog reads gradle/libs.versions.toml or libs.versions.toml near a
// build file, walking up a few folders (a module's build file uses the root
// catalog).
func gradleCatalog(dir string) gradleVersionCatalog {
	for depth := 0; depth < 6; depth++ {
		for _, rel := range []string{"gradle/libs.versions.toml", "libs.versions.toml"} {
			if data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); err == nil {
				return parseGradleCatalog(string(data))
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return gradleVersionCatalog{}
}

// withoutSlashComments 清空 `//` 与 `/* ... */` 注释，但保留字符串里的
// `META-INF/*` 这类通配符（rust-anything 的 syntax::without_slash_comments）。
func withoutSlashComments(text string) string {
	var b strings.Builder
	var quote byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(text) {
				i++
				b.WriteByte(text[i])
				continue
			}
			if c == quote || c == '\n' {
				quote = 0
			}
			continue
		}
		switch {
		case c == '"' || c == '\'':
			quote = c
			b.WriteByte(c)
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			i += 2
			for i+1 < len(text) && !(text[i] == '*' && text[i+1] == '/') {
				i++
			}
			i++
			b.WriteByte(' ')
		case c == '/' && i+1 < len(text) && text[i+1] == '/':
			for i < len(text) && text[i] != '\n' {
				i++
			}
			if i < len(text) {
				b.WriteByte('\n')
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

var gradleNameRe = regexp.MustCompile(`(?m)^\s*rootProject\.name\s*=\s*["']([^"']+)["']`)

func readGradleName(text string, pkg *packageInfo) {
	if m := gradleNameRe.FindStringSubmatch(text); len(m) == 2 {
		pkg.Name = m[1]
	}
}

var gemRe = regexp.MustCompile(`^gem\s*\(?\s*["']([^"']+)["']`)
var gemspecRe = regexp.MustCompile(`\badd_(runtime_|development_)?dependency\s*\(?\s*["']([^"']+)["']`)

// gemNames 读取 Gemfile/gemspec 的依赖。`group` 块里的 gem 和
// `add_development_dependency` 是开发依赖；块可以嵌套（platform ... do），
// 组在自己的 end 结束，而不是第一个 end。
func gemNames(text string) (deps, dev []string) {
	depth := 0
	groupAt := -1
	for _, raw := range strings.Split(text, "\n") {
		t := strings.TrimSpace(raw)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if strings.HasPrefix(t, "group ") {
			groupAt = depth
		}
		if opensRubyBlock(t) {
			depth++
		}
		if t == "end" || strings.HasPrefix(t, "end ") {
			depth--
			if depth < 0 {
				depth = 0
			}
			if groupAt >= 0 && depth <= groupAt {
				groupAt = -1
			}
		}
		if m := gemRe.FindStringSubmatch(t); len(m) == 2 {
			if groupAt >= 0 {
				dev = append(dev, m[1])
			} else {
				deps = append(deps, m[1])
			}
		}
		if m := gemspecRe.FindStringSubmatch(t); len(m) == 3 {
			if m[1] == "development_" {
				dev = append(dev, m[2])
			} else {
				deps = append(deps, m[2])
			}
		}
	}
	return deps, dev
}

func opensRubyBlock(line string) bool {
	if strings.HasSuffix(line, " do") || strings.Contains(line, " do |") {
		return true
	}
	for _, kw := range []string{"if ", "unless ", "while ", "until ", "case "} {
		if strings.HasPrefix(line, kw) {
			return true
		}
	}
	return false
}

// pythonLower is Python's full Unicode lowercasing, which PEP 503 name
// normalization inherits: unlike strings.ToLower it maps "İ" to "i̇" and
// "ẞ" to "ß", and applies Greek final-sigma rules.
var pythonLower = cases.Lower(language.Und)

func normalizedPythonName(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	return pythonLower.String(strings.Join(parts, "-"))
}

var requirementRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*`)

// requirementName 返回 requirements 行指向的发行版名；VCS 检出、归档 URL
// 和本地文件（`git+https://...`、`./vendor/foo.whl`）不是注册表里的包，
// 返回空串。名称后面的 `[extras]`、版本约束、marker 和注释都允许。
func requirementName(spec string) string {
	spec = strings.TrimSpace(spec)
	name := requirementRe.FindString(spec)
	if name == "" {
		return ""
	}
	rest := strings.TrimSpace(spec[len(name):])
	if rest != "" && !strings.ContainsRune("[(=<>!~;,@#", rune(rest[0])) {
		return ""
	}
	return normalizedPythonName(name)
}

// requirementsFrom 读取 requirements 文件及 -r/--requirement 引用；同一
// 文件只读一次，循环会停下。引用相对声明它的文件所在目录解析。
func requirementsFrom(file string, seen map[string]bool) []string {
	key, err := filepath.EvalSymlinks(file)
	if err != nil {
		key, err = filepath.Abs(file)
		if err != nil {
			key = file
		}
	}
	if seen[key] {
		return nil
	}
	seen[key] = true
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	dir := filepath.Dir(file)
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := cutAnyPrefix(line, "--requirement", "-r"); ok {
			include := strings.TrimLeft(rest, "= \t")
			if include != "" {
				out = append(out, requirementsFrom(filepath.Join(dir, include), seen)...)
			}
			continue
		}
		if strings.HasPrefix(line, "-") {
			continue
		}
		if dep := requirementName(line); dep != "" {
			out = append(out, dep)
		}
	}
	return out
}

func cutAnyPrefix(s string, prefixes ...string) (string, bool) {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return s[len(p):], true
		}
	}
	return "", false
}

func dedupeSorted(items []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}
