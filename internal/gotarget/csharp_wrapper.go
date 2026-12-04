package gotarget

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"golang-anything/internal/model"
)

// csharpWrapperFiles 生成 C# 宿主 wrapper：原类的 public static 方法保留在
// `<namespace>.Rust` 下，通过 P/Invoke 调用 cabi 的 GoCall/GoFree。
func csharpWrapperFiles(m model.Manifest) (map[string]string, error) {
	var b strings.Builder
	b.WriteString(csharpRuntimeHeader)
	// 原 record/class 在 `Acme.Textkit`，wrapper 在 `Acme.Textkit.Rust`；
	// 子命名空间不会自动看到父命名空间的类型。
	seenNS := map[string]bool{}
	for _, fn := range m.Functions {
		ns, _ := splitReceiver(fn)
		ns = strings.TrimSuffix(ns, ".Rust")
		if ns == "GolangAnything" || ns == "" || seenNS[ns] {
			continue
		}
		seenNS[ns] = true
		fmt.Fprintf(&b, "using %s;\n", ns)
	}
	fmt.Fprintf(&b, "\n%s\n", csharpCodec(strings.ReplaceAll(m.LibName(), "-", "_"), SharedLibName(m)))
	type group struct {
		namespace string
		class     string
		funcs     []model.Func
	}
	groups := map[string]*group{}
	var order []string
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		ns, class := splitReceiver(fn)
		key := ns + "\x00" + class
		g := groups[key]
		if g == nil {
			g = &group{namespace: ns, class: class}
			groups[key] = g
			order = append(order, key)
		}
		g.funcs = append(g.funcs, fn)
	}
	sort.Strings(order)
	for _, key := range order {
		g := groups[key]
		fmt.Fprintf(&b, "\nnamespace %s\n{\n    public static class %s\n    {\n", g.namespace, g.class)
		for _, fn := range g.funcs {
			writeCsharpMethod(&b, fn)
		}
		b.WriteString("    }\n}\n")
	}
	return map[string]string{filepath.ToSlash(filepath.Join(WrapperDir, "csharp", "GolangAnything.cs")): b.String()}, nil
}

func splitReceiver(fn model.Func) (string, string) {
	name := fn.Receiver
	if name == "" {
		name = "Unit"
	}
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[:i] + ".Rust", name[i+1:]
	}
	return "GolangAnything.Rust", name
}

func writeCsharpMethod(b *strings.Builder, fn model.Func) {
	var params []string
	var args []string
	for i, p := range fn.Params {
		typ := p.Native
		if typ == "" {
			typ = csharpDialectType(p.Type)
		}
		decl := typ + " " + csharpIdent(p.Name, i)
		if p.HasDefault && strings.TrimSpace(p.Default) != "" {
			decl += " = " + strings.TrimSpace(p.Default)
		}
		params = append(params, decl)
		args = append(args, csharpIdent(p.Name, i))
	}
	ret := ""
	if len(fn.Results) > 0 {
		ret = fn.NativeResults[0]
		if ret == "" {
			ret = csharpDialectType(fn.Results[0])
		}
	}
	fmt.Fprintf(b, "        public static %s %s(%s)\n        {\n", csharpVoid(ret), csharpIdent(fn.Name, 0), strings.Join(params, ", "))
	argList := "new object?[] { " + strings.Join(args, ", ") + " }"
	if ret == "" || ret == "void" {
		fmt.Fprintf(b, "            GolangAnything.Runtime.Codec.CallVoid(%q, %s);\n", fn.Name, argList)
	} else {
		fmt.Fprintf(b, "            var value = GolangAnything.Runtime.Codec.Call(%q, %s);\n", fn.Name, argList)
		fmt.Fprintf(b, "            return GolangAnything.Runtime.Codec.Value<%s>(value);\n", ret)
	}
	b.WriteString("        }\n\n")
}

func csharpVoid(t string) string {
	if t == "" {
		return "void"
	}
	return t
}

func csharpIdent(name string, i int) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("arg%d", i)
	}
	var b strings.Builder
	for j, r := range name {
		if j == 0 && !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			b.WriteByte('_')
		}
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || (j > 0 && r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	switch out {
	case "class", "namespace", "public", "static", "void", "string", "int", "long", "bool", "object", "params", "ref", "out", "in":
		out = "@" + out
	}
	return out
}

func csharpDialectType(t model.Type) string {
	switch t.Kind {
	case model.Void:
		return "void"
	case model.String:
		return "string"
	case model.Int32:
		return "int"
	case model.Int, model.Int64:
		return "long"
	case model.Float64:
		return "double"
	case model.Float32:
		return "float"
	case model.Bool:
		return "bool"
	case model.Bytes:
		return "byte[]"
	case model.List:
		return "List<" + csharpDialectType(*t.Elem) + ">"
	case model.Map:
		return "Dictionary<string, " + csharpDialectType(*t.Elem) + ">"
	case model.Optional:
		return csharpDialectType(*t.Elem) + "?"
	}
	return "object?"
}

const csharpRuntimeHeader = `// 由 golang-anything 生成；C# 宿主 wrapper。保留原类的 public static 方法，
// 调用 cabi 的 GoCall/GoFree。把本文件和共享库放进项目，或设置
// GOLANG_ANYTHING_LIB 指向共享库。
#nullable enable

using System;
using System.Collections;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json;
`

func csharpCodec(libName, libFile string) string {
	return strings.NewReplacer("__LIB__", libName, "__FILE__", libFile).Replace(csharpCodecSource)
}

const csharpCodecSource = `namespace GolangAnything.Runtime
{
    internal static class Native
    {
        private const string Lib = "__LIB__";
        private const string LibFile = "__FILE__";

        static Native()
        {
            NativeLibrary.SetDllImportResolver(typeof(Native).Assembly, (name, assembly, path) =>
            {
                if (name != Lib) return IntPtr.Zero;
                var env = Environment.GetEnvironmentVariable("GOLANG_ANYTHING_LIB");
                IntPtr handle;
                if (!string.IsNullOrEmpty(env) && NativeLibrary.TryLoad(env!, out handle)) return handle;
                var dir = AppContext.BaseDirectory;
                for (var i = 0; i < 8 && !string.IsNullOrEmpty(dir); i++)
                {
                    var candidate = Path.Combine(dir, LibFile);
                    if (System.IO.File.Exists(candidate) && NativeLibrary.TryLoad(candidate, out handle)) return handle;
                    dir = Path.GetDirectoryName(dir.TrimEnd(Path.DirectorySeparatorChar));
                }
                return IntPtr.Zero;
            });
        }

        [DllImport(Lib, EntryPoint = "GoCall", CallingConvention = CallingConvention.Cdecl)]
        internal static extern IntPtr GoCall(byte[] fn, byte[] args);

        [DllImport(Lib, EntryPoint = "GoFree", CallingConvention = CallingConvention.Cdecl)]
        internal static extern void GoFree(IntPtr p);
    }

    internal static class Codec
    {
        private static readonly JsonSerializerOptions Options = new JsonSerializerOptions
        {
            IncludeFields = true,
            PropertyNameCaseInsensitive = true,
            MaxDepth = 4096,
        };

        internal static JsonElement Call(string fn, object?[] args)
        {
            var text = NativeCall(fn, WriteArgs(args));
            using var doc = JsonDocument.Parse(text);
            var root = doc.RootElement;
            if (root.TryGetProperty("err", out var err))
            {
                Throw(err.GetString() ?? "error");
            }
            if (!root.TryGetProperty("ok", out var ok))
            {
                throw new InvalidOperationException("GoCall 没有返回 ok 或 err");
            }
            return ok.Clone();
        }

        internal static void CallVoid(string fn, object?[] args)
        {
            Call(fn, args);
        }

        internal static T Value<T>(JsonElement e)
        {
            return (T)Value(e, typeof(T))!;
        }

        internal static object? Value(JsonElement e, Type type)
        {
            var underlying = Nullable.GetUnderlyingType(type);
            if (underlying != null)
            {
                if (e.ValueKind == JsonValueKind.Null) return null;
                return Value(e, underlying);
            }
            if (e.ValueKind == JsonValueKind.Null) return null;
            if (type == typeof(string)) return String(e);
            if (type == typeof(bool)) return e.GetBoolean();
            if (type == typeof(byte[])) return Bytes(e);
            if (type == typeof(int)) return (int)Number(e);
            if (type == typeof(long)) return (long)Number(e);
            if (type == typeof(short)) return (short)Number(e);
            if (type == typeof(byte)) return (byte)Number(e);
            if (type == typeof(uint)) return (uint)Number(e);
            if (type == typeof(ulong)) return (ulong)Number(e);
            if (type == typeof(float)) return (float)Float(e);
            if (type == typeof(double)) return Float(e);
            if (type == typeof(decimal)) return (decimal)Float(e);
            if (type == typeof(char))
            {
                var text = String(e);
                return string.IsNullOrEmpty(text) ? '\0' : text[0];
            }
            if (type.IsArray)
            {
                var elem = type.GetElementType()!;
                var n = e.GetArrayLength();
                var array = Array.CreateInstance(elem, n);
                var i = 0;
                foreach (var item in e.EnumerateArray()) array.SetValue(Value(item, elem), i++);
                return array;
            }
            if (type.IsGenericType)
            {
                var def = type.GetGenericTypeDefinition();
                var typeArgs = type.GetGenericArguments();
                if (def == typeof(List<>) || def == typeof(IList<>) || def == typeof(ICollection<>) ||
                    def == typeof(IEnumerable<>) || def == typeof(IReadOnlyList<>) || def == typeof(IReadOnlyCollection<>))
                {
                    var list = (IList)Activator.CreateInstance(typeof(List<>).MakeGenericType(typeArgs[0]))!;
                    foreach (var item in e.EnumerateArray()) list.Add(Value(item, typeArgs[0]));
                    return list;
                }
                if (def == typeof(HashSet<>) || def == typeof(ISet<>))
                {
                    var set = Activator.CreateInstance(typeof(HashSet<>).MakeGenericType(typeArgs[0]))!;
                    var add = set.GetType().GetMethod("Add")!;
                    foreach (var item in e.EnumerateArray()) add.Invoke(set, new[] { Value(item, typeArgs[0]) });
                    return set;
                }
                if (def == typeof(Dictionary<,>) || def == typeof(IDictionary<,>) || def == typeof(IReadOnlyDictionary<,>))
                {
                    var dict = Activator.CreateInstance(typeof(Dictionary<,>).MakeGenericType(typeArgs))!;
                    var indexer = dict.GetType().GetProperty("Item")!;
                    foreach (var prop in e.EnumerateObject())
                    {
                        indexer.SetValue(dict, Value(prop.Value, typeArgs[1]), new object[] { prop.Name });
                    }
                    return dict;
                }
            }
            return JsonSerializer.Deserialize(e.GetRawText(), type, Options);
        }

        private static string String(JsonElement e)
        {
            if (e.ValueKind == JsonValueKind.Object && e.TryGetProperty("$utf16", out var units) && units.ValueKind == JsonValueKind.Array)
            {
                var b = new StringBuilder();
                foreach (var unit in units.EnumerateArray()) b.Append((char)unit.GetInt32());
                return b.ToString();
            }
            return e.GetString() ?? "";
        }

        private static byte[] Bytes(JsonElement e)
        {
            if (e.ValueKind == JsonValueKind.Object && e.TryGetProperty("$bytes", out var b64))
            {
                return Convert.FromBase64String(b64.GetString() ?? "");
            }
            if (e.ValueKind == JsonValueKind.String) return Encoding.UTF8.GetBytes(e.GetString() ?? "");
            return Array.Empty<byte>();
        }

        private static long Number(JsonElement e)
        {
            if (e.ValueKind == JsonValueKind.Number)
            {
                if (e.TryGetInt64(out var n)) return n;
                return (long)e.GetDouble();
            }
            if (e.ValueKind == JsonValueKind.String) return long.Parse(e.GetString() ?? "0", CultureInfo.InvariantCulture);
            return 0;
        }

        private static double Float(JsonElement e)
        {
            if (e.ValueKind == JsonValueKind.Object && e.TryGetProperty("$num", out var marker))
            {
                return (marker.GetString() ?? "") switch
                {
                    "NaN" => double.NaN,
                    "Infinity" => double.PositiveInfinity,
                    "-Infinity" => double.NegativeInfinity,
                    "-0" => -0.0,
                    _ => 0.0,
                };
            }
            if (e.ValueKind == JsonValueKind.Number) return e.GetDouble();
            if (e.ValueKind == JsonValueKind.String) return double.Parse(e.GetString() ?? "0", CultureInfo.InvariantCulture);
            return 0;
        }

        private static string NativeCall(string fn, string args)
        {
            var fnBytes = Utf8(fn);
            var argBytes = Utf8(args);
            var p = Native.GoCall(fnBytes, argBytes);
            if (p == IntPtr.Zero) throw new InvalidOperationException("GoCall 返回 NULL");
            try { return Marshal.PtrToStringUTF8(p) ?? ""; }
            finally { Native.GoFree(p); }
        }

        private static byte[] Utf8(string text)
        {
            var bytes = Encoding.UTF8.GetBytes(text);
            Array.Resize(ref bytes, bytes.Length + 1);
            return bytes;
        }

        private static string WriteArgs(object?[] args)
        {
            var b = new StringBuilder();
            b.Append('[');
            for (var i = 0; i < args.Length; i++)
            {
                if (i > 0) b.Append(',');
                Write(b, args[i]);
            }
            b.Append(']');
            return b.ToString();
        }

        private static void Write(StringBuilder b, object? value)
        {
            if (value == null) { b.Append("null"); return; }
            switch (value)
            {
                case string s: b.Append(JsonSerializer.Serialize(s)); return;
                case bool v: b.Append(v ? "true" : "false"); return;
                case char c: b.Append(JsonSerializer.Serialize(c.ToString())); return;
                case byte[] bytes: b.Append("{\"$bytes\":").Append(JsonSerializer.Serialize(Convert.ToBase64String(bytes))).Append('}'); return;
                case float f: WriteFloat(b, f); return;
                case double d: WriteDouble(b, d); return;
                case decimal m: b.Append(JsonSerializer.Serialize(m.ToString(CultureInfo.InvariantCulture))); return;
                case sbyte or byte or short or ushort or int or uint or long or ulong:
                    b.Append(((IFormattable)value).ToString(null, CultureInfo.InvariantCulture)); return;
                case IDictionary dict:
                    b.Append('{');
                    var first = true;
                    foreach (DictionaryEntry entry in dict)
                    {
                        if (!first) b.Append(',');
                        first = false;
                        b.Append(JsonSerializer.Serialize(Convert.ToString(entry.Key, CultureInfo.InvariantCulture) ?? ""));
                        b.Append(':');
                        Write(b, entry.Value);
                    }
                    b.Append('}');
                    return;
                case IEnumerable items:
                    b.Append('[');
                    var firstItem = true;
                    foreach (var item in items)
                    {
                        if (!firstItem) b.Append(',');
                        firstItem = false;
                        Write(b, item);
                    }
                    b.Append(']');
                    return;
            }
            var type = value.GetType();
            var props = type.GetProperties(BindingFlags.Public | BindingFlags.Instance);
            var fields = type.GetFields(BindingFlags.Public | BindingFlags.Instance);
            b.Append('{');
            var firstMember = true;
            foreach (var p in props)
            {
                if (p.GetIndexParameters().Length != 0) continue;
                object? member;
                try { member = p.GetValue(value); } catch (Exception) { continue; }
                if (!firstMember) b.Append(',');
                firstMember = false;
                b.Append(JsonSerializer.Serialize(p.Name));
                b.Append(':');
                Write(b, member);
            }
            foreach (var f in fields)
            {
                if (!firstMember) b.Append(',');
                firstMember = false;
                b.Append(JsonSerializer.Serialize(f.Name));
                b.Append(':');
                Write(b, f.GetValue(value));
            }
            b.Append('}');
        }

        private static void WriteFloat(StringBuilder b, float value)
        {
            if (float.IsNaN(value)) { b.Append("{\"$num\":\"NaN\"}"); return; }
            if (float.IsPositiveInfinity(value)) { b.Append("{\"$num\":\"Infinity\"}"); return; }
            if (float.IsNegativeInfinity(value)) { b.Append("{\"$num\":\"-Infinity\"}"); return; }
            if (value == 0f && double.IsNegative((double)value)) { b.Append("{\"$num\":\"-0\"}"); return; }
            b.Append(value.ToString("R", CultureInfo.InvariantCulture));
        }

        private static void WriteDouble(StringBuilder b, double value)
        {
            if (double.IsNaN(value)) { b.Append("{\"$num\":\"NaN\"}"); return; }
            if (double.IsPositiveInfinity(value)) { b.Append("{\"$num\":\"Infinity\"}"); return; }
            if (double.IsNegativeInfinity(value)) { b.Append("{\"$num\":\"-Infinity\"}"); return; }
            if (value == 0.0 && double.IsNegative(value)) { b.Append("{\"$num\":\"-0\"}"); return; }
            b.Append(value.ToString("R", CultureInfo.InvariantCulture));
        }

        private static void Throw(string text)
        {
            var split = text.IndexOf(": ", StringComparison.Ordinal);
            var name = split >= 0 ? text[..split] : text;
            var message = split >= 0 ? text[(split + 2)..] : "";
            var type = Type.GetType(name, false);
            if (type == null)
            {
                foreach (var assembly in AppDomain.CurrentDomain.GetAssemblies())
                {
                    type = assembly.GetType(name, false);
                    if (type != null) break;
                }
            }
            if (type != null && typeof(Exception).IsAssignableFrom(type))
            {
                try
                {
                    var exception = (Exception?)Activator.CreateInstance(type, message);
                    if (exception != null) throw exception;
                }
                catch (MissingMethodException) { }
            }
            throw new InvalidOperationException(text);
        }
    }
}
`
