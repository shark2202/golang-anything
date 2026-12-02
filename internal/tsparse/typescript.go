package tsparse

import "strings"

// LocalType is a top-level interface or non-generic type alias.
type LocalType struct {
	Name  string
	Text  string
	Alias bool
}

// TSLocalTypes returns top-level interface and type-alias declarations in
// source order. Text is the declared body/right side; Alias is false for
// interfaces and generic aliases, which cannot be substituted by name.
func (f *File) TSLocalTypes() []LocalType {
	var out []LocalType
	add := func(node *gotreesitterNode) {
		switch f.Type(node) {
		case "type_alias_declaration":
			name := f.Text(f.Field(node, "name"))
			text := strings.TrimSpace(f.Text(f.Field(node, "value")))
			if name != "" && text != "" {
				out = append(out, LocalType{Name: name, Text: text, Alias: f.Field(node, "type_parameters") == nil})
			}
		case "interface_declaration":
			name := f.Text(f.Field(node, "name"))
			if body := f.Field(node, "body"); name != "" && body != nil {
				out = append(out, LocalType{Name: name, Text: f.Text(body), Alias: false})
			}
		}
	}
	for _, node := range f.TopLevel() {
		if f.Type(node) == "export_statement" {
			node = f.Field(node, "declaration")
		}
		add(node)
	}
	return out
}

// ExportRef is one name made public by an export list or inline `export`.
// Local is the declared function it refers to.
type ExportRef struct {
	Name  string
	Local string
}

// Import is one module specifier seen in a file. Order follows source order;
// duplicates are removed by specifier and flags.
type Import struct {
	Specifier string
	TypeOnly  bool
	Dynamic   bool
}

// TSFile is the top level of a TypeScript/JavaScript module.
type TSFile struct {
	// Funcs lists every top-level function declaration in source order.
	Funcs []Func
	// Exports lists public names in export order (inline exports and export
	// clauses); Local is the declaration the name resolves to.
	Exports []ExportRef
	// Aliases maps top-level `type`/`interface` names to their right side.
	Aliases map[string]string
}

// TS extracts top-level functions and export bindings. Class bodies are not
// walked here; the class path keeps its own extractor.
func (f *File) TS() TSFile {
	out := TSFile{Aliases: map[string]string{}}
	for _, node := range f.TopLevel() {
		f.tsTop(&out, node)
	}
	return out
}

func (f *File) tsTop(out *TSFile, node *gotreesitterNode) {
	switch f.Type(node) {
	case "export_statement":
		if clause := f.Child(node, "export_clause"); clause != nil {
			for i := 0; i < clause.NamedChildCount(); i++ {
				spec := clause.NamedChild(i)
				if f.Type(spec) != "export_specifier" {
					continue
				}
				local := f.Text(f.Field(spec, "name"))
				exported := f.Text(f.Field(spec, "alias"))
				if exported == "" {
					exported = local
				}
				if local != "" {
					out.Exports = append(out.Exports, ExportRef{Name: exported, Local: local})
				}
			}
			return
		}
		decl := f.Field(node, "declaration")
		exported := !f.HasChild(node, "default")
		if decl == nil {
			// In declaration files `export function f(...);` is a bare
			// function_signature rather than a declaration field.
			if sig := f.NamedChild(node, "function_signature"); sig != nil {
				if fn, ok := f.tsSignature(sig); ok {
					out.Funcs = append(out.Funcs, fn)
					if exported {
						out.Exports = append(out.Exports, ExportRef{Name: fn.Name, Local: fn.Name})
					}
				}
			}
			return
		}
		f.tsDecl(out, decl, exported)
	case "function_declaration", "generator_function_declaration", "lexical_declaration":
		f.tsDecl(out, node, false)
	case "ambient_declaration", "function_signature":
		f.tsAmbient(out, node)
	case "type_alias_declaration":
		f.tsAlias(out, node)
	case "interface_declaration":
		if name := f.Text(f.Field(node, "name")); name != "" {
			out.Aliases[name] = "Record<string, any>"
		}
	case "expression_statement":
		f.tsCJS(out, node)
	}
}

func (f *File) tsDecl(out *TSFile, node *gotreesitterNode, exported bool) {
	switch f.Type(node) {
	case "function_declaration", "generator_function_declaration":
		fn := f.tsFunction(node, f.Text(f.Field(node, "name")), f.Line(node), "")
		if fn.Name == "" {
			return
		}
		out.Funcs = append(out.Funcs, fn)
		if exported {
			out.Exports = append(out.Exports, ExportRef{Name: fn.Name, Local: fn.Name})
		}
	case "function_signature":
		if fn, ok := f.tsSignature(node); ok {
			out.Funcs = append(out.Funcs, fn)
			if exported {
				out.Exports = append(out.Exports, ExportRef{Name: fn.Name, Local: fn.Name})
			}
		}
	case "lexical_declaration":
		for i := 0; i < node.NamedChildCount(); i++ {
			decl := node.NamedChild(i)
			if f.Type(decl) != "variable_declarator" {
				continue
			}
			value := f.Field(decl, "value")
			switch f.Type(value) {
			case "arrow_function":
				name := f.Text(f.Field(decl, "name"))
				fn := f.tsFunction(value, name, f.Line(node), "")
				if fn.Name == "" {
					continue
				}
				out.Funcs = append(out.Funcs, fn)
				if exported {
					out.Exports = append(out.Exports, ExportRef{Name: fn.Name, Local: fn.Name})
				}
			case "function_expression", "generator_function":
				// The old scanner parsed these as declarations: an anonymous
				// function expression had no name to record, and a named one
				// was recorded under its own name (not the variable's).
				name := f.Text(f.Field(value, "name"))
				if name == "" {
					continue
				}
				fn := f.tsFunction(value, name, f.Line(node), "")
				out.Funcs = append(out.Funcs, fn)
				if exported {
					out.Exports = append(out.Exports, ExportRef{Name: fn.Name, Local: fn.Name})
				}
			}
		}
	case "type_alias_declaration":
		f.tsAlias(out, node)
	case "interface_declaration":
		if name := f.Text(f.Field(node, "name")); name != "" {
			out.Aliases[name] = "Record<string, any>"
		}
	}
}

// tsAmbient extracts a `declare function` signature. The old scanner recorded
// a top-level ambient function (without `export`) as a declaration.
func (f *File) tsAmbient(out *TSFile, node *gotreesitterNode) {
	if node == nil {
		return
	}
	if f.Type(node) == "ambient_declaration" {
		node = f.NamedChild(node, "function_signature")
	}
	if fn, ok := f.tsSignature(node); ok {
		out.Funcs = append(out.Funcs, fn)
	}
}

// tsSignature reads a body-less function_signature node.
func (f *File) tsSignature(sig *gotreesitterNode) (Func, bool) {
	if sig == nil {
		return Func{}, false
	}
	fn := Func{Line: f.Line(sig), Static: true, Native: true}
	for i := 0; i < sig.NamedChildCount(); i++ {
		c := sig.NamedChild(i)
		switch f.Type(c) {
		case "identifier":
			if fn.Name == "" {
				fn.Name = f.Text(c)
			}
		case "type_parameters":
			fn.Generic = true
		case "formal_parameters":
			fn.Params = f.tsParams(c)
		case "type_annotation":
			fn.Return = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(f.Text(c)), ":"))
			fn.HasReturn = fn.Return != ""
		}
	}
	return fn, fn.Name != ""
}

func (f *File) tsAlias(out *TSFile, node *gotreesitterNode) {
	name := f.Text(f.Field(node, "name"))
	value := strings.TrimSpace(f.Text(f.Field(node, "value")))
	if name == "" || value == "" {
		return
	}
	if strings.HasPrefix(value, "{") {
		value = "Record<string, any>"
	}
	out.Aliases[name] = value
}

func (f *File) tsCJS(out *TSFile, stmt *gotreesitterNode) {
	assign := f.NamedChild(stmt, "assignment_expression")
	if assign == nil {
		return
	}
	left := f.Field(assign, "left")
	right := f.Field(assign, "right")
	target := strings.TrimSpace(f.Text(left))
	switch {
	case target == "module.exports":
		switch f.Type(right) {
		case "object":
			for i := 0; i < right.NamedChildCount(); i++ {
				prop := right.NamedChild(i)
				switch f.Type(prop) {
				case "shorthand_property_identifier":
					name := f.Text(prop)
					if name != "" {
						out.Exports = append(out.Exports, ExportRef{Name: name, Local: name})
					}
				case "pair":
					local := f.Text(f.Field(prop, "value"))
					if local != "" {
						out.Exports = append(out.Exports, ExportRef{Name: local, Local: local})
					}
				}
			}
		case "function_expression", "generator_function":
			name := f.Text(f.Field(right, "name"))
			if name == "" {
				return
			}
			fn := f.tsFunction(right, name, f.Line(stmt), "")
			out.Funcs = append(out.Funcs, fn)
			out.Exports = append(out.Exports, ExportRef{Name: name, Local: name})
		}
	case strings.HasPrefix(target, "exports.") || strings.HasPrefix(target, "module.exports."):
		if i := strings.LastIndexByte(target, '.'); i >= 0 {
			name := target[i+1:]
			if name != "" {
				out.Exports = append(out.Exports, ExportRef{Name: name, Local: name})
			}
		}
	}
}

func (f *File) tsFunction(node *gotreesitterNode, name string, line int, receiver string) Func {
	fn := Func{
		Name:     name,
		Line:     line,
		Receiver: receiver,
		Static:   true,
	}
	switch f.Type(node) {
	case "generator_function_declaration", "generator_function":
		fn.Generator = true
	}
	if f.HasChild(node, "*") {
		fn.Generator = true
	}
	fn.Async = f.HasChild(node, "async")
	fn.Generic = f.Field(node, "type_parameters") != nil
	if params := f.Field(node, "parameters"); params != nil {
		fn.Params = f.tsParams(params)
	}
	if ret := f.Field(node, "return_type"); ret != nil {
		fn.Return = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(f.Text(ret)), ":"))
		fn.HasReturn = fn.Return != ""
	}
	if body := f.Field(node, "body"); body != nil {
		fn.Body = f.Text(body)
		fn.Calls = f.tsCalls(body)
	}
	return fn
}

// tsCalls 收集函数体里的调用名（`call_expression` 的 function 字段文本）。
func (f *File) tsCalls(body *gotreesitterNode) []string {
	var out []string
	seen := map[string]bool{}
	for _, node := range f.Descendants(body, "call_expression") {
		name := cleanCallName(f.Text(f.Field(node, "function")))
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func (f *File) tsParams(params *gotreesitterNode) []Param {
	var out []Param
	for i := 0; i < params.NamedChildCount(); i++ {
		p := params.NamedChild(i)
		switch f.Type(p) {
		case "identifier":
			out = append(out, Param{Name: f.Text(p)})
		case "rest_pattern":
			out = append(out, Param{Name: f.tsPatternName(p), Variadic: true})
		case "object_pattern", "array_pattern":
			out = append(out, Param{Destructured: true})
		case "required_parameter", "optional_parameter":
			out = append(out, f.tsParam(p))
		}
	}
	return out
}

func (f *File) tsParam(p *gotreesitterNode) Param {
	param := Param{Optional: f.Type(p) == "optional_parameter"}
	pattern := f.Field(p, "pattern")
	switch f.Type(pattern) {
	case "identifier":
		param.Name = f.Text(pattern)
	case "rest_pattern":
		param.Name = f.tsPatternName(pattern)
		param.Variadic = true
	case "object_pattern", "array_pattern":
		param.Destructured = true
	default:
		param.Name = f.Text(pattern)
		param.Destructured = pattern != nil
	}
	if param.Name == "this" {
		param.This = true
	}
	if typ := f.Field(p, "type"); typ != nil {
		param.Type = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(f.Text(typ)), ":"))
		param.HasType = param.Type != ""
	}
	if value := f.Field(p, "value"); value != nil {
		param.Default = strings.TrimSpace(f.Text(value))
		param.HasDefault = true
	}
	return param
}

func (f *File) tsPatternName(p *gotreesitterNode) string {
	if id := f.NamedChild(p, "identifier"); id != nil {
		return f.Text(id)
	}
	return strings.TrimPrefix(strings.TrimSpace(f.Text(p)), "...")
}

// TSImports collects static imports, re-exports (`export ... from`) and
// dynamic `import()`/`require()` calls in source order.
func (f *File) TSImports() []Import {
	var out []Import
	seen := map[Import]bool{}
	add := func(spec string, typeOnly, dynamic bool) {
		if spec == "" {
			return
		}
		imp := Import{Specifier: spec, TypeOnly: typeOnly, Dynamic: dynamic}
		if !seen[imp] {
			seen[imp] = true
			out = append(out, imp)
		}
	}
	f.Walk(f.Root(), func(n *gotreesitterNode) bool {
		switch f.Type(n) {
		case "import_statement":
			add(f.moduleSpecifier(n), f.HasChild(n, "type"), false)
		case "export_statement":
			if f.HasChild(n, "from") {
				add(f.moduleSpecifier(n), f.HasChild(n, "type"), false)
			}
		case "call_expression":
			fn := n.NamedChild(0)
			if fn == nil || !(f.Type(fn) == "import" || f.Text(fn) == "require") {
				return true
			}
			args := f.NamedChild(n, "arguments")
			if args == nil || args.NamedChildCount() == 0 {
				return true
			}
			if spec, ok := f.literalText(args.NamedChild(0)); ok {
				add(spec, false, true)
			}
		}
		return true
	})
	return out
}

// ClassMember is one member of a top-level class.
type ClassMember struct {
	Name      string
	Line      int
	Kind      string // "constructor", "method" or "field"
	Params    []Param
	Return    string
	HasReturn bool
	Static    bool
	Hidden    bool
	Accessor  bool
	Async     bool
	Generator bool
	Generic   bool
	Type      string
	HasType   bool
	Default   string
}

// Class is one top-level class declaration. Only classes made public with
// `export` (including `export default`) are reported.
type Class struct {
	Name    string
	Line    int
	Default bool
	Extends bool
	Members []ClassMember
}

// TSClasses extracts exported top-level class declarations. Computed names,
// index signatures and private identifiers are left out; the caller reports
// blockers for the members that cannot cross the bridge.
func (f *File) TSClasses() []Class {
	var out []Class
	for _, node := range f.TopLevel() {
		switch f.Type(node) {
		case "export_statement":
			decl := f.Field(node, "declaration")
			if f.Type(decl) != "class_declaration" {
				continue
			}
			out = append(out, f.tsClass(decl, f.HasChild(node, "default")))
		case "class_declaration":
			// A plain class is not exported, matching the old token scanner.
		}
	}
	return out
}

func (f *File) tsClass(node *gotreesitterNode, isDefault bool) Class {
	class := Class{
		Name:    f.Text(f.Field(node, "name")),
		Line:    f.Line(node),
		Default: isDefault,
		Extends: f.NamedChild(node, "class_heritage") != nil || f.Child(node, "extends_clause") != nil,
	}
	body := f.Field(node, "body")
	if body == nil {
		return class
	}
	for i := 0; i < body.NamedChildCount(); i++ {
		node := body.NamedChild(i)
		switch f.Type(node) {
		case "method_definition":
			class.Members = append(class.Members, f.tsClassMethod(node))
		case "public_field_definition":
			member := ClassMember{
				Name: f.Text(f.Field(node, "name")),
				Line: f.Line(f.Field(node, "name")),
				Kind: "field",
				Hidden: javaHasModifier(f.Text(f.Child(node, "accessibility_modifier")), "private") ||
					javaHasModifier(f.Text(f.Child(node, "accessibility_modifier")), "protected"),
			}
			if typ := f.Field(node, "type"); typ != nil {
				member.Type = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(f.Text(typ)), ":"))
				member.HasType = member.Type != ""
			}
			if value := f.Field(node, "value"); value != nil {
				member.Default = strings.TrimSpace(f.Text(value))
			}
			class.Members = append(class.Members, member)
		}
	}
	return class
}

func (f *File) tsClassMethod(node *gotreesitterNode) ClassMember {
	m := ClassMember{
		Name:      f.Text(f.Field(node, "name")),
		Line:      f.Line(f.Field(node, "name")),
		Kind:      "method",
		Static:    f.HasChild(node, "static"),
		Accessor:  f.HasChild(node, "get") || f.HasChild(node, "set"),
		Async:     f.HasChild(node, "async"),
		Generator: f.HasChild(node, "*"),
		Generic:   f.Field(node, "type_parameters") != nil,
	}
	if acc := f.Child(node, "accessibility_modifier"); acc != nil {
		text := f.Text(acc)
		m.Hidden = text == "private" || text == "protected"
	}
	if m.Name == "constructor" {
		m.Kind = "constructor"
	}
	if params := f.Field(node, "parameters"); params != nil {
		m.Params = f.tsParams(params)
	}
	if ret := f.Field(node, "return_type"); ret != nil {
		m.Return = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(f.Text(ret)), ":"))
		m.HasReturn = m.Return != ""
	}
	return m
}

// moduleSpecifier returns the module string of an import/export statement.
func (f *File) moduleSpecifier(n *gotreesitterNode) string {
	for i := 0; i < n.ChildCount(); i++ {
		if spec, ok := f.literalText(n.Child(i)); ok {
			return spec
		}
	}
	return ""
}

func (f *File) literalText(n *gotreesitterNode) (string, bool) {
	switch f.Type(n) {
	case "string":
		if content := f.NamedChild(n, "string_fragment"); content != nil {
			return f.Text(content), true
		}
		return Unquote(f.Text(n))
	case "template_string":
		// Match the old token scanner: a template specifier is recorded with
		// its backticks removed even when it has substitutions.
		return strings.Trim(strings.TrimSpace(f.Text(n)), "`"), true
	}
	return "", false
}
