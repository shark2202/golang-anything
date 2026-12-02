package selftest

import (
	"errors"
	"testing"

	"golang-anything/internal/gotarget"
)

// caught 只在真的看到差异，或该 bug 本来就期望端口崩溃时成立；编译/解释器错误
// 是 harness 坏了，不算抓住。
func TestClassifyDiff(t *testing.T) {
	status, by, _ := classifyDiff(nil, gotarget.DiffResult{Failed: 3}, false)
	if status != Caught || by != "diff" {
		t.Fatalf("mismatch = %v %v", status, by)
	}
	status, by, _ = classifyDiff(errors.New("exit status 2"), gotarget.DiffResult{}, true)
	if status != Caught || by != "diff-error" {
		t.Fatalf("crash = %v %v", status, by)
	}
	status, by, detail := classifyDiff(errors.New("compile error"), gotarget.DiffResult{Output: "cannot compile"}, false)
	if status != Unexpected || by != "diff-error" || detail == "" {
		t.Fatalf("harness error = %v %v %q", status, by, detail)
	}
	status, _, _ = classifyDiff(nil, gotarget.DiffResult{}, false)
	if status != NotCaught {
		t.Fatalf("accepted = %v", status)
	}
}
