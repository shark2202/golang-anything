package javaparse

import (
	"golang-anything/internal/model"
	"golang-anything/internal/tsparse"
)

// javaClasses maps the Java top-level type view onto the shared class model.
// Java public fields cannot be intercepted by a wrapper, so a class with a
// public instance field is kept in Java instead of exposing a snapshot that
// would silently diverge. Enums map by constant name.
func javaClasses(parsed tsparse.JavaUnit) []model.Class {
	var out []model.Class
	enumByName := map[string]tsparse.JavaEnum{}
	for _, e := range parsed.Enums {
		enumByName[e.Name] = e
	}
	if parsed.Class != "" {
		if e, ok := enumByName[parsed.Class]; ok {
			out = append(out, javaEnumClass(e))
		} else {
			out = append(out, javaClass(parsed))
		}
	}
	for _, e := range parsed.Enums {
		if e.Name == parsed.Class {
			continue
		}
		out = append(out, javaEnumClass(e))
	}
	return out
}

func javaEnumClass(e tsparse.JavaEnum) model.Class {
	c := model.Class{
		Name:   e.Name,
		GoName: model.GoName(e.Name),
		Kind:   "enum",
		Line:   e.Line,
	}
	for _, member := range e.Members {
		c.EnumMembers = append(c.EnumMembers, model.EnumMember{Name: member.Name, Value: member.Value})
	}
	if len(c.EnumMembers) == 0 {
		c.Kept = "枚举没有常量"
	}
	return c
}

func javaClass(parsed tsparse.JavaUnit) model.Class {
	c := model.Class{Name: parsed.Class, GoName: model.GoName(parsed.Class)}
	ctors := 0
	for _, ctor := range parsed.Constructors {
		if !ctor.Public {
			continue
		}
		ctors++
		if ctors > 1 {
			c.Kept = "构造器重载"
			continue
		}
		params, kept := javaParams(ctor.Params)
		if kept != "" {
			c.Kept = "构造器：" + kept
			continue
		}
		c.Constructor = params
	}
	for _, field := range parsed.Fields {
		if field.Public && !field.Static {
			c.Kept = "public 字段 " + field.Name
		}
	}
	var mutableStatic []string
	for _, field := range parsed.Fields {
		if field.Static && !field.Final {
			mutableStatic = append(mutableStatic, field.Name)
		}
	}
	seenMethods := map[string]bool{}
	for _, decl := range parsed.Funcs {
		if !decl.Public || decl.Static {
			continue
		}
		if seenMethods[decl.Name] {
			c.Kept = "重载方法 " + decl.Name
			continue
		}
		seenMethods[decl.Name] = true
		fn := model.Func{
			Name:     decl.Name,
			GoName:   model.GoName(decl.Name),
			Fallible: true,
			Receiver: parsed.Class,
			Line:     decl.Line,
		}
		params, kept := javaParams(decl.Params)
		if kept != "" {
			c.Kept = "方法 " + decl.Name + "：" + kept
			continue
		}
		fn.Params = params
		fn.Calls = decl.Calls
		skip := map[string]bool{}
		for _, p := range decl.Params {
			skip[p.Name] = true
		}
		for _, local := range decl.Locals {
			skip[local] = true
		}
		reason := stateReason(decl.Calls)
		if reason == "" {
			reason = staticFieldReason(decl.Body, parsed.Class, mutableStatic, skip)
		}
		if reason != "" {
			c.Kept = "方法 " + decl.Name + "：" + reason
			continue
		}
		if decl.HasReturn {
			if ret := model.ParseJavaType(decl.Return); ret.Kind != model.Void {
				fn.Results = []model.Type{ret}
			}
		}
		if decl.Native {
			c.Kept = "方法 " + decl.Name + " 没有方法体"
			continue
		}
		c.Methods = append(c.Methods, fn)
	}
	if c.Kept == "" && len(c.Methods) == 0 && len(c.Constructor) == 0 && len(c.Fields) == 0 {
		// 只有静态成员的类是普通函数集合，实例句柄没有意义；静态方法仍由
		// Functions 桥接，这里不再生成一个空的 Go 类型。
		c.Kept = "没有可桥接的实例成员"
	}
	return c
}

func javaParams(params []tsparse.Param) ([]model.Param, string) {
	var out []model.Param
	for _, p := range params {
		if p.Name == "" {
			continue
		}
		if p.Variadic {
			return nil, "可变参数"
		}
		t := model.Type{Kind: model.Any}
		if p.HasType {
			t = model.ParseJavaType(p.Type)
		}
		out = append(out, model.Param{Name: p.Name, Type: t})
	}
	return out, ""
}
