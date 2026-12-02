// Package pyparse 无需导入即可读取 Python 模块的导出函数。它
// 理解顶层 `def`/`async def`、注解、默认值和少量风险。
package pyparse

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang-anything/internal/model"
	riskpkg "golang-anything/internal/risks"
	"golang-anything/internal/tsparse"
)

// Parse 读取一个 Python 源文件。relPath 相对仓库根目录。
//
// 顶层函数、参数/返回类型、默认值和生成器标记来自 tree-sitter AST。旧的行
// 扫描器只作为解析失败时的隔离回退（parseLegacy），风险扫描保持原样。
func Parse(relPath string, src []byte) model.Unit {
	unit := pythonUnit(relPath, src)
	file, err := tsparse.Parse(tsparse.Python, src)
	if err != nil {
		return parseLegacy(relPath, src)
	}
	defer file.Close()
	if file.HasError() {
		return parseLegacy(relPath, src)
	}
	parsed := file.Python()
	all := make(map[string]bool, len(parsed.All))
	for _, name := range parsed.All {
		all[name] = true
	}
	seen := map[string]bool{}
	for _, decl := range parsed.Funcs {
		if decl.Name == "" || seen[decl.Name] {
			continue
		}
		seen[decl.Name] = true
		if !pythonExported(decl.Name, parsed.HasAll, all) {
			continue
		}
		unit.Funcs = append(unit.Funcs, pythonFunc(decl, unit.Module))
	}
	var classes []tsparse.PyClass
	for _, class := range file.PythonClasses() {
		if class.Name == "" || !pythonExported(class.Name, parsed.HasAll, all) {
			continue
		}
		classes = append(classes, class)
	}
	unit.Classes = pythonClasses(classes, unit.Module)
	model.LinkClasses(unit.Classes, unit.Funcs)
	finishPython(&unit, src)
	return unit
}

func pythonUnit(relPath string, src []byte) model.Unit {
	lines := strings.Split(normalizePython(src), "\n")
	return model.Unit{
		Lang:    model.Python,
		Path:    relPath,
		Module:  ModulePath(relPath),
		Package: model.PackageName(relPath),
		Lines:   len(lines),
		Text:    string(src),
	}
}

func normalizePython(src []byte) string {
	return strings.ReplaceAll(string(src), "\r\n", "\n")
}

// pythonExported applies `__all__` and the leading-underscore rule.
func pythonExported(name string, hasAll bool, all map[string]bool) bool {
	if strings.HasPrefix(name, "_") {
		return false
	}
	if hasAll {
		return all[name]
	}
	return true
}

// pythonFunc maps a tree-sitter declaration to the dialect. Kept-reason
// precedence matches the old line scanner: variadic/keyword-only first, then
// async/generator, then decorators.
func pythonFunc(decl tsparse.Func, module string) model.Func {
	fn := model.Func{
		Name:     decl.Name,
		GoName:   model.GoName(decl.Name),
		Fallible: true,
		Static:   true,
		Receiver: module,
		Line:     decl.Line,
		Calls:    decl.Calls,
	}
	variadic, keywordOnly := false, false
	for _, p := range decl.Params {
		if p.KeywordOnly {
			keywordOnly = true
			continue
		}
		if p.This || p.Name == "" || p.Name == "self" || p.Name == "cls" {
			continue
		}
		variadic = variadic || p.Variadic
		var t model.Type
		switch {
		case p.HasType:
			t = model.ParsePyType(p.Type)
		case p.HasDefault:
			t = inferDefault(p.Default)
		default:
			t = model.Type{Kind: model.Any}
		}
		param := model.Param{Name: p.Name, Type: t, HasDefault: p.HasDefault, Variadic: p.Variadic}
		if p.HasDefault {
			param.Default = defaultLiteral(p.Default)
		}
		fn.Params = append(fn.Params, param)
	}
	switch {
	case variadic:
		fn.Kept = "可变参数"
	case keywordOnly:
		fn.Kept = "仅关键字参数"
	}
	fn.Async = decl.Async
	fn.Generator = decl.Generator
	if decl.Async && decl.Generator {
		fn.Kept = "异步生成器"
	}
	for _, d := range decl.Decorators {
		switch {
		case strings.Contains(d, "overload"):
			fn.Kept = "重载签名"
		case strings.Contains(d, "属性"):
			fn.Kept = "属性"
		}
	}
	switch {
	case fn.Generator:
		yield, unsupported := pythonYieldType(decl.Return)
		if unsupported != "" {
			fn.Kept = unsupported
			break
		}
		fn.Results = []model.Type{{Kind: model.Stream, Elem: &yield}}
	case fn.Async:
		if !decl.HasReturn || decl.Return == "None" || decl.Return == "" {
			fn.Results = []model.Type{{Kind: model.Any}}
		} else {
			fn.Results = []model.Type{model.ParsePyType(decl.Return)}
		}
	case !decl.HasReturn:
		fn.Results = []model.Type{{Kind: model.Any}}
	case decl.Return == "None" || decl.Return == "":
		fn.Results = nil
	default:
		fn.Results = []model.Type{model.ParsePyType(decl.Return)}
	}
	inferPythonParams(&fn, strings.Split(decl.Body, "\n"))
	return fn
}

// pythonYieldType 从生成器的返回注解取元素类型。没有注解或注解不是
// 迭代器形状时用 Any；AsyncIterator/AsyncGenerator 表示异步生成器，
// 当前回桥不支持。
func pythonYieldType(annotation string) (model.Type, string) {
	s := strings.TrimSpace(strings.Trim(annotation, `"'`))
	s = strings.TrimPrefix(s, "typing.")
	s = strings.TrimPrefix(s, "collections.abc.")
	name, args := model.SplitPyGeneric(s)
	switch name {
	case "":
		return model.Type{Kind: model.Any}, ""
	case "AsyncIterator", "AsyncIterable", "AsyncGenerator":
		return model.Type{}, "异步生成器"
	case "Iterator", "Iterable", "Generator", "Collection", "Sequence", "MutableSequence":
		if len(args) == 0 {
			return model.Type{Kind: model.Any}, ""
		}
		return model.ParsePyType(args[0]), ""
	}
	return model.Type{Kind: model.Any}, ""
}

// finishPython adds the risks whose scanning does not depend on declaration
// discovery.
func finishPython(unit *model.Unit, src []byte) {
	lines := strings.Split(normalizePython(src), "\n")
	masked, raw := pyLexLines(lines)
	unit.Risks = risks(masked, raw)
	if bare := bareParamFunctions(masked); len(bare) > 0 {
		unit.Risks = mergeLineRisk(unit.Risks, "动态类型", "medium", bare)
	}
	if compiled := PythonCompiled(string(src)); len(compiled) > 0 {
		hitLines := make([]int, 0, len(compiled))
		for _, c := range compiled {
			hitLines = append(hitLines, c.Line)
		}
		unit.Risks = append(unit.Risks, model.Risk{
			Title: "已编译（numba、Cython、JAX）", Severity: "medium",
			Line: compiled[0].Line, Count: len(compiled), Lines: hitLines,
		})
	}
}

// parseLegacy is the pre-tree-sitter line scanner. It runs only when the
// grammar reports an error, where recovered AST nodes cannot be trusted to
// match the exported-function contract.
func parseLegacy(relPath string, src []byte) model.Unit {
	lines := strings.Split(normalizePython(src), "\n")
	unit := pythonUnit(relPath, src)
	all := collectAll(lines)
	var decorators []string
	seen := map[string]bool{}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(stripComment(line))
		if trimmed == "" {
			continue
		}
		if indent(line) == 0 && strings.HasPrefix(trimmed, "@") {
			decorators = append(decorators, trimmed)
			continue
		}
		if indent(line) != 0 || !isDef(trimmed) {
			decorators = nil
			continue
		}
		async := strings.HasPrefix(trimmed, "async ")
		sig, endLine, ok := scanDef(lines, i)
		if !ok {
			decorators = nil
			continue
		}
		fn := parseDef(sig, async, i+1)
		fn.Receiver = unit.Module
		fn.Static = true
		body := bodyLines(lines, endLine)
		generator := hasYield(body)
		fn.Async = async
		fn.Generator = generator
		switch {
		case async && generator:
			fn.Kept = "异步生成器"
		case generator:
			annotation := ""
			if _, tail, ok := strings.Cut(sig, "->"); ok {
				annotation = strings.TrimSpace(tail)
			}
			yield, unsupported := pythonYieldType(annotation)
			if unsupported != "" {
				fn.Kept = unsupported
			} else {
				fn.Results = []model.Type{{Kind: model.Stream, Elem: &yield}}
			}
		case async:
			if len(fn.Results) == 0 {
				fn.Results = []model.Type{{Kind: model.Any}}
			}
		}
		for _, d := range decorators {
			switch {
			case strings.Contains(d, "overload"):
				fn.Kept = "重载签名"
			case strings.Contains(d, "属性"):
				fn.Kept = "属性"
			}
		}
		if fn.Name == "" || seen[fn.Name] {
			decorators = nil
			continue
		}
		seen[fn.Name] = true
		if !exported(fn.Name, all) {
			decorators = nil
			continue
		}
		inferPythonParams(&fn, body)
		unit.Funcs = append(unit.Funcs, fn)
		decorators = nil
		i = endLine
	}
	finishPython(&unit, src)
	return unit
}

// ModulePath 把仓库相对的 Python 路径转换为点分模块路径。
func ModulePath(relPath string) string {
	p := strings.ReplaceAll(filepath.ToSlash(relPath), "/", ".")
	p = strings.TrimSuffix(p, ".py")
	p = strings.TrimSuffix(p, ".__init__")
	return p
}

// SourceRoot 是模块导入解析的根目录。
func SourceRoot(root, relPath string) string {
	module := ModulePath(relPath)
	first := module
	if i := strings.IndexByte(first, '.'); i >= 0 {
		first = first[:i]
	}
	if _, err := os.Stat(filepath.Join(root, first)); err == nil {
		return root
	}
	if _, err := os.Stat(filepath.Join(root, "src", first)); err == nil {
		return filepath.Join(root, "src")
	}
	return root
}

func indent(line string) int {
	n := 0
	for _, r := range line {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 8
		default:
			return n
		}
	}
	return n
}

func isDef(s string) bool {
	s = strings.TrimPrefix(s, "async ")
	return strings.HasPrefix(s, "def ")
}

// scanDef 返回 def 冒号之前的文本和冒号所在行。
func scanDef(lines []string, start int) (string, int, bool) {
	var b strings.Builder
	depth := 0
	var quote byte
	esc := false
	for i := start; i < len(lines); i++ {
		line := stripComment(lines[i])
		for j := 0; j < len(line); j++ {
			c := line[j]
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
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				if depth > 0 {
					depth--
				}
			case ':':
				if depth == 0 {
					return b.String(), i, true
				}
			}
			b.WriteByte(c)
		}
		b.WriteByte(' ')
	}
	return "", start, false
}

func stripComment(line string) string {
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

func parseDef(sig string, async bool, line int) model.Func {
	fn := model.Func{Line: line, Fallible: true}
	name := sig
	if async {
		name = strings.TrimPrefix(name, "async ")
	}
	name = strings.TrimSpace(strings.TrimPrefix(name, "def "))
	open := strings.IndexByte(name, '(')
	if open < 0 {
		return fn
	}
	fn.Name = strings.TrimSpace(name[:open])
	fn.GoName = model.GoName(fn.Name)

	close := matchParen(name, open)
	if close < 0 {
		return fn
	}
	params, variadic, keywordOnly := parseParams(name[open+1 : close])
	fn.Params = params
	if variadic {
		fn.Kept = "可变参数"
	} else if keywordOnly {
		fn.Kept = "仅关键字参数"
	}
	tail := strings.TrimSpace(name[close+1:])
	if ret, ok := strings.CutPrefix(tail, "->"); ok {
		ret = strings.TrimSpace(ret)
		if ret == "None" || ret == "" {
			fn.Results = nil
		} else {
			fn.Results = []model.Type{model.ParsePyType(ret)}
		}
	} else {
		fn.Results = []model.Type{{Kind: model.Any}}
	}
	return fn
}

func matchParen(s string, open int) int {
	depth := 0
	var quote byte
	esc := false
	for i := open; i < len(s); i++ {
		c := s[i]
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
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func parseParams(text string) ([]model.Param, bool, bool) {
	var out []model.Param
	variadic := false
	keywordOnly := false
	for _, part := range model.SplitTop(text, ',') {
		part = strings.TrimSpace(part)
		if part == "*" {
			keywordOnly = true
			continue
		}
		if part == "" || part == "/" {
			continue
		}
		paramVariadic := false
		if rest, ok := strings.CutPrefix(part, "**"); ok {
			part = rest
			paramVariadic, variadic = true, true
		} else if rest, ok := strings.CutPrefix(part, "*"); ok {
			part = rest
			paramVariadic, variadic = true, true
		}
		left, def, hasDefault := splitFirstTop(part, '=')
		name, typeText := left, ""
		if i := indexTop(left, ':'); i >= 0 {
			name = strings.TrimSpace(left[:i])
			typeText = strings.TrimSpace(left[i+1:])
		}
		name = strings.TrimSpace(name)
		if name == "" || name == "self" || name == "cls" {
			continue
		}
		var t model.Type
		switch {
		case typeText != "":
			t = model.ParsePyType(typeText)
		case hasDefault:
			t = inferDefault(def)
		default:
			t = model.Type{Kind: model.Any}
		}
		out = append(out, model.Param{Name: name, Type: t, HasDefault: hasDefault, Default: defaultLiteral(def), Variadic: paramVariadic})
	}
	return out, variadic, keywordOnly
}

func splitFirstTop(s string, sep byte) (string, string, bool) {
	depth := 0
	var quote byte
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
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
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		default:
			if c == sep && depth == 0 {
				return s[:i], strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return s, "", false
}

func indexTop(s string, sep byte) int {
	depth := 0
	var quote byte
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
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
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		default:
			if c == sep && depth == 0 {
				return i
			}
		}
	}
	return -1
}

var (
	intRe   = regexp.MustCompile(`^[+-]?\d+$`)
	floatRe = regexp.MustCompile(`^[+-]?(\d+\.\d*|\.\d+|\d+)([eE][+-]?\d+)?$`)
)

func inferDefault(def string) model.Type {
	def = strings.TrimSpace(def)
	switch {
	case def == "None":
		return model.Type{Kind: model.Optional, Elem: &model.Type{Kind: model.Any}}
	case def == "True" || def == "False":
		return model.Type{Kind: model.Bool}
	case len(def) >= 2 && (def[0] == '"' || def[0] == '\'') && def[len(def)-1] == def[0]:
		return model.Type{Kind: model.String}
	case intRe.MatchString(def):
		return model.Type{Kind: model.Int}
	case floatRe.MatchString(def):
		return model.Type{Kind: model.Float64}
	case def == "[]" || def == "()" || def == "set()":
		return model.Type{Kind: model.List, Elem: &model.Type{Kind: model.Any}}
	case def == "{}":
		return model.Type{Kind: model.Map, Key: &model.Type{Kind: model.String}, Elem: &model.Type{Kind: model.Any}}
	}
	return model.Type{Kind: model.Any}
}

// defaultLiteral 只保留能原样写回 Python 签名的默认值。名字、调用或其他
// 表达式依赖原始模块的运行时，宿主 wrapper 无法安全复制，留空让 wrapper
// 使用 None（调用方通常仍显式传入）。
func defaultLiteral(def string) string {
	def = strings.TrimSpace(def)
	switch {
	case def == "", def == "None", def == "True", def == "False":
		return def
	case def == "[]", def == "()", def == "{}", def == "set()":
		return def
	case intRe.MatchString(def), floatRe.MatchString(def):
		return def
	case len(def) >= 2 && (def[0] == '"' || def[0] == '\'') && def[len(def)-1] == def[0]:
		return def
	}
	return ""
}

// inferPythonParams 给未注解的参数一个近似类型：在算术/比较/max/min 中使用
// 的当作 number，调用字符串方法或 len()/str() 的当作 string，其余保持 Any。
// 官方 Python 案例（colorsys）就是这种无注解代码。
func inferPythonParams(fn *model.Func, body []string) {
	for i := range fn.Params {
		p := &fn.Params[i]
		if p.Type.Kind != model.Any || p.Type.Opaque != "" {
			continue
		}
		num, str := pyUsage(body, p.Name)
		switch {
		case num && !str:
			p.Type = model.Type{Kind: model.Float64}
		case str && !num:
			p.Type = model.Type{Kind: model.String}
		}
	}
}

func pyUsage(body []string, name string) (num, str bool) {
	q := regexp.QuoteMeta(name)
	numRe := regexp.MustCompile(`\b` + q + `\b\s*(\*\*|\*|/|//|%|\+|-|<<|>>)|(\*\*|\*|/|//|%|\+|-)\s*\b` + q + `\b|\b(max|min|abs|round|int|float|sum|pow)\s*\([^)]*\b` + q + `\b|\b` + q + `\b\s*(<|>|<=|>=|==|!=)|(<|>|<=|>=|==|!=)\s*\b` + q + `\b`)
	strRe := regexp.MustCompile(`\b` + q + `\s*\.\s*(lower|upper|strip|split|replace|startswith|endswith|encode|decode|find|join|format|isdigit|isalpha)\s*\(|\b(len|str)\s*\([^)]*\b` + q + `\b`)
	for _, line := range body {
		code := stripComment(line)
		if numRe.MatchString(code) {
			num = true
		}
		if strRe.MatchString(code) {
			str = true
		}
	}
	return num, str
}

func bodyLines(lines []string, defEnd int) []string {
	var out []string
	for i := defEnd + 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			out = append(out, line)
			continue
		}
		if indent(line) == 0 {
			break
		}
		out = append(out, line)
	}
	return out
}

func hasYield(lines []string) bool {
	for _, line := range lines {
		s := stripComment(line)
		for _, field := range strings.Fields(s) {
			if field == "yield" {
				return true
			}
		}
	}
	return false
}

func exported(name string, all map[string]bool) bool {
	if strings.HasPrefix(name, "_") {
		return false
	}
	if len(all) == 0 {
		return true
	}
	return all[name]
}

var quotedRe = regexp.MustCompile(`["']([^"']+)["']`)

func collectAll(lines []string) map[string]bool {
	for i, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "__all__") {
			continue
		}
		var b strings.Builder
		depth := 0
		for j := i; j < len(lines); j++ {
			s := stripComment(lines[j])
			b.WriteString(s)
			depth += strings.Count(s, "[") - strings.Count(s, "]")
			if depth <= 0 && strings.Contains(s, "]") {
				break
			}
			if j == i && depth <= 0 && !strings.Contains(s, "[") {
				break
			}
		}
		out := map[string]bool{}
		for _, m := range quotedRe.FindAllStringSubmatch(b.String(), -1) {
			out[m[1]] = true
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

type riskPattern struct {
	title    string
	severity string
	re       *regexp.Regexp
}

var riskPatterns = []riskPattern{
	{"动态代码（eval、exec）", "high", regexp.MustCompile(`(?:^|[^\w.])(eval|exec|compile|__import__)\s*\(|\bimportlib\.import_module\s*\(`)},
	{"动态类型", "medium", regexp.MustCompile(`\b(isinstance|getattr|setattr|delattr|hasattr|type)\s*\(`)},
	{"反射与原型", "medium", regexp.MustCompile(`\b(globals|locals|vars)\s*\(`)},
	{"异常", "low", regexp.MustCompile(`\b(raise|try)\b`)},
	{"哈希迭代顺序", "high", regexp.MustCompile(`\b(set|frozenset)\s*\(`)},
	{"整数宽度与溢出", "medium", regexp.MustCompile(`\*\*|<<`)},
	{"数字语义", "low", regexp.MustCompile(`[&|^]|>>`)},
	{"除法与取模", "medium", regexp.MustCompile(`[^/]//[^/]|%`)},
	{"时钟与随机数", "low", regexp.MustCompile(`(time\.time(?:_ns)?|time\.monotonic|datetime\.now|datetime\.utcnow|datetime\.today|date\.today|datetime\.datetime\.(?:now|utcnow)|datetime\.date\.today|uuid\.uuid4|uuid4|os\.urandom|random\.|secrets\.)`)},
	{"并发", "medium", regexp.MustCompile(`\b(threading\.Thread|Thread|ThreadPoolExecutor|ProcessPoolExecutor|asyncio\.gather)\b`)},
	{"异步与 Promise", "medium", regexp.MustCompile(`\b(async|await)\b`)},
	{"生成器", "medium", regexp.MustCompile(`\byield\b`)},
	{"类继承", "medium", regexp.MustCompile(`^\s*class\s+\w+\s*\([^)]`)},
	{"JSON 往返", "low", regexp.MustCompile(`\bjson\.(loads|dumps)\b`)},
	{"字符串偏移与切片", "high", regexp.MustCompile(`\[[^]]*:[^]]*\]|\.(find|index|rfind)\s*\(`)},
	{"数组参数", "high", regexp.MustCompile(`:\s*(?:np\.|numpy\.)?(?:ndarray|NDArray)\b`)},
	{"运行时修改代码", "high", regexp.MustCompile(`^\s*[A-Z]\w*\.\w+\s*=`)},
}

// pyRegexCall finds a `re.<function>(` call; the first argument decides between
// a literal pattern (checked for RE2 features) and a computed one.
var pyRegexCall = regexp.MustCompile(`\bre\.[A-Za-z_]\w*\s*\(`)

// pyRegexTitle reads the first argument of a regex call. Whitespace includes
// newlines, so a pattern written on the line after the call is still read.
func pyRegexTitle(rest string) string {
	i := 0
	for i < len(rest) && isPySpace(rest[i]) {
		i++
	}
	start := i
	for i < len(rest) && strings.ContainsRune("rRbBuUfF", rune(rest[i])) {
		i++
	}
	prefix := rest[start:i]
	if i < len(rest) && (rest[i] == '\'' || rest[i] == '"') {
		pattern, ok := pyPatternLiteral(rest[i:], prefix)
		if !ok {
			return "动态正则"
		}
		if riskpkg.NeedsFancy(pattern, "") {
			return "Go regexp 缺少的正则特性"
		}
		return ""
	}
	return "动态正则"
}

func isPySpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

// pyRegexRisks returns the title and line of every regex call, matching the
// AST nodes rust-anything counts: a call may span lines, and a line may hold
// more than one. Calls are found in masked (strings blanked); the first
// argument is read from raw so a string literal can still be classified.
func pyRegexRisks(masked, raw string) []struct {
	title string
	line  int
} {
	var out []struct {
		title string
		line  int
	}
	for _, loc := range pyRegexCall.FindAllStringIndex(masked, -1) {
		if loc[1] > len(raw) {
			continue
		}
		if title := pyRegexTitle(raw[loc[1]:]); title != "" {
			out = append(out, struct {
				title string
				line  int
			}{title, 1 + strings.Count(masked[:loc[0]], "\n")})
		}
	}
	return out
}

// pyPatternLiteral reads a quoted Python string at the start of s. Raw strings
// keep their backslashes; other strings unescape only `\\` and the quote, so a
// regex escape such as `\d` (which Python keeps) is still visible.
func pyPatternLiteral(s, prefix string) (string, bool) {
	if strings.ContainsAny(prefix, "fFbB") {
		return "", false
	}
	quote := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			if strings.ContainsAny(prefix, "rR") {
				b.WriteByte(c)
				b.WriteByte(s[i+1])
			} else {
				b.WriteByte(s[i+1])
			}
			i++
			continue
		}
		if c == quote {
			return b.String(), true
		}
		b.WriteByte(c)
	}
	return "", false
}

// bareParamFunctions 列出有裸参数（无类型注解、无默认值、非 self/cls）的
// 函数行。rust-anything 对这样的参数标记 dynamic-typing。
func bareParamFunctions(lines []string) []int {
	var out []int
	for i, line := range lines {
		trimmed := strings.TrimSpace(stripComment(line))
		if indent(line) != 0 || !isDef(trimmed) {
			continue
		}
		sig, _, ok := scanDef(lines, i)
		if !ok {
			continue
		}
		if signatureHasBareParam(sig) {
			out = append(out, i+1)
		}
	}
	return out
}

func signatureHasBareParam(sig string) bool {
	open := strings.IndexByte(sig, '(')
	if open < 0 {
		return false
	}
	close := matchParen(sig, open)
	if close < 0 {
		return false
	}
	for _, part := range model.SplitTop(sig[open+1:close], ',') {
		part = strings.TrimSpace(part)
		if part == "" || part == "*" || part == "/" {
			continue
		}
		if strings.HasPrefix(part, "*") {
			continue
		}
		left, _, hasDefault := splitFirstTop(part, '=')
		if hasDefault || indexTop(left, ':') >= 0 {
			continue
		}
		name := strings.TrimSpace(left)
		if name == "" || name == "self" || name == "cls" {
			continue
		}
		return true
	}
	return false
}

// mergeLineRisk 把同一标题的所有命中行合并成一条风险。
func mergeLineRisk(risks []model.Risk, title, severity string, lines []int) []model.Risk {
	for i := range risks {
		if risks[i].Title != title {
			continue
		}
		risks[i].Count += len(lines)
		risks[i].Lines = append(risks[i].Lines, lines...)
		return risks
	}
	return append(risks, model.Risk{
		Title: title, Severity: severity, Line: lines[0], Count: len(lines), Lines: lines,
	})
}

// pyLexLines blanks comments and the contents of string literals (including
// triple-quoted strings) while keeping the line count and byte offsets. The
// raw lines keep string contents with comments blanked, so a re.* call's
// pattern can still be read.
//
// An f-string's static text is not code, but a `{...}` replacement field is:
// rust-anything's AST still visits calls and operators inside it. Format specs
// after `:` are text (with their own nested `{...}` fields).
func pyLexLines(lines []string) (masked, raw []string) {
	masked = make([]string, len(lines))
	raw = make([]string, len(lines))
	const (
		pyNormal = iota
		pySubExpr
		pySingle
		pyDouble
		pyTripleSingle
		pyTripleDouble
		pyFSingle
		pyFDouble
		pyFTripleSingle
		pyFTripleDouble
		pyFormatSpec
		pyLineComment
	)
	type frame struct {
		kind                  int
		brace, paren, bracket int
	}
	stack := []frame{{kind: pyNormal}}
	top := func() *frame { return &stack[len(stack)-1] }
	pop := func() {
		if len(stack) > 1 {
			stack = stack[:len(stack)-1]
		}
	}
	regular := func(kind int) (quote byte, triple bool) {
		switch kind {
		case pyDouble, pyFDouble:
			quote = '"'
		case pyTripleSingle, pyFTripleSingle:
			quote, triple = '\'', true
		case pyTripleDouble, pyFTripleDouble:
			quote, triple = '"', true
		default:
			quote = '\''
		}
		return quote, triple
	}
	isF := func(kind int) bool {
		return kind == pyFSingle || kind == pyFDouble || kind == pyFTripleSingle || kind == pyFTripleDouble
	}
	isString := func(kind int) bool {
		switch kind {
		case pySingle, pyDouble, pyTripleSingle, pyTripleDouble,
			pyFSingle, pyFDouble, pyFTripleSingle, pyFTripleDouble:
			return true
		}
		return false
	}
	// stringPrefix reports an f/F in the literal prefix immediately before the
	// opening quote (`f`, `rf`, `Fr`, ...). Bytes literals cannot be f-strings.
	prefixHasF := func(line string, quoteAt int) bool {
		i := quoteAt - 1
		hasF, isBytes := false, false
		for i >= 0 {
			switch line[i] {
			case 'f', 'F':
				hasF = true
			case 'b', 'B':
				isBytes = true
			case 'r', 'R', 'u', 'U':
			default:
				return hasF && !isBytes
			}
			i--
		}
		return hasF && !isBytes
	}
	openString := func(line string, j int, f bool) (kind int, width int) {
		c := line[j]
		triple := j+2 < len(line) && line[j+1] == c && line[j+2] == c
		if triple {
			width = 3
		} else {
			width = 1
		}
		switch {
		case f && triple && c == '\'':
			kind = pyFTripleSingle
		case f && triple:
			kind = pyFTripleDouble
		case f && c == '\'':
			kind = pyFSingle
		case f:
			kind = pyFDouble
		case triple && c == '\'':
			kind = pyTripleSingle
		case triple:
			kind = pyTripleDouble
		case c == '\'':
			kind = pySingle
		default:
			kind = pyDouble
		}
		return kind, width
	}
	for i, line := range lines {
		var m, r strings.Builder
		m.Grow(len(line))
		r.Grow(len(line))
		for j := 0; j < len(line); {
			c := line[j]
			switch f := top(); f.kind {
			case pyLineComment:
				m.WriteByte(' ')
				r.WriteByte(' ')
				j++
			case pyFormatSpec:
				switch {
				case c == '{':
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					stack = append(stack, frame{kind: pySubExpr})
				case c == '}':
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					pop()
				default:
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
				}
			case pySubExpr:
				switch {
				case c == '#':
					m.WriteByte(' ')
					r.WriteByte(' ')
					j++
					stack = append(stack, frame{kind: pyLineComment})
				case c == '\'' || c == '"':
					kind, width := openString(line, j, prefixHasF(line, j))
					m.WriteString(strings.Repeat(" ", width))
					r.WriteString(line[j : j+width])
					j += width
					stack = append(stack, frame{kind: kind})
				case c == '{':
					m.WriteByte(c)
					r.WriteByte(c)
					j++
					f.brace++
				case c == '}':
					if f.brace > 0 {
						m.WriteByte(c)
						r.WriteByte(c)
						j++
						f.brace--
						continue
					}
					// Closes this replacement field.
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					pop()
				case c == '(':
					m.WriteByte(c)
					r.WriteByte(c)
					j++
					f.paren++
				case c == ')':
					m.WriteByte(c)
					r.WriteByte(c)
					j++
					if f.paren > 0 {
						f.paren--
					}
				case c == '[':
					m.WriteByte(c)
					r.WriteByte(c)
					j++
					f.bracket++
				case c == ']':
					m.WriteByte(c)
					r.WriteByte(c)
					j++
					if f.bracket > 0 {
						f.bracket--
					}
				case c == ':' && f.brace == 0 && f.paren == 0 && f.bracket == 0 &&
					!(j+1 < len(line) && line[j+1] == '='):
					// `:` starts the format spec unless it is `:=`. The spec
					// belongs to this replacement field, so it replaces the
					// expression frame rather than nesting inside it.
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					pop()
					stack = append(stack, frame{kind: pyFormatSpec})
				default:
					m.WriteByte(c)
					r.WriteByte(c)
					j++
				}
			default:
				kind := f.kind
				if isString(kind) {
					quote, triple := regular(kind)
					if c == '\\' && j+1 < len(line) {
						m.WriteString("  ")
						r.WriteString(line[j : j+2])
						j += 2
						continue
					}
					if triple {
						if c == quote && j+2 < len(line) && line[j+1] == quote && line[j+2] == quote {
							m.WriteString("   ")
							r.WriteString(line[j : j+3])
							j += 3
							pop()
							continue
						}
					} else if c == quote {
						m.WriteByte(' ')
						r.WriteByte(c)
						j++
						pop()
						continue
					}
					if isF(kind) {
						switch {
						case c == '{' && j+1 < len(line) && line[j+1] == '{':
							m.WriteString("  ")
							r.WriteString(line[j : j+2])
							j += 2
						case c == '}' && j+1 < len(line) && line[j+1] == '}':
							m.WriteString("  ")
							r.WriteString(line[j : j+2])
							j += 2
						case c == '{':
							m.WriteByte(' ')
							r.WriteByte(c)
							j++
							stack = append(stack, frame{kind: pySubExpr})
						case c == '}':
							// A lone `}` is literal text in an f-string only
							// when doubled; keep it masked either way.
							m.WriteByte(' ')
							r.WriteByte(c)
							j++
						default:
							m.WriteByte(' ')
							r.WriteByte(c)
							j++
						}
						continue
					}
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					if !triple {
						// A single-quoted literal does not span a raw newline;
						// it would end here and the next line starts normal.
						if c == quote {
							pop()
						}
					}
					continue
				}
				switch {
				case c == '#':
					m.WriteByte(' ')
					r.WriteByte(' ')
					j++
					stack = append(stack, frame{kind: pyLineComment})
				case c == '\'' || c == '"':
					kind, width := openString(line, j, prefixHasF(line, j))
					m.WriteString(strings.Repeat(" ", width))
					r.WriteString(line[j : j+width])
					j += width
					stack = append(stack, frame{kind: kind})
				default:
					m.WriteByte(c)
					r.WriteByte(c)
					j++
				}
			}
		}
		masked[i] = m.String()
		raw[i] = r.String()
		// A line comment ends at the newline.
		if top().kind == pyLineComment {
			pop()
		}
	}
	return masked, raw
}

func risks(masked, raw []string) []model.Risk {
	byTitle := map[string]*model.Risk{}
	var order []string
	add := func(title, severity string, line, count int) {
		if count <= 0 {
			return
		}
		if r, ok := byTitle[title]; ok {
			r.Count += count
			for i := 0; i < count; i++ {
				r.Lines = append(r.Lines, line)
			}
			return
		}
		r := &model.Risk{Title: title, Severity: severity, Line: line, Count: count}
		for i := 0; i < count; i++ {
			r.Lines = append(r.Lines, line)
		}
		byTitle[title] = r
		order = append(order, title)
	}
	for i, line := range masked {
		for _, p := range riskPatterns {
			add(p.title, p.severity, i+1, len(p.re.FindAllStringIndex(line, -1)))
		}
	}
	for _, hit := range pyRegexRisks(strings.Join(masked, "\n"), strings.Join(raw, "\n")) {
		add(hit.title, "high", hit.line, 1)
	}
	out := make([]model.Risk, 0, len(order))
	for _, title := range order {
		out = append(out, *byTitle[title])
	}
	return out
}
