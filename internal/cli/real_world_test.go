package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang-anything/internal/proc"
)

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOfficialVercelMS(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/real/vercel-ms", repo)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "src/index.ts", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port, "--count", "120", "--inputs", filepath.Join(repo, "inputs.jsonl")); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
}

func TestOfficialColorsys(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/real/python-colorsys", repo)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "src/colorsys_pkg/colorsys.py", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port, "--count", "120"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
}

func TestOfficialJDK(t *testing.T) {
	_, _, ok := proc.FindJava()
	if !ok {
		t.Skip("no runnable JDK")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/real/java-jdk", repo)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "src/main/java/com/example/jdk/Jdk.java", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port, "--count", "120"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
}
