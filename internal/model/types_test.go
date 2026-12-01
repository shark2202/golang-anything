package model

import "testing"

func TestParsePyType(t *testing.T) {
	cases := []struct{ in, want string }{
		{"str", "string"},
		{"int", "int"},
		{"float", "float64"},
		{"bool", "bool"},
		{"bytes", "bytes"},
		{"list[int]", "[]int"},
		{"List[str]", "[]string"},
		{"Sequence[int]", "[]int"},
		{"dict[str, int]", "map[string]int"},
		{"Dict[str, float]", "map[string]float64"},
		{"Optional[str]", "opt[string]"},
		{"str | None", "opt[string]"},
		{"Union[int, None]", "opt[int]"},
		{"Any", "any"},
		{"object", "any"},
		{"None", "void"},
		{"tuple[int, ...]", "[]int"},
		{"Decimal", "opaque:Decimal"},
		{"set[int]", "opaque:set[int]"},
		{"'Forward'", "opaque:Forward"},
	}
	for _, c := range cases {
		if got := ParsePyType(c.in).String(); got != c.want {
			t.Errorf("ParsePyType(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseJavaType(t *testing.T) {
	cases := []struct{ in, want string }{
		{"String", "string"},
		{"CharSequence", "string"},
		{"int", "int32"},
		{"Integer", "int32"},
		{"long", "int64"},
		{"double", "float64"},
		{"float", "float32"},
		{"boolean", "bool"},
		{"byte[]", "bytes"},
		{"int[]", "[]int32"},
		{"String[][]", "[][]string"},
		{"List<String>", "[]string"},
		{"java.util.List<Integer>", "[]int32"},
		{"Map<String, Integer>", "map[string]int32"},
		{"Optional<Long>", "opt[int64]"},
		{"void", "void"},
		{"Object", "any"},
		{"Set<String>", "opaque:Set<String>"},
		{"char", "opaque:char"},
		{"java.time.Instant", "opaque:java.time.Instant"},
	}
	for _, c := range cases {
		if got := ParseJavaType(c.in).String(); got != c.want {
			t.Errorf("ParseJavaType(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCanonicalRoundTrip(t *testing.T) {
	values := []string{
		"string", "int", "int32", "int64", "float64", "float32", "bool", "bytes",
		"[]string", "[][]int64", "map[string]int64", "opt[string]", "opt[[]int32]", "any",
		"opaque:Decimal",
	}
	for _, want := range values {
		if got := ParseType(want).String(); got != want {
			t.Errorf("ParseType(%q).String() = %q", want, got)
		}
	}
}

func TestGoTypes(t *testing.T) {
	cases := []struct{ in, want string }{
		{"string", "string"},
		{"int", "int64"},
		{"int32", "int32"},
		{"int64", "int64"},
		{"float64", "float64"},
		{"bool", "bool"},
		{"bytes", "[]byte"},
		{"[]string", "[]string"},
		{"map[string]int64", "map[string]int64"},
		{"opt[string]", "*string"},
		{"any", "any"},
	}
	for _, c := range cases {
		if got := ParseType(c.in).GoType(); got != c.want {
			t.Errorf("ParseType(%q).GoType() = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestGoNames(t *testing.T) {
	names := map[string]string{
		"slugify":    "Slugify",
		"word_count": "WordCount",
		"getURL":     "GetURL",
	}
	for in, want := range names {
		if got := GoName(in); got != want {
			t.Errorf("GoName(%q) = %q, want %q", in, got, want)
		}
	}
	params := map[string]string{
		"max_length": "maxLength",
		"type":       "typeValue",
		"err":        "errValue",
		"ok":         "ok",
	}
	for in, want := range params {
		if got := GoParam(in); got != want {
			t.Errorf("GoParam(%q) = %q, want %q", in, got, want)
		}
	}
	if got := PackageName("textkit/slug.py"); got != "slug" {
		t.Errorf("PackageName = %q", got)
	}
	if got := PackageName("TextKit.java"); got != "textkit" {
		t.Errorf("PackageName = %q", got)
	}
}

func TestBridgeable(t *testing.T) {
	if ok, _ := ParseType("[]string").Bridgeable(); !ok {
		t.Fatal("[]string should bridge")
	}
	if ok, why := ParseType("opaque:Decimal").Bridgeable(); ok || why == "" {
		t.Fatalf("opaque type should be kept with a reason, got %v %q", ok, why)
	}
	if ok, _ := ParseType("map[int]string").Bridgeable(); ok {
		t.Fatal("non-string map keys should not bridge")
	}
}

func TestTSPostfixArraysWithTokenSpacing(t *testing.T) {
	for _, expr := range []string{"number[]", "number [ ]", "number[ ]", "Array<number>"} {
		typ := ParseTSType(expr)
		if typ.Kind != List || typ.Elem == nil || typ.Elem.Kind != Float64 {
			t.Fatalf("ParseTSType(%q) = %#v", expr, typ)
		}
		if ok, why := typ.Bridgeable(); !ok {
			t.Fatalf("ParseTSType(%q) 应可桥接：%s", expr, why)
		}
	}
}
