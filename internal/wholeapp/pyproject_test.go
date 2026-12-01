package wholeapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPyprojectEntriesMatchLegacyReader keeps the library reader and the
// textual fallback aligned, including document order across both script
// tables and quoted names.
func TestPyprojectEntriesMatchLegacyReader(t *testing.T) {
	cases := map[string]string{
		"poetry-before-project": `[tool.poetry.scripts]
"poetry tool" = "poetry_pkg.cli:main"

[project.scripts]
"project tool" = "project_pkg.cli:main"
`,
		"project-before-poetry": `[project.scripts]
"project tool" = "project_pkg.cli:main"

[tool.poetry.scripts]
"poetry tool" = "poetry_pkg.cli:main"
`,
		"invalid-toml": "[project.scripts]\n\"tool\" = \"pkg:main\"\n",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			got := pyprojectEntries(root)
			want := pyprojectEntriesLegacy(root)
			if len(got) != len(want) {
				t.Fatalf("entries = %+v, legacy %+v", got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("entry %d = %+v, legacy %+v", i, got[i], want[i])
				}
			}
			var names []string
			for _, entry := range got {
				names = append(names, entry.Name)
			}
			if strings.Join(names, ",") == "" {
				t.Fatalf("no entries parsed from %q", text)
			}
		})
	}
}
