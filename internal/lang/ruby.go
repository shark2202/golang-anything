package lang

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"golang-anything/internal/drivers"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

type rubyAdapter struct{}

func (rubyAdapter) Lang() model.Lang { return model.Ruby }

func (rubyAdapter) Extensions() []string { return []string{".rb"} }

func (rubyAdapter) SourceRoot(root, _ string) string { return root }

func (a rubyAdapter) Parse(relPath string, src []byte) model.Unit { return parseRuby(relPath, src) }

func (a rubyAdapter) Record(work string, m model.Manifest, casesIn, out string, opts Options) error {
	driver := filepath.Join(work, "record_driver.rb")
	if err := os.WriteFile(driver, []byte(drivers.RubyRecord), 0o644); err != nil {
		return err
	}
	ruby := opts.Ruby
	if ruby == "" {
		ruby = "ruby"
	}
	cmd := exec.Command(ruby, driver, m.SourceRoot, m.Unit, casesIn, out, m.Module)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "CI=1")
	output, err := proc.Run(cmd, opts.Timeout)
	if err != nil {
		return &driveError{what: "Ruby 驱动失败", err: err, output: output}
	}
	return nil
}

type rubyYard struct {
	params map[string]model.Type
	ret    model.Type
	hasRet bool
}

func parseRuby(relPath string, src []byte) model.Unit {
	lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	unit := model.Unit{
		Lang:    model.Ruby,
		Path:    relPath,
		Module:  strings.TrimSuffix(relPath, filepath.Ext(relPath)),
		Package: model.PackageName(relPath),
		Lines:   len(lines),
		Text:    string(src),
	}
	module := ""
	class := ""
	moduleFunction := false
	moduleFnNames := map[string]bool{}
	var yard rubyYard
	for i, line := range lines {
		raw := strings.TrimSpace(line)
		if strings.HasPrefix(raw, "#") {
			parseYard(raw, &yard)
			continue
		}
		trimmed := strings.TrimSpace(stripRubyComment(line))
		if trimmed == "" {
			continue
		}
		indent := rubyIndent(line)
		if trimmed == "module_function" || strings.HasPrefix(trimmed, "module_function ") {
			moduleFunction = true
			for _, name := range strings.Fields(strings.TrimPrefix(trimmed, "module_function")) {
				moduleFnNames[strings.TrimPrefix(name, ":")] = true
			}
			continue
		}
		if indent == 0 {
			if strings.HasPrefix(trimmed, "module ") {
				module = strings.TrimSpace(strings.TrimPrefix(trimmed, "module "))
				class = ""
				moduleFunction = false
				yard = rubyYard{}
				continue
			}
			if strings.HasPrefix(trimmed, "class ") {
				class = strings.TrimSpace(strings.TrimPrefix(trimmed, "class "))
				if j := strings.Index(class, "<"); j >= 0 {
					class = strings.TrimSpace(class[:j])
				}
				module = ""
				moduleFunction = false
				yard = rubyYard{}
				continue
			}
			if trimmed == "end" {
				module = ""
				class = ""
				moduleFunction = false
			}
		}
		if !strings.HasPrefix(trimmed, "def ") {
			if !strings.HasPrefix(trimmed, "#") {
				yard = rubyYard{}
			}
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "def "))
		receiver := module
		if class != "" {
			receiver = class
		}
		instanceMethod := false
		if strings.HasPrefix(rest, "self.") {
			rest = strings.TrimPrefix(rest, "self.")
		} else if class != "" {
			instanceMethod = true
		} else if module != "" && !moduleFunction && !moduleFnNames[restName(rest)] {
			instanceMethod = true
		}
		name, paramsText := rubyNameParams(rest)
		if name == "" {
			yard = rubyYard{}
			continue
		}
		params, variadic, keyword, block := parseRubyParams(paramsText, yard.params)
		fn := model.Func{
			Name:     name,
			GoName:   model.GoName(name),
			Params:   params,
			Fallible: true,
			Static:   true,
			Receiver: receiver,
			Line:     i + 1,
		}
		switch {
		case instanceMethod:
			fn.Kept = "实例方法"
		case variadic:
			fn.Kept = "可变参数"
		case keyword:
			fn.Kept = "关键字参数"
		case block:
			fn.Kept = "块参数"
		}
		if yard.hasRet {
			if yard.ret.Kind != model.Void {
				fn.Results = []model.Type{yard.ret}
			}
		} else {
			fn.Results = []model.Type{{Kind: model.Any}}
		}
		unit.Funcs = append(unit.Funcs, fn)
		yard = rubyYard{}
	}
	unit.Risks = rubyRisks(lines)
	if len(unit.Funcs) > 0 && unit.Funcs[0].Receiver != "" {
		unit.Module = unit.Funcs[0].Receiver
	}
	return unit
}

func restName(rest string) string {
	name, _ := rubyNameParams(rest)
	return name
}

func rubyNameParams(rest string) (string, string) {
	rest = strings.TrimSpace(rest)
	open := strings.IndexByte(rest, '(')
	if open < 0 {
		return strings.TrimSpace(rest), ""
	}
	close := strings.LastIndexByte(rest, ')')
	if close < open {
		return strings.TrimSpace(rest[:open]), ""
	}
	return strings.TrimSpace(rest[:open]), strings.TrimSpace(rest[open+1 : close])
}

func parseRubyParams(text string, types map[string]model.Type) ([]model.Param, bool, bool, bool) {
	var out []model.Param
	variadic, keyword, block := false, false, false
	for _, part := range model.SplitTop(text, ',') {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		switch {
		case strings.HasPrefix(part, "&"):
			block = true
			continue
		case strings.HasPrefix(part, "**"):
			keyword = true
			continue
		case strings.HasPrefix(part, "*"):
			variadic = true
			continue
		}
		left, _, hasDefault := splitFirst(part, '=')
		name := strings.TrimSpace(left)
		if strings.HasSuffix(name, ":") {
			keyword = true
			name = strings.TrimSuffix(name, ":")
		}
		if i := strings.IndexByte(name, ':'); i >= 0 {
			name = strings.TrimSpace(name[:i])
		}
		if name == "" {
			continue
		}
		t, ok := types[name]
		if !ok {
			if hasDefault {
				t = inferRuby(left)
			} else {
				t = model.Type{Kind: model.Any}
			}
		}
		out = append(out, model.Param{Name: name, Type: t, HasDefault: false})
	}
	return out, variadic, keyword, block
}

func inferRuby(expr string) model.Type {
	expr = strings.TrimSpace(expr)
	switch {
	case expr == "nil":
		return model.Type{Kind: model.Optional, Elem: &model.Type{Kind: model.Any}}
	case expr == "true" || expr == "false":
		return model.Type{Kind: model.Bool}
	case strings.HasPrefix(expr, `"`) || strings.HasPrefix(expr, `'`) || strings.HasPrefix(expr, ":"):
		return model.Type{Kind: model.String}
	case isNumberText(expr):
		return model.Type{Kind: model.Int64}
	}
	return model.Type{Kind: model.Any}
}

func parseYard(line string, yard *rubyYard) {
	if yard.params == nil {
		yard.params = map[string]model.Type{}
	}
	text := strings.TrimSpace(strings.TrimPrefix(line, "#"))
	switch {
	case strings.HasPrefix(text, "@param "):
		rest := strings.TrimSpace(strings.TrimPrefix(text, "@param "))
		name := rest
		if i := strings.IndexAny(rest, " \t"); i >= 0 {
			name = rest[:i]
			rest = strings.TrimSpace(rest[i:])
		}
		typ := strings.TrimSpace(rest)
		typ = strings.TrimPrefix(typ, "[")
		typ = strings.TrimSuffix(typ, "]")
		yard.params[strings.TrimSuffix(name, ":")] = model.ParseRubyType(typ)
	case strings.HasPrefix(text, "@return "):
		typ := strings.TrimSpace(strings.TrimPrefix(text, "@return "))
		typ = strings.TrimPrefix(typ, "[")
		typ = strings.TrimSuffix(typ, "]")
		yard.ret = model.ParseRubyType(typ)
		yard.hasRet = true
	}
}

func rubyIndent(line string) int {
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

func stripRubyComment(line string) string {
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
			// `#{...}` is an interpolation; maskRubyStringsLine keeps those
			// expressions visible, and their `#` is not a comment.
			if i+1 < len(line) && line[i+1] == '{' {
				continue
			}
			return line[:i]
		}
	}
	return line
}

type rubyRisk struct {
	title    string
	severity string
	re       *regexp.Regexp
}

var rubyRisksList = []rubyRisk{
	{"动态代码（eval）", "high", regexp.MustCompile(`\b(eval|instance_exec|class_eval)\b`)},
	{"动态类型", "medium", regexp.MustCompile(`^\s*def\s`)},
	{"动态正则", "high", regexp.MustCompile(`Regexp\.new\s*\(`)},
	{"异常", "low", regexp.MustCompile(`\b(raise|fail|rescue|ensure)\b`)},
	{"空引用", "medium", regexp.MustCompile(`\bnil\b`)},
	{"有序集合顺序", "medium", regexp.MustCompile(`\b(sort_by|sort|uniq|group_by|tally)\b|\{[^}]*=>|\{[^}]*\w+:\s`)},
	{"整数宽度与溢出", "medium", regexp.MustCompile(`\*\*|<<`)},
	{"除法与取模", "medium", regexp.MustCompile(`\w\s*/\s*\w|%`)},
	{"生成器", "medium", regexp.MustCompile(`\byield\b`)},
	{"类继承", "medium", regexp.MustCompile(`^\s*class\s+\w+\s*<`)},
	{"JSON 往返", "low", regexp.MustCompile(`\bJSON\.(parse|generate|dump)\b`)},
	{"字符串偏移与切片", "high", regexp.MustCompile(`\w\s*\[[^\]]*\]`)},
	{"反射与原型", "medium", regexp.MustCompile(`\.(method|singleton_method|send|public_send|__send__)\s*\(|\b(is_a\?|kind_of\?|instance_of\?|respond_to\?|instance_variable_get|const_get)\b`)},
	{"运行时修改代码", "high", regexp.MustCompile(`\b(define_method|method_missing|respond_to_missing\?|instance_eval|class_eval|module_eval|const_set|remove_method|alias_method|prepend|instance_variable_set|singleton_class)\b`)},
	{"并发", "medium", regexp.MustCompile(`\b(Thread|Mutex|Queue|Ractor)\b`)},
}

// 回调按 rust-anything 的 AST 节点计数：block、do_block、lambda 各算一次；
// `->(...) { }` 是 lambda 加 block，算两次；`lambda { }` 只有 lambda 节点，
// 算一次。哈希字面量不是 block。
var (
	rubyDoBlock     = regexp.MustCompile(`\bdo\b`)
	rubyBrace       = regexp.MustCompile(`\{`)
	rubyArrowLambda = regexp.MustCompile(`->`)
	rubyLambda      = regexp.MustCompile(`\blambda\b`)
	rubyControlDo   = regexp.MustCompile(`^(?:while|until|for)\b`)
)

// rubyHeredoc is one `<<~ID` / `<<-ID` / `<<ID` start on a line.
type rubyHeredoc struct {
	id string
}

func isRubyIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isRubyIdentByte(c byte) bool {
	return isRubyIdentStart(c) || c >= '0' && c <= '9'
}

// rubyHeredocStarts finds heredoc openers on one line and the spans that cover
// their markers, so `<<~SQL` itself is not read as a shift. A quoted
// delimiter (`<<-'TXT'`) is part of the marker, not a string to skip.
func rubyHeredocStarts(code string) (specs []rubyHeredoc, spans [][2]int) {
	for i := 0; i < len(code); {
		c := code[i]
		if c == '\'' || c == '"' || c == '`' {
			// Skip an ordinary string so `<` inside it is not a heredoc.
			quote := c
			i++
			for i < len(code) {
				if code[i] == '\\' && i+1 < len(code) {
					i += 2
					continue
				}
				if code[i] == quote {
					i++
					break
				}
				i++
			}
			continue
		}
		if c != '<' || i+1 >= len(code) || code[i+1] != '<' {
			i++
			continue
		}
		j := i + 2
		if j < len(code) && (code[j] == '~' || code[j] == '-') {
			j++
		}
		if j >= len(code) {
			i++
			continue
		}
		var id string
		end := -1
		switch q := code[j]; {
		case q == '\'' || q == '"' || q == '`':
			if k := strings.IndexByte(code[j+1:], q); k >= 0 {
				id = code[j+1 : j+1+k]
				end = j + 1 + k + 1
			}
		case isRubyIdentStart(q):
			k := j
			for k < len(code) && isRubyIdentByte(code[k]) {
				k++
			}
			id = code[j:k]
			end = k
		}
		if id == "" || end < 0 {
			i++
			continue
		}
		specs = append(specs, rubyHeredoc{id: id})
		spans = append(spans, [2]int{i, end})
		i = end
	}
	return specs, spans
}

// maskRubyHeredocs removes heredoc bodies (and their markers) while keeping the
// line count. Ruby heredoc bodies are string content, not code: `nil`, `%` or
// `def` in SQL must not become risks.
func maskRubyHeredocs(lines []string) []string {
	out := make([]string, len(lines))
	var pending []rubyHeredoc
	for i, line := range lines {
		if len(pending) > 0 {
			if strings.TrimSpace(line) == pending[0].id {
				pending = pending[1:]
			}
			out[i] = ""
			continue
		}
		specs, spans := rubyHeredocStarts(stripRubyComment(line))
		if len(specs) == 0 {
			out[i] = line
			continue
		}
		b := []byte(line)
		for _, span := range spans {
			for j := span[0]; j < span[1] && j < len(b); j++ {
				b[j] = ' '
			}
		}
		out[i] = string(b)
		pending = specs
	}
	return out
}

// maskRubyStringsLine masks quoted string contents on one line; the state is
// carried by the caller for strings that span lines. Double-quoted and
// backtick strings interpolate, so `#{...}` expressions stay visible: they are
// code that rust-anything's AST still visits. Single-quoted strings do not
// interpolate.
func maskRubyStringsLine(line string, state *byte) string {
	var b strings.Builder
	b.Grow(len(line))
	quote := byte(0)
	if state != nil {
		quote = *state
	}
	esc := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if esc {
				b.WriteByte(' ')
				esc = false
				continue
			}
			if c == '\\' {
				b.WriteByte(' ')
				esc = true
				continue
			}
			if (quote == '"' || quote == '`') && c == '#' && i+1 < len(line) && line[i+1] == '{' {
				end := rubyInterpolationEnd(line, i)
				b.WriteString(line[i:end])
				i = end - 1
				continue
			}
			b.WriteByte(' ')
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '%' {
			if out, end, ok := maskRubyPercentLiteral(line, i); ok {
				b.WriteString(out)
				i = end - 1
				continue
			}
		}
		if c == '"' || c == '\'' || c == '`' {
			quote = c
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(c)
	}
	if state != nil {
		*state = quote
	}
	return b.String()
}

// rubyInterpolationEnd returns the index just past the `}` that closes the
// `#{` at start. Nested braces and quoted strings inside the expression are
// skipped so a `}` in a string does not close it early.
func rubyInterpolationEnd(line string, start int) int {
	depth := 1
	for i := start + 2; i < len(line); {
		switch c := line[i]; c {
		case '\\':
			i += 2
		case '\'', '"', '`':
			quote := c
			i++
			for i < len(line) {
				if line[i] == '\\' && i+1 < len(line) {
					i += 2
					continue
				}
				if line[i] == quote {
					i++
					break
				}
				i++
			}
		case '{':
			depth++
			i++
		case '}':
			depth--
			i++
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return len(line)
}

// rubyPercentCanStart separates `%q(...)` literals from the modulo operator:
// after a value (`a % q(b)`, `f(x) % 2`) `%` is modulo; after an operator,
// `=`, comma or keyword it starts a literal.
func rubyPercentCanStart(line string, at int) bool {
	i := at - 1
	for i >= 0 && (line[i] == ' ' || line[i] == '\t') {
		i--
	}
	if i < 0 {
		return true
	}
	switch c := line[i]; {
	case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_':
		switch rubyLastWord(line[:i+1]) {
		case "return", "when", "then", "else", "yield", "raise", "and", "or", "not", "print", "puts":
			return true
		}
		return false
	}
	return true
}

// maskRubyPercentLiteral masks a `%Q(...)`-style literal starting at start and
// returns the replacement text and the index just past it. Interpolating
// forms (%Q, %W, %I, %x, %r) keep `#{...}` expressions visible.
func maskRubyPercentLiteral(line string, start int) (string, int, bool) {
	if start+2 >= len(line) {
		return "", 0, false
	}
	kind := line[start+1]
	if !strings.ContainsRune("QqWwIiRrXxSs", rune(kind)) {
		return "", 0, false
	}
	if !rubyPercentCanStart(line, start) {
		return "", 0, false
	}
	open := line[start+2]
	close := open
	paired := false
	switch open {
	case '(':
		close, paired = ')', true
	case '[':
		close, paired = ']', true
	case '{':
		close, paired = '}', true
	case '<':
		close, paired = '>', true
	}
	interp := strings.ContainsRune("QWIrx", rune(kind))
	var b strings.Builder
	b.WriteString("   ") // %, kind and opening delimiter are syntax
	i := start + 3
	depth := 0
	for i < len(line) {
		c := line[i]
		if c == '\\' && i+1 < len(line) {
			b.WriteString("  ")
			i += 2
			continue
		}
		if interp && c == '#' && i+1 < len(line) && line[i+1] == '{' {
			end := rubyInterpolationEnd(line, i)
			b.WriteString(line[i:end])
			i = end
			continue
		}
		if paired && c == open {
			depth++
			b.WriteByte(' ')
			i++
			continue
		}
		if c == close {
			if depth > 0 {
				depth--
				b.WriteByte(' ')
				i++
				continue
			}
			b.WriteByte(' ')
			i++
			return b.String(), i, true
		}
		b.WriteByte(' ')
		i++
	}
	return b.String(), i, true
}

// maskRubyStrings masks string literals across lines (a quoted string may span
// a newline), then strips comments; `#` inside a string is already a space.
func maskRubyStrings(lines []string) []string {
	out := make([]string, len(lines))
	var state byte
	for i, line := range lines {
		masked := maskRubyStringsLine(line, &state)
		out[i] = stripRubyComment(masked)
	}
	return out
}

// maskRubyRegexBodies blanks regex literal patterns for risk patterns, so
// keywords inside `/nil|throw/` are not risks. Regex feature checks use the
// unmodified line.
func maskRubyRegexBodies(line string) string {
	matches := tsRegexLiteral.FindAllStringSubmatchIndex(line, -1)
	if len(matches) == 0 {
		return line
	}
	b := []byte(line)
	for _, m := range matches {
		for _, span := range [][2]int{{m[2], m[3]}, {m[4], m[5]}} {
			for i := span[0]; i >= 0 && i < span[1] && i < len(b); i++ {
				b[i] = ' '
			}
		}
	}
	return string(b)
}

func rubyLastWord(s string) string {
	s = strings.TrimRight(s, " \t")
	i := len(s)
	for i > 0 && (s[i-1] == '_' || s[i-1] >= 'a' && s[i-1] <= 'z' ||
		s[i-1] >= 'A' && s[i-1] <= 'Z' || s[i-1] >= '0' && s[i-1] <= '9') {
		i--
	}
	return s[i:]
}

// rubyBraceIsBlock separates a block (`items.each { ... }`) from a hash
// literal (`{a: 1}`, `x = {`, `foo({...})`).
func rubyBraceIsBlock(prefix string) bool {
	prefix = strings.TrimRight(prefix, " \t")
	if prefix == "" {
		return false
	}
	// `#{...}` is an interpolation expression, not a block.
	if prefix[len(prefix)-1] == '#' {
		return false
	}
	switch prefix[len(prefix)-1] {
	case '=', '(', '[', ',', ':', '|', '?', '{':
		return false
	}
	switch rubyLastWord(prefix) {
	case "return", "when", "then", "else", "yield", "raise":
		return false
	}
	return true
}

// rubyCallbackHits counts the AST nodes rust-anything records as callbacks:
// blocks (brace and do), lambdas and arrow lambdas.
func rubyCallbackHits(code string) int {
	hits := 0
	for _, m := range rubyArrowLambda.FindAllStringIndex(code, -1) {
		_ = m
		hits++
	}
	for _, m := range rubyLambda.FindAllStringIndex(code, -1) {
		_ = m
		hits++
	}
	for _, m := range rubyDoBlock.FindAllStringIndex(code, -1) {
		start, end := m[0], m[1]
		p := start - 1
		for p >= 0 && (code[p] == ' ' || code[p] == '\t') {
			p--
		}
		if p >= 0 && strings.ContainsRune(":.@$", rune(code[p])) {
			continue // `:do`, `x.do`: a symbol or a method call, not a block
		}
		if end < len(code) && (code[end] == '?' || code[end] == '!' || code[end] == '=') {
			continue // a method named `do?`, `do!` or `do=`
		}
		prefix := code[:start]
		stmtStart := strings.LastIndexByte(prefix, ';') + 1
		stmt := strings.TrimSpace(prefix[stmtStart:])
		if rubyControlDo.MatchString(stmt) {
			continue
		}
		if rubyLastWord(prefix) == "lambda" {
			continue
		}
		hits++
	}
	for _, m := range rubyBrace.FindAllStringIndex(code, -1) {
		prefix := code[:m[0]]
		if !rubyBraceIsBlock(prefix) {
			continue
		}
		if rubyLastWord(prefix) == "lambda" {
			continue
		}
		hits++
	}
	return hits
}

func rubyRisks(lines []string) []model.Risk {
	lines = maskRubyHeredocs(lines)
	lines = maskRubyStrings(lines)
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
	for i, line := range lines {
		table := maskRubyRegexBodies(line)
		if n := rubyCallbackHits(table); n > 0 {
			add("回调", "medium", i+1, n)
		}
		for _, p := range rubyRisksList {
			add(p.title, p.severity, i+1, len(p.re.FindAllStringIndex(table, -1)))
		}
		if rubyRegexNeedsRisk(line) {
			add("Go regexp 缺少的正则特性", "high", i+1, 1)
		}
	}
	out := make([]model.Risk, 0, len(order))
	for _, title := range order {
		out = append(out, *byTitle[title])
	}
	return out
}

// rubyRegexNeedsRisk 只标记 fancy-regex 才支持的字面量；Ruby 的 /.../ 与
// JS 的字面量判定共用同一套环视/反向引用/标志规则。
func rubyRegexNeedsRisk(line string) bool {
	for _, m := range tsRegexLiteral.FindAllStringSubmatch(line, -1) {
		body, flags := m[1], m[2]
		if strings.Contains(body, `\h`) || regexNeedsFancy(body, flags) {
			return true
		}
	}
	return false
}
