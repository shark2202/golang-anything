package analyze

import (
	"strings"

	"gopkg.in/yaml.v3"
)

// readCondaEnvironment reads a conda `environment.yml` (or `environment.yaml`)
// as a YAML manifest. The `dependencies:` list mixes conda specs with a `pip:`
// sub-list of PEP 508 requirements; both name Python distributions, so both
// feed the package dependency list. The environment name is not a package
// name and is deliberately ignored.
func readCondaEnvironment(text string, pkg *packageInfo) {
	var doc struct {
		Dependencies []any `yaml:"dependencies"`
	}
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return
	}
	for _, entry := range doc.Dependencies {
		switch value := entry.(type) {
		case string:
			if dep := condaDependencyName(value); dep != "" {
				pkg.Deps = append(pkg.Deps, dep)
			}
		case map[string]any:
			for _, raw := range yamlStrings(value["pip"]) {
				if dep := requirementName(raw); dep != "" {
					pkg.Deps = append(pkg.Deps, dep)
				}
			}
		}
	}
	pkg.Deps = dedupeSorted(pkg.Deps)
}

// condaDependencyName returns the distribution name of a conda spec:
// `conda-forge::numpy=1.24`, `numpy 1.24.*` and `numpy>=1.24` all name numpy.
// The interpreter and the pip bootstrap itself are not dependencies of the
// code being analyzed.
func condaDependencyName(spec string) string {
	spec = strings.TrimSpace(spec)
	if i := strings.Index(spec, "::"); i >= 0 {
		spec = spec[i+2:]
	}
	if i := strings.IndexAny(spec, " =<>!~"); i >= 0 {
		spec = spec[:i]
	}
	name := strings.TrimSpace(spec)
	switch strings.ToLower(name) {
	case "", "python", "pip":
		return ""
	}
	return normalizedPythonName(name)
}

// yamlStrings normalizes a YAML sequence of scalars decoded into `any`.
func yamlStrings(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
