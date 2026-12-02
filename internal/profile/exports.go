package profile

import (
	"golang-anything/internal/gotarget"
	"golang-anything/internal/javaparse"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
	"golang-anything/internal/pyparse"
)

// JudgedExport 是一个导出函数以及它必须留在源语言的原因（若有）。
type JudgedExport struct {
	Func    model.Func
	Blocker string
}

// ExportsJudged 按 bridge 的规则读取 file 的导出函数。TS/JS 会先用兄弟
// .d.ts 声明、再用 JSDoc 补全类型（与 bridge/analyze 同一路径）；Blocker
// 非空表示 bridge 会把它留在源语言。
func ExportsJudged(root string, lang model.Lang, file, text string) []JudgedExport {
	var unit model.Unit
	switch lang {
	case model.Python:
		unit = pyparse.Parse(file, []byte(text))
	case model.Java:
		unit = javaparse.Parse(file, []byte(text))
	default:
		u, err := langpkg.Parse(lang, file, []byte(text))
		if err != nil {
			return nil
		}
		unit = u
	}
	fns := unit.Funcs
	if lang == model.Ts {
		langpkg.ApplyAnnotations(root, file, []byte(text), fns)
	}
	if lang == model.Java {
		var index []model.Func
		outside := gotarget.OutsideStateCalls(model.Java, root, &index, fns)
		reasons := gotarget.StateThroughCallsWith(fns, outside)
		for i := range fns {
			if reasons[i] != "" && fns[i].Kept == "" {
				fns[i].Kept = reasons[i]
			}
		}
	}
	out := make([]JudgedExport, 0, len(fns))
	for _, f := range fns {
		blocker := f.Kept
		if blocker == "" {
			if ok, why := f.Bridgeable(); !ok {
				blocker = why
			}
		}
		out = append(out, JudgedExport{Func: f, Blocker: blocker})
	}
	return out
}
