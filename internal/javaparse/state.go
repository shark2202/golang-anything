package javaparse

import (
	"strings"
)

// Java 方法直接读取的环境：时钟与默认 locale。端口会读它运行的那台机器，
// 而不是原件运行时的那台，所以这些方法留在 Java（rust 的 reads_environment）。
var (
	clockCalls = []string{
		"System.currentTimeMillis",
		"System.nanoTime",
		"Instant.now",
		"LocalDate.now",
		"LocalTime.now",
		"LocalDateTime.now",
		"ZonedDateTime.now",
		"OffsetDateTime.now",
		"Clock.systemUTC",
	}
	localeCalls = []string{
		"Locale.getDefault",
		"TimeZone.getDefault",
		"ZoneId.systemDefault",
		"Charset.defaultCharset",
	}
)

// stateReason 说明一个方法为什么不能跨桥：读了时钟、默认 locale，或通过
// 单例访问器读了应用状态（`X.getInstance()` / `X.instance()`）。
func stateReason(calls []string) string {
	if call := findCall(calls, clockCalls); call != "" {
		return "reads the clock (`" + call + "`)"
	}
	if call := findCall(calls, localeCalls); call != "" {
		return "reads the default locale (`" + call + "`)"
	}
	for _, call := range calls {
		if isSingletonCall(call) {
			return "reads app state (`" + call + "`)"
		}
	}
	return ""
}

func findCall(calls, names []string) string {
	for _, call := range calls {
		for _, name := range names {
			if call == name || strings.HasSuffix(call, "."+name) {
				return call
			}
		}
	}
	return ""
}

// isSingletonCall 与 rust-anything 的 lang::is_singleton_call 相同：
// `X.instance` / `X.getInstance`（类名大写），或裸露的 `getInstance`。
func isSingletonCall(call string) bool {
	owner, name := "", call
	if i := strings.LastIndexByte(call, '.'); i >= 0 {
		owner, name = call[:i], call[i+1:]
	}
	if name != "instance" && name != "getInstance" {
		return false
	}
	if owner == "" {
		return name == "getInstance"
	}
	last := owner
	if i := strings.LastIndexByte(owner, '.'); i >= 0 {
		last = owner[i+1:]
	}
	r := []rune(last)
	return len(r) > 0 && r[0] >= 'A' && r[0] <= 'Z'
}

// staticFieldReason 判断方法体是否读了（或写了）类的 mutable static 字段。
// 与 rust 的 reads_static_field 同口径：参数与局部变量遮蔽字段时不算；
// 方法名（后面跟 `(`）不算；`其它对象.字段` 不算，只有裸字段、`this.字段`
// 和 `类名.字段` 才算。扫描跳过注释、字符串与字符字面量。
func staticFieldReason(body, class string, fields []string, skip map[string]bool) string {
	for _, name := range fields {
		if skip[name] {
			continue
		}
		if readsStaticIdentifier(body, class, name) {
			return "reads app state (the static field `" + name + "`)"
		}
	}
	return ""
}

type javaToken struct {
	text  string
	punct byte
}

// javaTokens 把方法体切成标识符与单字节标点，跳过注释、字符串和字符字面量。
func javaTokens(body string) []javaToken {
	var out []javaToken
	for i := 0; i < len(body); {
		c := body[i]
		switch {
		case c == '/' && i+1 < len(body) && body[i+1] == '/':
			for i < len(body) && body[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(body) && body[i+1] == '*':
			i += 2
			for i+1 < len(body) && !(body[i] == '*' && body[i+1] == '/') {
				i++
			}
			i += 2
		case c == '"' || c == '\'':
			quote := c
			i++
			for i < len(body) && body[i] != quote {
				if body[i] == '\\' && i+1 < len(body) {
					i++
				}
				i++
			}
			i++
		case isJavaIdentStart(c):
			start := i
			for i < len(body) && isJavaIdentPart(body[i]) {
				i++
			}
			out = append(out, javaToken{text: body[start:i]})
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		default:
			out = append(out, javaToken{punct: c})
			i++
		}
	}
	return out
}

func readsStaticIdentifier(body, class, name string) bool {
	tokens := javaTokens(body)
	for i, tok := range tokens {
		if tok.text != name {
			continue
		}
		if i+1 < len(tokens) && tokens[i+1].punct == '(' {
			continue // 方法调用，不是字段
		}
		if i >= 2 && tokens[i-1].punct == '.' {
			q := tokens[i-2].text
			if q != "this" && q != class {
				continue // 其它对象上的同名字段
			}
		}
		return true
	}
	return false
}

func isJavaIdentStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isJavaIdentPart(c byte) bool {
	return isJavaIdentStart(c) || (c >= '0' && c <= '9')
}
