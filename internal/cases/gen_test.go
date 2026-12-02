package cases

import (
	"testing"

	"golang-anything/internal/model"
)

func TestStringCorpusIncludesNumericAndDateShapes(t *testing.T) {
	seen := map[string]bool{}
	for _, value := range values(model.Type{Kind: model.String}) {
		if s, ok := value.(string); ok {
			seen[s] = true
		}
	}
	for _, want := range []string{"0", "-1", "42", "3.14", "00123", "2024-01-01"} {
		if !seen[want] {
			t.Fatalf("字符串语料缺少 %q", want)
		}
	}
}

// --count 是每个函数的用例数。按全局总数截断时，参数多的第一个函数会吃掉
// 全部预算，后面的函数一条也录不到（selftest 的三函数 fixture 暴露过）。
func TestGenerateCountIsPerFunction(t *testing.T) {
	funcs := []model.Func{
		{Name: "two_ints", GoName: "TwoInts", Params: []model.Param{{Name: "a", Type: model.Type{Kind: model.Int}}, {Name: "b", Type: model.Type{Kind: model.Int}}}},
		{Name: "one_string", GoName: "OneString", Params: []model.Param{{Name: "s", Type: model.Type{Kind: model.String}}}},
		{Name: "one_float", GoName: "OneFloat", Params: []model.Param{{Name: "x", Type: model.Type{Kind: model.Float64}}}},
	}
	calls := Generate(funcs, 3)
	counts := map[string]int{}
	for _, c := range calls {
		counts[c.Fn]++
	}
	for _, fn := range funcs {
		if counts[fn.Name] == 0 {
			t.Fatalf("%s 没有用例：%v", fn.Name, counts)
		}
		if counts[fn.Name] > 3 {
			t.Fatalf("%s 有 %d 条用例，超过 --count 3：%v", fn.Name, counts[fn.Name], counts)
		}
	}
}
