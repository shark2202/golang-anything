package analyze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

func makePort(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := gotarget.WriteManifest(dir, model.Manifest{
		Lang:    model.Python,
		Unit:    "slug.py",
		Package: "slug",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cases.jsonl"), []byte("{}\n{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPortsWithExtraCrates(t *testing.T) {
	root := t.TempDir()
	makePort(t, filepath.Join(root, "go", "inside"))
	extra := t.TempDir()
	makePort(t, filepath.Join(extra, "outside"))
	ports, err := PortsWith(root, []string{extra})
	if err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 {
		t.Fatalf("ports = %#v", ports)
	}
	var inside, outside bool
	for _, port := range ports {
		if port.Dir == "go/inside" && port.Cases == 2 {
			inside = true
		}
		if filepath.IsAbs(port.Dir) && strings.HasSuffix(port.Dir, filepath.Join("outside")) {
			outside = true
		}
	}
	if !inside || !outside {
		t.Fatalf("ports = %#v", ports)
	}
	file := filepath.Join(extra, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := PortsWith(root, []string{file}); err == nil {
		t.Fatal("--crates 文件应报错")
	}
}
