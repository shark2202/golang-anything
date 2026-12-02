package lang

import (
	"os"
	"path/filepath"
	"strings"

	"golang-anything/internal/model"
)

// ParamTag 是 JSDoc 的 @param。
type ParamTag struct {
	Name     string
	Type     string // TS 方言拼写；空表示未标注
	HasType  bool
	Optional bool
}

// JSDoc 是解析后的 JSDoc 注释。
type JSDoc struct {
	Params  []ParamTag
	Returns string
	HasRet  bool
}

// Param 按名称查找参数标签。
func (d JSDoc) Param(name string) *ParamTag {
	for i := range d.Params {
		if d.Params[i].Name == name {
			return &d.Params[i]
		}
	}
	return nil
}

// JSDocLeading 读取 offset 之前的 JSDoc 块；不是 JSDoc 时返回 false。
func JSDocLeading(source string, offset int) (JSDoc, bool) {
	if offset > len(source) || offset < 0 {
		return JSDoc{}, false
	}
	before := strings.TrimRight(source[:offset], " \t\r\n")
	if !strings.HasSuffix(before, "*/") {
		return JSDoc{}, false
	}
	bodyEnd := len(before) - 2
	start := strings.LastIndex(before[:bodyEnd], "/**")
	if start < 0 {
		return JSDoc{}, false
	}
	body := before[start+3 : bodyEnd]
	if strings.Contains(body, "*/") {
		return JSDoc{}, false
	}
	return ParseJSDoc(body), true
}

type nestedParam struct {
	parent   string
	field    string
	tsType   string
	hasType  bool
	optional bool
}

// ParseJSDoc 解析 JSDoc 注释体（不含 /** 与 */）。
func ParseJSDoc(body string) JSDoc {
	var chunks []string
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimLeft(line, " \t")
		line = strings.TrimSpace(strings.TrimPrefix(line, "*"))
		if tag, ok := strings.CutPrefix(line, "@"); ok {
			chunks = append(chunks, tag)
			continue
		}
		if len(chunks) > 0 {
			chunks[len(chunks)-1] += "\n" + line
		}
	}
	var doc JSDoc
	var nested []nestedParam
	for _, chunk := range chunks {
		tag, rest, _ := strings.Cut(chunk, " ")
		tag = strings.TrimSpace(tag)
		rest = strings.TrimSpace(rest)
		var rawType string
		hasType := false
		if t, after, ok := braced(rest); ok {
			rawType, hasType = t, true
			rest = strings.TrimSpace(after)
		}
		switch tag {
		case "param", "arg", "argument":
			name, bracketed, ok := jsdocParamName(rest)
			if !ok {
				continue
			}
			tsType, optionalType, has := "", false, false
			if hasType {
				if t, opt, ok := JSDocToTS(rawType); ok {
					tsType, optionalType, has = t, opt, true
				}
			}
			optional := bracketed || optionalType
			if parent, field, isNested := strings.Cut(name, "."); isNested {
				nested = append(nested, nestedParam{parent, field, tsType, has, optional})
			} else {
				doc.Params = append(doc.Params, ParamTag{Name: name, Type: tsType, HasType: has, Optional: optional})
			}
		case "returns", "return":
			if hasType {
				if t, _, ok := JSDocToTS(rawType); ok {
					doc.Returns, doc.HasRet = t, true
				}
			}
		}
	}
	for i := range doc.Params {
		p := &doc.Params[i]
		var fields []nestedParam
		for _, n := range nested {
			if n.parent == p.Name {
				fields = append(fields, n)
			}
		}
		if len(fields) == 0 || !p.HasType || (p.Type != "object" && p.Type != "Object") {
			continue
		}
		bad := false
		for _, f := range fields {
			if strings.Contains(f.field, ".") || !f.hasType {
				bad = true
			}
		}
		if bad {
			p.HasType = false
			p.Type = ""
			continue
		}
		var members []string
		for _, f := range fields {
			opt := ""
			if f.optional {
				opt = "?"
			}
			t := f.tsType
			if t == "" {
				t = "unknown"
			}
			members = append(members, f.field+opt+": "+t)
		}
		p.Type = "{ " + strings.Join(members, "; ") + " }"
	}
	return doc
}

// braced 读取开头的 `{...}`，返回内容和剩余文本。
func braced(text string) (string, string, bool) {
	rest, ok := strings.CutPrefix(text, "{")
	if !ok {
		return "", text, false
	}
	depth := 1
	for i, c := range rest {
		switch c {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return rest[:i], rest[i+1:], true
			}
		}
	}
	return "", text, false
}

func jsdocParamName(text string) (string, bool, bool) {
	if inner, ok := strings.CutPrefix(text, "["); ok {
		end := strings.IndexByte(inner, ']')
		if end < 0 {
			return "", false, false
		}
		name := inner[:end]
		if i := strings.IndexByte(name, '='); i >= 0 {
			name = name[:i]
		}
		name = strings.TrimSpace(name)
		return name, true, validParamName(name)
	}
	name := text
	if i := strings.IndexAny(name, " \t\n"); i >= 0 {
		name = name[:i]
	}
	name = strings.TrimRight(name, "-,")
	return name, false, validParamName(name)
}

func validParamName(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range name {
		if !(c == '_' || c == '$' || c == '.' || c >= '0' && c <= '9' ||
			c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c >= 0x80) {
			return false
		}
	}
	return true
}

// JSDocToTS 把 JSDoc 类型写成 TS 方言；第二个返回值表示可选（`=`）。
func JSDocToTS(jsdoc string) (string, bool, bool) {
	t := strings.TrimSpace(jsdoc)
	optional := strings.HasSuffix(t, "=")
	t = strings.TrimSuffix(t, "=")
	t = strings.TrimSpace(t)
	rest := strings.HasPrefix(t, "...")
	t = strings.TrimSpace(strings.TrimPrefix(t, "..."))
	if strings.Contains(t, "function(") || strings.Contains(t, "=>") {
		return "", false, false
	}
	var ts string
	switch t {
	case "", "*", "?":
		ts = "unknown"
	default:
		nullable := false
		inner := t
		if strings.HasPrefix(inner, "?") {
			nullable = true
			inner = inner[1:]
		} else if strings.HasPrefix(inner, "!") {
			inner = inner[1:]
		}
		inner = normalizeJSDocType(strings.TrimSpace(inner))
		if nullable {
			ts = "(" + inner + ") | null"
		} else {
			ts = inner
		}
	}
	if rest {
		ts = "(" + ts + ")[]"
	}
	if !isTSTypeText(ts) {
		return "", false, false
	}
	return ts, optional, true
}

func normalizeJSDocType(t string) string {
	t = strings.ReplaceAll(t, "Object.<", "Record<")
	t = strings.ReplaceAll(t, ".<", "<")
	var out strings.Builder
	var word strings.Builder
	flush := func() {
		switch word.String() {
		case "String":
			out.WriteString("string")
		case "Number":
			out.WriteString("number")
		case "Boolean":
			out.WriteString("boolean")
		case "Object":
			out.WriteString("object")
		default:
			out.WriteString(word.String())
		}
		word.Reset()
	}
	for _, c := range t {
		if c == '_' || c == '$' || c >= '0' && c <= '9' ||
			c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80 {
			word.WriteRune(c)
		} else {
			flush()
			out.WriteRune(c)
		}
	}
	flush()
	return out.String()
}

// isTSTypeText 检查一个类型文本是否结构完整。Go 端不引入 TS 解析器，
// 只拒绝明显不是类型的输入（未闭合的括号和函数签名）。
func isTSTypeText(ts string) bool {
	ts = strings.TrimSpace(ts)
	if ts == "" || strings.Contains(ts, "function(") {
		return false
	}
	var stack []rune
	for _, c := range ts {
		switch c {
		case '(', '[', '{', '<':
			stack = append(stack, c)
		case ')', ']', '}', '>':
			if len(stack) == 0 {
				return false
			}
			open := stack[len(stack)-1]
			if !(open == '(' && c == ')' || open == '[' && c == ']' ||
				open == '{' && c == '}' || open == '<' && c == '>') {
				return false
			}
			stack = stack[:len(stack)-1]
		}
	}
	return len(stack) == 0
}

// DeclarationFile 找 file 的兄弟声明文件（.d.ts/.d.mts/.d.cts）。
func DeclarationFile(root, file string) (string, bool) {
	i := strings.LastIndexByte(file, '.')
	if i < 0 {
		return "", false
	}
	stem, ext := file[:i], file[i+1:]
	var own string
	switch ext {
	case "mjs":
		own = "d.mts"
	case "cjs":
		own = "d.cts"
	case "js", "jsx":
		own = "d.ts"
	default:
		return "", false
	}
	for _, d := range []string{own, "d.ts", "d.mts", "d.cts"} {
		candidate := stem + "." + d
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(candidate))); err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

// ApplyDeclarations 用兄弟声明文件的类型补全未标注的参数和返回值。
func ApplyDeclarations(root, file string, fns []model.Func) {
	declFile, ok := DeclarationFile(root, file)
	if !ok {
		return
	}
	text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(declFile)))
	if err != nil {
		return
	}
	declared := DeclaredFunctions(declFile, text)
	for i := range fns {
		f := &fns[i]
		var matches []*model.Func
		for j := range declared {
			if declared[j].Name == f.Name {
				matches = append(matches, &declared[j])
			}
		}
		if len(matches) != 1 {
			continue
		}
		d := matches[0]
		for pi := range f.Params {
			if pi >= len(d.Params) {
				break
			}
			dp := d.Params[pi]
			if dp.Variadic != f.Params[pi].Variadic {
				break
			}
			if dp.Type.Kind != model.Any || dp.Type.Opaque != "" {
				f.Params[pi].Type = dp.Type
			}
			if dp.HasDefault {
				f.Params[pi].HasDefault = true
				if dp.Default != "" {
					f.Params[pi].Default = dp.Default
				}
			}
		}
		if len(d.Results) == 1 && d.Results[0].Kind != model.Any {
			f.Results = []model.Type{d.Results[0]}
		}
	}
}

// ApplyJSDoc 用函数前面的 JSDoc 注释补全仍是 any 的参数和返回值。兄弟
// .d.ts 优先：ApplyAnnotations 先跑 ApplyDeclarations，这里只填空。
func ApplyJSDoc(source string, fns []model.Func) {
	for i := range fns {
		f := &fns[i]
		if f.Line <= 0 {
			continue
		}
		off, ok := lineOffset(source, f.Line)
		if !ok {
			continue
		}
		doc, ok := JSDocLeading(source, off)
		if !ok {
			continue
		}
		for pi := range f.Params {
			if f.Params[pi].Type.Kind != model.Any {
				continue
			}
			tag := doc.Param(f.Params[pi].Name)
			if tag == nil || !tag.HasType || tag.Type == "" {
				continue
			}
			f.Params[pi].Type = ParseShape(tag.Type)
		}
		if len(f.Results) == 1 && f.Results[0].Kind == model.Any && doc.HasRet && doc.Returns != "" {
			f.Results = []model.Type{ParseShape(doc.Returns)}
		}
	}
}

// ApplyAnnotations 补全未标注的 JS 类型：先找兄弟 .d.ts/.d.mts/.d.cts，
// 再用 JSDoc；已标注的参数/返回值不动。bridge 与 analyze 都走这一条路径，
// 免得两个命令对同一个 .js 给出不同的签名。
func ApplyAnnotations(root, file string, src []byte, fns []model.Func) {
	ApplyDeclarations(root, file, fns)
	ApplyJSDoc(string(src), fns)
}

func lineOffset(source string, line int) (int, bool) {
	if line < 1 {
		return 0, false
	}
	off := 0
	for n := 1; n < line; n++ {
		i := strings.IndexByte(source[off:], '\n')
		if i < 0 {
			return 0, false
		}
		off += i + 1
	}
	return off, true
}
