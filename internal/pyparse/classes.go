package pyparse

import (
	"strconv"
	"strings"

	"golang-anything/internal/model"
	"golang-anything/internal/tsparse"
)

// pythonClasses maps the tree-sitter class view onto the shared class model.
// Only classes whose members can actually cross the handle protocol are
// emitted with a bridgeable shape; everything else carries a Kept reason, so
// the generated wrapper never pretends to support it.
func pythonClasses(classes []tsparse.PyClass, module string) []model.Class {
	var out []model.Class
	for _, class := range classes {
		if class.Name == "" {
			continue
		}
		c := model.Class{
			Name:   class.Name,
			GoName: model.GoName(class.Name),
			Line:   class.Line,
		}
		if class.Enum {
			c.Kind = "enum"
			ok := true
			for _, member := range class.Members {
				if member.Kind != "field" {
					c.Kept = "枚举成员不能是方法"
					ok = false
					break
				}
				value, valid := pythonEnumValue(member.Value)
				if !valid {
					c.Kept = "枚举成员 " + member.Name + " 的值不是字符串字面量"
					ok = false
					break
				}
				c.EnumMembers = append(c.EnumMembers, model.EnumMember{Name: member.Name, Value: value})
			}
			if !ok {
				c.EnumMembers = nil
			}
			out = append(out, c)
			continue
		}
		constructors := 0
		if len(class.Bases) > 0 {
			c.Kept = "继承 " + strings.Join(class.Bases, ", ")
		}
		seenMethods := map[string]bool{}
		for _, member := range class.Members {
			switch member.Kind {
			case "constructor":
				constructors++
				if constructors > 1 {
					c.Kept = "多个构造器"
					continue
				}
				c.Constructor = pythonParams(member, c.Name)
			case "method":
				if member.Static {
					c.Kept = "静态方法 " + member.Name
					continue
				}
				if member.Hidden {
					if strings.HasPrefix(member.Name, "_") {
						continue
					}
					c.Kept = "属性 " + member.Name
					continue
				}
				if seenMethods[member.Name] {
					c.Kept = "重载方法 " + member.Name
					continue
				}
				seenMethods[member.Name] = true
				fn, kept := pythonMethod(member, c.Name)
				if kept != "" {
					c.Kept = "方法 " + member.Name + "：" + kept
					continue
				}
				c.Methods = append(c.Methods, fn)
			case "field":
				if !member.HasReturn {
					c.Kept = "字段 " + member.Name + " 没有类型注解"
					continue
				}
				c.Fields = append(c.Fields, model.Field{
					Name:    member.Name,
					GoName:  model.GoName(member.Name),
					Type:    model.ParsePyType(member.Return),
					Mutable: true,
					Line:    member.Line,
				})
			}
		}
		out = append(out, c)
	}
	return out
}

func pythonMethod(member tsparse.PyClassMember, class string) (model.Func, string) {
	fn := model.Func{
		Name:     member.Name,
		GoName:   model.GoName(member.Name),
		Fallible: true,
		Receiver: class,
		Line:     member.Line,
	}
	switch {
	case member.Async:
		return fn, "异步方法"
	case member.Generator:
		return fn, "生成器"
	}
	for _, p := range member.Params {
		if p.KeywordOnly {
			return fn, "仅关键字参数"
		}
		if p.This || p.Name == "" || p.Name == "self" || p.Name == "cls" {
			continue
		}
		if p.Variadic {
			return fn, "可变参数"
		}
		t := model.Type{Kind: model.Any}
		if p.HasType {
			t = model.ParsePyType(p.Type)
		} else if p.HasDefault {
			t = inferDefault(p.Default)
		}
		param := model.Param{Name: p.Name, Type: t, HasDefault: p.HasDefault}
		if p.HasDefault {
			param.Default = defaultLiteral(p.Default)
		}
		fn.Params = append(fn.Params, param)
	}
	if member.HasReturn {
		switch member.Return {
		case "None", "":
		default:
			fn.Results = []model.Type{model.ParsePyType(member.Return)}
		}
	}
	return fn, ""
}

func pythonParams(member tsparse.PyClassMember, class string) []model.Param {
	var out []model.Param
	for _, p := range member.Params {
		if p.This || p.Name == "" || p.Name == "self" || p.Name == "cls" || p.KeywordOnly {
			continue
		}
		t := model.Type{Kind: model.Any}
		if p.HasType {
			t = model.ParsePyType(p.Type)
		} else if p.HasDefault {
			t = inferDefault(p.Default)
		}
		param := model.Param{Name: p.Name, Type: t, HasDefault: p.HasDefault}
		if p.HasDefault {
			param.Default = defaultLiteral(p.Default)
		}
		out = append(out, param)
	}
	return out
}

// pythonEnumValue accepts a string literal or a plain identifier. Anything
// else (auto(), calls, arithmetic) stays in Python rather than guessing.
func pythonEnumValue(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	if s, err := strconv.Unquote(text); err == nil {
		return s, true
	}
	if s, ok := tsparse.Unquote(text); ok {
		return s, true
	}
	if isPyIdentifier(text) {
		return text, true
	}
	return "", false
}

func isPyIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		ok := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if i > 0 {
			ok = ok || (r >= '0' && r <= '9')
		}
		if !ok {
			return false
		}
	}
	return true
}
