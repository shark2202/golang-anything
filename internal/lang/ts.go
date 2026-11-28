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

type tsAdapter struct{}

func (tsAdapter) Lang() model.Lang { return model.Ts }

func (tsAdapter) Extensions() []string {
	return []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}
}

func (tsAdapter) SourceRoot(root, _ string) string { return root }

func (a tsAdapter) Parse(relPath string, src []byte) model.Unit { return parseTS(relPath, src) }

func (a tsAdapter) Record(work string, m model.Manifest, casesIn, out string, opts Options) error {
	driver := filepath.Join(work, "record_driver.mjs")
	if err := os.WriteFile(driver, []byte(drivers.TSRecord), 0o644); err != nil {
		return err
	}
	node := opts.Node
	if node == "" {
		node = "node"
	}
	var args []string
	switch strings.ToLower(filepath.Ext(m.Unit)) {
	case ".ts", ".tsx", ".mts", ".cts":
		args = append(args, "--experimental-strip-types")
	}
	args = append(args, driver, m.SourceRoot, m.Unit, casesIn, out)
	cmd := exec.Command(node, args...)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "CI=1", "NODE_NO_WARNINGS=1")
	output, err := proc.Run(cmd, opts.Timeout)
	if err != nil {
		return tsError("Node 驱动失败", err, output)
	}
	return nil
}

func tsError(what string, err error, output string) error {
	return &driveError{what: what, err: err, output: output}
}

type driveError struct {
	what   string
	err    error
	output string
}

func (e *driveError) Error() string {
	return e.what + "：" + e.err.Error() + "\n" + tail(e.output, 30)
}

func (e *driveError) Unwrap() error { return e.err }

// ---- 词法 ----

type tsKind int

const (
	tsIdent tsKind = iota
	tsString
	tsNumber
	tsPunct
	tsTemplate
	tsEOF
)

type tsToken struct {
	kind tsKind
	text string
	line int
}

func tsLex(src string) []tsToken {
	var out []tsToken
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
			start := i
			q := c
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == q {
					i++
					break
				}
				if src[i] == '\n' {
					line++
				}
				i++
			}
			out = append(out, tsToken{tsString, src[start:i], line})
		case c == '`':
			start := i
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '`' {
					i++
					break
				}
				if src[i] == '\n' {
					line++
				}
				i++
			}
			out = append(out, tsToken{tsTemplate, src[start:i], line})
		case isTSIdentStart(c):
			start := i
			for i < len(src) && isTSIdentPart(src[i]) {
				i++
			}
			out = append(out, tsToken{tsIdent, src[start:i], line})
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9':
			start := i
			for i < len(src) && (isTSIdentPart(src[i]) || src[i] == '.') {
				i++
			}
			out = append(out, tsToken{tsNumber, src[start:i], line})
		default:
			matched := false
			for _, p := range []string{"...", "===", "!==", "=>", "?.", "??", "==", "!=", "<=", ">=", "&&", "||", "**", "<<<", "<<", ">>>", ">>", "++", "--", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^="} {
				if strings.HasPrefix(src[i:], p) {
					out = append(out, tsToken{tsPunct, p, line})
					i += len(p)
					matched = true
					break
				}
			}
			if !matched {
				out = append(out, tsToken{tsPunct, string(c), line})
				i++
			}
		}
	}
	out = append(out, tsToken{tsEOF, "", line})
	return out
}

func isTSIdentStart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isTSIdentPart(c byte) bool {
	return isTSIdentStart(c) || c >= '0' && c <= '9'
}

// ---- 语法 ----

type tsRaw struct {
	params  string
	ret     string
	async   bool
	gen     bool
	generic bool
	line    int
}

type tsParser struct {
	toks        []tsToken
	i           int
	raw         map[string]tsRaw
	order       []string
	exported    map[string]bool
	exportOrder []string
	exportAlias map[string]string
	aliases     map[string]string
}

func parseTS(relPath string, src []byte) model.Unit {
	p := &tsParser{
		toks:        tsLex(string(src)),
		raw:         map[string]tsRaw{},
		exported:    map[string]bool{},
		exportAlias: map[string]string{},
		aliases:     map[string]string{},
	}
	p.parse()
	unit := model.Unit{
		Lang:    model.Ts,
		Path:    relPath,
		Module:  strings.TrimSuffix(relPath, filepath.Ext(relPath)),
		Package: model.PackageName(relPath),
		Lines:   strings.Count(string(src), "\n") + 1,
		Text:    string(src),
	}
	seen := map[string]bool{}
	for _, name := range p.exportOrder {
		if seen[name] {
			continue
		}
		seen[name] = true
		source := name
		if alias, ok := p.exportAlias[name]; ok {
			source = alias
		}
		r, ok := p.raw[source]
		if !ok {
			continue
		}
		unit.Funcs = append(unit.Funcs, p.function(name, r, unit.Module))
	}
	unit.Risks = tsRisks(strings.Split(string(src), "\n"))
	return unit
}

func (p *tsParser) parse() {
	depth := 0
	for p.i < len(p.toks) {
		t := p.toks[p.i]
		if t.kind == tsEOF {
			return
		}
		if t.text == "{" {
			depth++
			p.i++
			continue
		}
		if t.text == "}" {
			if depth > 0 {
				depth--
			}
			p.i++
			continue
		}
		if depth != 0 {
			p.i++
			continue
		}
		switch t.text {
		case "export":
			p.parseExport()
		case "function", "async":
			p.parseDecl(false)
		case "const", "let", "var":
			p.parseDecl(false)
		case "type":
			p.parseAlias()
		case "interface":
			p.skipInterface()
		case "class":
			p.skipClass()
		case "module", "exports":
			p.parseCJS()
		default:
			p.i++
		}
	}
}

func (p *tsParser) parseExport() {
	p.i++ // export
	if p.i >= len(p.toks) {
		return
	}
	switch p.toks[p.i].text {
	case "default":
		p.i++
		p.skipDecl()
	case "{":
		p.parseExportList()
	case "type":
		p.parseAlias()
	case "interface":
		p.skipInterface()
	case "class":
		p.skipClass()
	default:
		p.parseDecl(true)
	}
}

func (p *tsParser) parseExportList() {
	p.i++ // {
	for p.i < len(p.toks) && p.toks[p.i].text != "}" {
		if p.toks[p.i].text == "type" {
			p.i++
			continue
		}
		local := p.toks[p.i].text
		if !isTSIdent(local) {
			p.i++
			continue
		}
		p.i++
		exported := local
		if p.i < len(p.toks) && p.toks[p.i].text == "as" {
			p.i++
			if p.i < len(p.toks) {
				exported = p.toks[p.i].text
				p.i++
			}
		}
		p.exportAlias[exported] = local
		p.addExport(exported)
		if p.i < len(p.toks) && p.toks[p.i].text == "," {
			p.i++
		}
	}
	if p.i < len(p.toks) {
		p.i++ // }
	}
}

func (p *tsParser) parseCJS() {
	start := p.i
	if p.toks[p.i].text == "module" {
		if p.i+2 >= len(p.toks) || p.toks[p.i+1].text != "." || p.toks[p.i+2].text != "exports" {
			p.i++
			return
		}
		p.i += 3
	} else if p.toks[p.i].text == "exports" {
		p.i++
	} else {
		p.i++
		return
	}
	if p.i < len(p.toks) && p.toks[p.i].text == "." {
		p.i++
		if p.i < len(p.toks) && isTSIdent(p.toks[p.i].text) {
			p.addExport(p.toks[p.i].text)
			p.i++
		}
		p.skipToSemicolon()
		return
	}
	if p.i < len(p.toks) && p.toks[p.i].text == "=" {
		p.i++
		if p.i < len(p.toks) && p.toks[p.i].text == "{" {
			p.i++
			for p.i < len(p.toks) && p.toks[p.i].text != "}" {
				if !isTSIdent(p.toks[p.i].text) {
					p.i++
					continue
				}
				name := p.toks[p.i].text
				p.i++
				if p.i < len(p.toks) && p.toks[p.i].text == ":" {
					p.i++
					if p.i < len(p.toks) && isTSIdent(p.toks[p.i].text) {
						name = p.toks[p.i].text
						p.i++
					}
				}
				p.addExport(name)
				if p.i < len(p.toks) && p.toks[p.i].text == "," {
					p.i++
				}
			}
			if p.i < len(p.toks) {
				p.i++ // }
			}
			p.skipToSemicolon()
			return
		}
		if p.i < len(p.toks) && (p.toks[p.i].text == "function" || p.toks[p.i].text == "async") {
			p.parseDecl(true)
			return
		}
		p.skipToSemicolon()
		return
	}
	_ = start
	p.skipToSemicolon()
}

func (p *tsParser) parseDecl(exported bool) {
	line := p.toks[p.i].line
	async := false
	if p.toks[p.i].text == "async" {
		async = true
		p.i++
	}
	if p.i >= len(p.toks) {
		return
	}
	if p.toks[p.i].text == "function" {
		p.i++
		gen := false
		if p.i < len(p.toks) && p.toks[p.i].text == "*" {
			gen = true
			p.i++
		}
		if p.i >= len(p.toks) || !isTSIdent(p.toks[p.i].text) {
			p.skipToSemicolon()
			return
		}
		name := p.toks[p.i].text
		p.i++
		generic := false
		if p.i < len(p.toks) && p.toks[p.i].text == "<" {
			p.collectAngle()
			generic = true
		}
		if p.i >= len(p.toks) || p.toks[p.i].text != "(" {
			p.skipToSemicolon()
			return
		}
		params, _ := p.collectParens()
		ret := ""
		if p.i < len(p.toks) && p.toks[p.i].text == ":" {
			p.i++
			ret = p.collectType("{", ";", "=>")
		}
		if p.i < len(p.toks) && p.toks[p.i].text == "{" {
			p.skipBlock()
		} else if p.i < len(p.toks) && p.toks[p.i].text == ";" {
			p.i++
		}
		p.record(name, tsRaw{params, ret, async, gen, generic, line}, exported)
		return
	}
	if p.toks[p.i].text == "const" || p.toks[p.i].text == "let" || p.toks[p.i].text == "var" {
		p.i++
		if p.i >= len(p.toks) || !isTSIdent(p.toks[p.i].text) {
			p.skipToSemicolon()
			return
		}
		name := p.toks[p.i].text
		p.i++
		if p.i < len(p.toks) && p.toks[p.i].text == ":" {
			p.i++
			p.collectType("=", ";")
		}
		if p.i >= len(p.toks) || p.toks[p.i].text != "=" {
			p.skipToSemicolon()
			return
		}
		p.i++
		if p.i < len(p.toks) && p.toks[p.i].text == "async" {
			async = true
			p.i++
		}
		if p.i < len(p.toks) && p.toks[p.i].text == "function" {
			p.parseDecl(exported)
			return
		}
		if p.i >= len(p.toks) || p.toks[p.i].text != "(" {
			p.skipToSemicolon()
			return
		}
		params, _ := p.collectParens()
		ret := ""
		if p.i < len(p.toks) && p.toks[p.i].text == ":" {
			p.i++
			ret = p.collectType("=>", "{", ";")
		}
		if p.i < len(p.toks) && p.toks[p.i].text == "=>" {
			p.i++
		}
		if p.i < len(p.toks) && p.toks[p.i].text == "{" {
			p.skipBlock()
		} else {
			p.skipExpression()
		}
		p.record(name, tsRaw{params, ret, async, false, false, line}, exported)
		return
	}
	p.skipToSemicolon()
}

func (p *tsParser) record(name string, r tsRaw, exported bool) {
	if name == "" || !isTSIdent(name) {
		return
	}
	if _, ok := p.raw[name]; !ok {
		p.order = append(p.order, name)
	}
	p.raw[name] = r
	if exported {
		p.addExport(name)
	}
}

func (p *tsParser) addExport(name string) {
	if !p.exported[name] {
		p.exported[name] = true
		p.exportOrder = append(p.exportOrder, name)
	}
}

func (p *tsParser) parseAlias() {
	p.i++ // type
	if p.i >= len(p.toks) || !isTSIdent(p.toks[p.i].text) {
		p.skipToSemicolon()
		return
	}
	name := p.toks[p.i].text
	p.i++
	if p.i < len(p.toks) && p.toks[p.i].text == "<" {
		p.collectAngle()
	}
	if p.i >= len(p.toks) || p.toks[p.i].text != "=" {
		p.skipToSemicolon()
		return
	}
	p.i++
	text := p.collectType(";")
	if strings.HasPrefix(strings.TrimSpace(text), "{") {
		p.aliases[name] = "Record<string, any>"
	} else {
		p.aliases[name] = text
	}
	if p.i < len(p.toks) && p.toks[p.i].text == ";" {
		p.i++
	}
}

func (p *tsParser) skipInterface() {
	p.i++
	if p.i < len(p.toks) && isTSIdent(p.toks[p.i].text) {
		p.aliases[p.toks[p.i].text] = "Record<string, any>"
		p.i++
	}
	for p.i < len(p.toks) && p.toks[p.i].text != "{" && p.toks[p.i].text != ";" {
		p.i++
	}
	if p.i < len(p.toks) && p.toks[p.i].text == "{" {
		p.skipBlock()
	} else if p.i < len(p.toks) {
		p.i++
	}
}

func (p *tsParser) skipClass() {
	p.i++
	for p.i < len(p.toks) && p.toks[p.i].text != "{" && p.toks[p.i].text != ";" {
		p.i++
	}
	if p.i < len(p.toks) && p.toks[p.i].text == "{" {
		p.skipBlock()
	} else if p.i < len(p.toks) {
		p.i++
	}
}

func (p *tsParser) skipDecl() {
	if p.i >= len(p.toks) {
		return
	}
	switch p.toks[p.i].text {
	case "function", "async", "const", "let", "var":
		p.parseDecl(false)
	case "{":
		p.skipBlock()
	default:
		p.skipToSemicolon()
	}
}

func (p *tsParser) collectParens() (string, bool) {
	if p.i >= len(p.toks) || p.toks[p.i].text != "(" {
		return "", false
	}
	start := p.i
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				text := joinTokens(p.toks[start+1 : p.i])
				p.i++
				return text, true
			}
		}
		p.i++
	}
	return "", false
}

func (p *tsParser) collectAngle() {
	if p.i >= len(p.toks) || p.toks[p.i].text != "<" {
		return
	}
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "<":
			depth++
		case ">":
			depth--
			if depth == 0 {
				p.i++
				return
			}
		}
		p.i++
	}
}

func (p *tsParser) collectType(stops ...string) string {
	var parts []string
	depth := 0
	for p.i < len(p.toks) {
		t := p.toks[p.i].text
		if depth == 0 && contains(stops, t) {
			break
		}
		switch t {
		case "<", "(", "[", "{":
			depth++
		case ">", ")", "]", "}":
			if depth > 0 {
				depth--
			}
		}
		parts = append(parts, t)
		p.i++
	}
	return joinTokensText(parts)
}

func (p *tsParser) skipBlock() {
	if p.i >= len(p.toks) || p.toks[p.i].text != "{" {
		return
	}
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				p.i++
				return
			}
		}
		p.i++
	}
}

func (p *tsParser) skipExpression() {
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			if depth == 0 {
				return
			}
			depth--
		case ";":
			if depth == 0 {
				p.i++
				return
			}
		}
		p.i++
	}
}

func (p *tsParser) skipToSemicolon() {
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			if depth == 0 {
				return
			}
			depth--
		case ";":
			if depth == 0 {
				p.i++
				return
			}
		}
		p.i++
	}
}

func (p *tsParser) function(name string, r tsRaw, module string) model.Func {
	params, variadic, destructured := p.params(r.params)
	fn := model.Func{
		Name:     name,
		GoName:   model.GoName(name),
		Params:   params,
		Fallible: true,
		Static:   true,
		Receiver: module,
		Line:     r.line,
	}
	switch {
	case r.async:
		fn.Kept = "async function"
	case r.gen:
		fn.Kept = "generator"
	case r.generic:
		fn.Kept = "generic function"
	case variadic:
		fn.Kept = "variadic parameters"
	case destructured:
		fn.Kept = "destructured parameter"
	}
	if strings.TrimSpace(r.ret) != "" {
		ret := p.resolveType(r.ret)
		if strings.HasPrefix(strings.TrimSpace(r.ret), "Promise") || r.async {
			fn.Kept = "async function"
		} else if ret.Kind != model.Void {
			fn.Results = []model.Type{ret}
		}
	} else {
		fn.Results = []model.Type{{Kind: model.Any}}
	}
	return fn
}

func (p *tsParser) params(text string) ([]model.Param, bool, bool) {
	var out []model.Param
	variadic := false
	destructured := false
	for _, part := range model.SplitTop(text, ',') {
		part = strings.TrimSpace(part)
		if part == "" || part == "this" || strings.HasPrefix(part, "this:") {
			continue
		}
		if strings.HasPrefix(part, "...") {
			variadic = true
			continue
		}
		if strings.HasPrefix(part, "{") || strings.HasPrefix(part, "[") {
			destructured = true
			continue
		}
		left, def, hasDefault := splitFirst(part, '=')
		name, typeText := left, ""
		if i := indexTop(left, ':'); i >= 0 {
			name = strings.TrimSpace(left[:i])
			typeText = strings.TrimSpace(left[i+1:])
		}
		optional := strings.HasSuffix(strings.TrimSpace(name), "?")
		name = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(name), "?"))
		if name == "" {
			continue
		}
		var t model.Type
		switch {
		case typeText != "":
			t = p.resolveType(typeText)
		case hasDefault:
			t = inferTS(def)
		default:
			t = model.Type{Kind: model.Any}
		}
		if optional {
			inner := t
			t = model.Type{Kind: model.Optional, Elem: &inner}
		}
		out = append(out, model.Param{Name: name, Type: t, HasDefault: false})
	}
	return out, variadic, destructured
}

func (p *tsParser) resolveType(text string) model.Type {
	text = strings.TrimSpace(text)
	if parts := model.SplitTop(text, '|'); len(parts) > 1 {
		for i, part := range parts {
			parts[i] = p.expandAlias(strings.TrimSpace(part))
		}
		text = strings.Join(parts, " | ")
	} else {
		text = p.expandAlias(text)
	}
	return model.ParseTSType(text)
}

func (p *tsParser) expandAlias(text string) string {
	for depth := 0; depth < 10; depth++ {
		name, args := model.SplitGeneric(text)
		if len(args) != 0 {
			break
		}
		alias, ok := p.aliases[strings.TrimSpace(name)]
		if !ok || strings.TrimSpace(alias) == text {
			break
		}
		text = alias
	}
	return text
}

func inferTS(expr string) model.Type {
	expr = strings.TrimSpace(expr)
	switch {
	case expr == "true" || expr == "false":
		return model.Type{Kind: model.Bool}
	case expr == "null" || expr == "undefined":
		return model.Type{Kind: model.Optional, Elem: &model.Type{Kind: model.Any}}
	case expr == "[]":
		return model.Type{Kind: model.List, Elem: &model.Type{Kind: model.Any}}
	case expr == "{}":
		return model.Type{Kind: model.Map, Key: &model.Type{Kind: model.String}, Elem: &model.Type{Kind: model.Any}}
	case len(expr) >= 2 && (expr[0] == '"' || expr[0] == '\'' || expr[0] == '`'):
		return model.Type{Kind: model.String}
	case isNumberText(expr):
		return model.Type{Kind: model.Float64}
	}
	return model.Type{Kind: model.Any}
}

func joinTokens(toks []tsToken) string {
	parts := make([]string, len(toks))
	for i, t := range toks {
		parts[i] = t.text
	}
	return joinTokensText(parts)
}

func joinTokensText(parts []string) string {
	return strings.Join(parts, " ")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func isTSIdent(s string) bool {
	if s == "" || !isTSIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isTSIdentPart(s[i]) {
			return false
		}
	}
	return true
}

func splitFirst(s string, sep byte) (string, string, bool) {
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
		case '\'', '"', '`':
			quote = c
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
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
		case '\'', '"', '`':
			quote = c
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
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

// ---- 风险 ----

type tsRisk struct {
	title    string
	severity string
	re       *regexp.Regexp
}

var tsRisksList = []tsRisk{
	{"动态代码（eval、new Function）", "high", regexp.MustCompile(`\b(eval|Function)\s*\(`)},
	{"动态类型", "medium", regexp.MustCompile(`\bany\b|\bas\s+[A-Za-z_$]|\binstanceof\b`)},
	{"Go regexp 缺少的正则特性", "high", regexp.MustCompile(`new RegExp|\.match\s*\(|\.replace\s*\(|\.split\s*\(`)},
	{"异常", "low", regexp.MustCompile(`\b(throw|try)\b`)},
	{"哈希迭代顺序", "high", regexp.MustCompile(`Object\.(keys|entries|values)|new (Map|Set)\b`)},
	{"整数宽度与溢出", "medium", regexp.MustCompile(`\*\*|<<|>>>?|\bbigint\b`)},
	{"除法与取模", "medium", regexp.MustCompile(`[^/]/[^/]|%`)},
	{"时钟与随机数", "low", regexp.MustCompile(`Date\.now|new Date|Math\.random`)},
	{"异步与 Promise", "medium", regexp.MustCompile(`\basync\b|\bawait\b|\bPromise\b`)},
	{"生成器", "medium", regexp.MustCompile(`function\s*\*|\byield\b`)},
	{"类继承", "medium", regexp.MustCompile(`\bclass\b[^\n{]*\bextends\b`)},
	{"JSON 往返", "low", regexp.MustCompile(`JSON\.(parse|stringify)`)},
	{"字符串偏移与切片", "high", regexp.MustCompile(`\.(slice|substring|substr|charAt|indexOf|split|replace)\s*\(`)},
	{"Intl 与区域感知字符串", "high", regexp.MustCompile(`\bIntl\.|localeCompare|toLocale`)},
	{"URL 与编码 API", "medium", regexp.MustCompile(`new URL|URLSearchParams|TextEncoder|TextDecoder|atob|btoa`)},
	{"反射与原型", "medium", regexp.MustCompile(`\bProxy\b|\bReflect\b|getPrototypeOf`)},
	{"数字语义", "low", regexp.MustCompile(`parseInt|parseFloat|Number\.`)},
}

func tsRisks(lines []string) []model.Risk {
	byTitle := map[string]*model.Risk{}
	var order []string
	for i, line := range lines {
		code := stripTSComment(line)
		for _, p := range tsRisksList {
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

func stripTSComment(line string) string {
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
		case '"', '\'', '`':
			quote = c
		case '/':
			if i+1 < len(line) && line[i+1] == '/' {
				return line[:i]
			}
		}
	}
	return line
}
