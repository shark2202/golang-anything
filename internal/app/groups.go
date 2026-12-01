package app

import "golang-anything/internal/gotarget"

// ReplayGroups 把失败的回放用例按原因聚类，最常见的原因在前。一个原因
// 可能来自不同用例，所以示例里保留第一个用例名。
func ReplayGroups(rows []ReplayRow) []gotarget.Group {
	var mismatches []gotarget.Mismatch
	for _, row := range rows {
		if row.Passed {
			continue
		}
		reason := row.Reason
		if reason == "" {
			reason = "输出不同"
		}
		mismatches = append(mismatches, gotarget.Mismatch{
			Expected: row.Name,
			Actual:   reason,
			At:       &gotarget.At{Channel: reason, Kind: "value"},
		})
	}
	return gotarget.GroupMismatches(mismatches)
}
