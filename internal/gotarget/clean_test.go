package gotarget

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanRemovesWorkDirs(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "go", "pkg", WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	dry, err := Clean(root, true)
	if err != nil || len(dry) != 1 {
		t.Fatalf("dry = %v, %v", dry, err)
	}
	if _, err := os.Stat(work); err != nil {
		t.Fatal("dry-run 不应删除")
	}
	if _, err := Clean(root, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatal("clean 应删除 WorkDir")
	}
}
