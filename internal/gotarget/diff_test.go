package gotarget

import "testing"

func TestParseSummary(t *testing.T) {
	res := DiffResult{Output: "golang-anything diff：3/5 条用例匹配，2 条不同，跳过 1 条（opaque）\n"}
	parseSummary(&res)
	if res.Passed != 3 || res.Cases != 5 || res.Failed != 2 || res.Skipped != 1 {
		t.Fatalf("summary = %+v", res)
	}
}
