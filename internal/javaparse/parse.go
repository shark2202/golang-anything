// Package javaparse 无需编译即可读取 Java 文件的 public static 方法。
package javaparse

import (
	"regexp"
	"strings"

	"golang-anything/internal/model"
	riskpkg "golang-anything/internal/risks"
	"golang-anything/internal/tsparse"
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
//
// 公共类与方法、参数/返回类型来自 tree-sitter AST。旧 token 扫描器只作为
// 解析失败时的隔离回退（parseLegacy），风险扫描保持原样。
func Parse(relPath string, src []byte) model.Unit {
	unit := javaUnit(relPath, src)
	file, err := tsparse.Parse(tsparse.Java, src)
	if err != nil {
		return parseLegacy(relPath, src)
	}
	defer file.Close()
	if file.HasError() {
		return parseLegacy(relPath, src)
	}
	parsed := file.Java()
	if !parsed.Public || parsed.Class == "" {
		unit.Risks = risks(strings.Split(string(src), "\n"))
		return unit
	}
	if parsed.Package != "" {
		unit.Module = parsed.Package + "." + parsed.Class
	} else {
		unit.Module = parsed.Class
	}
	var mutableStatic []string
	for _, field := range parsed.Fields {
		if field.Static && !field.Final {
			mutableStatic = append(mutableStatic, field.Name)
		}
	}
	for _, decl := range parsed.Funcs {
		if !decl.Public {
			continue
		}
		fn := model.Func{
			Name:     decl.Name,
			GoName:   model.GoName(decl.Name),
			Fallible: true,
			Static:   decl.Static,
			Receiver: parsed.Class,
			Line:     decl.Line,
			Calls:    decl.Calls,
		}
		if fn.Kept == "" {
			if reason := stateReason(decl.Calls); reason != "" {
				fn.Kept = reason
			} else if decl.Static {
				skip := map[string]bool{}
				for _, p := range decl.Params {
					skip[p.Name] = true
				}
				for _, local := range decl.Locals {
					skip[local] = true
				}
				if reason := staticFieldReason(decl.Body, parsed.Class, mutableStatic, skip); reason != "" {
					fn.Kept = reason
				}
			}
		}
		variadic := false
		for _, p := range decl.Params {
			if p.Name == "" {
				continue
			}
			variadic = variadic || p.Variadic
			t := model.Type{Kind: model.Any}
			if p.HasType {
				t = model.ParseJavaType(p.Type)
			}
			fn.Params = append(fn.Params, model.Param{Name: p.Name, Type: t, Variadic: p.Variadic})
		}
		if decl.HasReturn {
			ret := strings.TrimSpace(decl.Return)
			name, args := model.SplitGeneric(ret)
			if i := strings.LastIndexByte(name, '.'); i >= 0 {
				name = name[i+1:]
			}
			switch name {
			case "CompletableFuture", "CompletionStage":
				fn.Async = true
				if len(args) == 0 {
					fn.Results = []model.Type{{Kind: model.Any}}
				} else if elem := model.ParseJavaType(args[0]); elem.Kind != model.Void {
					fn.Results = []model.Type{elem}
				}
			case "Iterator", "Iterable", "Stream":
				fn.Generator = true
				elem := model.Type{Kind: model.Any}
				if len(args) > 0 {
					elem = model.ParseJavaType(args[0])
				}
				fn.Results = []model.Type{{Kind: model.Stream, Elem: &elem, Host: name}}
			default:
				if r := model.ParseJavaType(ret); r.Kind != model.Void {
					fn.Results = []model.Type{r}
				}
			}
		}
		if !decl.Static {
			fn.Kept = "非静态方法"
		}
		if variadic {
			fn.Kept = "可变参数"
		}
		unit.Funcs = append(unit.Funcs, fn)
	}
	unit.Classes = javaClasses(parsed)
	model.LinkClasses(unit.Classes, unit.Funcs)
	overloads(&unit)
	unit.Risks = risks(strings.Split(string(src), "\n"))
	return unit
}

func javaUnit(relPath string, src []byte) model.Unit {
	return model.Unit{
		Lang:    model.Java,
		Path:    relPath,
		Package: model.PackageName(relPath),
		Lines:   strings.Count(string(src), "\n") + 1,
		Text:    string(src),
	}
}

// parseLegacy is the pre-tree-sitter token scanner. It runs only when the
// grammar reports an error.
func parseLegacy(relPath string, src []byte) model.Unit {
	toks := tokenize(string(src))
	unit := javaUnit(relPath, src)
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
	{"并发", "medium", regexp.MustCompile(`\b(synchronized|volatile|Thread|Executor|CompletableFuture|ConcurrentHashMap|java\.util\.concurrent)\b`)},
	{"反射与原型", "medium", regexp.MustCompile(`\b(getClass|Class\.forName|java\.lang\.reflect|getMethod|getDeclaredMethod|getDeclaredField|newInstance|invoke)\s*\(`)},
	{"动态类型", "medium", regexp.MustCompile(`\binstanceof\b|\(\s*[A-Z]\w*\s*\)\s*\w`)},
	{"空引用", "medium", regexp.MustCompile(`\bnull\b`)},
	{"回调", "medium", regexp.MustCompile(`->|::`)},
	{"哈希迭代顺序", "high", regexp.MustCompile(`\b(HashMap|HashSet)\b`)},
	{"整数宽度与溢出", "medium", regexp.MustCompile(`<<|>>>?|[^/*.]\*[^/]|\bhashCode\s*\(`)},
	{"除法与取模", "medium", regexp.MustCompile(`[^/]/[^/]|%`)},
	{"异常", "low", regexp.MustCompile(`\b(throw|try|catch)\b`)},
	{"JSON 往返", "low", regexp.MustCompile(`\b(ObjectMapper|JSONObject|Gson|Json)\b`)},
	{"时钟与随机数", "low", regexp.MustCompile(`\b(System\.currentTimeMillis|Math\.random|Instant\.now|LocalDate|LocalDateTime)\b`)},
	{"类继承", "medium", regexp.MustCompile(`\b(extends|implements)\b`)},
	{"字符串偏移与切片", "high", regexp.MustCompile(`\.(substring|charAt|indexOf|lastIndexOf|codePointAt|length)\s*\(`)},
}

var (
	javaRegexImport = regexp.MustCompile(`^\s*import\s+(?:static\s+)?java\.util\.regex\b`)
	// rust-anything 的 method_invocation 也包含没有接收者的调用（同类方法或
	// static import），所以这里不要求方法名前有 `.`；声明由下面的检查排除。
	javaRegexCall = regexp.MustCompile(`\b(matches|replaceAll|replaceFirst|split|compile)\s*\(`)
)

func isJavaIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// javaRegexDeclaration tells a method declaration (`Pattern compile(...)`)
// from a call. The previous token is a return type (or a modifier before one),
// while a call follows an operator, `.`, `return` and similar expression
// keywords. `>` after `->` is a lambda, not a generic return type.
func javaRegexDeclaration(code string, at int) bool {
	j := at - 1
	for j >= 0 && isASCIISpace(code[j]) {
		j--
	}
	if j < 0 {
		return false
	}
	c := code[j]
	if c == '>' {
		return !(j > 0 && code[j-1] == '-')
	}
	if c == ']' {
		return true
	}
	if !isJavaIdentByte(c) {
		return false
	}
	k := j
	for k >= 0 && isJavaIdentByte(code[k]) {
		k--
	}
	switch code[k+1 : j+1] {
	case "return", "throw", "case", "else", "new", "assert", "yield", "instanceof",
		"do", "try", "catch", "switch", "if", "while", "for", "super", "this":
		return false
	}
	return true
}

// javaPatternLiteral reads a Java string literal and unescapes `\\` (Java's way
// of writing one backslash in a regex); other escapes are left for the feature
// check to see.
func javaPatternLiteral(s string) (string, bool) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			b.WriteByte(s[i+1])
			i++
			continue
		}
		if c == '"' {
			return b.String(), true
		}
		b.WriteByte(c)
	}
	return "", false
}

func javaRegexRisks(masked, raw string) []struct {
	title string
	line  int
} {
	var out []struct {
		title string
		line  int
	}
	for _, loc := range javaRegexCall.FindAllStringIndex(masked, -1) {
		if javaRegexDeclaration(masked, loc[0]) || loc[1] > len(raw) {
			continue
		}
		rest := raw[loc[1]:]
		i := 0
		for i < len(rest) && isASCIISpace(rest[i]) {
			i++
		}
		title := "动态正则"
		if i < len(rest) && rest[i] == '"' {
			pattern, ok := javaPatternLiteral(rest[i:])
			if !ok {
				title = "动态正则"
			} else if riskpkg.NeedsFancy(pattern, "") {
				title = "Go regexp 缺少的正则特性"
			} else {
				title = ""
			}
		}
		if title != "" {
			out = append(out, struct {
				title string
				line  int
			}{title, 1 + strings.Count(masked[:loc[0]], "\n")})
		}
	}
	return out
}

func isASCIISpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

// javaLexLines blanks comments and literal contents (strings, chars, text
// blocks) while keeping line count and byte offsets; rust-anything's AST never
// treats their text as code. Raw lines keep literal contents with comments
// blanked, so a Pattern argument can still be read.
func javaLexLines(lines []string) (masked, raw []string) {
	masked = make([]string, len(lines))
	raw = make([]string, len(lines))
	const (
		javaNormal = iota
		javaString
		javaChar
		javaTextBlock
		javaLineComment
		javaBlockComment
	)
	state := javaNormal
	for i, line := range lines {
		var m, r strings.Builder
		m.Grow(len(line))
		r.Grow(len(line))
		for j := 0; j < len(line); {
			c := line[j]
			switch state {
			case javaLineComment:
				m.WriteByte(' ')
				r.WriteByte(' ')
				j++
			case javaBlockComment:
				m.WriteByte(' ')
				r.WriteByte(' ')
				if c == '*' && j+1 < len(line) && line[j+1] == '/' {
					m.WriteByte(' ')
					r.WriteByte(' ')
					j += 2
					state = javaNormal
					continue
				}
				j++
			case javaTextBlock:
				if c == '"' && j+2 < len(line) && line[j+1] == '"' && line[j+2] == '"' {
					m.WriteString("   ")
					r.WriteString(line[j : j+3])
					j += 3
					state = javaNormal
					continue
				}
				m.WriteByte(' ')
				r.WriteByte(c)
				j++
			case javaString, javaChar:
				quote := byte('"')
				if state == javaChar {
					quote = '\''
				}
				if c == '\\' && j+1 < len(line) {
					m.WriteString("  ")
					r.WriteString(line[j : j+2])
					j += 2
					continue
				}
				m.WriteByte(' ')
				r.WriteByte(c)
				j++
				if c == quote {
					state = javaNormal
				}
			default:
				switch {
				case c == '/':
					if j+1 < len(line) && line[j+1] == '/' {
						m.WriteString("  ")
						r.WriteString("  ")
						j += 2
						state = javaLineComment
						continue
					}
					if j+1 < len(line) && line[j+1] == '*' {
						m.WriteString("  ")
						r.WriteString("  ")
						j += 2
						state = javaBlockComment
						continue
					}
					m.WriteByte(c)
					r.WriteByte(c)
					j++
				case c == '"':
					if j+2 < len(line) && line[j+1] == '"' && line[j+2] == '"' {
						m.WriteString("   ")
						r.WriteString(line[j : j+3])
						j += 3
						state = javaTextBlock
						continue
					}
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					state = javaString
				case c == '\'':
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					state = javaChar
				default:
					m.WriteByte(c)
					r.WriteByte(c)
					j++
				}
			}
		}
		masked[i] = m.String()
		raw[i] = r.String()
		if state == javaLineComment {
			state = javaNormal
		}
	}
	return masked, raw
}

func risks(lines []string) []model.Risk {
	masked, raw := javaLexLines(lines)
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
	for i, code := range masked {
		if javaRegexImport.MatchString(code) {
			add("Go regexp 缺少的正则特性", "high", i+1, 1)
		}
		for _, p := range riskPatterns {
			add(p.title, p.severity, i+1, len(p.re.FindAllStringIndex(code, -1)))
		}
	}
	// regex calls may put the pattern on a later line, and one line may call
	// several of them; rust-anything counts AST call nodes.
	for _, hit := range javaRegexRisks(strings.Join(masked, "\n"), strings.Join(raw, "\n")) {
		add(hit.title, "high", hit.line, 1)
	}
	out := make([]model.Risk, 0, len(order))
	for _, title := range order {
		out = append(out, *byTitle[title])
	}
	return out
}

// stripBlockComments 清空 /* ... */ 注释（可能跨行），避免 JSDoc 里的
// 符号（/** 的 **）被风险正则当成代码。
func stripBlockComments(lines []string) []string {
	out := make([]string, len(lines))
	inBlock := false
	for i, line := range lines {
		var b strings.Builder
		var quote byte
		esc := false
		for j := 0; j < len(line); {
			if inBlock {
				if k := strings.Index(line[j:], "*/"); k >= 0 {
					j += k + 2
					inBlock = false
					continue
				}
				break
			}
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
				j++
				continue
			}
			if c == '"' || c == '\'' {
				quote = c
				b.WriteByte(c)
				j++
				continue
			}
			if c == '/' && j+1 < len(line) && line[j+1] == '*' {
				inBlock = true
				j += 2
				continue
			}
			b.WriteByte(c)
			j++
		}
		out[i] = b.String()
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
