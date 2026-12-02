package tsparse

import "strings"

// PyClassMember 是 Python 类体里的一个构造、方法或字段声明。
type PyClassMember struct {
	Name       string
	Line       int
	Kind       string // "constructor", "method" or "field"
	Params     []Param
	Return     string
	HasReturn  bool
	Decorators []string
	Async      bool
	Generator  bool
	Static     bool // @staticmethod / @classmethod
	Hidden     bool
	// Value 是枚举成员的源码字面量；不是枚举时为空。
	Value string
}

// PyClass 是一个顶层 class 声明。
type PyClass struct {
	Name       string
	Line       int
	Bases      []string
	Decorators []string
	Members    []PyClassMember
	Enum       bool
}

// PythonClasses extracts top-level class declarations, their __init__,
// public methods and annotated fields, and enum members. Nested classes and
// private members are deliberately left out; the caller turns those into
// kept reasons.
func (f *File) PythonClasses() []PyClass {
	var out []PyClass
	for _, node := range f.TopLevel() {
		def := node
		var decorators []string
		if f.Type(node) == "decorated_definition" {
			for i := 0; i < node.NamedChildCount(); i++ {
				c := node.NamedChild(i)
				switch f.Type(c) {
				case "decorator":
					decorators = append(decorators, f.Text(c))
				case "class_definition":
					def = c
				}
			}
		}
		if f.Type(def) != "class_definition" {
			continue
		}
		out = append(out, f.pythonClass(def, decorators))
	}
	return out
}

func (f *File) pythonClass(node *gotreesitterNode, decorators []string) PyClass {
	class := PyClass{
		Name:       f.Text(f.Field(node, "name")),
		Line:       f.Line(node),
		Decorators: decorators,
	}
	if supers := f.Field(node, "superclasses"); supers != nil {
		for i := 0; i < supers.NamedChildCount(); i++ {
			c := supers.NamedChild(i)
			if f.Type(c) == "identifier" || f.Type(c) == "attribute" {
				base := f.Text(c)
				class.Bases = append(class.Bases, base)
				switch strings.TrimPrefix(base, "enum.") {
				case "Enum", "IntEnum", "StrEnum", "Flag", "IntFlag":
					class.Enum = true
				}
			}
		}
	}
	body := f.Field(node, "body")
	if body == nil {
		return class
	}
	for i := 0; i < body.NamedChildCount(); i++ {
		stmt := body.NamedChild(i)
		switch f.Type(stmt) {
		case "function_definition":
			member := f.pythonClassFunc(stmt, nil)
			class.Members = append(class.Members, member)
			if member.Kind == "constructor" {
				class.Members = append(class.Members, f.pythonSelfFields(stmt)...)
			}
		case "decorated_definition":
			var decorators []string
			def := stmt
			for j := 0; j < stmt.NamedChildCount(); j++ {
				c := stmt.NamedChild(j)
				switch f.Type(c) {
				case "decorator":
					decorators = append(decorators, f.Text(c))
				case "function_definition":
					def = c
				}
			}
			if f.Type(def) == "function_definition" {
				member := f.pythonClassFunc(def, decorators)
				class.Members = append(class.Members, member)
				if member.Kind == "constructor" {
					class.Members = append(class.Members, f.pythonSelfFields(def)...)
				}
			}
		case "expression_statement", "assignment":
			if member, ok := f.pythonClassField(stmt); ok {
				class.Members = append(class.Members, member)
			}
		}
	}
	return class
}

func (f *File) pythonClassFunc(def *gotreesitterNode, decorators []string) PyClassMember {
	member := PyClassMember{
		Name:       f.Text(f.Field(def, "name")),
		Line:       f.Line(def),
		Kind:       "method",
		Decorators: decorators,
	}
	member.Async = f.HasChild(def, "async")
	for _, d := range decorators {
		switch {
		case strings.Contains(d, "staticmethod"), strings.Contains(d, "classmethod"):
			member.Static = true
		case strings.Contains(d, "property"):
			member.Hidden = true
		}
	}
	if member.Name == "__init__" {
		member.Kind = "constructor"
	}
	if i := strings.Index(member.Name, "__"); i > 0 && strings.HasPrefix(member.Name, "_") {
		member.Hidden = true
	}
	if params := f.Field(def, "parameters"); params != nil {
		member.Params = f.pythonParams(params)
	}
	if ret := f.Field(def, "return_type"); ret != nil {
		member.Return = strings.TrimSpace(f.Text(ret))
		member.HasReturn = member.Return != ""
	}
	if body := f.Field(def, "body"); body != nil {
		member.Generator = len(f.Descendants(body, "yield")) > 0
	}
	return member
}

// pythonClassField reads `name: type = value` and `self.name: type = value`.
// Only annotated assignments become fields; plain `x = 1` in an enum is a
// member instead.
func (f *File) pythonClassField(stmt *gotreesitterNode) (PyClassMember, bool) {
	assign := stmt
	if f.Type(stmt) == "expression_statement" {
		assign = f.NamedChild(stmt, "assignment")
	}
	if assign == nil || f.Type(assign) != "assignment" {
		return PyClassMember{}, false
	}
	left := f.Field(assign, "left")
	typ := f.Field(assign, "type")
	right := f.Field(assign, "right")
	switch f.Type(left) {
	case "identifier":
		name := f.Text(left)
		if name == "" || strings.HasPrefix(name, "_") {
			return PyClassMember{}, false
		}
		member := PyClassMember{
			Name:  name,
			Line:  f.Line(left),
			Kind:  "field",
			Value: strings.TrimSpace(f.Text(right)),
		}
		if typ != nil {
			member.Return = strings.TrimSpace(f.Text(typ))
			member.HasReturn = member.Return != ""
		}
		return member, true
	case "attribute":
		obj := f.Text(f.Field(left, "object"))
		if obj != "self" && obj != "cls" {
			return PyClassMember{}, false
		}
		name := f.Text(f.Field(left, "attribute"))
		if name == "" || strings.HasPrefix(name, "_") || typ == nil {
			return PyClassMember{}, false
		}
		return PyClassMember{
			Name:      name,
			Line:      f.Line(left),
			Kind:      "field",
			Return:    strings.TrimSpace(f.Text(typ)),
			HasReturn: true,
		}, true
	}
	return PyClassMember{}, false
}

// pythonSelfFields reads annotated `self.name: T = ...` assignments from a
// constructor body. They are the class's public field surface: the wrapper
// exposes them as properties, so the access syntax stays `obj.name`.
func (f *File) pythonSelfFields(def *gotreesitterNode) []PyClassMember {
	body := f.Field(def, "body")
	if body == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []PyClassMember
	for _, assign := range f.Descendants(body, "assignment") {
		left := f.Field(assign, "left")
		if f.Type(left) != "attribute" {
			continue
		}
		if obj := f.Text(f.Field(left, "object")); obj != "self" && obj != "cls" {
			continue
		}
		name := f.Text(f.Field(left, "attribute"))
		typ := f.Field(assign, "type")
		if name == "" || typ == nil || strings.HasPrefix(name, "_") || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, PyClassMember{
			Name:      name,
			Line:      f.Line(left),
			Kind:      "field",
			Return:    strings.TrimSpace(f.Text(typ)),
			HasReturn: true,
		})
	}
	return out
}
