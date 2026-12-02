package lang

import (
	"strings"

	"golang-anything/internal/model"
	"golang-anything/internal/tsparse"
)

// tsClasses maps exported TypeScript classes and string enums onto the
// shared class model. A class with inheritance, accessors, static methods,
// untyped public fields or variadic parameters is kept in TypeScript: the
// wrapper cannot preserve those semantics through an opaque handle.
func tsClasses(file *tsparse.File, resolver *tsParser) []model.Class {
	known := map[string]bool{}
	for _, e := range file.TSEnums() {
		known[e.Name] = true
	}
	for _, c := range file.TSClasses() {
		known[c.Name] = true
	}
	resolve := func(expr string) model.Type {
		return tsKnownType(expr, resolver, known)
	}
	var out []model.Class
	for _, e := range file.TSEnums() {
		c := model.Class{Name: e.Name, GoName: model.GoName(e.Name), Kind: "enum", Line: e.Line}
		for _, member := range e.Members {
			if !member.Explicit || !member.String {
				c.Kept = "枚举成员 " + member.Name + " 不是字符串字面量"
				break
			}
			c.EnumMembers = append(c.EnumMembers, model.EnumMember{Name: member.Name, Value: member.Value})
		}
		out = append(out, c)
	}
	for _, class := range file.TSClasses() {
		if class.Name == "" {
			continue
		}
		c := model.Class{Name: class.Name, GoName: model.GoName(class.Name), Line: class.Line}
		if class.Extends {
			c.Kept = "extends another class"
		}
		for _, member := range class.Members {
			switch member.Kind {
			case "constructor":
				c.Constructor = tsKnownParams(member.Params, resolver, known)
			case "field":
				if member.Hidden {
					continue
				}
				if !member.HasType {
					c.Kept = "public 字段 " + member.Name + " 没有类型"
					continue
				}
				c.Fields = append(c.Fields, model.Field{
					Name:    member.Name,
					GoName:  model.GoName(member.Name),
					Type:    resolve(member.Type),
					Mutable: true,
					Line:    member.Line,
				})
			case "method":
				if member.Hidden {
					continue
				}
				switch {
				case member.Static:
					c.Kept = "static 方法 " + member.Name
					continue
				case member.Accessor:
					c.Kept = "accessor " + member.Name
					continue
				case member.Async:
					c.Kept = "async 方法 " + member.Name
					continue
				case member.Generator:
					c.Kept = "生成器方法 " + member.Name
					continue
				case member.Generic:
					c.Kept = "泛型方法 " + member.Name
					continue
				}
				for _, p := range member.Params {
					if p.Variadic || p.Destructured {
						c.Kept = "方法 " + member.Name + " 的参数无法桥接"
						break
					}
				}
				fn := model.Func{
					Name:     member.Name,
					GoName:   model.GoName(member.Name),
					Fallible: true,
					Receiver: class.Name,
					Line:     member.Line,
				}
				fn.Params = tsKnownParams(member.Params, resolver, known)
				if member.HasReturn {
					ret := strings.TrimSpace(member.Return)
					if strings.HasPrefix(ret, "Promise") {
						c.Kept = "async 方法 " + member.Name
						continue
					}
					if r := resolve(ret); r.Kind != model.Void {
						fn.Results = []model.Type{r}
					}
				} else {
					fn.Results = []model.Type{{Kind: model.Any}}
				}
				c.Methods = append(c.Methods, fn)
			}
		}
		out = append(out, c)
	}
	return out
}

func tsKnownType(expr string, resolver *tsParser, known map[string]bool) model.Type {
	name := strings.TrimSpace(expr)
	if known[name] {
		return model.Type{Kind: model.Any, Opaque: name}
	}
	return resolver.resolveType(expr)
}

// tsKnownParams is tsClassParams with the class/enum names resolved before
// the alias table expands a string-union type such as
// `(typeof Currency)[keyof typeof Currency]`.
func tsKnownParams(params []tsparse.Param, resolver *tsParser, known map[string]bool) []model.Param {
	var out []model.Param
	for _, p := range params {
		if p.This || p.Destructured || p.Variadic || p.Name == "" {
			continue
		}
		var t model.Type
		switch {
		case p.HasType:
			t = tsKnownType(p.Type, resolver, known)
		case p.HasDefault:
			t = inferTS(p.Default)
		default:
			t = model.Type{Kind: model.Any}
		}
		if p.Optional {
			inner := t
			t = model.Type{Kind: model.Optional, Elem: &inner}
		}
		param := model.Param{Name: p.Name, Type: t, HasDefault: p.HasDefault}
		if p.HasDefault {
			param.Default = tsDefaultLiteral(p.Default)
		}
		out = append(out, param)
	}
	return out
}
