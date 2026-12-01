package analyze

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestReadPyprojectMatchesLegacyReader runs the TOML-library reader and the
// hand-written fallback on the same documents and requires identical package
// metadata. The corpus includes the repository's real pyproject fixture and
// the forms the legacy reader was written for.
func TestReadPyprojectMatchesLegacyReader(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "requirements-prod.txt", "requests>=2\n")
	writeFixture(t, dir, "src/demo/deps.py", "DEPS = [\"urllib3>=1\", \"idna\"]\n")

	existing, err := os.ReadFile(filepath.Join("..", "..", "testdata", "real", "python-colorsys", "pyproject.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"existing-fixture": string(existing),
		"project-and-extras": `[project]
name = "Demo_Pkg"
dependencies = [
    "requests[socks]>=2",
    "click",
]

[project.optional-dependencies]
dev = ["pytest>=7", "ruff"]
socks = ["PySocks"]
`,
		"poetry-groups-and-quoted-keys": `[tool.poetry.dependencies]
python = "^3.9"
"PyYAML" = "^6"
requests = { version = "2", extras = ["socks"] }
zope.interface = "^5"

[tool.poetry.group.dev.dependencies]
pytest = "^7"
`,
		"setuptools-dynamic": `[project]
name = "dyn"
dynamic = ["dependencies"]

[tool.setuptools.dynamic]
dependencies = {file = ["requirements-prod.txt"], attr = "demo.deps.DEPS"}
`,
		"flit-hatch-pdm": `[tool.flit.metadata]
requires = ["flit-dep>=1"]

[tool.flit.metadata.requires-extra]
test = ["pytest"]

[tool.hatch.metadata.hooks.requirements_txt]
files = ["requirements-prod.txt"]

[tool.pdm.dev-dependencies]
dev = ["pdm-dep", "ruff"]
`,
		"invalid-toml-falls-back": `[project]
name = "bad"
dependencies = ["requests"
`,
	}
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		text := cases[name]
		t.Run(name, func(t *testing.T) {
			library := &packageInfo{Name: "initial"}
			readPyproject(text, dir, library)
			legacy := &packageInfo{Name: "initial"}
			readPyprojectLegacy(text, dir, legacy)
			if library.Name != legacy.Name {
				t.Fatalf("name: library %q legacy %q", library.Name, legacy.Name)
			}
			if strings.Join(library.Deps, ",") != strings.Join(legacy.Deps, ",") {
				t.Fatalf("deps: library %v legacy %v", library.Deps, legacy.Deps)
			}
			if strings.Join(library.DevDeps, ",") != strings.Join(legacy.DevDeps, ",") {
				t.Fatalf("dev deps: library %v legacy %v", library.DevDeps, legacy.DevDeps)
			}
		})
	}
}

// TestParseGradleCatalogMatchesLegacyReader checks dotted aliases, bundles and
// plugin aliases against the hand-written scanner.
func TestParseGradleCatalogMatchesLegacyReader(t *testing.T) {
	cases := map[string]string{
		"plain": `[libraries]
gson = { module = "com.google.code.gson:gson", version.ref = "gson" }
junit = "junit:junit:4.13.2"
core = { group = "com.example", name = "core", version = "1" }

[bundles]
common = ["gson", "core"]

[plugins]
kotlin = { id = "org.jetbrains.kotlin.jvm", version.ref = "kotlin" }
shorthand = "org.example.build:1.2"
`,
		"dotted-aliases": `[libraries]
com.example.core = "com.example:core:1"
com.example.util = { module = "com.example:util", version = "2" }

[bundles]
com.example.bundle = ["com.example.core", "com.example.util"]
`,
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			got := parseGradleCatalog(text)
			want := parseGradleCatalogLegacy(text)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("catalog = %#v, legacy %#v", got, want)
			}
		})
	}
}
