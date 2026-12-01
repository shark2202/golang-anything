package lang

import "strings"

// tsDefaultLiteral 判断参数的默认值表达式能否脱离原始模块求值。能安全复制的
// 表达式被规范化为紧凑文本，供生成的 JS/TS 宿主 wrapper 作为默认参数、以及
// 录制驱动用 `new Function('return (expr)')()` 还原省略的尾参；依赖原始模块
// 运行时（模块/导入绑定、`this`、`await`、模板替换、未知调用）的表达式返回空。
//
// 支持的子集是自包含的 JS 表达式：数字、字符串、布尔、null、NaN、Infinity，
// 括号，数组/对象字面量，一元/二元/逻辑/条件运算，以及对内置的确定性函数
// （Math 的纯函数、Number/String/Boolean/parseInt/parseFloat/isNaN/isFinite）
// 的调用。`undefined` 不在其中：它穿过 JSON 边界会变成 Go 零值，语义不同。
//
// 参数来自词法 token 的拼接（`- 1`、`[ ]`），先重新分词再校验；字符串保留
// 原始文本，其余 token 直接相连得到规范形式。
func tsDefaultLiteral(expr string) string {
	toks, ok := tsDefaultTokens(expr)
	if !ok || len(toks) == 0 {
		return ""
	}
	p := &tsDefParser{toks: toks}
	if !p.expr() || p.pos != len(p.toks) {
		return ""
	}
	return joinDefTokens(toks)
}

// joinDefTokens 把 token 连成规范文本。相邻的 `+`/`-` 必须留一个空格，
// 否则 `- -1`、`1 + +2` 会合并成 `--1`/`1++2` 这样的非法 token；其余
// token 相连是安全的（字符串保留内部空白，标识符只白名单内的内置对象）。
func joinDefTokens(toks []string) string {
	var b strings.Builder
	for i, tok := range toks {
		if i > 0 {
			prev := toks[i-1]
			last, first := prev[len(prev)-1], tok[0]
			if (last == '+' || last == '-') && (first == '+' || first == '-') {
				b.WriteByte(' ')
			}
		}
		b.WriteString(tok)
	}
	return b.String()
}

// tsDefaultTokens 把表达式切成标识符、数字、字符串和运算符 token。无法识别
// 的字符（反引号模板、正则、赋值、展开等）让整个表达式不可复制。
func tsDefaultTokens(text string) ([]string, bool) {
	var out []string
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '"' || c == '\'':
			j, ok := scanJSString(text, i)
			if !ok {
				return nil, false
			}
			out = append(out, text[i:j])
			i = j
		case isJSIdentStart(c):
			j := i + 1
			for j < len(text) && isJSIdentPart(text[j]) {
				j++
			}
			out = append(out, text[i:j])
			i = j
		case isJSDecDigit(c) || (c == '.' && i+1 < len(text) && isJSDecDigit(text[i+1])):
			j, ok := scanJSNumber(text, i)
			if !ok {
				return nil, false
			}
			out = append(out, text[i:j])
			i = j
		default:
			op, ok := scanJSOperator(text, i)
			if !ok {
				return nil, false
			}
			out = append(out, op)
			i += len(op)
		}
	}
	return out, true
}

func isJSDecDigit(c byte) bool { return c >= '0' && c <= '9' }
func isJSHexDigit(c byte) bool {
	return isJSDecDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
func isJSIdentStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
func isJSIdentPart(c byte) bool { return isJSIdentStart(c) || isJSDecDigit(c) }

// scanJSString 返回字符串字面量的结束位置（不含）。未闭合或跨行返回 false。
func scanJSString(s string, i int) (int, bool) {
	quote := s[i]
	for j := i + 1; j < len(s); {
		switch s[j] {
		case '\\':
			if j+1 >= len(s) {
				return 0, false
			}
			j += 2
		case quote:
			return j + 1, true
		case '\n':
			return 0, false
		default:
			j++
		}
	}
	return 0, false
}

// scanJSNumber 返回数字字面量的结束位置。BigInt（`n` 后缀）和不合法的
// 指数/进制返回 false。
func scanJSNumber(s string, i int) (int, bool) {
	j := i
	if s[j] == '0' && j+1 < len(s) {
		switch s[j+1] {
		case 'x', 'X', 'b', 'B', 'o', 'O':
			j += 2
			digits := 0
			for j < len(s) && (isJSHexDigit(s[j]) || s[j] == '_') {
				if s[j] != '_' {
					digits++
				}
				j++
			}
			if digits == 0 || (j < len(s) && isJSIdentPart(s[j])) {
				return 0, false
			}
			return j, true
		}
	}
	digits := 0
	for j < len(s) && (isJSDecDigit(s[j]) || s[j] == '_') {
		if s[j] != '_' {
			digits++
		}
		j++
	}
	if j < len(s) && s[j] == '.' {
		j++
		for j < len(s) && (isJSDecDigit(s[j]) || s[j] == '_') {
			if s[j] != '_' {
				digits++
			}
			j++
		}
	}
	if digits == 0 {
		return 0, false
	}
	if j < len(s) && (s[j] == 'e' || s[j] == 'E') {
		j++
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		exp := 0
		for j < len(s) && (isJSDecDigit(s[j]) || s[j] == '_') {
			if s[j] != '_' {
				exp++
			}
			j++
		}
		if exp == 0 {
			return 0, false
		}
	}
	if j < len(s) && isJSIdentPart(s[j]) {
		return 0, false
	}
	return j, true
}

// jsOperators 按长度从长到短排列，保证 `===` 先于 `==`、`>>>` 先于 `>>`。
var jsOperators = []string{
	">>>", "===", "!==", "**", "&&", "||", "??", "<<", ">>", "<=", ">=", "==", "!=",
	"+", "-", "*", "/", "%", "<", ">", "&", "|", "^", "!", "~", "?", ":",
	",", ".", "(", ")", "[", "]", "{", "}",
}

func scanJSOperator(s string, i int) (string, bool) {
	for _, op := range jsOperators {
		if strings.HasPrefix(s[i:], op) {
			return op, true
		}
	}
	return "", false
}

// tsDefValue 记住 primary 是否是允许成员访问/调用的内置对象。
type tsDefValue int

const (
	tsDefPlain tsDefValue = iota
	tsDefMath
	tsDefNumber
	tsDefCallable
)

type tsDefParser struct {
	toks []string
	pos  int
}

func (p *tsDefParser) peek() string {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return ""
}

func (p *tsDefParser) take(op string) bool {
	if p.peek() == op {
		p.pos++
		return true
	}
	return false
}

// expr := conditional
func (p *tsDefParser) expr() bool { return p.conditional() }

func (p *tsDefParser) conditional() bool {
	if !p.binary(0) {
		return false
	}
	if p.take("?") {
		if !p.expr() || !p.take(":") {
			return false
		}
		return p.expr()
	}
	return true
}

// binary 是优先级爬升解析；** 右结合，其余左结合。
func (p *tsDefParser) binary(min int) bool {
	if !p.unary() {
		return false
	}
	for {
		op := p.peek()
		prec, ok := tsBinaryPrec(op)
		if !ok || prec < min {
			return true
		}
		p.pos++
		next := prec + 1
		if op == "**" {
			next = prec
		}
		if !p.binary(next) {
			return false
		}
	}
}

func tsBinaryPrec(op string) (int, bool) {
	switch op {
	case "??":
		return 1, true
	case "||":
		return 2, true
	case "&&":
		return 3, true
	case "|":
		return 4, true
	case "^":
		return 5, true
	case "&":
		return 6, true
	case "==", "!=", "===", "!==":
		return 7, true
	case "<", ">", "<=", ">=":
		return 8, true
	case "<<", ">>", ">>>":
		return 9, true
	case "+", "-":
		return 10, true
	case "*", "/", "%":
		return 11, true
	case "**":
		return 12, true
	}
	return 0, false
}

func (p *tsDefParser) unary() bool {
	switch p.peek() {
	case "+", "-", "!", "~":
		p.pos++
		return p.unary()
	}
	return p.postfix()
}

// postfix 解析成员访问和调用。只有内置对象可以访问成员；只有内置函数可以
// 被调用；表达式最终必须是值（plain），所以裸的内置对象/函数引用（会求值成
// 对象/函数）被拒绝。
func (p *tsDefParser) postfix() bool {
	kind, ok := p.primary()
	if !ok {
		return false
	}
	for {
		switch p.peek() {
		case ".":
			p.pos++
			member := p.peek()
			if !isJSIdent(member) {
				return false
			}
			p.pos++
			switch kind {
			case tsDefMath:
				if tsMathConstant(member) {
					kind = tsDefPlain
				} else if tsMathFunction(member) {
					kind = tsDefCallable
				} else {
					return false
				}
			case tsDefNumber:
				if !tsNumberConstant(member) {
					return false
				}
				kind = tsDefPlain
			default:
				return false
			}
		case "(":
			// Number 既是可调用转换函数，也是常量的命名空间。
			if kind != tsDefCallable && kind != tsDefNumber {
				return false
			}
			p.pos++
			if !p.take(")") {
				for {
					if !p.expr() {
						return false
					}
					if p.take(",") {
						continue
					}
					if !p.take(")") {
						return false
					}
					break
				}
			}
			kind = tsDefPlain
		default:
			return kind == tsDefPlain
		}
	}
}

func (p *tsDefParser) primary() (tsDefValue, bool) {
	tok := p.peek()
	switch tok {
	case "":
		return 0, false
	case "true", "false", "null", "NaN", "Infinity":
		p.pos++
		return tsDefPlain, true
	case "(":
		p.pos++
		if !p.expr() || !p.take(")") {
			return 0, false
		}
		return tsDefPlain, true
	case "[":
		p.pos++
		if !p.take("]") {
			for {
				if !p.expr() {
					return 0, false
				}
				if p.take(",") {
					continue
				}
				if !p.take("]") {
					return 0, false
				}
				break
			}
		}
		return tsDefPlain, true
	case "{":
		p.pos++
		if !p.take("}") {
			for {
				if !p.objectKey() || !p.take(":") || !p.expr() {
					return 0, false
				}
				if p.take(",") {
					continue
				}
				if !p.take("}") {
					return 0, false
				}
				break
			}
		}
		return tsDefPlain, true
	case "Math":
		p.pos++
		return tsDefMath, true
	case "Number":
		p.pos++
		return tsDefNumber, true
	case "String", "Boolean", "parseInt", "parseFloat", "isNaN", "isFinite":
		p.pos++
		return tsDefCallable, true
	}
	if isJSNumberToken(tok) || isJSStringToken(tok) {
		p.pos++
		return tsDefPlain, true
	}
	return 0, false
}

// objectKey 接受标识符、字符串或数字键；计算键（`[expr]`）和展开被拒绝。
func (p *tsDefParser) objectKey() bool {
	tok := p.peek()
	if !isJSIdent(tok) && !isJSNumberToken(tok) && !isJSStringToken(tok) {
		return false
	}
	p.pos++
	return true
}

func isJSIdent(s string) bool {
	if s == "" || !isJSIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isJSIdentPart(s[i]) {
			return false
		}
	}
	return true
}

func isJSNumberToken(s string) bool {
	if s == "" {
		return false
	}
	return isJSDecDigit(s[0]) || (s[0] == '.' && len(s) > 1 && isJSDecDigit(s[1]))
}

func isJSStringToken(s string) bool {
	return len(s) >= 2 && (s[0] == '"' || s[0] == '\'')
}

func tsMathFunction(name string) bool {
	switch name {
	case "abs", "acos", "acosh", "asin", "asinh", "atan", "atan2", "atanh",
		"cbrt", "ceil", "clz32", "cos", "cosh", "exp", "expm1", "floor",
		"fround", "hypot", "imul", "log", "log10", "log1p", "log2", "max",
		"min", "pow", "round", "sign", "sin", "sinh", "sqrt", "tan", "tanh",
		"trunc":
		return true
	}
	return false
}

func tsMathConstant(name string) bool {
	switch name {
	case "E", "LN10", "LN2", "LOG10E", "LOG2E", "PI", "SQRT1_2", "SQRT2":
		return true
	}
	return false
}

func tsNumberConstant(name string) bool {
	switch name {
	case "EPSILON", "MAX_SAFE_INTEGER", "MAX_VALUE", "MIN_SAFE_INTEGER",
		"MIN_VALUE", "NEGATIVE_INFINITY", "NaN", "POSITIVE_INFINITY":
		return true
	}
	return false
}
