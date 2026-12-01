package analyze

import (
	"testing"

	"golang-anything/internal/model"
)

func TestSyntaxErrorHeuristics(t *testing.T) {
	cases := []struct {
		name string
		lang model.Lang
		src  string
		bad  bool
	}{
		{"python docstring", model.Python, "def f(x):\n    \"\"\"doc\"\"\"\n    return x\n", false},
		{"python unterminated quote", model.Python, "def f(x):\n    return \"oops\n", true},
		{"python unterminated triple", model.Python, "def f(x):\n    \"\"\"oops\n", true},
		{"python continuation", model.Python, "x = \"a\\\nb\"\n", false},
		{"java string", model.Java, "class A { String s = \"x\"; }\n", false},
		{"java unterminated string", model.Java, "class A { String s = \"x; }\n", true},
		{"java unterminated block comment", model.Java, "class A { /* x }\n", true},
		{"java text block", model.Java, "class A { String s = \"\"\"\nline\n\"\"\"; }\n", false},
		{"ts template", model.Ts, "const s = `one\ntwo`;\n", false},
		{"ts unterminated template", model.Ts, "const s = `one\ntwo;\n", true},
		{"comment quotes do not open strings", model.Java, "class A { // \"x\n int y; }\n", false},
		{"ruby stays conservative", model.Ruby, "def f(x)\n  x\n", false},
	}
	for _, c := range cases {
		if got := syntaxError(c.lang, c.src); got != c.bad {
			t.Errorf("%s: syntaxError = %v, want %v", c.name, got, c.bad)
		}
	}
}
