package analyze

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestNormalizedPythonNameMatchesPython compares PEP 503 normalization with
// CPython on names where Unicode casing differs from Go's simple ToLower:
// dotted capital I, capital sharp s and Greek final sigma.
func TestNormalizedPythonNameMatchesPython(t *testing.T) {
	python := "python3"
	if _, err := exec.LookPath(python); err != nil {
		python = "python"
		if _, err := exec.LookPath(python); err != nil {
			t.Skip("python is not installed")
		}
	}
	names := []string{"İ", "ẞ", "ΟΣ", "ΣΣ", "Foo_Bar.Baz", "a..b__c--d", "Straße"}
	script := "import re,sys\nfor s in sys.argv[1:]:\n    print(re.sub(r'[-_.]+', '-', s).lower())\n"
	args := append([]string{"-I", "-c", script}, names...)
	cmd := exec.Command(python, args...)
	// Windows 的 stdout 默认按 ANSI/控制台代码页编码，İ/ẞ/ΟΣ 会直接抛
	// UnicodeEncodeError（exit 1）。强制 Python 的 stdio 用 UTF-8。
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(names) {
		t.Fatalf("python returned %d lines for %d names: %q", len(lines), len(names), out)
	}
	for i, name := range names {
		if got := normalizedPythonName(name); got != lines[i] {
			t.Fatalf("normalizedPythonName(%q) = %q, CPython %q", name, got, lines[i])
		}
	}
}
