package cli

import "testing"

// --float-tolerance 高于 1e-6 会放过不是舍入的差异，必须点名 --allow-large-tolerance；
// 两者都作用于 diff 与 record（rust-anything 的 tolerance::check_bounded）。
func TestToleranceBound(t *testing.T) {
	_, port := setupPython(t)
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "diff", port, "--float-tolerance", "1e-6"); code != 0 {
		t.Fatalf("diff --float-tolerance 1e-6 退出码 = %d，期望 0", code)
	}
	if code := run(t, "diff", port, "--float-tolerance", "0.5"); code != 2 {
		t.Fatalf("diff --float-tolerance 0.5 退出码 = %d，期望 2", code)
	}
	if code := run(t, "diff", port, "--float-tolerance", "0.5", "--allow-large-tolerance"); code != 0 {
		t.Fatalf("diff --float-tolerance 0.5 --allow-large-tolerance 退出码 = %d，期望 0", code)
	}
	if code := run(t, "record", port, "--float-tolerance", "1.5", "--count", "1"); code != 2 {
		t.Fatalf("record --float-tolerance 1.5 退出码 = %d，期望 2", code)
	}
}
