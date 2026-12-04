// Package swiftparse 无需编译即可读取 Swift 文件的顶层函数。
package swiftparse

import (
	"path/filepath"
	"regexp"
	"strings"

	"golang-anything/internal/model"
	"golang-anything/internal/tsparse"
)

// Parse 读取一个 Swift 源文件。relPath 相对仓库根目录。
func Parse(relPath string, src []byte) model.Unit {
	unit := model.Unit{
		Lang: model.Swift, Path: relPath, Module: swiftModule(relPath),
		Package: model.PackageName(relPath), Lines: strings.Count(string(src), "\n") + 1,
		Text: string(src),
	}
	file, err := tsparse.Parse(tsparse.Swift, src)
	if err != nil {
		return unit
	}
	defer file.Close()
	parsed := file.Swift()
	for _, fn := range parsed.Funcs {
		f := model.Func{
			Name: fn.Name, GoName: model.GoName(fn.Name), Fallible: true,
			Static: true, Line: fn.Line, Calls: fn.Calls,
		}
		switch {
		case fn.Async:
			f.Kept = "async 函数"
		case fn.Generic:
			f.Kept = "泛型函数"
		case fn.HasDefaults:
			f.Kept = "默认参数"
		}
		for _, p := range fn.Params {
			if p.Variadic && f.Kept == "" {
				f.Kept = "可变参数"
			}
			label := p.External
			if label == "" {
				label = p.Name
			} else if label == "_" {
				label = ""
			}
			f.Params = append(f.Params, model.Param{
				Name: p.Name, Type: model.ParseSwiftType(p.Type), Native: p.Type, Label: label,
			})
		}
		if f.Kept == "" && fn.Return != "" && !strings.HasPrefix(fn.Return, "Void") {
			r := model.ParseSwiftType(fn.Return)
			if r.Kind != model.Void {
				f.Results = append(f.Results, r)
				f.NativeResults = append(f.NativeResults, fn.Return)
			}
		}
		unit.Funcs = append(unit.Funcs, f)
	}
	unit.Risks = risks(string(src))
	return unit
}

// SourceRoot 是 Swift 源码根；编译时按单元目录取源文件。
func SourceRoot(root, _ string) string { return root }

func swiftModule(relPath string) string {
	rel := filepath.ToSlash(relPath)
	if i := strings.Index(rel, "Sources/"); i >= 0 {
		rest := rel[i+len("Sources/"):]
		if j := strings.IndexByte(rest, '/'); j > 0 {
			return rest[:j]
		}
	}
	base := filepath.Base(rel)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

var (
	throwRe = regexp.MustCompile(`\b(throw|try)\b`)
	clockRe = regexp.MustCompile(`\b(Date\(\)|UUID\(\)|Date\.now|random\()`)
	regexRe = regexp.MustCompile(`\b(NSRegularExpression|Regex)\b`)
	asyncRe = regexp.MustCompile(`\b(async|await|Task\.|DispatchQueue)\b`)
)

func risks(src string) []model.Risk {
	lines := strings.Split(src, "\n")
	byTitle := map[string]*model.Risk{}
	var order []string
	add := func(title, severity string, line, count int) {
		if count <= 0 {
			return
		}
		if r, ok := byTitle[title]; ok {
			r.Count += count
			r.Lines = append(r.Lines, line)
			return
		}
		r := &model.Risk{Title: title, Severity: severity, Line: line, Count: count, Lines: []int{line}}
		byTitle[title] = r
		order = append(order, title)
	}
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		if throwRe.MatchString(line) {
			add("异常", "low", i+1, 1)
		}
		if clockRe.MatchString(line) {
			add("时钟与随机数", "low", i+1, 1)
		}
		if regexRe.MatchString(line) {
			add("正则特性", "high", i+1, 1)
		}
		if asyncRe.MatchString(line) {
			add("并发", "medium", i+1, 1)
		}
	}
	out := make([]model.Risk, 0, len(order))
	for _, title := range order {
		out = append(out, *byTitle[title])
	}
	return out
}
