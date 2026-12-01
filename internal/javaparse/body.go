package javaparse

import "strings"

// BodyOpen 返回方法体左花括号之后的字节偏移。name 是方法名，line 是方法名
// 所在行（1 起，与 model.Func.Line 相同）。注释和字符串/字符字面量里的花括号
// 不算，因为 javaLexLines 会把它们抹成空格且保持字节偏移。
//
// 只用于有方法体的方法；抽象或 native 方法（以 ';' 结束）返回 false。
func BodyOpen(src []byte, name string, line int) (int, bool) {
	if line < 1 || name == "" {
		return 0, false
	}
	lines := strings.Split(string(src), "\n")
	if line > len(lines) {
		return 0, false
	}
	masked, _ := javaLexLines(lines)
	text := strings.Join(masked, "\n")
	from := 0
	for i := 0; i < line-1; i++ {
		from += len(lines[i]) + 1
	}
	i := wordFrom(text, from, name)
	if i < 0 {
		return 0, false
	}
	i += len(name)
	for i < len(text) && isASCIISpace(text[i]) {
		i++
	}
	if i >= len(text) || text[i] != '(' {
		return 0, false
	}
	depth := 0
	for ; i < len(text); i++ {
		switch text[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				i++
				goto signatureEnd
			}
		}
	}
	return 0, false

signatureEnd:
	// throws 子句可能延续多行；方法体之前不会再有别的花括号。
	for ; i < len(text); i++ {
		switch text[i] {
		case '{':
			return i + 1, true
		case ';':
			return 0, false
		}
	}
	return 0, false
}

// wordFrom 从 from 开始找完整的标识符 word；找不到返回 -1。
func wordFrom(text string, from int, word string) int {
	for from < len(text) {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return -1
		}
		i += from
		before := i == 0 || !isIdentPart(text[i-1])
		after := i+len(word) >= len(text) || !isIdentPart(text[i+len(word)])
		if before && after {
			return i
		}
		from = i + 1
	}
	return -1
}
