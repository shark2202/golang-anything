// Package javaparse 无需编译即可读取 Java 文件的 public static 方法。
package javaparse

import (
	"regexp"
	"strings"

	"golang-anything/internal/model"
)

type tokKind int

const (
	tkIdent tokKind = iota
	tkNumber
	tkString
	tkChar
	tkPunct
	tkEOF
)

type token struct {
	kind tokKind
	text string
	line int
}

// Parse 读取一个 Java 源文件。relPath 相对仓库根目录。
func Parse(relPath string, src []byte) model.Unit {
	toks := tokenize(string(src))
	unit := model.Unit{
		Lang:    model.Java,
		Path:    relPath,
		Package: model.PackageName(relPath),
		Lines:   strings.Count(string(src), "\n") + 1,
		Text:    string(src),
	}
	pkg := packageName(toks)
	class, public, bodyOpen := findPublicClass(toks)
	if class == "" {
		unit.Risks = risks(strings.Split(string(src), "\n"))
		return unit
	}
	if pkg != "" {
		unit.Module = pkg + "." + class
	} else {
		unit.Module = class
	}
	if !public {
		unit.Risks = risks(strings.Split(string(src), "\n"))
		return unit
	}
	parseBody(toks, bodyOpen, class, &unit)
	overloads(&unit)
	unit.Risks = risks(strings.Split(string(src), "\n"))
	return unit
}

// SourceRoot 是 Java 源码的编译根目录。
func SourceRoot(root, _ string) string { return root }

func tokenize(src string) []token {
	var out []token
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				if src[i] == '\n' {
					line++
				}
				i++
			}
			i += 2
		case c == '"' || c == '\'':
			quote := c
			start := i
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == quote {
					i++
					break
				}
				if src[i] == '\n' {
					line++
				}
				i++
			}
			kind := tkString
			if quote == '\'' {
				kind = tkChar
			}
			out = append(out, token{kind: kind, text: src[start:i], line: line})
		case isIdentStart(c):
			start := i
			for i < len(src) && isIdentPart(src[i]) {
				i++
			}
			out = append(out, token{kind: tkIdent, text: src[start:i], line: line})
		case c >= '0' && c <= '9':
			start := i
			for i < len(src) && (isIdentPart(src[i]) || src[i] == '.') {
				i++
			}
			out = append(out, token{kind: tkNumber, text: src[start:i], line: line})
		default:
			if strings.HasPrefix(src[i:], "...") {
				out = append(out, token{kind: tkPunct, text: "...", line: line})
				i += 3
				continue
			}
			out = append(out, token{kind: tkPunct, text: string(c), line: line})
			i++
		}
	}
	out = append(out, token{kind: tkEOF, line: line})
	return out
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func packageName(toks []token) string {
	for i := 0; i < len(toks); i++ {
		if toks[i].text != "package" {
			continue
		}
		var b strings.Builder
		for j := i + 1; j < len(toks) && toks[j].text != ";"; j++ {
			b.WriteString(toks[j].text)
		}
		return b.String()
	}
	return ""
}

func findPublicClass(toks []token) (name string, public bool, body int) {
	depth := 0
	for i := 0; i < len(toks); i++ {
		switch toks[i].text {
		case "{":
			depth++
		case "}":
			depth--
		}
		if depth != 0 {
			continue
		}
		if toks[i].text != "public" {
			continue
		}
		j := i + 1
		for j < len(toks) && isModifier(toks[j].text) {
			j++
		}
		if j < len(toks) && isClassKeyword(toks[j].text) && j+1 < len(toks) {
			for k := j + 2; k < len(toks); k++ {
				if toks[k].text == "{" {
					return toks[j+1].text, true, k
				}
				if toks[k].text == ";" {
					break
				}
			}
		}
	}
	return "", false, -1
}

func isClassKeyword(s string) bool {
	return s == "class" || s == "interface" || s == "enum" || s == "record"
}

func isModifier(s string) bool {
	switch s {
	case "public", "private", "protected", "static", "final", "abstract",
		"synchronized", "native", "default", "strictfp", "transient", "volatile", "sealed", "non-sealed":
		return true
	}
	return false
}

func parseBody(toks []token, open int, class string, unit *model.Unit) {
	i := open + 1
	for i < len(toks) && toks[i].kind != tkEOF {
		if toks[i].text == "}" {
			return
		}
		if toks[i].text == ";" {
			i++
			continue
		}
		if toks[i].text == "@" {
			i = skipAnnotation(toks, i)
			continue
		}
		start := i
		mods := map[string]bool{}
		for i < len(toks) && isModifier(toks[i].text) {
			mods[toks[i].text] = true
			i++
		}
		if i >= len(toks) {
			return
		}
		if toks[i].text == "@" {
			i = skipAnnotation(toks, i)
			continue
		}
		if isClassKeyword(toks[i].text) {
			i = skipNestedType(toks, i)
			continue
		}
		if toks[i].text == "{" {
			i = skipBlock(toks, i)
			continue
		}
		openParen := findDeclParen(toks, i)
		if openParen < 0 {
			i = skipTo(toks, i, ";")
			if i < len(toks) {
				i++
			}
			continue
		}
		if fieldInitializer(toks, start, openParen) {
			i = skipToSemicolon(toks, openParen)
			continue
		}
		if openParen == i || toks[openParen-1].kind != tkIdent {
			i = skipToSemicolon(toks, openParen)
			continue
		}
		nameTok := toks[openParen-1]
		typeToks := toks[i : openParen-1]
		closeParen := match(toks, openParen, "(", ")")
		if closeParen < 0 {
			return
		}
		params, variadic := parseParams(toks[openParen+1 : closeParen])
		after := closeParen + 1
		if after < len(toks) && toks[after].text == "throws" {
			for after < len(toks) && toks[after].text != "{" && toks[after].text != ";" {
				after++
			}
		}
		if after >= len(toks) {
			return
		}
		switch toks[after].text {
		case "{":
			i = skipBlock(toks, after)
		case ";":
			i = after + 1
		default:
			i = skipToSemicolon(toks, after)
			continue
		}
		if len(typeToks) == 0 || nameTok.text == class {
			continue // 构造函数
		}
		isPublic := mods["public"]
		isStatic := mods["static"]
		if !isPublic {
			continue
		}
		ret := model.ParseJavaType(joinType(typeToks))
		fn := model.Func{
			Name:     nameTok.text,
			GoName:   model.GoName(nameTok.text),
			Params:   params,
			Fallible: true,
			Static:   isStatic,
			Receiver: class,
			Line:     nameTok.line,
		}
		if ret.Kind != model.Void {
			fn.Results = []model.Type{ret}
		}
		if !isStatic {
			fn.Kept = "非静态方法"
		}
		if variadic {
			fn.Kept = "可变参数"
		}
		for _, p := range params {
			if p.Variadic {
				fn.Kept = "可变参数"
			}
		}
		unit.Funcs = append(unit.Funcs, fn)
	}
}

func skipAnnotation(toks []token, i int) int {
	i++ // @
	for i < len(toks) && toks[i].kind == tkIdent {
		i++
		if i < len(toks) && toks[i].text == "." {
			i++
			continue
		}
		break
	}
	if i < len(toks) && toks[i].text == "(" {
		if close := match(toks, i, "(", ")"); close >= 0 {
			return close + 1
		}
	}
	return i
}

func skipNestedType(toks []token, i int) int {
	for i < len(toks) && toks[i].text != "{" && toks[i].text != ";" {
		i++
	}
	if i >= len(toks) {
		return i
	}
	if toks[i].text == "{" {
		return skipBlock(toks, i)
	}
	return i + 1
}

func skipBlock(toks []token, open int) int {
	close := match(toks, open, "{", "}")
	if close < 0 {
		return len(toks)
	}
	return close + 1
}

func skipTo(toks []token, i int, text string) int {
	for i < len(toks) && toks[i].text != text && toks[i].kind != tkEOF {
		i++
	}
	return i
}

func skipToSemicolon(toks []token, i int) int {
	depth := 0
	for i < len(toks) && toks[i].kind != tkEOF {
		switch toks[i].text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			if depth == 0 {
				return i
			}
			depth--
		case ";":
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return i
}

func findDeclParen(toks []token, i int) int {
	depth := 0
	for ; i < len(toks) && toks[i].kind != tkEOF; i++ {
		switch toks[i].text {
		case "<", "[":
			depth++
		case ">", "]":
			if depth > 0 {
				depth--
			}
		case "(", "{", "}", ";":
			if depth == 0 {
				if toks[i].text == "(" {
					return i
				}
				return -1
			}
		}
	}
	return -1
}

func fieldInitializer(toks []token, start, openParen int) bool {
	depth := 0
	for i := start; i < openParen; i++ {
		switch toks[i].text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			if depth > 0 {
				depth--
			}
		case "=":
			if depth == 0 {
				return true
			}
		case "new":
			return true
		}
	}
	return false
}

func match(toks []token, open int, left, right string) int {
	depth := 0
	for i := open; i < len(toks); i++ {
		switch toks[i].text {
		case left:
			depth++
		case right:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func parseParams(toks []token) ([]model.Param, bool) {
	var out []model.Param
	variadic := false
	var cur []token
	flush := func() {
		if len(cur) == 0 {
			return
		}
		p, v := parseParam(cur)
		if p.Name != "" {
			out = append(out, p)
		}
		variadic = variadic || v
		cur = nil
	}
	depth := 0
	for _, t := range toks {
		switch t.text {
		case "<", "(", "[":
			depth++
		case ">", ")", "]":
			if depth > 0 {
				depth--
			}
		case ",":
			if depth == 0 {
				flush()
				continue
			}
		}
		cur = append(cur, t)
	}
	flush()
	return out, variadic
}

func parseParam(toks []token) (model.Param, bool) {
	var p model.Param
	i := 0
	// 跳过注解和 final。
	for i < len(toks) {
		if toks[i].text == "@" {
			i = skipAnnotation(toks, i)
			continue
		}
		if toks[i].text == "final" {
			i++
			continue
		}
		break
	}
	if i >= len(toks) {
		return p, false
	}
	var typeToks []token
	for ; i < len(toks); i++ {
		if toks[i].text == "..." {
			p.Variadic = true
			continue
		}
		if toks[i].kind == tkIdent && i == len(toks)-1 {
			p.Name = toks[i].text
			break
		}
		typeToks = append(typeToks, toks[i])
	}
	if p.Name == "" {
		return p, p.Variadic
	}
	p.Type = model.ParseJavaType(joinType(typeToks))
	return p, p.Variadic
}

func joinType(toks []token) string {
	var b strings.Builder
	for _, t := range toks {
		b.WriteString(t.text)
	}
	return b.String()
}

func overloads(unit *model.Unit) {
	byName := map[string][]int{}
	for i, f := range unit.Funcs {
		byName[f.Name] = append(byName[f.Name], i)
	}
	for _, idx := range byName {
		if len(idx) < 2 {
			continue
		}
		for _, i := range idx {
			unit.Funcs[i].Kept = "重载：一个名称多个签名"
		}
	}
}

type riskPattern struct {
	title    string
	severity string
	re       *regexp.Regexp
}

var riskPatterns = []riskPattern{
	{"并发", "medium", regexp.MustCompile(`\b(synchronized|Thread|Executor|CompletableFuture|ConcurrentHashMap)\b`)},
	{"反射与原型", "medium", regexp.MustCompile(`\b(getClass|Class\.forName|java\.lang\.reflect|getMethod|getDeclaredField)\s*\(`)},
	{"动态类型", "medium", regexp.MustCompile(`\binstanceof\b|\(\s*Object\s*\)`)},
	{"哈希迭代顺序", "high", regexp.MustCompile(`\b(HashMap|HashSet)\b`)},
	{"整数宽度与溢出", "medium", regexp.MustCompile(`<<|>>>?|\*\*`)},
	{"除法与取模", "medium", regexp.MustCompile(`[^/]/[^/]|%`)},
	{"Go regexp 缺少的正则特性", "high", regexp.MustCompile(`Pattern\.compile|\.matches\s*\(|\.replaceAll\s*\(|\.split\s*\(`)},
	{"异常", "low", regexp.MustCompile(`^\s*(throw|try)\b`)},
	{"JSON 往返", "low", regexp.MustCompile(`\b(ObjectMapper|JSONObject|Gson|Json)\b`)},
	{"时钟与随机数", "low", regexp.MustCompile(`\b(System\.currentTimeMillis|Math\.random|Instant\.now|LocalDate|LocalDateTime)\b`)},
	{"大小写不敏感比较", "medium", regexp.MustCompile(`equalsIgnoreCase|toLowerCase|toUpperCase`)},
	{"Intl 与区域感知字符串", "high", regexp.MustCompile(`String\.format|DecimalFormat|NumberFormat|Locale\.`)},
	{"类继承", "medium", regexp.MustCompile(`\b(extends|implements)\b`)},
	{"泛型", "medium", regexp.MustCompile(`<[A-Z]\w*(\s+extends\s+[^>]+)?>`)},
	{"字符串偏移与切片", "high", regexp.MustCompile(`\.(substring|charAt|indexOf|lastIndexOf)\s*\(`)},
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
		case '/':
			if i+1 < len(line) && line[i+1] == '/' {
				return line[:i]
			}
		}
	}
	return line
}
