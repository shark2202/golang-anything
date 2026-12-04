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
	items []Obligation
	sites []Unresolved
}

var (
	tsEnvRe        = regexp.MustCompile(`process\.env(?:\.([A-Za-z_$][\w$]*)|\[\s*['"]([^'"]+)['"]\s*\])`)
	tsEnvDestruct  = regexp.MustCompile(`(?:const|let|var)\s*\{([^}]+)\}\s*=\s*process\.env`)
	tsCommandRe    = regexp.MustCompile(`\.command(?:Dir)?\s*\(\s*['"]([^'"]+)['"]`)
	tsNewCommandRe = regexp.MustCompile(`new\s+Command\s*\(\s*['"]([^'"]+)['"]`)
	tsOptionRe     = regexp.MustCompile(`\.(?:option|requiredOption|options)\s*\(\s*['"]([^'"]+)['"]`)
	tsNewOptionRe  = regexp.MustCompile(`new\s+Option\s*\(\s*['"]([^'"]+)['"]`)
	tsArgumentRe   = regexp.MustCompile(`\.arguments?\s*\(\s*['"]([^'"]+)['"]`)
	tsRouteRe      = regexp.MustCompile(`\b([A-Za-z_$][\w$]*)\.(get|post|put|patch|delete|all)\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]`)
	tsArrayRouteRe = regexp.MustCompile(`\b([A-Za-z_$][\w$]*)\.(get|post|put|patch|delete|all)\s*\(\s*\[([^\]]+)\]`)
	tsRouteChainRe = regexp.MustCompile(`\b([A-Za-z_$][\w$]*)\.route\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]`)
	tsUseRe        = regexp.MustCompile(`\b([A-Za-z_$][\w$]*)\.use\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]\s*,\s*([A-Za-z_$][\w$]*)`)
	tsRouterDecl   = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:express\.)?(?:Router|express\.Router)\s*\(`)
	tsFastifyReg   = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.register\s*\(\s*([A-Za-z_$][\w$]*)\s*,\s*\{[^}]*prefix\s*:\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsKoaRouter    = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*new\s+Router\s*\(\s*\{[^}]*prefix\s*:\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsKoaPrefix    = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.prefix\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsHonoBase     = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.basePath\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsHonoDecl     = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*new\s+Hono\s*\(`)
	tsRoutesMount  = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.use\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]\s*,\s*([A-Za-z_$][\w$]*)\.routes\s*\(`)
	tsHonoMount    = regexp.MustCompile(`([A-Za-z_$][\w$]*)\.route\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)['` + "`" + `"]\s*,\s*([A-Za-z_$][\w$]*)`)
	tsDynamicCmd   = regexp.MustCompile(`\.command(?:Dir)?\s*\(\s*[^'"\s]`)
	tsDynamicOpt   = regexp.MustCompile(`\.(?:option|requiredOption)\s*\(\s*[^'"\s]`)
	tsDynamicRoute = regexp.MustCompile(`\b[A-Za-z_$][\w$]*\.(?:get|post|put|patch|delete|all|route)\s*\(\s*[^'"` + "`" + `\[]`)
	tsArgv         = regexp.MustCompile(`\bprocess\.argv\b`)
	tsEnvAny       = regexp.MustCompile(`\bprocess\.env\b`)
	tsCLIImport    = regexp.MustCompile(`(?:from\s+['"](?:commander|yargs|minimist|cac|meow)['"]|require\s*\(\s*['"](?:commander|yargs|minimist|cac|meow)['"]\s*\))`)
	tsUnreadCLI    = regexp.MustCompile(`(?:from\s+['"](?:cac|meow|minimist)['"]|require\s*\(\s*['"](?:cac|meow|minimist)['"]\s*\))`)
	tsOptionsObj   = regexp.MustCompile(`\.options\s*\(\s*\{`)
	tsFastifyRoute = regexp.MustCompile(`\.route\s*\(\s*\{[^}]*method\s*:\s*['` + "`" + `"]([A-Za-z]+)['` + "`" + `"][^}]*url\s*:\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsController   = regexp.MustCompile(`@Controller\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsNestRoute    = regexp.MustCompile(`@(Get|Post|Put|Patch|Delete|All)\s*\(\s*['` + "`" + `"]([^'` + "`" + `"]+)`)
	tsNestEmpty    = regexp.MustCompile(`@(Get|Post|Put|Patch|Delete|All)\s*\(\s*\)`)

	pyEnvBase    = `(?:os\.)?(?:environ(?:\.get)?\s*[\[\(]\s*|getenv\s*\(\s*)['"]([^'"]+)['"]`
	pyFromOSRe   = regexp.MustCompile(`^from\s+os\s+import\s+(.+)$`)
	pyAddArgRe   = regexp.MustCompile(`\.add_argument\s*\((.*)$`)
	pyAddParser  = regexp.MustCompile(`\.add_parser\s*\(\s*['"]([^'"]+)['"]`)
	pyClickCmd   = regexp.MustCompile(`@[A-Za-z_][\w.]*\.(?:command|group)\s*(?:\(\s*['"]([^'"]+)['"]|\()?`)
	pyClickOpt   = regexp.MustCompile(`@[A-Za-z_][\w.]*\.(option|argument)\s*\((.*)$`)
	pyOptparse   = regexp.MustCompile(`\.add_option\s*\((.*)$`)
	pyTyperParam = regexp.MustCompile(`@[A-Za-z_][\w.]*\.command.*$`)
	pyDefLine    = regexp.MustCompile(`^\s*(?:async\s+)?def\s+[A-Za-z_][\w]*\s*\((.*)$`)
	pyFlaskRule  = regexp.MustCompile(`add_url_rule\s*\(\s*['"]([^'"]+)['"]`)
	pyAPIRoute   = regexp.MustCompile(`@([A-Za-z_][\w.]*)\.api_route\s*\(\s*['"]([^'"]+)['"]`)
	pyDjangoURL  = regexp.MustCompile(`\burl\s*\(\s*r?['"]([^'"]+)['"]`)
	pyStarlette  = regexp.MustCompile(`\bRoute\s*\(\s*['"]([^'"]+)['"]`)
	pyStarMount  = regexp.MustCompile(`\bMount\s*\(\s*['"]([^'"]+)['"]`)
	pyAioAdd     = regexp.MustCompile(`\.add_(get|post|put|patch|delete)\s*\(\s*['"]([^'"]+)['"]`)
	pyAioRoute   = regexp.MustCompile(`\.add_route\s*\(\s*['"]([A-Za-z]+)['"]\s*,\s*['"]([^'"]+)['"]`)
	pyWebRoute   = regexp.MustCompile(`\bweb\.(get|post|put|patch|delete)\s*\(\s*['"]([^'"]+)['"]`)
	pyAioRoutes  = regexp.MustCompile(`\.add_routes\s*\(`)
	pyTyperCmd   = regexp.MustCompile(`@[A-Za-z_][\w.]*\.command\s*\(\s*(?:name\s*=\s*)?['"]?([^'")\s,]*)`)
	pyFlaskRoute = regexp.MustCompile(`@([A-Za-z_][\w.]*)\.route\s*\(\s*['"]([^'"]+)['"]`)
	pyFlaskShort = regexp.MustCompile(`@([A-Za-z_][\w.]*)\.(get|post|put|patch|delete)\s*\(\s*['"]([^'"]+)['"]`)
	pyFastAPI    = regexp.MustCompile(`@([A-Za-z_][\w.]*)\.(get|post|put|patch|delete)\s*\(\s*['"]([^'"]+)['"]`)
	pyDjango     = regexp.MustCompile(`\b(?:path|re_path)\s*\(\s*['"]([^'"]+)['"]`)
	pyDjangoIncl = regexp.MustCompile(`\binclude\s*\(`)
	pyArgv       = regexp.MustCompile(`\bsys\.argv\b`)
	pyEnvAny     = regexp.MustCompile(`\b(?:os\.environ|os\.getenv|environ|getenv)\b`)
	pyDynamicArg = regexp.MustCompile(`\.add_argument\s*\(\s*[^'"\s]`)
	pyDynamicRt  = regexp.MustCompile(`@[A-Za-z_][\w.]*\.(?:route|get|post|put|patch|delete)\s*\(\s*[^'"\s]`)
	pyMethodsRe  = regexp.MustCompile(`methods\s*=\s*\[([^\]]+)\]`)
)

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
				name := hit[1]
				if name == "" {
					name = hit[2]
				}
				addScanItem(out, Obligation{ID: "env:" + name, Family: FamilyEnv, Name: name, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
			}
		} else if tsEnvAny.MatchString(code) {
			addSite(out, FamilyEnv, file, lineNo, "reads process.env in a form the scanner cannot name")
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
		for _, hit := range tsRouteRe.FindAllStringSubmatch(code, -1) {
			receiver, method, path := hit[1], strings.ToUpper(hit[2]), normalizeRoutePath(hit[3])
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
		for _, hit := range tsArrayRouteRe.FindAllStringSubmatch(code, -1) {
			receiver, method := hit[1], strings.ToUpper(hit[2])
			if method == "ALL" {
				method = "ANY"
			}
			for _, item := range strings.Split(hit[3], ",") {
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
	hasParser := false
	typerFile := false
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
		if strings.Contains(code, "add_argument(") || strings.Contains(code, "ArgumentParser(") || strings.Contains(code, "add_parser(") ||
			strings.Contains(code, "import click") || strings.Contains(code, "import typer") {
			hasParser = true
		}
		if strings.Contains(code, "import typer") || strings.Contains(code, "from typer") {
			typerFile = true
		}
	}
	// Flask/FastAPI router prefixes by variable.
	prefixes := map[string]string{}
	constructor := regexp.MustCompile(`([A-Za-z_][\w]*)\s*=\s*(?:Flask|FastAPI|APIRouter|Blueprint)\s*\((.*)$`)
	blueprint := regexp.MustCompile(`register_blueprint\s*\(\s*([A-Za-z_][\w]*)[^)]*url_prefix\s*=\s*['"]([^'"]+)['"]`)
	includeRouter := regexp.MustCompile(`include_router\s*\(\s*([A-Za-z_][\w]*)[^)]*prefix\s*=\s*['"]([^'"]+)['"]`)
	for i, line := range lines {
		code := stripLineComment(line, "#")
		window := code
		for j := i + 1; j < len(lines) && j <= i+3; j++ {
			window += strings.TrimSpace(stripLineComment(lines[j], "#"))
		}
		if m := constructor.FindStringSubmatch(window); len(m) > 2 {
			if p := kwargString(m[2], "url_prefix"); p != "" {
				prefixes[m[1]] = p
			} else if p := kwargString(m[2], "prefix"); p != "" {
				prefixes[m[1]] = p
			}
		}
		if m := blueprint.FindStringSubmatch(code); len(m) > 2 {
			prefixes[m[1]] = m[2]
		}
		if m := includeRouter.FindStringSubmatch(code); len(m) > 2 {
			// include_router's prefix sits before the router's own prefix.
			prefixes[m[1]] = joinRoute(m[2], prefixes[m[1]])
		}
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
		for _, hit := range pyDjango.FindAllStringSubmatch(code, -1) {
			path := normalizeRoutePath(hit[1])
			addScanItem(out, Obligation{ID: "route:GET " + path, Family: FamilyRoute, Name: "GET " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		for _, hit := range pyDjangoURL.FindAllStringSubmatch(code, -1) {
			path := normalizeRoutePath(strings.Trim(hit[1], "^$"))
			addScanItem(out, Obligation{ID: "route:GET " + path, Family: FamilyRoute, Name: "GET " + path, Site: fmt.Sprintf("%s:%d", file, lineNo), Detail: "source"})
		}
		if pyDjangoIncl.MatchString(code) {
			addSite(out, FamilyRoute, file, lineNo, "includes another URLconf; this Go target does not compose include prefixes")
		}
		if pyDynamicArg.MatchString(code) {
			addSite(out, FamilyFlag, file, lineNo, "declares an argument whose name is not a string literal")
		}
		if pyDynamicRt.MatchString(code) {
			addSite(out, FamilyRoute, file, lineNo, "declares a route whose path is not a string literal")
		}
		if pyArgv.MatchString(code) && !hasParser {
			addSite(out, FamilyCommand, file, lineNo, "reads sys.argv directly; the commands and flags are built by hand")
		}
	}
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
