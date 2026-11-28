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
