package tsparse

import "strings"

// CSharpUnit is the top-level view of a C# file: its using directives,
// namespace and the types declared directly in that namespace.
type CSharpUnit struct {
	Namespace string
	Usings    []string
	Types     []CSharpType
}

// CSharpType is a class, struct or record declared at namespace level. Nested
// types are ignored, as rust-anything ignores them.
type CSharpType struct {
	Kind      string // "class", "struct" or "record"
	Namespace string
	Name      string
	Public    bool
	Static    bool
	Abstract  bool
	Generic   bool
	Line      int
	// HasBase, CtorArgs and PublicField keep a type from crossing as a plain
	// JSON object, as rust-anything's shape check does.
	HasBase     bool
	CtorArgs    bool
	PublicField bool
	// Positional holds a record's primary-constructor parameters.
	Positional []CSharpParam
	// Properties holds public instance auto-properties (get plus set/init).
	Properties []CSharpProperty
	Methods    []CSharpMethod
	// MutableStatic holds the type's static fields that are neither const nor
	// readonly. A method that reads one keeps state the port cannot carry.
	MutableStatic []string
}

// CSharpProperty is a public instance property of a type.
type CSharpProperty struct {
	Name string
	Type string
	Auto bool
	Get  bool
	Set  bool
}

// CSharpMethod is a method declared directly in a type's body.
type CSharpMethod struct {
	Name      string
	Public    bool
	Static    bool
	Async     bool
	Generic   bool
	HasReturn bool
	Return    string
	Line      int
	Params    []CSharpParam
	Body      string
	Calls     []string
	Locals    []string
}

// CSharpParam is one parameter. ByRef covers ref, out and in parameters.
type CSharpParam struct {
	Name       string
	Type       string
	HasType    bool
	HasDefault bool
	Default    string
	ByRef      bool
	Variadic   bool
}

// CSharp extracts the file's namespace, using directives and namespace-level
// public classes, structs and records with their methods and static fields.
func (f *File) CSharp() CSharpUnit {
	var out CSharpUnit
	var walk func(n *gotreesitterNode, namespace string)
	walk = func(n *gotreesitterNode, namespace string) {
		if n == nil {
			return
		}
		for i := 0; i < n.NamedChildCount(); i++ {
			child := n.NamedChild(i)
			switch f.Type(child) {
			case "using_directive":
				out.Usings = append(out.Usings, strings.TrimSpace(f.Text(child)))
			case "file_scoped_namespace_declaration":
				ns := f.Text(f.Field(child, "name"))
				if out.Namespace == "" {
					out.Namespace = ns
				}
				// 文件级命名空间作用于后面的同级声明，不只作用于自己。
				namespace = ns
				walk(child, ns)
			case "namespace_declaration":
				ns := f.Text(f.Field(child, "name"))
				if namespace != "" {
					ns = namespace + "." + ns
				}
				if out.Namespace == "" {
					out.Namespace = ns
				}
				walk(f.csharpDeclarationList(child), ns)
			case "class_declaration", "struct_declaration", "record_declaration":
				out.Types = append(out.Types, f.csharpType(child, namespace))
			}
		}
	}
	walk(f.Root(), "")
	return out
}

// csharpDeclarationList returns the body/declaration_list of a type or
// namespace declaration.
func (f *File) csharpDeclarationList(n *gotreesitterNode) *gotreesitterNode {
	if body := f.Field(n, "body"); body != nil {
		return body
	}
	for _, typ := range []string{"declaration_list", "class_body"} {
		if body := f.NamedChild(n, typ); body != nil {
			return body
		}
	}
	return nil
}

func (f *File) csharpType(n *gotreesitterNode, namespace string) CSharpType {
	mods := f.csharpModifiers(n)
	t := CSharpType{
		Kind:      strings.TrimSuffix(f.Type(n), "_declaration"),
		Namespace: namespace,
		Name:      f.Text(f.Field(n, "name")),
		Public:    mods["public"],
		Static:    mods["static"],
		Abstract:  mods["abstract"],
		Generic:   f.Field(n, "type_parameters") != nil || f.NamedChild(n, "type_parameter_list") != nil,
		Line:      f.Line(n),
	}
	t.HasBase = f.NamedChild(n, "base_list") != nil
	params := f.Field(n, "parameters")
	if params == nil {
		params = f.NamedChild(n, "parameter_list")
	}
	if params != nil {
		t.Positional = f.csharpParams(params)
	}
	body := f.csharpDeclarationList(n)
	if body == nil {
		return t
	}
	for i := 0; i < body.NamedChildCount(); i++ {
		member := body.NamedChild(i)
		switch f.Type(member) {
		case "method_declaration":
			t.Methods = append(t.Methods, f.csharpMethod(member))
		case "constructor_declaration":
			if params := f.Field(member, "parameters"); params != nil && params.NamedChildCount() > 0 {
				t.CtorArgs = true
			}
		case "field_declaration":
			names, mutable := f.csharpField(member)
			if mutable {
				t.MutableStatic = append(t.MutableStatic, names...)
			}
			mods := f.csharpModifiers(member)
			if mods["public"] && !mods["static"] && !mods["const"] && len(names) > 0 {
				t.PublicField = true
			}
		case "property_declaration":
			if prop, ok := f.csharpProperty(member); ok {
				t.Properties = append(t.Properties, prop)
			}
		}
	}
	return t
}

// csharpField reports the field names declared by a field_declaration and
// whether they are mutable static state (static and neither const nor
// readonly).
func (f *File) csharpField(n *gotreesitterNode) ([]string, bool) {
	mods := f.csharpModifiers(n)
	var names []string
	for i := 0; i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		if f.Type(c) != "variable_declaration" {
			continue
		}
		for j := 0; j < c.NamedChildCount(); j++ {
			d := c.NamedChild(j)
			if f.Type(d) != "variable_declarator" {
				continue
			}
			if name := f.Text(f.Field(d, "name")); name != "" {
				names = append(names, name)
			}
		}
	}
	mutable := mods["static"] && !mods["const"] && !mods["readonly"]
	return names, mutable
}

func (f *File) csharpProperty(n *gotreesitterNode) (CSharpProperty, bool) {
	mods := f.csharpModifiers(n)
	if !mods["public"] || mods["static"] {
		return CSharpProperty{}, false
	}
	prop := CSharpProperty{
		Name: f.Text(f.Field(n, "name")),
		Type: strings.TrimSpace(f.Text(f.Field(n, "type"))),
		Auto: true,
	}
	accessors := f.Field(n, "accessors")
	if accessors == nil || prop.Name == "" || prop.Type == "" {
		return CSharpProperty{}, false
	}
	for i := 0; i < accessors.NamedChildCount(); i++ {
		a := accessors.NamedChild(i)
		if f.Type(a) != "accessor_declaration" {
			continue
		}
		name := strings.TrimSpace(f.Text(f.Field(a, "name")))
		switch name {
		case "get":
			prop.Get = true
		case "set", "init":
			prop.Set = true
		}
		if f.Field(a, "body") != nil {
			prop.Auto = false
		}
	}
	return prop, true
}

func (f *File) csharpMethod(n *gotreesitterNode) CSharpMethod {
	mods := f.csharpModifiers(n)
	m := CSharpMethod{
		Name:    f.Text(f.Field(n, "name")),
		Public:  mods["public"],
		Static:  mods["static"],
		Async:   mods["async"],
		Generic: f.Field(n, "type_parameters") != nil,
		Line:    f.Line(n),
	}
	if ret := f.Field(n, "returns"); ret != nil {
		m.Return = strings.TrimSpace(f.Text(ret))
		m.HasReturn = m.Return != ""
	}
	if params := f.Field(n, "parameters"); params != nil {
		m.Params = f.csharpParams(params)
	}
	if body := f.Field(n, "body"); body != nil {
		m.Body = f.Text(body)
		m.Calls = f.csharpCalls(body)
		m.Locals = f.csharpLocals(body)
	}
	return m
}

func (f *File) csharpParams(list *gotreesitterNode) []CSharpParam {
	var out []CSharpParam
	for i := 0; i < list.NamedChildCount(); i++ {
		n := list.NamedChild(i)
		if f.Type(n) != "parameter" {
			continue
		}
		p := CSharpParam{
			Name:    f.Text(f.Field(n, "name")),
			HasType: f.Field(n, "type") != nil,
		}
		if typ := f.Field(n, "type"); typ != nil {
			p.Type = strings.TrimSpace(f.Text(typ))
		}
		all := strings.TrimSpace(f.Text(n))
		if strings.HasPrefix(all, "params ") {
			p.Variadic = true
		}
		name := f.Field(n, "name")
		nameEnd := -1
		if name != nil {
			nameEnd = int(name.EndByte())
		}
		for j := 0; j < n.NamedChildCount(); j++ {
			c := n.NamedChild(j)
			switch f.Type(c) {
			case "modifier":
				switch strings.TrimSpace(f.Text(c)) {
				case "ref", "out", "in":
					p.ByRef = true
				case "this":
					// Extension-method receiver: an ordinary first parameter.
				}
			default:
				if nameEnd >= 0 && int(c.StartByte()) >= nameEnd {
					p.HasDefault = true
					p.Default = strings.TrimSpace(f.Text(c))
				}
			}
		}
		if p.Name != "" {
			out = append(out, p)
		}
	}
	return out
}

// csharpLocals collects names declared in a method body; they shadow static
// fields, so reading one is not a state read.
func (f *File) csharpLocals(body *gotreesitterNode) []string {
	var out []string
	seen := map[string]bool{}
	add := func(n *gotreesitterNode) {
		if n == nil {
			return
		}
		name := strings.TrimSpace(f.Text(n))
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, node := range f.Descendants(body, "variable_declarator") {
		add(f.Field(node, "name"))
	}
	for _, node := range f.Descendants(body, "catch_declaration") {
		add(f.Field(node, "identifier"))
	}
	for _, node := range f.Descendants(body, "foreach_statement") {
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

// csharpCalls collects invocation callees as `owner.name` or `name`.
func (f *File) csharpCalls(body *gotreesitterNode) []string {
	var out []string
	seen := map[string]bool{}
	for _, node := range f.Descendants(body, "invocation_expression") {
		name := cleanCsharpCall(f.Text(f.Field(node, "function")))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// cleanCsharpCall drops generic arguments and whitespace from a callee text.
func cleanCsharpCall(s string) string {
	s = strings.Join(strings.Fields(s), "")
	if i := strings.IndexByte(s, '<'); i >= 0 && strings.HasSuffix(s, ">") {
		s = s[:i]
	}
	return s
}

func (f *File) csharpModifiers(n *gotreesitterNode) map[string]bool {
	out := map[string]bool{}
	for i := 0; i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		if f.Type(c) == "modifier" {
			out[strings.TrimSpace(f.Text(c))] = true
		}
	}
	return out
}
