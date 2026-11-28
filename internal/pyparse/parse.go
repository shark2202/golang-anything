// Package pyparse 无需导入即可读取 Python 模块的导出函数。它
// 理解顶层 `def`/`async def`、注解、默认值和少量风险。
package pyparse

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang-anything/internal/model"
)

// Parse 读取一个 Python 源文件。relPath 相对仓库根目录。
func Parse(relPath string, src []byte) model.Unit {
	lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	unit := model.Unit{
		Lang:    model.Python,
		Path:    relPath,
		Module:  ModulePath(relPath),
		Package: model.PackageName(relPath),
		Lines:   len(lines),
		Text:    string(src),
	}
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
		if async {
			fn.Kept = "异步函数"
		} else if hasYield(body) {
			fn.Kept = "生成器"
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
	unit.Risks = risks(lines)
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
		out = append(out, model.Param{Name: name, Type: t, HasDefault: hasDefault, Variadic: paramVariadic})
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
	{"动态代码（eval、exec）", "high", regexp.MustCompile(`\b(eval|exec|compile|__import__)\s*\(`)},
	{"动态类型", "medium", regexp.MustCompile(`\b(isinstance|getattr|setattr|hasattr)\s*\(`)},
	{"Go regexp 缺少的正则特性", "high", regexp.MustCompile(`(^|[^A-Za-z_])re\.(compile|match|search|sub|subn|findall|finditer|split)\s*\(`)},
	{"异常", "low", regexp.MustCompile(`^\s*(raise|try)\b`)},
	{"哈希迭代顺序", "high", regexp.MustCompile(`\bset\s*\(|\.keys\(\)|\.values\(\)|\.items\(\)`)},
	{"整数宽度与溢出", "medium", regexp.MustCompile(`\*\*|<<|>>`)},
	{"除法与取模", "medium", regexp.MustCompile(`[^/]//[^/]|%`)},
	{"时钟与随机数", "low", regexp.MustCompile(`\b(time\.time|time\.monotonic|random\.|datetime\.now|uuid4)\b`)},
	{"异步与 Promise", "medium", regexp.MustCompile(`\b(async|await)\b`)},
	{"生成器", "medium", regexp.MustCompile(`\byield\b`)},
	{"类继承", "medium", regexp.MustCompile(`^\s*class\s+\w+\s*\(`)},
	{"JSON 往返", "low", regexp.MustCompile(`\bjson\.(loads|dumps)\b`)},
	{"隐式类型转换", "medium", regexp.MustCompile(`\b(int|float|str|bool)\s*\(`)},
	{"字符串偏移与切片", "high", regexp.MustCompile(`\[[^]]*:[^]]*\]|\.(find|index|rfind|split|replace|startswith|endswith)\s*\(`)},
}

func risks(lines []string) []model.Risk {
	byTitle := map[string]*model.Risk{}
	var order []string
	for i, line := range lines {
		code := stripComment(line)
		for _, p := range riskPatterns {
			if !p.re.MatchString(code) {
				continue
			}
			if r, ok := byTitle[p.title]; ok {
				r.Count++
				continue
			}
			byTitle[p.title] = &model.Risk{Title: p.title, Severity: p.severity, Line: i + 1, Count: 1}
			order = append(order, p.title)
		}
	}
	out := make([]model.Risk, 0, len(order))
	for _, title := range order {
		out = append(out, *byTitle[title])
	}
	return out
}
