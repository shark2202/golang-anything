// Package model 保存各步骤共享的语言无关数据：单元、
// 导出函数、它们使用的类型方言，以及端口保存的 manifest。
package model

import (
	"encoding/json"
	"strings"
	"unicode"
)

// Lang 是源语言。
type Lang string

const (
	Ts         Lang = "typescript"
	Python     Lang = "python"
	C          Lang = "c"
	Go         Lang = "go"
	Ruby       Lang = "ruby"
	Java       Lang = "java"
	Kotlin     Lang = "kotlin"
	Php        Lang = "php"
	Csharp     Lang = "csharp"
	Swift      Lang = "swift"
	Powershell Lang = "powershell"
)

// Kind 是两种源语言共同映射到的类型方言中的一种。它刻意
// 小：只包含 Go 端口无需手写编解码器就能承载的类型。
type Kind int

const (
	Void Kind = iota
	String
	Int   // Python int；以 int64 承载
	Int32 // Java int/short/byte
	Int64 // Java long
	Float64
	Float32
	Bool
	Bytes
	List
	Map
	Optional
	Any
	// Callback 是宿主传入、由 Go 端口调用的函数。它跨越 FFI 的是
	// 一个不透明句柄；参数和结果在调用发生时按 JSON 往返。
	Callback
	// Stream 是生成器：Go 端口返回一个“下一项”闭包，宿主每次拉取一项。
	// 状态机留在 Go 侧，宿主只持有句柄。
	Stream
	// Named 是跨桥类的实例引用：Go 里是 *<Named>，宿主里是代理对象。
	Named
	// EnumRef 是自定义枚举值：Go 里是底层为字符串的命名类型，宿主里是枚举成员。
	EnumRef
)

// CallbackSig 是回调的类型签名。Go 侧总是追加一个 error 结果，让
// 宿主回调抛出的异常能回到端口，而不是在 C/JS 边界被吞掉。
type CallbackSig struct {
	Params  []Type
	Results []Type
}

// Type 是方言类型。kind 不使用 Elem 或 Key 时它们为 nil。
type Type struct {
	Kind     Kind
	Elem     *Type
	Key      *Type
	Callback *CallbackSig
	Opaque   string // 非空：源语言使用了桥接无法承载的类型；保留
	Named    string // Named/EnumRef 的 Go 类型名
	// Host 保存源语言侧的接口/容器拼写，只用于生成宿主 wrapper 签名
	// （例如 Java 的 Function 或 Iterator）；回桥语义仍由 Kind 决定。
	Host string
}

// hostSuffix 把宿主接口名编码进规范拼写，让 manifest 往返后仍能生成
// 完全相同的宿主方法签名。
func hostSuffix(host string) string {
	if host == "" {
		return ""
	}
	return "@" + host
}

// String 是方言的规范拼写，manifest 中也使用它。
func (t Type) String() string {
	switch t.Kind {
	case Void:
		return "void"
	case String:
		return "string"
	case Int:
		return "int"
	case Int32:
		return "int32"
	case Int64:
		return "int64"
	case Float64:
		return "float64"
	case Float32:
		return "float32"
	case Bool:
		return "bool"
	case Bytes:
		return "bytes"
	case List:
		return "[]" + t.elem().String()
	case Map:
		return "map[" + t.key().String() + "]" + t.elem().String()
	case Optional:
		return "opt[" + t.elem().String() + "]"
	case Callback:
		sig := t.callback()
		params := typeList(sig.Params)
		switch len(sig.Results) {
		case 0:
			return "cb(" + params + ")->void" + hostSuffix(t.Host)
		case 1:
			return "cb(" + params + ")->" + sig.Results[0].String() + hostSuffix(t.Host)
		}
		return "cb(" + params + ")->(" + typeList(sig.Results) + ")" + hostSuffix(t.Host)
	case Stream:
		return "stream[" + t.elem().String() + "]" + hostSuffix(t.Host)
	case Named:
		return "class:" + t.Named
	case EnumRef:
		return "enum:" + t.Named
	case Any:
		if t.Opaque != "" {
			return "opaque:" + t.Opaque
		}
		return "any"
	}
	return "any"
}

func (t Type) elem() Type {
	if t.Elem == nil {
		return Type{Kind: Any}
	}
	return *t.Elem
}

func (t Type) key() Type {
	if t.Key == nil {
		return Type{Kind: String}
	}
	return *t.Key
}

func (t Type) callback() CallbackSig {
	if t.Callback == nil {
		return CallbackSig{}
	}
	return *t.Callback
}

func typeList(types []Type) string {
	parts := make([]string, len(types))
	for i, t := range types {
		parts[i] = t.String()
	}
	return strings.Join(parts, ",")
}

// CallbackSignature 返回回调签名；非回调类型返回零值。
func (t Type) CallbackSignature() CallbackSig {
	return t.callback()
}

// GoType 是端口为该方言类型声明的 Go 类型。
func (t Type) GoType() string {
	switch t.Kind {
	case Void:
		return ""
	case String:
		return "string"
	case Int, Int64:
		return "int64"
	case Int32:
		return "int32"
	case Float64:
		return "float64"
	case Float32:
		return "float32"
	case Bool:
		return "bool"
	case Bytes:
		return "[]byte"
	case List:
		return "[]" + t.elem().GoType()
	case Map:
		return "map[" + t.key().GoType() + "]" + t.elem().GoType()
	case Optional:
		return "*" + t.elem().GoType()
	case Callback:
		sig := t.callback()
		params := make([]string, len(sig.Params))
		for i, p := range sig.Params {
			params[i] = p.GoType()
		}
		results := make([]string, len(sig.Results))
		for i, r := range sig.Results {
			results[i] = r.GoType()
		}
		// 宿主回调可能抛异常，因此每个回调都把 error 作为最后一个结果。
		results = append(results, "error")
		ret := results[0]
		if len(results) > 1 {
			ret = "(" + strings.Join(results, ", ") + ")"
		}
		return "func(" + strings.Join(params, ", ") + ") " + ret
	case Stream:
		return "func() (" + t.elem().GoType() + ", bool, error)"
	case Named:
		return "*" + t.Named
	case EnumRef:
		return t.Named
	}
	return "any"
}

// Zero 是该类型零值的 Go 表达式。
func (t Type) Zero() string {
	switch t.Kind {
	case String:
		return `""`
	case Int, Int32, Int64, Float64, Float32:
		return "0"
	case Bool:
		return "false"
	case EnumRef:
		return `""`
	}
	return "nil"
}

// Bridgeable 说明 Go 端口能否承载该类型；不能时，给出它留在
// 源语言中。
func (t Type) Bridgeable() (bool, string) {
	if t.Opaque != "" {
		return false, "type " + t.Opaque + " is not bridged"
	}
	switch t.Kind {
	case Void, String, Int, Int32, Int64, Float64, Float32, Bool, Bytes, Any:
		return true, ""
	case Named, EnumRef:
		return t.Named != "", "class 缺少名字"
	case List:
		return t.elem().Bridgeable()
	case Map:
		if t.key().Kind != String {
			return false, "map 键不是字符串"
		}
		return t.elem().Bridgeable()
	case Optional:
		return t.elem().Bridgeable()
	case Callback:
		sig := t.callback()
		for _, p := range sig.Params {
			if ok, why := p.Bridgeable(); !ok {
				return false, why
			}
		}
		for _, r := range sig.Results {
			if ok, why := r.Bridgeable(); !ok {
				return false, why
			}
		}
		return true, ""
	case Stream:
		return t.elem().Bridgeable()
	}
	return false, "类型 " + t.String() + " 未桥接"
}

// MarshalJSON 写出规范拼写。
func (t Type) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.String())
}

// UnmarshalJSON 读取规范拼写。
func (t *Type) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*t = ParseType(s)
	return nil
}

// ParseType 读取 Type.String 写出的规范拼写。
func ParseType(s string) Type {
	s = strings.TrimSpace(s)
	if s == "" {
		return Type{Kind: Any}
	}
	if rest, ok := strings.CutPrefix(s, "opaque:"); ok {
		return Type{Kind: Any, Opaque: rest}
	}
	if rest, ok := strings.CutPrefix(s, "class:"); ok {
		return Type{Kind: Named, Named: rest}
	}
	if rest, ok := strings.CutPrefix(s, "enum:"); ok {
		return Type{Kind: EnumRef, Named: rest}
	}
	host := ""
	if i := strings.LastIndexByte(s, '@'); i > 0 &&
		(strings.HasPrefix(s, "cb(") || strings.HasPrefix(s, "stream[")) {
		host, s = s[i+1:], s[:i]
	}
	if inner, ok := bracketBody(s, "opt["); ok {
		e := ParseType(inner)
		return Type{Kind: Optional, Elem: &e, Host: host}
	}
	if inner, ok := bracketBody(s, "stream["); ok {
		e := ParseType(inner)
		return Type{Kind: Stream, Elem: &e, Host: host}
	}
	if strings.HasPrefix(s, "cb(") {
		if t, ok := parseCallbackType(s); ok {
			t.Host = host
			return t
		}
	}
	if strings.HasPrefix(s, "map[") {
		key, value := splitMap(s[4:])
		k := ParseType(key)
		v := ParseType(value)
		return Type{Kind: Map, Key: &k, Elem: &v}
	}
	if rest, ok := strings.CutPrefix(s, "[]"); ok {
		e := ParseType(rest)
		return Type{Kind: List, Elem: &e}
	}
	switch s {
	case "void":
		return Type{Kind: Void}
	case "string":
		return Type{Kind: String}
	case "int":
		return Type{Kind: Int}
	case "int32":
		return Type{Kind: Int32}
	case "int64":
		return Type{Kind: Int64}
	case "float64":
		return Type{Kind: Float64}
	case "float32":
		return Type{Kind: Float32}
	case "bool":
		return Type{Kind: Bool}
	case "bytes":
		return Type{Kind: Bytes}
	case "any":
		return Type{Kind: Any}
	}
	return Type{Kind: Any, Opaque: s}
}

// parseCallbackType 解析 `cb(a,b)->r`、`cb()->void` 和
// `cb(a)->(r1,r2)`。括号内的逗号按顶层拆分，因此嵌套回调可用。
func parseCallbackType(s string) (Type, bool) {
	close := -1
	depth := 1 // s[2] 已经确认是 '('
	for i := 3; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				close = i
			}
		}
		if close >= 0 {
			break
		}
	}
	if close < 0 || !strings.HasPrefix(s[close+1:], "->") {
		return Type{}, false
	}
	params := SplitTop(s[3:close], ',')
	sig := CallbackSig{}
	for _, p := range params {
		if strings.TrimSpace(p) == "" {
			continue
		}
		sig.Params = append(sig.Params, ParseType(p))
	}
	rest := strings.TrimSpace(s[close+3:])
	switch {
	case rest == "void" || rest == "":
	case strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")"):
		for _, r := range SplitTop(rest[1:len(rest)-1], ',') {
			if strings.TrimSpace(r) != "" {
				sig.Results = append(sig.Results, ParseType(r))
			}
		}
	default:
		sig.Results = []Type{ParseType(rest)}
	}
	return Type{Kind: Callback, Callback: &sig}, true
}

func bracketBody(s, prefix string) (string, bool) {
	if !strings.HasPrefix(s, prefix) || !strings.HasSuffix(s, "]") {
		return "", false
	}
	return s[len(prefix) : len(s)-1], true
}

// splitMap 在关闭键的顶层 ']' 处拆分 map[...] 内部。
func splitMap(inner string) (string, string) {
	depth := 0
	for i, r := range inner {
		switch r {
		case '[':
			depth++
		case ']':
			if depth == 0 {
				return inner[:i], inner[i+1:]
			}
			depth--
		}
	}
	return "string", inner
}

// SplitTop 在括号深度为零处按 sep 拆分 s，并尊重引号。
func SplitTop(s string, sep rune) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	var quote rune
	escaped := false
	for _, r := range s {
		if quote != 0 {
			cur.WriteRune(r)
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == quote {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			cur.WriteRune(r)
		case '(', '[', '{', '<':
			depth++
			cur.WriteRune(r)
		case ')', ']', '}', '>':
			if depth > 0 {
				depth--
			}
			cur.WriteRune(r)
		default:
			if r == sep && depth == 0 {
				out = append(out, strings.TrimSpace(cur.String()))
				cur.Reset()
				continue
			}
			cur.WriteRune(r)
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// SplitGeneric 把 "List<String>" 拆成 "List" 和 ["String"]。
// 没有泛型参数列表时，把整段输入当作名称返回。
func SplitGeneric(s string) (string, []string) {
	s = strings.TrimSpace(s)
	open := strings.IndexByte(s, '<')
	if open < 0 || !strings.HasSuffix(s, ">") {
		return s, nil
	}
	name := strings.TrimSpace(s[:open])
	inner := s[open+1 : len(s)-1]
	return name, SplitTop(inner, ',')
}

// GoName 把源函数名转换成导出的 Go 标识符。
func GoName(source string) string {
	parts := strings.Split(strings.TrimSpace(source), "_")
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		runes := []rune(p)
		runes[0] = unicode.ToUpper(runes[0])
		b.WriteString(string(runes))
	}
	name := b.String()
	if name == "" {
		name = "Fn"
	}
	if !unicode.IsLetter([]rune(name)[0]) && []rune(name)[0] != '_' {
		name = "N" + name
	}
	return name
}

// GoParam 把源参数名转换成非关键字的 lowerCamel Go 标识符。
func GoParam(source string) string {
	parts := strings.Split(strings.TrimSpace(source), "_")
	var b strings.Builder
	for i, p := range parts {
		if p == "" {
			continue
		}
		runes := []rune(p)
		if i == 0 {
			runes[0] = unicode.ToLower(runes[0])
		} else {
			runes[0] = unicode.ToUpper(runes[0])
		}
		b.WriteString(string(runes))
	}
	name := b.String()
	if name == "" {
		name = "arg"
	}
	if name == "err" {
		name = "errValue"
	}
	if goKeywords[name] {
		name += "Value"
	}
	runes := []rune(name)
	if !unicode.IsLetter(runes[0]) && runes[0] != '_' {
		name = "v" + name
	}
	return name
}

// PackageName 从单元路径推导 Go 包名。
func PackageName(unitPath string) string {
	base := unitPath
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = base[:i]
	}
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	name := b.String()
	if name == "" {
		return "unit"
	}
	runes := []rune(name)
	if !unicode.IsLetter(runes[0]) && runes[0] != '_' {
		name = "pkg_" + name
	}
	if goKeywords[name] {
		name += "_"
	}
	return name
}

var goKeywords = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true,
	"default": true, "defer": true, "else": true, "fallthrough": true, "for": true,
	"func": true, "go": true, "goto": true, "if": true, "import": true,
	"interface": true, "map": true, "package": true, "range": true, "return": true,
	"select": true, "struct": true, "switch": true, "type": true, "var": true,
}

// CommentPrefixes 是 lang 中表示整行注释的行首。`* `、`*/` 而不是 `*`，
// 让以解引用开头的 C/Go 行仍算代码。用于统计有效代码行。
func (l Lang) CommentPrefixes() []string {
	switch l {
	case Python, Ruby:
		return []string{"#"}
	case Php:
		return []string{"//", "#", "/*", "* ", "*/"}
	case Powershell:
		return []string{"#", "<#"}
	default:
		return []string{"//", "/*", "* ", "*/"}
	}
}

// LogicalLines 统计非空、非整行注释的行，与 rust-anything 的
// syntax::code_lines 一致。`Lines` 字段仍是物理行数，供录制/报告使用。
func LogicalLines(text string, l Lang) int {
	prefixes := l.CommentPrefixes()
	count := 0
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		comment := false
		for _, prefix := range prefixes {
			if strings.HasPrefix(trimmed, prefix) || trimmed == strings.TrimRight(prefix, " ") {
				comment = true
				break
			}
		}
		if !comment {
			count++
		}
	}
	return count
}
