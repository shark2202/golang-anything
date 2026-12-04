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
	case model.Csharp:
		return csharpWrapperFiles(m)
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
	files := map[string]string{
		rel: javaWrapperSource(m, pkg, class),
		filepath.ToSlash(filepath.Join(WrapperDir, "java", "GolangAnythingAbiProbe.java")): javaProbeSource,
	}
	mainKept := false
	if declared, ok := javaClassFor(m, class); ok && declared.Kept != "" {
		mainKept = true
	}
	for _, declared := range m.Classes {
		if mainKept {
			break
		}
		if declared.Kind != "enum" || declared.Name == class {
			continue
		}
		if ok, _ := declared.Bridgeable(); !ok {
			continue
		}
		path := filepath.ToSlash(filepath.Join(WrapperDir, "java"))
		if pkg != "" {
			path = filepath.ToSlash(filepath.Join(path, strings.ReplaceAll(pkg, ".", "/")))
		}
		path = filepath.ToSlash(filepath.Join(path, declared.Name+".java"))
		files[path] = javaEnumSource(pkg, declared)
	}
	return files, nil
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
	if declared, ok := javaClassFor(m, class); ok && declared.Kind == "enum" {
		if bridge, _ := declared.Bridgeable(); bridge {
			return javaEnumSource(pkg, declared)
		}
	}
	if declared, ok := javaClassFor(m, class); ok && declared.Kept != "" {
		// 类保留在 Java 时不要用一个空壳替换它：把原始源文件原样放进
		// wrapper，调用点继续运行原实现，manifest 的 kept 说明原因。
		if src, err := os.ReadFile(filepath.Join(m.Root, filepath.FromSlash(m.Unit))); err == nil {
			return string(src)
		}
	}
	var b strings.Builder
	b.WriteString("// 由 golang-anything 生成：JNA c-shared 回桥，保持 ")
	b.WriteString(m.Module)
	b.WriteString(" 的调用点 API。\n")
	if pkg != "" {
		fmt.Fprintf(&b, "package %s;\n\n", pkg)
	}
	b.WriteString(javaPrelude)
	runtime := strings.ReplaceAll(strings.ReplaceAll(javaRuntime, "@CLASS@", class), "@LIB@", javaQuote(SharedLibName(m)))
	// 当这个类同时生成实例成员时，javaClassMembers 会写出原类自己的
	// 构造器；工具类的私有构造器会与它冲突，先去掉。
	classMembers := ""
	if declared, ok := javaClassFor(m, class); ok && declared.Kind != "enum" {
		if bridge, _ := declared.Bridgeable(); bridge {
			classMembers = javaClassMembers(declared)
			runtime = strings.Replace(runtime, "\n    private "+class+"() {}", "", 1)
		}
	}
	b.WriteString(runtime)
	for _, fn := range m.Functions {
		if fn.Kept != "" || !bridgeable(fn) {
			continue
		}
		b.WriteString(javaMethod(fn))
	}
	b.WriteString(classMembers)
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
	var args []string
	for _, p := range fn.Params {
		arg := javaArgExpr(p)
		if isCallbackType(p.Type) {
			arg = "callbackRef(" + arg + ")"
		}
		args = append(args, arg)
	}
	fmt.Fprintf(&b, "\n    @SuppressWarnings(\"unchecked\")\n    public static %s %s(%s) {\n", javaReturnType(fn), javaIdent(fn.Name, "fn"), strings.Join(params, ", "))
	switch {
	case fn.Generator:
		fmt.Fprintf(&b, "        java.util.Iterator<Object> __it = iterator(%s, new Object[]{%s});\n", javaQuote(fn.Name), strings.Join(args, ", "))
		elem := javaBoxed(typeElem(fn.Results[0]))
		switch fn.Results[0].Host {
		case "Iterable":
			fmt.Fprintf(&b, "        return (java.lang.Iterable<%s>)(java.lang.Iterable<?>) new java.lang.Iterable<Object>() {\n            public java.util.Iterator<Object> iterator() { return __it; }\n        };\n", elem)
		case "Stream":
			fmt.Fprintf(&b, "        return (java.util.stream.Stream<%s>)(java.util.stream.Stream<?>) java.util.stream.StreamSupport.stream(\n            java.util.Spliterators.spliteratorUnknownSize(__it, 0), false);\n", elem)
		default:
			fmt.Fprintf(&b, "        return (java.util.Iterator<%s>)(java.util.Iterator<?>) __it;\n", elem)
		}
		b.WriteString("    }\n")
		return b.String()
	case fn.Async:
		fmt.Fprintf(&b, "        java.util.concurrent.CompletableFuture<Object> __f = callAsync(%s, new Object[]{%s});\n", javaQuote(fn.Name), strings.Join(args, ", "))
		switch len(fn.Results) {
		case 0:
			b.WriteString("        return (java.util.concurrent.CompletableFuture<Void>)(java.util.concurrent.CompletableFuture<?>) __f.thenApply(v -> null);\n")
		case 1:
			fmt.Fprintf(&b, "        return (java.util.concurrent.CompletableFuture<%s>)(java.util.concurrent.CompletableFuture<?>) __f.thenApply(v -> %s);\n", javaBoxed(fn.Results[0]), javaConvert("v", fn.Results[0]))
		default:
			b.WriteString("        return (java.util.concurrent.CompletableFuture<Object>)(java.util.concurrent.CompletableFuture<?>) __f;\n")
		}
		b.WriteString("    }\n")
		return b.String()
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
	if fn.Generator && len(fn.Results) == 1 {
		elem := javaBoxed(typeElem(fn.Results[0]))
		switch fn.Results[0].Host {
		case "Iterable":
			return "java.lang.Iterable<" + elem + ">"
		case "Stream":
			return "java.util.stream.Stream<" + elem + ">"
		default:
			return "java.util.Iterator<" + elem + ">"
		}
	}
	if fn.Async {
		if len(fn.Results) == 0 {
			return "java.util.concurrent.CompletableFuture<Void>"
		}
		if len(fn.Results) == 1 {
			return "java.util.concurrent.CompletableFuture<" + javaBoxed(fn.Results[0]) + ">"
		}
		return "java.util.concurrent.CompletableFuture<Object>"
	}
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
		elem := typeElem(t)
		if t.Host != "" {
			elem.Host = t.Host
		}
		if elem.Kind == model.Callback {
			return javaCallbackType(elem)
		}
		return javaBoxed(elem)
	case model.Callback:
		return javaCallbackType(t)
	case model.Stream:
		return "java.util.Iterator<" + javaBoxed(typeElem(t)) + ">"
	case model.Named, model.EnumRef:
		return t.Named
	case model.Any:
		return "Object"
	}
	return "Object"
}

// javaCallbackType 按源语言的功能接口拼写生成方法参数类型。回桥运行时
// 用反射找唯一抽象方法，因此这里必须保留原接口，不能退化成 Object。
func javaCallbackType(t model.Type) string {
	sig := t.CallbackSignature()
	box := func(i int) string {
		if i < len(sig.Params) {
			return javaBoxed(sig.Params[i])
		}
		return "Object"
	}
	result := "Object"
	if len(sig.Results) > 0 {
		result = javaBoxed(sig.Results[0])
	}
	switch t.Host {
	case "Function":
		return "java.util.function.Function<" + box(0) + ", " + result + ">"
	case "BiFunction":
		return "java.util.function.BiFunction<" + box(0) + ", " + box(1) + ", " + result + ">"
	case "Consumer":
		return "java.util.function.Consumer<" + box(0) + ">"
	case "BiConsumer":
		return "java.util.function.BiConsumer<" + box(0) + ", " + box(1) + ">"
	case "Supplier":
		return "java.util.function.Supplier<" + result + ">"
	case "Predicate":
		return "java.util.function.Predicate<" + box(0) + ">"
	case "BiPredicate":
		return "java.util.function.BiPredicate<" + box(0) + ", " + box(1) + ">"
	case "UnaryOperator":
		return "java.util.function.UnaryOperator<" + box(0) + ">"
	case "BinaryOperator":
		return "java.util.function.BinaryOperator<" + box(0) + ">"
	case "Runnable":
		return "java.lang.Runnable"
	case "Callable":
		return "java.util.concurrent.Callable<" + result + ">"
	case "Comparator":
		return "java.util.Comparator<" + box(0) + ">"
	}
	switch len(sig.Params) {
	case 0:
		return "java.util.function.Supplier<" + result + ">"
	case 1:
		return "java.util.function.Function<" + box(0) + ", " + result + ">"
	case 2:
		return "java.util.function.BiFunction<" + box(0) + ", " + box(1) + ", " + result + ">"
	}
	return "Object"
}

// isCallbackType 报告参数是否是可调用函数（含 Optional 包装）。
func isCallbackType(t model.Type) bool {
	switch t.Kind {
	case model.Callback:
		return true
	case model.Optional:
		return isCallbackType(typeElem(t))
	}
	return false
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
	case model.Named, model.EnumRef:
		return t.Named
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
	case model.Named:
		return t.Named + ".fromHandle(((Number) cast(" + expr + ", \"any\")).longValue())"
	case model.EnumRef:
		return t.Named + ".fromWire(String.valueOf(cast(" + expr + ", \"string\")))"
	case model.List:
		return "(java.util.List) cast(" + expr + ", \"any\")"
	case model.Map:
		return "(java.util.Map) cast(" + expr + ", \"any\")"
	case model.Optional:
		return "java.util.Optional.ofNullable(cast(" + expr + ", \"any\"))"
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
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Modifier;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Base64;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CompletableFuture;

`

// javaRuntime 是每个 wrapper 共用的 JNA 加载、JSON wire 和错误映射。
// @CLASS@ 与 @LIB@ 由生成器替换。
const javaRuntime = `public final class @CLASS@ {
    private @CLASS@() {}

    public interface GaLib extends Library {
        // 参数走 UTF-8 字节：JNA 的 String 映射用平台默认编码，JDK 17 在
        // POSIX locale 下是 ASCII，非 ASCII 字符串会被替换成 '?'。
        Pointer GoCall(byte[] fn, byte[] args);
        Pointer GoResume(byte[] token, byte[] result);
        Pointer GoCancel(byte[] token);
        Pointer GoAsyncStart(byte[] fn, byte[] args);
        Pointer GoAsyncPoll(byte[] id, int waitMs);
        Pointer GoAsyncCancel(byte[] id);
        Pointer GoIterStart(byte[] fn, byte[] args);
        Pointer GoIterNext(byte[] id);
        Pointer GoIterClose(byte[] id);
        void GoFree(Pointer p);
    }

    // 末尾补 0：C 侧的 GoCall 用 C.GoString（读到 NUL 为止），JNA 的
    // byte[] 映射不像 String 那样自动加终止符。
    private static byte[] utf8(String s) {
        byte[] b = s.getBytes(StandardCharsets.UTF_8);
        return java.util.Arrays.copyOf(b, b.length + 1);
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

    private static String raw(Pointer p, String what) {
        if (p == null) throw new IllegalStateException(what + " 返回 NULL");
        try {
            return p.getString(0, "UTF-8");
        } finally {
            lib().GoFree(p);
        }
    }

    private static Map<?, ?> segment(Pointer p, String what) {
        Object parsed = Json.parse(raw(p, what));
        if (!(parsed instanceof Map)) throw new IllegalStateException(what + " 返回了非对象 JSON");
        return (Map<?, ?>) parsed;
    }

    private static Object call(String fn, Object[] args) {
        StringBuilder b = new StringBuilder();
        write(b, Arrays.asList(args));
        Map<?, ?> obj = segment(lib().GoCall(utf8(fn), utf8(b.toString())), "GoCall");
        obj = drive(obj);
        if (obj.containsKey("err")) throw error(String.valueOf(obj.get("err")));
        return markers(obj.get("ok"));
    }

    private static Map<?, ?> drive(Map<?, ?> obj) {
        while (obj.containsKey("call")) {
            Object call = obj.get("call");
            if (!(call instanceof Map)) throw new IllegalStateException("回调请求不是对象");
            String reply = runCallback((Map<?, ?>) call);
            obj = segment(lib().GoResume(utf8(String.valueOf(((Map<?, ?>) call).get("token"))), utf8(reply)), "GoResume");
        }
        return obj;
    }

    private static String replyOk(Object value) {
        StringBuilder b = new StringBuilder();
        b.append("{\"ok\":");
        write(b, value);
        b.append('}');
        return b.toString();
    }

    private static String replyError(Throwable e) {
        String name = e.getClass().getSimpleName();
        String message = e.getMessage() == null ? "" : e.getMessage();
        StringBuilder b = new StringBuilder();
        b.append("{\"err\":");
        quote(b, name + ": " + message);
        b.append('}');
        return b.toString();
    }

    private static String runCallback(Map<?, ?> call) {
        String handle = String.valueOf(call.get("handle"));
        Object target = callbacks.get(handle);
        if (target == null) {
            StringBuilder b = new StringBuilder();
            b.append("{\"err\":");
            quote(b, "ReferenceError: 回调句柄 " + handle + " 不存在");
            b.append('}');
            return b.toString();
        }
        try {
            Method method = sam(target.getClass());
            Object[] argv = new Object[method.getParameterCount()];
            List<?> encoded = (List<?>) call.get("args");
            Class<?>[] types = method.getParameterTypes();
            for (int i = 0; i < argv.length; i++) {
                Object rawValue = i < encoded.size() ? markers(encoded.get(i)) : null;
                argv[i] = coerce(rawValue, types[i]);
            }
            method.setAccessible(true);
            Object result = method.invoke(target, argv);
            return replyOk(method.getReturnType() == Void.TYPE ? null : result);
        } catch (InvocationTargetException e) {
            return replyError(e.getCause() == null ? e : e.getCause());
        } catch (Throwable e) {
            return replyError(e);
        }
    }

    private static final Map<String, Object> callbacks = new LinkedHashMap<String, Object>();
    private static int callbackSeq = 0;

    private static String registerCallback(Object value) {
        for (Map.Entry<String, Object> e : callbacks.entrySet()) {
            if (e.getValue() == value) return e.getKey();
        }
        String handle = "cb" + (++callbackSeq);
        callbacks.put(handle, value);
        return handle;
    }

    private static Map<String, Object> callbackRef(Object value) {
        Map<String, Object> marker = new LinkedHashMap<String, Object>();
        marker.put("$callback", registerCallback(value));
        return marker;
    }

    private static Method sam(Class<?> type) {
        // Lambda 和 java.lang.reflect.Proxy 都会把接口的 default 方法
        // 具体化，按类本身找会看到多个“抽象”方法；先看它实现的接口。
        for (Class<?> iface : type.getInterfaces()) {
            Method m = samOfInterface(iface);
            if (m != null) return m;
        }
        if (type.isInterface()) {
            Method m = samOfInterface(type);
            if (m != null) return m;
        }
        Method best = null;
        for (Method m : type.getMethods()) {
            int mod = m.getModifiers();
            if (Modifier.isStatic(mod) || m.isDefault() || m.isBridge() || m.isSynthetic()) continue;
            if (m.getDeclaringClass() == Object.class) continue;
            if (isObjectMethod(m)) continue;
            if (best != null) throw new IllegalArgumentException(type.getName() + " 有多个抽象方法，无法作为回调");
            best = m;
        }
        if (best == null) throw new IllegalArgumentException(type.getName() + " 没有抽象方法，无法作为回调");
        return best;
    }

    private static Method samOfInterface(Class<?> iface) {
        Method best = null;
        for (Method m : iface.getMethods()) {
            int mod = m.getModifiers();
            if (!Modifier.isAbstract(mod) || Modifier.isStatic(mod) || m.isDefault() || m.isBridge() || m.isSynthetic()) continue;
            if (isObjectMethod(m)) continue;
            if (best != null) return null; // 不是单一抽象方法接口
            best = m;
        }
        return best;
    }

    private static boolean isObjectMethod(Method m) {
        String name = m.getName();
        return (name.equals("equals") && m.getParameterCount() == 1) ||
               (name.equals("hashCode") && m.getParameterCount() == 0) ||
               (name.equals("toString") && m.getParameterCount() == 0);
    }

    private static boolean isFunctional(Object v) {
        if (v == null || v instanceof String || v instanceof Number || v instanceof Boolean ||
            v instanceof byte[] || v instanceof List || v instanceof Map || v instanceof Character) {
            return false;
        }
        try {
            Method m = sam(v.getClass());
            return m != null;
        } catch (Throwable e) {
            return false;
        }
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
        try {
            java.lang.reflect.Method hm = v.getClass().getMethod("gaHandle");
            if (hm.getReturnType() == long.class) {
                b.append("{\"$handle\":");
                b.append(((Number) hm.invoke(v)).longValue());
                b.append(",\"$class\":");
                quote(b, String.valueOf(v.getClass().getSimpleName()));
                b.append('}');
                return;
            }
        } catch (Throwable ignored) {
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
        if (isFunctional(v)) {
            b.append("{\"$callback\":");
            quote(b, registerCallback(v));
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
            if (m.containsKey("$handle")) {
                return Long.valueOf(((Number) m.get("$handle")).longValue());
            }
            if (m.containsKey("$enum")) {
                Object e = m.get("$enum");
                if (e instanceof Map) return String.valueOf(((Map<?, ?>) e).get("member"));
                return String.valueOf(e);
            }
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

    private static Object coerce(Object v, Class<?> t) {
        if (v == null) {
            if (!t.isPrimitive()) return null;
            if (t == boolean.class) return Boolean.FALSE;
            if (t == char.class) return Character.valueOf('\0');
            return Integer.valueOf(0);
        }
        if (t == Object.class || t.isInstance(v)) return v;
        if (t == String.class) return String.valueOf(v);
        if (t == int.class || t == Integer.class) return Integer.valueOf(((Number) v).intValue());
        if (t == long.class || t == Long.class) return Long.valueOf(((Number) v).longValue());
        if (t == short.class || t == Short.class) return Short.valueOf(((Number) v).shortValue());
        if (t == byte.class || t == Byte.class) return Byte.valueOf(((Number) v).byteValue());
        if (t == double.class || t == Double.class) return Double.valueOf(((Number) v).doubleValue());
        if (t == float.class || t == Float.class) return Float.valueOf(((Number) v).floatValue());
        if (t == boolean.class || t == Boolean.class) return Boolean.valueOf(((Boolean) v).booleanValue());
        if (t == char.class || t == Character.class) return Character.valueOf(String.valueOf(v).charAt(0));
        if (t == byte[].class) {
            if (v instanceof byte[]) return v;
            if (v instanceof String) return ((String) v).getBytes(StandardCharsets.UTF_8);
            return new byte[0];
        }
        return v;
    }

    private static Object gaEnum(String type, String member, Object value) {
        Map<String, Object> inner = new LinkedHashMap<String, Object>();
        inner.put("type", type);
        inner.put("member", member);
        inner.put("value", value);
        Map<String, Object> out = new LinkedHashMap<String, Object>();
        out.put("$enum", inner);
        return out;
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

    private static CompletableFuture<Object> callAsync(String fn, Object[] args) {
        StringBuilder b = new StringBuilder();
        write(b, Arrays.asList(args));
        Map<?, ?> started = segment(lib().GoAsyncStart(utf8(fn), utf8(b.toString())), "GoAsyncStart");
        if (started.containsKey("err")) throw error(String.valueOf(started.get("err")));
        final String id = String.valueOf(started.get("task"));
        final GaFuture future = new GaFuture(id);
        Thread worker = new Thread(new Runnable() {
            @Override
            public void run() {
                long timeout = 0;
                try {
                    String env = System.getenv("GOLANG_ANYTHING_TIMEOUT_MS");
                    if (env != null && !env.isEmpty()) timeout = Long.parseLong(env);
                } catch (NumberFormatException ignored) {
                }
                long startedAt = System.currentTimeMillis();
                try {
                    while (true) {
                        if (future.cancelled) {
                            future.completeExceptionally(new java.util.concurrent.CancellationException("golang-anything: 调用已取消"));
                            return;
                        }
                        if (timeout > 0 && System.currentTimeMillis() - startedAt > timeout) {
                            safeCancel(id);
                            future.completeExceptionally(new java.util.concurrent.TimeoutException("golang-anything: 调用超时（" + timeout + " ms）"));
                            return;
                        }
                        Map<?, ?> obj = segment(lib().GoAsyncPoll(utf8(id), 25), "GoAsyncPoll");
                        if (obj.containsKey("pending")) continue;
                        obj = drive(obj);
                        if (obj.containsKey("err")) {
                            future.completeExceptionally(error(String.valueOf(obj.get("err"))));
                            return;
                        }
                        future.complete(markers(obj.get("ok")));
                        return;
                    }
                } catch (Throwable e) {
                    future.completeExceptionally(e);
                }
            }
        }, "golang-anything-async");
        worker.setDaemon(true);
        worker.start();
        return future;
    }

    private static void safeCancel(String id) {
        try {
            lib().GoAsyncCancel(utf8(id));
        } catch (Throwable ignored) {
        }
    }

    private static final class GaFuture extends CompletableFuture<Object> {
        private final String id;
        volatile boolean cancelled;

        GaFuture(String id) {
            this.id = id;
        }

        @Override
        public boolean cancel(boolean mayInterruptIfRunning) {
            cancelled = true;
            safeCancel(id);
            return super.cancel(mayInterruptIfRunning);
        }
    }

    private static java.util.Iterator<Object> iterator(String fn, Object[] args) {
        StringBuilder b = new StringBuilder();
        write(b, Arrays.asList(args));
        Map<?, ?> obj = drive(segment(lib().GoIterStart(utf8(fn), utf8(b.toString())), "GoIterStart"));
        if (obj.containsKey("err")) throw error(String.valueOf(obj.get("err")));
        Object value = markers(obj.get("ok"));
        if (!(value instanceof Map) || !((Map<?, ?>) value).containsKey("$iter")) {
            throw new IllegalStateException("GoIterStart 没有返回迭代器句柄");
        }
        return new GaIterator(String.valueOf(((Map<?, ?>) value).get("$iter")));
    }

    private static final class GaIterator implements java.util.Iterator<Object>, AutoCloseable {
        private final String id;
        private boolean closed;
        private boolean has;
        private Object next;

        GaIterator(String id) {
            this.id = id;
        }

        private void pull() {
            if (closed) {
                has = false;
                return;
            }
            Map<?, ?> obj = drive(segment(lib().GoIterNext(utf8(id)), "GoIterNext"));
            if (obj.containsKey("err")) throw error(String.valueOf(obj.get("err")));
            if (obj.containsKey("done")) {
                close();
                has = false;
                return;
            }
            next = markers(obj.get("ok"));
            has = true;
        }

        @Override
        public boolean hasNext() {
            if (!has) pull();
            return has;
        }

        @Override
        public Object next() {
            if (!hasNext()) throw new java.util.NoSuchElementException();
            has = false;
            return next;
        }

        @Override
        public void close() {
            if (!closed) {
                closed = true;
                try {
                    lib().GoIterClose(utf8(id));
                } catch (Throwable ignored) {
                }
            }
        }

        @Override
        protected void finalize() throws Throwable {
            try {
                close();
            } finally {
                super.finalize();
            }
        }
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
	for _, class := range m.Classes {
		if ok, _ := class.Bridgeable(); ok {
			b.WriteString(nodeClassSource(class, esm))
			continue
		}
		b.WriteString(nodeKeptClassSource(class, esm))
	}
	for _, fn := range m.Functions {
		if fn.Kept != "" || !bridgeable(fn) {
			continue
		}
		b.WriteString(nodeFunction(fn, esm))
	}
	var names []string
	for _, class := range m.Classes {
		names = append(names, class.Name)
	}
	for _, fn := range m.Functions {
		if fn.Kept == "" && bridgeable(fn) {
			names = append(names, fn.Name)
		}
	}
	if esm {
		fmt.Fprintf(&b, "\nexport default { %s };\n", strings.Join(names, ", "))
	} else {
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
	switch {
	case fn.Generator:
		fmt.Fprintf(&b, "  return __gaGenerator(%s, [%s]);\n", jsQuote(fn.Name), strings.Join(args, ", "))
	case fn.Async:
		fmt.Fprintf(&b, "  return __gaCallAsync(%s, [%s]);\n", jsQuote(fn.Name), strings.Join(args, ", "))
	case len(fn.Results) == 0:
		fmt.Fprintf(&b, "  __gaCall(%s, [%s]);\n", jsQuote(fn.Name), strings.Join(args, ", "))
	default:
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
  GoResume: ['pointer', ['string', 'string']],
  GoCancel: ['pointer', ['string']],
  GoAsyncStart: ['pointer', ['string', 'string']],
  GoAsyncPoll: ['pointer', ['string', 'int']],
  GoAsyncCancel: ['pointer', ['string']],
  GoIterStart: ['pointer', ['string', 'string']],
  GoIterNext: ['pointer', ['string']],
  GoIterClose: ['pointer', ['string']],
  GoFree: ['void', ['pointer']],
});

let __gaCallbackSeq = 0;
const __gaCallbacks = new Map();

const __gaHandleSym = Symbol('gaHandle');
const __gaClassSym = Symbol('gaClass');
const __gaFinalSym = Symbol('gaFinal');
const __gaClassCtors = Object.create(null);
const __gaProxyCache = typeof WeakRef !== 'undefined' ? new Map() : null;
const __gaFinalizer = typeof FinalizationRegistry !== 'undefined'
  ? new FinalizationRegistry((handle) => { try { __gaReleaseHandle(handle); } catch (e) {} })
  : null;

function __gaCallRaw(fn, args) {
  const obj = __gaDrive(__gaSegment(__gaLib.GoCall(fn, JSON.stringify(__gaEnc(args))), fn));
  return obj.ok;
}

function __gaNew(cls, args) {
  const marker = __gaCallRaw('__ga_new', [cls, ...args]);
  if (!marker || typeof marker !== 'object' || marker.$handle === undefined) {
    throw new Error('__ga_new 没有返回 $handle');
  }
  return marker.$handle;
}

function __gaMethod(handle, name, args) { return __gaCall('__ga_method', [handle, name, ...args]); }
function __gaGet(handle, name) { return __gaCall('__ga_get', [handle, name]); }
function __gaSet(handle, name, value) { return __gaCall('__ga_set', [handle, name, value]); }

function __gaReleaseHandle(handle) {
  try { __gaCall('__ga_release', [handle]); } catch (e) {}
}

function __gaStats() { return __gaCall('__ga_stats', []); }

function __gaTrack(obj) {
  if (!__gaFinalizer) return;
  const token = {};
  obj[__gaFinalSym] = token;
  __gaFinalizer.register(obj, obj[__gaHandleSym], token);
}

function __gaDispose(obj) {
  const handle = obj[__gaHandleSym];
  if (!handle) return;
  if (__gaFinalizer && obj[__gaFinalSym]) {
    __gaFinalizer.unregister(obj[__gaFinalSym]);
    obj[__gaFinalSym] = undefined;
  }
  obj[__gaHandleSym] = 0;
  __gaReleaseHandle(handle);
}

function __gaWrap(marker) {
  const handle = marker.$handle;
  const cls = marker.$class;
  if (__gaProxyCache) {
    const ref = __gaProxyCache.get(handle);
    if (ref) {
      const existing = ref.deref();
      if (existing) return existing;
    }
  }
  const ctor = __gaClassCtors[cls];
  if (!ctor) throw new Error('未知回桥类 ' + cls);
  const obj = ctor.__gaFrom(handle);
  if (__gaProxyCache) __gaProxyCache.set(handle, new WeakRef(obj));
  __gaTrack(obj);
  return obj;
}

function __gaRegister(fn) {
  if (fn.__gaHandle) {
    __gaCallbacks.set(fn.__gaHandle, fn);
    return fn.__gaHandle;
  }
  for (const [key, value] of __gaCallbacks) {
    if (value === fn) return key;
  }
  const handle = 'cb' + (++__gaCallbackSeq);
  __gaCallbacks.set(handle, fn);
  try { fn.__gaHandle = handle; } catch (e) {}
  return handle;
}

function __gaRead(ptr, what) {
  if (!ptr || __gaRef.isNull(ptr)) throw new Error('GoCall 返回 NULL：' + what);
  try {
    return __gaRef.readCString(ptr, 0);
  } finally {
    __gaLib.GoFree(ptr);
  }
}

function __gaSegment(ptr, what) {
  return JSON.parse(__gaRead(ptr, what));
}

function __gaRunCallback(call) {
  const fn = __gaCallbacks.get(call.handle);
  if (typeof fn !== 'function') {
    return JSON.stringify({err: 'ReferenceError: 回调句柄 ' + String(call.handle) + ' 不存在'});
  }
  try {
    const args = (call.args || []).map(__gaDec);
    return JSON.stringify({ok: __gaEnc(fn(...args))});
  } catch (e) {
    const name = e && e.constructor && e.constructor.name ? e.constructor.name : 'Error';
    const message = e && e.message !== undefined ? e.message : String(e);
    return JSON.stringify({err: name + ': ' + message});
  }
}

function __gaDrive(obj) {
  while (obj && typeof obj === 'object' && obj.call) {
    const call = obj.call;
    obj = __gaSegment(__gaLib.GoResume(call.token, __gaRunCallback(call)), 'GoResume');
  }
  if (obj && typeof obj === 'object' && Object.prototype.hasOwnProperty.call(obj, 'err')) {
    throw __gaError(obj.err);
  }
  return obj;
}

function __gaEnc(v) {
  if (typeof v === 'function') return {'$callback': __gaRegister(v)};
  if (v && typeof v === 'object' && v[__gaHandleSym]) {
    return {'$handle': v[__gaHandleSym], '$class': v[__gaClassSym]};
  }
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
    if ('$handle' in v) return __gaWrap(v);
    if ('$enum' in v) {
      const e = v.$enum;
      return e && typeof e === 'object' ? e.value : e;
    }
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
  const obj = __gaDrive(__gaSegment(__gaLib.GoCall(fn, JSON.stringify(__gaEnc(args))), fn));
  return __gaDec(obj.ok);
}

function __gaCallAsync(fn, args) {
  const started = __gaSegment(__gaLib.GoAsyncStart(fn, JSON.stringify(__gaEnc(args))), fn);
  if (started && started.err) throw __gaError(started.err);
  const id = started.task;
  let cancelled = false;
  const timeoutMs = Number(process.env.GOLANG_ANYTHING_TIMEOUT_MS || 0);
  const deadline = timeoutMs > 0 ? Date.now() + timeoutMs : 0;
  const promise = (async () => {
    while (true) {
      if (cancelled) throw Object.assign(new Error('golang-anything: 调用已取消'), {name: 'AbortError'});
      if (deadline && Date.now() > deadline) {
        __gaLib.GoAsyncCancel(id);
        throw new Error('golang-anything: 调用超时（' + timeoutMs + ' ms）');
      }
      const obj = __gaSegment(__gaLib.GoAsyncPoll(id, 25), 'GoAsyncPoll');
      if (obj.pending) {
        await new Promise((resolve) => setTimeout(resolve, 0));
        continue;
      }
      const final = __gaDrive(obj);
      if (final.done) throw new Error('GoAsyncPoll 返回了生成器结束标记');
      return __gaDec(final.ok);
    }
  })();
  promise.cancel = () => { cancelled = true; __gaLib.GoAsyncCancel(id); };
  return promise;
}

function __gaGenerator(fn, args) {
  const started = __gaDrive(__gaSegment(__gaLib.GoIterStart(fn, JSON.stringify(__gaEnc(args))), fn));
  const value = __gaDec(started.ok);
  if (!value || typeof value !== 'object' || !('$iter' in value)) {
    throw new Error('GoIterStart 没有返回迭代器句柄');
  }
  const id = value.$iter;
  let closed = false;
  const close = () => {
    if (!closed) {
      closed = true;
      try { __gaLib.GoIterClose(id); } catch (e) {}
    }
  };
  const iterator = {
    next() {
      if (closed) return {done: true, value: undefined};
      const obj = __gaDrive(__gaSegment(__gaLib.GoIterNext(id), 'GoIterNext'));
      if (obj.done) { close(); return {done: true, value: undefined}; }
      return {done: false, value: __gaDec(obj.ok)};
    },
    return(value) { close(); return {done: true, value}; },
    throw(error) { close(); throw error; },
    close,
    [Symbol.iterator]() { return this; },
  };
  return iterator;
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
