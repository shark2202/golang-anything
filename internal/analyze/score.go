package analyze

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"golang-anything/internal/crates"
	"golang-anything/internal/model"
)

// scoreContext 是单元评分需要的仓库级信息。分组与逐文件视图共用它；
// 只是 all 数组不同（单元或文件）。
type scoreContext struct {
	lang         model.Lang
	packages     []packageInfo
	packageTests []int
	all          []*unitAgg
	files        []fileData
}

// scoreAgg 按 rust-anything 的公式计算就绪度、状态、优先级和说明。
func scoreAgg(a *unitAgg, ctx *scoreContext) UnitReport {
	packageTests := 0
	if a.pkg >= 0 && a.pkg < len(ctx.packageTests) {
		packageTests = ctx.packageTests[a.pkg]
	}
	var blocking []string
	unknown := 0
	for dep := range a.externalDeps {
		match := CrateFor(ctx.lang, dep)
		switch {
		case match == nil:
			unknown++
		case match.Fit == crates.None:
			blocking = append(blocking, dep)
		}
	}
	sort.Strings(blocking)

	riskPoints := 0.0
	for _, r := range a.risks {
		riskPoints += severityWeight(r.severity) * math.Log1p(float64(r.count))
	}
	sizePenalty := float64(a.loc) / 40
	fanInPenalty := math.Min(float64(a.fanIn)*1.5, 15)
	depPenalty := float64(len(blocking))*12 + float64(unknown)*4
	testBonus := 0.0
	if a.directTests > 0 {
		testBonus = 10
	} else if packageTests > 0 {
		testBonus = 4
	}
	readiness := math.Max(0, math.Min(100,
		100-riskPoints-sizePenalty-fanInPenalty-depPenalty+testBonus))

	keep := a.ui || a.platforms["ui"] || a.platforms["editor"]
	platform := a.risks["platform-specific"] != nil
	var notes []string
	status := "ready"
	switch {
	case platform:
		notes = append(notes, "Depends on the target (hardware registers, memory layout, inline assembly): keep in the source language, since a recording on this machine cannot vouch for the target.")
		status = "keep"
	case keep:
		if a.platforms["editor"] {
			notes = append(notes, "Runs in the editor's extension host: keep in the source language.")
		} else {
			notes = append(notes, "UI code: keep in the original language.")
		}
		status = "keep"
	case len(blocking) > 0 || a.risks["dynamic-code"] != nil:
		for _, dep := range blocking {
			notes = append(notes, fmt.Sprintf("`%s` has no Go equivalent.", dep))
		}
		if a.risks["dynamic-code"] != nil {
			notes = append(notes, "Uses dynamic code (eval, new Function or computed imports).")
		}
		status = "blocked"
	case readiness < 50 || a.parseErrors > 0:
		status = "caution"
	}

	exports, bridgeable := exportsOf(a, ctx.files)
	kept := keptOf(a, ctx.files)
	if (status == "ready" || status == "caution") && exports > 0 && bridgeable == 0 {
		status = "caution"
		notes = append([]string{"Every export is JS-shaped (callbacks, plugin objects, iterators): porting the logic means adding a data-only function, an API change."}, notes...)
	}
	if a.parseErrors > 0 {
		notes = append(notes, fmt.Sprintf("%d parse errors: results for this unit are partial.", a.parseErrors))
	}
	if unknown > 0 {
		notes = append(notes, fmt.Sprintf("%d dependencies not in the crate table: check them by hand.", unknown))
	}
	if a.unresolved > 0 {
		notes = append(notes, fmt.Sprintf("%d imports use aliases or virtual modules and were not followed.", a.unresolved))
	}
	if len(a.members) > 1 {
		var others []string
		for _, m := range a.members {
			if m >= 0 && m < len(ctx.all) && ctx.all[m].id != a.id {
				others = append(others, "`"+ctx.all[m].id+"`")
			}
		}
		if len(others) > 0 {
			notes = append(notes, fmt.Sprintf("Import cycle with %s: port them together.", strings.Join(others, ", ")))
		}
	}
	if !keep && len(a.deps) > 0 {
		names := aggIDs(a.deps, ctx.all)
		for i := range names {
			names[i] = "`" + names[i] + "`"
		}
		one := "them"
		if len(names) == 1 {
			one = "it"
		}
		notes = append(notes, fmt.Sprintf("Imports %s: port %s first, or port them together.",
			strings.Join(names, ", "), one))
	} else if !keep && len(a.deps) == 0 {
		if len(a.workspaceDeps) == 0 {
			notes = append(notes, "Leaf: imports no other unit.")
		} else {
			names := sortedSet(a.workspaceDeps)
			for i := range names {
				names[i] = "`" + names[i] + "`"
			}
			one := "those packages"
			if len(names) == 1 {
				one = "that package"
			}
			notes = append(notes, fmt.Sprintf("Imports %s from another workspace package: port %s first.",
				strings.Join(names, ", "), one))
		}
	}
	if a.directTests > 0 {
		if a.directTests == 1 {
			notes = append(notes, "1 test file imports it directly.")
		} else {
			notes = append(notes, fmt.Sprintf("%d test files import it directly.", a.directTests))
		}
	} else if packageTests == 0 && !keep {
		notes = append(notes, "No tests found: write characterization tests against the original code first.")
	}

	stringOps := 0
	if r := a.risks["string-offsets"]; r != nil {
		stringOps = r.count
	}
	density := 0.0
	if a.loc > 0 {
		density = math.Round(float64(a.loops+stringOps)*100/float64(a.loc)*10) / 10
	}
	bridge := bridgeName(ctx.lang, status)
	if ctx.lang == model.Ts && status != "keep" {
		if a.nodeReach || a.platforms["node"] {
			bridge = "napi-rs"
		}
		if bridge == "wasm-bindgen" {
			notes = append(notes, "Portable code: wasm-bindgen keeps it running in browsers and Node. It needs the wasm32-unknown-unknown target and wasm-bindgen; `bridge --kind napi` runs with what Node already has.")
		}
	}

	risks := make([]model.Risk, 0, len(a.risks))
	for _, key := range a.riskOrder {
		r := a.risks[key]
		risks = append(risks, model.Risk{
			Title: r.title, Risk: r.key, Severity: r.severity,
			Line: r.line, Count: r.count, Samples: append([]string{}, r.samples...),
		})
	}
	severityRank := map[string]int{"high": 0, "medium": 1, "low": 2}
	sort.Slice(risks, func(i, j int) bool {
		if severityRank[risks[i].Severity] != severityRank[risks[j].Severity] {
			return severityRank[risks[i].Severity] < severityRank[risks[j].Severity]
		}
		if risks[i].Count != risks[j].Count {
			return risks[i].Count > risks[j].Count
		}
		ri, rj := riskEnumRank[risks[i].Risk], riskEnumRank[risks[j].Risk]
		if ri != rj {
			return ri < rj
		}
		return risks[i].Title < risks[j].Title
	})

	files := make([]string, 0, len(a.files))
	lines := 0
	module := ""
	functions := make([]string, 0, exports)
	for _, i := range a.files {
		if i < 0 || i >= len(ctx.files) {
			continue
		}
		f := ctx.files[i]
		files = append(files, f.rel)
		lines += f.lines
		if len(a.files) == 1 {
			module = f.unit.Module
		}
		for _, fn := range f.unit.Funcs {
			if fn.Kept == "" {
				if ok, _ := fn.Bridgeable(); ok {
					functions = append(functions, fn.Name)
				}
			}
		}
	}
	sort.Strings(files)
	sort.Strings(functions)

	return UnitReport{
		ID:            a.id,
		Package:       packageName(ctx.packages, a.pkg),
		Files:         files,
		LOC:           a.loc,
		Wave:          a.wave,
		Readiness:     int(math.Round(readiness)),
		Status:        status,
		Bridge:        bridge,
		Platforms:     sortedSet(a.platforms),
		Risks:         risks,
		InternalDeps:  aggIDs(a.deps, ctx.all),
		WorkspaceDeps: sortedSet(a.workspaceDeps),
		ExternalDeps:  sortedSet(a.externalDeps),
		DirectTests:   a.directTests,
		FanIn:         a.fanIn,
		Density:       density,
		Priority:      priority(readiness, density, a.loc, a.directTests, packageTests),
		Exports:       exports,
		Bridgeable:    bridgeable,
		Notes:         notes,
		Path:          a.id,
		Lang:          ctx.lang,
		Module:        module,
		Lines:         lines,
		Functions:     functions,
		Kept:          kept,
	}
}

func exportsOf(a *unitAgg, files []fileData) (int, int) {
	exports, bridgeable := 0, 0
	for _, i := range a.files {
		if i < 0 || i >= len(files) {
			continue
		}
		for _, fn := range files[i].unit.Funcs {
			exports++
			if fn.Kept == "" {
				if ok, _ := fn.Bridgeable(); ok {
					bridgeable++
				}
			}
		}
	}
	return exports, bridgeable
}

func keptOf(a *unitAgg, files []fileData) []model.Kept {
	var out []model.Kept
	seen := map[string]bool{}
	for _, i := range a.files {
		if i < 0 || i >= len(files) {
			continue
		}
		for _, fn := range files[i].unit.Funcs {
			reason := fn.Kept
			if reason == "" {
				if ok, why := fn.Bridgeable(); !ok {
					reason = why
				}
			}
			if reason == "" {
				continue
			}
			key := fn.Name + "\x00" + reason
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, model.Kept{Name: fn.Name, Reason: reason, Line: fn.Line})
		}
	}
	return out
}

func packageName(packages []packageInfo, pkg int) string {
	if pkg >= 0 && pkg < len(packages) {
		return packages[pkg].Name
	}
	return ""
}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func aggIDs(set map[int]bool, all []*unitAgg) []string {
	out := make([]string, 0, len(set))
	for i := range set {
		if i >= 0 && i < len(all) {
			out = append(out, all[i].id)
		}
	}
	sort.Strings(out)
	return out
}

func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

// flagged 标记含 Node 平台的单元。
func flagged(all []*unitAgg) []bool {
	out := make([]bool, len(all))
	for i, a := range all {
		out[i] = a.platforms["node"]
	}
	return out
}

// reaches 复刻 rust-anything：一个单元在它导入的任意单元使用 Node 时也算 Node。
func reaches(edges [][]int, flags []bool) []bool {
	out := append([]bool{}, flags...)
	changed := true
	for changed {
		changed = false
		for v := range edges {
			if !out[v] {
				for _, w := range edges[v] {
					if w >= 0 && w < len(out) && out[w] {
						out[v] = true
						changed = true
						break
					}
				}
			}
		}
	}
	return out
}

// buildPackages 生成包汇总，顺序为拓扑序，空包被过滤，并重新编号。
func buildPackages(packages []packageInfo, groups []*unitAgg, units []UnitReport,
	packageTests []int, nodeReach []bool) []PackageReport {
	names := map[string]int{}
	for i, p := range packages {
		names[p.Name] = i
	}
	depsOf := make([][]int, len(packages))
	for i, p := range packages {
		seen := map[int]bool{}
		for _, dep := range append(append([]string{}, p.Deps...), p.DevDeps...) {
			if j, ok := names[dep]; ok && j != i {
				seen[j] = true
			}
		}
		for j := range seen {
			depsOf[i] = append(depsOf[i], j)
		}
		sort.Ints(depsOf[i])
	}
	order := topologicalOrder(depsOf)
	unitsByPkg := make([][]string, len(packages))
	for i, g := range groups {
		unitsByPkg[g.pkg] = append(unitsByPkg[g.pkg], units[i].ID)
	}
	nodeByPkg := make([]bool, len(packages))
	for i, g := range groups {
		if nodeReach != nil && i < len(nodeReach) && nodeReach[i] {
			src := packages[g.pkg].SrcRoot
			if src == "" || g.id == src || strings.HasPrefix(g.id, src+"/") {
				nodeByPkg[g.pkg] = true
			}
		}
	}
	out := make([]PackageReport, 0, len(packages))
	for _, i := range order {
		if len(unitsByPkg[i]) == 0 {
			continue
		}
		deps := make([]string, 0, len(depsOf[i]))
		for _, j := range depsOf[i] {
			deps = append(deps, packages[j].Name)
		}
		sort.Strings(deps)
		unitList := append([]string{}, unitsByPkg[i]...)
		sort.Strings(unitList)
		out = append(out, PackageReport{
			Name: packages[i].Name, Dir: packages[i].Dir, Order: len(out) + 1,
			Runtime:       runtimeLabel(nodeByPkg[i]),
			WorkspaceDeps: deps,
			TestFiles:     packageTests[i],
			Units:         unitList,
		})
	}
	return out
}

func runtimeLabel(node bool) string {
	if node {
		return "node"
	}
	return "portable"
}

// riskEnumRank 是 rust-anything Risk 枚举的声明顺序；severity/count 相同的
// 风险按它排序（稳定排序保留 BTreeMap 顺序）。
var riskEnumRank = func() map[string]int {
	order := []string{
		"string-offsets", "regex-syntax", "dynamic-regex", "dynamic-code",
		"dynamic-typing", "ordered-collections", "exceptions", "async",
		"generators", "class-inheritance", "reflection", "callbacks",
		"number-semantics", "json", "integer-semantics", "division-semantics",
		"unordered-iteration", "pointers", "concurrency", "null-references",
		"monkeypatching", "already-compiled", "array-parameters",
		"platform-specific", "clock-and-random", "pipeline-output",
		"case-insensitive", "loose-conversion", "intl", "date-parsing", "web-apis",
	}
	out := make(map[string]int, len(order))
	for i, key := range order {
		out[key] = i
	}
	out["unknown"] = len(order)
	return out
}()

// RiskSlug 把 Go 解析器的中文风险标题映射到 rust-anything 的 kebab-case
// 枚举。无法识别的标题返回 "unknown"，同时保留 Title 供人阅读。
func RiskSlug(title string) string {
	lower := strings.ToLower(title)
	switch {
	case strings.Contains(title, "动态代码"):
		return "dynamic-code"
	case strings.Contains(title, "动态类型"):
		return "dynamic-typing"
	case strings.Contains(title, "动态正则"):
		return "dynamic-regex"
	case strings.Contains(title, "日期解析"):
		return "date-parsing"
	case strings.Contains(title, "正则"):
		return "regex-syntax"
	case strings.Contains(title, "有序集合顺序") || strings.Contains(lower, "insertion order"):
		return "ordered-collections"
	case strings.Contains(title, "哈希迭代顺序") || strings.Contains(lower, "hash iteration"):
		return "unordered-iteration"
	case strings.Contains(title, "整数宽度"):
		return "integer-semantics"
	case strings.Contains(title, "除法与取模"):
		return "division-semantics"
	case strings.Contains(title, "时钟") || strings.Contains(title, "随机"):
		return "clock-and-random"
	case strings.Contains(title, "异步") || strings.Contains(lower, "promise"):
		return "async"
	case strings.Contains(title, "生成器"):
		return "generators"
	case strings.Contains(title, "类继承"):
		return "class-inheritance"
	case strings.Contains(title, "JSON"):
		return "json"
	case strings.Contains(title, "隐式类型转换"):
		return "loose-conversion"
	case strings.Contains(title, "字符串偏移") || strings.Contains(title, "字符串切片"):
		return "string-offsets"
	case strings.Contains(title, "已编译"):
		return "already-compiled"
	case strings.Contains(title, "反射"):
		return "reflection"
	case strings.Contains(title, "并发"):
		return "concurrency"
	case strings.Contains(title, "指针"):
		return "pointers"
	case strings.Contains(title, "空引用"):
		return "null-references"
	case strings.Contains(title, "猴子补丁") || strings.Contains(title, "运行时"):
		return "monkeypatching"
	case strings.Contains(title, "数组参数") || strings.Contains(title, "numpy"):
		return "array-parameters"
	case strings.Contains(title, "平台相关"):
		return "platform-specific"
	case strings.Contains(title, "管道"):
		return "pipeline-output"
	case strings.Contains(title, "大小写不敏感"):
		return "case-insensitive"
	case strings.Contains(title, "Intl") || strings.Contains(title, "区域"):
		return "intl"
	case strings.Contains(title, "日期"):
		return "date-parsing"
	case strings.Contains(title, "URL") || strings.Contains(title, "编码"):
		return "web-apis"
	case strings.Contains(title, "回调"):
		return "callbacks"
	case strings.Contains(title, "有序集合"):
		return "ordered-collections"
	case strings.Contains(title, "异常"):
		return "exceptions"
	case strings.Contains(title, "数字语义"):
		return "number-semantics"
	}
	return "unknown"
}
