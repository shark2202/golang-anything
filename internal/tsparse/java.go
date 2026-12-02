package tsparse

import "strings"

// JavaUnit is the public top-level type of a Java file plus its methods.
type JavaUnit struct {
	Package      string
	Class        string
	Public       bool
	Funcs        []Func
	Constructors []Func
	Fields       []JavaField
	Enums        []JavaEnum
}

// JavaField is a field declaration directly in the public type's body.
type JavaField struct {
	Name    string
	Type    string
	HasType bool
	Public  bool
	Static  bool
	Final   bool
	Line    int
}

// JavaEnumMember is one enum constant. Value is the first string argument
// when the constant is declared as `NAME("wire")`, otherwise its name.
type JavaEnumMember struct {
	Name  string
	Value string
}

// JavaEnum is a top-level enum declaration (public or package-private).
type JavaEnum struct {
	Name    string
	Members []JavaEnumMember
	Line    int
}

// Java extracts the first public top-level class/interface/enum/record, its
// methods, constructors and fields, plus every top-level enum. Nested types
// and initializers are still ignored.
func (f *File) Java() JavaUnit {
	var out JavaUnit
	for _, node := range f.TopLevel() {
		switch f.Type(node) {
		case "package_declaration":
			if pkg := f.NamedChild(node, "scoped_identifier"); pkg != nil {
				out.Package = f.Text(pkg)
			} else if pkg := f.NamedChild(node, "identifier"); pkg != nil {
				out.Package = f.Text(pkg)
			}
		case "enum_declaration":
			if e, ok := f.javaEnum(node); ok {
				out.Enums = append(out.Enums, e)
			}
		}
	}
	for _, node := range f.TopLevel() {
		switch f.Type(node) {
		case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration":
			if out.Class != "" {
				continue
			}
			if !javaHasModifier(f.Text(f.Child(node, "modifiers")), "public") {
				continue
			}
			out.Class = f.Text(f.Field(node, "name"))
			out.Public = out.Class != ""
			if body := javaTypeBody(f, node); body != nil {
				for i := 0; i < body.NamedChildCount(); i++ {
					m := body.NamedChild(i)
					switch f.Type(m) {
					case "method_declaration":
						out.Funcs = append(out.Funcs, f.javaMethod(m))
					case "constructor_declaration":
						out.Constructors = append(out.Constructors, f.javaConstructor(m))
					case "field_declaration":
						out.Fields = append(out.Fields, f.javaFields(m)...)
					}
				}
			}
		}
	}
	return out
}

func (f *File) javaEnum(node *gotreesitterNode) (JavaEnum, bool) {
	e := JavaEnum{
		Name: f.Text(f.Field(node, "name")),
		Line: f.Line(node),
	}
	if e.Name == "" {
		return JavaEnum{}, false
	}
	body := javaTypeBody(f, node)
	if body == nil {
		return e, true
	}
	for i := 0; i < body.NamedChildCount(); i++ {
		m := body.NamedChild(i)
		if f.Type(m) != "enum_constant" {
			continue
		}
		name := f.Text(f.Field(m, "name"))
		if name == "" {
			name = f.Text(f.NamedChild(m, "identifier"))
		}
		if name == "" {
			continue
		}
		member := JavaEnumMember{Name: name, Value: name}
		if args := f.Field(m, "arguments"); args != nil {
			for j := 0; j < args.NamedChildCount(); j++ {
				if v, ok := Unquote(f.Text(args.NamedChild(j))); ok {
					member.Value = v
					break
				}
			}
		}
		e.Members = append(e.Members, member)
	}
	return e, true
}

func (f *File) javaConstructor(n *gotreesitterNode) Func {
	fn := Func{
		Name:   "<init>",
		Line:   f.Line(n),
		Public: javaHasModifier(f.Text(f.Child(n, "modifiers")), "public"),
		Native: f.Field(n, "body") == nil,
	}
	if params := f.Field(n, "parameters"); params != nil {
		fn.Params = f.javaParams(params)
	}
	return fn
}

func (f *File) javaFields(n *gotreesitterNode) []JavaField {
	mods := f.Text(f.Child(n, "modifiers"))
	typ := f.Field(n, "type")
	var out []JavaField
	for i := 0; i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		if f.Type(c) != "variable_declarator" {
			continue
		}
		field := JavaField{
			Name:    f.Text(f.Field(c, "name")),
			Public:  javaHasModifier(mods, "public"),
			Static:  javaHasModifier(mods, "static"),
			Final:   javaHasModifier(mods, "final"),
			Line:    f.Line(c),
			HasType: typ != nil,
		}
		if typ != nil {
			field.Type = strings.TrimSpace(f.Text(typ))
		}
		if field.Name != "" {
			out = append(out, field)
		}
	}
	return out
}

// javaTypeBody returns the body node of a class/interface/enum/record.
func javaTypeBody(f *File, node *gotreesitterNode) *gotreesitterNode {
	if body := f.Field(node, "body"); body != nil {
		return body
	}
	for _, typ := range []string{"class_body", "interface_body", "enum_body", "record_body"} {
		if body := f.NamedChild(node, typ); body != nil {
			return body
		}
	}
	return nil
}

func (f *File) javaMethod(n *gotreesitterNode) Func {
	mods := f.Text(f.Child(n, "modifiers"))
	fn := Func{
		Name:     f.Text(f.Field(n, "name")),
		Line:     f.Line(f.Field(n, "name")),
		Static:   javaHasModifier(mods, "static"),
		Public:   javaHasModifier(mods, "public"),
		Throws:   f.Child(n, "throws") != nil,
		Native:   f.Field(n, "body") == nil,
		Receiver: "",
	}
	if typ := f.Field(n, "type"); typ != nil {
		fn.Return = strings.TrimSpace(f.Text(typ))
		fn.HasReturn = fn.Return != ""
	}
	if params := f.Field(n, "parameters"); params != nil {
		fn.Params = f.javaParams(params)
	}
	if body := f.Field(n, "body"); body != nil {
		fn.Body = f.Text(body)
		fn.Calls = f.javaCalls(body)
		fn.Locals = f.javaLocals(body)
	}
	return fn
}

// javaLocals 收集方法体里声明的局部名字（声明、catch、增强 for、lambda 参数）；
// 读静态字段时这些名字会遮蔽字段，不算状态读取。
func (f *File) javaLocals(body *gotreesitterNode) []string {
	var out []string
	seen := map[string]bool{}
	add := func(n *gotreesitterNode) {
		if n == nil {
			return
		}
		name := f.Text(n)
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, kind := range []string{"variable_declarator", "catch_formal_parameter"} {
		for _, node := range f.Descendants(body, kind) {
			add(f.Field(node, "name"))
		}
	}
	for _, node := range f.Descendants(body, "enhanced_for_statement") {
		add(f.Field(node, "name"))
	}
	for _, node := range f.Descendants(body, "lambda_expression") {
		if params := f.Field(node, "parameters"); params != nil {
			for _, id := range f.Descendants(params, "identifier") {
				add(id)
			}
		}
	}
	return out
}

// javaCalls 收集方法体里的方法调用：`owner.name`（有接收者）或 `name`。
func (f *File) javaCalls(body *gotreesitterNode) []string {
	var out []string
	seen := map[string]bool{}
	for _, node := range f.Descendants(body, "method_invocation") {
		name := cleanCallName(f.Text(f.Field(node, "name")))
		if name == "" {
			continue
		}
		if owner := f.Field(node, "object"); owner != nil {
			if o := cleanCallName(f.Text(owner)); o != "" {
				name = o + "." + name
			}
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func (f *File) javaParams(params *gotreesitterNode) []Param {
	var out []Param
	for i := 0; i < params.NamedChildCount(); i++ {
		c := params.NamedChild(i)
		switch f.Type(c) {
		case "formal_parameter":
			out = append(out, Param{
				Name:    f.Text(f.Field(c, "name")),
				Type:    f.Text(f.Field(c, "type")),
				HasType: true,
			})
		case "spread_parameter":
			p := Param{Variadic: true}
			if decl := f.NamedChild(c, "variable_declarator"); decl != nil {
				p.Name = f.Text(f.NamedChild(decl, "identifier"))
			}
			for j := 0; j < c.NamedChildCount(); j++ {
				child := c.NamedChild(j)
				switch f.Type(child) {
				case "modifiers", "variable_declarator":
				default:
					if p.Type == "" {
						p.Type = f.Text(child)
						p.HasType = true
					}
				}
			}
			out = append(out, p)
		}
	}
	return out
}

// javaHasModifier reports a whole-word modifier in a modifiers node's text.
func javaHasModifier(text, want string) bool {
	for _, word := range strings.Fields(text) {
		if word == want {
			return true
		}
	}
	return false
}
