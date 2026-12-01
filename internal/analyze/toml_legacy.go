package analyze

// This file keeps the hand-written readers that the TOML library replaced.
// They remain as a fallback for manifests a strict TOML decoder rejects and
// as the reference side of the differential tests.

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func readPyprojectLegacy(text, dir string, pkg *packageInfo) {
	section := ""
	lines := strings.Split(text, "\n")
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") {
			section = strings.Trim(line, "[]")
			continue
		}
		if section == "project" {
			if m := pyNameRe.FindStringSubmatch(raw); len(m) == 2 && m[1] != "" {
				pkg.Name = normalizedPythonName(m[1])
			}
		}
	}
	// project.dependencies = ["requests>=2", ...]，可能跨多行。
	for _, entry := range tomlEntries(text, "project") {
		if entry.key != "dependencies" {
			continue
		}
		for _, spec := range tomlStringItems(entry.value) {
			if dep := requirementName(spec); dep != "" {
				pkg.Deps = append(pkg.Deps, dep)
			}
		}
	}
	// [project.optional-dependencies] 是一张表：每个组是运行时可选依赖
	// （extras）。它们不是默认安装的依赖，按开发/可选依赖记录。
	for _, entry := range tomlEntries(text, "project.optional-dependencies") {
		for _, spec := range tomlStringItems(entry.value) {
			if dep := requirementName(spec); dep != "" {
				pkg.DevDeps = append(pkg.DevDeps, dep)
			}
		}
	}
	// [tool.poetry.dependencies] 是一张表，键是包名。带引号的键（`"PyYAML"`）
	// 也按 TOML 字符串读取。
	for _, entry := range tomlEntries(text, "tool.poetry.dependencies") {
		if entry.key != "" && entry.key != "python" {
			pkg.Deps = append(pkg.Deps, normalizedPythonName(entry.key))
		}
	}
	// `[project] dynamic = ["dependencies"]` 的依赖由构建后端给出。能静态
	// 读取的常见形式都支持：setuptools 的 `{file = [...]}` 和 `{attr = ...}`，
	// 以及 flit/hatch/poetry/pdm 配置里直接列出的依赖。函数调用形式的后端
	// 钩子仍不执行。
	for _, entry := range tomlEntries(text, "tool.setuptools.dynamic") {
		if entry.key != "dependencies" {
			continue
		}
		for _, file := range tomlFileItems(entry.value) {
			pkg.Deps = append(pkg.Deps, requirementsFrom(filepath.Join(dir, filepath.FromSlash(file)), map[string]bool{})...)
		}
		for _, attr := range tomlAttrItems(entry.value) {
			pkg.Deps = append(pkg.Deps, attrRequirements(dir, attr)...)
		}
	}
	// flit: [tool.flit.metadata] requires = [...] and requires-extra.
	for _, entry := range tomlEntries(text, "tool.flit.metadata") {
		if entry.key != "requires" {
			continue
		}
		for _, spec := range tomlStringItems(entry.value) {
			if dep := requirementName(spec); dep != "" {
				pkg.Deps = append(pkg.Deps, dep)
			}
		}
	}
	for _, entry := range tomlEntries(text, "tool.flit.metadata.requires-extra") {
		for _, spec := range tomlStringItems(entry.value) {
			if dep := requirementName(spec); dep != "" {
				pkg.DevDeps = append(pkg.DevDeps, dep)
			}
		}
	}
	// hatch: [tool.hatch.metadata.hooks.requirements_txt] files = [...]
	for _, entry := range tomlEntries(text, "tool.hatch.metadata.hooks.requirements_txt") {
		if entry.key != "files" && entry.key != "filename" {
			continue
		}
		files := tomlStringItems(entry.value)
		if entry.key == "filename" {
			files = []string{unquoteToml(strings.TrimSpace(entry.value))}
		}
		for _, file := range files {
			pkg.Deps = append(pkg.Deps, requirementsFrom(filepath.Join(dir, filepath.FromSlash(file)), map[string]bool{})...)
		}
	}
	// poetry's dev groups and PDM's dev dependency tables.
	for _, entry := range tomlEntries(text, "tool.poetry.dev-dependencies") {
		if entry.key != "" && entry.key != "python" {
			pkg.DevDeps = append(pkg.DevDeps, normalizedPythonName(entry.key))
		}
	}
	for _, section := range tomlSections(text) {
		if strings.HasPrefix(section, "tool.poetry.group.") && strings.HasSuffix(section, ".dependencies") {
			for _, entry := range tomlEntries(text, section) {
				if entry.key != "" && entry.key != "python" {
					pkg.DevDeps = append(pkg.DevDeps, normalizedPythonName(entry.key))
				}
			}
		}
	}
	for _, entry := range tomlEntries(text, "tool.pdm.dev-dependencies") {
		for _, spec := range tomlStringItems(entry.value) {
			if dep := requirementName(spec); dep != "" {
				pkg.DevDeps = append(pkg.DevDeps, dep)
			}
		}
	}
	pkg.Deps = dedupeSorted(pkg.Deps)
	pkg.DevDeps = dedupeSorted(pkg.DevDeps)
}

// tomlEntry is one `key = value` in a TOML table, with a value that may span
// lines when it is an array or inline table.
type tomlEntry struct {
	key   string
	value string
}

// tomlEntries reads the entries of one TOML table. Only the small subset TOML
// used by packaging manifests is needed: sections, strings, arrays (including
// arrays split over lines) and inline tables. Values are returned verbatim so
// callers can extract the fields they understand.
func tomlEntries(text, section string) []tomlEntry {
	var out []tomlEntry
	current := ""
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(stripTomlComment(lines[i]))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			current = normalizeTomlSection(line[1 : len(line)-1])
			continue
		}
		if current != section {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = unquoteToml(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		for !tomlValueComplete(value) && i+1 < len(lines) {
			i++
			value += "\n" + strings.TrimSpace(stripTomlComment(lines[i]))
		}
		out = append(out, tomlEntry{key: key, value: value})
	}
	return out
}

func normalizeTomlSection(section string) string {
	s := strings.TrimSpace(section)
	s = strings.ReplaceAll(s, `"`, "")
	s = strings.ReplaceAll(s, `'`, "")
	return s
}

// tomlValueComplete reports whether brackets, braces and strings in value are
// balanced, so a multi-line array or inline table is read as one value.
func tomlValueComplete(value string) bool {
	var stack []byte
	var quote byte
	esc := false
	for i := 0; i < len(value); i++ {
		c := value[i]
		if quote != 0 {
			if esc {
				esc = false
			} else if c == '\\' && quote == '"' {
				esc = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[', '{':
			stack = append(stack, c)
		case ']':
			if len(stack) > 0 && stack[len(stack)-1] == '[' {
				stack = stack[:len(stack)-1]
			}
		case '}':
			if len(stack) > 0 && stack[len(stack)-1] == '{' {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return quote == 0 && len(stack) == 0
}

// tomlStringItems returns the string literals in a TOML array value.
func tomlStringItems(value string) []string {
	var out []string
	re := regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'`)
	for _, m := range re.FindAllString(value, -1) {
		out = append(out, unquoteToml(m))
	}
	return out
}

// tomlFileItems reads the `file = [...]` field of a setuptools dynamic
// dependency table.
func tomlFileItems(value string) []string {
	m := regexp.MustCompile(`(?s)\bfile\s*=\s*(\[[^\]]*\])`).FindStringSubmatch(value)
	if len(m) != 2 {
		return nil
	}
	return tomlStringItems(m[1])
}

// tomlAttrItems reads the `attr = "module.NAME"` field of a setuptools
// dynamic dependency table.
func tomlAttrItems(value string) []string {
	m := regexp.MustCompile(`(?s)\battr\s*=\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`).FindStringSubmatch(value)
	if len(m) != 2 {
		return nil
	}
	return []string{unquoteToml(m[1])}
}

// tomlSections lists the table names in a TOML document, normalized.
func tomlSections(text string) []string {
	re := regexp.MustCompile(`(?m)^\s*\[([^\]]+)\]`)
	seen := map[string]bool{}
	var out []string
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		name := normalizeTomlSection(m[1])
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// attrRequirements statically reads a setuptools `attr = "module.NAME"`
// dynamic dependency: the named module is read as source and its top-level

func parseGradleCatalogLegacy(text string) gradleVersionCatalog {
	out := gradleVersionCatalog{
		libraries: map[string]string{},
		bundles:   map[string][]string{},
		plugins:   map[string]string{},
	}
	for _, entry := range tomlEntries(text, "libraries") {
		alias := entry.key
		value := strings.TrimSpace(entry.value)
		if strings.HasPrefix(value, "{") {
			module := unquoteToml(tomlInlineValue(value, "module"))
			group := unquoteToml(tomlInlineValue(value, "group"))
			name := unquoteToml(tomlInlineValue(value, "name"))
			switch {
			case module != "":
				out.libraries[alias] = coordinate(module)
			case group != "" && name != "":
				out.libraries[alias] = group + ":" + name
			}
			continue
		}
		if coord := coordinate(unquoteToml(value)); coord != "" {
			out.libraries[alias] = coord
		}
	}
	for _, entry := range tomlEntries(text, "bundles") {
		out.bundles[entry.key] = tomlStringItems(entry.value)
	}
	for _, entry := range tomlEntries(text, "plugins") {
		value := strings.TrimSpace(entry.value)
		if strings.HasPrefix(value, "{") {
			if id := unquoteToml(tomlInlineValue(value, "id")); id != "" {
				out.plugins[entry.key] = id
			}
			continue
		}
		// Shorthand `id:version`; a plugin id never contains a colon.
		spec := unquoteToml(value)
		if id, _, ok := strings.Cut(spec, ":"); ok && id != "" {
			out.plugins[entry.key] = id
		}
	}
	return out
}

// tomlInlineValue reads `key = "value"` inside an inline table.
func tomlInlineValue(table, key string) string {
	re := regexp.MustCompile(`(?s)\b` + regexp.QuoteMeta(key) + `\s*=\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`)
	m := re.FindStringSubmatch(table)
	if len(m) != 2 {
		return ""
	}
	return m[1]
}

// stripTomlComment removes a `#` comment outside a string.
func stripTomlComment(line string) string {
	var quote byte
	esc := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '#':
			return line[:i]
		}
	}
	return line
}

// unquoteToml unwraps a basic or literal TOML string; other text is unchanged.
func unquoteToml(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if v, err := strconv.Unquote(s); err == nil {
			return v
		}
		return s[1 : len(s)-1]
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	return s
}

// withoutSlashComments 清空 `//` 与 `/* ... */` 注释，但保留字符串里的
