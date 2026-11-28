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
	}
	return Type{Kind: Any, Opaque: s}
}
