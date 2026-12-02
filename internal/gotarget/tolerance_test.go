package gotarget

import (
	"strings"
	"testing"
)

// rust-anything 的容差策略：必须在 [0, 1) 内，高于 1e-6 需要显式许可。
func TestCheckBoundedTolerance(t *testing.T) {
	ok := []struct {
		tolerance  float64
		allowLarge bool
	}{
		{0, false},
		{1e-9, false},
		{1e-6, false}, // 正好等于 LargeTolerance，不需要许可
		{1e-5, true},  // 高于它，但点名接受了
		{0.999, true}, // 仍然必须小于 1
	}
	for _, c := range ok {
		if err := CheckBoundedTolerance(c.tolerance, c.allowLarge); err != nil {
			t.Fatalf("CheckBoundedTolerance(%v, %v) = %v，期望接受", c.tolerance, c.allowLarge, err)
		}
	}
	bad := []struct {
		tolerance  float64
		allowLarge bool
		want       string
	}{
		{1e-5, false, "--allow-large-tolerance"},
		{0.5, false, "--allow-large-tolerance"},
		{1, false, "小于 1"},
		{1, true, "小于 1"},
		{-1e-9, false, "至少为 0"},
		{-1e-9, true, "至少为 0"},
	}
	for _, c := range bad {
		err := CheckBoundedTolerance(c.tolerance, c.allowLarge)
		if err == nil {
			t.Fatalf("CheckBoundedTolerance(%v, %v) 期望报错", c.tolerance, c.allowLarge)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("CheckBoundedTolerance(%v, %v) = %q，期望包含 %q", c.tolerance, c.allowLarge, err, c.want)
		}
	}
}
