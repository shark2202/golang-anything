package drivers

// CSharpDriver 是 C# 的录制/基准驱动。argv：
//
//	record: GolangAnythingDriver.dll <targets.json> <cases-in.jsonl> <out.jsonl>
//	bench:  GolangAnythingDriver.dll --bench <targets.json> <cases.jsonl> <min-ms>
//
// targets.json 把导出函数名映射到声明它的类型和源方法名，因此同一文件里
// 多个 public 类也能调用。录制结果沿用 cases.jsonl 的标记：$bytes、$num、
// $repr；错误写成 "异常类型: 消息"，与 Java 驱动一致。
const CSharpDriver = `#nullable disable
using System;
using System.Collections;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Text;
using System.Text.Json;

namespace GolangAnything.Driver
{
    internal static class Program
    {
        private static readonly JsonSerializerOptions JsonOptions = new JsonSerializerOptions
        {
            IncludeFields = true,
            PropertyNameCaseInsensitive = true,
        };

        private sealed class Target
        {
            public string Type = "";
            public string Method = "";
        }

        private static int Main(string[] args)
        {
            try
            {
                if (args.Length > 0 && args[0] == "--bench")
                {
                    return Bench(args);
                }
                if (args.Length != 3)
                {
                    Console.Error.WriteLine("usage: GolangAnythingDriver <targets.json> <cases-in.jsonl> <out.jsonl>");
                    return 2;
                }
                return Record(args[0], args[1], args[2]);
            }
            catch (Exception e)
            {
                Console.Error.WriteLine(e.ToString());
                return 1;
            }
        }

        private static Dictionary<string, Target> ReadTargets(string path)
        {
            var map = new Dictionary<string, Target>(StringComparer.Ordinal);
            using (var doc = JsonDocument.Parse(File.ReadAllText(path)))
            {
                foreach (var p in doc.RootElement.EnumerateObject())
                {
                    var t = new Target { Method = p.Name };
                    if (p.Value.ValueKind == JsonValueKind.Object)
                    {
                        JsonElement v;
                        if (p.Value.TryGetProperty("type", out v)) t.Type = v.GetString() ?? "";
                        if (p.Value.TryGetProperty("method", out v)) t.Method = v.GetString() ?? t.Method;
                    }
                    map[p.Name] = t;
                }
            }
            return map;
        }

        private static int Record(string targetsPath, string casesPath, string outPath)
        {
            var targets = ReadTargets(targetsPath);
            var dir = Path.GetDirectoryName(Path.GetFullPath(outPath));
            if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
            using (var reader = new StreamReader(casesPath, new UTF8Encoding(false)))
            using (var writer = new StreamWriter(outPath, false, new UTF8Encoding(false)))
            {
                string line;
                while ((line = reader.ReadLine()) != null)
                {
                    line = line.Trim();
                    if (line.Length == 0) continue;
                    var fn = "";
                    var argsJson = "[]";
                    var args = new List<JsonElement>();
                    using (var doc = JsonDocument.Parse(line))
                    {
                        var root = doc.RootElement;
                        JsonElement el;
                        if (root.TryGetProperty("fn", out el)) fn = el.GetString() ?? "";
                        if (root.TryGetProperty("args", out el))
                        {
                            argsJson = el.GetRawText();
                            if (el.ValueKind == JsonValueKind.Array)
                            {
                                foreach (var a in el.EnumerateArray()) args.Add(a.Clone());
                            }
                        }
                    }
                    string argsOut = argsJson;
                    var printed = "";
                    var argsAfter = "";
                    var post = false;
                    string result;
                    try
                    {
                        Target target;
                        if (fn.Length == 0 || !targets.TryGetValue(fn, out target))
                        {
                            throw new ArgumentException("unknown function \"" + fn + "\"");
                        }
                        var type = ResolveType(target.Type);
                        if (type == null) throw new ArgumentException("unknown type \"" + target.Type + "\"");
                        var method = SelectMethod(type, target.Method, args.Count);
                        if (method == null) throw new MissingMethodException(type.FullName, target.Method);
                        var values = BuildArgs(method, args);
                        // 省略的尾参要按默认值写回录制：Go 端口没有默认参数，
                        // diff 必须收到原程序实际使用的那组参数。
                        argsOut = EncodeArgs(values);
                        var oldOut = Console.Out;
                        var capture = new StringWriter { NewLine = "\n" };
                        object value = null;
                        try
                        {
                            Console.SetOut(capture);
                            try
                            {
                                value = method.Invoke(null, values);
                            }
                            finally
                            {
                                Console.Out.Flush();
                                Console.SetOut(oldOut);
                            }
                        }
                        catch (TargetInvocationException e)
                        {
                            throw Unwrap(e);
                        }
                        finally
                        {
                            // 调用后的参数与输出也是行为：Go 端口若改了
                            // map/记录或打印了别的内容，diff 必须看见。
                            printed = capture.ToString();
                            post = true;
                            var now = EncodeArgs(values);
                            if (now != argsOut) argsAfter = now;
                        }
                        result = "{\"fn\":" + Quote(fn) + ",\"args\":" + argsOut +
                            ",\"post\":true" +
                            (printed.Length > 0 ? ",\"stdout\":" + Quote(printed) : "") +
                            (argsAfter.Length > 0 ? ",\"args_after\":" + argsAfter : "") +
                            ",\"ok\":" + Encode(value) + "}";
                    }
                    catch (Exception e)
                    {
                        var cause = Unwrap(e);
                        result = "{\"fn\":" + Quote(fn) + ",\"args\":" + argsOut +
                            (post ? ",\"post\":true" : "") +
                            (printed.Length > 0 ? ",\"stdout\":" + Quote(printed) : "") +
                            (argsAfter.Length > 0 ? ",\"args_after\":" + argsAfter : "") +
                            ",\"err\":" +
                            Quote((cause.GetType().FullName ?? cause.GetType().Name) + ": " + (cause.Message ?? "")) + "}";
                    }
                    writer.WriteLine(result);
                }
            }
            return 0;
        }

        private static int Bench(string[] args)
        {
            if (args.Length != 4)
            {
                Console.Error.WriteLine("usage: GolangAnythingDriver --bench <targets.json> <cases.jsonl> <min-ms>");
                return 2;
            }
            var targets = ReadTargets(args[1]);
            var casesPath = args[2];
            long minMs;
            if (!long.TryParse(args[3], NumberStyles.Integer, CultureInfo.InvariantCulture, out minMs)) minMs = 100;
            var groups = new Dictionary<string, List<object[]>>(StringComparer.Ordinal);
            using (var reader = new StreamReader(casesPath, new UTF8Encoding(false)))
            {
                string line;
                while ((line = reader.ReadLine()) != null)
                {
                    line = line.Trim();
                    if (line.Length == 0) continue;
                    using (var doc = JsonDocument.Parse(line))
                    {
                        var root = doc.RootElement;
                        JsonElement el;
                        var fn = "";
                        if (root.TryGetProperty("fn", out el)) fn = el.GetString() ?? "";
                        if (fn.Length == 0) continue;
                        Target target;
                        if (!targets.TryGetValue(fn, out target)) continue;
                        var list = new List<JsonElement>();
                        if (root.TryGetProperty("args", out el) && el.ValueKind == JsonValueKind.Array)
                        {
                            foreach (var a in el.EnumerateArray()) list.Add(a.Clone());
                        }
                        var method = SelectMethod(ResolveType(target.Type), target.Method, list.Count);
                        if (method == null) continue;
                        var values = BuildArgs(method, list);
                        List<object[]> calls;
                        if (!groups.TryGetValue(fn, out calls))
                        {
                            calls = new List<object[]>();
                            groups[fn] = calls;
                        }
                        calls.Add(values);
                    }
                }
            }
            foreach (var pair in groups)
            {
                var target = targets[pair.Key];
                var method = SelectMethod(ResolveType(target.Type), target.Method, pair.Value[0].Length);
                if (method == null)
                {
                    Console.WriteLine("{\"fn\":" + Quote(pair.Key) + ",\"error\":\"method not found\"}");
                    continue;
                }
                foreach (var values in pair.Value)
                {
                    try { method.Invoke(null, values); } catch (Exception) { }
                }
                var calls = 0L;
                var started = System.Diagnostics.Stopwatch.GetTimestamp();
                var frequency = System.Diagnostics.Stopwatch.Frequency;
                var minTicks = Math.Max(1L, minMs * frequency / 1000L);
                while (calls == 0 || System.Diagnostics.Stopwatch.GetTimestamp() - started < minTicks)
                {
                    foreach (var values in pair.Value)
                    {
                        try { method.Invoke(null, values); } catch (Exception) { }
                        calls++;
                    }
                }
                var ns = (System.Diagnostics.Stopwatch.GetTimestamp() - started) * 1000000000L / frequency;
                Console.WriteLine("{\"fn\":" + Quote(pair.Key) + ",\"calls\":" + calls.ToString(CultureInfo.InvariantCulture) +
                    ",\"ns\":" + ns.ToString(CultureInfo.InvariantCulture) + "}");
            }
            return 0;
        }

        private static Type ResolveType(string name)
        {
            if (string.IsNullOrEmpty(name)) return null;
            foreach (var asm in AppDomain.CurrentDomain.GetAssemblies())
            {
                var type = asm.GetType(name, false);
                if (type != null) return type;
            }
            return Type.GetType(name, false);
        }

        private static MethodInfo SelectMethod(Type type, string name, int argc)
        {
            if (type == null || string.IsNullOrEmpty(name)) return null;
            MethodInfo optional = null;
            foreach (var m in type.GetMethods(BindingFlags.Public | BindingFlags.Static | BindingFlags.DeclaredOnly))
            {
                if (m.Name != name || m.IsGenericMethodDefinition) continue;
                var ps = m.GetParameters();
                if (ps.Length == argc) return m;
                if (ps.Length > argc)
                {
                    var ok = true;
                    for (var i = argc; i < ps.Length; i++)
                    {
                        if (!ps[i].HasDefaultValue) { ok = false; break; }
                    }
                    if (ok && optional == null) optional = m;
                }
            }
            return optional;
        }

        private static object[] BuildArgs(MethodInfo method, List<JsonElement> args)
        {
            var ps = method.GetParameters();
            var values = new object[ps.Length];
            for (var i = 0; i < ps.Length; i++)
            {
                if (i < args.Count)
                {
                    try
                    {
                        values[i] = ConvertArg(args[i], ps[i].ParameterType, ps[i].Name);
                    }
                    catch (ArgumentException)
                    {
                        throw;
                    }
                    catch (Exception e)
                    {
                        // 与 Go 端口的转换错误同一类型，diff 才能按错误类型比较。
                        throw new ArgumentException(e.Message, e);
                    }
                }
                else if (ps[i].HasDefaultValue) values[i] = ps[i].DefaultValue;
                else throw new ArgumentException("missing argument \"" + ps[i].Name + "\"");
            }
            return values;
        }

        private static string EncodeArgs(object[] values)
        {
            var b = new StringBuilder();
            b.Append('[');
            for (var i = 0; i < values.Length; i++)
            {
                if (i > 0) b.Append(',');
                b.Append(Encode(values[i]));
            }
            b.Append(']');
            return b.ToString();
        }

        private static Exception Unwrap(Exception e)
        {
            while (e is TargetInvocationException && e.InnerException != null)
            {
                e = e.InnerException;
            }
            return e;
        }

        private static bool Marker(JsonElement e, string name, out JsonElement value)
        {
            value = default(JsonElement);
            if (e.ValueKind != JsonValueKind.Object) return false;
            var fields = e.EnumerateObject().ToList();
            return fields.Count == 1 && fields[0].Name == name && e.TryGetProperty(name, out value);
        }

        private static object ConvertArg(JsonElement e, Type type, string name)
        {
            var underlying = Nullable.GetUnderlyingType(type);
            if (underlying != null)
            {
                if (e.ValueKind == JsonValueKind.Null) return null;
                return ConvertArg(e, underlying, name);
            }
            if (e.ValueKind == JsonValueKind.Null)
            {
                if (type.IsValueType) throw new ArgumentException("null for parameter \"" + name + "\" of " + type.Name);
                return null;
            }
            JsonElement marker;
            if (Marker(e, "$bytes", out marker))
            {
                if (type == typeof(byte[]))
                {
                    return Convert.FromBase64String(marker.GetString() ?? "");
                }
            }
            if (Marker(e, "$num", out marker))
            {
                var text = marker.GetString() ?? "";
                double d;
                switch (text)
                {
                    case "NaN": d = double.NaN; break;
                    case "Infinity": d = double.PositiveInfinity; break;
                    case "-Infinity": d = double.NegativeInfinity; break;
                    case "-0": d = -0.0; break;
                    default: throw new ArgumentException("bad $num marker: " + text);
                }
                if (type == typeof(double)) return d;
                if (type == typeof(float)) return (float)d;
                if (type == typeof(decimal)) return (decimal)d;
                throw new ArgumentException("$num marker for " + type.Name);
            }
            if (Marker(e, "$repr", out marker))
            {
                return marker.GetString() ?? "";
            }
            if (type == typeof(string))
            {
                return e.ValueKind == JsonValueKind.String ? e.GetString() : e.GetRawText();
            }
            if (type == typeof(byte[]))
            {
                return Encoding.UTF8.GetBytes(e.GetString() ?? "");
            }
            if (type.IsArray)
            {
                if (e.ValueKind != JsonValueKind.Array) throw new ArgumentException("expected array for " + type.Name);
                var elem = type.GetElementType();
                var n = e.GetArrayLength();
                var array = Array.CreateInstance(elem, n);
                var i = 0;
                foreach (var item in e.EnumerateArray())
                {
                    array.SetValue(ConvertArg(item, elem, name + "[" + i + "]"), i);
                    i++;
                }
                return array;
            }
            if (type.IsGenericType)
            {
                var def = type.GetGenericTypeDefinition();
                var typeArgs = type.GetGenericArguments();
                if (def == typeof(List<>) || def == typeof(IList<>) || def == typeof(ICollection<>) ||
                    def == typeof(IReadOnlyList<>) || def == typeof(IReadOnlyCollection<>) || def == typeof(IEnumerable<>))
                {
                    if (e.ValueKind != JsonValueKind.Array) throw new ArgumentException("expected array for " + type.Name);
                    var list = (IList)Activator.CreateInstance(typeof(List<>).MakeGenericType(typeArgs[0]));
                    foreach (var item in e.EnumerateArray())
                    {
                        list.Add(ConvertArg(item, typeArgs[0], name));
                    }
                    return list;
                }
                if (def == typeof(HashSet<>) || def == typeof(ISet<>))
                {
                    if (e.ValueKind != JsonValueKind.Array) throw new ArgumentException("expected array for " + type.Name);
                    var set = Activator.CreateInstance(typeof(HashSet<>).MakeGenericType(typeArgs[0]));
                    var add = set.GetType().GetMethod("Add");
                    foreach (var item in e.EnumerateArray())
                    {
                        add.Invoke(set, new object[] { ConvertArg(item, typeArgs[0], name) });
                    }
                    return set;
                }
                if (def == typeof(Dictionary<,>) || def == typeof(IDictionary<,>) ||
                    def == typeof(IReadOnlyDictionary<,>))
                {
                    if (e.ValueKind != JsonValueKind.Object) throw new ArgumentException("expected object for " + type.Name);
                    if (typeArgs[0] != typeof(string))
                    {
                        throw new ArgumentException("JSON object keys are strings, not " + typeArgs[0].Name);
                    }
                    var dict = Activator.CreateInstance(typeof(Dictionary<,>).MakeGenericType(typeArgs));
                    var indexer = dict.GetType().GetProperty("Item");
                    foreach (var prop in e.EnumerateObject())
                    {
                        indexer.SetValue(dict, ConvertArg(prop.Value, typeArgs[1], name + "." + prop.Name), new object[] { prop.Name });
                    }
                    return dict;
                }
            }
            return JsonSerializer.Deserialize(e.GetRawText(), type, JsonOptions);
        }

        private static string Encode(object value)
        {
            return EncodeValue(value, 0);
        }

        private static string EncodeValue(object value, int depth)
        {
            if (value == null) return "null";
            if (value is string) return EncodeString((string)value);
            if (value is bool) return ((bool)value) ? "true" : "false";
            if (value is char) return EncodeString(value.ToString());
            if (value is byte[])
            {
                return "{\"$bytes\":" + Quote(Convert.ToBase64String((byte[])value)) + "}";
            }
            if (value is float) return EncodeFloat((float)value);
            if (value is double) return EncodeDouble((double)value);
            if (value is decimal) return Opaque(value.ToString());
            if (value is sbyte || value is byte || value is short || value is ushort ||
                value is int || value is uint || value is long || value is ulong)
            {
                return ((IFormattable)value).ToString(null, CultureInfo.InvariantCulture);
            }
            if (value is Enum) return EncodeString(value.ToString());
            if (value is IDictionary)
            {
                var b = new StringBuilder();
                b.Append('{');
                var first = true;
                foreach (DictionaryEntry entry in (IDictionary)value)
                {
                    if (!first) b.Append(',');
                    first = false;
                    b.Append(Quote(Convert.ToString(entry.Key, CultureInfo.InvariantCulture) ?? ""));
                    b.Append(':');
                    b.Append(EncodeValue(entry.Value, depth + 1));
                }
                b.Append('}');
                return b.ToString();
            }
            if (value is IEnumerable)
            {
                var b = new StringBuilder();
                b.Append('[');
                var first = true;
                foreach (var item in (IEnumerable)value)
                {
                    if (!first) b.Append(',');
                    first = false;
                    b.Append(EncodeValue(item, depth + 1));
                }
                b.Append(']');
                return b.ToString();
            }
            if (depth < 8)
            {
                var type = value.GetType();
                var members = type.GetProperties(BindingFlags.Public | BindingFlags.Instance);
                var fields = type.GetFields(BindingFlags.Public | BindingFlags.Instance);
                if (members.Length > 0 || fields.Length > 0)
                {
                    var b = new StringBuilder();
                    b.Append('{');
                    var first = true;
                    foreach (var p in members)
                    {
                        if (p.GetIndexParameters().Length != 0) continue;
                        object fieldValue;
                        try { fieldValue = p.GetValue(value); } catch (Exception) { continue; }
                        if (!first) b.Append(',');
                        first = false;
                        b.Append(Quote(p.Name));
                        b.Append(':');
                        b.Append(EncodeValue(fieldValue, depth + 1));
                    }
                    foreach (var f in fields)
                    {
                        if (!first) b.Append(',');
                        first = false;
                        b.Append(Quote(f.Name));
                        b.Append(':');
                        b.Append(EncodeValue(f.GetValue(value), depth + 1));
                    }
                    b.Append('}');
                    return b.ToString();
                }
            }
            return Opaque(value.ToString());
        }

        private static string Opaque(string text)
        {
            return "{\"$repr\":" + Quote(text ?? "") + "}";
        }

        private static string EncodeString(string text)
        {
            for (var i = 0; i < text.Length; i++)
            {
                var c = text[i];
                if (char.IsHighSurrogate(c) && i + 1 < text.Length && char.IsLowSurrogate(text[i + 1]))
                {
                    i++;
                    continue;
                }
                if (char.IsSurrogate(c))
                {
                    var units = new StringBuilder();
                    for (var j = 0; j < text.Length; j++)
                    {
                        if (j > 0) units.Append(',');
                        units.Append(((int)text[j]).ToString(CultureInfo.InvariantCulture));
                    }
                    return "{\"$utf16\":[" + units.ToString() + "]}";
                }
            }
            return Quote(text);
        }

        private static string EncodeFloat(float value)
        {
            if (float.IsNaN(value)) return "{\"$num\":\"NaN\"}";
            if (float.IsPositiveInfinity(value)) return "{\"$num\":\"Infinity\"}";
            if (float.IsNegativeInfinity(value)) return "{\"$num\":\"-Infinity\"}";
            if (value == 0f && double.IsNegative((double)value)) return "{\"$num\":\"-0\"}";
            return value.ToString("R", CultureInfo.InvariantCulture);
        }

        private static string EncodeDouble(double value)
        {
            if (double.IsNaN(value)) return "{\"$num\":\"NaN\"}";
            if (double.IsPositiveInfinity(value)) return "{\"$num\":\"Infinity\"}";
            if (double.IsNegativeInfinity(value)) return "{\"$num\":\"-Infinity\"}";
            if (value == 0.0 && double.IsNegative(value)) return "{\"$num\":\"-0\"}";
            return value.ToString("R", CultureInfo.InvariantCulture);
        }

        private static string Quote(string text)
        {
            return JsonSerializer.Serialize(text ?? "");
        }
    }
}
`
