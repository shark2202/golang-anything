package obligations

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang-anything/internal/model"
	walkpkg "golang-anything/internal/walk"
)

// surfaceScan is what reading the source found: named obligations and the
// places where surface exists in a form the scanners cannot name.
type surfaceScan struct {
	items []Obligation
	sites []Unresolved
}

var (
	tsEnvRe        = regexp.MustCompile(`process\.env(?:\.([A-Za-z_$][\w$]*)|\[\s*['"]([^'"]+)['"]\s*\])`)
	tsCommandRe    = regexp.MustCompile(`\.command(?:Dir)?\s*\(\s*['"]([^'"]+)['"]`)
	tsOptionRe     = regexp.MustCompile(`\.(?:option|requiredOption|options)\s*\(\s*['"]([^'"]+)['"]`)
	tsArgumentRe   = regexp.MustCompile(`\.arguments?\s*\(\s*['"]([^'"]+)['"]`)
	tsRouteRe      = regexp.MustCompile(`\b(?:app|router|server|fastify|api)\.(get|post|put|patch|delete|all)\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]`)
	tsUseRe        = regexp.MustCompile(`\b(?:app|router)\.use\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]`)
	tsDynamicCmd   = regexp.MustCompile(`\.command(?:Dir)?\s*\(\s*[^'"\s]`)
	tsDynamicOpt   = regexp.MustCompile(`\.(?:option|requiredOption)\s*\(\s*[^'"\s]`)
	tsDynamicRoute = regexp.MustCompile(`\b(?:app|router|server|fastify|api)\.(?:get|post|put|patch|delete|all|route)\s*\(\s*[^'"` + "`" + `]`)
	tsArgv         = regexp.MustCompile(`\bprocess\.argv\b`)
	tsEnvAny       = regexp.MustCompile(`\bprocess\.env\b`)

	pyEnvRe        = regexp.MustCompile(`(?:os\.environ(?:\.get)?\s*[\[\(]\s*|os\.getenv\s*\(\s*)['"]([^'"]+)['"]`)
	pyAddArgRe     = regexp.MustCompile(`\.add_argument\s*\(\s*['"]([^'"]+)['"]`)
	pyAddParserRe  = regexp.MustCompile(`\.add_parser\s*\(\s*['"]([^'"]+)['"]`)
	pyClickOptRe   = regexp.MustCompile(`@\w+\.(?:option|argument)\s*\(\s*['"]([^'"]+)['"]`)
	pyCommandRe    = regexp.MustCompile(`@\w+\.command\s*\(\s*['"]?([^'")\s,]+)`)
	pyFlaskRe      = regexp.MustCompile(`@\w+\.route\s*\(\s*['"]([^'"]+)['"]`)
	pyFastAPIRe    = regexp.MustCompile(`@\w+\.(get|post|put|patch|delete)\s*\(\s*['"]([^'"]+)['"]`)
	pyDjangoRe     = regexp.MustCompile(`\b(?:path|re_path)\s*\(\s*['"]([^'"]+)['"]`)
	pyArgv         = regexp.MustCompile(`\bsys\.argv\b`)
	pyEnvAny       = regexp.MustCompile(`\bos\.environ\b|os\.getenv\b`)
	pyDynamicArg   = regexp.MustCompile(`\.add_argument\s*\(\s*[^'"\s]`)
	pyDynamicRoute = regexp.MustCompile(`@\w+\.route\s*\(\s*[^'"\s]`)
	pyMethodsRe    = regexp.MustCompile(`methods\s*=\s*\[([^\]]+)\]`)
)

// scanSurface reads the source files of the supported detector languages.
// Only forms the scanner names become obligations; every other form it sees is
// a site, so the family stays partial and cannot be attested away.
func scanSurface(root string, lang model.Lang) (surfaceScan, error) {
	var out surfaceScan
	exts := map[string]bool{}
	switch lang {
	case model.Ts:
		exts = map[string]bool{".ts": true, ".tsx": true, ".mts": true, ".cts": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true}
	case model.Python:
		exts = map[string]bool{".py": true}
	default:
		return out, nil
	}
	err := walkpkg.Walk(root, nil, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() || !exts[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
		switch lang {
		case model.Ts:
			scanTS(&out, rel, lines)
		case model.Python:
			scanPython(&out, rel, lines)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	sort.Slice(out.items, func(i, j int) bool { return out.items[i].ID < out.items[j].ID })
	return out, nil
}

func addScanItem(out *surfaceScan, o Obligation) {
	for _, existing := range out.items {
		if existing.ID == o.ID {
			return
		}
	}
	out.items = append(out.items, o)
}

func addSite(out *surfaceScan, family Family, file string, line int, reason string) {
	out.sites = append(out.sites, Unresolved{Family: family, Site: fmt.Sprintf("%s:%d", file, line), Reason: reason})
}

func scanTS(out *surfaceScan, file string, lines []string) {
	cliFile := false
	for _, line := range lines {
		if strings.Contains(line, "commander") || strings.Contains(line, "yargs") || strings.Contains(line, "minimist") || strings.Contains(line, "process.argv") {
			cliFile = true
			break
		}
	}
	for i, line := range lines {
		code := stripLineComment(line, "//")
		if m := tsEnvRe.FindAllStringSubmatch(code, -1); m != nil {
			for _, hit := range m {
				name := hit[1]
				if name == "" {
					name = hit[2]
				}
				addScanItem(out, Obligation{ID: "env:" + name, Family: FamilyEnv, Name: name, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
			}
		} else if tsEnvAny.MatchString(code) {
			addSite(out, FamilyEnv, file, i+1, "reads process.env in a form the scanner cannot name")
		}
		if cliFile {
			for _, hit := range tsCommandRe.FindAllStringSubmatch(code, -1) {
				name := firstWord(hit[1])
				if name != "" {
					addScanItem(out, Obligation{ID: "command:" + name, Family: FamilyCommand, Name: name, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
				}
			}
			for _, hit := range tsOptionRe.FindAllStringSubmatch(code, -1) {
				for _, flag := range flagNames(hit[1]) {
					addScanItem(out, Obligation{ID: "flag:" + flag, Family: FamilyFlag, Name: flag, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
				}
			}
			for _, hit := range tsArgumentRe.FindAllStringSubmatch(code, -1) {
				for _, arg := range flagNames(hit[1]) {
					addScanItem(out, Obligation{ID: "flag:" + arg, Family: FamilyFlag, Name: arg, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "positional"})
				}
			}
			if tsDynamicCmd.MatchString(code) {
				addSite(out, FamilyCommand, file, i+1, "declares a command whose name is not a string literal")
			}
			if tsDynamicOpt.MatchString(code) {
				addSite(out, FamilyFlag, file, i+1, "declares an option whose name is not a string literal")
			}
			if tsArgv.MatchString(code) {
				addSite(out, FamilyCommand, file, i+1, "reads process.argv directly; the commands and flags are built by hand")
			}
		}
		for _, hit := range tsRouteRe.FindAllStringSubmatch(code, -1) {
			method := strings.ToUpper(hit[1])
			path := normalizeRoutePath(hit[2])
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
		}
		if tsUseRe.MatchString(code) && strings.Contains(code, "use") {
			addSite(out, FamilyRoute, file, i+1, "mounts a router under a prefix; this Go target does not compose mount prefixes")
		}
		if tsDynamicRoute.MatchString(code) {
			addSite(out, FamilyRoute, file, i+1, "declares a route whose path is not a string literal")
		}
	}
}

func scanPython(out *surfaceScan, file string, lines []string) {
	for i, line := range lines {
		code := stripLineComment(line, "#")
		if m := pyEnvRe.FindAllStringSubmatch(code, -1); m != nil {
			for _, hit := range m {
				addScanItem(out, Obligation{ID: "env:" + hit[1], Family: FamilyEnv, Name: hit[1], Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
			}
		} else if pyEnvAny.MatchString(code) {
			addSite(out, FamilyEnv, file, i+1, "reads the environment in a form the scanner cannot name")
		}
		for _, hit := range pyAddArgRe.FindAllStringSubmatch(code, -1) {
			for _, name := range pyFlagNames(hit[1]) {
				detail := "source"
				if !strings.HasPrefix(name, "-") {
					detail = "positional"
				}
				name = strings.TrimLeft(name, "-")
				if name != "" {
					addScanItem(out, Obligation{ID: "flag:" + name, Family: FamilyFlag, Name: name, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: detail})
				}
			}
		}
		if pyDynamicArg.MatchString(code) {
			addSite(out, FamilyFlag, file, i+1, "declares an argument whose name is not a string literal")
		}
		for _, hit := range pyAddParserRe.FindAllStringSubmatch(code, -1) {
			addScanItem(out, Obligation{ID: "command:" + firstWord(hit[1]), Family: FamilyCommand, Name: firstWord(hit[1]), Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
		}
		for _, hit := range pyClickOptRe.FindAllStringSubmatch(code, -1) {
			for _, name := range pyFlagNames(hit[1]) {
				name = strings.TrimLeft(name, "-")
				if name != "" {
					addScanItem(out, Obligation{ID: "flag:" + name, Family: FamilyFlag, Name: name, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
				}
			}
		}
		if m := pyCommandRe.FindStringSubmatch(code); m != nil && m[1] != "" && m[1] != ")" {
			addScanItem(out, Obligation{ID: "command:" + m[1], Family: FamilyCommand, Name: m[1], Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
		}
		for _, hit := range pyFlaskRe.FindAllStringSubmatch(code, -1) {
			methods := []string{"GET"}
			if mm := pyMethodsRe.FindStringSubmatch(code); mm != nil {
				methods = nil
				for _, method := range strings.Split(mm[1], ",") {
					method = strings.Trim(strings.TrimSpace(method), `"'`)
					if method != "" {
						methods = append(methods, strings.ToUpper(method))
					}
				}
			}
			for _, method := range methods {
				path := normalizeRoutePath(hit[1])
				addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
			}
		}
		if pyDynamicRoute.MatchString(code) {
			addSite(out, FamilyRoute, file, i+1, "declares a route whose path is not a string literal")
		}
		for _, hit := range pyFastAPIRe.FindAllStringSubmatch(code, -1) {
			method := strings.ToUpper(hit[1])
			path := normalizeRoutePath(hit[2])
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
		}
		for _, hit := range pyDjangoRe.FindAllStringSubmatch(code, -1) {
			path := normalizeRoutePath(hit[1])
			addScanItem(out, Obligation{ID: "route:GET " + path, Family: FamilyRoute, Name: "GET " + path, Site: fmt.Sprintf("%s:%d", file, i+1), Detail: "source"})
		}
		if pyArgv.MatchString(code) {
			addSite(out, FamilyCommand, file, i+1, "reads sys.argv directly; the commands and flags are built by hand")
		}
	}
}

func stripLineComment(line, marker string) string {
	inString := byte(0)
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inString != 0 {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == inString {
				inString = 0
			}
			continue
		}
		if c == '\'' || c == '"' || c == '`' {
			inString = c
			continue
		}
		if strings.HasPrefix(line[i:], marker) {
			return line[:i]
		}
	}
	return line
}

// flagNames reads the aliases in a CLI option spec: `-p, --port <number>`.
func flagNames(spec string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == ',' || r == '|' || r == ' ' || r == '\t' }) {
		if !strings.HasPrefix(part, "-") {
			continue
		}
		part = strings.TrimLeft(part, "-")
		for i, r := range part {
			if !(r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				part = part[:i]
				break
			}
		}
		if part != "" && !contains(out, part) {
			out = append(out, part)
		}
	}
	return out
}

// pyFlagNames also reads positionals (a Python argument without leading -).
func pyFlagNames(spec string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == ',' || r == '|' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !strings.HasPrefix(part, "-") {
			if i := strings.IndexAny(part, " <["); i >= 0 {
				part = part[:i]
			}
		}
		if part != "" && !contains(out, part) {
			out = append(out, part)
		}
	}
	return out
}

func firstWord(s string) string {
	s = strings.TrimSpace(s)
	for i, r := range s {
		if r == ' ' || r == '\t' || r == '<' || r == '[' || r == '(' {
			return s[:i]
		}
	}
	return s
}

func normalizeRoutePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if len(path) > 1 {
		path = strings.TrimRight(path, "/")
	}
	return path
}

// routeMatches reports whether a concrete recorded path is served by a source
// route template.
func routeMatches(template, path string) bool {
	t := strings.Split(normalizeRoutePath(template), "/")
	p := strings.Split(normalizeRoutePath(path), "/")
	if len(t) != len(p) {
		return false
	}
	for i := range t {
		seg := t[i]
		switch {
		case seg == p[i], seg == "*":
		case strings.HasPrefix(seg, ":"), strings.HasPrefix(seg, "{"):
		case strings.HasPrefix(seg, "<") && strings.HasSuffix(seg, ">"):
		default:
			return false
		}
	}
	return true
}
