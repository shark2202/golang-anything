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

type surfaceScan struct {
	items        []Obligation
	sites        []Unresolved
	django       map[string]bool
	djangoRoutes []djangoRoute
	includes     map[string][]djangoInclude
}

type djangoRoute struct {
	obligation Obligation
	file       string
}

type djangoInclude struct {
	prefix string
	module string
	line   int
}

var (
	tsEnvRe         = regexp.MustCompile(`(process|Bun|import\.meta)\.env(?:\.([A-Za-z_$][\w$]*)|\[\s*['"]([^'"]+)['"]\s*\])`)
	tsEnvDestruct   = regexp.MustCompile(`(?:const|let|var)\s*\{([^}]+)\}\s*=\s*process\.env`)
	tsDenoEnvGet    = regexp.MustCompile(`\bDeno\.env\.(?:get|has)\s*\(\s*['"]([^'"]+)['"]`)
	tsEnvAlias      = regexp.MustCompile(`(?:const|let|var)\s*\{\s*env\b[^}]*\}\s*=\s*process\b|import\s*\{\s*env\b[^}]*\}\s*from\s*['"](?:node:)?process['"]`)
	tsViteConstants = map[string]bool{"DEV": true, "PROD": true, "MODE": true, "BASE_URL": true, "SSR": true}
	tsCommandRe     = regexp.MustCompile(`\.command(?:Dir)?\s*\(\s*['"]([^'"]+)['"]`)
	tsNewCommandRe  = regexp.MustCompile(`new\s+Command\s*\(\s*['"]([^'"]+)['"]`)
	tsOptionRe      = regexp.MustCompile(`\.(?:option|requiredOption|options)\s*\(\s*['"]([^'"]+)['"]`)
	tsNewOptionRe   = regexp.MustCompile(`new\s+Option\s*\(\s*['"]([^'"]+)['"]`)
	tsArgumentRe    = regexp.MustCompile(`\.arguments?\s*\(\s*['"]([^'"]+)['"]`)
	tsRouteRe       = regexp.MustCompile(`\b([A-Za-z_$][\w$]*)\.(get|post|put|patch|delete|all)\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]`)
	tsArrayRouteRe  = regexp.MustCompile(`\b([A-Za-z_$][\w$]*)\.(get|post|put|patch|delete|all)\s*\(\s*\[([^\]]+)\]`)
	tsRouteChainRe  = regexp.MustCompile(`\b([A-Za-z_$][\w$]*)\.route\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]`)
	tsUseRe         = regexp.MustCompile(`\b([A-Za-z_$][\w$]*)\.use\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]\s*,\s*([A-Za-z_$][\w$]*)`)
	tsRouterDecl    = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:express\.)?(?:Router|express\.Router)\s*\(`)
	tsFastifyReg    = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.register\s*\(\s*([A-Za-z_$][\w$]*)\s*,\s*\{[^}]*prefix\s*:\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsKoaRouter     = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*new\s+Router\s*\(\s*\{[^}]*prefix\s*:\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsKoaPrefix     = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.prefix\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsHonoBase      = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.basePath\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsHonoDecl      = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*new\s+Hono\s*\(`)
	tsRoutesMount   = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.use\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]\s*,\s*([A-Za-z_$][\w$]*)\.routes\s*\(`)
	tsHonoMount     = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.route\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]\s*,\s*([A-Za-z_$][\w$]*)`)
	tsDynamicCmd    = regexp.MustCompile(`\.command(?:Dir)?\s*\(\s*[^'"\s]`)
	tsDynamicOpt    = regexp.MustCompile(`\.(?:option|requiredOption)\s*\(\s*[^'"\s]`)
	tsDynamicRoute  = regexp.MustCompile(`\b[A-Za-z_$][\w$]*\.(?:get|post|put|patch|delete|all|route)\s*\(\s*[^'"` + "`" + `\[]`)
	tsArgv          = regexp.MustCompile(`\bprocess\.argv\b`)
	tsEnvAny        = regexp.MustCompile(`\b(?:process|Bun|Deno|import\.meta)\.env\b`)
	tsCLIImport     = regexp.MustCompile(`(?:from\s+['"](?:commander|yargs|minimist|cac|meow)['"]|require\s*\(\s*['"](?:commander|yargs|minimist|cac|meow)['"]\s*\))`)
	tsUnreadCLI     = regexp.MustCompile(`(?:from\s+['"](?:cac|meow|minimist)['"]|require\s*\(\s*['"](?:cac|meow|minimist)['"]\s*\))`)
	tsOptionsObj    = regexp.MustCompile(`\.options\s*\(\s*\{`)
	tsFastifyRoute  = regexp.MustCompile(`\.route\s*\(\s*\{[^}]*method\s*:\s*['` + "`" + `"]([A-Za-z]+)['` + "`" + `"][^}]*url\s*:\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsController    = regexp.MustCompile(`@Controller\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsNestRoute     = regexp.MustCompile(`@(Get|Post|Put|Patch|Delete|All)\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsNestEmpty     = regexp.MustCompile(`@(Get|Post|Put|Patch|Delete|All)\s*\(\s*\)`)

	pyEnvBase           = `(?:os\.)?(?:environ(?:\.get)?\s*[\[\(]\s*|getenv\s*\(\s*)['"]([^'"]+)['"]`
	pyFromOSRe          = regexp.MustCompile(`^from\s+os\s+import\s+(.+)$`)
	pyAddArgRe          = regexp.MustCompile(`\.add_argument\s*\((.*)$`)
	pyAddParser         = regexp.MustCompile(`\.add_parser\s*\(\s*['"]([^'"]+)['"]`)
	pyClickCmd          = regexp.MustCompile(`@[A-Za-z_][\w.]*\.(?:command|group)\s*(?:\(\s*['"]([^'"]+)['"]|\()?`)
	pyClickOpt          = regexp.MustCompile(`@[A-Za-z_][\w.]*\.(option|argument)\s*\((.*)$`)
	pyOptparse          = regexp.MustCompile(`\.add_option\s*\((.*)$`)
	pyTyperParam        = regexp.MustCompile(`@[A-Za-z_][\w.]*\.command.*$`)
	pyDefLine           = regexp.MustCompile(`^\s*(?:async\s+)?def\s+[A-Za-z_][\w]*\s*\((.*)$`)
	pyFlaskRule         = regexp.MustCompile(`add_url_rule\s*\(\s*['"]([^'"]+)['"]`)
	pyAPIRoute          = regexp.MustCompile(`@([A-Za-z_][\w.]*)\.api_route\s*\(\s*['"]([^'"]+)['"]`)
	pyStarlette         = regexp.MustCompile(`\bRoute\s*\(\s*['"]([^'"]+)['"]`)
	pyStarMount         = regexp.MustCompile(`\bMount\s*\(\s*['"]([^'"]+)['"]`)
	pyAioAdd            = regexp.MustCompile(`\.add_(get|post|put|patch|delete)\s*\(\s*['"]([^'"]+)['"]`)
	pyAioRoute          = regexp.MustCompile(`\.add_route\s*\(\s*['"]([A-Za-z]+)['"]\s*,\s*['"]([^'"]+)['"]`)
	pyWebRoute          = regexp.MustCompile(`\bweb\.(get|post|put|patch|delete)\s*\(\s*['"]([^'"]+)['"]`)
	pyAioRoutes         = regexp.MustCompile(`\.add_routes\s*\(`)
	pyTyperCmd          = regexp.MustCompile(`@[A-Za-z_][\w.]*\.command\s*\(\s*(?:name\s*=\s*)?['"]?([^'")\s,]*)`)
	pyFlaskRoute        = regexp.MustCompile(`@([A-Za-z_][\w.]*)\.route\s*\(\s*['"]([^'"]+)['"]`)
	pyFlaskShort        = regexp.MustCompile(`@([A-Za-z_][\w.]*)\.(get|post|put|patch|delete)\s*\(\s*['"]([^'"]+)['"]`)
	pyFastAPI           = regexp.MustCompile(`@([A-Za-z_][\w.]*)\.(get|post|put|patch|delete)\s*\(\s*['"]([^'"]+)['"]`)
	pyArgv              = regexp.MustCompile(`\bsys\.argv\b`)
	pyFromSysRe         = regexp.MustCompile(`^from\s+sys\s+import\s+(.+)$`)
	pyArgvConsumeDirect = regexp.MustCompile(`\bparse_(?:known_)?args\s*\(\s*(?:sys\.)?argv\b`)
	pyArgvConsumeNamed  = regexp.MustCompile(`\bparse_(?:known_)?args\s*\(\s*([A-Za-z_]\w*)\s*[,)]`)
	pyArgvAssign        = regexp.MustCompile(`^\s*([A-Za-z_]\w*)\s*=\s*(?:sys\.)?argv\b`)
	pyArgvZero          = regexp.MustCompile(`\b(?:sys\.)?argv\s*\[\s*0\s*\]`)
	pyImportLine        = regexp.MustCompile(`^\s*(?:from\s+[\w.]+\s+import\b|import\s+[\w.]+)`)
	pyEnvAny            = regexp.MustCompile(`\b(?:os\.environ|os\.getenv|environ|getenv)\b`)
	pyDynamicArg        = regexp.MustCompile(`\.add_argument\s*\(\s*[^'"\s]`)
	pyDynamicRt         = regexp.MustCompile(`@[A-Za-z_][\w.]*\.(?:route|get|post|put|patch|delete)\s*\(\s*[^'"\s]`)
	pyMethodsRe         = regexp.MustCompile(`methods\s*=\s*\[([^\]]+)\]`)
)

func scanSurface(root string, lang model.Lang) (surfaceScan, error) {
	out := surfaceScan{django: map[string]bool{}, includes: map[string][]djangoInclude{}}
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
	composeDjango(&out)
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
	at := fmt.Sprintf("%s:%d", file, line)
	for _, u := range out.sites {
		if u.Family == family && u.Site == at {
			return
		}
	}
	out.sites = append(out.sites, Unresolved{Family: family, Site: at, Reason: reason})
}

func scanTS(out *surfaceScan, file string, lines []string) {
	cliLib := false
	unreadCLI := false
	for _, line := range lines {
		if tsCLIImport.MatchString(line) {
			cliLib = true
		}
		if tsUnreadCLI.MatchString(line) {
			unreadCLI = true
		}
	}
	routerPrefix := map[string]string{}
	for _, line := range lines {
		code := stripLineComment(line, "//")
		if m := tsRouterDecl.FindStringSubmatch(code); len(m) > 1 {
			routerPrefix[m[1]] = ""
		}
		if m := tsKoaRouter.FindStringSubmatch(code); len(m) > 2 {
			routerPrefix[m[1]] = m[2]
		}
		if m := tsHonoDecl.FindStringSubmatch(code); len(m) > 1 {
			routerPrefix[m[1]] = ""
		}
		if m := tsKoaPrefix.FindStringSubmatch(code); len(m) > 2 {
			if _, ok := routerPrefix[m[1]]; ok {
				routerPrefix[m[1]] = joinRoute(routerPrefix[m[1]], m[2])
			}
		}
		if m := tsHonoBase.FindStringSubmatch(code); len(m) > 2 {
			if _, ok := routerPrefix[m[1]]; ok {
				routerPrefix[m[1]] = joinRoute(routerPrefix[m[1]], m[2])
			} else {
				routerPrefix[m[1]] = m[2]
			}
		}
		if m := tsRoutesMount.FindStringSubmatch(code); len(m) > 3 {
			if _, ok := routerPrefix[m[3]]; ok {
				routerPrefix[m[3]] = joinRoute(routerPrefix[m[1]], m[2])
			}
		}
		if m := tsHonoMount.FindStringSubmatch(code); len(m) > 3 {
			if _, ok := routerPrefix[m[3]]; ok {
				routerPrefix[m[3]] = joinRoute(routerPrefix[m[1]], m[2])
			}
		}
		if m := tsFastifyReg.FindStringSubmatch(code); len(m) > 3 {
			if param := fastifyPluginParam(lines, m[2]); param != "" {
				routerPrefix[param] = m[3]
			}
		}
		if m := tsUseRe.FindStringSubmatch(code); len(m) > 3 {
			if _, ok := routerPrefix[m[3]]; ok {
				routerPrefix[m[3]] = joinRoute(routerPrefix[m[1]], m[2])
			}
		}
	}
	// Resolve nested prefixes once more.
	for i := 0; i < 4; i++ {
		for _, line := range lines {
			code := stripLineComment(line, "//")
			if m := tsUseRe.FindStringSubmatch(code); len(m) > 3 {
				if _, ok := routerPrefix[m[3]]; ok {
					routerPrefix[m[3]] = joinRoute(routerPrefix[m[1]], m[2])
				}
			}
		}
	}
	controllerPrefix := ""
	for _, line := range lines {
		if m := tsController.FindStringSubmatch(line); len(m) > 1 {
			controllerPrefix = normalizeRoutePath(m[1])
			break
		}
	}
	if unreadCLI {
		addSite(out, FamilyCommand, file, 1, "uses cac/meow/minimist; this Go target does not read their declarations")
	}
	for i, line := range lines {
		code := stripLineComment(line, "//")
		lineNo := i + 1
		if m := tsEnvDestruct.FindStringSubmatch(code); len(m) > 1 {
			for _, part := range strings.Split(m[1], ",") {
				name := strings.TrimSpace(strings.SplitN(part, ":", 2)[0])
				name = strings.TrimSpace(strings.Trim(name, "..."))
				if validCLIName(name) {
					addScanItem(out, Obligation{ID: "env:" + name, Family: FamilyEnv, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
		} else if m := tsEnvRe.FindAllStringSubmatch(code, -1); m != nil {
			for _, hit := range m {
				source, name := hit[1], hit[2]
				if name == "" {
					name = hit[3]
				}
				// Vite defines these constants itself; they are not variables.
				if source == "import.meta" && tsViteConstants[name] {
					continue
				}
				addScanItem(out, Obligation{ID: "env:" + name, Family: FamilyEnv, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
			}
		} else if m := tsDenoEnvGet.FindAllStringSubmatch(code, -1); m != nil {
			for _, hit := range m {
				addScanItem(out, Obligation{ID: "env:" + hit[1], Family: FamilyEnv, Name: hit[1], Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
			}
		} else if tsEnvAny.MatchString(code) {
			addSite(out, FamilyEnv, file, lineNo, "reads the environment in a form the scanner cannot name")
		}
		if tsEnvAlias.MatchString(code) {
			addSite(out, FamilyEnv, file, lineNo, "destructures env from the process module; the scanner does not follow the alias")
		}
		if cliLib {
			for _, hit := range tsCommandRe.FindAllStringSubmatch(code, -1) {
				name := firstWord(hit[1])
				if name != "" {
					addScanItem(out, Obligation{ID: "command:" + name, Family: FamilyCommand, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
			for _, hit := range tsNewCommandRe.FindAllStringSubmatch(code, -1) {
				name := firstWord(hit[1])
				if name != "" {
					addScanItem(out, Obligation{ID: "command:" + name, Family: FamilyCommand, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
			for _, hit := range tsOptionRe.FindAllStringSubmatch(code, -1) {
				for _, flag := range flagNames(hit[1]) {
					addScanItem(out, Obligation{ID: "flag:" + flag, Family: FamilyFlag, Name: flag, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
			for _, hit := range tsNewOptionRe.FindAllStringSubmatch(code, -1) {
				for _, flag := range flagNames(hit[1]) {
					addScanItem(out, Obligation{ID: "flag:" + flag, Family: FamilyFlag, Name: flag, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
			for _, hit := range tsArgumentRe.FindAllStringSubmatch(code, -1) {
				for _, arg := range flagNames(hit[1]) {
					addScanItem(out, Obligation{ID: "flag:" + arg, Family: FamilyFlag, Name: arg, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "positional"})
				}
			}
			if tsOptionsObj.MatchString(code) {
				window := code
				for j := i + 1; j < len(lines) && j <= i+12 && !strings.Contains(window, "}"); j++ {
					window += stripLineComment(lines[j], "//")
				}
				for _, key := range yargsOptionKeys(window) {
					addScanItem(out, Obligation{ID: "flag:" + key, Family: FamilyFlag, Name: key, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
			if tsDynamicCmd.MatchString(code) {
				addSite(out, FamilyCommand, file, lineNo, "declares a command whose name is not a string literal")
			}
			if tsDynamicOpt.MatchString(code) {
				addSite(out, FamilyFlag, file, lineNo, "declares an option whose name is not a string literal")
			}
			if tsArgv.MatchString(code) && !cliLib {
				addSite(out, FamilyCommand, file, lineNo, "reads process.argv directly; the commands and flags are built by hand")
			}
		}
		for _, m := range tsRouteRe.FindAllStringSubmatchIndex(code, -1) {
			if !routeHasHandler(code, m[1]) {
				continue
			}
			receiver := code[m[2]:m[3]]
			method := strings.ToUpper(code[m[4]:m[5]])
			path := normalizeRoutePath(code[m[6]:m[7]])
			if method == "ALL" {
				method = "ANY"
			}
			if prefix, ok := routerPrefix[receiver]; ok {
				path = joinRoute(prefix, path)
			}
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		if m := tsFastifyRoute.FindStringSubmatch(code); len(m) > 2 {
			method := strings.ToUpper(m[1])
			path := joinRoute(routerPrefix["fastify"], normalizeRoutePath(m[2]))
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		if m := tsNestRoute.FindStringSubmatch(code); len(m) > 2 {
			method := strings.ToUpper(m[1])
			if method == "ALL" {
				method = "ANY"
			}
			path := joinRoute(controllerPrefix, normalizeRoutePath(m[2]))
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		} else if m := tsNestEmpty.FindStringSubmatch(code); len(m) > 1 {
			method := strings.ToUpper(m[1])
			if method == "ALL" {
				method = "ANY"
			}
			path := normalizeRoutePath(controllerPrefix)
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		for _, m := range tsArrayRouteRe.FindAllStringSubmatchIndex(code, -1) {
			if !routeHasHandler(code, m[1]) {
				continue
			}
			receiver := code[m[2]:m[3]]
			method := strings.ToUpper(code[m[4]:m[5]])
			if method == "ALL" {
				method = "ANY"
			}
			for _, item := range strings.Split(code[m[6]:m[7]], ",") {
				item = strings.TrimSpace(item)
				if s, ok := unquoteLiteral(item); ok {
					path := normalizeRoutePath(s)
					if prefix, ok := routerPrefix[receiver]; ok {
						path = joinRoute(prefix, path)
					}
					addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
		}
		if m := tsRouteChainRe.FindStringSubmatch(code); len(m) > 2 {
			tail := code[strings.Index(code, m[2])+len(m[2]):]
			tail = strings.TrimLeft(tail, "'\"`")
			if strings.HasPrefix(strings.TrimSpace(tail), ",") {
				// app.route('/sub', child): a mount, composed in the prepass.
				continue
			}
			path := joinRoute(routerPrefix[m[1]], m[2])
			for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
				if strings.Contains(strings.ToLower(tail), "."+strings.ToLower(method)+"(") {
					addScanItem(out, Obligation{ID: "route:" + method + " " + normalizeRoutePath(path), Family: FamilyRoute, Name: method + " " + normalizeRoutePath(path), Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
			if !strings.Contains(tail, ".get(") && !strings.Contains(tail, ".post(") && !strings.Contains(tail, ".put(") && !strings.Contains(tail, ".patch(") && !strings.Contains(tail, ".delete(") {
				addSite(out, FamilyRoute, file, lineNo, "route() chain whose methods are not on this line")
			}
		}
		if tsDynamicRoute.MatchString(code) {
			addSite(out, FamilyRoute, file, lineNo, "declares a route whose path is not a string literal")
		}
		if m := tsFastifyReg.FindStringSubmatch(code); len(m) > 3 {
			if fastifyPluginParam(lines, m[2]) == "" {
				addSite(out, FamilyRoute, file, lineNo, "registers a plugin with a prefix; this Go target does not compose plugin prefixes")
			}
		}
	}
}

func scanPython(out *surfaceScan, file string, lines []string) {
	alias := map[string]string{"environ": "environ", "getenv": "getenv"}
	typerFile := false
	argvLocal := ""
	consumedArgv := map[string]bool{}
	for _, line := range lines {
		code := stripLineComment(line, "#")
		if m := pyFromOSRe.FindStringSubmatch(strings.TrimSpace(code)); len(m) > 1 {
			for _, item := range strings.Split(m[1], ",") {
				parts := strings.Fields(strings.TrimSpace(item))
				if len(parts) == 0 {
					continue
				}
				canonical := parts[0]
				local := canonical
				if len(parts) >= 3 && parts[1] == "as" {
					local = parts[2]
				}
				if canonical == "environ" || canonical == "getenv" {
					alias[local] = canonical
				}
			}
		}
		if m := pyFromSysRe.FindStringSubmatch(strings.TrimSpace(code)); len(m) > 1 {
			for _, item := range strings.Split(m[1], ",") {
				parts := strings.Fields(strings.TrimSpace(item))
				if len(parts) == 0 || parts[0] != "argv" {
					continue
				}
				argvLocal = "argv"
				if len(parts) >= 3 && parts[1] == "as" {
					argvLocal = parts[2]
				}
			}
		}
		for _, hit := range pyArgvConsumeNamed.FindAllStringSubmatch(code, -1) {
			consumedArgv[hit[1]] = true
		}
		if strings.Contains(code, "import typer") || strings.Contains(code, "from typer") {
			typerFile = true
		}
	}
	var argvAlias *regexp.Regexp
	if argvLocal != "" {
		argvAlias = regexp.MustCompile(`\b` + regexp.QuoteMeta(argvLocal) + `\b`)
	}
	usesArgv := func(code string) bool {
		if pyArgv.MatchString(code) {
			return true
		}
		return argvAlias != nil && argvAlias.MatchString(code)
	}
	// The parser receives the arguments, or only the program name is read.
	argvIgnored := func(code string) bool {
		if pyArgvConsumeDirect.MatchString(code) {
			return true
		}
		if m := pyArgvAssign.FindStringSubmatch(code); m != nil && consumedArgv[m[1]] {
			return true
		}
		rest := pyArgvZero.ReplaceAllString(code, "")
		return rest != code && !usesArgv(rest)
	}
	// Flask/FastAPI router prefixes by variable. Constructors and
	// registrations are read from a few lines at a time; the registrations are
	// applied after every constructor, so their order in the file does not
	// matter. A prefix that is not a string literal is a site.
	prefixes := map[string]string{}
	constructor := regexp.MustCompile(`([A-Za-z_][\w]*)\s*=\s*(?:Flask|FastAPI|APIRouter|Blueprint)\s*\((.*)$`)
	blueprint := regexp.MustCompile(`register_blueprint\s*\(\s*([A-Za-z_][\w]*)[^)]*url_prefix\s*=\s*['"]([^'"]+)['"]`)
	blueprintAny := regexp.MustCompile(`register_blueprint\s*\(\s*([A-Za-z_][\w]*)[^)]*url_prefix\s*=`)
	includeRouter := regexp.MustCompile(`include_router\s*\(\s*([A-Za-z_][\w]*)[^)]*\bprefix\s*=\s*['"]([^'"]+)['"]`)
	includeRouterAny := regexp.MustCompile(`include_router\s*\(\s*([A-Za-z_][\w]*)[^)]*\bprefix\s*=`)
	type registration struct {
		router string
		prefix string
	}
	var registrations []registration
	for i, line := range lines {
		code := stripLineComment(line, "#")
		window := code
		for j := i + 1; j < len(lines) && j <= i+3; j++ {
			window += strings.TrimSpace(stripLineComment(lines[j], "#"))
		}
		// A call split over lines is read at the line where it starts, once.
		here := func(m []int) bool { return m != nil && m[0] < len(code) }
		if m := constructor.FindStringSubmatchIndex(window); here(m) {
			name, args := window[m[2]:m[3]], window[m[4]:m[5]]
			if p := kwargString(args, "url_prefix"); p != "" {
				prefixes[name] = p
			} else if p := kwargString(args, "prefix"); p != "" {
				prefixes[name] = p
			}
		}
		if m := blueprint.FindStringSubmatchIndex(window); here(m) {
			registrations = append(registrations, registration{window[m[2]:m[3]], window[m[4]:m[5]]})
		} else if m := blueprintAny.FindStringSubmatchIndex(window); here(m) {
			addSite(out, FamilyRoute, file, i+1, "registers a Blueprint with a prefix that is not a string literal")
		}
		if m := includeRouter.FindStringSubmatchIndex(window); here(m) {
			registrations = append(registrations, registration{window[m[2]:m[3]], window[m[4]:m[5]]})
		} else if m := includeRouterAny.FindStringSubmatchIndex(window); here(m) {
			addSite(out, FamilyRoute, file, i+1, "includes a router with a prefix that is not a string literal")
		}
	}
	for _, reg := range registrations {
		// The registration prefix sits before the router's own prefix.
		prefixes[reg.router] = joinRoute(reg.prefix, prefixes[reg.router])
	}
	for i, line := range lines {
		code := stripLineComment(line, "#")
		lineNo := i + 1
		envRe := regexp.MustCompile(`(?:` + pyEnvBase + `)|(?:` + aliasPattern(alias) + `)(?:\.get)?\s*[\[\(]\s*['"]([^'"]+)['"]`)
		if m := envRe.FindAllStringSubmatch(code, -1); m != nil {
			for _, hit := range m {
				name := ""
				for _, g := range hit[1:] {
					if g != "" {
						name = g
						break
					}
				}
				if name != "" {
					addScanItem(out, Obligation{ID: "env:" + name, Family: FamilyEnv, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
		} else if m := regexp.MustCompile(`(?:os\.)?environ\.setdefault\s*\(\s*['"]([^'"]+)['"]`).FindStringSubmatch(code); len(m) > 1 {
			addScanItem(out, Obligation{ID: "env:" + m[1], Family: FamilyEnv, Name: m[1], Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		} else if pyEnvAny.MatchString(code) && !strings.Contains(code, "os.environ.get") && !strings.Contains(code, "environ.get") {
			addSite(out, FamilyEnv, file, lineNo, "reads the environment in a form the scanner cannot name")
		}
		if m := pyAddArgRe.FindStringSubmatch(code); len(m) > 1 {
			names := quotedStrings(m[1])
			if len(names) == 0 {
				addSite(out, FamilyFlag, file, lineNo, "declares an argument whose name is not a string literal")
			}
			for _, spec := range names {
				for _, name := range pyFlagNames(spec) {
					detail := "source"
					if !strings.HasPrefix(strings.TrimSpace(spec), "-") {
						detail = "positional"
					}
					name = strings.TrimLeft(name, "-")
					if name != "" {
						addScanItem(out, Obligation{ID: "flag:" + name, Family: FamilyFlag, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: detail})
					}
				}
			}
			if strings.Contains(m[1], "REMAINDER") || strings.Contains(m[1], "PARSER") || strings.Contains(m[1], `nargs="..."`) || strings.Contains(m[1], "nargs='...'") {
				addSite(out, FamilyFlag, file, lineNo, "argument takes the rest of the line; the scanner cannot bound it")
			}
		}
		if m := pyOptparse.FindStringSubmatch(code); len(m) > 1 {
			for _, spec := range quotedStrings(m[1]) {
				for _, name := range pyFlagNames(spec) {
					detail := "source"
					if !strings.HasPrefix(strings.TrimSpace(spec), "-") {
						detail = "positional"
					}
					name = strings.TrimLeft(name, "-")
					if name != "" {
						addScanItem(out, Obligation{ID: "flag:" + name, Family: FamilyFlag, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: detail})
					}
				}
			}
		}
		if typerFile && pyTyperParam.MatchString(code) {
			params, ok := typerParams(lines, i)
			if !ok {
				addSite(out, FamilyFlag, file, lineNo, "typer command parameters could not be read from the signature")
			} else {
				for _, name := range params {
					addScanItem(out, Obligation{ID: "flag:" + name, Family: FamilyFlag, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
				}
			}
		}
		for _, hit := range pyAddParser.FindAllStringSubmatch(code, -1) {
			addScanItem(out, Obligation{ID: "command:" + firstWord(hit[1]), Family: FamilyCommand, Name: firstWord(hit[1]), Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		if m := pyClickCmd.FindStringSubmatch(code); len(m) > 1 {
			name := m[1]
			if name == "" {
				name = nextDefName(lines, i)
			}
			if name != "" {
				addScanItem(out, Obligation{ID: "command:" + name, Family: FamilyCommand, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
			}
		}
		if m := pyTyperCmd.FindStringSubmatch(code); len(m) > 1 {
			name := m[1]
			if name == "" {
				name = nextDefName(lines, i)
			}
			if name != "" {
				addScanItem(out, Obligation{ID: "command:" + name, Family: FamilyCommand, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
			}
		}
		for _, hit := range pyClickOpt.FindAllStringSubmatch(code, -1) {
			detail := "source"
			if hit[1] == "argument" {
				detail = "positional"
			}
			for _, spec := range quotedStrings(hit[2]) {
				for _, name := range pyFlagNames(spec) {
					name = strings.TrimLeft(name, "-")
					if name != "" {
						addScanItem(out, Obligation{ID: "flag:" + name, Family: FamilyFlag, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: detail})
					}
				}
			}
		}
		for _, hit := range pyFlaskRoute.FindAllStringSubmatch(code, -1) {
			methods := []string{"GET"}
			window := code
			for j := i + 1; j < len(lines) && j <= i+4; j++ {
				window += stripLineComment(lines[j], "#")
			}
			if mm := pyMethodsRe.FindStringSubmatch(window); mm != nil {
				methods = nil
				for _, method := range strings.Split(mm[1], ",") {
					method = strings.Trim(strings.TrimSpace(method), `"'`)
					if method != "" {
						methods = append(methods, strings.ToUpper(method))
					}
				}
			}
			prefix := prefixes[hit[1]]
			for _, method := range methods {
				path := joinRoute(prefix, normalizeRoutePath(hit[2]))
				addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
			}
		}
		for _, hit := range pyFlaskRule.FindAllStringSubmatch(code, -1) {
			path := joinRoute("", normalizeRoutePath(hit[1]))
			method := "GET"
			window := code
			for j := i + 1; j < len(lines) && j <= i+4; j++ {
				window += stripLineComment(lines[j], "#")
			}
			if mm := pyMethodsRe.FindStringSubmatch(window); mm != nil {
				for _, name := range strings.Split(mm[1], ",") {
					name = strings.Trim(strings.TrimSpace(name), `"'`)
					if name != "" {
						addScanItem(out, Obligation{ID: "route:" + strings.ToUpper(name) + " " + path, Family: FamilyRoute, Name: strings.ToUpper(name) + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
					}
				}
			} else {
				addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
			}
		}
		for _, hit := range pyAPIRoute.FindAllStringSubmatch(code, -1) {
			prefix := prefixes[hit[1]]
			path := joinRoute(prefix, normalizeRoutePath(hit[2]))
			window := code
			for j := i + 1; j < len(lines) && j <= i+4; j++ {
				window += stripLineComment(lines[j], "#")
			}
			seenMethod := false
			if mm := pyMethodsRe.FindStringSubmatch(window); mm != nil {
				for _, name := range strings.Split(mm[1], ",") {
					name = strings.Trim(strings.TrimSpace(name), `"'`)
					if name != "" {
						seenMethod = true
						addScanItem(out, Obligation{ID: "route:" + strings.ToUpper(name) + " " + path, Family: FamilyRoute, Name: strings.ToUpper(name) + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
					}
				}
			}
			if !seenMethod {
				addScanItem(out, Obligation{ID: "route:GET " + path, Family: FamilyRoute, Name: "GET " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
			}
		}
		for _, hit := range pyFlaskShort.FindAllStringSubmatch(code, -1) {
			prefix := prefixes[hit[1]]
			path := joinRoute(prefix, normalizeRoutePath(hit[3]))
			method := strings.ToUpper(hit[2])
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		for _, hit := range pyStarlette.FindAllStringSubmatch(code, -1) {
			methods := []string{"GET"}
			if mm := pyMethodsRe.FindStringSubmatch(code); mm != nil {
				methods = nil
				for _, name := range strings.Split(mm[1], ",") {
					name = strings.Trim(strings.TrimSpace(name), `"'`)
					if name != "" {
						methods = append(methods, strings.ToUpper(name))
					}
				}
			}
			path := normalizeRoutePath(hit[1])
			for _, method := range methods {
				addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
			}
		}
		if pyStarMount.MatchString(code) {
			addSite(out, FamilyRoute, file, lineNo, "Starlette Mount prefix is not composed by this Go target")
		}
		for _, hit := range pyAioAdd.FindAllStringSubmatch(code, -1) {
			method := strings.ToUpper(hit[1])
			path := normalizeRoutePath(hit[2])
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		for _, hit := range pyAioRoute.FindAllStringSubmatch(code, -1) {
			method := strings.ToUpper(hit[1])
			path := normalizeRoutePath(hit[2])
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		for _, hit := range pyWebRoute.FindAllStringSubmatch(code, -1) {
			method := strings.ToUpper(hit[1])
			path := normalizeRoutePath(hit[2])
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		if pyAioRoutes.MatchString(code) {
			addSite(out, FamilyRoute, file, lineNo, "aiohttp add_routes table is not read by this Go target")
		}
		for _, hit := range pyFastAPI.FindAllStringSubmatch(code, -1) {
			prefix := prefixes[hit[1]]
			path := joinRoute(prefix, normalizeRoutePath(hit[3]))
			method := strings.ToUpper(hit[2])
			addScanItem(out, Obligation{ID: "route:" + method + " " + path, Family: FamilyRoute, Name: method + " " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		if pyDynamicArg.MatchString(code) {
			addSite(out, FamilyFlag, file, lineNo, "declares an argument whose name is not a string literal")
		}
		if pyDynamicRt.MatchString(code) {
			addSite(out, FamilyRoute, file, lineNo, "declares a route whose path is not a string literal")
		}
		if !pyImportLine.MatchString(code) && usesArgv(code) && !argvIgnored(code) {
			addSite(out, FamilyCommand, file, lineNo, "reads sys.argv directly; the commands and flags are built by hand")
		}
	}
	scanDjango(out, file, lines)
}

// fastifyPluginParam finds the parameter a plugin function in the same file
// receives, so routes on it can be prefixed.
func fastifyPluginParam(lines []string, plugin string) string {
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?:async\s+)?function\s+` + regexp.QuoteMeta(plugin) + `\s*\(\s*([A-Za-z_$][\w$]*)`),
		regexp.MustCompile(`(?:const|let|var)\s+` + regexp.QuoteMeta(plugin) + `\s*=\s*(?:async\s*)?(?:function\s*)?\(\s*([A-Za-z_$][\w$]*)`),
	}
	for _, line := range lines {
		for _, re := range patterns {
			if m := re.FindStringSubmatch(line); len(m) > 1 && m[1] != ")" && m[1] != "(" {
				return m[1]
			}
		}
	}
	return ""
}

func yargsOptionKeys(window string) []string {
	keyRe := regexp.MustCompile(`['"]?([A-Za-z][A-Za-z0-9_-]*)['"]?\s*:`)
	skip := map[string]bool{"alias": false, "type": true, "describe": true, "default": true, "demandOption": true,
		"boolean": true, "string": true, "number": true, "array": true, "choices": true, "coerce": true,
		"hidden": true, "requiresArg": true, "implies": true, "conflicts": true}
	var out []string
	for _, m := range keyRe.FindAllStringSubmatch(window, -1) {
		if skip[m[1]] {
			continue
		}
		if !contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	aliasRe := regexp.MustCompile(`alias\s*:\s*(\[[^\]]*\]|['"][^'"]+['"])`)
	for _, m := range aliasRe.FindAllStringSubmatch(window, -1) {
		for _, name := range quotedStrings(m[1]) {
			if name != "" && !contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

var (
	djangoPathAny     = regexp.MustCompile(`\bpath\s*\(\s*['"]([^'"]*)['"]`)
	djangoMountOpen   = regexp.MustCompile(`\bpath\s*\(\s*['"]([^'"]*)['"]\s*,\s*include\s*\(`)
	djangoMountAny    = regexp.MustCompile(`\bpath\s*\(\s*['"]([^'"]*)['"]\s*,\s*include\s*\(\s*\(?\s*['"]([^'"]+)['"]`)
	djangoRegexAny    = regexp.MustCompile(`\b(?:re_path|url)\s*\(\s*r?['"]([^'"]+)['"]`)
	djangoIncludeCall = regexp.MustCompile(`\binclude\s*\(`)
)

// scanDjango reads path(), re_path()/url() and include() from the whole file:
// a call may be split over several lines, and a regex route cannot be named as
// a path (it stays a site). A path() that mounts another URLconf is not a route
// of its own; composeDjango puts the included patterns under its prefix.
func scanDjango(out *surfaceScan, file string, lines []string) {
	code := make([]string, len(lines))
	for i, line := range lines {
		code[i] = stripLineComment(line, "#")
	}
	text := strings.Join(code, "\n")
	starts := make([]int, len(code))
	off := 0
	for i, c := range code {
		starts[i] = off
		off += len(c) + 1
	}
	lineAt := func(pos int) int {
		i := sort.Search(len(starts), func(i int) bool { return starts[i] > pos }) - 1
		if i < 0 {
			i = 0
		}
		return i + 1
	}
	// A mount is a path() whose view is include(), with or without a module
	// literal the scanner can follow.
	mounted := map[int]bool{}
	for _, m := range djangoMountOpen.FindAllStringIndex(text, -1) {
		mounted[m[0]] = true
	}
	mountMatches := djangoMountAny.FindAllStringSubmatchIndex(text, -1)
	for _, m := range mountMatches {
		prefix, module := text[m[2]:m[3]], text[m[4]:m[5]]
		if strings.Contains(module, ".") {
			out.includes[file] = append(out.includes[file], djangoInclude{prefix: prefix, module: module, line: lineAt(m[0])})
		} else {
			addSite(out, FamilyRoute, file, lineAt(m[0]), "includes another URLconf in a form the scanner cannot name")
		}
	}
	paths := djangoPathAny.FindAllStringSubmatchIndex(text, -1)
	if len(paths) > 0 || djangoRegexAny.MatchString(text) {
		out.django[file] = true
	}
	for _, m := range paths {
		if mounted[m[0]] {
			continue
		}
		path := normalizeRoutePath(text[m[2]:m[3]])
		out.djangoRoutes = append(out.djangoRoutes, djangoRoute{
			obligation: Obligation{ID: "route:ANY " + path, Family: FamilyRoute, Name: "ANY " + path, Site: fmt.Sprintf("%s:%d", file, lineAt(m[0])), Detail: "django"},
			file:       file,
		})
	}
	// Django's regex routes match arbitrary text; the scanner would have to
	// invent a path, so the route stays a site (as rust-anything does).
	for _, m := range djangoRegexAny.FindAllStringIndex(text, -1) {
		addSite(out, FamilyRoute, file, lineAt(m[0]), "Django route is a regular expression; the paths it matches cannot be named")
	}
	// An include() that is not inside a path() literal names nothing the
	// scanner can follow: keep it as a site.
	for _, m := range djangoIncludeCall.FindAllStringIndex(text, -1) {
		covered := false
		for _, mm := range mountMatches {
			if mm[0] <= m[0] && m[1] <= mm[1] {
				covered = true
				break
			}
		}
		if !covered {
			addSite(out, FamilyRoute, file, lineAt(m[0]), "includes another URLconf in a form the scanner cannot name")
		}
	}
}

// composeDjango composes the prefixes of URLconfs reached through include().
// A file included elsewhere is not a root; its routes are emitted only under
// the include prefixes. An include the walk cannot follow (a module that names
// no file or more than one, a cycle, a chain that does not end) is a site: no
// prefix is guessed.
func composeDjango(out *surfaceScan) {
	if len(out.django) == 0 {
		return
	}
	routeFiles := map[string][]int{}
	for i, r := range out.djangoRoutes {
		routeFiles[r.file] = append(routeFiles[r.file], i)
	}
	if len(routeFiles) == 0 {
		incFiles := make([]string, 0, len(out.includes))
		for file := range out.includes {
			incFiles = append(incFiles, file)
		}
		sort.Strings(incFiles)
		for _, file := range incFiles {
			for _, e := range out.includes[file] {
				addSite(out, FamilyRoute, file, e.line, "includes another URLconf that this Go target cannot find")
			}
		}
		return
	}
	// A URLconf that only includes others has no routes of its own but still
	// names the files they mount.
	all := map[string]bool{}
	for file := range routeFiles {
		all[file] = true
	}
	for file := range out.includes {
		all[file] = true
	}
	files := make([]string, 0, len(all))
	for file := range all {
		files = append(files, file)
	}
	sort.Strings(files)
	// module -> file, using the file path without .py as a dotted suffix.
	moduleOf := func(file string) string {
		trimmed := strings.TrimSuffix(filepath.ToSlash(file), ".py")
		trimmed = strings.TrimSuffix(trimmed, "/__init__")
		return strings.ReplaceAll(trimmed, "/", ".")
	}
	// resolve names the one file a module refers to, or how many it matched.
	// An exact module match wins; suffix matches must be unique.
	resolve := func(module string) (string, int) {
		want := strings.ReplaceAll(strings.TrimSuffix(module, ".py"), "/", ".")
		var exact, suffix []string
		for _, file := range files {
			got := moduleOf(file)
			switch {
			case got == want:
				exact = append(exact, file)
			case strings.HasSuffix(got, "."+want):
				suffix = append(suffix, file)
			}
		}
		switch {
		case len(exact) == 1:
			return exact[0], 1
		case len(exact) > 1:
			return "", len(exact)
		case len(suffix) == 1:
			return suffix[0], 1
		default:
			return "", len(suffix)
		}
	}
	targeted := map[string]bool{}
	for _, file := range files {
		for _, e := range out.includes[file] {
			if child, n := resolve(e.module); n == 1 {
				targeted[child] = true
			}
		}
	}
	var roots []string
	for _, file := range files {
		if !targeted[file] {
			roots = append(roots, file)
		}
	}
	// Remove the unprefixed Django routes; the walk adds them back.
	var kept []Obligation
	for _, o := range out.items {
		if o.Family == FamilyRoute && o.Detail == "django" {
			continue
		}
		kept = append(kept, o)
	}
	seen := map[string]bool{}
	if len(roots) == 0 {
		// Every URLconf is included by another: a cycle. Without a root no
		// prefix can be composed; list the routes and let the sites say so.
		for _, file := range files {
			for _, idx := range routeFiles[file] {
				o := out.djangoRoutes[idx].obligation
				if !seen[o.ID] {
					seen[o.ID] = true
					kept = append(kept, o)
				}
			}
			for _, e := range out.includes[file] {
				addSite(out, FamilyRoute, file, e.line, "include() chain is a cycle; the prefixes cannot be composed")
			}
		}
		out.items = kept
		return
	}
	type visit struct {
		file   string
		prefix string
		chain  []string
	}
	var queue []visit
	for _, root := range roots {
		queue = append(queue, visit{file: root})
	}
	visited := map[string]bool{}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		key := v.file + "\x00" + v.prefix
		if visited[key] {
			continue
		}
		visited[key] = true
		for _, idx := range routeFiles[v.file] {
			o := out.djangoRoutes[idx].obligation
			method, path := splitRoute(o.Name)
			newPath := joinRoute(v.prefix, path)
			o.ID = "route:" + method + " " + newPath
			o.Name = method + " " + newPath
			if !seen[o.ID] {
				seen[o.ID] = true
				kept = append(kept, o)
			}
		}
		for _, e := range out.includes[v.file] {
			child, n := resolve(e.module)
			switch {
			case n == 0:
				addSite(out, FamilyRoute, v.file, e.line, "includes another URLconf that this Go target cannot find")
				continue
			case n > 1:
				addSite(out, FamilyRoute, v.file, e.line, "includes another URLconf whose module matches more than one file")
				continue
			}
			cycle := false
			for _, on := range v.chain {
				if on == child {
					cycle = true
					break
				}
			}
			if cycle {
				addSite(out, FamilyRoute, v.file, e.line, "include() chain is a cycle; the prefixes cannot be composed")
				continue
			}
			if len(v.chain) >= 8 {
				addSite(out, FamilyRoute, v.file, e.line, "include() chain is deeper than 8 URLconfs; the prefixes cannot be composed")
				continue
			}
			chain := append(append([]string{}, v.chain...), v.file)
			queue = append(queue, visit{file: child, prefix: joinRoute(v.prefix, e.prefix), chain: chain})
		}
	}
	out.items = kept
}

func aliasPattern(alias map[string]string) string {
	var names []string
	for name := range alias {
		if name != "environ" && name != "getenv" {
			names = append(names, regexp.QuoteMeta(name))
		}
	}
	sort.Strings(names)
	base := `(?:os\.)?(?:environ|getenv)`
	if len(names) > 0 {
		base = "(?:" + base + "|" + strings.Join(names, "|") + ")"
	}
	return base
}

func kwargString(text, key string) string {
	re := regexp.MustCompile(key + `\s*=\s*['"]([^'"]+)['"]`)
	if m := re.FindStringSubmatch(text); len(m) > 1 {
		return m[1]
	}
	return ""
}

func quotedStrings(text string) []string {
	var out []string
	re := regexp.MustCompile(`['"]([^'"]+)['"]`)
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// typerParams reads the flags a typer command's function signature declares:
// every parameter becomes --name, and Option/Argument quotes add aliases.
func typerParams(lines []string, at int) ([]string, bool) {
	start := at + 1
	for start < len(lines) && start <= at+3 {
		if pyDefLine.MatchString(lines[start]) {
			break
		}
		start++
	}
	if start >= len(lines) {
		return nil, false
	}
	// Join lines until the signature's parentheses balance.
	text := ""
	depth := 0
	seen := false
	for i := start; i < len(lines) && i <= start+20; i++ {
		line := stripLineComment(lines[i], "#")
		text += strings.TrimSpace(line) + " "
		for _, r := range line {
			switch r {
			case '(':
				depth++
				seen = true
			case ')':
				if depth > 0 {
					depth--
				}
			}
		}
		if seen && depth == 0 {
			break
		}
	}
	open := strings.IndexByte(text, '(')
	closeAt := strings.LastIndexByte(text, ')')
	if open < 0 || closeAt <= open {
		return nil, false
	}
	body := text[open+1 : closeAt]
	var out []string
	for _, part := range splitTopComma(body) {
		part = strings.TrimSpace(part)
		if part == "" || part == "*" || part == "**" || part == "/" {
			continue
		}
		name := strings.TrimSpace(strings.SplitN(part, ":", 2)[0])
		name = strings.TrimSpace(strings.SplitN(name, "=", 2)[0])
		name = strings.TrimLeft(name, "*")
		if name == "" || name == "self" || name == "ctx" || name == "context" {
			continue
		}
		option := false
		if strings.Contains(part, "typer.Option") || strings.Contains(part, "typer.Argument") {
			option = true
			for _, spec := range quotedStrings(part) {
				if !strings.HasPrefix(strings.TrimSpace(spec), "-") {
					continue
				}
				for _, alias := range pyFlagNames(spec) {
					alias = strings.TrimLeft(alias, "-")
					if alias != "" && !contains(out, alias) {
						out = append(out, alias)
					}
				}
			}
		}
		_ = option
		flag := strings.ReplaceAll(name, "_", "-")
		if flag != "" && !contains(out, flag) {
			out = append(out, flag)
		}
	}
	return out, true
}

func splitTopComma(s string) []string {
	var out []string
	depth := 0
	start := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	if start <= len(s) {
		out = append(out, s[start:])
	}
	return out
}

func nextDefName(lines []string, at int) string {
	re := regexp.MustCompile(`^\s*(?:async\s+)?def\s+([A-Za-z_][\w]*)`)
	for i := at + 1; i < len(lines) && i <= at+3; i++ {
		if m := re.FindStringSubmatch(lines[i]); len(m) > 1 {
			return m[1]
		}
	}
	return ""
}

func unquoteLiteral(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return "", false
	}
	q := s[0]
	if (q != '\'' && q != '"' && q != '`') || s[len(s)-1] != q {
		return "", false
	}
	return s[1 : len(s)-1], true
}

func joinRoute(prefix, path string) string {
	prefix = normalizeRoutePath(prefix)
	path = normalizeRoutePath(path)
	if prefix == "/" {
		return path
	}
	return strings.TrimRight(prefix, "/") + path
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

// routeHasHandler reports whether a route-shaped call has an argument after
// its path. `x.get("/p")` reads a value (a Map, an express setting), not a
// route, and neither does `x.get(["/a", "/b"])`.
func routeHasHandler(code string, end int) bool {
	if end > len(code) {
		return false
	}
	rest := strings.TrimSpace(code[end:])
	return rest != "" && !strings.HasPrefix(rest, ")")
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
