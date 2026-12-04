package analyze

import (
	"strings"

	"golang-anything/internal/model"
	"golang-anything/internal/tsparse"
)

// syntaxError 优先使用 tree-sitter 的 has_error()，这与 rust-anything 的
// 判断同源。语法包不可用或返回 Go 错误时，退回原来的保守配对检查。
func syntaxError(lang model.Lang, text string) bool {
	switch lang {
	case model.Python:
		return grammarError(tsparse.Python, text)
	case model.Java:
		return grammarError(tsparse.Java, text)
	case model.Csharp:
		return grammarError(tsparse.CSharp, text)
	case model.Swift:
		return grammarError(tsparse.Swift, text)
	case model.Ts:
		// The caller has only model.Ts for both TypeScript and JavaScript.
		// Report an error only when every candidate grammar rejects the file,
		// so valid JS or JSX syntax is not flagged by the TS grammar.
		if grammarOK(tsparse.TypeScript, text) || grammarOK(tsparse.JavaScript, text) || grammarOK(tsparse.TSX, text) {
			return false
		}
		return true
	default:
		return false
	}
}

// grammarOK reports whether the grammar both parses and holds no error node.
// A Go-level failure is treated as "not usable" rather than an error.
func grammarOK(grammar tsparse.Lang, text string) bool {
	file, err := tsparse.Parse(grammar, []byte(text))
	if err != nil {
		return false
	}
	defer file.Close()
	return !file.HasError()
}

func grammarError(grammar tsparse.Lang, text string) bool {
	file, err := tsparse.Parse(grammar, []byte(text))
	if err != nil {
		return coarseSyntaxErrorFor(grammar, text)
	}
	defer file.Close()
	return file.HasError()
}

// coarseSyntaxErrorFor is the pre-tree-sitter fallback for a grammar that
// could not even be loaded.
func coarseSyntaxErrorFor(grammar tsparse.Lang, text string) bool {
	switch grammar {
	case tsparse.Python:
		return !balancedDelimiters(text, model.Python) || pythonHeaderError(text)
	case tsparse.Java:
		return !balancedDelimiters(text, model.Java)
	case tsparse.CSharp:
		return !balancedDelimiters(text, model.Csharp)
	case tsparse.Swift:
		return !balancedDelimiters(text, model.Swift)
	}
	return false
}

// balancedDelimiters 跳过注释与字符串后检查 ()[]{} 配对。
func balancedDelimiters(src string, lang model.Lang) bool {
	var stack []byte
	for i := 0; i < len(src); {
		c := src[i]
		// 行注释。
		if (lang == model.Python || lang == model.Ruby) && c == '#' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		if lang != model.Python && lang != model.Ruby && c == '/' && i+1 < len(src) && src[i+1] == '/' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		// 块注释。
		if lang != model.Python && lang != model.Ruby && c == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			closed := false
			for i+1 < len(src) {
				if src[i] == '*' && src[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				return false
			}
			continue
		}
		// Python 三引号字符串。
		if lang == model.Python && i+2 < len(src) && (src[i:i+3] == `"""` || src[i:i+3] == "'''") {
			quote := src[i : i+3]
			i += 3
			closed := false
			for i+3 <= len(src) {
				if src[i:i+3] == quote {
					i += 3
					closed = true
					break
				}
				i++
			}
			if !closed {
				return false
			}
			continue
		}
		// Java 文本块。
		if lang == model.Java && i+2 < len(src) && src[i:i+3] == `"""` {
			i += 3
			closed := false
			for i+3 <= len(src) {
				if src[i:i+3] == `"""` {
					i += 3
					closed = true
					break
				}
				i++
			}
			if !closed {
				return false
			}
			continue
		}
		// 普通字符串与模板字符串。Python/Java 的单双引号字符串不能跨行
		// （反斜杠续行除外）；TS 模板字符串可以。
		if c == '"' || c == '\'' || (lang == model.Ts && c == '`') {
			quote := c
			i++
			closed := false
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == quote {
					i++
					closed = true
					break
				}
				if src[i] == '\n' && quote != '`' {
					return false
				}
				i++
			}
			if !closed {
				return false
			}
			continue
		}
		switch c {
		case '(', '[', '{':
			stack = append(stack, c)
		case ')', ']', '}':
			if len(stack) == 0 || !matchingDelimiter(stack[len(stack)-1], c) {
				return false
			}
			stack = stack[:len(stack)-1]
		}
		i++
	}
	return len(stack) == 0
}

func matchingDelimiter(open, close byte) bool {
	return open == '(' && close == ')' || open == '[' && close == ']' || open == '{' && close == '}'
}

// codeOnly 把注释和字符串内容替换成空格（保留换行），用于数循环和
// 语句模式；文档字符串里的 "for" 不再算循环。
func codeOnly(src string, lang model.Lang) string {
	out := []byte(src)
	blank := func(from, to int) {
		if to > len(out) {
			to = len(out)
		}
		for i := from; i < to; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	for i := 0; i < len(src); {
		c := src[i]
		if (lang == model.Python || lang == model.Ruby) && c == '#' {
			j := i
			for j < len(src) && src[j] != '\n' {
				j++
			}
			blank(i, j)
			i = j
			continue
		}
		if lang != model.Python && lang != model.Ruby && c == '/' && i+1 < len(src) && src[i+1] == '/' {
			j := i
			for j < len(src) && src[j] != '\n' {
				j++
			}
			blank(i, j)
			i = j
			continue
		}
		if lang != model.Python && lang != model.Ruby && c == '/' && i+1 < len(src) && src[i+1] == '*' {
			j := i + 2
			for j+1 < len(src) && !(src[j] == '*' && src[j+1] == '/') {
				j++
			}
			j = minInt(j+2, len(src))
			blank(i, j)
			i = j
			continue
		}
		if lang == model.Python && i+2 < len(src) && (src[i:i+3] == `"""` || src[i:i+3] == "'''") {
			quote := src[i : i+3]
			j := i + 3
			for j+2 <= len(src) && src[j:j+3] != quote {
				j++
			}
			j = minInt(j+3, len(src))
			blank(i, j)
			i = j
			continue
		}
		if lang == model.Java && i+2 < len(src) && src[i:i+3] == `"""` {
			j := i + 3
			for j+2 <= len(src) && src[j:j+3] != `"""` {
				j++
			}
			j = minInt(j+3, len(src))
			blank(i, j)
			i = j
			continue
		}
		if c == '"' || c == '\'' || (lang == model.Ts && c == '`') {
			quote := c
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == quote {
					j++
					break
				}
				j++
			}
			j = minInt(j, len(src))
			blank(i, j)
			i = j
			continue
		}
		i++
	}
	return string(out)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// pythonHeaderError 找到没有冒号的顶栏 def/class 行。函数签名可能跨行，
// 因此括号未闭合或行尾是反斜杠时交给括号检查。
func pythonHeaderError(text string) bool {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(stripHashComment(raw))
		if line == "" {
			continue
		}
		header := strings.HasPrefix(line, "def ") ||
			strings.HasPrefix(line, "async def ") ||
			strings.HasPrefix(line, "class ")
		if !header {
			continue
		}
		if strings.Contains(line, ":") || strings.HasSuffix(line, "\\") {
			continue
		}
		if strings.Count(line, "(") > strings.Count(line, ")") {
			continue
		}
		return true
	}
	return false
}
