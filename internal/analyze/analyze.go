// Package analyze 列出仓库中的单元、导出函数、
// 让 Go 端口产生差异的风险，以及从哪里开始。
package analyze

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang-anything/internal/crates"
	"golang-anything/internal/csparse"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/javaparse"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
	"golang-anything/internal/pyparse"
	"golang-anything/internal/swiftparse"
	walkpkg "golang-anything/internal/walk"
)

// Report 是一个仓库的移植计划。顶层 schema 与 rust-anything 的
// `analyze --json` 相同。`language`/`summary`/`packages`/`dependencies`/
// `warnings` 与 rust-anything 同形；`target` 和 `root` 是 Go 目标的扩展
// （rust-anything 不输出它们），保留给已有消费者。
//
// `units[]` 按源文件夹分组，与 rust-anything 的行为一致；单文件调用方
// （map、go、Markdown 中的文件列表）继续使用 `file_units[]`，它是同一
// 形状的逐文件视图。两个数组都保留 Go 的 path/lang/lines/functions/kept
// 字段；分组单元的 path 等于 id。
type Report struct {
	Schema       string             `json:"schema"`
	Language     string             `json:"language"`
	Summary      Summary            `json:"summary"`
	Packages     []PackageReport    `json:"packages"`
	Units        []UnitReport       `json:"units"`
	StartHere    []string           `json:"start_here"`
	Dependencies []DependencyReport `json:"dependencies"`
	Warnings     []string           `json:"warnings,omitempty"`

	// WholeApp 只在 `analyze --whole-app` 时非空；普通 analyze 不输出该
	// 字段（rust-anything 用 skip_serializing_if = Option::is_none）。
	WholeApp *WholeApp `json:"whole_app,omitempty"`

	// FileUnits 是逐文件的兼容视图：id 等于 path，files 只有当前文件。
	// rust-anything 没有这个字段；Go 的 bridge/record 仍以单个文件为单元。
	FileUnits []UnitReport `json:"file_units"`

	// Go 目标扩展。
	Target string `json:"target"`
	Root   string `json:"root"`
}

// Summary 是分析计数，与 rust-anything 的 Summary 同形。LOC 是逻辑行
// （非空、非整行注释），不是物理行数。
type Summary struct {
	Packages    int `json:"packages"`
	SourceFiles int `json:"source_files"`
	TestFiles   int `json:"test_files"`
	UIFiles     int `json:"ui_files"`
	LOC         int `json:"loc"`
	Units       int `json:"units"`
	Ready       int `json:"ready"`
	Caution     int `json:"caution"`
	Blocked     int `json:"blocked"`
	Keep        int `json:"keep"`
	ParseErrors int `json:"parse_errors"`
}

// PackageReport 是一个源码包的汇总。包由 package.json、pyproject/setup、
// pom.xml/Gradle、Gemfile/gemspec 发现；没有清单时按根目录派生。
type PackageReport struct {
	Name          string   `json:"name"`
	Dir           string   `json:"dir"`
	Order         int      `json:"order"`
	Runtime       string   `json:"runtime"`
	WorkspaceDeps []string `json:"workspace_deps"`
	TestFiles     int      `json:"test_files"`
	Units         []string `json:"units"`
}

// DependencyReport 是一个外部依赖及它在 Go 目标的对应物。
//
// crates 为 null 表示对照表没有这一行，fit 为 "unknown"；这与
// rust-anything 的 Option<&str> 序列化一致。
type DependencyReport struct {
	Name   string  `json:"name"`
	UsedBy int     `json:"used_by"`
	Crates *string `json:"crates"`
	Fit    string  `json:"fit"`
	Note   string  `json:"note"`
}

// UnitReport 是一个单元或文件的计划。字段同时包含 rust-anything
// `analyze --json` 的 units[] 形状（id/status/bridge/exports/...）和 Go 目标
// 自己的字段（path/lang/module/lines/functions/kept），后者不删除。
//
// 分组单元（units[]）的 id 是源文件夹（末尾带 /），files 列出该文件夹里的
// 源文件；位于包源码根目录的单文件单元 id 是文件路径。file_units[] 的 id
// 始终等于 path。bridge 使用源语言的 rust-anything 绑定名
// （PyO3/JNI/Fiddle/napi-rs/...），表示该代码在 rust-anything 中会走哪座桥，
// 而不是 Go 端口实际直接 import 生成代码的方式。
type UnitReport struct {
	// rust-anything units[] 形状。
	ID            string       `json:"id"`
	Package       string       `json:"package"`
	Files         []string     `json:"files"`
	LOC           int          `json:"loc"`
	Wave          int          `json:"wave"`
	Readiness     int          `json:"readiness"`
	Status        string       `json:"status"`
	Bridge        string       `json:"bridge"`
	Platforms     []string     `json:"platforms"`
	Risks         []model.Risk `json:"risks"`
	InternalDeps  []string     `json:"internal_deps"`
	WorkspaceDeps []string     `json:"workspace_deps"`
	ExternalDeps  []string     `json:"external_deps"`
	DirectTests   int          `json:"direct_tests"`
	FanIn         int          `json:"fan_in"`
	Density       float64      `json:"density"`
	Priority      int          `json:"priority"`
	Exports       int          `json:"exports"`
	Bridgeable    int          `json:"bridgeable"`
	Notes         []string     `json:"notes"`

	// Go 目标字段：保留给已有消费者和 Markdown 输出。
	Path      string       `json:"path"`
	Lang      model.Lang   `json:"lang"`
	Module    string       `json:"module,omitempty"`
	Lines     int          `json:"lines"`
	Functions []string     `json:"functions"`
	Kept      []model.Kept `json:"kept,omitempty"`
}

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "target": true, "build": true, "dist": true,
	"out": true, "coverage": true, ".gradle": true, "vendor": true, ".venv": true,
	"venv": true, "__pycache__": true, gotarget.WorkDir: true, "testdata": true,
	"fixtures": true, "__fixtures__": true, "playground": true,
}

// skipDir prunes folders that never hold product code, before ignore rules run.
func skipDir(name string) bool { return skipDirs[name] }

// fileData 是一个被分析的源文件（测试文件只用于计 direct_tests）。
type fileData struct {
	rel       string
	lang      model.Lang
	kind      sourceKind
	text      string
	unit      model.Unit
	imports   []importRef
	platforms []string
	loc       int
	lines     int
	loops     int
	parseErr  bool
	pkg       int
	group     *unitAgg
}

// unitAgg 是单元（分组）或单个文件的汇总，评分函数对两者复用。
type unitAgg struct {
	id            string
	index         int
	pkg           int
	files         []int // fileData 下标
	ui            bool
	loc           int
	lines         int
	loops         int
	risks         map[string]*riskAgg
	riskOrder     []string
	platforms     map[string]bool
	deps          map[int]bool // 指向同一 all 数组的下标
	workspaceDeps map[string]bool
	externalDeps  map[string]bool
	unresolved    int
	parseErrors   int
	directTests   int
	fanIn         int
	wave          int
	members       []int
	nodeReach     bool
}

type riskAgg struct {
	title    string
	key      string
	severity string
	count    int
	line     int
	samples  []string
}

const samplesPerRisk = 3

// Analyze 遍历 root，报告可移植单元、依赖、包和批次。
func Analyze(root string, lang model.Lang) (Report, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return Report{}, err
	}
	requested := lang != ""
	counts, detected := detectLanguages(root)
	if lang == "" {
		lang = detected
	}
	if lang == "" {
		lang = model.Ts
	}
	report := Report{
		Schema: "rust-anything/analyze@1", Target: "go", Root: root,
		Language: rustLangName(lang),
		Units:    []UnitReport{}, StartHere: []string{}, FileUnits: []UnitReport{},
		Packages: []PackageReport{}, Dependencies: []DependencyReport{},
	}
	if !analyzable(lang) {
		// 本工具解析 TS/JS、Python、Java、Ruby、C#、Swift。C/Go/Kotlin/PHP/
		// PowerShell 能被识别，但不假装有 tree-sitter 解析器：给出空计划和
		// 明确说明，而不是把每个文件记成 parse error。
		reason := fmt.Sprintf("%s source files under %s are not analyzable by this tool; analyze reads TypeScript/JavaScript, Python, Java, Ruby, C# and Swift",
			rustLangName(lang), root)
		if lang == model.Go {
			reason = fmt.Sprintf("Go is the target language of this tool, not a source language; nothing under %s is analyzed. Analyze the TypeScript/JavaScript, Python, Java, Ruby, C# or Swift code instead", root)
		}
		report.Warnings = append(report.Warnings, reason)
		for _, other := range otherLanguages(counts, lang, analyzable) {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"%d %s source file(s) under %s are analyzable; pass --lang %s to analyze them",
				other.count, rustLangName(other.lang), root, rustLangName(other.lang)))
		}
		return report, nil
	}
	packages := discoverPackages(root, lang)
	// C# 的 record/普通类形状要跨文件收集一次；bridge 用同一套规则。
	var csharpShapes map[string]csparse.Shape
	if lang == model.Csharp {
		csharpShapes = csparse.CollectShapes(root)
	}
	// Java 的状态外泄分析要跨文件；index 在每个 Analyze 里只扫一次。
	var outsideStateIndex []model.Func
	// C# 的 bin/obj 等构建目录按语言跳过；bin 在别的项目里常放产品脚本，
	// 因此不能放进全局名单。
	skip := func(name string) bool {
		if skipDir(name) {
			return true
		}
		if lang == model.Csharp {
			switch name {
			case "bin", "obj", ".vs", "TestResults", "artifacts":
				return true
			}
		}
		if lang == model.Swift {
			switch name {
			case ".build", ".swiftpm", "DerivedData", "Pods", "Carthage", "artifacts":
				return true
			}
		}
		return false
	}
	var sources []fileData
	var tests []fileData
	summary := Summary{}
	walk := func(filePath string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if filePath != root && skip(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		unitLang, ok := languageOf(filePath)
		if !ok || unitLang != lang {
			return nil
		}
		rel, err := filepath.Rel(root, filePath)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		src, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		text := string(src)
		code := text
		if unitLang == model.Ts {
			code = langpkg.ScriptOf(rel, text)
		}
		kind := classifyFile(rel, unitLang)
		info := fileData{
			rel: rel, lang: unitLang, kind: kind, text: text,
			loc: model.LogicalLines(code, unitLang), lines: physicalLines(text),
			imports: importsOf(unitLang, rel, src), platforms: platformsOf(unitLang, rel, src),
			loops: loopsOf(codeOnly(code, unitLang), unitLang), parseErr: syntaxError(unitLang, code),
			pkg: owningPackage(packages, rel),
		}
		switch kind {
		case kindTest:
			summary.TestFiles++
			info.unit = model.Unit{Lang: unitLang, Path: rel, Text: text}
			tests = append(tests, info)
			return nil
		case kindUI:
			summary.UIFiles++
		default:
			summary.SourceFiles++
		}
		var unit model.Unit
		var perr error
		if unitLang == model.Csharp {
			unit = csparse.ParseWith(rel, src, csharpShapes)
		} else {
			unit, perr = parseUnit(unitLang, rel, src)
		}
		if perr != nil {
			info.parseErr = true
			summary.ParseErrors++
			return nil
		}
		if unitLang == model.Ts {
			// 未标注的 .js/.mjs：兄弟 .d.ts 优先，其次 JSDoc；与 bridge 同一路径。
			langpkg.ApplyAnnotations(root, rel, src, unit.Funcs)
		}
		if unitLang == model.Java || unitLang == model.Csharp {
			// 与 bridge/profile 同一口径：读时钟/locale/单例/static 字段的函数，
			// 以及调用它们的调用者，都在计划里标成保留。
			outside := gotarget.OutsideStateCalls(unitLang, root, &outsideStateIndex, unit.Funcs)
			reasons := gotarget.StateThroughCallsWith(unit.Funcs, outside)
			for i := range unit.Funcs {
				if reasons[i] != "" && unit.Funcs[i].Kept == "" {
					unit.Funcs[i].Kept = reasons[i]
				}
			}
		}
		info.unit = unit
		info.lines = physicalLines(text)
		if info.lines == 0 {
			info.lines = unit.Lines
		}
		sources = append(sources, info)
		return nil
	}
	if err := walkpkg.Walk(root, skip, walk); err != nil {
		return Report{}, err
	}

	if len(sources) == 0 && len(tests) == 0 {
		// 明确请求了一个可分析语言但仓库里是另一种语言：按 rust-anything
		// 的做法报错。
		if requested && analyzable(lang) && detected != "" && detected != lang {
			return Report{}, fmt.Errorf(
				"no %s source files found; the code here looks like %s",
				rustLangName(lang), rustLangName(detected))
		}
		hidden := walkpkg.IgnoredFiles(root, skip, extensionsOf(lang))
		compiled := compiledFiles(root)
		switch {
		case hidden > 0:
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"no source files were analyzed, but %d %s files under %s are excluded by ignore rules (.gitignore or .ignore files in this repository); the plan is empty because of them, not because there is nothing to port",
				hidden, rustLangName(lang), root))
		case compiled > 0:
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"no source files were found, only %d compiled or packaged files under %s; analyze ports source code, so point it at the source folder",
				compiled, root))
		default:
			if !requested && len(counts) == 0 {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"no source files of a supported language (TS/JS, Python, Java, Ruby) under %s",
					root))
			} else {
				report.Warnings = append(report.Warnings,
					fmt.Sprintf("no %s source files found under %s", rustLangName(lang), root))
			}
		}
	}
	for _, other := range otherLanguages(counts, lang, analyzable) {
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"%d %s source file(s) under %s are not part of this plan; pass --lang %s to analyze them",
			other.count, rustLangName(other.lang), root, rustLangName(other.lang)))
	}
	for _, other := range unsupportedLanguageList(counts, lang) {
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"%d %s source file(s) under %s are not analyzable by this tool; analyze reads TypeScript/JavaScript, Python, Java, Ruby, C# and Swift",
			other.count, rustLangName(other.lang), root))
	}

	// 分组：一个源文件夹一个单元；包源码根目录下的单文件自成一个单元。
	groupOf := map[string]*unitAgg{}
	var groups []*unitAgg
	for i := range sources {
		id := unitID(packages[sources[i].pkg], sources[i].rel)
		g, ok := groupOf[id]
		if !ok {
			g = newAgg(id, sources[i].pkg)
			g.index = len(groups)
			groups = append(groups, g)
			groupOf[id] = g
		}
		g.files = append(g.files, i)
		if sources[i].kind == kindUI {
			g.ui = true
		}
		sources[i].group = g
	}
	// 文件视图与分组视图共用同一批评分逻辑。
	fileAggs := make([]*unitAgg, len(sources))
	for i := range sources {
		a := newAgg(sources[i].rel, sources[i].pkg)
		a.index = i
		a.files = []int{i}
		a.ui = sources[i].kind == kindUI
		fileAggs[i] = a
	}

	metas := make([]unitMeta, len(sources))
	for i := range sources {
		metas[i] = unitMeta{
			rel: sources[i].rel, lang: sources[i].lang, module: sources[i].unit.Module,
			platforms: sources[i].platforms, imports: sources[i].imports,
		}
	}
	res := newResolver(metas)
	packageNames := map[string]int{}
	for i, p := range packages {
		packageNames[p.Name] = i
	}
	fileInternal := make([]map[int]bool, len(sources))
	for i := range fileInternal {
		fileInternal[i] = map[int]bool{}
	}
	for i := range sources {
		meta := metas[i]
		g := sources[i].group
		for _, ref := range sources[i].imports {
			r := res.resolve(sources[i].rel, meta, ref)
			switch {
			case r.internal && r.unit != i:
				fileInternal[i][r.unit] = true
				if other := sources[r.unit].group; other != g {
					g.deps[other.index] = true
				}
			case r.external != "" && !ref.typeOnly:
				if pkg, ok := packageNames[r.external]; ok && pkg != sources[i].pkg {
					g.workspaceDeps[r.external] = true
					fileAggs[i].workspaceDeps[r.external] = true
					continue
				}
				g.externalDeps[r.external] = true
				fileAggs[i].externalDeps[r.external] = true
			case !r.resolved && !r.platform && !ref.typeOnly:
				g.unresolved++
				fileAggs[i].unresolved++
			}
		}
	}
	// 测试：直接导入的单元计 direct_tests；导入的包计 test_files。
	packageTests := make([]int, len(packages))
	testHits := make([]map[string]bool, len(groups))
	fileTestHits := make([]map[string]bool, len(sources))
	for i := range testHits {
		testHits[i] = map[string]bool{}
	}
	for i := range fileTestHits {
		fileTestHits[i] = map[string]bool{}
	}
	for i := range tests {
		own := tests[i].pkg
		packageTests[own]++
		meta := unitMeta{rel: tests[i].rel, lang: tests[i].lang}
		hitPackages := map[int]bool{}
		for _, ref := range tests[i].imports {
			r := res.resolve(tests[i].rel, meta, ref)
			switch {
			case r.internal:
				g := sources[r.unit].group
				testHits[g.index][tests[i].rel] = true
				fileTestHits[r.unit][tests[i].rel] = true
				if p := sources[r.unit].pkg; p != own {
					hitPackages[p] = true
				}
			case r.external != "" && !ref.typeOnly:
				if p, ok := packageNames[r.external]; ok && p != own {
					hitPackages[p] = true
				}
			}
		}
		for p := range hitPackages {
			packageTests[p]++
		}
	}

	// 聚合风险、平台、行数和导出。
	for i := range sources {
		src := &sources[i]
		g := src.group
		for _, a := range []*unitAgg{g, fileAggs[i]} {
			a.loc += src.loc
			a.lines += src.lines
			a.loops += src.loops
			if src.parseErr {
				a.parseErrors++
			}
			for _, p := range src.platforms {
				a.platforms[p] = true
			}
			for _, r := range src.unit.Risks {
				addRisk(a, src.rel, r)
			}
		}
	}
	for i := range sources {
		fileAggs[i].directTests = len(fileTestHits[i])
	}
	for i := range groups {
		groups[i].directTests = len(testHits[i])
	}
	// fan_in 与 wave。
	groupEdges := make([][]int, len(groups))
	for i := range groups {
		for j := range groups[i].deps {
			groupEdges[i] = append(groupEdges[i], j)
			groups[j].fanIn++
		}
		sort.Ints(groupEdges[i])
	}
	fileEdges := make([][]int, len(fileAggs))
	for i := range fileAggs {
		for j := range fileInternal[i] {
			fileEdges[i] = append(fileEdges[i], j)
			fileAggs[j].fanIn++
		}
		sort.Ints(fileEdges[i])
	}
	groupWaves, groupMembers := waves(groupEdges)
	for i := range groups {
		groups[i].wave = groupWaves[i]
		groups[i].members = groupMembers[i]
	}
	// 文件视图沿用所属分组的 wave，单文件之间的依赖只影响 fan_in。
	for i := range sources {
		fileAggs[i].wave = sources[i].group.wave
	}
	nodeReach := reaches(groupEdges, flagged(groups))
	for i := range groups {
		groups[i].nodeReach = nodeReach[i]
	}
	for i := range sources {
		fileAggs[i].nodeReach = sources[i].group.nodeReach
		for _, p := range sources[i].platforms {
			if p == "node" {
				fileAggs[i].nodeReach = true
			}
		}
	}
	ctx := &scoreContext{
		lang: lang, packages: packages, packageTests: packageTests,
		all: groups, files: sources,
	}
	unitsByGroup := make([]UnitReport, len(groups))
	for i := range groups {
		unitsByGroup[i] = scoreAgg(groups[i], ctx)
	}
	units := append([]UnitReport{}, unitsByGroup...)
	sort.Slice(units, func(i, j int) bool { return units[i].ID < units[j].ID })
	fileCtx := &scoreContext{
		lang: lang, packages: packages, packageTests: packageTests,
		all: fileAggs, files: sources,
	}
	fileUnits := make([]UnitReport, len(fileAggs))
	for i := range fileAggs {
		fileUnits[i] = scoreAgg(fileAggs[i], fileCtx)
	}
	sort.Slice(fileUnits, func(i, j int) bool { return fileUnits[i].ID < fileUnits[j].ID })

	summary.Packages = len(packages)
	summary.Units = len(units)
	summary.LOC = 0
	for i := range sources {
		if sources[i].kind != kindTest {
			summary.LOC += sources[i].loc
		}
		if sources[i].parseErr {
			summary.ParseErrors++
		}
	}
	for i := range tests {
		if tests[i].parseErr {
			summary.ParseErrors++
		}
	}
	for _, u := range units {
		switch u.Status {
		case "ready":
			summary.Ready++
		case "caution":
			summary.Caution++
		case "blocked":
			summary.Blocked++
		case "keep":
			summary.Keep++
		}
	}
	report.Summary = summary
	report.Units = units
	report.FileUnits = fileUnits
	report.Packages = buildPackages(packages, groups, unitsByGroup, packageTests, nodeReach)
	report.Dependencies = buildDependencies(lang, unitsByGroup, groups)
	report.StartHere = selectStartHere(units)
	return report, nil
}

func newAgg(id string, pkg int) *unitAgg {
	return &unitAgg{
		id: id, pkg: pkg,
		risks:         map[string]*riskAgg{},
		platforms:     map[string]bool{},
		deps:          map[int]bool{},
		workspaceDeps: map[string]bool{},
		externalDeps:  map[string]bool{},
	}
}

func addRisk(a *unitAgg, rel string, r model.Risk) {
	key := RiskSlug(r.Title)
	agg, ok := a.risks[key]
	if !ok {
		agg = &riskAgg{
			title: r.Title, key: key, severity: r.Severity,
			line: r.Line,
		}
		a.risks[key] = agg
		a.riskOrder = append(a.riskOrder, key)
	}
	agg.count += r.Count
	if agg.count == r.Count {
		agg.severity = r.Severity
	}
	lines := r.Lines
	if len(lines) == 0 && r.Line > 0 {
		lines = []int{r.Line}
	}
	for _, line := range lines {
		if line <= 0 {
			continue
		}
		sample := fmt.Sprintf("%s:%d", rel, line)
		if len(agg.samples) < samplesPerRisk && !containsString(agg.samples, sample) {
			agg.samples = append(agg.samples, sample)
		}
	}
}

func physicalLines(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

func parseUnit(lang model.Lang, rel string, src []byte) (model.Unit, error) {
	switch lang {
	case model.Python:
		return pyparse.Parse(rel, src), nil
	case model.Java:
		return javaparse.Parse(rel, src), nil
	case model.Csharp:
		return csparse.Parse(rel, src), nil
	case model.Swift:
		return swiftparse.Parse(rel, src), nil
	default:
		return langpkg.Parse(lang, rel, src)
	}
}

// rustLangName 是 rust-anything 的 Lang 序列化名：TS 是 "ts"，不是
// Go manifest 里的 "typescript"。
func rustLangName(lang model.Lang) string {
	switch lang {
	case model.Ts:
		return "ts"
	case model.Python:
		return "python"
	case model.Java:
		return "java"
	case model.Ruby:
		return "ruby"
	case model.C:
		return "c"
	case model.Go:
		return "go"
	case model.Kotlin:
		return "kotlin"
	case model.Php:
		return "php"
	case model.Csharp:
		return "csharp"
	case model.Swift:
		return "swift"
	case model.Powershell:
		return "powershell"
	}
	return string(lang)
}

// unitID 复刻 rust-anything 的 unit_id：包源码根目录下的文件夹是一个单元，
// 直接放在源码根目录的文件以完整路径自成单元。
func unitID(pkg packageInfo, rel string) string {
	base := pkg.Dir
	if pkg.SrcRoot != "" && (rel == pkg.SrcRoot || strings.HasPrefix(rel, pkg.SrcRoot+"/")) {
		base = pkg.SrcRoot
	}
	relToBase := rel
	if base != "" {
		if rel == base {
			relToBase = ""
		} else if strings.HasPrefix(rel, base+"/") {
			relToBase = rel[len(base)+1:]
		}
	}
	if i := strings.LastIndex(relToBase, "/"); i >= 0 {
		return joinPath(base, relToBase[:i]) + "/"
	}
	return rel
}

func joinPath(dir, rest string) string {
	if dir == "" {
		return rest
	}
	if rest == "" {
		return dir
	}
	return dir + "/" + rest
}

// Waves 按强连通分量给单元分层，供 whole-app 分批复用。返回每个节点的
// wave 和它所在的分量。
func Waves(edges [][]int) ([]int, [][]int) {
	return waves(edges)
}

// selectStartHere 复刻 rust-anything 的起点选择：ready 且至少 20 行、
// 有可桥接导出的单元优先；不足 3 个时加入 caution；小仓库再放宽到 1 行。
func selectStartHere(units []UnitReport) []string {
	pick := func(statuses map[string]bool, minLOC int) []UnitReport {
		var list []UnitReport
		for _, u := range units {
			if statuses[u.Status] && u.LOC >= minLOC && u.Bridgeable > 0 {
				list = append(list, u)
			}
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Priority != list[j].Priority {
				return list[i].Priority > list[j].Priority
			}
			if list[i].Readiness != list[j].Readiness {
				return list[i].Readiness > list[j].Readiness
			}
			if list[i].Wave != list[j].Wave {
				return list[i].Wave < list[j].Wave
			}
			if list[i].Density != list[j].Density {
				return list[i].Density > list[j].Density
			}
			return list[i].ID < list[j].ID
		})
		return list
	}
	list := pick(map[string]bool{"ready": true}, 20)
	if len(list) < 3 {
		list = pick(map[string]bool{"ready": true, "caution": true}, 20)
	}
	if len(list) == 0 {
		list = pick(map[string]bool{"ready": true, "caution": true}, 1)
	}
	out := make([]string, 0, 10)
	for _, u := range list {
		if len(out) == 10 {
			break
		}
		out = append(out, u.ID)
	}
	return out
}

// buildDependencies 汇总非 keep 单元的外部依赖，并按 rust-anything 的
// fit 顺序排序：none、unknown、partial、good。
func buildDependencies(lang model.Lang, units []UnitReport, groups []*unitAgg) []DependencyReport {
	used := map[string]int{}
	for i := range units {
		if units[i].Status == "keep" {
			continue
		}
		for name := range groups[i].externalDeps {
			used[name]++
		}
	}
	out := make([]DependencyReport, 0, len(used))
	for name, n := range used {
		dep := DependencyReport{Name: name, UsedBy: n, Fit: "unknown"}
		if match := CrateFor(lang, name); match != nil {
			crates := match.Crates
			dep.Crates = &crates
			dep.Fit = string(match.Fit)
			dep.Note = match.Note
		}
		out = append(out, dep)
	}
	rank := func(fit string) int {
		switch fit {
		case "none":
			return 0
		case "unknown":
			return 1
		case "partial":
			return 2
		default:
			return 3
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if rank(out[i].Fit) != rank(out[j].Fit) {
			return rank(out[i].Fit) < rank(out[j].Fit)
		}
		if out[i].UsedBy != out[j].UsedBy {
			return out[i].UsedBy > out[j].UsedBy
		}
		return out[i].Name < out[j].Name
	})
	return out
}

var (
	loopRe     = regexp.MustCompile(`\b(for|while)\b`)
	rubyLoopRe = regexp.MustCompile(`\.(each|map|each_with_index|times|each_char|select|reduce|inject|each_with_object|flat_map)\b|\b(for|while|until)\b`)
)

// loopsOf 只数循环；注释和字符串在调用前会被 codeOnly 清空，字符串偏移
// 在风险计数里另算，避免密度重复计数。Ruby 的 each/map 等块也与
// rust-anything 一样算作循环。
func loopsOf(code string, lang model.Lang) int {
	re := loopRe
	if lang == model.Ruby {
		re = rubyLoopRe
	}
	n := 0
	for _, line := range strings.Split(code, "\n") {
		if re.MatchString(line) {
			n++
		}
	}
	return n
}

// severityWeight 是 rust-anything 的就绪度权重。
func severityWeight(severity string) float64 {
	switch severity {
	case "high":
		return 6
	case "medium":
		return 3
	default:
		return 1
	}
}

// priority 复刻 rust-anything：就绪度与移植价值各占一半。价值来自计算密度、
// 测试覆盖和规模；80 行以下太少，600 行以上太大，都不适合作为第一步。
func priority(readiness, density float64, loc, directTests, packageTests int) int {
	compute := math.Min(density*4, 50)
	tests := 0.0
	if directTests > 0 {
		tests = 30
	} else if packageTests > 0 {
		tests = 15
	}
	size := 10.0
	switch {
	case loc < 80:
		size = float64(loc) / 4
	case loc < 600:
		size = 20
	}
	value := compute + tests + size
	return int(math.Round(math.Max(0, math.Min(100, readiness*0.5+value*0.5))))
}

// bridgeName 是 rust-anything 的 Bridge 枚举序列化值：serde kebab-case
// 得到 "pyo3"、"keep-in-js"、"c-abi" 等。Go 端口直接 import 生成代码，
// 不需要绑定层；这里报告的是该单元在 rust-anything 中会使用的桥。
func bridgeName(lang model.Lang, status string) string {
	if status == "keep" {
		return "keep-in-js"
	}
	switch lang {
	case model.Ts:
		return "wasm-bindgen"
	case model.Python:
		return "pyo3"
	case model.Java, model.Kotlin:
		return "jni"
	case model.Ruby:
		return "fiddle"
	case model.C:
		return "c-abi"
	case model.Go:
		return "cgo"
	case model.Php:
		return "php-ffi"
	case model.Csharp:
		return "dotnet-ffi"
	case model.Powershell:
		return "pwsh-ffi"
	}
	return "direct"
}

// Port 是仓库下发现的一个已有端口。
type Port struct {
	Dir       string     `json:"dir"`
	Lang      model.Lang `json:"lang"`
	Unit      string     `json:"unit"`
	Package   string     `json:"package"`
	Functions int        `json:"functions"`
	Cases     int        `json:"cases"`
	// ChangedUpstream 非空时，源单元在录制后已变化，值是原因。
	ChangedUpstream string `json:"changed_upstream,omitempty"`
}

// ChangedPorts 统计源单元已变化的端口。
func ChangedPorts(ports []Port) int {
	n := 0
	for _, p := range ports {
		if p.ChangedUpstream != "" {
			n++
		}
	}
	return n
}

// CrateFor 是依赖在 Go 目标中的对应物：TS/Python/Java/C# 查各自的表，其余
// 语言没有 Go 对照表。
func CrateFor(lang model.Lang, name string) *crates.CrateMatch {
	switch lang {
	case model.Ts:
		return crates.Find("ts", name)
	case model.Python:
		return crates.Find("python", name)
	case model.Java:
		return crates.Find("java", name)
	case model.Csharp:
		return crates.Find("csharp", name)
	case model.Swift:
		return crates.Find("swift", name)
	}
	return nil
}

// Ports 查找 root 下所有 golang-anything.json。
func Ports(root string) ([]Port, error) {
	return PortsWith(root, nil)
}

// PortsWith 额外扫描 --crates 指定的文件夹；仓库外端口的 Dir 是绝对路径。
func PortsWith(root string, extra []string) ([]Port, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	var out []Port
	seen := map[string]bool{}
	scan := func(dir string, displayRoot string) error {
		return walkpkg.WalkHidden(dir, skipDir, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if d.Name() != gotarget.ManifestFile {
				return nil
			}
			portDir := filepath.Dir(p)
			key, _ := filepath.Abs(portDir)
			if seen[key] {
				return nil
			}
			seen[key] = true
			m, err := gotarget.ReadManifest(portDir)
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(displayRoot, portDir)
			display := filepath.ToSlash(rel)
			if rel == "." || strings.HasPrefix(rel, "..") {
				display = filepath.ToSlash(key)
			}
			cases := 0
			if n, err := gotarget.JSONLineCount(filepath.Join(portDir, "cases.jsonl")); err == nil {
				cases = n
			}
			out = append(out, Port{
				Dir:             display,
				Lang:            m.Lang,
				Unit:            m.Unit,
				Package:         m.Package,
				Functions:       len(m.Functions),
				Cases:           cases,
				ChangedUpstream: gotarget.Stale(portDir, m),
			})
			return nil
		})
	}
	if err := scan(root, root); err != nil {
		return nil, err
	}
	for _, item := range extra {
		dir, err := filepath.Abs(item)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("--crates 需要文件夹：%s", item)
		}
		if err := scan(dir, root); err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out, nil
}

// Detect 根据扩展名判断单元的语言。
func Detect(unit string) (model.Lang, error) {
	if lang, ok := languageOf(unit); ok {
		return lang, nil
	}
	return "", fmt.Errorf("无法判断 %s 的语言；请传 --lang", unit)
}

// languageOf 按扩展名识别语言。Go/C/Kotlin/PHP/PowerShell 只能被识别，
// analyze 目前解析 TS/JS、Python、Java、Ruby、C# 和 Swift。
func languageOf(file string) (model.Lang, bool) {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".py":
		return model.Python, true
	case ".java":
		return model.Java, true
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte", ".astro":
		return model.Ts, true
	case ".c", ".h":
		return model.C, true
	case ".go":
		return model.Go, true
	case ".rb":
		return model.Ruby, true
	case ".kt", ".kts":
		return model.Kotlin, true
	case ".php":
		return model.Php, true
	case ".cs":
		return model.Csharp, true
	case ".swift":
		return model.Swift, true
	case ".ps1", ".psm1", ".psd1":
		return model.Powershell, true
	}
	return "", false
}

// analyzable 是 analyze 真正能解析为单元的语言。
func analyzable(lang model.Lang) bool {
	return lang == model.Ts || lang == model.Python || lang == model.Java || lang == model.Ruby || lang == model.Csharp || lang == model.Swift
}

// extensionsOf 是语言的源文件扩展名（不带点），用于统计 ignore 规则隐藏
// 了多少本应分析的文件。
func extensionsOf(lang model.Lang) []string {
	switch lang {
	case model.Ts:
		return []string{"ts", "mts", "cts", "js", "mjs", "cjs", "tsx", "jsx", "vue", "svelte", "astro"}
	case model.Python:
		return []string{"py"}
	case model.Java:
		return []string{"java"}
	case model.Ruby:
		return []string{"rb"}
	case model.Csharp:
		return []string{"cs"}
	case model.Swift:
		return []string{"swift"}
	case model.C:
		return []string{"c", "h"}
	case model.Go:
		return []string{"go"}
	case model.Kotlin:
		return []string{"kt", "kts"}
	case model.Php:
		return []string{"php"}
	case model.Powershell:
		return []string{"ps1", "psm1", "psd1"}
	}
	return nil
}

var compiledExts = map[string]bool{
	"apk": true, "aab": true, "ipa": true, "xapk": true, "jar": true, "war": true,
	"aar": true, "class": true, "dex": true, "exe": true, "dll": true, "so": true,
	"dylib": true, "wasm": true, "pyc": true, "msi": true, "appimage": true,
}

// compiledFiles 数已编译或打包的文件；这类输入没有可移植的源码。
func compiledFiles(root string) int {
	n := 0
	_ = walkpkg.WalkNoIgnore(root, skipDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		if compiledExts[strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")] {
			n++
		}
		return nil
	})
	return n
}

// detectLanguages 统计仓库里的源文件，并选出与 rust-anything 相同的默认
// 语言：清单优先，否则取数量最多的可分析语言；没有任何可分析语言时保留
// 检测到的其他语言，用来说明计划为什么是空的。mixed-language 警告使用
// 完整计数。
func detectLanguages(root string) (map[model.Lang]int, model.Lang) {
	counts := map[model.Lang]int{}
	_ = walkpkg.Walk(root, skipDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if lang, ok := languageOf(p); ok {
			counts[lang]++
		}
		return nil
	})
	// 清单只看仓库根：rust-anything 的 Lang::detect_optional 也一样。嵌套
	// 清单属于包发现（discoverPackages），不该改变整仓的默认语言。
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(root, name))
		return err == nil
	}
	dotnet := false
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			name := e.Name()
			if strings.HasSuffix(name, ".csproj") || strings.HasSuffix(name, ".sln") ||
				strings.HasSuffix(name, ".slnx") {
				dotnet = true
				break
			}
		}
	}
	manifest := model.Lang("")
	switch {
	case has("go.mod"):
		manifest = model.Go
	case has("pom.xml") || has("build.gradle") || has("build.gradle.kts"):
		manifest = model.Java
		if !has("pom.xml") && counts[model.Kotlin] > 0 && counts[model.Java] == 0 {
			// Gradle Kotlin DSL 模块只有 Kotlin 源码时归 Kotlin；混合模块保持
			// Java，与 rust-anything 的第一阶段规则相同。
			manifest = model.Kotlin
		}
	case dotnet || has("Directory.Build.props"):
		manifest = model.Csharp
	case has("pyproject.toml") || has("setup.py") || has("setup.cfg") ||
		has("environment.yml") || has("environment.yaml"):
		manifest = model.Python
	case has("Gemfile"):
		manifest = model.Ruby
	case has("composer.json"):
		manifest = model.Php
	case has("package.json"):
		manifest = model.Ts
	}
	if manifest != "" {
		return counts, manifest
	}
	if best := mostCommon(counts, analyzable); best != "" {
		return counts, best
	}
	return counts, mostCommon(counts, func(model.Lang) bool { return true })
}

// mostCommon 返回满足 want 的语言里文件最多的一个；并列时按 rust-anything
// 的语言顺序。
func mostCommon(counts map[model.Lang]int, want func(model.Lang) bool) model.Lang {
	best := model.Lang("")
	bestCount := 0
	for _, lang := range languageOrder {
		if !want(lang) || counts[lang] <= bestCount {
			continue
		}
		best, bestCount = lang, counts[lang]
	}
	return best
}

var languageOrder = []model.Lang{model.Ts, model.Python, model.C, model.Go, model.Ruby,
	model.Java, model.Kotlin, model.Php, model.Csharp, model.Swift, model.Powershell}

// otherLanguages 返回未分析语言中存在的每一种及其文件数，按数量降序、
// 语言顺序稳定排序。
func otherLanguages(counts map[model.Lang]int, chosen model.Lang, want func(model.Lang) bool) []langCount {
	var out []langCount
	for _, lang := range languageOrder {
		if lang == chosen || !want(lang) || counts[lang] == 0 {
			continue
		}
		out = append(out, langCount{lang: lang, count: counts[lang]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].count > out[j].count })
	return out
}

type langCount struct {
	lang  model.Lang
	count int
}

// unsupportedLanguageList 让警告说明存在的、analyze 不能解析的每一种语言。
func unsupportedLanguageList(counts map[model.Lang]int, chosen model.Lang) []langCount {
	return otherLanguages(counts, chosen, func(lang model.Lang) bool { return !analyzable(lang) })
}

// owningPackage 选择目录前缀最长、包含该文件的包；根包兜底。
func owningPackage(packages []packageInfo, rel string) int {
	best, bestLen := 0, -1
	for i, p := range packages {
		if p.Dir == "" || rel == p.Dir || strings.HasPrefix(rel, p.Dir+"/") {
			if len(p.Dir) > bestLen {
				best, bestLen = i, len(p.Dir)
			}
		}
	}
	return best
}
