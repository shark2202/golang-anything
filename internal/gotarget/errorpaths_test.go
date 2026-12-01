package gotarget

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func writeErrorSource(t *testing.T, rel, text string) string {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func sites(raises []Raise) []string {
	out := make([]string, len(raises))
	for i, r := range raises {
		out[i] = r.Export + " " + r.Site
	}
	return out
}

func TestRaisesFindsFailingExports(t *testing.T) {
	ts := "export function ok(x: number) {\n  return x\n}\nexport function parse(s: string) {\n  // throw in a comment\n  if (!s) { throw new Error('empty') }\n  return s\n}\n"
	root := writeErrorSource(t, "a.ts", ts)
	got := sites(Raises(model.Ts, root, "a.ts", []model.Func{{Name: "ok", Line: 1}, {Name: "parse", Line: 4}}))
	if len(got) != 1 || got[0] != "parse a.ts:6" {
		t.Fatalf("TS raises = %v", got)
	}

	py := "def ok(x):\n    return x\n\ndef parse(s):\n    if not s:\n        raise ValueError('empty')\n    return s\n"
	root = writeErrorSource(t, "a.py", py)
	got = sites(Raises(model.Python, root, "a.py", []model.Func{{Name: "ok", Line: 1}, {Name: "parse", Line: 4}}))
	if len(got) != 1 || got[0] != "parse a.py:6" {
		t.Fatalf("Python raises = %v", got)
	}

	rb := "module M\n  def self.ok(x)\n    x\n  end\n\n  def self.parse(s)\n    raise ArgumentError, 'empty' if s.empty?\n    s\n  end\nend\n"
	root = writeErrorSource(t, "a.rb", rb)
	got = sites(Raises(model.Ruby, root, "a.rb", []model.Func{{Name: "ok", Line: 2}, {Name: "parse", Line: 6}}))
	if len(got) != 1 || got[0] != "parse a.rb:7" {
		t.Fatalf("Ruby raises = %v", got)
	}

	java := "class A {\n  public static int ok(int x) { return x; }\n  public static int parse(String s) {\n    if (s.isEmpty()) throw new IllegalArgumentException(\"empty\");\n    return 1;\n  }\n}\n"
	root = writeErrorSource(t, "A.java", java)
	got = sites(Raises(model.Java, root, "A.java", []model.Func{{Name: "ok", Line: 2}, {Name: "parse", Line: 3}}))
	if len(got) != 1 || got[0] != "parse A.java:4" {
		t.Fatalf("Java raises = %v", got)
	}

	cSource := "int parse(const char *s) { return s ? 1 : -1; }\n"
	root = writeErrorSource(t, "a.c", cSource)
	if got := Raises(model.C, root, "a.c", []model.Func{{Name: "parse", Line: 1}}); len(got) != 0 {
		t.Fatalf("C raises = %v", sites(got))
	}
}

func TestRecordedErrorsAcceptsGoAndRustShapes(t *testing.T) {
	got := RecordedErrors(strings.Join([]string{
		`{"fn":"a","args":[],"ok":1}`,
		`{"fn":"b","args":[],"err":"ValueError: no"}`,
		`{"fn":"c","args":[],"error":{"name":"E"}}`,
		`{"fn":"d","args":[],"panic":"boom"}`,
		`{"fn":"e","results":[{"ok":1},{"error":{"name":"E"}}]}`,
		`{"class":"K","results":[{"error":{"name":"E"}}]}`,
		"",
	}, "\n"))
	for _, name := range []string{"b", "c", "d", "e", "K"} {
		if !got[name] {
			t.Errorf("RecordedErrors missing %q: %v", name, got)
		}
	}
	if got["a"] {
		t.Errorf("RecordedErrors counted a passing case: %v", got)
	}
}

func TestPanicsSkipsMarkersAndComments(t *testing.T) {
	port := strings.Join([]string{
		"func parsePort(s string) int {",
		"\tn := must(s)",
		"\t// INFALLIBLE: checked above",
		"\treturn n",
		"}",
		"",
		"func helper() int {",
		"\tpanic(\"boom\") // INFALLIBLE: literal",
		"}",
		"",
		"func later() {",
		"\tlog.Fatal(\"x\")",
		"}",
		"",
		"func clean() {",
		"\t// panic( in a comment",
		"\tos.Exit(0)",
		"}",
		"",
	}, "\n")
	found := Panics(port)
	if len(found) != 2 {
		t.Fatalf("Panics = %+v", found)
	}
	if found[0].Function != "later" || found[0].Line != 12 || found[0].What != "log.Fatal" {
		t.Errorf("first panic = %+v", found[0])
	}
	if found[1].Function != "clean" || found[1].Line != 17 || found[1].What != "os.Exit(" {
		t.Errorf("second panic = %+v", found[1])
	}
}

func TestChecksReportsUnreachedErrorPaths(t *testing.T) {
	root := writeErrorSource(t, "a.ts", "export function parse(s: string) {\n  if (!s) throw new Error('empty')\n  return s\n}\n")
	port := t.TempDir()
	m := model.Manifest{Lang: model.Ts, Root: root, Unit: "a.ts", Functions: []model.Func{{Name: "parse", GoName: "Parse", Line: 1}}}
	files := []string{filepath.Join(port, "port.go")}
	if err := os.WriteFile(files[0], []byte("package p\n\nfunc Parse(s string) (string, error) { return s, nil }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	checks := Checks(port, m, files)
	if len(checks) != 2 || checks[0].Name != "error cases" || checks[1].Name != "panic" {
		t.Fatalf("checks = %+v", checks)
	}
	if checks[0].Passed {
		t.Fatal("error cases should fail without a recorded failing case")
	}
	if !strings.Contains(checks[0].Detail, "parse 在 a.ts:2 失败") {
		t.Fatalf("detail = %q", checks[0].Detail)
	}

	if err := os.WriteFile(filepath.Join(port, "cases.jsonl"), []byte("{\"fn\":\"parse\",\"args\":[\"\"],\"err\":\"Error: empty\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	checks = Checks(port, m, files)
	if !checks[0].Passed || !strings.Contains(checks[0].Detail, "1 个") {
		t.Fatalf("error cases after recording = %+v", checks[0])
	}
}
