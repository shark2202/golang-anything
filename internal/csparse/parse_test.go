package csparse

import (
	"testing"

	"golang-anything/internal/model"
)

const sample = `using System;
using System.Collections.Generic;
using System.Text.RegularExpressions;

namespace Acme.Text
{
    public static class Slug
    {
        private static int calls;
        public const int Limit = 10;

        public static int Add(int a, int b) { return a + b; }

        public static string Repeat(string text, int times = 2)
        {
            var result = "";
            for (var i = 0; i < times; i++) result += text;
            return result;
        }

        public static List<int> Nums(int? n, string[] xs, Dictionary<string, int> map)
        {
            return new List<int>();
        }

        public static int Bump()
        {
            calls++;
            return calls;
        }

        public static void Log(string message)
        {
            Console.WriteLine(message);
        }

        public static T Echo<T>(T value) { return value; }

        public static async System.Threading.Tasks.Task<int> Load() { return 1; }

        public static int Ref(ref int x) { return x; }

        public static int Twice(int x) { return x * 2; }
        public static string Twice(string x) { return x + x; }

        public static string Cut(string text)
        {
            try { return text.Substring(1); }
            catch (Exception) { throw; }
        }

        public void Instance() { }
    }

    public class Helper
    {
        public static bool Check(string text) { return Regex.IsMatch(text, "^a+$"); }
    }
}
`

func TestParseExports(t *testing.T) {
	unit := Parse("src/Slug.cs", []byte(sample))
	if unit.Lang != model.Csharp {
		t.Fatalf("lang = %s", unit.Lang)
	}
	if unit.Module != "Acme.Text" {
		t.Fatalf("module = %q", unit.Module)
	}
	byName := map[string]model.Func{}
	for _, fn := range unit.Funcs {
		byName[fn.Name] = fn
	}
	if fn := byName["Add"]; fn.Kept != "" || fn.Receiver != "Acme.Text.Slug" || !fn.Static {
		t.Fatalf("Add = %+v", fn)
	}
	if got := byName["Add"].Params[0].Type.Kind; got != model.Int32 {
		t.Fatalf("Add param kind = %v", got)
	}
	if got := byName["Add"].Results[0].Kind; got != model.Int32 {
		t.Fatalf("Add result kind = %v", got)
	}
	if fn := byName["Repeat"]; !fn.Params[1].HasDefault || fn.Kept != "" {
		t.Fatalf("Repeat = %+v", fn)
	}
	nums := byName["Nums"]
	if nums.Kept != "" {
		t.Fatalf("Nums kept: %s", nums.Kept)
	}
	if nums.Params[0].Type.Kind != model.Optional || nums.Params[0].Type.Elem.Kind != model.Int32 {
		t.Fatalf("Nums[0] = %v", nums.Params[0].Type)
	}
	if nums.Params[1].Type.Kind != model.List || nums.Params[1].Type.Elem.Kind != model.String {
		t.Fatalf("Nums[1] = %v", nums.Params[1].Type)
	}
	if nums.Params[2].Type.Kind != model.Map || nums.Params[2].Type.Elem.Kind != model.Int32 {
		t.Fatalf("Nums[2] = %v", nums.Params[2].Type)
	}
	for name, want := range map[string]string{
		"Bump":     "reads app state (the static field `calls`)",
		"Echo":     "泛型方法",
		"Load":     "异步（Task）",
		"Ref":      "有 ref/out 参数",
		"Twice":    "重载方法 Twice",
		"Instance": "非静态方法",
	} {
		if got := byName[name].Kept; got != want {
			t.Errorf("%s kept = %q, want %q", name, got, want)
		}
	}
	if fn := byName["Check"]; fn.Receiver != "Acme.Text.Helper" || fn.Kept != "" {
		t.Fatalf("Check = %+v", fn)
	}
	if len(unit.Classes) != 0 {
		t.Fatalf("C# classes must stay in C#: %+v", unit.Classes)
	}
}

func TestParseRisksAndUsings(t *testing.T) {
	unit := Parse("src/Slug.cs", []byte(sample))
	titles := map[string]bool{}
	for _, r := range unit.Risks {
		titles[r.Title] = true
	}
	for _, want := range []string{"正则特性", "哈希迭代顺序", "异常", "字符串偏移与切片"} {
		if !titles[want] {
			t.Errorf("missing risk %q in %+v", want, unit.Risks)
		}
	}
	usings := Usings(sample)
	want := []string{"System", "System.Collections.Generic", "System.Text.RegularExpressions"}
	if len(usings) != len(want) {
		t.Fatalf("usings = %v", usings)
	}
	for i := range want {
		if usings[i] != want[i] {
			t.Fatalf("usings[%d] = %q, want %q", i, usings[i], want[i])
		}
	}
}

func TestSyntaxErrorKeepsEverything(t *testing.T) {
	unit := Parse("src/Broken.cs", []byte("namespace X { public static class A { public static int F( { return 1; } }"))
	for _, fn := range unit.Funcs {
		if fn.Kept == "" {
			t.Errorf("%s was bridgeable from a file with a syntax error", fn.Name)
		}
	}
}

func TestFileScopedNamespace(t *testing.T) {
	unit := Parse("src/Root.cs", []byte(`namespace Acme.Root;
public static class Math2 { public static int Add(int a, int b) => a + b; }
`))
	if unit.Module != "Acme.Root" {
		t.Fatalf("module = %q", unit.Module)
	}
	if len(unit.Funcs) != 1 || unit.Funcs[0].Receiver != "Acme.Root.Math2" {
		t.Fatalf("funcs = %+v", unit.Funcs)
	}
}

func TestShapeCrossesAsJSONObject(t *testing.T) {
	shapes := map[string]Shape{}
	AddShapes(shapes, []byte(`namespace Acme;
public record Point(int X, int Y);
public class Plain { public string Name { get; set; } }
public static class Use {
    public static Point Move(Point p, int dx) => p;
    public static Plain Rename(Plain p) => p;
    public static decimal Bad(Point p) => p.X;
}
`))
	unit := ParseWith("src/Use.cs", []byte(`namespace Acme;
public static class Use {
    public static Point Move(Point p, int dx) => p;
    public static Plain Rename(Plain p) => p;
}
`), shapes)
	byName := map[string]model.Func{}
	for _, fn := range unit.Funcs {
		byName[fn.Name] = fn
	}
	if fn := byName["Move"]; fn.Kept != "" || fn.Params[0].Type.Kind != model.Map || fn.Results[0].Kind != model.Map {
		t.Fatalf("Move = %+v", fn)
	}
	if fn := byName["Rename"]; fn.Kept != "" {
		t.Fatalf("Rename kept: %s", fn.Kept)
	}
}

func TestInvalidShapesStayInCsharp(t *testing.T) {
	cases := map[string]string{
		"base":       `public class Bad : Base { public int X { get; set; } }`,
		"ctor":       `public class Bad { public Bad(int x) {} public int X { get; set; } }`,
		"field":      `public class Bad { public int X; }`,
		"generic":    `public class Bad<T> { public int X { get; set; } }`,
		"property":   `public class Bad { public int X { get { return 1; } set { } } }`,
		"getterOnly": `public class Bad { public int X { get; } }`,
		"member":     `public record Bad(decimal X);`,
	}
	for name, decl := range cases {
		shapes := map[string]Shape{}
		AddShapes(shapes, []byte("namespace N;"+decl+`
public static class Use { public static Bad Get(Bad b) => b; }`))
		unit := ParseWith("Use.cs", []byte("namespace N;"+decl+`
public static class Use { public static Bad Get(Bad b) => b; }`), shapes)
		if len(unit.Funcs) != 1 {
			t.Fatalf("%s: funcs = %+v", name, unit.Funcs)
		}
		if ok, _ := unit.Funcs[0].Bridgeable(); ok {
			t.Errorf("%s: Bad should stay in C#, got %+v", name, unit.Funcs[0])
		}
	}
	// The same name declared twice is invalid even when each declaration is plain.
	shapes := map[string]Shape{}
	AddShapes(shapes, []byte(`namespace A; public record Bad(int X);`))
	AddShapes(shapes, []byte(`namespace B; public record Bad(int X);`))
	src := []byte(`namespace C; public static class Use { public static Bad Get(Bad b) => b; }`)
	unit := ParseWith("Use.cs", src, shapes)
	if len(unit.Funcs) != 1 {
		t.Fatalf("duplicate Bad funcs = %+v", unit.Funcs)
	}
	if ok, _ := unit.Funcs[0].Bridgeable(); ok {
		t.Fatalf("duplicate Bad should stay in C#, got %+v", unit.Funcs[0])
	}
}
