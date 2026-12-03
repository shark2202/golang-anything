package cli

import (
	"os"
	"path/filepath"
	"testing"

	"golang-anything/internal/proc"
)

// record keeps what a call printed and how it left its arguments for every
// supported language, not only C#; a port that drops either must fail diff.
func TestPythonEffectsCatchWrongPort(t *testing.T) {
	if _, ok := proc.FindPython(); !ok {
		t.Skip("no python3 or python")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "mod.py"), []byte(`def bump(xs: list[int]) -> None:
    xs[0] = xs[0] + 1


def shout(text: str) -> None:
    print(text)
`), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "mod.py", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	if code := run(t, "record", port, "--count", "8"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	good := `package mod

import "fmt"

func Bump(xs []int64) error {
	if len(xs) == 0 {
		return fmt.Errorf("IndexError: list index out of range")
	}
	xs[0]++
	return nil
}

func Shout(text string) error {
	fmt.Println(text)
	return nil
}
`
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("correct port diff 退出码 = %d", code)
	}
	wrong := `package mod

func Bump(xs []int64) error { return nil }

func Shout(text string) error { return nil }
`
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(wrong), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "diff", port); code == 0 {
		t.Fatal("diff accepted a port that dropped stdout and a mutation")
	}
}
