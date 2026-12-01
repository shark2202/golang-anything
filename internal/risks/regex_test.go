package risks

import "testing"

func TestNeedsFancy(t *testing.T) {
	cases := []struct {
		pattern, flags string
		want           bool
	}{
		{"(?<=a)b", "", true},
		{"(a)\\1", "", true},
		{"a", "y", true},
		{"[\\w\\d]+?", "g", false},
		{"(?<name>x)", "d", false},
		{"[\\1]", "", false},
		{"a+", "", false},
		{"(?:a|b)", "", false},
	}
	for _, c := range cases {
		if got := NeedsFancy(c.pattern, c.flags); got != c.want {
			t.Errorf("NeedsFancy(%q, %q) = %v, want %v", c.pattern, c.flags, got, c.want)
		}
	}
}

func TestFoldsDifferently(t *testing.T) {
	cases := []struct {
		pattern, flags string
		want           bool
	}{
		{"^(ms|secs?)$", "i", true},
		{"K", "gi", true},
		{"secs?", "iu", false},
		{"secs?", "g", false},
		{"\\s+\\d", "i", false},
		{"abc", "i", false},
	}
	for _, c := range cases {
		if got := FoldsDifferently(c.pattern, c.flags); got != c.want {
			t.Errorf("FoldsDifferently(%q, %q) = %v, want %v", c.pattern, c.flags, got, c.want)
		}
	}
}
