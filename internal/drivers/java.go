package drivers

// JavaRecord 是 Java 的录制驱动。argv：全限定类名、输入用例、
// 参数为全限定类名、输入用例、输出用例。它通过反射调用 public static 方法，因此一个模板即可服务
// 每个单元。用例文件给出方法名和参数。
const JavaRecord = `// 由 golang-anything 生成。为 record 运行原始类。
import java.io.*;
import java.lang.reflect.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.util.*;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.stream.Stream;

public final class RecordDriver {
    public static void main(String[] args) throws Exception {
        if (args.length > 0 && args[0].equals("--bench")) {
            bench(args[1], args[2], Long.parseLong(args[3]));
            return;
        }
        Class<?> cls = Class.forName(args[0]);
        List<String> lines = Files.readAllLines(Paths.get(args[1]), StandardCharsets.UTF_8);
        Path outPath = Paths.get(args[2]).toAbsolutePath();
        if (outPath.getParent() != null) Files.createDirectories(outPath.getParent());
        try (BufferedWriter w = Files.newBufferedWriter(outPath, StandardCharsets.UTF_8)) {
            for (String line : lines) {
                line = line.trim();
                if (line.isEmpty()) continue;
                @SuppressWarnings("unchecked")
                Map<String, Object> call = (Map<String, Object>) Json.parse(line);
                String fn = (String) call.get("fn");
                @SuppressWarnings("unchecked")
                List<Object> raw = (List<Object>) call.get("args");
                if (raw == null) raw = new ArrayList<Object>();
                Map<String, Object> out = new LinkedHashMap<String, Object>();
                out.put("fn", fn);
                out.put("args", raw);
                Map<String, List<Map<String, Object>>> traces = new LinkedHashMap<String, List<Map<String, Object>>>();
                try {
                    Method m = find(cls, fn, raw.size());
                    Type[] types = m.getGenericParameterTypes();
                    Object[] conv = new Object[raw.size()];
                    for (int i = 0; i < conv.length; i++) {
                        Object decoded = decode(raw.get(i));
                        String handle = callbackHandle(decoded);
                        Class<?> target = rawClass(types[i]);
                        if (handle != null && target != null && target.isInterface()) {
                            conv[i] = callbackProxy(cls, target, handle, traces);
                        } else {
                            conv[i] = convertGeneric(decoded, types[i]);
                        }
                    }
                    List<Object> before = encodeArgs(conv);
                    ByteArrayOutputStream printed = new ByteArrayOutputStream();
                    PrintStream oldOut = System.out;
                    try {
                        System.setOut(new PrintStream(printed, true, "UTF-8"));
                        try {
                            Object r = m.invoke(null, conv);
                            if (r instanceof CompletableFuture) {
                                r = ((CompletableFuture<?>) r).get(60, TimeUnit.SECONDS);
                            }
                            // 只有 Stream/Iterator 返回才是“惰性序列”；List/Iterable 必须按数组录制，
                            // 否则一个返回 List<String> 的函数会被记成 {"$iter": [...]}。
                            Class<?> rt = m.getReturnType();
                            if (Stream.class.isAssignableFrom(rt) || Iterator.class.isAssignableFrom(rt)) {
                                r = materialize(r);
                            }
                            out.put("ok", encode(r));
                        } finally {
                            System.out.flush();
                            System.setOut(oldOut);
                        }
                    } catch (InvocationTargetException e) {
                        Throwable cause = e.getCause() == null ? e : e.getCause();
                        out.put("err", cause.getClass().getSimpleName() + ": " + String.valueOf(cause.getMessage()));
                    } catch (ExecutionException e) {
                        Throwable cause = e.getCause() == null ? e : e.getCause();
                        out.put("err", cause.getClass().getSimpleName() + ": " + String.valueOf(cause.getMessage()));
                    } catch (Throwable e) {
                        out.put("err", e.getClass().getSimpleName() + ": " + String.valueOf(e.getMessage()));
                    } finally {
                        // 调用写出的标准输出和调用后的参数也是行为。
                        out.put("post", true);
                        String text = printed.toString("UTF-8");
                        if (!text.isEmpty()) out.put("stdout", text);
                        List<Object> after = encodeArgs(conv);
                        if (!Json.write(after).equals(Json.write(before))) out.put("args_after", after);
                    }
                } catch (Throwable e) {
                    out.put("err", e.getClass().getSimpleName() + ": " + String.valueOf(e.getMessage()));
                }
                if (!traces.isEmpty()) out.put("callbacks", traces);
                w.write(Json.write(out));
                w.write("\n");
            }
        }
    }

    static void bench(String className, String casesIn, long minMs) throws Exception {
        Class<?> cls = Class.forName(className);
        List<String> lines = Files.readAllLines(Paths.get(casesIn), StandardCharsets.UTF_8);
        Map<String, List<List<Object>>> groups = new LinkedHashMap<String, List<List<Object>>>();
        for (String line : lines) {
            line = line.trim();
            if (line.isEmpty()) continue;
            @SuppressWarnings("unchecked")
            Map<String, Object> call = (Map<String, Object>) Json.parse(line);
            String fn = (String) call.get("fn");
            @SuppressWarnings("unchecked")
            List<Object> raw = (List<Object>) call.get("args");
            if (raw == null) raw = new ArrayList<Object>();
            List<Object> args = new ArrayList<Object>();
            for (Object a : raw) args.add(decode(a));
            groups.computeIfAbsent(fn, k -> new ArrayList<List<Object>>()).add(args);
        }
        long minNs = Math.max(1, minMs * 1000000L);
        for (Map.Entry<String, List<List<Object>>> e : groups.entrySet()) {
            String fn = e.getKey();
            List<List<Object>> calls = e.getValue();
            Method m = find(cls, fn, calls.get(0).size());
            Class<?>[] types = m.getParameterTypes();
            List<Object[]> prepared = new ArrayList<Object[]>();
            for (List<Object> args : calls) {
                Object[] conv = new Object[args.size()];
                for (int i = 0; i < conv.length; i++) conv[i] = convert(args.get(i), types[i]);
                prepared.add(conv);
            }
            for (Object[] conv : prepared) {
                try { m.invoke(null, conv); } catch (Throwable t) {}
            }
            long n = 0;
            long start = System.nanoTime();
            while (n == 0 || System.nanoTime() - start < minNs) {
                for (Object[] conv : prepared) {
                    try { m.invoke(null, conv); } catch (Throwable t) {}
                    n++;
                }
            }
            long ns = System.nanoTime() - start;
            Map<String, Object> out = new LinkedHashMap<String, Object>();
            out.put("fn", fn);
            out.put("calls", n);
            out.put("ns", ns);
            System.out.println(Json.write(out));
        }
    }

    static String callbackHandle(Object v) {
        if (!(v instanceof Map)) return null;
        Map<?, ?> m = (Map<?, ?>) v;
        if (m.size() == 1 && m.containsKey("$callback")) return String.valueOf(m.get("$callback"));
        return null;
    }

    static Class<?> rawClass(Type t) {
        if (t instanceof Class) return (Class<?>) t;
        if (t instanceof ParameterizedType) return rawClass(((ParameterizedType) t).getRawType());
        if (t instanceof WildcardType) {
            Type[] upper = ((WildcardType) t).getUpperBounds();
            return upper.length > 0 ? rawClass(upper[0]) : Object.class;
        }
        return null;
    }

    static Object callbackProxy(Class<?> owner, Class<?> iface, String handle,
            Map<String, List<Map<String, Object>>> traces) {
        return Proxy.newProxyInstance(iface.getClassLoader(), new Class<?>[] {iface}, (proxy, method, argv) -> {
            if (method.getDeclaringClass() == Object.class) {
                if (method.getName().equals("toString")) return handle;
                if (method.getName().equals("hashCode")) return System.identityHashCode(proxy);
                if (method.getName().equals("equals")) return proxy == argv[0];
                return null;
            }
            Object[] a = argv == null ? new Object[0] : argv;
            Map<String, Object> entry = new LinkedHashMap<String, Object>();
            List<Object> encoded = new ArrayList<Object>();
            for (Object x : a) encoded.add(encode(x));
            entry.put("args", encoded);
            try {
                Method target = find(owner, handle, a.length);
                Class<?>[] ptypes = target.getParameterTypes();
                Object[] conv = new Object[a.length];
                for (int i = 0; i < a.length; i++) conv[i] = convert(a[i], ptypes[i]);
                Object r = target.invoke(null, conv);
                entry.put("ok", encode(r));
                traces.computeIfAbsent(handle, k -> new ArrayList<Map<String, Object>>()).add(entry);
                return r;
            } catch (InvocationTargetException e) {
                Throwable cause = e.getCause() == null ? e : e.getCause();
                entry.put("err", cause.getClass().getSimpleName() + ": " + String.valueOf(cause.getMessage()));
                traces.computeIfAbsent(handle, k -> new ArrayList<Map<String, Object>>()).add(entry);
                throw cause instanceof RuntimeException ? (RuntimeException) cause : new RuntimeException(cause);
            } catch (Throwable e) {
                entry.put("err", e.getClass().getSimpleName() + ": " + String.valueOf(e.getMessage()));
                traces.computeIfAbsent(handle, k -> new ArrayList<Map<String, Object>>()).add(entry);
                throw e instanceof RuntimeException ? (RuntimeException) e : new RuntimeException(e);
            }
        });
    }

    static List<Object> encodeArgs(Object[] values) {
        List<Object> out = new ArrayList<Object>();
        for (Object v : values) out.add(encode(v));
        return out;
    }

    static Object materialize(Object r) {
        if (r instanceof Stream) r = ((Stream<?>) r).iterator();
        if (r instanceof Iterator) {
            List<Object> items = new ArrayList<Object>();
            Iterator<?> it = (Iterator<?>) r;
            while (it.hasNext()) items.add(encode(it.next()));
            Map<String, Object> out = new LinkedHashMap<String, Object>();
            out.put("$iter", items);
            return out;
        }
        return r;
    }

    static Method find(Class<?> cls, String name, int arity) throws NoSuchMethodException {
        Method found = null;
        for (Method m : cls.getDeclaredMethods()) {
            if (m.getName().equals(name) && m.getParameterCount() == arity
                    && Modifier.isStatic(m.getModifiers()) && Modifier.isPublic(m.getModifiers())) {
                if (found != null) throw new NoSuchMethodException("歧义：" + name + "/" + arity);
                found = m;
            }
        }
        if (found == null) throw new NoSuchMethodException(name + "/" + arity);
        return found;
    }

    static Object decode(Object v) {
        if (v instanceof Map) {
            Map<?, ?> m = (Map<?, ?>) v;
            if (m.size() == 1 && m.containsKey("$num")) {
                String s = String.valueOf(m.get("$num"));
                if (s.equals("NaN")) return Double.NaN;
                if (s.equals("Infinity")) return Double.POSITIVE_INFINITY;
                if (s.equals("-Infinity")) return Double.NEGATIVE_INFINITY;
                if (s.equals("-0")) return -0.0;
            }
            if (m.size() == 1 && m.containsKey("$bytes")) {
                return Base64.getDecoder().decode(String.valueOf(m.get("$bytes")));
            }
            Map<String, Object> out = new LinkedHashMap<String, Object>();
            for (Map.Entry<?, ?> e : m.entrySet()) out.put(String.valueOf(e.getKey()), decode(e.getValue()));
            return out;
        }
        if (v instanceof List) {
            List<Object> out = new ArrayList<Object>();
            for (Object x : (List<?>) v) out.add(decode(x));
            return out;
        }
        return v;
    }

    static Object convertGeneric(Object v, Type t) {
        if (t instanceof Class) return convert(v, (Class<?>) t);
        if (t instanceof ParameterizedType) {
            ParameterizedType p = (ParameterizedType) t;
            Type raw = p.getRawType();
            Type[] args = p.getActualTypeArguments();
            if (raw == List.class || raw == Collection.class || raw == Iterable.class
                    || raw == ArrayList.class || raw == LinkedList.class) {
                if (v instanceof List) {
                    List<Object> out = new ArrayList<Object>();
                    for (Object x : (List<?>) v) out.add(convertGeneric(x, args[0]));
                    return out;
                }
                return v;
            }
            if (raw == Map.class || raw == HashMap.class || raw == LinkedHashMap.class) {
                if (v instanceof Map) {
                    Map<Object, Object> out = new LinkedHashMap<Object, Object>();
                    for (Map.Entry<?, ?> e : ((Map<?, ?>) v).entrySet()) {
                        out.put(convertGeneric(e.getKey(), args[0]), convertGeneric(e.getValue(), args[1]));
                    }
                    return out;
                }
                return v;
            }
            if (raw == Optional.class) {
                return v == null ? Optional.empty() : Optional.ofNullable(convertGeneric(v, args[0]));
            }
            if (raw instanceof Class) return convert(v, (Class<?>) raw);
            return v;
        }
        if (t instanceof GenericArrayType) {
            Type comp = ((GenericArrayType) t).getGenericComponentType();
            Class<?> cls = comp instanceof Class ? (Class<?>) comp : Object.class;
            if (v instanceof List) {
                List<?> list = (List<?>) v;
                Object arr = Array.newInstance(cls, list.size());
                for (int i = 0; i < list.size(); i++) Array.set(arr, i, convertGeneric(list.get(i), comp));
                return arr;
            }
            return v;
        }
        if (t instanceof WildcardType) {
            Type[] upper = ((WildcardType) t).getUpperBounds();
            return convertGeneric(v, upper.length > 0 ? upper[0] : Object.class);
        }
        return v;
    }

    static Object convert(Object v, Class<?> t) {
        if (v == null) {
            if (t.isPrimitive()) throw new IllegalArgumentException("基本类型不能为 null：" + t);
            return null;
        }
        if (t == String.class) return String.valueOf(v);
        if (t == int.class || t == Integer.class) return ((Number) v).intValue();
        if (t == long.class || t == Long.class) return ((Number) v).longValue();
        if (t == double.class || t == Double.class) return ((Number) v).doubleValue();
        if (t == float.class || t == Float.class) return ((Number) v).floatValue();
        if (t == short.class || t == Short.class) return ((Number) v).shortValue();
        if (t == byte.class || t == Byte.class) return ((Number) v).byteValue();
        if (t == boolean.class || t == Boolean.class) return (Boolean) v;
        if (t == char.class || t == Character.class) {
            String s = String.valueOf(v);
            if (s.isEmpty()) throw new IllegalArgumentException("char 不能是空字符串");
            return s.charAt(0);
        }
        if (t.isArray()) {
            if (t.getComponentType() == byte.class && v instanceof byte[]) return v;
            if (v instanceof List) {
                List<?> list = (List<?>) v;
                Object arr = Array.newInstance(t.getComponentType(), list.size());
                for (int i = 0; i < list.size(); i++) Array.set(arr, i, convert(list.get(i), t.getComponentType()));
                return arr;
            }
            throw new IllegalArgumentException("期望列表：" + t + "，实际 " + v.getClass());
        }
        if (List.class.isAssignableFrom(t)) return v;
        if (Map.class.isAssignableFrom(t)) return v;
        if (t == Optional.class) return Optional.ofNullable(v);
        return v;
    }

    static Object encode(Object v) {
        if (v == null) return null;
        if (v instanceof String) {
            String text = (String) v;
            for (int i = 0; i < text.length(); i++) {
                if (Character.isSurrogate(text.charAt(i))
                        && !(Character.isHighSurrogate(text.charAt(i)) && i + 1 < text.length() && Character.isLowSurrogate(text.charAt(i + 1)))) {
                    Map<String, Object> repr = new LinkedHashMap<String, Object>();
                    repr.put("$repr", text);
                    return repr;
                }
                if (Character.isHighSurrogate(text.charAt(i)) && i + 1 < text.length() && Character.isLowSurrogate(text.charAt(i + 1))) i++;
            }
            return v;
        }
        if (v instanceof Boolean) return v;
        if (v instanceof Double || v instanceof Float) {
            double d = ((Number) v).doubleValue();
            Map<String, Object> marker = new LinkedHashMap<String, Object>();
            if (Double.isNaN(d)) { marker.put("$num", "NaN"); return marker; }
            if (Double.isInfinite(d)) { marker.put("$num", d > 0 ? "Infinity" : "-Infinity"); return marker; }
            if (d == 0.0 && Double.doubleToRawLongBits(d) == Double.doubleToRawLongBits(-0.0)) {
                marker.put("$num", "-0");
                return marker;
            }
            return v;
        }
        if (v instanceof Number) return v;
        if (v instanceof Character) return String.valueOf(v);
        if (v instanceof byte[]) {
            Map<String, Object> marker = new LinkedHashMap<String, Object>();
            marker.put("$bytes", Base64.getEncoder().encodeToString((byte[]) v));
            return marker;
        }
        if (v instanceof Optional) {
            Optional<?> o = (Optional<?>) v;
            return o.isPresent() ? encode(o.get()) : null;
        }
        if (v.getClass().isArray()) {
            List<Object> out = new ArrayList<Object>();
            for (int i = 0; i < Array.getLength(v); i++) out.add(encode(Array.get(v, i)));
            return out;
        }
        if (v instanceof List) {
            List<Object> out = new ArrayList<Object>();
            for (Object x : (List<?>) v) out.add(encode(x));
            return out;
        }
        if (v instanceof Map) {
            Map<String, Object> out = new LinkedHashMap<String, Object>();
            for (Map.Entry<?, ?> e : ((Map<?, ?>) v).entrySet()) out.put(String.valueOf(e.getKey()), encode(e.getValue()));
            return out;
        }
        Map<String, Object> repr = new LinkedHashMap<String, Object>();
        repr.put("$repr", String.valueOf(v));
        return repr;
    }

    static final class Json {
        private final String s;
        private int i;

        static Object parse(String text) {
            Json p = new Json(text);
            p.ws();
            Object v = p.value();
            p.ws();
            if (p.i != p.s.length()) throw new IllegalArgumentException("JSON 尾部多余内容：" + p.i);
            return v;
        }

        private Json(String s) { this.s = s; }

        private void ws() {
            while (i < s.length() && Character.isWhitespace(s.charAt(i))) i++;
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
                if (i >= s.length() || s.charAt(i) != ':') throw new IllegalArgumentException("期望 ':'，位置 " + i);
                i++;
                out.put(k, value());
                ws();
                if (i >= s.length()) throw new IllegalArgumentException("对象意外结束");
                char c = s.charAt(i++);
                if (c == '}') return out;
                if (c != ',') throw new IllegalArgumentException("期望 '，'，位置 " + (i - 1));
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
                if (i >= s.length()) throw new IllegalArgumentException("数组意外结束");
                char c = s.charAt(i++);
                if (c == ']') return out;
                if (c != ',') throw new IllegalArgumentException("期望 '，'，位置 " + (i - 1));
            }
        }

        private String string() {
            if (i >= s.length() || s.charAt(i) != '"') throw new IllegalArgumentException("期望字符串，位置 " + i);
            i++;
            StringBuilder b = new StringBuilder();
            while (i < s.length()) {
                char c = s.charAt(i++);
                if (c == '"') return b.toString();
                if (c != '\\') { b.append(c); continue; }
                if (i >= s.length()) break;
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
                        if (i + 4 > s.length()) throw new IllegalArgumentException("坏的 \\u 转义");
                        b.append((char) Integer.parseInt(s.substring(i, i + 4), 16));
                        i += 4;
                        break;
                    default: throw new IllegalArgumentException("坏的转义 \\" + e);
                }
            }
            throw new IllegalArgumentException("字符串未结束");
        }

        private Object number() {
            int start = i;
            while (i < s.length() && "-+.eE0123456789".indexOf(s.charAt(i)) >= 0) i++;
            String t = s.substring(start, i);
            if (t.isEmpty()) throw new IllegalArgumentException("期望数字，位置 " + start);
            if (t.indexOf('.') >= 0 || t.indexOf('e') >= 0 || t.indexOf('E') >= 0) return Double.valueOf(t);
            try {
                return Long.valueOf(t);
            } catch (NumberFormatException e) {
                return Double.valueOf(t);
            }
        }

        static String write(Object v) {
            StringBuilder b = new StringBuilder();
            write(b, v);
            return b.toString();
        }

        private static void write(StringBuilder b, Object v) {
            if (v == null) { b.append("null"); return; }
            if (v instanceof String) { quote(b, (String) v); return; }
            if (v instanceof Boolean || v instanceof Number) { b.append(v.toString()); return; }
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
            quote(b, String.valueOf(v));
        }

        private static void quote(StringBuilder b, String s) {
            b.append('"');
            for (int j = 0; j < s.length(); j++) {
                char c = s.charAt(j);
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
    }
}
`
