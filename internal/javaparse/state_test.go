package javaparse

import (
	"strings"
	"testing"
)

func TestJavaStateReasons(t *testing.T) {
	src := []byte(`package demo;

public final class Clock {
    private Clock() {}

    public static long now() {
        return System.currentTimeMillis();
    }

    public static String zone() {
        return ZoneId.systemDefault().toString();
    }

    public static String service() {
        return Service.getInstance().name();
    }

    public static int plain(int x) {
        return x + 1;
    }
}
`)
	unit := Parse("Clock.java", src)
	byName := map[string]string{}
	calls := map[string][]string{}
	for _, f := range unit.Funcs {
		byName[f.Name] = f.Kept
		calls[f.Name] = f.Calls
	}
	for _, want := range []string{"now", "zone", "service", "plain"} {
		if _, ok := byName[want]; !ok {
			t.Fatalf("missing function %s：%+v", want, byName)
		}
	}
	if !strings.HasPrefix(byName["now"], "reads the clock (") {
		t.Fatalf("now kept = %q", byName["now"])
	}
	if !strings.HasPrefix(byName["zone"], "reads the default locale (") {
		t.Fatalf("zone kept = %q", byName["zone"])
	}
	if !strings.HasPrefix(byName["service"], "reads app state (") {
		t.Fatalf("service kept = %q", byName["service"])
	}
	if byName["plain"] != "" {
		t.Fatalf("plain kept = %q", byName["plain"])
	}
	if len(calls["now"]) == 0 || !strings.Contains(calls["now"][0], "currentTimeMillis") {
		t.Fatalf("now calls = %+v", calls["now"])
	}
}

func TestJavaStaticMutableField(t *testing.T) {
	src := []byte(`package demo;

public final class Counter {
    private static int calls = 0;
    private static final int LIMIT = 10;

    public static int bump() {
        calls = calls + 1;
        return calls;
    }

    public static int plain(int calls) {
        return calls + LIMIT;
    }

    public static int local() {
        int calls = 3;
        return calls;
    }

    public static String text() {
        return "calls";
    }
}
`)
	unit := Parse("Counter.java", src)
	byName := map[string]string{}
	for _, f := range unit.Funcs {
		byName[f.Name] = f.Kept
	}
	if !strings.HasPrefix(byName["bump"], "reads app state (the static field `calls`)") {
		t.Fatalf("bump kept = %q", byName["bump"])
	}
	for _, name := range []string{"plain", "local", "text"} {
		if byName[name] != "" {
			t.Fatalf("%s kept = %q（参数/局部/字符串或 final 字段不应触发）", name, byName[name])
		}
	}
}

func TestJavaStaticFieldContext(t *testing.T) {
	src := []byte(`package demo;

public final class Counter {
    private static int count = 0;

    public static int thisRead() {
        return this.count;
    }

    public static int classRead() {
        return Counter.count;
    }

    public static int otherObject(Counter c) {
        return c.count;
    }

    public static int methodNamedCount() {
        return count();
    }

    public static int count() {
        return 7;
    }
}
`)
	unit := Parse("Counter.java", src)
	byName := map[string]string{}
	for _, f := range unit.Funcs {
		byName[f.Name] = f.Kept
	}
	for _, name := range []string{"thisRead", "classRead"} {
		if !strings.HasPrefix(byName[name], "reads app state (the static field `count`)") {
			t.Fatalf("%s kept = %q", name, byName[name])
		}
	}
	for _, name := range []string{"otherObject", "methodNamedCount", "count"} {
		if byName[name] != "" {
			t.Fatalf("%s kept = %q（不应触发）", name, byName[name])
		}
	}
}
