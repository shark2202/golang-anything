package tsparse

import "strings"

// JavaUnit is the public top-level type of a Java file plus its methods.
type JavaUnit struct {
	Package string
	Class   string
	Public  bool
	Funcs   []Func
}

// Java extracts the first public top-level class/interface/enum/record and
// the methods declared directly in its body. Constructors, fields, nested
// types and initializers are ignored, matching the old token scanner.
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
					if f.Type(m) != "method_declaration" {
						continue
					}
					out.Funcs = append(out.Funcs, f.javaMethod(m))
				}
			}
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
	return fn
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
