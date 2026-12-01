package app

import "testing"

// TestGlobMatchKeepsLiteralRuleSemantics compares the doublestar-backed
// matcher with the original byte matcher. Effects rules treat `*` as crossing
// `/` and every other byte as literal; the library path must not change that.
func TestGlobMatchKeepsLiteralRuleSemantics(t *testing.T) {
	cases := []struct {
		pattern, text string
	}{
		{"/hooks/*", "/hooks/a/b"},
		{"/hooks/*", "/other"},
		{"/a*b", "/axxb"},
		{"/a*b", "/ax/xb"},
		{"/a*b", "/axx"},
		{"/x?", "/x?"},
		{"/x?", "/xa"},
		{"/a[bc]", "/a[bc]"},
		{"/a[bc]", "/ab"},
		{"/a{b,c}", "/a{b,c}"},
		{`/a\*b`, `/a\*b`},
		{`/a\*b`, "/axb"},
		{"*", ""},
		{"", ""},
		{"/ünïcode/*", "/ünïcode/路径"},
	}
	for _, c := range cases {
		got := globMatch(c.pattern, c.text)
		want := globMatchLiteral(c.pattern, c.text)
		if got != want {
			t.Fatalf("globMatch(%q,%q) = %v, literal matcher = %v", c.pattern, c.text, got, want)
		}
	}
}
