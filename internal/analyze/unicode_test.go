package analyze

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang-anything/internal/proc"
)

// TestNormalizedPythonNameMatchesPython compares PEP 503 normalization with
// CPython on names where Unicode casing differs from Go's simple ToLower:
// dotted capital I, capital sharp s and Greek final sigma.
func TestNormalizedPythonNameMatchesPython(t *testing.T) {
	python, ok := proc.FindPython()
	if !ok {
		t.Skip("python is not installed")
	}
	names := []string{"İ", "ẞ", "ΟΣ", "ΣΣ", "Foo_Bar.Baz", "a..b__c--d", "Straße"}
	script := "import re,sys\nfor s in sys.argv[1:]:\n    print(re.sub(r'[-_.]+', '-', s).lower())\n"
	args := append([]string{"-I", "-X", "utf8", "-c", script}, names...)
	cmd := exec.Command(python, args...)
	// Windows 的 stdout 默认按 ANSI/控制台代码页编码，İ/ẞ/ΟΣ 会直接抛
	// UnicodeEncodeError（exit 1）。强制 Python 的 stdio 用 UTF-8。
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	out, err := cmd.Output()
	if err != nil {
		detail := err.Error()
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			detail += "：" + strings.TrimSpace(string(ee.Stderr))
		}
		t.Fatal(detail)
	}
	// Windows 的 Python 文本模式写 \r\n。
	normalized := strings.TrimSuffix(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) != len(names) {
		t.Fatalf("python returned %d lines for %d names: %q", len(lines), len(names), out)
	}
	for i, name := range names {
		if got := normalizedPythonName(name); got != lines[i] {
			t.Fatalf("normalizedPythonName(%q) = %q, CPython %q", name, got, lines[i])
		}
	}
}
