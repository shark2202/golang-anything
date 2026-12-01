package analyze

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// decodeTOML reads a manifest with the TOML library. The hand-written readers
// in toml_legacy.go remain the fallback for files the strict decoder rejects,
// and the reference side of the differential tests.
func decodeTOML(text string, doc *map[string]any) bool {
	*doc = map[string]any{}
	_, err := toml.Decode(text, doc)
	return err == nil
}

// tomlValueAt follows a key path through a decoded TOML document.
func tomlValueAt(doc map[string]any, keys ...string) (any, bool) {
	var value any = doc
	for _, key := range keys {
		table, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = table[key]
		if !ok {
			return nil, false
		}
	}
	return value, true
}

func tomlTableAt(doc map[string]any, keys ...string) map[string]any {
	value, _ := tomlValueAt(doc, keys...)
	table, _ := value.(map[string]any)
	return table
}

func tomlStringAt(doc map[string]any, keys ...string) (string, bool) {
	value, ok := tomlValueAt(doc, keys...)
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

// tomlStrings normalizes the string elements of a decoded TOML array.
func tomlStrings(value any) []string {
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

func tomlStringsAt(doc map[string]any, keys ...string) []string {
	value, _ := tomlValueAt(doc, keys...)
	return tomlStrings(value)
}

// readPyproject reads the packaging fields that name a package and its
// dependencies. The TOML library supplies quoting, escapes, multiline arrays
// and inline tables; the legacy scanner handles files it rejects.
func readPyproject(text, dir string, pkg *packageInfo) {
	var doc map[string]any
	if !decodeTOML(text, &doc) {
		readPyprojectLegacy(text, dir, pkg)
		return
	}
	if name, ok := tomlStringAt(doc, "project", "name"); ok && name != "" {
		pkg.Name = normalizedPythonName(name)
	}
	for _, spec := range tomlStringsAt(doc, "project", "dependencies") {
		if dep := requirementName(spec); dep != "" {
			pkg.Deps = append(pkg.Deps, dep)
		}
	}
	if table := tomlTableAt(doc, "project", "optional-dependencies"); table != nil {
		for _, group := range sortedMapKeys(table) {
			for _, spec := range tomlStrings(table[group]) {
				if dep := requirementName(spec); dep != "" {
					pkg.DevDeps = append(pkg.DevDeps, dep)
				}
			}
		}
	}
	if table := tomlTableAt(doc, "tool", "poetry", "dependencies"); table != nil {
		for _, key := range poetryDependencyKeys(table) {
			if key != "" && key != "python" {
				pkg.Deps = append(pkg.Deps, normalizedPythonName(key))
			}
		}
	}
	if table := tomlTableAt(doc, "tool", "setuptools", "dynamic", "dependencies"); table != nil {
		for _, file := range tomlStrings(table["file"]) {
			pkg.Deps = append(pkg.Deps, requirementsFrom(filepath.Join(dir, filepath.FromSlash(file)), map[string]bool{})...)
		}
		if attr, ok := table["attr"].(string); ok {
			pkg.Deps = append(pkg.Deps, attrRequirements(dir, attr)...)
		}
	}
	if table := tomlTableAt(doc, "tool", "flit", "metadata"); table != nil {
		for _, spec := range tomlStrings(table["requires"]) {
			if dep := requirementName(spec); dep != "" {
				pkg.Deps = append(pkg.Deps, dep)
			}
		}
	}
	if table := tomlTableAt(doc, "tool", "flit", "metadata", "requires-extra"); table != nil {
		for _, group := range sortedMapKeys(table) {
			for _, spec := range tomlStrings(table[group]) {
				if dep := requirementName(spec); dep != "" {
					pkg.DevDeps = append(pkg.DevDeps, dep)
				}
			}
		}
	}
	if table := tomlTableAt(doc, "tool", "hatch", "metadata", "hooks", "requirements_txt"); table != nil {
		files := tomlStrings(table["files"])
		if filename, ok := table["filename"].(string); ok {
			files = append(files, filename)
		}
		for _, file := range files {
			pkg.Deps = append(pkg.Deps, requirementsFrom(filepath.Join(dir, filepath.FromSlash(file)), map[string]bool{})...)
		}
	}
	if table := tomlTableAt(doc, "tool", "poetry", "dev-dependencies"); table != nil {
		for _, key := range poetryDependencyKeys(table) {
			if key != "" && key != "python" {
				pkg.DevDeps = append(pkg.DevDeps, normalizedPythonName(key))
			}
		}
	}
	if groups := tomlTableAt(doc, "tool", "poetry", "group"); groups != nil {
		for _, name := range sortedMapKeys(groups) {
			group, _ := groups[name].(map[string]any)
			deps := tomlTableAt(group, "dependencies")
			if deps == nil {
				continue
			}
			for _, key := range poetryDependencyKeys(deps) {
				if key != "" && key != "python" {
					pkg.DevDeps = append(pkg.DevDeps, normalizedPythonName(key))
				}
			}
		}
	}
	if table := tomlTableAt(doc, "tool", "pdm", "dev-dependencies"); table != nil {
		for _, group := range sortedMapKeys(table) {
			for _, spec := range tomlStrings(table[group]) {
				if dep := requirementName(spec); dep != "" {
					pkg.DevDeps = append(pkg.DevDeps, dep)
				}
			}
		}
	}
	pkg.Deps = dedupeSorted(pkg.Deps)
	pkg.DevDeps = dedupeSorted(pkg.DevDeps)
}

// poetryDependencyKeys lists the dependency names of a poetry table. TOML
// dotted keys (`zope.interface = "^5"`) decode to nested tables, while an
// inline table (`requests = { version = "2" }`) is one dependency, so only
// grouping tables are flattened.
func poetryDependencyKeys(table map[string]any) []string {
	var out []string
	var walk func(prefix string, table map[string]any)
	walk = func(prefix string, table map[string]any) {
		for _, key := range sortedMapKeys(table) {
			name := key
			if prefix != "" {
				name = prefix + "." + key
			}
			if child, ok := table[key].(map[string]any); ok && !poetryDescriptor(child) {
				walk(name, child)
				continue
			}
			out = append(out, name)
		}
	}
	walk("", table)
	return out
}

// poetryDescriptor reports whether a table is a dependency specification
// rather than a group created by a dotted dependency name.
func poetryDescriptor(table map[string]any) bool {
	for _, key := range []string{
		"version", "git", "path", "url", "branch", "rev", "tag", "extras",
		"optional", "markers", "python", "develop", "source",
		"allow-prereleases", "subdirectory",
	} {
		if _, ok := table[key]; ok {
			return true
		}
	}
	return false
}

// parseGradleCatalog reads gradle/libs.versions.toml with the TOML library.
func parseGradleCatalog(text string) gradleVersionCatalog {
	out := gradleVersionCatalog{
		libraries: map[string]string{},
		bundles:   map[string][]string{},
		plugins:   map[string]string{},
	}
	var doc map[string]any
	if !decodeTOML(text, &doc) {
		return parseGradleCatalogLegacy(text)
	}
	if table := tomlTableAt(doc, "libraries"); table != nil {
		for alias, value := range flattenCatalog(table) {
			switch entry := value.(type) {
			case string:
				if coord := coordinate(entry); coord != "" {
					out.libraries[alias] = coord
				}
			case map[string]any:
				module, _ := entry["module"].(string)
				group, _ := entry["group"].(string)
				name, _ := entry["name"].(string)
				switch {
				case module != "":
					if coord := coordinate(module); coord != "" {
						out.libraries[alias] = coord
					}
				case group != "" && name != "":
					out.libraries[alias] = group + ":" + name
				}
			}
		}
	}
	if table := tomlTableAt(doc, "bundles"); table != nil {
		for alias, value := range flattenCatalog(table) {
			if names := tomlStrings(value); names != nil {
				out.bundles[alias] = names
			}
		}
	}
	if table := tomlTableAt(doc, "plugins"); table != nil {
		for alias, value := range flattenCatalog(table) {
			switch entry := value.(type) {
			case string:
				if id, _, ok := strings.Cut(entry, ":"); ok && id != "" {
					out.plugins[alias] = id
				}
			case map[string]any:
				if id, ok := entry["id"].(string); ok && id != "" {
					out.plugins[alias] = id
				}
			}
		}
	}
	return out
}

// flattenCatalog turns dotted TOML keys back into the accessor aliases Gradle
// uses (`foo.bar` -> "foo.bar"). Inline tables that describe a library,
// bundle or plugin are leaves.
func flattenCatalog(table map[string]any) map[string]any {
	out := map[string]any{}
	var walk func(prefix string, table map[string]any)
	walk = func(prefix string, table map[string]any) {
		for key, value := range table {
			alias := key
			if prefix != "" {
				alias = prefix + "." + key
			}
			if child, ok := value.(map[string]any); ok && !catalogDescriptor(child) {
				walk(alias, child)
				continue
			}
			out[alias] = value
		}
	}
	walk("", table)
	return out
}

func catalogDescriptor(table map[string]any) bool {
	if _, ok := table["module"]; ok {
		return true
	}
	if _, ok := table["id"]; ok {
		return true
	}
	_, group := table["group"]
	_, name := table["name"]
	return group && name
}

// sortedKeys returns map keys in a deterministic order. The dependency lists
// are sorted at the end anyway; this keeps diagnostics and tests stable.
func sortedMapKeys(table map[string]any) []string {
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
