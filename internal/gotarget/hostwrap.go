package gotarget

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang-anything/internal/model"
)

// hostWrapperFiles 生成 Java JNA / Node ffi-napi 宿主 wrapper。两者都
// 通过 cabi 的 GoCall/GoFree 与共享库通信，并保留源单元的调用点 API。
func hostWrapperFiles(m model.Manifest) (map[string]string, error) {
	switch m.Lang {
	case model.Java:
		return javaWrapperFiles(m)
	case model.Ts:
		return nodeWrapperFiles(m)
	}
	return nil, fmt.Errorf("c-shared 宿主 wrapper 不支持 %s", m.Lang)
}

// ---------------------------------------------------------------------------
// Java JNA

func javaWrapperFiles(m model.Manifest) (map[string]string, error) {
	pkg, class, err := splitJavaModule(m.Module)
	if err != nil {
		return nil, err
	}
	rel := filepath.ToSlash(filepath.Join(WrapperDir, "java"))
	if pkg != "" {
		rel = filepath.ToSlash(filepath.Join(rel, strings.ReplaceAll(pkg, ".", "/")))
	}
	rel = filepath.ToSlash(filepath.Join(rel, class+".java"))
	return map[string]string{
		rel: javaWrapperSource(m, pkg, class),
		filepath.ToSlash(filepath.Join(WrapperDir, "java", "GolangAnythingAbiProbe.java")): javaProbeSource,
	}, nil
}

// SplitJavaModule 把全限定类名拆成包名和类名。
func SplitJavaModule(module string) (pkg, class string, err error) {
	return splitJavaModule(module)
}

func splitJavaModule(module string) (pkg, class string, err error) {
	module = strings.TrimSpace(module)
	if module == "" {
		return "", "", fmt.Errorf("Java 单元没有全限定类名，无法生成 JNA wrapper")
	}
	if i := strings.LastIndexByte(module, '.'); i >= 0 {
		return module[:i], module[i+1:], nil
	}
	return "", module, nil
}

// JavaBridgeClass 生成一个 JNA 回桥类，类名由调用方指定。enable 用它把
// 原类的方法体转到 Go；shadow 用它作为“Go 一侧”的实现。生成的方法签名与
// m.Functions 中的可桥接函数相同。
func JavaBridgeClass(m model.Manifest, class string) (string, error) {
	pkg, _, err := splitJavaModule(m.Module)
	if err != nil {
		return "", err
	}
	if !javaClassName(class) {
		return "", fmt.Errorf("%q 不是合法的 Java 类名", class)
	}
	return javaWrapperSource(m, pkg, class), nil
}

// javaClassName 检查类名是否是合法标识符。
func javaClassName(name string) bool {
	if name == "" || !(name[0] == '_' || name[0] == '$' ||
		(name[0] >= 'a' && name[0] <= 'z') || (name[0] >= 'A' && name[0] <= 'Z')) {
		return false
	}
	for i := 1; i < len(name); i++ {
		c := name[i]
		if c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func javaWrapperSource(m model.Manifest, pkg, class string) string {
	var b strings.Builder
	b.WriteString("// 由 golang-anything 生成：JNA c-shared 回桥，保持 ")
	b.WriteString(m.Module)
	b.WriteString(" 的调用点 API。\n")
	if pkg != "" {
		fmt.Fprintf(&b, "package %s;\n\n", pkg)
	}
	b.WriteString(javaPrelude)
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(javaRuntime, "@CLASS@", class), "@LIB@", javaQuote(SharedLibName(m))))
	for _, fn := range m.Functions {
		if fn.Kept != "" || !bridgeable(fn) {
			continue
		}
		b.WriteString(javaMethod(fn))
	}
	b.WriteString("}\n")
	return b.String()
}

// javaMethod 生成保留原签名的方法；参数原样交给 JSON 编码器，结果按
// manifest 类型还原为 Java 值。
func javaMethod(fn model.Func) string {
	var b strings.Builder
	var params []string
	for _, p := range fn.Params {
		params = append(params, javaParamType(p.Type)+" "+javaIdent(p.Name, "arg"))
	}
	fmt.Fprintf(&b, "\n    @SuppressWarnings(\"unchecked\")\n    public static %s %s(%s) {\n", javaReturnType(fn), javaIdent(fn.Name, "fn"), strings.Join(params, ", "))
	var args []string
	for _, p := range fn.Params {
		args = append(args, javaIdent(p.Name, "arg"))
	}
	call := fmt.Sprintf("        %scall(%s, new Object[]{%s});\n",
		pick(len(fn.Results) > 0, "Object r = ", ""), javaQuote(fn.Name), strings.Join(args, ", "))
	b.WriteString(call)
	switch len(fn.Results) {
	case 0:
	case 1:
		fmt.Fprintf(&b, "        return %s;\n", javaConvert("r", fn.Results[0]))
	default:
		b.WriteString("        return ((java.util.List<?>) cast(r, \"any\")).toArray();\n")
	}
	b.WriteString("    }\n")
	return b.String()
}

func pick(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}

// JavaParamType 是方法签名中的 Java 类型（泛型元素使用装箱类型）。
func JavaParamType(t model.Type) string {
	return javaParamType(t)
}

// JavaReturnType 是方法声明的返回类型。
func JavaReturnType(fn model.Func) string {
	return javaReturnType(fn)
}

func javaReturnType(fn model.Func) string {
	if len(fn.Results) == 0 {
		return "void"
	}
	if len(fn.Results) == 1 {
		return javaParamType(fn.Results[0])
	}
	return "Object[]"
}

// javaParamType 是方法签名中的类型。泛型元素使用装箱类型。
func javaParamType(t model.Type) string {
	switch t.Kind {
	case model.Void:
		return "void"
	case model.String:
		return "String"
	case model.Int, model.Int64:
		return "long"
	case model.Int32:
		return "int"
	case model.Float64:
		return "double"
	case model.Float32:
		return "float"
	case model.Bool:
		return "boolean"
	case model.Bytes:
		return "byte[]"
	case model.List:
		return "java.util.List<" + javaBoxed(typeElem(t)) + ">"
	case model.Map:
		return "java.util.Map<String, " + javaBoxed(typeElem(t)) + ">"
	case model.Optional:
		return javaBoxed(typeElem(t))
	case model.Any:
		return "Object"
	}
	return "Object"
}

func javaBoxed(t model.Type) string {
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
		return "java.util.List<" + javaBoxed(typeElem(t)) + ">"
	case model.Map:
		return "java.util.Map<String, " + javaBoxed(typeElem(t)) + ">"
	case model.Optional:
		return javaBoxed(typeElem(t))
	case model.Any:
		return "Object"
	}
	return "Object"
}

func typeElem(t model.Type) model.Type {
	if t.Elem == nil {
		return model.Type{Kind: model.Any}
	}
	return *t.Elem
}

// javaConvert 把 call 的 Object 结果转换成声明的返回类型。
func javaConvert(expr string, t model.Type) string {
	typ := javaQuote(t.String())
	switch t.Kind {
	case model.String:
		return "(String) cast(" + expr + ", " + typ + ")"
	case model.Int32:
		return "((Number) cast(" + expr + ", " + typ + ")).intValue()"
	case model.Int, model.Int64:
		return "((Number) cast(" + expr + ", " + typ + ")).longValue()"
	case model.Float64:
		return "((Number) cast(" + expr + ", " + typ + ")).doubleValue()"
	case model.Float32:
		return "((Number) cast(" + expr + ", " + typ + ")).floatValue()"
	case model.Bool:
		return "((Boolean) cast(" + expr + ", " + typ + ")).booleanValue()"
	case model.Bytes:
		return "(byte[]) cast(" + expr + ", " + typ + ")"
	case model.Void:
		return "null"
	}
	return "cast(" + expr + ", " + typ + ")"
}

func javaIdent(name, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return fallback
	}
	var b strings.Builder
	for i, r := range name {
		ok := r == '_' || r == '$' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if i > 0 {
			ok = ok || (r >= '0' && r <= '9')
		}
		if !ok {
			return fallback
		}
		b.WriteRune(r)
	}
	switch name {
	case "abstract", "assert", "boolean", "break", "byte", "case", "catch", "char",
		"class", "const", "continue", "default", "do", "double", "else", "enum",
		"extends", "final", "finally", "float", "for", "goto", "if", "implements",
		"import", "instanceof", "int", "interface", "long", "native", "new",
		"package", "private", "protected", "public", "return", "short", "static",
		"strictfp", "super", "switch", "synchronized", "this", "throw", "throws",
		"transient", "try", "void", "volatile", "while":
		return fallback
	}
	return b.String()
}

func javaQuote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return string(b)
}

const javaPrelude = `
import com.sun.jna.Library;
import com.sun.jna.Native;
import com.sun.jna.Pointer;
import java.io.File;
import java.lang.reflect.Constructor;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Base64;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

`

// javaRuntime 是每个 wrapper 共用的 JNA 加载、JSON wire 和错误映射。
// @CLASS@ 与 @LIB@ 由生成器替换。
const javaRuntime = `public final class @CLASS@ {
    private @CLASS@() {}

    public interface GaLib extends Library {
        Pointer GoCall(String fn, String args);
        void GoFree(Pointer p);
    }

    private static final String LIB_FILENAME = @LIB@;
    private static volatile GaLib lib;

    private static GaLib lib() {
        GaLib local = lib;
        if (local == null) {
            synchronized (@CLASS@.class) {
                local = lib;
                if (local == null) {
                    String path = System.getenv("GOLANG_ANYTHING_LIB");
                    if (path == null || path.isEmpty()) {
                        path = System.getProperty("golang.anything.lib");
                    }
                    if (path == null || path.isEmpty()) {
                        path = findLibrary();
                    }
                    local = Native.load(path, GaLib.class);
                    lib = local;
                }
            }
        }
        return local;
    }

    private static String findLibrary() {
        String here;
        try {
            here = new File(@CLASS@.class.getProtectionDomain().getCodeSource().getLocation().toURI()).getAbsolutePath();
        } catch (Exception e) {
            here = new File(".").getAbsolutePath();
        }
        File dir = new File(here);
        if (!dir.isDirectory()) dir = dir.getParentFile();
        for (int i = 0; i < 8 && dir != null; i++) {
            File candidate = new File(dir, LIB_FILENAME);
            if (candidate.isFile()) return candidate.getAbsolutePath();
            dir = dir.getParentFile();
        }
        throw new UnsatisfiedLinkError("找不到 " + LIB_FILENAME + "；先运行 golang-anything build <port> --kind c-shared，或设置 GOLANG_ANYTHING_LIB");
    }

    private static Object call(String fn, Object[] args) {
        StringBuilder b = new StringBuilder();
        write(b, Arrays.asList(args));
        Pointer p = lib().GoCall(fn, b.toString());
        if (p == null) throw new IllegalStateException("GoCall 返回 NULL：" + fn);
        String raw;
        try {
            raw = p.getString(0, "UTF-8");
        } finally {
            lib().GoFree(p);
        }
        Object parsed = Json.parse(raw);
        if (!(parsed instanceof Map)) throw new IllegalStateException("GoCall 返回了非对象 JSON：" + raw);
        Map<?, ?> obj = (Map<?, ?>) parsed;
        if (obj.containsKey("err")) throw error(String.valueOf(obj.get("err")));
        return markers(obj.get("ok"));
    }

    private static RuntimeException error(String message) {
        int sep = message.indexOf(": ");
        String name = sep >= 0 ? message.substring(0, sep) : message;
        String rest = sep >= 0 ? message.substring(sep + 2) : message;
        try {
            Class<?> c = Class.forName("java.lang." + name);
            if (RuntimeException.class.isAssignableFrom(c)) {
                try {
                    Constructor<?> k = c.getConstructor(String.class);
                    return (RuntimeException) k.newInstance(rest);
                } catch (Exception ignored) {
                }
                try {
                    return (RuntimeException) c.getDeclaredConstructor().newInstance();
                } catch (Exception ignored) {
                }
            }
        } catch (ClassNotFoundException ignored) {
        }
        return new RuntimeException(message);
    }

    private static void write(StringBuilder b, Object v) {
        if (v == null) {
            b.append("null");
            return;
        }
        if (v instanceof String) {
            quote(b, (String) v);
            return;
        }
        if (v instanceof Boolean) {
            b.append(((Boolean) v).booleanValue() ? "true" : "false");
            return;
        }
        if (v instanceof Double || v instanceof Float) {
            double d = ((Number) v).doubleValue();
            if (Double.isNaN(d)) { b.append("{\"$num\":\"NaN\"}"); return; }
            if (Double.isInfinite(d)) { b.append(d > 0 ? "{\"$num\":\"Infinity\"}" : "{\"$num\":\"-Infinity\"}"); return; }
            if (d == 0.0 && Double.doubleToRawLongBits(d) == Double.doubleToRawLongBits(-0.0)) { b.append("{\"$num\":\"-0\"}"); return; }
            b.append(Double.toString(d));
            return;
        }
        if (v instanceof Number) {
            b.append(v.toString());
            return;
        }
        if (v instanceof byte[]) {
            b.append("{\"$bytes\":\"");
            b.append(Base64.getEncoder().encodeToString((byte[]) v));
            b.append("\"}");
            return;
        }
        if (v instanceof List) {
            b.append('[');
            boolean first = true;
            for (Object x : (List<?>) v) {
                if (!first) b.append(',');
                first = false;
                write(b, x);
            }
            b.append(']');
            return;
        }
        if (v instanceof Map) {
            b.append('{');
            boolean first = true;
            for (Map.Entry<?, ?> e : ((Map<?, ?>) v).entrySet()) {
                if (!first) b.append(',');
                first = false;
                quote(b, String.valueOf(e.getKey()));
                b.append(':');
                write(b, e.getValue());
            }
            b.append('}');
            return;
        }
        b.append("{\"$repr\":");
        quote(b, String.valueOf(v));
        b.append('}');
    }

    private static void quote(StringBuilder b, String s) {
        b.append('"');
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"': b.append("\\\""); break;
                case '\\': b.append("\\\\"); break;
                case '\b': b.append("\\b"); break;
                case '\f': b.append("\\f"); break;
                case '\n': b.append("\\n"); break;
                case '\r': b.append("\\r"); break;
                case '\t': b.append("\\t"); break;
                default:
                    if (c < 0x20) b.append(String.format("\\u%04x", (int) c));
                    else b.append(c);
            }
        }
        b.append('"');
    }

    private static Object markers(Object v) {
        if (v instanceof Map) {
            Map<?, ?> m = (Map<?, ?>) v;
            if (m.size() == 1) {
                if (m.containsKey("$num")) {
                    String s = String.valueOf(m.get("$num"));
                    if (s.equals("NaN")) return Double.valueOf(Double.NaN);
                    if (s.equals("Infinity")) return Double.valueOf(Double.POSITIVE_INFINITY);
                    if (s.equals("-Infinity")) return Double.valueOf(Double.NEGATIVE_INFINITY);
                    if (s.equals("-0")) return Double.valueOf(-0.0d);
                }
                if (m.containsKey("$bytes")) {
                    return Base64.getDecoder().decode(String.valueOf(m.get("$bytes")));
                }
                if (m.containsKey("$repr")) {
                    return String.valueOf(m.get("$repr"));
                }
            }
            Map<String, Object> out = new LinkedHashMap<String, Object>();
            for (Map.Entry<?, ?> e : m.entrySet()) out.put(String.valueOf(e.getKey()), markers(e.getValue()));
            return out;
        }
        if (v instanceof List) {
            List<Object> out = new ArrayList<Object>();
            for (Object x : (List<?>) v) out.add(markers(x));
            return out;
        }
        return v;
    }

    private static Object cast(Object v, String t) {
        if (v == null || t.equals("void") || t.equals("any") || t.startsWith("opaque:")) return v;
        if (t.equals("string")) return v instanceof String ? v : String.valueOf(v);
        if (t.equals("int32")) return Integer.valueOf(((Number) v).intValue());
        if (t.equals("int64") || t.equals("int")) return Long.valueOf(((Number) v).longValue());
        if (t.equals("float64")) return Double.valueOf(((Number) v).doubleValue());
        if (t.equals("float32")) return Float.valueOf(((Number) v).floatValue());
        if (t.equals("bool")) return Boolean.valueOf(((Boolean) v).booleanValue());
        if (t.equals("bytes")) {
            if (v instanceof byte[]) return v;
            if (v instanceof String) return ((String) v).getBytes(StandardCharsets.UTF_8);
            return new byte[0];
        }
        if (t.startsWith("[]")) {
            List<Object> out = new ArrayList<Object>();
            if (v instanceof List) {
                for (Object x : (List<?>) v) out.add(cast(x, t.substring(2)));
            }
            return out;
        }
        if (t.startsWith("map[")) {
            int close = matching(t, 3);
            Map<String, Object> out = new LinkedHashMap<String, Object>();
            if (close > 0 && v instanceof Map) {
                String valueType = t.substring(close + 1);
                for (Map.Entry<?, ?> e : ((Map<?, ?>) v).entrySet()) {
                    out.put(String.valueOf(e.getKey()), cast(e.getValue(), valueType));
                }
            }
            return out;
        }
        if (t.startsWith("opt[")) {
            return cast(v, t.substring(4, t.length() - 1));
        }
        return v;
    }

    private static int matching(String s, int open) {
        int depth = 0;
        for (int i = open; i < s.length(); i++) {
            char c = s.charAt(i);
            if (c == '[') depth++;
            else if (c == ']') {
                depth--;
                if (depth == 0) return i;
            }
        }
        return -1;
    }

    private static final class Json {
        private final String s;
        private int i;

        private Json(String s) { this.s = s; }

        static Object parse(String s) {
            Json p = new Json(s);
            p.ws();
            Object v = p.value();
            p.ws();
            if (p.i != s.length()) throw new IllegalArgumentException("JSON 尾部有多余内容");
            return v;
        }

        private void ws() {
            while (i < s.length()) {
                char c = s.charAt(i);
                if (c == ' ' || c == '\n' || c == '\r' || c == '\t') i++;
                else break;
            }
        }

        private Object value() {
            ws();
            if (i >= s.length()) throw new IllegalArgumentException("JSON 意外结束");
            char c = s.charAt(i);
            if (c == '{') return object();
            if (c == '[') return array();
            if (c == '"') return string();
            if (s.startsWith("true", i)) { i += 4; return Boolean.TRUE; }
            if (s.startsWith("false", i)) { i += 5; return Boolean.FALSE; }
            if (s.startsWith("null", i)) { i += 4; return null; }
            return number();
        }

        private Map<String, Object> object() {
            Map<String, Object> out = new LinkedHashMap<String, Object>();
            i++;
            ws();
            if (i < s.length() && s.charAt(i) == '}') { i++; return out; }
            while (true) {
                ws();
                String k = string();
                ws();
                if (i >= s.length() || s.charAt(i) != ':') throw new IllegalArgumentException("JSON 对象缺少冒号");
                i++;
                out.put(k, value());
                ws();
                if (i >= s.length()) throw new IllegalArgumentException("JSON 对象意外结束");
                char c = s.charAt(i++);
                if (c == '}') return out;
                if (c != ',') throw new IllegalArgumentException("JSON 对象缺少逗号");
            }
        }

        private List<Object> array() {
            List<Object> out = new ArrayList<Object>();
            i++;
            ws();
            if (i < s.length() && s.charAt(i) == ']') { i++; return out; }
            while (true) {
                out.add(value());
                ws();
                if (i >= s.length()) throw new IllegalArgumentException("JSON 数组意外结束");
                char c = s.charAt(i++);
                if (c == ']') return out;
                if (c != ',') throw new IllegalArgumentException("JSON 数组缺少逗号");
            }
        }

        private String string() {
            if (i >= s.length() || s.charAt(i) != '"') throw new IllegalArgumentException("JSON 期望字符串");
            i++;
            StringBuilder b = new StringBuilder();
            while (i < s.length()) {
                char c = s.charAt(i++);
                if (c == '"') return b.toString();
                if (c != '\\') { b.append(c); continue; }
                if (i >= s.length()) throw new IllegalArgumentException("JSON 转义意外结束");
                char e = s.charAt(i++);
                switch (e) {
                    case '"': b.append('"'); break;
                    case '\\': b.append('\\'); break;
                    case '/': b.append('/'); break;
                    case 'b': b.append('\b'); break;
                    case 'f': b.append('\f'); break;
                    case 'n': b.append('\n'); break;
                    case 'r': b.append('\r'); break;
                    case 't': b.append('\t'); break;
                    case 'u':
                        if (i + 4 > s.length()) throw new IllegalArgumentException("JSON \\u 意外结束");
                        b.append((char) Integer.parseInt(s.substring(i, i + 4), 16));
                        i += 4;
                        break;
                    default: throw new IllegalArgumentException("JSON 非法转义：" + e);
                }
            }
            throw new IllegalArgumentException("JSON 字符串意外结束");
        }

        private Object number() {
            int start = i;
            if (i < s.length() && (s.charAt(i) == '-' || s.charAt(i) == '+')) i++;
            boolean f = false;
            while (i < s.length()) {
                char c = s.charAt(i);
                if (c >= '0' && c <= '9') { i++; continue; }
                if (c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-') { f = true; i++; continue; }
                break;
            }
            String text = s.substring(start, i);
            if (text.isEmpty()) throw new IllegalArgumentException("JSON 期望数字");
            if (!f) {
                try { return Long.valueOf(Long.parseLong(text)); } catch (NumberFormatException ignored) {}
            }
            return Double.valueOf(Double.parseDouble(text));
        }
    }
`

// javaProbeSource 是 gate/验收用的原始 JNA 探针：未知函数、非法 JSON、
// 参数不足都必须返回错误 JSON，随后反复调用并释放。
const javaProbeSource = `// 由 golang-anything 生成：JNA ABI 加载/错误映射/释放探针。
import com.sun.jna.Library;
import com.sun.jna.Native;
import com.sun.jna.Pointer;

public final class GolangAnythingAbiProbe {
    public interface GaLib extends Library {
        Pointer GoCall(String fn, String args);
        void GoFree(Pointer p);
    }

    public static void main(String[] args) {
        GaLib lib = Native.load(args[0], GaLib.class);
        String fn = args[1];
        int required = Integer.parseInt(args[2]);
        expectError(lib, "__golang_anything_missing__", "[]", "未知函数");
        expectError(lib, fn, "{not json", "非法 JSON");
        if (required > 0) expectError(lib, fn, "[]", "参数不足");
        for (int i = 0; i < 200; i++) raw(lib, "__golang_anything_missing__", "[]");
        System.out.println("abi ok");
    }

    private static String raw(GaLib lib, String fn, String payload) {
        Pointer p = lib.GoCall(fn, payload);
        if (p == null) throw new IllegalStateException("GoCall 返回 NULL");
        try {
            return p.getString(0, "UTF-8");
        } finally {
            lib.GoFree(p);
        }
    }

    private static void expectError(GaLib lib, String fn, String payload, String why) {
        String result = raw(lib, fn, payload);
        if (!result.contains("\"err\"")) {
            throw new IllegalStateException(why + "：期望错误，实际 " + result);
        }
    }
}
`

// ---------------------------------------------------------------------------
// Node ffi-napi

func nodeWrapperFiles(m model.Manifest) (map[string]string, error) {
	unit := strings.TrimPrefix(filepath.ToSlash(m.Unit), "/")
	if unit == "" {
		return nil, fmt.Errorf("TypeScript 单元没有路径，无法生成 Node wrapper")
	}
	esm, err := nodeModuleKind(m)
	if err != nil {
		return nil, err
	}
	text, err := nodeWrapperSource(m, esm)
	if err != nil {
		return nil, err
	}
	files := map[string]string{
		filepath.ToSlash(filepath.Join(WrapperDir, "node", unit)): text,
	}
	if esm {
		files[filepath.ToSlash(filepath.Join(WrapperDir, "node", "abi_probe.mjs"))] = nodeProbeSource
	} else {
		files[filepath.ToSlash(filepath.Join(WrapperDir, "node", "abi_probe.cjs"))] = nodeProbeSourceCJS
	}
	return files, nil
}

// NodeModuleKind 报告单元按 ESM 还是 CJS 运行，与 Node 的判定一致。
// enable 写出的开关块需要据此选择 import / require。
func NodeModuleKind(m model.Manifest) (esm bool, err error) {
	return nodeModuleKind(m)
}

// nodeModuleKind 按扩展名和最近的 package.json 决定 ESM/CJS，与 Node
// 实际运行该文件的规则一致。
func nodeModuleKind(m model.Manifest) (bool, error) {
	switch strings.ToLower(filepath.Ext(m.Unit)) {
	case ".mjs", ".mts":
		return true, nil
	case ".cjs", ".cts":
		return false, nil
	}
	dir := filepath.Dir(filepath.Join(m.SourceRoot, filepath.FromSlash(m.Unit)))
	root := filepath.Clean(m.SourceRoot)
	for {
		pkg := filepath.Join(dir, "package.json")
		if b, err := os.ReadFile(pkg); err == nil {
			var v struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(b, &v) == nil {
				return v.Type == "module", nil
			}
			return false, nil
		}
		if filepath.Clean(dir) == root || dir == filepath.Dir(dir) {
			break
		}
		dir = filepath.Dir(dir)
	}
	return false, nil
}

func nodeWrapperSource(m model.Manifest, esm bool) (string, error) {
	var b strings.Builder
	b.WriteString("// 由 golang-anything 生成：ffi-napi c-shared 回桥，保持 ")
	b.WriteString(m.Unit)
	b.WriteString(" 的调用点 API。\n")
	if esm {
		b.WriteString(nodeESMPrelude)
	} else {
		b.WriteString(nodeCJSPrelude)
	}
	b.WriteString(strings.ReplaceAll(nodeRuntime, "@LIB@", jsQuote(SharedLibName(m))))
	for _, fn := range m.Functions {
		if fn.Kept != "" || !bridgeable(fn) {
			continue
		}
		b.WriteString(nodeFunction(fn, esm))
	}
	if esm {
		var names []string
		for _, fn := range m.Functions {
			if fn.Kept == "" && bridgeable(fn) {
				names = append(names, fn.Name)
			}
		}
		fmt.Fprintf(&b, "\nexport default { %s };\n", strings.Join(names, ", "))
	} else {
		var names []string
		for _, fn := range m.Functions {
			if fn.Kept == "" && bridgeable(fn) {
				names = append(names, fn.Name)
			}
		}
		fmt.Fprintf(&b, "\nmodule.exports = { %s };\n", strings.Join(names, ", "))
	}
	return b.String(), nil
}

func nodeFunction(fn model.Func, esm bool) string {
	var b strings.Builder
	var params, args []string
	for _, p := range fn.Params {
		name := jsIdent(p.Name, "arg")
		switch {
		case p.HasDefault && p.Default != "":
			// 能脱离原始模块求值的默认表达式直接写进 wrapper：wrapper 是原
			// 模块的 drop-in 替换，调用点可能不传这些参数。
			params = append(params, name+" = "+p.Default)
		case p.HasDefault:
			// 依赖原始模块/导入绑定的默认表达式无法复制；记录在生成物里，
			// 调用方必须显式传参才能得到原实现的结果。
			fmt.Fprintf(&b, "// %s defaults to an expression that depends on the original module; pass it explicitly.\n", name)
			params = append(params, name)
		default:
			params = append(params, name)
		}
		args = append(args, name)
	}
	prefix := ""
	if esm {
		prefix = "export "
	}
	fmt.Fprintf(&b, "\n%sfunction %s(%s) {\n", prefix, jsIdent(fn.Name, "fn"), strings.Join(params, ", "))
	if len(fn.Results) == 0 {
		fmt.Fprintf(&b, "  __gaCall(%s, [%s]);\n", jsQuote(fn.Name), strings.Join(args, ", "))
	} else {
		fmt.Fprintf(&b, "  return __gaCall(%s, [%s]);\n", jsQuote(fn.Name), strings.Join(args, ", "))
	}
	b.WriteString("}\n")
	return b.String()
}

func jsIdent(name, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return fallback
	}
	var b strings.Builder
	for i, r := range name {
		ok := r == '_' || r == '$' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if i > 0 {
			ok = ok || (r >= '0' && r <= '9')
		}
		if !ok {
			return fallback
		}
		b.WriteRune(r)
	}
	switch name {
	case "await", "break", "case", "catch", "class", "const", "continue", "debugger",
		"default", "delete", "do", "else", "enum", "export", "extends", "false",
		"finally", "for", "function", "if", "import", "in", "instanceof", "new",
		"null", "return", "super", "switch", "this", "throw", "true", "try",
		"typeof", "var", "void", "while", "with", "yield", "let", "static",
		"implements", "interface", "package", "private", "protected", "public":
		return fallback
	}
	return b.String()
}

func jsQuote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return string(b)
}

const nodeESMPrelude = `
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import fs from 'node:fs';

const require = createRequire(import.meta.url);
const __gaHere = path.dirname(fileURLToPath(import.meta.url));
`

const nodeCJSPrelude = `
const path = require('node:path');
const fs = require('node:fs');

const __gaHere = __dirname;
`

const nodeRuntime = `
const __gaLibName = @LIB@;

function __gaLoadFfi() {
  const errors = [];
  for (const name of ['ffi-napi', '@2060.io/ffi-napi']) {
    try {
      return require(name);
    } catch (e) {
      errors.push(name + ': ' + (e && e.message ? e.message : String(e)));
    }
  }
  throw new Error('需要 ffi-napi：npm install ffi-napi（或 @2060.io/ffi-napi）；' + errors.join('；'));
}

function __gaLoadRef() {
  const errors = [];
  for (const name of ['ref-napi', '@2060.io/ref-napi']) {
    try {
      return require(name);
    } catch (e) {
      errors.push(name + ': ' + (e && e.message ? e.message : String(e)));
    }
  }
  throw new Error('需要 ref-napi：npm install ref-napi（或 @2060.io/ref-napi）；' + errors.join('；'));
}

function __gaFindLibrary() {
  const override = process.env.GOLANG_ANYTHING_LIB;
  if (override) return override;
  let dir = __gaHere;
  for (let i = 0; i < 8; i++) {
    const candidate = path.join(dir, __gaLibName);
    if (fs.existsSync(candidate)) return candidate;
    const parent = path.dirname(dir);
    if (parent === dir) break;
    dir = parent;
  }
  throw new Error('找不到 ' + __gaLibName + '；先运行 golang-anything build <port> --kind c-shared，或设置 GOLANG_ANYTHING_LIB');
}

const __gaRef = __gaLoadRef();
const __gaLib = __gaLoadFfi().Library(__gaFindLibrary(), {
  GoCall: ['pointer', ['string', 'string']],
  GoFree: ['void', ['pointer']],
});

function __gaEnc(v) {
  if (v === undefined || v === null) return null;
  if (typeof v === 'number') {
    if (Number.isNaN(v)) return {'$num': 'NaN'};
    if (v === Infinity) return {'$num': 'Infinity'};
    if (v === -Infinity) return {'$num': '-Infinity'};
    if (Object.is(v, -0)) return {'$num': '-0'};
    return v;
  }
  if (typeof v === 'bigint') return {'$repr': v.toString() + 'n'};
  if (typeof v === 'string' || typeof v === 'boolean') return v;
  if (typeof v === 'function' || typeof v === 'symbol') return {'$repr': String(v)};
  if (typeof Buffer !== 'undefined' && (Buffer.isBuffer(v) || v instanceof Uint8Array)) {
    return {'$bytes': Buffer.from(v).toString('base64')};
  }
  if (Array.isArray(v)) return v.map(__gaEnc);
  if (v instanceof Map) {
    const o = {};
    for (const [k, x] of v) o[String(k)] = __gaEnc(x);
    return o;
  }
  if (v instanceof Set) return {'$repr': String(v)};
  if (typeof v === 'object') {
    const o = {};
    for (const [k, x] of Object.entries(v)) o[k] = __gaEnc(x);
    return o;
  }
  return {'$repr': String(v)};
}

function __gaDec(v) {
  if (Array.isArray(v)) return v.map(__gaDec);
  if (v && typeof v === 'object') {
    const keys = Object.keys(v);
    if (keys.length === 1) {
      if ('$num' in v) {
        const s = v.$num;
        if (s === 'NaN') return NaN;
        if (s === 'Infinity') return Infinity;
        if (s === '-Infinity') return -Infinity;
        if (s === '-0') return -0;
      }
      if ('$bytes' in v) return Buffer.from(v.$bytes, 'base64');
      if ('$repr' in v) return v.$repr;
    }
    const o = {};
    for (const [k, x] of Object.entries(v)) o[k] = __gaDec(x);
    return o;
  }
  return v;
}

function __gaError(message) {
  const sep = message.indexOf(': ');
  const name = sep >= 0 ? message.slice(0, sep) : message;
  const rest = sep >= 0 ? message.slice(sep + 2) : message;
  const table = {Error, TypeError, RangeError, SyntaxError, EvalError, ReferenceError, URIError};
  const C = Object.prototype.hasOwnProperty.call(table, name) ? table[name] : Error;
  return new C(rest);
}

function __gaCall(fn, args) {
  const ptr = __gaLib.GoCall(fn, JSON.stringify(__gaEnc(args)));
  if (!ptr || __gaRef.isNull(ptr)) throw new Error('GoCall 返回 NULL：' + fn);
  let raw;
  try {
    raw = __gaRef.readCString(ptr, 0);
  } finally {
    __gaLib.GoFree(ptr);
  }
  const obj = JSON.parse(raw);
  if (obj && Object.prototype.hasOwnProperty.call(obj, 'err')) throw __gaError(obj.err);
  return __gaDec(obj.ok);
}
`

const nodeProbeSource = `// 由 golang-anything 生成：ffi-napi ABI 加载/错误映射/释放探针。
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const [libPath, fn, requiredText] = process.argv.slice(2);
const required = Number(requiredText);

function load(names) {
  const errors = [];
  for (const name of names) {
    try { return require(name); } catch (e) { errors.push(name + ': ' + (e && e.message ? e.message : String(e))); }
  }
  throw new Error(errors.join('; '));
}

const ffi = load(['ffi-napi', '@2060.io/ffi-napi']);
const ref = load(['ref-napi', '@2060.io/ref-napi']);
const lib = ffi.Library(libPath, {
  GoCall: ['pointer', ['string', 'string']],
  GoFree: ['void', ['pointer']],
});

function raw(name, payload) {
  const ptr = lib.GoCall(name, payload);
  if (!ptr || ref.isNull(ptr)) throw new Error('GoCall 返回 NULL');
  try {
    return ref.readCString(ptr, 0);
  } finally {
    lib.GoFree(ptr);
  }
}

function expectError(name, payload, why) {
  const result = raw(name, payload);
  if (!result.includes('"err"')) throw new Error(why + '：期望错误，实际 ' + result);
}

expectError('__golang_anything_missing__', '[]', '未知函数');
expectError(fn, '{not json', '非法 JSON');
if (required > 0) expectError(fn, '[]', '参数不足');
for (let i = 0; i < 200; i++) raw('__golang_anything_missing__', '[]');
console.log('abi ok');
`

const nodeProbeSourceCJS = `// 由 golang-anything 生成：ffi-napi ABI 加载/错误映射/释放探针。
const [libPath, fn, requiredText] = process.argv.slice(2);
const required = Number(requiredText);

function load(names) {
  const errors = [];
  for (const name of names) {
    try { return require(name); } catch (e) { errors.push(name + ': ' + (e && e.message ? e.message : String(e))); }
  }
  throw new Error(errors.join('; '));
}

const ffi = load(['ffi-napi', '@2060.io/ffi-napi']);
const ref = load(['ref-napi', '@2060.io/ref-napi']);
const lib = ffi.Library(libPath, {
  GoCall: ['pointer', ['string', 'string']],
  GoFree: ['void', ['pointer']],
});

function raw(name, payload) {
  const ptr = lib.GoCall(name, payload);
  if (!ptr || ref.isNull(ptr)) throw new Error('GoCall 返回 NULL');
  try {
    return ref.readCString(ptr, 0);
  } finally {
    lib.GoFree(ptr);
  }
}

function expectError(name, payload, why) {
  const result = raw(name, payload);
  if (!result.includes('"err"')) throw new Error(why + '：期望错误，实际 ' + result);
}

expectError('__golang_anything_missing__', '[]', '未知函数');
expectError(fn, '{not json', '非法 JSON');
if (required > 0) expectError(fn, '[]', '参数不足');
for (let i = 0; i < 200; i++) raw('__golang_anything_missing__', '[]');
console.log('abi ok');
`
