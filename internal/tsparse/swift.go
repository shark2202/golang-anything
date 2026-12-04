package tsparse

import "strings"

// SwiftUnit is the top-level view of a Swift file: imports and functions.
type SwiftUnit struct {
	Imports []string
	Funcs   []SwiftFunc
}

// SwiftFunc is a top-level function declaration.
type SwiftFunc struct {
	Name        string
	Params      []SwiftParam
	Return      string
	Throws      bool
	Async       bool
	Generic     bool
	HasDefaults bool
	Public      bool
	Line        int
	Body        string
	Calls       []string
}

// SwiftParam is one parameter with its internal name and type as written.
type SwiftParam struct {
	Name     string
	External string
	Type     string
	Default  string
	Variadic bool
}

// Swift extracts imports and top-level functions. Methods, extensions and
// nested declarations are ignored.
func (f *File) Swift() SwiftUnit {
	var out SwiftUnit
	for _, node := range f.TopLevel() {
		switch f.Type(node) {
		case "import_declaration":
			if id := f.NamedChild(node, "identifier"); id != nil {
				out.Imports = append(out.Imports, f.Text(id))
			}
		case "function_declaration":
			if fn, ok := f.swiftFunction(node); ok {
				out.Funcs = append(out.Funcs, fn)
			}
		}
	}
	return out
}

func (f *File) swiftFunction(n *gotreesitterNode) (SwiftFunc, bool) {
	fn := SwiftFunc{Name: f.Text(f.Field(n, "name")), Line: f.Line(n)}
	if fn.Name == "" {
		return fn, false
	}
	mods := ""
	for i := 0; i < n.NamedChildCount(); i++ {
		if c := n.NamedChild(i); f.Type(c) == "modifiers" {
			mods = f.Text(c)
		}
	}
	if strings.Contains(mods, "private") || strings.Contains(mods, "fileprivate") {
		return fn, false
	}
	fn.Public = strings.Contains(mods, "public") || strings.Contains(mods, "open")
	text := f.Text(n)
	if i := strings.IndexByte(text, '{'); i >= 0 {
		text = text[:i]
	}
	fn.HasDefaults = strings.Contains(text, "=")
	for i := 0; i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		switch f.Type(c) {
		case "parameter":
			fn.Params = append(fn.Params, f.swiftParam(c))
		case "throws":
			fn.Throws = true
		case "async":
			fn.Async = true
		case "type_parameters":
			fn.Generic = true
		case "function_body":
			fn.Body = f.Text(c)
			fn.Calls = f.swiftCalls(c)
		}
	}
	// The return type is the last type node before the body.
	for i := 0; i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		kind := f.Type(c)
		if strings.HasSuffix(kind, "_type") && kind != "parameter" {
			fn.Return = strings.TrimSpace(f.Text(c))
		}
	}
	return fn, true
}

func (f *File) swiftParam(n *gotreesitterNode) SwiftParam {
	all := strings.TrimSpace(f.Text(n))
	p := SwiftParam{}
	before, after := all, ""
	if i := swiftTop(all, ':'); i >= 0 {
		before, after = all[:i], all[i+1:]
	}
	words := strings.Fields(before)
	if len(words) > 0 {
		if len(words) >= 2 && words[0] == "_" {
			p.External = "_"
			p.Name = words[1]
		} else if len(words) >= 2 {
			p.External = words[0]
			p.Name = words[1]
		} else {
			p.Name = words[0]
		}
	}
	if i := swiftTop(after, '='); i >= 0 {
		p.Default = strings.TrimSpace(after[i+1:])
		after = after[:i]
	}
	p.Type = strings.TrimSpace(strings.TrimSuffix(after, "..."))
	p.Variadic = strings.HasSuffix(strings.TrimSpace(after), "...")
	return p
}

// swiftTop is the first index of sep outside () [] <>.
func swiftTop(s string, sep byte) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '<':
			depth++
		case ')', ']', '>':
			if depth > 0 {
				depth--
			}
		case sep:
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (f *File) swiftCalls(body *gotreesitterNode) []string {
	var out []string
	seen := map[string]bool{}
	for _, node := range f.Descendants(body, "call_expression") {
		if node.NamedChildCount() == 0 {
			continue
		}
		name := strings.TrimSpace(f.Text(node.NamedChild(0)))
		name = strings.TrimSpace(strings.TrimSuffix(name, "()"))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}
