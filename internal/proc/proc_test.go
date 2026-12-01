package proc

import (
	"os"
	"testing"
)

// A Windows App Execution Alias can make LookPath("python3") succeed while
// running it fails. Overrides must be probed the same way, so a broken
// interpreter is skipped and the real one is still found.
func TestFindPythonSkipsNonWorkingOverride(t *testing.T) {
	if _, ok := FindPython(); !ok {
		t.Skip("no working python3/python")
	}
	real, ok := FindPython()
	if !ok {
		t.Fatal("FindPython stopped finding the real interpreter")
	}
	t.Setenv("GOLANG_ANYTHING_PYTHON", os.Args[0])
	path, ok := FindPython()
	if !ok {
		t.Fatal("FindPython did not fall back to a working interpreter")
	}
	if path == os.Args[0] {
		t.Fatalf("FindPython accepted the non-working override %q", path)
	}
	if path != real {
		t.Fatalf("FindPython = %q, want %q", path, real)
	}
}
