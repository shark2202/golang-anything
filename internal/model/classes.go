package model

import "strings"

// LinkClasses 把注解里命名某个已知类/枚举的 opaque 类型改写为 Named/EnumRef。
// 解析器在不知道单元里有哪些类时，只能把 `Wallet`、`list[Wallet]` 保留成
// opaque；这里在类表确定后按源名和 Go 名一起解析，容器元素递归处理。
func LinkClasses(classes []Class, funcs []Func) {
	byName := map[string]Type{}
	for _, c := range classes {
		if c.GoName == "" {
			continue
		}
		t := Type{Kind: Named, Named: c.GoName}
		if c.Kind == "enum" {
			t = Type{Kind: EnumRef, Named: c.GoName}
		}
		byName[c.Name] = t
		byName[c.GoName] = t
	}
	var link func(*Type)
	link = func(t *Type) {
		if t == nil {
			return
		}
		if t.Opaque != "" {
			if resolved, ok := byName[strings.TrimSpace(t.Opaque)]; ok {
				*t = resolved
				return
			}
		}
		link(t.Elem)
		link(t.Key)
		if t.Callback != nil {
			for i := range t.Callback.Params {
				link(&t.Callback.Params[i])
			}
			for i := range t.Callback.Results {
				link(&t.Callback.Results[i])
			}
		}
	}
	linkFunc := func(f *Func) {
		for i := range f.Params {
			link(&f.Params[i].Type)
		}
		for i := range f.Results {
			link(&f.Results[i])
		}
	}
	for i := range funcs {
		linkFunc(&funcs[i])
	}
	for i := range classes {
		c := &classes[i]
		for j := range c.Constructor {
			link(&c.Constructor[j].Type)
		}
		for j := range c.Methods {
			linkFunc(&c.Methods[j])
		}
		for j := range c.Fields {
			link(&c.Fields[j].Type)
		}
	}
}
