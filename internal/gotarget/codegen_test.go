package gotarget

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func testManifest() model.Manifest {
	return model.Manifest{
		Lang:        model.Python,
		Root:        "/repo",
		Unit:        "pkg/math.py",
		SourceRoot:  "/repo",
		Module:      "pkg.math",
		Package:     "mathx",
		GoModule:    "golang-anything.local/mathx",
		SourceLines: 20,
		Functions: []model.Func{{
			Name:   "add",
			GoName: "Add",
			Params: []model.Param{
				{Name: "a", Type: model.Type{Kind: model.Int}},
				{Name: "b", Type: model.Type{Kind: model.Int}},
			},
			Results:  []model.Type{{Kind: model.Int}},
			Fallible: true,
			Line:     3,
		}},
	}
}

func TestWritePort(t *testing.T) {
	dir := t.TempDir()
	if err := WritePort(testManifest(), dir, false); err != nil {
		t.Fatal(err)
	}
	port, err := os.ReadFile(filepath.Join(dir, "port.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"package mathx",
		"func Add(a int64, b int64) (int64, error)",
		`errors.New("尚未移植: add")`,
	} {
		if !strings.Contains(string(port), want) {
			t.Errorf("port.go missing %q:\n%s", want, port)
		}
	}
	gomod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gomod), "module golang-anything.local/mathx") {
		t.Errorf("go.mod = %s", gomod)
	}
	m, err := ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Functions) != 1 || m.Functions[0].GoName != "Add" {
		t.Fatalf("manifest = %+v", m)
	}
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated package does not build: %v\n%s", err, out)
	}

	if err := WritePort(testManifest(), dir, false); err == nil {
		t.Fatal("writing into a non-empty folder should fail")
	}
	if err := WritePort(testManifest(), dir, true); err != nil {
		t.Fatalf("--force should write: %v", err)
	}
}

func TestPortSkipsKept(t *testing.T) {
	m := testManifest()
	m.Functions = append(m.Functions, model.Func{
		Name: "later", GoName: "Later", Kept: "异步函数",
	})
	dir := t.TempDir()
	if err := WritePort(m, dir, false); err != nil {
		t.Fatal(err)
	}
	port, _ := os.ReadFile(filepath.Join(dir, "port.go"))
	if strings.Contains(string(port), "func Later(") {
		t.Fatalf("kept function was written:\n%s", port)
	}
}
