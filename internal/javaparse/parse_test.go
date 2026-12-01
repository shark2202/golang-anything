package javaparse

import "testing"

func TestParseMethods(t *testing.T) {
	src := `package com.example;

import java.util.List;

public final class Demo {
    private Demo() {}

    @Deprecated
    public static String pad(String s, int n) {
        return s;
    }

    public static int[] copy(int[] a) {
        return a;
    }

    public static void log(String message) {
        System.out.println(message);
    }

    public static List<String> words(String text) {
        return List.of(text.split("\\s+"));
    }

    public String instanceOnly(int x) {
        return "";
    }

    public static int over(int x) { return x; }
    public static int over(long x) { return 1; }

    private static void hidden() {}
}
`
	unit := Parse("src/com/example/Demo.java", []byte(src))
	if unit.Module != "com.example.Demo" {
		t.Fatalf("module = %q", unit.Module)
	}
	byName := map[string]int{}
	for i, fn := range unit.Funcs {
		byName[fn.Name] = i
	}
	pad := unit.Funcs[byName["pad"]]
	if len(pad.Params) != 2 || pad.Params[0].Type.String() != "string" || pad.Params[1].Type.String() != "int32" {
		t.Fatalf("pad params = %+v", pad.Params)
	}
	if len(pad.Results) != 1 || pad.Results[0].String() != "string" {
		t.Fatalf("pad results = %+v", pad.Results)
	}
	if !pad.Fallible || !pad.Static {
		t.Fatalf("pad fallible/static = %v/%v", pad.Fallible, pad.Static)
	}
	copyFn := unit.Funcs[byName["copy"]]
	if copyFn.Params[0].Type.String() != "[]int32" || copyFn.Results[0].String() != "[]int32" {
		t.Fatalf("copy = %+v", copyFn)
	}
	logFn := unit.Funcs[byName["log"]]
	if len(logFn.Results) != 0 {
		t.Fatalf("void result = %+v", logFn.Results)
	}
	words := unit.Funcs[byName["words"]]
	if words.Results[0].String() != "[]string" {
		t.Fatalf("words result = %s", words.Results[0])
	}
	if unit.Funcs[byName["instanceOnly"]].Kept != "非静态方法" {
		t.Fatalf("instanceOnly kept = %q", unit.Funcs[byName["instanceOnly"]].Kept)
	}
	if unit.Funcs[byName["over"]].Kept == "" {
		t.Fatal("overloads should be kept")
	}
	if _, ok := byName["hidden"]; ok {
		t.Fatal("private methods should not be exported")
	}
}

func TestParseVarargsAndThrows(t *testing.T) {
	src := `package demo;
public class A {
    public static String join(String sep, String... parts) throws Exception {
        return String.join(sep, parts);
    }
}
`
	unit := Parse("A.java", []byte(src))
	if len(unit.Funcs) != 1 {
		t.Fatalf("functions = %+v", unit.Funcs)
	}
	fn := unit.Funcs[0]
	if fn.Kept != "可变参数" {
		t.Fatalf("kept = %q", fn.Kept)
	}
	if !fn.Fallible {
		t.Fatal("throws should be fallible")
	}
}

func TestParseNoPublicClass(t *testing.T) {
	src := `package demo;
class Hidden {
    public static int f() { return 1; }
}
`
	unit := Parse("Hidden.java", []byte(src))
	if unit.Module != "" || len(unit.Funcs) != 0 {
		t.Fatalf("unit = %+v", unit)
	}
}

func TestParseRisks(t *testing.T) {
	src := `package demo;
public class A {
    public static int f(String s) {
        try {
            return Integer.parseInt(s);
        } catch (NumberFormatException e) {
            return 0;
        }
    }
}
`
	unit := Parse("A.java", []byte(src))
	titles := map[string]bool{}
	for _, r := range unit.Risks {
		titles[r.Title] = true
	}
	if !titles["异常"] {
		t.Fatalf("risks = %+v", unit.Risks)
	}
}

func TestMoreRisks(t *testing.T) {
	src := `package demo;
import java.util.HashMap;
import java.util.regex.Pattern;
import java.util.concurrent.Executor;

public class A {
    public static int f(String s, Pattern p) {
        Object o = null;
        Runnable r = () -> System.out.println((String) o);
        int h = o.hashCode() * 2;
        p.matcher(s).matches();
        Pattern.compile(p);
        Pattern.compile("a+");
        new HashMap<String, String>().get(s);
        return s.substring(1) + h;
    }
}
`
	unit := Parse("A.java", []byte(src))
	titles := map[string]bool{}
	for _, r := range unit.Risks {
		titles[r.Title] = true
	}
	for _, want := range []string{
		"空引用", "回调", "动态类型", "整数宽度与溢出", "动态正则",
		"Go regexp 缺少的正则特性", "哈希迭代顺序", "字符串偏移与切片", "并发",
	} {
		if !titles[want] {
			t.Fatalf("risks missing %q: %+v", want, unit.Risks)
		}
	}
}

// 字面量正则只有需要 RE2 之外的特性才报 regex-syntax；变量报 dynamic-regex，
// 导入 java.util.regex 本身等于 regex-syntax（与 rust-anything 的 AST 判断一致）。
func TestRegexLiteralOnlyWhenFancy(t *testing.T) {
	plain := Parse("A.java", []byte(`class A {
    public static boolean f(String s) {
        return s.matches("a+");
    }
}
`))
	for _, r := range plain.Risks {
		if r.Title == "Go regexp 缺少的正则特性" || r.Title == "动态正则" {
			t.Fatalf("plain literal flagged: %+v", plain.Risks)
		}
	}
	fancy := Parse("A.java", []byte(`class A {
    public static boolean f(String s) {
        return s.matches("(?=a)b");
    }
}
`))
	found := false
	for _, r := range fancy.Risks {
		if r.Title == "Go regexp 缺少的正则特性" {
			found = true
		}
	}
	if !found {
		t.Fatalf("fancy literal not flagged: %+v", fancy.Risks)
	}
	dynamic := Parse("A.java", []byte(`class A {
    public static boolean f(String s, String p) {
        return s.matches(p);
    }
}
`))
	found = false
	for _, r := range dynamic.Risks {
		if r.Title == "动态正则" {
			found = true
		}
	}
	if !found {
		t.Fatalf("computed pattern not flagged: %+v", dynamic.Risks)
	}
}

// 正则调用的模式写在下一行时仍会检查；内嵌在 if 里的 throw 也计入异常
// （rust-anything 数的是 throw_statement，不是行首）。
// 没有接收者的正则调用（同类方法或 static import）也按 method_invocation
// 计数；方法声明、字符串、字符和文本块不是代码。
func TestReceiverlessRegexAndLiteralsAreNotRisks(t *testing.T) {
	src := `import java.util.regex.Pattern;

class A {
    static String s = ".substring(0) null throw try replaceAll";
    static char pct = '%';
    static String block = """
        null throw .split( % x[0]
        """;

    String[] split(String s) { return new String[0]; }
    Pattern compile(String s, int flags) { return Pattern.compile("a"); }

    void f(String x, String p) {
        split(x);
        matches("(?<=a)b");
        matches(p);
        compile(p, 0);
        if (matches(x)) { return; }
        java.util.function.Supplier<Boolean> g = () -> matches(p);
    }
}
`
	unit := Parse("A.java", []byte(src))
	counts := map[string]int{}
	for _, r := range unit.Risks {
		counts[r.Title] += r.Count
	}
	if counts["Go regexp 缺少的正则特性"] != 2 {
		t.Fatalf("regex-syntax (import + fancy) = %d: %+v", counts["Go regexp 缺少的正则特性"], unit.Risks)
	}
	// split(x), matches(p) twice, compile(p, 0) and the lambda's matches(p).
	if counts["动态正则"] != 5 {
		t.Fatalf("dynamic regex = %d: %+v", counts["动态正则"], unit.Risks)
	}
	for _, title := range []string{"空引用", "异常", "字符串偏移与切片", "除法与取模"} {
		if counts[title] != 0 {
			t.Fatalf("%s from a literal/declaration: %+v", title, unit.Risks)
		}
	}
}

func TestMultiLineRegexAndEmbeddedException(t *testing.T) {
	src := `class A {
    static boolean f(String s) {
        if (s == null) throw new IllegalArgumentException("x");
        return Pattern.compile(
            "a(?=b)"
        ).matcher(s).find();
    }
}
`
	unit := Parse("A.java", []byte(src))
	counts := map[string]int{}
	for _, r := range unit.Risks {
		counts[r.Title] += r.Count
	}
	if counts["Go regexp 缺少的正则特性"] != 1 {
		t.Fatalf("regex-syntax count = %d: %+v", counts["Go regexp 缺少的正则特性"], unit.Risks)
	}
	if counts["异常"] != 1 {
		t.Fatalf("exceptions count = %d: %+v", counts["异常"], unit.Risks)
	}
	if counts["动态正则"] != 0 {
		t.Fatalf("literal pattern was dynamic: %+v", unit.Risks)
	}
}

func TestBodyOpen(t *testing.T) {
	src := `package com.example;

public final class Demo {
    @Deprecated
    public static String pad(String s, int n) {
        return s;
    }

    public static int oneLine(int x) { return x + 1; }

    public static void log(String message) throws java.io.IOException {
        System.out.println(message);
    }

    public static native int nativeOnly(int x);

    public static String braces(String text) {
        return "{not a body}";
    }
}
`
	unit := Parse("src/com/example/Demo.java", []byte(src))
	byName := map[string]int{}
	for i, fn := range unit.Funcs {
		byName[fn.Name] = i
	}
	for _, name := range []string{"pad", "oneLine", "log", "braces"} {
		fn := unit.Funcs[byName[name]]
		at, ok := BodyOpen([]byte(src), fn.Name, fn.Line)
		if !ok {
			t.Fatalf("BodyOpen(%s) 没有找到方法体", name)
		}
		if at <= 0 || at > len(src) || src[at-1] != '{' {
			t.Fatalf("BodyOpen(%s) = %d，不是左花括号之后", name, at)
		}
	}
	native := unit.Funcs[byName["nativeOnly"]]
	if _, ok := BodyOpen([]byte(src), native.Name, native.Line); ok {
		t.Fatal("nativeOnly 没有方法体，BodyOpen 不应成功")
	}
}
