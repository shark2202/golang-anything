package pyparse

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang-anything/internal/model"
	walkpkg "golang-anything/internal/walk"
)

// TestCall 是 pytest 测试函数里一次可以录制下来的调用：函数名和
// JSON 能表达的字面量参数。
type TestCall struct {
	Fn     string
	Args   []any
	Kwargs map[string]any
	File   string
	Line   int
}

// Harvest 是从测试文件中收集到的调用。
type Harvest struct {
	Calls   []TestCall
	Files   []string
	Skipped int // 看到了导出的调用，但参数不是字面量
}

var testDefRe = regexp.MustCompile(`^\s*(?:async\s+)?def\s+(test[A-Za-z0-9_]*)\s*\(`)

var skipTestDirs = map[string]bool{
	"__pycache__":  true,
	"node_modules": true,
	".venv":        true,
	"venv":         true,
	"env":          true,
	"build":        true,
	"dist":         true,
	".tox":         true,
	".mypy_cache":  true,
}

// HarvestTests 在 root 下读取 pytest 约定命名的测试文件（test_*.py 和
// *_test.py），收集测试函数中对 exported 中函数的字面量调用。它不运行
// 测试，也不猜测表达式的值：只有导入关系明确、参数是纯字面量的调用才会
// 返回。模块导入按 module 的完整点分路径、相对导入和模块自身的包名匹配。
func HarvestTests(root, module string, exported []string) (Harvest, error) {
	var out Harvest
	set := map[string]bool{}
	for _, name := range exported {
		set[name] = true
	}
	if len(set) == 0 {
		return out, nil
	}
	last := module
	if i := strings.LastIndexByte(last, '.'); i >= 0 {
		last = last[i+1:]
	}
	var files []string
	err := walkpkg.Walk(root, func(name string) bool { return skipTestDirs[name] },
		func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			base := d.Name()
			if strings.HasSuffix(base, ".py") && (strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py")) {
				files = append(files, path)
			}
			return nil
		})
	if err != nil {
		return out, err
	}
	sort.Strings(files)
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			return out, err
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			rel = file
		}
		calls, skipped := harvestFile(string(src), strings.ReplaceAll(rel, string(filepath.Separator), "/"), module, last, set)
		if len(calls) > 0 {
			out.Files = append(out.Files, strings.ReplaceAll(rel, string(filepath.Separator), "/"))
		}
		out.Calls = append(out.Calls, calls...)
		out.Skipped += skipped
	}
	return out, nil
}

func harvestFile(src, rel, module, last string, exported map[string]bool) ([]TestCall, int) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	direct, prefixes := imports(lines, module, last, exported)
	var calls []TestCall
	skipped := 0
	for i := 0; i < len(lines); i++ {
		if !testDefRe.MatchString(lines[i]) {
			continue
		}
		_, defEnd, ok := scanDef(lines, i)
		if !ok {
			continue
		}
		bodyStart, bodyEnd := testBody(lines, defEnd)
		if bodyStart < 0 {
			i = defEnd
			continue
		}
		text := strings.Join(lines[bodyStart:bodyEnd], "\n")
		found, skip := scanCalls(text, bodyStart+1, direct, prefixes, exported)
		for j := range found {
			found[j].File = rel
		}
		calls = append(calls, found...)
		skipped += skip
		i = bodyEnd - 1
	}
	return calls, skipped
}

// testBody 返回测试函数体第一行、结束行（不含）。函数体写在
// def 同一行（def test(): pass）时返回 -1，留作限制。
func testBody(lines []string, defEnd int) (int, int) {
	start := defEnd + 1
	for start < len(lines) && strings.TrimSpace(stripComment(lines[start])) == "" {
		start++
	}
	if start >= len(lines) {
		return -1, -1
	}
	bodyIndent := indent(lines[start])
	if bodyIndent == 0 {
		return -1, -1
	}
	end := start
	for end < len(lines) {
		if strings.TrimSpace(stripComment(lines[end])) == "" {
			end++
			continue
		}
		if indent(lines[end]) < bodyIndent {
			break
		}
		end++
	}
	return start, end
}

// imports 读取 import 和 from ... import ... 语句，建立本地名到导出函数
// 以及本地名到模块对象的映射。
func imports(lines []string, module, last string, exported map[string]bool) (map[string]string, map[string]bool) {
	direct := map[string]string{}
	prefixes := map[string]bool{}
	for i := 0; i < len(lines); i++ {
		code := strings.TrimSpace(stripComment(lines[i]))
		switch {
		case strings.HasPrefix(code, "from "):
			stmt := code
			for !parensBalanced(stmt) && i+1 < len(lines) {
				i++
				stmt += " " + strings.TrimSpace(stripComment(lines[i]))
			}
			fromImport(stmt, module, last, exported, direct, prefixes)
		case strings.HasPrefix(code, "import "):
			stmt := code
			for !parensBalanced(stmt) && i+1 < len(lines) {
				i++
				stmt += " " + strings.TrimSpace(stripComment(lines[i]))
			}
			plainImport(stmt, module, prefixes)
		}
	}
	return direct, prefixes
}

func fromImport(stmt, module, last string, exported map[string]bool, direct map[string]string, prefixes map[string]bool) {
	rest := strings.TrimSpace(strings.TrimPrefix(stmt, "from "))
	idx := topLevelIndex(rest, " import ")
	if idx < 0 {
		return
	}
	source := strings.TrimSpace(rest[:idx])
	items := strings.TrimSpace(rest[idx+len(" import "):])
	items = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(items, "("), ")"))
	matches := sourceMatches(source, module, last)
	relative := strings.HasPrefix(source, ".")
	for _, item := range splitTop(items, ',') {
		item = strings.TrimSpace(item)
		if item == "" || item == "*" || strings.HasPrefix(item, "(") {
			continue
		}
		name, alias := item, ""
		if left, right, ok := cutWord(item, " as "); ok {
			name, alias = strings.TrimSpace(left), strings.TrimSpace(right)
		}
		local := name
		if alias != "" {
			local = alias
		}
		if exported[name] && matches {
			direct[local] = name
			continue
		}
		// from . import mod / from pkg import mod 绑定模块对象本身。
		if name == last && (relative || sourceMatches(source, modulePackage(module), last)) {
			prefixes[local] = true
		}
	}
}

func plainImport(stmt, module string, prefixes map[string]bool) {
	rest := strings.TrimSpace(strings.TrimPrefix(stmt, "import "))
	for _, item := range splitTop(rest, ',') {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name, alias := item, ""
		if left, right, ok := cutWord(item, " as "); ok {
			name, alias = strings.TrimSpace(left), strings.TrimSpace(right)
		}
		if name != module {
			continue
		}
		if alias != "" {
			prefixes[alias] = true
			continue
		}
		prefixes[module] = true
		if i := strings.IndexByte(module, '.'); i > 0 {
			prefixes[module[:i]] = true
		}
	}
}

// sourceMatches 判断 import 的来源是否指向 module。相对导入
// （from .mod import f）只接受最后一段，避免误认另一个同名包。
func sourceMatches(source, module, last string) bool {
	if source == module {
		return true
	}
	if strings.HasPrefix(source, ".") {
		clean := strings.TrimLeft(source, ".")
		if clean == "" {
			return true
		}
		return clean == last || strings.HasSuffix(module, "."+clean)
	}
	return false
}

func modulePackage(module string) string {
	if i := strings.LastIndexByte(module, '.'); i >= 0 {
		return module[:i]
	}
	return module
}

func cutWord(s, sep string) (string, string, bool) {
	idx := topLevelIndex(s, sep)
	if idx < 0 {
		return s, "", false
	}
	return s[:idx], s[idx+len(sep):], true
}

// topLevelIndex 在括号深度为零、引号之外查找子串。
func topLevelIndex(s, sub string) int {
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
		case '\'', '"':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && strings.HasPrefix(s[i:], sub) {
				return i
			}
		}
	}
	return -1
}

func splitTop(s string, sep rune) []string {
	return model.SplitTop(s, sep)
}

func parensBalanced(s string) bool {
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
		case '\'', '"':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		}
	}
	return depth <= 0
}

// scanCalls 在测试函数体文本里查找调用。已知的导出函数名（直接导入或
// 模块属性）后跟字面量参数时才产生用例；其余调用只计数。
func scanCalls(text string, baseLine int, direct map[string]string, prefixes map[string]bool, exported map[string]bool) ([]TestCall, int) {
	var calls []TestCall
	skipped := 0
	for i := 0; i < len(text); {
		c := text[i]
		if c == '#' {
			for i < len(text) && text[i] != '\n' {
				i++
			}
			continue
		}
		if c == '\'' || c == '"' {
			i = skipString(text, i)
			continue
		}
		if !isIdentStart(c) {
			i++
			continue
		}
		start := i
		parts, end := readChain(text, i)
		if len(parts) == 0 {
			i = start + 1
			continue
		}
		after := skipSpaces(text, end)
		if after >= len(text) || text[after] != '(' {
			i = end
			continue
		}
		if prevWord(text, start) == "def" {
			i = end
			continue
		}
		fn := ""
		if len(parts) == 1 {
			fn = direct[parts[0]]
		} else {
			prefix := strings.Join(parts[:len(parts)-1], ".")
			if prefixes[prefix] && exported[parts[len(parts)-1]] {
				fn = parts[len(parts)-1]
			}
		}
		if fn == "" {
			i = end
			continue
		}
		close := matchParen(text, after)
		if close < 0 {
			i = after + 1
			continue
		}
		args, kwargs, ok := parseCallArgs(text[after+1 : close])
		if !ok {
			skipped++
			i = after + 1
			continue
		}
		line := baseLine + strings.Count(text[:start], "\n")
		calls = append(calls, TestCall{Fn: fn, Args: args, Kwargs: kwargs, Line: line})
		i = close + 1
	}
	return calls, skipped
}

func skipString(s string, i int) int {
	quote := s[i]
	n := 1
	if i+2 < len(s) && s[i+1] == quote && s[i+2] == quote {
		quote = 0 // triple quote marker, handled below
		n = 3
	}
	if n == 3 {
		end := strings.Index(s[i+3:], strings.Repeat(string(s[i]), 3))
		if end < 0 {
			return len(s)
		}
		return i + 3 + end + 3
	}
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case quote:
			return j + 1
		}
	}
	return len(s)
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isIdentByte(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9'
}

func readChain(s string, i int) ([]string, int) {
	var parts []string
	for {
		j := i
		for j < len(s) && isIdentByte(s[j]) {
			j++
		}
		if j == i {
			return parts, i
		}
		parts = append(parts, s[i:j])
		k := skipSpaces(s, j)
		if k >= len(s) || s[k] != '.' {
			return parts, j
		}
		k = skipSpaces(s, k+1)
		if k >= len(s) || !isIdentStart(s[k]) {
			return parts, j
		}
		i = k
	}
}

func skipSpaces(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	return i
}

func prevWord(s string, i int) string {
	j := i
	for j > 0 && (s[j-1] == ' ' || s[j-1] == '\t') {
		j--
	}
	end := j
	for j > 0 && isIdentByte(s[j-1]) {
		j--
	}
	if j == end {
		return ""
	}
	return s[j:end]
}

// parseCallArgs 只接受 JSON 能承载的纯字面量：None/True/False、数字、
// 字符串，以及由它们组成的 list/tuple/dict。
func parseCallArgs(text string) ([]any, map[string]any, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil, true
	}
	parts := splitTop(text, ',')
	var args []any
	kwargs := map[string]any{}
	seenKeyword := false
	for idx, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			if idx == len(parts)-1 {
				continue // 允许尾随逗号：f(1,)
			}
			return nil, nil, false
		}
		if strings.HasPrefix(part, "*") {
			return nil, nil, false
		}
		if name, value, ok := splitKeyword(part); ok {
			v, ok := parseLiteral(value)
			if !ok {
				return nil, nil, false
			}
			kwargs[name] = v
			seenKeyword = true
			continue
		}
		if seenKeyword {
			return nil, nil, false
		}
		v, ok := parseLiteral(part)
		if !ok {
			return nil, nil, false
		}
		args = append(args, v)
	}
	if len(kwargs) == 0 {
		kwargs = nil
	}
	return args, kwargs, true
}

func splitKeyword(s string) (string, string, bool) {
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
		case '\'', '"':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '=':
			if depth != 0 {
				continue
			}
			if i+1 < len(s) && s[i+1] == '=' {
				return "", "", false
			}
			if i > 0 && strings.ContainsRune("=!<>:", rune(s[i-1])) {
				return "", "", false
			}
			name := strings.TrimSpace(s[:i])
			if !identRe.MatchString(name) {
				return "", "", false
			}
			return name, strings.TrimSpace(s[i+1:]), true
		}
	}
	return "", "", false
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var (
	intLitRe   = regexp.MustCompile(`^[+-]?(?:0[xX][0-9a-fA-F_]+|0[oO][0-7_]+|0[bB][01_]+|[0-9][0-9_]*)$`)
	floatLitRe = regexp.MustCompile(`^[+-]?(?:(?:[0-9][0-9_]*)?\.[0-9][0-9_]*|[0-9][0-9_]*\.)(?:[eE][+-]?[0-9_]+)?$|^[+-]?[0-9][0-9_]*[eE][+-]?[0-9_]+$`)
)

func parseLiteral(s string) (any, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	switch s {
	case "None":
		return nil, true
	case "True":
		return true, true
	case "False":
		return false, true
	}
	if s[0] == '\'' || s[0] == '"' || (len(s) > 1 && (s[0] == 'r' || s[0] == 'R' || s[0] == 'u' || s[0] == 'U') && (s[1] == '\'' || s[1] == '"')) {
		return parseStringLiteral(s)
	}
	if intLitRe.MatchString(s) {
		text := strings.ReplaceAll(s, "_", "")
		value, err := strconv.ParseInt(text, 0, 64)
		if err == nil {
			return value, true
		}
		// Python 的 int 可以超出 int64；端口用 int64，超出范围的调用跳过。
		return nil, false
	}
	if floatLitRe.MatchString(s) {
		value, err := strconv.ParseFloat(strings.ReplaceAll(s, "_", ""), 64)
		if err == nil {
			return value, true
		}
		return nil, false
	}
	switch s[0] {
	case '[':
		if !enclosed(s, '[', ']') {
			return nil, false
		}
		return parseSequence(s[1 : len(s)-1])
	case '(':
		if !enclosed(s, '(', ')') {
			return nil, false
		}
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" {
			return []any{}, true
		}
		if !strings.Contains(inner, ",") {
			return parseLiteral(inner) // (x) 是分组，不是 tuple
		}
		return parseSequence(inner)
	case '{':
		if !enclosed(s, '{', '}') {
			return nil, false
		}
		return parseDict(s[1 : len(s)-1])
	}
	return nil, false
}

func enclosed(s string, open, close byte) bool {
	if len(s) < 2 || s[0] != open {
		return false
	}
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
		case '\'', '"':
			quote = c
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return i == len(s)-1
			}
		}
	}
	return false
}

func parseSequence(inner string) (any, bool) {
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return []any{}, true
	}
	parts := splitTop(inner, ',')
	items := make([]any, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue // 允许尾随逗号
		}
		item, ok := parseLiteral(part)
		if !ok {
			return nil, false
		}
		items = append(items, item)
	}
	return items, true
}

func parseDict(inner string) (any, bool) {
	inner = strings.TrimSpace(inner)
	out := map[string]any{}
	if inner == "" {
		return out, true
	}
	for _, part := range splitTop(inner, ',') {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		idx := topLevelIndex(part, ":")
		if idx < 0 {
			return nil, false // set 字面量或 **展开
		}
		key, ok := parseLiteral(strings.TrimSpace(part[:idx]))
		if !ok {
			return nil, false
		}
		name, ok := key.(string)
		if !ok {
			return nil, false // JSON 对象的键必须是字符串
		}
		value, ok := parseLiteral(strings.TrimSpace(part[idx+1:]))
		if !ok {
			return nil, false
		}
		out[name] = value
	}
	return out, true
}

func parseStringLiteral(s string) (any, bool) {
	raw := false
	for len(s) > 0 {
		switch s[0] {
		case 'r', 'R':
			raw = true
			s = s[1:]
			continue
		case 'u', 'U':
			s = s[1:]
			continue
		case 'b', 'B', 'f', 'F':
			return nil, false // bytes/f-string 不是 JSON 字面量
		}
		break
	}
	if len(s) < 2 || (s[0] != '\'' && s[0] != '"') {
		return nil, false
	}
	quote := s[0]
	body := s[1:]
	triple := false
	if strings.HasPrefix(body, string([]byte{quote, quote})) {
		triple = true
		body = body[2:]
	}
	if triple {
		if !strings.HasSuffix(body, string([]byte{quote, quote, quote})) {
			return nil, false
		}
		body = body[:len(body)-3]
	} else {
		if len(body) == 0 || body[len(body)-1] != quote {
			return nil, false
		}
		body = body[:len(body)-1]
	}
	if raw {
		if strings.IndexByte(body, quote) >= 0 {
			return nil, false
		}
		return body, true
	}
	return decodeEscapes(body)
}

func decodeEscapes(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			return "", false
		}
		switch s[i] {
		case '\\', '\'', '"':
			b.WriteByte(s[i])
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '0':
			b.WriteByte(0)
		case 'a':
			b.WriteByte(7)
		case 'b':
			b.WriteByte(8)
		case 'f':
			b.WriteByte(12)
		case 'v':
			b.WriteByte(11)
		case 'x':
			if i+2 >= len(s) {
				return "", false
			}
			value, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
			if err != nil {
				return "", false
			}
			b.WriteByte(byte(value))
			i += 2
		case 'u', 'U':
			n := 4
			if s[i] == 'U' {
				n = 8
			}
			if i+n >= len(s) {
				return "", false
			}
			value, err := strconv.ParseUint(s[i+1:i+1+n], 16, 32)
			if err != nil {
				return "", false
			}
			b.WriteRune(rune(value))
			i += n
		default:
			// 未知转义在不同 Python 版本/警告设置下行为不同；跳过整个调用。
			return "", false
		}
	}
	return b.String(), true
}
