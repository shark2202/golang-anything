package model

import "strings"

// ParsePyType 把 Python 注解映射到方言。
// 桥接无法承载的注解会变成 opaque，并保留原拼写作为原因。
func ParsePyType(expr string) Type {
	s := strings.TrimSpace(expr)
	if s == "" {
		return Type{Kind: Any}
	}
	// 前向引用是带引号的字符串。
	s = strings.TrimSpace(strings.Trim(s, `"'`))
	s = strings.TrimPrefix(s, "typing.")
	s = strings.TrimPrefix(s, "builtins.")
	s = strings.TrimPrefix(s, "collections.abc.")

	if parts := SplitTop(s, '|'); len(parts) > 1 {
		var rest []string
		for _, p := range parts {
			if p != "None" {
				rest = append(rest, p)
			}
		}
		switch len(rest) {
		case 0:
			return Type{Kind: Void}
		case 1:
			t := ParsePyType(rest[0])
			if len(rest) != len(parts) {
				return Type{Kind: Optional, Elem: &t}
			}
			return t
		}
		return Type{Kind: Any, Opaque: s}
	}

	name, args := splitPyGeneric(s)
	switch name {
	case "None":
		return Type{Kind: Void}
	case "str":
		return Type{Kind: String}
	case "bytes", "bytearray":
		return Type{Kind: Bytes}
	case "int":
		return Type{Kind: Int}
	case "float":
		return Type{Kind: Float64}
	case "bool":
		return Type{Kind: Bool}
	case "Any", "object":
		return Type{Kind: Any}
	case "Optional":
		if len(args) == 1 {
			e := ParsePyType(args[0])
			return Type{Kind: Optional, Elem: &e}
		}
		return Type{Kind: Optional, Elem: &Type{Kind: Any}}
	case "Callable":
		if len(args) != 2 {
			return Type{Kind: Any, Opaque: s}
		}
		params := strings.TrimSpace(args[0])
		if params == "..." || !strings.HasPrefix(params, "[") || !strings.HasSuffix(params, "]") {
			return Type{Kind: Any, Opaque: s}
		}
		sig := CallbackSig{}
		for _, p := range SplitTop(params[1:len(params)-1], ',') {
			if strings.TrimSpace(p) == "" {
				continue
			}
			sig.Params = append(sig.Params, ParsePyType(p))
		}
		result := strings.TrimSpace(args[1])
		if result != "None" && result != "" {
			sig.Results = []Type{ParsePyType(result)}
		}
		return Type{Kind: Callback, Callback: &sig}
	case "Union":
		var rest []string
		for _, a := range args {
			if a != "None" {
				rest = append(rest, a)
			}
		}
		if len(rest) == 1 {
			t := ParsePyType(rest[0])
			if len(rest) != len(args) {
				return Type{Kind: Optional, Elem: &t}
			}
			return t
		}
		return Type{Kind: Any, Opaque: s}
	case "list", "List", "Sequence", "MutableSequence", "Iterable", "Iterator", "Collection":
		if len(args) == 0 {
			return Type{Kind: List, Elem: &Type{Kind: Any}}
		}
		e := ParsePyType(args[0])
		return Type{Kind: List, Elem: &e}
	case "dict", "Dict", "Mapping", "MutableMapping":
		if len(args) < 2 {
			return Type{Kind: Map, Key: &Type{Kind: String}, Elem: &Type{Kind: Any}}
		}
		k := ParsePyType(args[0])
		v := ParsePyType(args[1])
		if k.Kind != String {
			return Type{Kind: Any, Opaque: s}
		}
		return Type{Kind: Map, Key: &k, Elem: &v}
	case "tuple", "Tuple":
		if len(args) == 2 && args[1] == "..." {
			e := ParsePyType(args[0])
			return Type{Kind: List, Elem: &e}
		}
		if len(args) <= 1 {
			return Type{Kind: List, Elem: &Type{Kind: Any}}
		}
		return Type{Kind: Any, Opaque: s}
	case "set", "Set", "FrozenSet", "frozenset":
		return Type{Kind: Any, Opaque: s}
	}
	return Type{Kind: Any, Opaque: s}
}

func splitPyGeneric(s string) (string, []string) {
	open := strings.IndexByte(s, '[')
	if open < 0 || !strings.HasSuffix(s, "]") {
		return s, nil
	}
	return strings.TrimSpace(s[:open]), SplitTop(s[open+1:len(s)-1], ',')
}

// SplitPyGeneric 是 Python 注解泛型拆分（Callable[[...], ...] 等）的公开形式。
func SplitPyGeneric(s string) (string, []string) {
	return splitPyGeneric(s)
}

// ParseJavaType 把 Java 类型映射到方言。
func ParseJavaType(expr string) Type {
	s := strings.TrimSpace(expr)
	if s == "" {
		return Type{Kind: Any}
	}
	if strings.HasSuffix(s, "...") {
		s = strings.TrimSuffix(s, "...")
	}
	if strings.HasSuffix(s, "[]") {
		elem := strings.TrimSpace(strings.TrimSuffix(s, "[]"))
		if elem == "byte" {
			return Type{Kind: Bytes}
		}
		e := ParseJavaType(elem)
		return Type{Kind: List, Elem: &e}
	}
	name, args := SplitGeneric(s)
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	switch name {
	case "void", "Void":
		return Type{Kind: Void}
	case "String", "CharSequence":
		return Type{Kind: String}
	case "byte", "Byte", "short", "Short", "int", "Integer":
		return Type{Kind: Int32}
	case "long", "Long":
		return Type{Kind: Int64}
	case "double", "Double":
		return Type{Kind: Float64}
	case "float", "Float":
		return Type{Kind: Float32}
	case "boolean", "Boolean":
		return Type{Kind: Bool}
	case "Object":
		return Type{Kind: Any}
	case "char", "Character", "StringBuilder", "StringBuffer":
		return Type{Kind: Any, Opaque: s}
	case "List", "ArrayList", "LinkedList", "Collection", "Iterable", "Iterator", "Stream":
		if len(args) == 0 {
			return Type{Kind: List, Elem: &Type{Kind: Any}}
		}
		e := ParseJavaType(args[0])
		return Type{Kind: List, Elem: &e}
	case "Optional":
		if len(args) == 0 {
			return Type{Kind: Optional, Elem: &Type{Kind: Any}}
		}
		e := ParseJavaType(args[0])
		return Type{Kind: Optional, Elem: &e}
	case "Map", "HashMap", "LinkedHashMap", "TreeMap", "ConcurrentHashMap":
		if len(args) < 2 {
			return Type{Kind: Map, Key: &Type{Kind: String}, Elem: &Type{Kind: Any}}
		}
		k := ParseJavaType(args[0])
		v := ParseJavaType(args[1])
		if k.Kind != String {
			return Type{Kind: Any, Opaque: s}
		}
		return Type{Kind: Map, Key: &k, Elem: &v}
	case "Set", "HashSet", "TreeSet", "LinkedHashSet":
		return Type{Kind: Any, Opaque: s}
	case "Function":
		if len(args) == 2 {
			return javaCallback(name, []Type{ParseJavaType(args[0])}, ParseJavaType(args[1]))
		}
		return Type{Kind: Any, Opaque: s}
	case "BiFunction":
		if len(args) == 3 {
			return javaCallback(name, []Type{ParseJavaType(args[0]), ParseJavaType(args[1])}, ParseJavaType(args[2]))
		}
		return Type{Kind: Any, Opaque: s}
	case "Consumer":
		if len(args) == 1 {
			return javaCallback(name, []Type{ParseJavaType(args[0])}, Type{Kind: Void})
		}
		return Type{Kind: Any, Opaque: s}
	case "BiConsumer":
		if len(args) == 2 {
			return javaCallback(name, []Type{ParseJavaType(args[0]), ParseJavaType(args[1])}, Type{Kind: Void})
		}
		return Type{Kind: Any, Opaque: s}
	case "Supplier":
		if len(args) == 1 {
			return javaCallback(name, nil, ParseJavaType(args[0]))
		}
		return Type{Kind: Any, Opaque: s}
	case "Predicate":
		if len(args) == 1 {
			return javaCallback(name, []Type{ParseJavaType(args[0])}, Type{Kind: Bool})
		}
		return Type{Kind: Any, Opaque: s}
	case "BiPredicate":
		if len(args) == 2 {
			return javaCallback(name, []Type{ParseJavaType(args[0]), ParseJavaType(args[1])}, Type{Kind: Bool})
		}
		return Type{Kind: Any, Opaque: s}
	case "UnaryOperator":
		if len(args) == 1 {
			t := ParseJavaType(args[0])
			return javaCallback(name, []Type{t}, t)
		}
		return Type{Kind: Any, Opaque: s}
	case "BinaryOperator":
		if len(args) == 1 {
			t := ParseJavaType(args[0])
			return javaCallback(name, []Type{t, t}, t)
		}
		return Type{Kind: Any, Opaque: s}
	case "Runnable":
		return javaCallback(name, nil, Type{Kind: Void})
	case "Callable":
		if len(args) == 1 {
			return javaCallback(name, nil, ParseJavaType(args[0]))
		}
		return javaCallback(name, nil, Type{Kind: Any})
	case "Comparator":
		if len(args) == 1 {
			t := ParseJavaType(args[0])
			return javaCallback(name, []Type{t, t}, Type{Kind: Int32})
		}
		return Type{Kind: Any, Opaque: s}
	}
	return Type{Kind: Any, Opaque: s}
}

// ParseCsharpType 把 C# 类型映射到方言。桥接无法承载的类型会变成
// opaque，并保留原拼写作为原因。
func ParseCsharpType(expr string) Type {
	s := strings.TrimSpace(expr)
	if s == "" {
		return Type{Kind: Any}
	}
	// ref/out/in 修饰与 params 不属于类型本身。
	for {
		trimmed := s
		for _, prefix := range []string{"global::", "ref ", "out ", "in ", "params "} {
			trimmed = strings.TrimPrefix(trimmed, prefix)
		}
		trimmed = strings.TrimSpace(trimmed)
		if trimmed == s {
			break
		}
		s = trimmed
	}
	if s == "" {
		return Type{Kind: Any}
	}
	// 值元组在 Go 方言中没有对应物；端口不能静默把它当成对象。
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		return Type{Kind: Any, Opaque: s}
	}
	if strings.HasSuffix(s, "?") && !strings.HasSuffix(s, "??") {
		e := ParseCsharpType(strings.TrimSuffix(s, "?"))
		return Type{Kind: Optional, Elem: &e}
	}
	if strings.HasSuffix(s, "[]") {
		elem := strings.TrimSpace(strings.TrimSuffix(s, "[]"))
		if elem == "byte" || elem == "Byte" {
			return Type{Kind: Bytes}
		}
		e := ParseCsharpType(elem)
		if e.Kind == Void {
			return Type{Kind: Any, Opaque: s}
		}
		return Type{Kind: List, Elem: &e}
	}
	name, args := SplitGeneric(s)
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(name)
	switch name {
	case "void", "Void":
		return Type{Kind: Void}
	case "string", "String":
		return Type{Kind: String}
	case "byte", "Byte", "sbyte", "SByte", "short", "Int16", "ushort", "UInt16", "int", "Int32":
		return Type{Kind: Int32}
	case "uint", "UInt32", "long", "Int64":
		return Type{Kind: Int64}
	case "double", "Double":
		return Type{Kind: Float64}
	case "float", "Single":
		return Type{Kind: Float32}
	case "bool", "Boolean":
		return Type{Kind: Bool}
	case "ulong", "UInt64", "nint", "nuint", "IntPtr", "UIntPtr", "decimal", "Decimal":
		// 宽于 JSON 安全整数或无法精确往返的数值，桥不承载。
		return Type{Kind: Any, Opaque: s}
	case "char", "Char":
		return Type{Kind: Any, Opaque: s}
	case "object", "Object", "dynamic":
		return Type{Kind: Any, Opaque: s}
	case "List", "IList", "IReadOnlyList", "ICollection", "IReadOnlyCollection", "IEnumerable", "HashSet", "ISet":
		if len(args) == 0 {
			return Type{Kind: List, Elem: &Type{Kind: Any}}
		}
		e := ParseCsharpType(args[0])
		return Type{Kind: List, Elem: &e}
	case "Dictionary", "IDictionary", "IReadOnlyDictionary", "SortedDictionary":
		if len(args) < 2 {
			return Type{Kind: Map, Key: &Type{Kind: String}, Elem: &Type{Kind: Any}}
		}
		k := ParseCsharpType(args[0])
		v := ParseCsharpType(args[1])
		if k.Kind != String {
			return Type{Kind: Any, Opaque: s}
		}
		return Type{Kind: Map, Key: &k, Elem: &v}
	case "Nullable":
		if len(args) == 1 {
			e := ParseCsharpType(args[0])
			return Type{Kind: Optional, Elem: &e}
		}
		return Type{Kind: Optional, Elem: &Type{Kind: Any}}
	case "Func", "Action", "Predicate", "Comparison", "Converter", "EventHandler", "Delegate":
		return Type{Kind: Any, Opaque: s}
	case "Task", "ValueTask", "IAsyncEnumerable", "IEnumerator", "Span", "ReadOnlySpan", "Memory":
		return Type{Kind: Any, Opaque: s}
	}
	return Type{Kind: Any, Opaque: s}
}

func javaCallback(host string, params []Type, result Type) Type {
	sig := CallbackSig{Params: params}
	if result.Kind != Void {
		sig.Results = []Type{result}
	}
	return Type{Kind: Callback, Callback: &sig, Host: host}
}

// compactTSArrayBrackets 把 token 拼接产生的 `number [ ]` 归一化为 `number[]`。
func compactTSArrayBrackets(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '[' {
			j := i + 1
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\r') {
				j++
			}
			if j < len(s) && s[j] == ']' {
				b.WriteString("[]")
				i = j + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// ParseTSType 把 TypeScript 类型映射到方言。别名由调用方先展开。
func ParseTSType(expr string) Type {
	s := compactTSArrayBrackets(strings.TrimSpace(expr))
	s = strings.TrimSpace(strings.TrimPrefix(s, "readonly "))
	if s == "" {
		return Type{Kind: Any}
	}
	// 字面量类型与模板字面量类型
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'' || s[0] == '`') && s[len(s)-1] == s[0] {
		return Type{Kind: String}
	}
	if strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
		k := Type{Kind: String}
		v := Type{Kind: Any}
		return Type{Kind: Map, Key: &k, Elem: &v}
	}
	// 函数类型必须先于联合拆分：`(x: number) => string | null` 的
	// 返回联合属于回调，而不是回调与 null 的联合。
	if idx := tsArrowIndex(s); idx >= 0 {
		return parseTSCallbackType(s, idx)
	}
	switch s {
	case "true", "false":
		return Type{Kind: Bool}
	case "null", "undefined":
		return Type{Kind: Optional, Elem: &Type{Kind: Any}}
	case "void":
		return Type{Kind: Void}
	}
	if isTSNumber(s) {
		return Type{Kind: Float64}
	}
	// 联合
	if parts := SplitTop(s, '|'); len(parts) > 1 {
		var rest []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "null" && p != "undefined" {
				rest = append(rest, p)
			}
		}
		switch len(rest) {
		case 0:
			return Type{Kind: Optional, Elem: &Type{Kind: Any}}
		case 1:
			t := ParseTSType(rest[0])
			if len(rest) != len(parts) {
				return Type{Kind: Optional, Elem: &t}
			}
			return t
		}
		for _, p := range rest {
			if ok, _ := ParseTSType(p).Bridgeable(); !ok {
				return Type{Kind: Any, Opaque: s}
			}
		}
		return Type{Kind: Any}
	}
	if strings.Contains(s, "&") {
		return Type{Kind: Any, Opaque: s}
	}
	// 数组后缀
	if strings.HasSuffix(s, "[]") {
		e := ParseTSType(strings.TrimSpace(strings.TrimSuffix(s, "[]")))
		return Type{Kind: List, Elem: &e}
	}
	name, args := SplitGeneric(s)
	switch name {
	case "string":
		return Type{Kind: String}
	case "number":
		return Type{Kind: Float64}
	case "boolean":
		return Type{Kind: Bool}
	case "bigint":
		return Type{Kind: Int64}
	case "any", "unknown", "object":
		return Type{Kind: Any}
	case "symbol", "never":
		return Type{Kind: Any, Opaque: s}
	case "Array", "ReadonlyArray":
		if len(args) == 1 {
			e := ParseTSType(args[0])
			return Type{Kind: List, Elem: &e}
		}
		return Type{Kind: List, Elem: &Type{Kind: Any}}
	case "Record":
		if len(args) == 2 && strings.TrimSpace(args[0]) == "string" {
			v := ParseTSType(args[1])
			k := Type{Kind: String}
			return Type{Kind: Map, Key: &k, Elem: &v}
		}
		return Type{Kind: Any, Opaque: s}
	case "Map":
		if len(args) == 2 && strings.TrimSpace(args[0]) == "string" {
			v := ParseTSType(args[1])
			k := Type{Kind: String}
			return Type{Kind: Map, Key: &k, Elem: &v}
		}
		return Type{Kind: Any, Opaque: s}
	case "Capitalize", "Uncapitalize", "Uppercase", "Lowercase":
		return Type{Kind: String}
	case "Set", "WeakSet", "WeakMap", "Promise", "Date", "RegExp", "Function", "Error", "Partial", "Required", "Pick", "Omit", "Readonly":
		return Type{Kind: Any, Opaque: s}
	}
	if strings.Contains(s, "=>") || strings.HasPrefix(s, "(") {
		return Type{Kind: Any, Opaque: s}
	}
	return Type{Kind: Any, Opaque: s}
}

// tsArrowIndex 返回顶层 `=>` 的下标；括号、方括号和花括号内的箭头属于
// 参数类型，不算这个函数类型的箭头。
func tsArrowIndex(s string) int {
	depth := 0
	for i := 0; i+1 < len(s); i++ {
		switch s[i] {
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			if depth > 0 {
				depth--
			}
		}
		if depth == 0 && s[i] == '=' && s[i+1] == '>' {
			return i
		}
	}
	return -1
}

// parseTSCallbackType 解析 `(a: number, b: string) => boolean`。
func parseTSCallbackType(s string, arrow int) Type {
	head := strings.TrimSpace(s[:arrow])
	if strings.HasPrefix(head, "(") && strings.HasSuffix(head, ")") {
		head = strings.TrimSpace(head[1 : len(head)-1])
	}
	sig := CallbackSig{}
	if head != "" {
		for _, part := range SplitTop(head, ',') {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if strings.HasPrefix(part, "...") {
				return Type{Kind: Any, Opaque: s}
			}
			typ := part
			if colon := tsTopLevelColon(part); colon >= 0 {
				typ = strings.TrimSpace(part[colon+1:])
			}
			p := ParseTSType(typ)
			if ok, _ := p.Bridgeable(); !ok {
				return Type{Kind: Any, Opaque: s}
			}
			sig.Params = append(sig.Params, p)
		}
	}
	result := strings.TrimSpace(s[arrow+2:])
	if result != "" && result != "void" && result != "never" {
		r := ParseTSType(result)
		if ok, _ := r.Bridgeable(); !ok {
			return Type{Kind: Any, Opaque: s}
		}
		sig.Results = []Type{r}
	}
	return Type{Kind: Callback, Callback: &sig}
}

func tsTopLevelColon(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func isTSNumber(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' || s[0] == '+' {
		i++
	}
	digits := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			digits++
			continue
		}
		if c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' || c == 'x' || c == 'X' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' {
			continue
		}
		return false
	}
	return digits > 0
}

// ParseRubyType 把 YARD/RBS 类型映射到方言。
func ParseRubyType(expr string) Type {
	s := strings.TrimSpace(strings.Trim(expr, " ,"))
	if s == "" {
		return Type{Kind: Any}
	}
	// YARD 联合：String, nil
	if parts := SplitTop(s, ','); len(parts) > 1 {
		var rest []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "nil" && p != "NilClass" {
				rest = append(rest, p)
			}
		}
		switch len(rest) {
		case 0:
			return Type{Kind: Optional, Elem: &Type{Kind: Any}}
		case 1:
			t := ParseRubyType(rest[0])
			if len(rest) != len(parts) {
				return Type{Kind: Optional, Elem: &t}
			}
			return t
		}
		return Type{Kind: Any, Opaque: s}
	}
	// YARD Hash{K => V}
	if strings.HasPrefix(s, "Hash{") && strings.HasSuffix(s, "}") {
		inner := s[len("Hash{") : len(s)-1]
		if kv := SplitTop(inner, '='); len(kv) >= 1 {
			parts := strings.SplitN(inner, "=>", 2)
			if len(parts) == 2 {
				k := ParseRubyType(strings.TrimSpace(parts[0]))
				v := ParseRubyType(strings.TrimSpace(parts[1]))
				if k.Kind == String {
					return Type{Kind: Map, Key: &k, Elem: &v}
				}
			}
		}
		return Type{Kind: Any, Opaque: s}
	}
	name, args := SplitGeneric(s)
	switch name {
	case "String":
		return Type{Kind: String}
	case "Integer":
		return Type{Kind: Int64}
	case "Float", "Numeric":
		return Type{Kind: Float64}
	case "TrueClass", "FalseClass", "Boolean":
		return Type{Kind: Bool}
	case "nil", "NilClass":
		return Type{Kind: Optional, Elem: &Type{Kind: Any}}
	case "Object":
		return Type{Kind: Any}
	case "void":
		return Type{Kind: Void}
	case "Array":
		if len(args) == 1 {
			e := ParseRubyType(args[0])
			return Type{Kind: List, Elem: &e}
		}
		return Type{Kind: List, Elem: &Type{Kind: Any}}
	case "Hash":
		if len(args) == 2 {
			k := ParseRubyType(args[0])
			v := ParseRubyType(args[1])
			if k.Kind == String {
				return Type{Kind: Map, Key: &k, Elem: &v}
			}
			return Type{Kind: Any, Opaque: s}
		}
		return Type{Kind: Map, Key: &Type{Kind: String}, Elem: &Type{Kind: Any}}
	case "Symbol", "Set", "Range", "Time", "Date", "Regexp", "Proc", "IO", "File":
		return Type{Kind: Any, Opaque: s}
	}
	return Type{Kind: Any, Opaque: s}
}

// ParseSwiftType 把 Swift 类型映射到方言。整数与 rust-anything 的 Swift 插件
// 一样按 64 位承载；无符号 64 位、Set、Character、Foundation 类型和自定义类型
// 留在 Swift。
func ParseSwiftType(expr string) Type {
	s := strings.TrimSpace(expr)
	if s == "" {
		return Type{Kind: Any}
	}
	s = strings.TrimPrefix(s, "Swift.")
	if strings.Contains(s, "->") {
		return Type{Kind: Any, Opaque: s}
	}
	if strings.HasPrefix(s, "inout ") || strings.HasPrefix(s, "some ") || strings.HasPrefix(s, "any ") {
		return Type{Kind: Any, Opaque: s}
	}
	if strings.HasSuffix(s, "?") || strings.HasSuffix(s, "!") {
		e := ParseSwiftType(s[:len(s)-1])
		return Type{Kind: Optional, Elem: &e}
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if i := swiftTopLevelColon(inner); i >= 0 {
			k := ParseSwiftType(inner[:i])
			v := ParseSwiftType(inner[i+1:])
			if k.Kind != String {
				return Type{Kind: Any, Opaque: s}
			}
			return Type{Kind: Map, Key: &k, Elem: &v}
		}
		e := ParseSwiftType(inner)
		return Type{Kind: List, Elem: &e}
	}
	if strings.HasPrefix(s, "(") {
		if s == "()" {
			return Type{Kind: Void}
		}
		return Type{Kind: Any, Opaque: s}
	}
	name, args := SplitGeneric(s)
	switch name {
	case "Void", "Never":
		return Type{Kind: Void}
	case "String":
		return Type{Kind: String}
	case "Int", "Int64", "Int32", "Int16", "Int8", "UInt32", "UInt16", "UInt8":
		return Type{Kind: Int64}
	case "UInt", "UInt64":
		return Type{Kind: Any, Opaque: s}
	case "Double", "Float64":
		return Type{Kind: Float64}
	case "Float", "Float32":
		return Type{Kind: Float32}
	case "Bool":
		return Type{Kind: Bool}
	case "Optional":
		if len(args) == 1 {
			e := ParseSwiftType(args[0])
			return Type{Kind: Optional, Elem: &e}
		}
		return Type{Kind: Optional, Elem: &Type{Kind: Any}}
	case "Array", "ContiguousArray":
		if len(args) == 0 {
			return Type{Kind: List, Elem: &Type{Kind: Any}}
		}
		e := ParseSwiftType(args[0])
		return Type{Kind: List, Elem: &e}
	case "Dictionary":
		if len(args) < 2 {
			return Type{Kind: Map, Key: &Type{Kind: String}, Elem: &Type{Kind: Any}}
		}
		k := ParseSwiftType(args[0])
		v := ParseSwiftType(args[1])
		if k.Kind != String {
			return Type{Kind: Any, Opaque: s}
		}
		return Type{Kind: Map, Key: &k, Elem: &v}
	}
	return Type{Kind: Any, Opaque: s}
}

func swiftTopLevelColon(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '<', '(':
			depth++
		case ']', '>', ')':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
