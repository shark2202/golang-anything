package pyparse

import (
	"sort"
	"strings"
)

// DataclassField 是 dataclass 的一个字段。
type DataclassField struct {
	Name     string
	Type     string
	Optional bool // 字段有默认值
}

// Dataclass 是文件顶层的一个 dataclass。
type Dataclass struct {
	Name   string
	Line   int
	Fields []DataclassField
}

// DataclassTypes 返回文件顶层用 @dataclass 装饰的类及其字段。生成的输入
// 可以用它构造实例。
func DataclassTypes(source string) []Dataclass {
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	var out []Dataclass
	pending := false
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(stripComment(line))
		if trimmed == "" {
			continue
		}
		if indent(line) == 0 && strings.HasPrefix(trimmed, "@") {
			if strings.Contains(trimmed, "dataclass") {
				pending = true
			}
			continue
		}
		if indent(line) == 0 && strings.HasPrefix(trimmed, "class ") {
			if !pending {
				continue
			}
			pending = false
			name := classDeclName(trimmed)
			if name == "" {
				continue
			}
			dc := Dataclass{Name: name, Line: i + 1}
			for j := i + 1; j < len(lines); j++ {
				body := lines[j]
				bodyTrim := strings.TrimSpace(stripComment(body))
				if bodyTrim == "" || strings.HasPrefix(bodyTrim, "#") {
					continue
				}
				if indent(body) == 0 {
					break
				}
				field, ok := dataclassField(bodyTrim)
				if ok {
					dc.Fields = append(dc.Fields, field)
				}
			}
			out = append(out, dc)
			continue
		}
		if indent(line) == 0 {
			pending = false
		}
	}
	return out
}

func classDeclName(trimmed string) string {
	rest := strings.TrimPrefix(trimmed, "class ")
	rest = strings.TrimSpace(rest)
	for i, c := range rest {
		if c == ':' || c == '(' || c == ' ' || c == '\t' {
			return rest[:i]
		}
	}
	return rest
}

func dataclassField(trimmed string) (DataclassField, bool) {
	if strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "async def ") ||
		strings.HasPrefix(trimmed, "@") || strings.HasPrefix(trimmed, "class ") {
		return DataclassField{}, false
	}
	left, right, hasDefault := splitFirstTop(trimmed, '=')
	name, hint, hasHint := splitFirstTop(left, ':')
	name = strings.TrimSpace(name)
	hint = strings.TrimSpace(hint)
	if !hasHint || name == "" || !isIdentText(name) {
		return DataclassField{}, false
	}
	if strings.HasPrefix(hint, "ClassVar") || strings.HasPrefix(hint, "typing.ClassVar") {
		return DataclassField{}, false
	}
	return DataclassField{Name: name, Type: hint, Optional: hasDefault && strings.TrimSpace(right) != ""}, true
}

func isIdentText(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80 {
			continue
		}
		if i == 0 {
			return false
		}
		return false
	}
	return true
}

// Compiled 是 Python 装饰器在运行时编译的函数。
type Compiled struct {
	Name     string
	Line     int
	Compiler string // numba、Cython 或 JAX
}

// PythonCompiled 返回被 @numba.jit、@cython 等装饰的函数：它们已经编译，
// 移植收益与普通 Python 不同。
func PythonCompiled(source string) []Compiled {
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	var out []Compiled
	pending := ""
	depth := 0
	for i, line := range lines {
		t := strings.TrimLeft(line, " \t")
		if depth > 0 {
			depth += parenBalance(t)
			if depth < 0 {
				depth = 0
			}
			continue
		}
		if strings.HasPrefix(t, "@") {
			if pending == "" {
				pending = compiledBy(t[1:])
			}
			depth = parenBalance(t)
			if depth < 0 {
				depth = 0
			}
			continue
		}
		if strings.HasPrefix(t, "def ") || strings.HasPrefix(t, "async def ") {
			if pending != "" {
				name := definitionName(t)
				if name != "" {
					out = append(out, Compiled{Name: name, Line: i + 1, Compiler: pending})
				}
				pending = ""
			}
			continue
		}
		if t != "" && !strings.HasPrefix(t, "#") {
			pending = ""
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return out
}

func definitionName(t string) string {
	t = strings.TrimPrefix(t, "async ")
	t = strings.TrimPrefix(t, "def ")
	for i, c := range t {
		if c == '(' || c == ':' || c == ' ' || c == '\t' {
			return strings.TrimSpace(t[:i])
		}
	}
	return strings.TrimSpace(t)
}

func parenBalance(line string) int {
	n := 0
	for _, c := range line {
		switch c {
		case '(':
			n++
		case ')':
			n--
		}
	}
	return n
}

func compiledBy(decorator string) string {
	name := strings.TrimSpace(decorator)
	if i := strings.IndexByte(name, '('); i >= 0 {
		name = name[:i]
	}
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "cython.") {
		return "Cython"
	}
	module, last := "", name
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		module, last = name[:i], name[i+1:]
	}
	if module == "jax" || strings.HasPrefix(module, "jax.") {
		if last == "jit" {
			return "JAX"
		}
	}
	numbaModule := module == "" || module == "numba" || module == "nb" || module == "cuda" || module == "numba.cuda"
	switch last {
	case "jit", "njit", "vectorize", "guvectorize", "cfunc", "stencil", "generated_jit":
		if numbaModule {
			return "numba"
		}
	}
	return ""
}
