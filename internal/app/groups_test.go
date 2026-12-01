package app

import "testing"

func TestReplayGroupsCountsReasons(t *testing.T) {
	rows := []ReplayRow{
		{Name: "a", Passed: false, Reason: "stdout 不同"},
		{Name: "b", Passed: false, Reason: "stdout 不同"},
		{Name: "c", Passed: true},
		{Name: "d", Passed: false, Reason: "退出码：期望 0，实际 1"},
	}
	groups := ReplayGroups(rows)
	if len(groups) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	if groups[0].Cases != 2 || groups[0].Channel != "stdout 不同" {
		t.Fatalf("first group = %+v", groups[0])
	}
	if groups[0].Example.Expected != "a" {
		t.Fatalf("example = %+v", groups[0].Example)
	}
}
