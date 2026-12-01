package switchunit

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

// javaShadowBoxed 返回装箱类型名，用于 Optional 和反射参数。
func javaShadowBoxed(t model.Type) string {
	switch t.Kind {
	case model.Void:
		return "Void"
	case model.String:
		return "String"
	case model.Int, model.Int64:
		return "Long"
	case model.Int32:
		return "Integer"
	case model.Float64:
		return "Double"
	case model.Float32:
		return "Float"
	case model.Bool:
		return "Boolean"
	case model.Bytes:
		return "byte[]"
	case model.List:
		return "java.util.List"
	case model.Map:
		return "java.util.Map"
	case model.Optional:
		if t.Elem != nil {
			return javaShadowBoxed(*t.Elem)
		}
		return "Object"
	}
	return "Object"
}

// javaShadowClassLiteral 是反射 getMethod 用的参数类型。
func javaShadowClassLiteral(t model.Type) string {
	switch t.Kind {
	case model.String:
		return "String.class"
	case model.Int, model.Int64:
		return "long.class"
	case model.Int32:
		return "int.class"
	case model.Float64:
		return "double.class"
	case model.Float32:
		return "float.class"
	case model.Bool:
		return "boolean.class"
	case model.Bytes:
		return "byte[].class"
	case model.List:
		return "java.util.List.class"
	case model.Map:
		return "java.util.Map.class"
	case model.Optional:
		if t.Elem != nil {
			return javaShadowBoxed(*t.Elem) + ".class"
		}
		return "Object.class"
	}
	return "Object.class"
}

// javaShadowArgCast 把 Object 参数还原成直接调用需要的宿主类型。
func javaShadowArgCast(t model.Type, expr string) string {
	switch t.Kind {
	case model.String:
		return "(String) " + expr
	case model.Int, model.Int64:
		return "((Number) " + expr + ").longValue()"
	case model.Int32:
		return "((Number) " + expr + ").intValue()"
	case model.Float64:
		return "((Number) " + expr + ").doubleValue()"
	case model.Float32:
		return "((Number) " + expr + ").floatValue()"
	case model.Bool:
		return "((Boolean) " + expr + ").booleanValue()"
	case model.Bytes:
		return "(byte[]) " + expr
	case model.List:
		return "(java.util.List) " + expr
	case model.Map:
		return "(java.util.Map) " + expr
	case model.Optional:
		if t.Elem != nil {
			return "(" + javaShadowBoxed(*t.Elem) + ") " + expr
		}
		return expr
	}
	return expr
}

// javaShadowReflectArg 把 Object 参数装箱后交给 Method.invoke。
func javaShadowReflectArg(t model.Type, expr string) string {
	switch t.Kind {
	case model.Int32:
		return "(Integer) " + expr
	case model.Int, model.Int64:
		return "(Long) " + expr
	case model.Float64:
		return "(Double) " + expr
	case model.Float32:
		return "(Float) " + expr
	case model.Bool:
		return "(Boolean) " + expr
	case model.Optional:
		if t.Elem != nil {
			return "(" + javaShadowBoxed(*t.Elem) + ") " + expr
		}
	}
	return expr
}

// javaShadowReturnCast 把 Object 结果还原成声明的返回类型。
func javaShadowReturnCast(t model.Type, expr string) string {
	switch t.Kind {
	case model.Void:
		return ""
	case model.String:
		return "(String) " + expr
	case model.Int, model.Int64:
		return "((Number) " + expr + ").longValue()"
	case model.Int32:
		return "((Number) " + expr + ").intValue()"
	case model.Float64:
		return "((Number) " + expr + ").doubleValue()"
	case model.Float32:
		return "((Number) " + expr + ").floatValue()"
	case model.Bool:
		return "((Boolean) " + expr + ").booleanValue()"
	case model.Bytes:
		return "(byte[]) " + expr
	case model.List:
		return "(java.util.List) " + expr
	case model.Map:
		return "(java.util.Map) " + expr
	case model.Optional:
		if t.Elem != nil {
			return "(" + javaShadowBoxed(*t.Elem) + ") " + expr
		}
	}
	return expr
}

// javaShadowParams 生成参数列表。
func javaShadowParams(fn model.Func) (params []string, args []string, shape []string) {
	for i, p := range fn.Params {
		name := javaArgName(p.Name, i)
		params = append(params, gotarget.JavaParamType(p.Type)+" "+name)
		args = append(args, name)
	}
	return params, args, shape
}

// javaShadowCallHelper 生成私有方法，按开关选择反射覆盖类或生成的回桥类。
func javaShadowCallHelper(fn model.Func, native string) string {
	var b strings.Builder
	name := fn.Name
	fmt.Fprintf(&b, "\n    @SuppressWarnings(\"unchecked\")\n    private static Object __gaCall_%s(Object[] a) throws Throwable {\n", name)
	b.WriteString("        String override = System.getenv(\"GOLANG_ANYTHING_SHADOW_NATIVE\");\n")
	b.WriteString("        if (override != null && !override.isEmpty()) {\n")
	var classes, values []string
	for i, p := range fn.Params {
		classes = append(classes, javaShadowClassLiteral(p.Type))
		values = append(values, javaShadowReflectArg(p.Type, fmt.Sprintf("a[%d]", i)))
	}
	getMethod := "getMethod(" + pyQuote(name) + ")"
	if len(classes) > 0 {
		getMethod = "getMethod(" + pyQuote(name) + ", " + strings.Join(classes, ", ") + ")"
	}
	fmt.Fprintf(&b, "            java.lang.reflect.Method m = Class.forName(override).%s;\n", getMethod)
	if len(fn.Results) == 0 {
		fmt.Fprintf(&b, "            m.invoke(null, new Object[]{%s});\n            return null;\n", strings.Join(values, ", "))
	} else {
		fmt.Fprintf(&b, "            return m.invoke(null, new Object[]{%s});\n", strings.Join(values, ", "))
	}
	b.WriteString("        }\n")
	var direct []string
	for i, p := range fn.Params {
		direct = append(direct, javaShadowArgCast(p.Type, fmt.Sprintf("a[%d]", i)))
	}
	if len(fn.Results) == 0 {
		fmt.Fprintf(&b, "        %s.%s(%s);\n        return null;\n", native, name, strings.Join(direct, ", "))
	} else {
		fmt.Fprintf(&b, "        return %s.%s(%s);\n", native, name, strings.Join(direct, ", "))
	}
	b.WriteString("    }\n")
	return b.String()
}

// javaShadowMethod 生成一个公开的 shadow 方法。
func javaShadowMethod(m model.Manifest, fn model.Func, original, native string) (string, bool) {
	bridgeable, _ := fn.Bridgeable()
	if !fn.Static {
		return "", false
	}
	params, args, _ := javaShadowParams(fn)
	var b strings.Builder
	b.WriteString("\n    @SuppressWarnings(\"unchecked\")\n")
	fmt.Fprintf(&b, "    public static %s %s(%s) {\n", gotarget.JavaReturnType(fn), fn.Name, strings.Join(params, ", "))
	if !bridgeable {
		if len(fn.Results) == 0 {
			fmt.Fprintf(&b, "        %s.%s(%s);\n", original, fn.Name, strings.Join(args, ", "))
		} else {
			fmt.Fprintf(&b, "        return %s.%s(%s);\n", original, fn.Name, strings.Join(args, ", "))
		}
		b.WriteString("    }\n")
		return b.String(), false
	}
	if len(fn.Results) == 0 {
		fmt.Fprintf(&b, "        if (!__gaActive()) { %s.%s(%s); return; }\n", original, fn.Name, strings.Join(args, ", "))
	} else {
		fmt.Fprintf(&b, "        if (!__gaActive()) return %s.%s(%s);\n", original, fn.Name, strings.Join(args, ", "))
	}
	b.WriteString("        Object __gaActual = null;\n        Throwable __gaActualErr = null;\n")
	fmt.Fprintf(&b, "        try { __gaActual = __gaCall_%s(new Object[]{%s}); } catch (Throwable t) { __gaActualErr = t; }\n",
		fn.Name, strings.Join(args, ", "))
	if len(fn.Results) == 0 {
		b.WriteString("        if (__gaNewOnly()) { if (__gaActualErr != null) throw __gaRuntime(__gaActualErr); return; }\n")
	} else {
		fmt.Fprintf(&b, "        if (__gaNewOnly()) { if (__gaActualErr != null) throw __gaRuntime(__gaActualErr); return %s; }\n",
			javaShadowReturnCast(fn.Results[0], "__gaActual"))
	}
	b.WriteString("        Object __gaExpected = null;\n        Throwable __gaExpectedErr = null;\n")
	if len(fn.Results) == 0 {
		fmt.Fprintf(&b, "        try { %s.%s(%s); } catch (Throwable t) { __gaExpectedErr = t; }\n", original, fn.Name, strings.Join(args, ", "))
	} else {
		fmt.Fprintf(&b, "        try { __gaExpected = %s.%s(%s); } catch (Throwable t) { __gaExpectedErr = t; }\n", original, fn.Name, strings.Join(args, ", "))
	}
	b.WriteString("        calls++;\n")
	fmt.Fprintf(&b, "        __gaCheck(%s, new Object[]{%s}, __gaExpected, __gaExpectedErr, __gaActual, __gaActualErr);\n",
		pyQuote(fn.Name), strings.Join(args, ", "))
	b.WriteString("        if (__gaExpectedErr != null) throw __gaRuntime(__gaExpectedErr);\n")
	if len(fn.Results) == 0 {
		b.WriteString("        return;\n")
	} else {
		fmt.Fprintf(&b, "        return %s;\n", javaShadowReturnCast(fn.Results[0], "__gaExpected"))
	}
	b.WriteString("    }\n")
	return b.String(), true
}

const javaShadowRuntime = `
    private static final java.util.List<java.util.Map<String,Object>> RECORDS = new java.util.ArrayList<>();
    private static final java.util.List<String> FUNCTIONS = new java.util.ArrayList<>();
    public static int calls;
    public static int mismatches;
    private static java.util.function.Consumer<java.util.Map<String,Object>> reporter;

    public static void onMismatch(java.util.function.Consumer<java.util.Map<String,Object>> handler) {
        reporter = handler;
    }

    public static java.util.List<java.util.Map<String,Object>> records() {
        return RECORDS;
    }

    public static java.util.List<String> functions() {
        return FUNCTIONS;
    }

    public static String recordsText() {
        StringBuilder b = new StringBuilder();
        for (java.util.Map<String,Object> r : RECORDS) {
            b.append(__gaRender(r)).append('\n');
        }
        return b.toString();
    }

    private static boolean __gaActive() {
        return !"original".equals(System.getenv(@SWITCH@)) && !"old".equals(System.getenv("GOLANG_ANYTHING_MODE"));
    }

    private static boolean __gaNewOnly() {
        return "new".equals(System.getenv("GOLANG_ANYTHING_MODE"));
    }

    private static RuntimeException __gaRuntime(Throwable t) {
        if (t instanceof RuntimeException) return (RuntimeException) t;
        if (t instanceof Error) throw (Error) t;
        return new RuntimeException(t);
    }

    private static java.util.Map<String,Object> __gaShape(Object v) {
        return __gaShape(v, 0);
    }

    private static java.util.Map<String,Object> __gaShape(Object v, int depth) {
        java.util.Map<String,Object> out = new java.util.LinkedHashMap<>();
        if (depth > 10) { out.put("type", "<deep>"); return out; }
        if (v == null) { out.put("type", "null"); return out; }
        if (v instanceof Boolean) { out.put("type", "bool"); return out; }
        if (v instanceof Number) {
            out.put("type", (v instanceof Double || v instanceof Float) ? "float" : "int");
            return out;
        }
        if (v instanceof String) { out.put("type", "str"); out.put("len", ((String) v).length()); return out; }
        if (v instanceof byte[]) { out.put("type", "bytes"); out.put("len", ((byte[]) v).length); return out; }
        if (v instanceof java.util.Map) {
            java.util.List<String> keys = new java.util.ArrayList<>();
            for (Object k : ((java.util.Map<?,?>) v).keySet()) keys.add(String.valueOf(k));
            java.util.Collections.sort(keys);
            out.put("type", "dict"); out.put("keys", keys); return out;
        }
        if (v instanceof java.util.List) {
            java.util.List<?> list = (java.util.List<?>) v;
            java.util.List<Object> items = new java.util.ArrayList<>();
            for (int i = 0; i < list.size() && i < 5; i++) items.add(__gaShape(list.get(i), depth + 1));
            out.put("type", "list"); out.put("len", list.size()); out.put("items", items); return out;
        }
        if (v.getClass().isArray()) {
            int len = java.lang.reflect.Array.getLength(v);
            java.util.List<Object> items = new java.util.ArrayList<>();
            for (int i = 0; i < len && i < 5; i++) items.add(__gaShape(java.lang.reflect.Array.get(v, i), depth + 1));
            out.put("type", "list"); out.put("len", len); out.put("items", items); return out;
        }
        out.put("type", v.getClass().getSimpleName()); return out;
    }

    private static java.util.Map<String,Object> __gaErrorShape(Throwable t) {
        java.util.Map<String,Object> out = new java.util.LinkedHashMap<>();
        out.put("type", "error");
        out.put("errorType", t.getClass().getSimpleName());
        return out;
    }

    private static boolean __gaEqual(Object a, Object b) {
        if (a == b) return true;
        if (a == null || b == null) return false;
        if (a.getClass().isArray() && b.getClass().isArray()) {
            int n = java.lang.reflect.Array.getLength(a);
            if (n != java.lang.reflect.Array.getLength(b)) return false;
            for (int i = 0; i < n; i++) {
                if (!__gaEqual(java.lang.reflect.Array.get(a, i), java.lang.reflect.Array.get(b, i))) return false;
            }
            return true;
        }
        return a.equals(b);
    }

    private static java.util.List<String> __gaDiff(Object want, Object actual, String path, java.util.List<String> out) {
        if (out.size() >= 20) return out;
        String at = path.isEmpty() ? "$" : path;
        if (want == null || actual == null || want.getClass().isArray() != actual.getClass().isArray()) {
            if (want != actual) out.add(at + ":type");
            return out;
        }
        if (want.getClass().isArray() && actual.getClass().isArray()) {
            int l = java.lang.reflect.Array.getLength(want);
            int r = java.lang.reflect.Array.getLength(actual);
            if (l != r) out.add(at + ":len");
            for (int i = 0; i < l && i < r; i++) {
                __gaDiff(java.lang.reflect.Array.get(want, i), java.lang.reflect.Array.get(actual, i),
                         path + "[" + i + "]", out);
            }
            return out;
        }
        if (want instanceof java.util.Map && actual instanceof java.util.Map) {
            java.util.TreeSet<String> keys = new java.util.TreeSet<>();
            for (Object k : ((java.util.Map<?,?>) want).keySet()) keys.add(String.valueOf(k));
            for (Object k : ((java.util.Map<?,?>) actual).keySet()) keys.add(String.valueOf(k));
            for (String key : keys) {
                String child = path.isEmpty() ? key : path + "." + key;
                if (!((java.util.Map<?,?>) actual).containsKey(key)) out.add(child + ":missing");
                else if (!((java.util.Map<?,?>) want).containsKey(key)) out.add(child + ":extra");
                else __gaDiff(((java.util.Map<?,?>) want).get(key), ((java.util.Map<?,?>) actual).get(key), child, out);
            }
            return out;
        }
        if (want instanceof java.util.List && actual instanceof java.util.List) {
            java.util.List<?> l = (java.util.List<?>) want;
            java.util.List<?> r = (java.util.List<?>) actual;
            if (l.size() != r.size()) out.add(at + ":len");
            for (int i = 0; i < l.size() && i < r.size(); i++) __gaDiff(l.get(i), r.get(i), path + "[" + i + "]", out);
            return out;
        }
        if (!__gaEqual(want, actual)) out.add(at + ":value");
        return out;
    }

    private static void __gaCheck(String fn, Object[] args, Object expected, Throwable expectedErr,
                                  Object actual, Throwable actualErr) {
        Object want = expectedErr != null ? __gaErrorShape(expectedErr) : expected;
        Object got = actualErr != null ? __gaErrorShape(actualErr) : actual;
        if (__gaEqual(want, got)) return;
        mismatches++;
        java.util.Map<String,Object> record = new java.util.LinkedHashMap<>();
        record.put("fn", fn);
        java.util.List<Object> shapes = new java.util.ArrayList<>();
        for (Object a : args) shapes.add(__gaShape(a));
        record.put("args", shapes);
        record.put("expected", expectedErr != null ? __gaErrorShape(expectedErr) : __gaShape(expected));
        record.put("actual", actualErr != null ? __gaErrorShape(actualErr) : __gaShape(actual));
        java.util.List<String> diff = new java.util.ArrayList<>();
        __gaDiff(want, got, "", diff);
        record.put("diff", diff);
        RECORDS.add(record);
        if (reporter != null) reporter.accept(record);
        else if (mismatches <= 10) System.err.println("[golang-anything] shadow mismatch " + __gaRender(record));
    }

    private static String __gaRender(Object v) {
        if (v == null) return "null";
        if (v instanceof String) {
            String s = (String) v;
            return "\"" + s.replace("\\", "\\\\").replace("\"", "\\\"") + "\"";
        }
        if (v instanceof byte[]) return "bytes[" + ((byte[]) v).length + "]";
        if (v instanceof java.util.Map) {
            java.util.TreeSet<String> keys = new java.util.TreeSet<>();
            for (Object k : ((java.util.Map<?,?>) v).keySet()) keys.add(String.valueOf(k));
            StringBuilder b = new StringBuilder("{");
            boolean first = true;
            for (String k : keys) {
                if (!first) b.append(',');
                first = false;
                b.append(k).append(':').append(__gaRender(((java.util.Map<?,?>) v).get(k)));
            }
            return b.append('}').toString();
        }
        if (v instanceof java.util.List) {
            StringBuilder b = new StringBuilder("[");
            boolean first = true;
            for (Object x : (java.util.List<?>) v) {
                if (!first) b.append(',');
                first = false;
                b.append(__gaRender(x));
            }
            return b.append(']').toString();
        }
        return String.valueOf(v);
    }
`

// shadowJava 生成一个与原类同包、同签名静态方法的 shadow 类；调用方用它代替
// 原类。原类回答，生成的 JNA helper 只比较，差异只记录形状。
func shadowJava(m model.Manifest, abs, out string, force bool) (ShadowResult, error) {
	pkg, class, err := gotarget.SplitJavaModule(m.Module)
	if err != nil {
		return ShadowResult{}, err
	}
	shadowClass := class + "Shadow"
	if out != "" {
		shadowClass = strings.TrimSuffix(filepath.Base(out), ".java")
		if shadowClass == "" || shadowClass == filepath.Base(out) {
			return ShadowResult{}, fmt.Errorf("Java shadow 输出必须是 .java 文件")
		}
	}
	nativeClass := shadowClass + "Native"
	nativeSrc, err := gotarget.JavaBridgeClass(m, nativeClass)
	if err != nil {
		return ShadowResult{}, err
	}
	path := out
	if path == "" {
		path = filepath.Join(abs, "shadow", shadowClass+".java")
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return ShadowResult{}, err
	}
	if _, err := os.Stat(path); err == nil && !force {
		return ShadowResult{}, fmt.Errorf("%s 已存在；先删除或传 --force/--out", path)
	}
	nativePath := filepath.Join(filepath.Dir(path), nativeClass+".java")

	original := m.Module
	nativeRef := nativeClass
	if pkg != "" {
		nativeRef = pkg + "." + nativeClass
	}
	var methods, callHelpers, names, skipped []string
	for _, fn := range m.Functions {
		if !fn.Static {
			skipped = append(skipped, fn.Name+": 非静态方法，shadow 不包装")
			continue
		}
		method, bridgeable := javaShadowMethod(m, fn, original, nativeRef)
		if method == "" {
			continue
		}
		methods = append(methods, method)
		names = append(names, fn.Name)
		if bridgeable {
			callHelpers = append(callHelpers, javaShadowCallHelper(fn, nativeRef))
		} else {
			reason := fn.Kept
			if reason == "" {
				_, reason = fn.Bridgeable()
			}
			skipped = append(skipped, fn.Name+": "+reason)
		}
	}
	if len(names) == 0 {
		return ShadowResult{}, fmt.Errorf("%s 中没有可生成 shadow 的静态方法", m.Unit)
	}
	sort.Strings(skipped)
	var b strings.Builder
	b.WriteString("// 由 golang-anything 生成：原实现回答，Go 实现只做比较（Java 单元级 shadow）。\n")
	b.WriteString("// 默认 shadow；GOLANG_ANYTHING_MODE=new 只跑 Go，=old 只跑原实现；\n")
	b.WriteString("// 差异只记录形状（类型、长度、键、差异路径），不记录值。\n")
	if pkg != "" {
		fmt.Fprintf(&b, "package %s;\n\n", pkg)
	}
	fmt.Fprintf(&b, "public final class %s {\n", shadowClass)
	fmt.Fprintf(&b, "    private %s() {}\n", shadowClass)
	b.WriteString(strings.ReplaceAll(javaShadowRuntime, "@SWITCH@", pyQuote(SwitchName(m))))
	b.WriteString(strings.Join(callHelpers, ""))
	b.WriteString(strings.Join(methods, ""))
	var fnQuoted []string
	for _, name := range names {
		fnQuoted = append(fnQuoted, pyQuote(name))
	}
	fmt.Fprintf(&b, "\n    static {\n        FUNCTIONS.addAll(java.util.Arrays.asList(%s));\n    }\n", strings.Join(fnQuoted, ", "))
	b.WriteString("}\n")

	if old, err := os.ReadFile(nativePath); err == nil && !force {
		if !strings.Contains(string(old), "golang-anything") {
			return ShadowResult{}, fmt.Errorf("%s 已存在且不是 golang-anything 生成的；先移走它", nativePath)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ShadowResult{}, err
	}
	if err := os.WriteFile(nativePath, []byte(nativeSrc), 0o644); err != nil {
		return ShadowResult{}, err
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return ShadowResult{}, err
	}
	return ShadowResult{
		Schema:    "golang-anything/unit-shadow@1",
		Port:      abs,
		Path:      path,
		Generated: []string{nativePath},
		Module:    m.Module,
		Functions: names,
		Skipped:   skipped,
		Switch:    SwitchName(m),
		Mode:      "shadow",
	}, nil
}
