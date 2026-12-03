package gotarget

import "testing"

// --allow-dropped N 的上限可以被环境变量抬高（rust 的 RUST_ANYTHING_ALLOW_DROPPED）；
// Go 用 GOLANG_ANYTHING_ALLOW_DROPPED，并接受 rust 的名字。环境变量只能抬高，不能降低
// 命令行给的数；非法值被忽略，不能悄悄放宽录制。
func TestAllowDropped(t *testing.T) {
	t.Setenv("GOLANG_ANYTHING_ALLOW_DROPPED", "")
	t.Setenv("RUST_ANYTHING_ALLOW_DROPPED", "")
	if got := allowDropped(3); got != 3 {
		t.Fatalf("没有环境变量时 allowDropped(3) = %d", got)
	}
	if got := allowDropped(0); got != 0 {
		t.Fatalf("没有环境变量时 allowDropped(0) = %d", got)
	}

	t.Setenv("GOLANG_ANYTHING_ALLOW_DROPPED", "7")
	if got := allowDropped(3); got != 7 {
		t.Fatalf("GOLANG_ANYTHING_ALLOW_DROPPED=7 时 allowDropped(3) = %d", got)
	}
	if got := allowDropped(9); got != 9 {
		t.Fatalf("环境变量不能降低命令行上限：allowDropped(9) = %d", got)
	}

	t.Setenv("GOLANG_ANYTHING_ALLOW_DROPPED", "")
	t.Setenv("RUST_ANYTHING_ALLOW_DROPPED", " 11 ")
	if got := allowDropped(2); got != 11 {
		t.Fatalf("RUST_ANYTHING_ALLOW_DROPPED=11 时 allowDropped(2) = %d", got)
	}

	for _, bad := range []string{"-4", "many", "3.5"} {
		t.Setenv("GOLANG_ANYTHING_ALLOW_DROPPED", bad)
		t.Setenv("RUST_ANYTHING_ALLOW_DROPPED", "")
		if got := allowDropped(1); got != 1 {
			t.Fatalf("非法值 %q 应被忽略，allowDropped(1) = %d", bad, got)
		}
	}
}
