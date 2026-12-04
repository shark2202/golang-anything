// Package obligations 建立 Go 目标的“义务账本”：原程序提供什么（导出、命令、
// flag、路由、环境变量、错误路径），哪些被录制用例证明，哪些需要人放弃或背书。
//
// 账本从源码和整应用录制读取，不从端口推断。和 rust-anything 一样，只有 export
// 家族可以 complete；命令/flag/路由/环境变量最多 enumerated 或 none-found，
// 需要一个人 attest。Go 目标目前没有源码级 surface 检测器，所以这些家族从整应用
// 录制枚举，并在 reason 里写清楚来源。
package obligations

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang-anything/internal/analyze"
	apppkg "golang-anything/internal/app"
	"golang-anything/internal/csparse"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/javaparse"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
	"golang-anything/internal/pyparse"
)

// Schema 是账本格式。
const Schema = "golang-anything/obligations@1"

const (
	LedgerFile    = "go/OBLIGATIONS.json"
	EvidenceFile  = "go/OBLIGATIONS.evidence.json"
	DecisionsFile = "go/obligations-decisions.toml"
	BindingsFile  = "go/obligations-bindings.toml"
	DecisionsDoc  = "go/DECISIONS.md"
	FallbacksFile = "go/obligations-fallbacks.jsonl"
)

// Family 是义务的种类。
type Family string

const (
	FamilyExport    Family = "export"
	FamilyCommand   Family = "command"
	FamilyFlag      Family = "flag"
	FamilyRoute     Family = "route"
	FamilyEnv       Family = "env"
	FamilyErrorPath Family = "error-path"
)

// AllFamilies 是账本顺序。
var AllFamilies = []Family{FamilyExport, FamilyCommand, FamilyFlag, FamilyRoute, FamilyEnv, FamilyErrorPath}

// Completeness 是一个家族被读到了什么程度。
type Completeness string

const (
	Complete   Completeness = "complete"
	Enumerated Completeness = "enumerated"
	Partial    Completeness = "partial"
	Unknown    Completeness = "unknown"
	NoneFound  Completeness = "none-found"
)

// IsOpen 表示家族里还有已知未列出的东西。
func (c Completeness) IsOpen() bool { return c == Partial || c == Unknown }

// NeedsAttestation 表示没有证明，但也没看到未知形式：需要人背书。
func (c Completeness) NeedsAttestation() bool { return c == Enumerated || c == NoneFound }

// Obligation 是原程序提供的一项能力。
type Obligation struct {
	ID     string `json:"id"`
	Family Family `json:"family"`
	Name   string `json:"name"`
	Site   string `json:"site"`
	Unit   string `json:"unit,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Unresolved 是看到了 surface 却无法命名的位置。
type Unresolved struct {
	Family Family `json:"family"`
	Site   string `json:"site"`
	Reason string `json:"reason"`
}

// FamilyReport 汇总一个家族。
type FamilyReport struct {
	Family       Family       `json:"family"`
	Completeness Completeness `json:"completeness"`
	Count        int          `json:"count"`
	Reason       string       `json:"reason,omitempty"`
	Detectors    []string     `json:"detectors,omitempty"`
}

// Ledger 是账本。
type Ledger struct {
	Schema      string         `json:"schema"`
	Language    model.Lang     `json:"language"`
	Shape       string         `json:"shape"`
	Families    []FamilyReport `json:"families"`
	Obligations []Obligation   `json:"obligations"`
	Unresolved  []Unresolved   `json:"unresolved"`
}

// Build 读取仓库的源码与整应用录制，生成账本。lang 为空时由 analyze 检测。
func Build(root string, lang model.Lang) (Ledger, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return Ledger{}, err
	}
	report, err := analyze.Analyze(abs, lang)
	if err != nil {
		return Ledger{}, err
	}
	ledger := Ledger{
		Schema: Schema, Language: model.Lang(report.Language), Shape: "library",
		Families: []FamilyReport{}, Obligations: []Obligation{}, Unresolved: []Unresolved{},
	}
	config, err := apppkg.LoadConfig(abs)
	if err != nil {
		return Ledger{}, err
	}
	switch {
	case config != nil && config.HTTP != nil:
		ledger.Shape = "server"
	case config != nil && len(config.Run) > 0:
		ledger.Shape = "cli"
	}
	seen := map[string]bool{}
	add := func(o Obligation) {
		if o.ID == "" || seen[o.ID] {
			return
		}
		seen[o.ID] = true
		ledger.Obligations = append(ledger.Obligations, o)
	}
	for _, unit := range report.FileUnits {
		for _, name := range unit.Functions {
			add(Obligation{
				ID: "export:" + unit.Path + "#" + name, Family: FamilyExport,
				Name: name, Site: unit.Path, Unit: unit.Path,
			})
		}
	}
	errorCount, errorSites := addErrorPaths(abs, ledger.Language, report.FileUnits, add)
	scanLang := lang
	if scanLang == "" && len(report.FileUnits) > 0 {
		scanLang = report.FileUnits[0].Lang
	}
	scan, err := scanSurface(abs, scanLang)
	if err != nil {
		return Ledger{}, err
	}
	for _, o := range scan.items {
		add(o)
	}
	ledger.Unresolved = append(ledger.Unresolved, scan.sites...)
	sourceCounts := map[Family]int{}
	sourceSites := map[Family]int{}
	for _, o := range scan.items {
		sourceCounts[o.Family]++
	}
	for _, u := range scan.sites {
		sourceSites[u.Family]++
	}
	counts := map[Family]int{}
	for _, o := range ledger.Obligations {
		counts[o.Family]++
	}
	surface := map[Family]Completeness{}
	reasons := map[Family]string{}
	detectors := map[Family][]string{}
	if config != nil && len(config.Run) > 0 {
		if surface[FamilyCommand], surface[FamilyFlag], err = addCLISurface(abs, add, counts); err != nil {
			return Ledger{}, err
		}
		reasons[FamilyCommand] = "从整应用 CLI 录制枚举；Go 目标还没有源码级命令/flag 检测器"
		reasons[FamilyFlag] = reasons[FamilyCommand]
		detectors[FamilyCommand] = []string{"app record (cases)"}
		detectors[FamilyFlag] = detectors[FamilyCommand]
	}
	if config != nil && config.HTTP != nil {
		if surface[FamilyRoute], err = addRouteSurface(abs, add, counts); err != nil {
			return Ledger{}, err
		}
		reasons[FamilyRoute] = "从整应用 HTTP 录制枚举；Go 目标还没有源码级路由检测器"
		detectors[FamilyRoute] = []string{"app record --http (cases)"}
	}
	for _, family := range AllFamilies {
		report := FamilyReport{Family: family, Count: counts[family], Completeness: Complete, Detectors: detectors[family]}
		switch family {
		case FamilyExport:
			if report.Count == 0 {
				report.Completeness = NoneFound
				report.Reason = "源码里没有可命名的导出"
			} else {
				report.Reason = "导出从源码完整读取"
			}
		case FamilyErrorPath:
			if errorSites > 0 {
				report.Completeness = Unknown
				report.Reason = "源码里还有无法命名的失败位置（例如动态 raise）"
			} else if errorCount > 0 {
				report.Completeness = Enumerated
				report.Reason = "从源码扫描 raise/throw 位置；录制里的失败用例是证据"
				report.Detectors = append(report.Detectors, "source scan (raise/throw)")
			} else {
				report.Completeness = NoneFound
				report.Reason = "源码扫描没有找到 raise/throw；一个人需要 attest"
			}
		case FamilyEnv:
			report.Completeness = NoneFound
			report.Reason = "Go 目标还没有环境变量检测器；一个人需要 attest 这个家族为空"
		default:
			switch {
			case sourceSites[family] > 0:
				report.Completeness = Partial
				report.Reason = "源码扫描发现了无法命名的 site；先看 unresolved，不能用 attest 关掉"
				report.Detectors = append(report.Detectors, "source scan (ts/python)")
			case sourceCounts[family] > 0:
				report.Completeness = Enumerated
				report.Reason = "源码扫描和整应用录制枚举；源码里还有扫描器不认识的形式时会是 partial"
				report.Detectors = append(report.Detectors, "source scan (ts/python)")
			default:
				if c, ok := surface[family]; ok {
					report.Completeness = c
				} else {
					report.Completeness = NoneFound
					report.Reason = "录制和源码里都没有发现这种 surface；一个人需要 attest"
				}
				if r := reasons[family]; r != "" {
					report.Reason = r
				}
			}
		}
		ledger.Families = append(ledger.Families, report)
	}
	dedupeSourceRoutes(&ledger)
	sort.Slice(ledger.Obligations, func(i, j int) bool { return ledger.Obligations[i].ID < ledger.Obligations[j].ID })
	return ledger, nil
}

// dedupeSourceRoutes drops concrete recorded routes that a source template
// already serves, so the ledger names the template and the recording is its
// evidence.
func dedupeSourceRoutes(ledger *Ledger) {
	var templates []Obligation
	for _, o := range ledger.Obligations {
		if o.Family == FamilyRoute && o.Detail == "source" {
			templates = append(templates, o)
		}
	}
	if len(templates) == 0 {
		return
	}
	kept := ledger.Obligations[:0]
	for _, o := range ledger.Obligations {
		if o.Family == FamilyRoute && o.Detail != "source" {
			method, path := splitRoute(o.Name)
			matched := false
			for _, t := range templates {
				tm, tp := splitRoute(t.Name)
				if (tm == method || tm == "ANY" || tm == "ALL") && routeMatches(tp, path) {
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		kept = append(kept, o)
	}
	ledger.Obligations = kept
}

func splitRoute(name string) (string, string) {
	method, path, ok := strings.Cut(name, " ")
	if !ok {
		return "", name
	}
	return method, path
}

// addErrorPaths reads each unit's functions and records where the original
// fails on purpose. It is the same line scanner gate uses, so the ledger and
// the gate agree on what an error path is.
func addErrorPaths(root string, lang model.Lang, units []analyze.UnitReport, add func(Obligation)) (int, int) {
	count, sites := 0, 0
	for _, unit := range units {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(unit.Path)))
		if err != nil {
			continue
		}
		var funcs []model.Func
		switch lang {
		case model.Python:
			funcs = pyparse.Parse(unit.Path, src).Funcs
		case model.Java:
			funcs = javaparse.Parse(unit.Path, src).Funcs
		case model.Csharp:
			funcs = csparse.Parse(unit.Path, src).Funcs
		default:
			if u, err := langpkg.Parse(lang, unit.Path, src); err == nil {
				funcs = u.Funcs
			}
		}
		for _, raise := range gotarget.Raises(lang, root, unit.Path, funcs) {
			add(Obligation{
				ID:     "error-path:" + unit.Path + "#" + raise.Export + "@" + raise.Site,
				Family: FamilyErrorPath, Name: raise.Export, Site: raise.Site, Unit: unit.Path,
				Detail: "raise",
			})
			count++
		}
	}
	return count, sites
}

func addCLISurface(root string, add func(Obligation), counts map[Family]int) (Completeness, Completeness, error) {
	cases, err := apppkg.ReadCases(root)
	if err != nil {
		if os.IsNotExist(err) {
			return NoneFound, NoneFound, nil
		}
		return "", "", err
	}
	commands, flags := map[string]string{}, map[string]string{}
	for _, c := range cases {
		if c.Expect.Exit != 0 {
			continue
		}
		if len(c.Args) > 0 && isCLIWord(c.Args[0]) {
			if _, ok := commands[c.Args[0]]; !ok {
				commands[c.Args[0]] = c.Name
			}
		}
		for _, arg := range c.Args {
			if arg == "--" {
				break
			}
			if strings.HasPrefix(arg, "--") {
				name, _, _ := strings.Cut(arg[2:], "=")
				if validCLIName(name) {
					if _, ok := flags[name]; !ok {
						flags[name] = c.Name
					}
				}
			} else if strings.HasPrefix(arg, "-") && len(arg) == 2 && isLetter(rune(arg[1])) {
				name := string(arg[1])
				if _, ok := flags[name]; !ok {
					flags[name] = c.Name
				}
			}
		}
	}
	for name, c := range commands {
		add(Obligation{ID: "command:" + name, Family: FamilyCommand, Name: name, Site: "record:" + c, Detail: "command"})
		counts[FamilyCommand]++
	}
	for name, c := range flags {
		add(Obligation{ID: "flag:" + name, Family: FamilyFlag, Name: name, Site: "record:" + c, Detail: "flag"})
		counts[FamilyFlag]++
	}
	cm, fm := Completeness(NoneFound), Completeness(NoneFound)
	if len(commands) > 0 {
		cm = Enumerated
	}
	if len(flags) > 0 {
		fm = Enumerated
	}
	return cm, fm, nil
}

type httpCase struct {
	Name    string `json:"name"`
	Request struct {
		Method string `json:"method"`
		Path   string `json:"path"`
	} `json:"request"`
	Expect struct {
		Status int `json:"status"`
	} `json:"expect"`
}

func addRouteSurface(root string, add func(Obligation), counts map[Family]int) (Completeness, error) {
	b, err := os.ReadFile(filepath.Join(apppkg.CasesPath(root), "http", "cases.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return NoneFound, nil
		}
		return "", err
	}
	seen := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var c httpCase
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return "", fmt.Errorf("http/cases.jsonl：%w", err)
		}
		method := c.Request.Method
		if method == "" {
			method = "GET"
		}
		id := method + " " + c.Request.Path
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = c.Name
		add(Obligation{ID: "route:" + id, Family: FamilyRoute, Name: id, Site: "record:" + c.Name, Detail: "route"})
		counts[FamilyRoute]++
	}
	if len(seen) == 0 {
		return NoneFound, nil
	}
	return Enumerated, nil
}

func isCLIWord(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isLetter(r) && !(r >= '0' && r <= '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func validCLIName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isLetter(r) && !(r >= '0' && r <= '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func isLetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

// Fingerprint 是家族当前内容的指纹；attestation 只在指纹一致时成立。
func Fingerprint(ledger Ledger, family Family) string {
	var parts []string
	for _, o := range ledger.Obligations {
		if o.Family == family {
			parts = append(parts, o.ID)
		}
	}
	sort.Strings(parts)
	for _, f := range ledger.Families {
		if f.Family == family {
			parts = append(parts, string(f.Completeness))
		}
	}
	h := sha1.New()
	h.Write([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(h.Sum(nil))
}

// ParseFamily 读取家族名；错误列出有效值。
func ParseFamily(s string) (Family, error) {
	for _, f := range AllFamilies {
		if string(f) == s {
			return f, nil
		}
	}
	names := make([]string, len(AllFamilies))
	for i, f := range AllFamilies {
		names[i] = string(f)
	}
	return "", fmt.Errorf("未知家族 %q（可选 %s）", s, strings.Join(names, ", "))
}
