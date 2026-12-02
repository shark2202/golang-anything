package gotarget

import (
	"fmt"
	"strings"

	"golang-anything/internal/model"
)

// nodeClassSource renders an exported TypeScript/JavaScript class as a proxy
// over the handle protocol. The class name, constructor signature, methods
// and fields stay the same; instances keep identity because __gaDec returns
// one cached proxy per handle.
func nodeClassSource(class model.Class, esm bool) string {
	var b strings.Builder
	prefix := ""
	if esm {
		prefix = "export "
	}
	if class.Kind == "enum" {
		fmt.Fprintf(&b, "\n%sconst %s = Object.freeze({", prefix, class.Name)
		var parts []string
		for _, member := range class.EnumMembers {
			parts = append(parts, fmt.Sprintf("%s: %s", jsIdent(member.Name, "member"), jsQuote(member.Value)))
		}
		b.WriteString(strings.Join(parts, ", "))
		b.WriteString(" });\n")
		return b.String()
	}
	fmt.Fprintf(&b, "\n%sclass %s {\n", prefix, class.Name)
	fmt.Fprintf(&b, "  constructor(%s) {\n", nodeClassParams(class.Constructor, false))
	fmt.Fprintf(&b, "    this[__gaHandleSym] = __gaNew(%s, [%s]);\n", jsQuote(class.Name), nodeClassArgs(class.Constructor))
	fmt.Fprintf(&b, "    this[__gaClassSym] = %s;\n", jsQuote(class.Name))
	b.WriteString("    __gaTrack(this);\n  }\n")
	fmt.Fprintf(&b, "\n  static __gaFrom(handle) {\n    const obj = Object.create(%s.prototype);\n", class.Name)
	b.WriteString("    obj[__gaHandleSym] = handle;\n")
	fmt.Fprintf(&b, "    obj[__gaClassSym] = %s;\n", jsQuote(class.Name))
	b.WriteString("    return obj;\n  }\n")
	b.WriteString("\n  dispose() {\n    __gaDispose(this);\n  }\n")
	for _, field := range class.Fields {
		name := jsIdent(field.Name, "field")
		fmt.Fprintf(&b, "\n  get %s() {\n    return __gaGet(this[__gaHandleSym], %s);\n  }\n", name, jsQuote(field.Name))
		if field.Mutable {
			fmt.Fprintf(&b, "\n  set %s(value) {\n    __gaSet(this[__gaHandleSym], %s, value);\n  }\n", name, jsQuote(field.Name))
		}
	}
	for _, method := range class.Methods {
		fmt.Fprintf(&b, "\n  %s(%s) {\n", jsIdent(method.Name, "method"), nodeClassParams(method.Params, true))
		fmt.Fprintf(&b, "    return __gaMethod(this[__gaHandleSym], %s, [%s]);\n  }\n", jsQuote(method.Name), nodeClassArgs(method.Params))
	}
	b.WriteString("}\n")
	fmt.Fprintf(&b, "__gaClassCtors[%s] = %s;\n", jsQuote(class.Name), class.Name)
	fmt.Fprintf(&b, "if (typeof Symbol.dispose === 'symbol') { %s.prototype[Symbol.dispose] = function () { this.dispose(); }; }\n", class.Name)
	return b.String()
}

func nodeClassParams(params []model.Param, afterFirst bool) string {
	var out []string
	for _, p := range params {
		name := jsIdent(p.Name, "arg")
		switch {
		case p.HasDefault && p.Default != "":
			out = append(out, name+" = "+p.Default)
		default:
			out = append(out, name)
		}
	}
	return strings.Join(out, ", ")
}

func nodeClassArgs(params []model.Param) string {
	var out []string
	for _, p := range params {
		out = append(out, jsIdent(p.Name, "arg"))
	}
	return strings.Join(out, ", ")
}

// nodeKeptClassSource exposes a class that stays in TypeScript but fails
// loudly when used, instead of exporting an undefined binding.
func nodeKeptClassSource(class model.Class, esm bool) string {
	var b strings.Builder
	prefix := ""
	if esm {
		prefix = "export "
	}
	message := fmt.Sprintf("%s 保留在源语言，未接入回桥", class.Name)
	if class.Kind == "enum" {
		fmt.Fprintf(&b, "\n%sconst %s = new Proxy({}, { get() { throw new Error(%s); } });\n", prefix, class.Name, jsQuote(message))
		return b.String()
	}
	fmt.Fprintf(&b, "\n%sclass %s {\n  constructor() {\n    throw new Error(%s);\n  }\n}\n", prefix, class.Name, jsQuote(message))
	return b.String()
}
