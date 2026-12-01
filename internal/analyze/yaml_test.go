package analyze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"golang-anything/internal/model"
)

// TestCondaEnvironmentManifest reads the YAML forms conda uses: plain specs,
// channel prefixes, space-separated versions and a nested pip list.
func TestCondaEnvironmentManifest(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "environment.yml", `name: demo
channels:
  - conda-forge
dependencies:
  - python=3.11
  - conda-forge::numpy=1.24
  - pandas 2.0.*
  - pip
  - pip:
      - requests>=2
      - "PyYAML>=5"
`)
	writeFixture(t, root, "app.py", "def f(x):\n    return x\n")

	pkgs := discoverPackages(root, model.Python)
	if len(pkgs) != 1 {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "numpy,pandas,pyyaml,requests" {
		t.Fatalf("deps = %s", got)
	}
}

// TestCondaEnvironmentYamlExtension checks the second accepted spelling and
// that a project manifest still wins for the package name.
func TestCondaEnvironmentYamlExtension(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "environment.yaml", "dependencies:\n  - scipy=1.11\n")
	writeFixture(t, root, "pyproject.toml", "[project]\nname = \"Demo_Pkg\"\n")
	writeFixture(t, root, "app.py", "def f(x):\n    return x\n")

	pkgs := discoverPackages(root, model.Python)
	if len(pkgs) != 1 || pkgs[0].Name != "demo-pkg" {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "scipy" {
		t.Fatalf("deps = %s", got)
	}
}

// TestCondaEnvironmentSelectsPython checks that a conda manifest is enough to
// identify a project as Python when other manifests are absent.
func TestCondaEnvironmentSelectsPython(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "environment.yml", "dependencies:\n  - numpy\n")
	writeFixture(t, root, "app.py", "def f(x):\n    return x\n")
	report, err := Analyze(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Language != "python" {
		t.Fatalf("language = %q", report.Language)
	}
}

// TestRepositoryWorkflowParsesWithYAML checks the adopted decoder against an
// existing YAML fixture in the repository.
func TestRepositoryWorkflowParsesWithYAML(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "test.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Jobs map[string]any `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, job := range []string{"test", "macos", "windows"} {
		if _, ok := doc.Jobs[job]; !ok {
			t.Fatalf("workflow lost job %q", job)
		}
	}
}
