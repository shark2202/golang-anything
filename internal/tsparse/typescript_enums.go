package tsparse

import "strings"

// TSEnumMember is one member of a TypeScript enum.
type TSEnumMember struct {
	Name  string
	Line  int
	Value string
	// String is true when the initializer is a string literal.
	String bool
	// Explicit is false for `A` (implicit numeric) in a numeric enum.
	Explicit bool
}

// TSEnum is an exported top-level enum declaration.
type TSEnum struct {
	Name    string
	Line    int
	Members []TSEnumMember
}

// TSEnums extracts exported top-level enum declarations. Numeric and
// computed members are reported; the caller keeps those enums in TypeScript
// because the wire only carries string-valued enums.
func (f *File) TSEnums() []TSEnum {
	var out []TSEnum
	for _, node := range f.TopLevel() {
		switch f.Type(node) {
		case "export_statement":
			decl := f.Field(node, "declaration")
			switch f.Type(decl) {
			case "enum_declaration":
				out = append(out, f.tsEnum(decl))
			case "lexical_declaration":
				if e, ok := f.tsConstEnum(decl); ok {
					out = append(out, e)
				}
			}
		case "enum_declaration":
			// Not exported; leave it out, matching TSClasses.
		}
	}
	return out
}

// tsConstEnum recognises the strip-only-safe string enum shape:
//
//	export const Currency = { USD: 'USD', EUR: 'EUR' } as const;
//
// TypeScript enums are not executable under --experimental-strip-types, so
// this is the shape a Node host can run directly. Only all-string members are
// accepted; anything else stays in TypeScript.
func (f *File) tsConstEnum(decl *gotreesitterNode) (TSEnum, bool) {
	var declarator *gotreesitterNode
	f.Walk(decl, func(n *gotreesitterNode) bool {
		if declarator == nil && f.Type(n) == "variable_declarator" {
			declarator = n
			return false
		}
		return true
	})
	if declarator == nil {
		return TSEnum{}, false
	}
	name := f.Text(f.Field(declarator, "name"))
	if name == "" {
		return TSEnum{}, false
	}
	value := f.Field(declarator, "value")
	for _, wrapper := range []string{"as_expression", "satisfies_expression", "parenthesized_expression"} {
		if f.Type(value) == wrapper {
			if inner := f.Field(value, "expression"); inner != nil {
				value = inner
			} else if inner := f.NamedChild(value, "object"); inner != nil {
				value = inner
			}
		}
	}
	if f.Type(value) != "object" {
		return TSEnum{}, false
	}
	e := TSEnum{Name: name, Line: f.Line(declarator)}
	for i := 0; i < value.NamedChildCount(); i++ {
		pair := value.NamedChild(i)
		if f.Type(pair) != "pair" {
			return TSEnum{}, false
		}
		key := f.Text(f.Field(pair, "key"))
		val := f.Field(pair, "value")
		if key == "" || val == nil || (f.Type(val) != "string" && f.Type(val) != "template_string") {
			return TSEnum{}, false
		}
		text, ok := f.literalText(val)
		if !ok {
			return TSEnum{}, false
		}
		e.Members = append(e.Members, TSEnumMember{Name: key, Line: f.Line(pair), Value: text, String: true, Explicit: true})
	}
	if len(e.Members) == 0 {
		return TSEnum{}, false
	}
	return e, true
}

func (f *File) tsEnum(node *gotreesitterNode) TSEnum {
	e := TSEnum{Name: f.Text(f.Field(node, "name")), Line: f.Line(node)}
	body := f.Field(node, "body")
	if body == nil {
		return e
	}
	for i := 0; i < body.NamedChildCount(); i++ {
		member := body.NamedChild(i)
		m := TSEnumMember{Line: f.Line(member)}
		switch f.Type(member) {
		case "enum_assignment":
			m.Name = f.Text(f.Field(member, "name"))
			value := f.Field(member, "value")
			m.Value = strings.TrimSpace(f.Text(value))
			m.Explicit = true
			if f.Type(value) == "string" || f.Type(value) == "template_string" {
				if text, ok := f.literalText(value); ok {
					m.Value = text
					m.String = true
				}
			}
		case "property_identifier":
			m.Name = f.Text(member)
		}
		if m.Name != "" {
			e.Members = append(e.Members, m)
		}
	}
	return e
}
