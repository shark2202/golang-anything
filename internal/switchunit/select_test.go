package switchunit

import (
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

// EnableWith 在读取端口前就拒绝与 clap 冲突的参数组合。
func TestEnableOptionsConflict(t *testing.T) {
	// --partial 与 --only/--force 冲突，和 clap 的 conflicts_with 一致，且在读取端口之前就拒绝。
	if _, err := EnableWith("does-not-exist", EnableOptions{Partial: true, Only: []string{"a"}}); err == nil ||
		!strings.Contains(err.Error(), "不能与") {
		t.Fatalf("--partial --only 应报冲突：%v", err)
	}
	if _, err := EnableWith("does-not-exist", EnableOptions{Partial: true, Force: true}); err == nil ||
		!strings.Contains(err.Error(), "不能与") {
		t.Fatalf("--partial --force 应报冲突：%v", err)
	}
}

// selectMatching 与 rust-anything 的 select_matching 同义，这里锁定
// --only / --partial 的选择与错误文本。
func TestSelectMatching(t *testing.T) {
	m := model.Manifest{Unit: "pkg/util.py", Module: "pkg.util"}
	all := []string{"a", "b", "c"}
	counts := map[string][2]int{
		"a": {0, 3}, // 3/3
		"b": {1, 3}, // 2/3
		"c": {0, 2}, // 2/2
	}

	// --partial：只选全部匹配的函数，其余给出原因。
	selected, skipped, err := selectMatching(m, all, gotarget.DiffResult{}, counts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(selected, ",") != "a,c" {
		t.Fatalf("selected = %v", selected)
	}
	if len(skipped) != 1 || !strings.Contains(skipped[0], "b: 2/3 match") {
		t.Fatalf("skipped = %v", skipped)
	}

	// --only 命中：只选请求的函数，其余标记为未选中。
	selected, skipped, err = selectMatching(m, all, gotarget.DiffResult{}, counts, []string{"b"})
	if err == nil {
		t.Fatalf("--only b 应当失败，selected=%v skipped=%v", selected, skipped)
	}
	if !strings.Contains(err.Error(), "pass --force") {
		t.Fatalf("错误应提示 --force：%v", err)
	}

	selected, skipped, err = selectMatching(m, all, gotarget.DiffResult{}, counts, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(selected, ",") != "a" {
		t.Fatalf("selected = %v", selected)
	}
	if len(skipped) != 2 {
		t.Fatalf("skipped = %v", skipped)
	}

	// 未知名字：错误里列出可用导出。
	if _, _, err := selectMatching(m, all, gotarget.DiffResult{}, counts, []string{"zzz"}); err == nil ||
		!strings.Contains(err.Error(), "unknown export") || !strings.Contains(err.Error(), "a, b, c") {
		t.Fatalf("未知名字错误不对：%v", err)
	}

	// 没有可选用例：错误里说明原因。
	empty := map[string][2]int{"a": {0, 0}, "b": {0, 0}, "c": {0, 0}}
	if _, _, err := selectMatching(m, all, gotarget.DiffResult{}, empty, nil); err == nil ||
		!strings.Contains(err.Error(), "no functions") {
		t.Fatalf("无用例错误不对：%v", err)
	}

	// missing：Go 端口缺函数。
	if _, _, err := selectMatching(m, all, gotarget.DiffResult{Missing: []string{"a"}}, counts, []string{"a"}); err == nil ||
		!strings.Contains(err.Error(), "missing from the Go module") {
		t.Fatalf("missing 错误不对：%v", err)
	}
}
