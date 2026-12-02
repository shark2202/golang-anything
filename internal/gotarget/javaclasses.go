package gotarget

import (
	"fmt"
	"strings"

	"golang-anything/internal/model"
)

// javaClassMembers renders the instance side of a bridged Java class inside
// the generated wrapper. The class keeps its original constructor and method
// signatures; only the bodies talk to the handle protocol. Public Java fields
// cannot be intercepted, so such classes are kept in Java by the parser.
func javaClassMembers(class model.Class) string {
	var b strings.Builder
	cls := class.Name
	fmt.Fprintf(&b, "\n    private long gaHandleField;\n")
	fmt.Fprintf(&b, "    private java.lang.ref.Cleaner.Cleanable gaCleanable;\n")
	fmt.Fprintf(&b, "    private static final java.lang.ref.Cleaner GA_CLEANER = java.lang.ref.Cleaner.create();\n")
	fmt.Fprintf(&b, "    private static final java.util.concurrent.ConcurrentHashMap<Long, java.lang.ref.WeakReference<%s>> GA_CACHE =\n", cls)
	b.WriteString("        new java.util.concurrent.ConcurrentHashMap<Long, java.lang.ref.WeakReference<" + cls + ">>();\n")
	fmt.Fprintf(&b, "\n    private static final class GaReleaser implements Runnable {\n")
	b.WriteString("        private final long handle;\n")
	b.WriteString("        GaReleaser(long handle) { this.handle = handle; }\n")
	b.WriteString("        public void run() {\n")
	b.WriteString("            GA_CACHE.remove(Long.valueOf(handle));\n")
	b.WriteString("            try { call(\"__ga_release\", new Object[]{Long.valueOf(handle)}); } catch (Throwable ignored) {}\n")
	b.WriteString("        }\n    }\n")
	fmt.Fprintf(&b, "\n    private %s(long handle) { this.gaHandleField = handle; }\n", cls)
	fmt.Fprintf(&b, "\n    public static %s fromHandle(long handle) {\n", cls)
	b.WriteString("        java.lang.ref.WeakReference<" + cls + "> ref = GA_CACHE.get(Long.valueOf(handle));\n")
	b.WriteString("        " + cls + " existing = ref == null ? null : ref.get();\n")
	b.WriteString("        if (existing != null) return existing;\n")
	fmt.Fprintf(&b, "        %s created = new %s(handle);\n", cls, cls)
	b.WriteString("        GA_CACHE.put(Long.valueOf(handle), new java.lang.ref.WeakReference<" + cls + ">(created));\n")
	b.WriteString("        created.gaCleanable = GA_CLEANER.register(created, new GaReleaser(handle));\n")
	b.WriteString("        return created;\n    }\n")
	b.WriteString("\n    public long gaHandle() { return gaHandleField; }\n")
	b.WriteString("\n    public void close() {\n")
	b.WriteString("        if (gaCleanable != null) { gaCleanable.clean(); gaCleanable = null; gaHandleField = 0; }\n    }\n")

	// Original constructor.
	fmt.Fprintf(&b, "\n    public %s(%s) {\n", cls, javaParamsText(class.Constructor))
	var ctorArgs []string
	ctorArgs = append(ctorArgs, javaQuote(class.Name))
	for _, p := range class.Constructor {
		ctorArgs = append(ctorArgs, javaArgExpr(p))
	}
	fmt.Fprintf(&b, "        Object r = call(\"__ga_new\", new Object[]{%s});\n", strings.Join(ctorArgs, ", "))
	b.WriteString("        this.gaHandleField = ((Number) r).longValue();\n")
	b.WriteString("        GA_CACHE.put(Long.valueOf(gaHandleField), new java.lang.ref.WeakReference<" + cls + ">(this));\n")
	b.WriteString("        this.gaCleanable = GA_CLEANER.register(this, new GaReleaser(gaHandleField));\n    }\n")

	for _, method := range class.Methods {
		name := javaIdent(method.Name, "method")
		fmt.Fprintf(&b, "\n    @SuppressWarnings(\"unchecked\")\n    public %s %s(%s) {\n", javaMethodReturn(method), name, javaParamsText(method.Params))
		var args []string
		args = append(args, "Long.valueOf(gaHandleField)", javaQuote(method.Name))
		for _, p := range method.Params {
			args = append(args, javaArgExpr(p))
		}
		if len(method.Results) == 0 {
			fmt.Fprintf(&b, "        call(\"__ga_method\", new Object[]{%s});\n", strings.Join(args, ", "))
		} else if len(method.Results) == 1 {
			fmt.Fprintf(&b, "        Object r = call(\"__ga_method\", new Object[]{%s});\n", strings.Join(args, ", "))
			fmt.Fprintf(&b, "        return %s;\n", javaConvert("r", method.Results[0]))
		} else {
			fmt.Fprintf(&b, "        Object r = call(\"__ga_method\", new Object[]{%s});\n", strings.Join(args, ", "))
			b.WriteString("        return ((java.util.List<?>) cast(r, \"any\")).toArray();\n")
		}
		b.WriteString("    }\n")
	}
	return b.String()
}

func javaMethodReturn(method model.Func) string {
	if len(method.Results) == 0 {
		return "void"
	}
	if len(method.Results) == 1 {
		return javaParamType(method.Results[0])
	}
	return "Object[]"
}

func javaParamsText(params []model.Param) string {
	var out []string
	for _, p := range params {
		out = append(out, javaParamType(p.Type)+" "+javaIdent(p.Name, "arg"))
	}
	return strings.Join(out, ", ")
}

// javaArgExpr wraps enum parameters in the wire marker; class handles and
// primitives are written by the runtime's own encoder.
func javaArgExpr(p model.Param) string {
	name := javaIdent(p.Name, "arg")
	if p.Type.Kind == model.EnumRef {
		return fmt.Sprintf("gaEnum(%q, %s.name(), %s.wireValue())", p.Type.Named, name, name)
	}
	return name
}

// javaEnumSource renders a package-private or public enum at the original
// package path. Values carry the source enum's wire value.
func javaEnumSource(pkg string, class model.Class) string {
	var b strings.Builder
	b.WriteString("// 由 golang-anything 生成：自定义枚举的 JNA 回桥映射。\n")
	if pkg != "" {
		fmt.Fprintf(&b, "package %s;\n\n", pkg)
	}
	fmt.Fprintf(&b, "public enum %s {\n", class.Name)
	var constants []string
	for _, member := range class.EnumMembers {
		constants = append(constants, fmt.Sprintf("    %s(%s)", member.Name, javaQuote(member.Value)))
	}
	b.WriteString(strings.Join(constants, ",\n"))
	b.WriteString(";\n\n")
	b.WriteString("    private final String wireValue;\n\n")
	fmt.Fprintf(&b, "    %s(String wireValue) { this.wireValue = wireValue; }\n\n", class.Name)
	b.WriteString("    public String wireValue() { return wireValue; }\n\n")
	fmt.Fprintf(&b, "    public static %s fromWire(String v) {\n", class.Name)
	fmt.Fprintf(&b, "        for (%s c : values()) {\n", class.Name)
	b.WriteString("            if (c.name().equals(v) || c.wireValue.equals(v)) return c;\n")
	b.WriteString("        }\n")
	fmt.Fprintf(&b, "        throw new IllegalArgumentException(\"未知 %s: \" + v);\n", class.Name)
	b.WriteString("    }\n}\n")
	return b.String()
}

// javaEnumFor looks up the class declared by this unit.
func javaClassFor(m model.Manifest, name string) (model.Class, bool) {
	for _, class := range m.Classes {
		if class.Name == name {
			return class, true
		}
	}
	return model.Class{}, false
}
