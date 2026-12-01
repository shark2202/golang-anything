package risks

import (
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func TestGuidance(t *testing.T) {
	cases := []struct {
		risk model.Risk
		want string
	}{
		{model.Risk{Title: "动态代码（eval、new Function）", Severity: "high"}, "eval"},
		{model.Risk{Title: "字符串偏移与切片", Severity: "high"}, "字节偏移"},
		{model.Risk{Title: "类继承", Severity: "medium"}, "组合"},
		{model.Risk{Title: "已编译（numba、Cython、JAX）", Severity: "high"}, "numba"},
		{model.Risk{Title: "something else", Severity: "high"}, "高风险"},
		{model.Risk{Title: "something else", Severity: "low"}, "低风险"},
	}
	for _, c := range cases {
		got := Guidance(c.risk)
		if !strings.Contains(got, c.want) {
			t.Errorf("Guidance(%q, %s) = %q, want %q", c.risk.Title, c.risk.Severity, got, c.want)
		}
	}
}
