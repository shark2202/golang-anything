package model

import "testing"

func TestParseCsharpType(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"string", "string"},
		{"System.String", "string"},
		{"int", "int32"},
		{"uint", "int64"},
		{"long", "int64"},
		{"short", "int32"},
		{"float", "float32"},
		{"double", "float64"},
		{"bool", "bool"},
		{"byte[]", "bytes"},
		{"int[]", "[]int32"},
		{"int[][]", "[][]int32"},
		{"int?", "opt[int32]"},
		{"Nullable<int>", "opt[int32]"},
		{"List<int>", "[]int32"},
		{"System.Collections.Generic.IEnumerable<string>", "[]string"},
		{"Dictionary<string, int>", "map[string]int32"},
		{"IReadOnlyDictionary<string, List<double>>", "map[string][]float64"},
		{"void", "void"},
		{"ref int", "int32"},
		{"params string[]", "[]string"},
	}
	for _, c := range cases {
		if got := ParseCsharpType(c.in).String(); got != c.want {
			t.Errorf("ParseCsharpType(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	opaque := []string{
		"decimal", "ulong", "char", "object", "dynamic",
		"Func<int, int>", "Task<string>", "Acme.Point", "(int, string)",
	}
	for _, in := range opaque {
		typ := ParseCsharpType(in)
		if typ.Opaque == "" {
			t.Errorf("ParseCsharpType(%q) is bridgeable: %s", in, typ)
			continue
		}
		if ok, _ := typ.Bridgeable(); ok {
			t.Errorf("ParseCsharpType(%q) still bridgeable", in)
		}
	}
}
