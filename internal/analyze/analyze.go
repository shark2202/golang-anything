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

	"golang-anything/internal/gotarget"
	"golang-anything/internal/javaparse"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
	"golang-anything/internal/pyparse"
)

// Report 是一个仓库的移植计划。
type Report struct {
	Schema    string       `json:"schema"`
	Root      string       `json:"root"`
	Units     []UnitReport `json:"units"`
	StartHere []string     `json:"startHere"`
}

// UnitReport 是一个源文件的计划。
type UnitReport struct {
	Path      string       `json:"path"`
	Lang      model.Lang   `json:"lang"`
	Module    string       `json:"module,omitempty"`
	Package   string       `json:"package"`
	Lines     int          `json:"lines"`
	Readiness int          `json:"readiness"`
	Priority  int          `json:"priority"`
	Functions []string     `json:"functions"`
	Kept      []model.Kept `json:"kept,omitempty"`
	Risks     []model.Risk `json:"risks,omitempty"`
}

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "target": true, "build": true, "dist": true,
	"out": true, "coverage": true, ".gradle": true, "vendor": true, ".venv": true,
	"venv": true, "__pycache__": true, gotarget.WorkDir: true, "testdata": true,
	"fixtures": true, "__fixtures__": true, "playground": true,
}

// Analyze 遍历 root，报告每个 Python 和 Java 单元。
func Analyze(root string, lang model.Lang) (Report, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return Report{}, err
	}
	report := Report{Schema: "golang-anything/analyze@1", Root: root}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		var unitLang model.Lang
		switch ext {
		case ".py":
			unitLang = model.Python
		case ".java":
			unitLang = model.Java
		default:
			if l, ok := langpkg.Detect(path); ok {
				unitLang = l
			} else {
				return nil
			}
		}
		if lang != "" && lang != unitLang {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var unit model.Unit
		switch unitLang {
		case model.Python:
			unit = pyparse.Parse(rel, src)
		case model.Java:
			unit = javaparse.Parse(rel, src)
			if unit.Module == "" {
				return nil
			}
		default:
			u, err := langpkg.Parse(unitLang, rel, src)
			if err != nil {
				return nil
			}
			unit = u
		}
		if len(unit.Funcs) == 0 {
			return nil
		}
		report.Units = append(report.Units, summarize(unit))
		return nil
	})
	if err != nil {
		return Report{}, err
	}
	sort.Slice(report.Units, func(i, j int) bool {
		a, b := report.Units[i], report.Units[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if a.Readiness != b.Readiness {
			return a.Readiness > b.Readiness
		}
		return a.Path < b.Path
	})
	for _, u := range report.Units {
		if u.Lines >= 10 && len(u.Functions) > 0 {
			report.StartHere = append(report.StartHere, u.Path)
		}
		if len(report.StartHere) == 10 {
			break
		}
	}
	return report, nil
}

var (
	loopRe   = regexp.MustCompile(`\b(for|while)\b`)
	stringRe = regexp.MustCompile(`\.(split|replace|find|index|substring|substr|slice|charAt|indexOf)\s*\(`)
)

func summarize(unit model.Unit) UnitReport {
	score := 100.0
	for _, r := range unit.Risks {
		weight := map[string]float64{"high": 6, "medium": 3, "low": 1}[r.Severity]
		if weight == 0 {
			weight = 1
		}
		score -= weight * math.Log1p(float64(r.Count))
	}
	score -= float64(unit.Lines) / 40
	score = math.Max(0, math.Min(100, score))

	density := 0.0
	if unit.Lines > 0 {
		n := 0
		for _, line := range strings.Split(unit.Text, "\n") {
			if loopRe.MatchString(line) || stringRe.MatchString(line) {
				n++
			}
		}
		density = float64(n) * 100 / float64(unit.Lines)
	}
	value := math.Min(density*4, 50)
	switch {
	case unit.Lines < 80:
		value += float64(unit.Lines) / 4
	case unit.Lines < 600:
		value += 20
	default:
		value += 10
	}
	priority := 0.5*score + 0.5*value

	var funcs []string
	var kept []model.Kept
	keptSeen := map[string]bool{}
	for _, fn := range unit.Funcs {
		reason := fn.Kept
		if reason == "" {
			if ok, why := fn.Bridgeable(); !ok {
				reason = why
			}
		}
		if reason != "" {
			key := fn.Name + "\x00" + reason
			if !keptSeen[key] {
				keptSeen[key] = true
				kept = append(kept, model.Kept{Name: fn.Name, Reason: reason, Line: fn.Line})
			}
			continue
		}
		funcs = append(funcs, fn.Name)
	}
	return UnitReport{
		Path:      unit.Path,
		Lang:      unit.Lang,
		Module:    unit.Module,
		Package:   unit.Package,
		Lines:     unit.Lines,
		Readiness: int(math.Round(score)),
		Priority:  int(math.Round(priority)),
		Functions: funcs,
		Kept:      kept,
		Risks:     unit.Risks,
	}
}

// Port 是仓库下发现的一个已有端口。
type Port struct {
	Dir       string     `json:"dir"`
	Lang      model.Lang `json:"lang"`
	Unit      string     `json:"unit"`
	Package   string     `json:"package"`
	Functions int        `json:"functions"`
	Cases     int        `json:"cases"`
}

// Ports 查找 root 下所有 golang-anything.json。
func Ports(root string) ([]Port, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	var out []Port
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != gotarget.ManifestFile {
			return nil
		}
		m, err := gotarget.ReadManifest(filepath.Dir(path))
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		cases := 0
		if n, err := gotarget.JSONLineCount(filepath.Join(filepath.Dir(path), "cases.jsonl")); err == nil {
			cases = n
		}
		out = append(out, Port{
			Dir:       filepath.ToSlash(rel),
			Lang:      m.Lang,
			Unit:      m.Unit,
			Package:   m.Package,
			Functions: len(m.Functions),
			Cases:     cases,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out, nil
}

// Detect 根据扩展名判断单元的语言。
func Detect(unit string) (model.Lang, error) {
	switch strings.ToLower(filepath.Ext(unit)) {
	case ".py":
		return model.Python, nil
	case ".java":
		return model.Java, nil
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return model.Ts, nil
	case ".c", ".h":
		return model.C, nil
	case ".rb":
		return model.Ruby, nil
	case ".kt", ".kts":
		return model.Kotlin, nil
	case ".php":
		return model.Php, nil
	case ".cs":
		return model.Csharp, nil
	case ".ps1", ".psm1", ".psd1":
		return model.Powershell, nil
	}
	return "", fmt.Errorf("无法判断 %s 的语言；请传 --lang", unit)
}
