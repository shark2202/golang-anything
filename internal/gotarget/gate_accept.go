package gotarget

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// GateOptions 是调用者点名接受的东西，对应 rust-anything 的 gate::GateOptions：
// 每一项都要在判定里说出来，而不是静默放宽比较。
type GateOptions struct {
	// AcceptKnownDiffs 是调用者已经读过并接受的 known-diffs 条目数（--accept-known-diffs N）。
	AcceptKnownDiffs *int
	// AcceptSmallerRecording 表示录制比上次通过的 gate 更少是知情的
	// （--accept-smaller-recording）。
	AcceptSmallerRecording bool
	// AcceptDropped 是调用者知道的丢弃用例数（--accept-dropped N）。
	AcceptDropped *int
	// HeldOutCases 是每函数生成的新输入数（--held-out-cases N）；0 关闭。
	HeldOutCases int
	// HeldOutSeed 固定生成种子（--held-out-seed N）；nil 表示每次用时钟。
	HeldOutSeed *uint64
}

// gateBaseline 是上一次通过的 gate 的落点：录制用例数和被接受的 known-diffs 条目数。
// 它让“录制缩水”和“没点名就多出来的 known-diffs”变可见（rust 的 .rust-anything/tests.json）。
type gateBaseline struct {
	RecordedCases      int `json:"recorded_cases"`
	KnownDiffsAccepted int `json:"known_diffs_accepted"`
}

const gateBaselineFile = "gate-baseline.json"

func gateBaselinePath(portDir string) string {
	return filepath.Join(portDir, WorkDir, gateBaselineFile)
}

func readGateBaseline(portDir string) (gateBaseline, bool) {
	var b gateBaseline
	raw, err := os.ReadFile(gateBaselinePath(portDir))
	if err != nil {
		return b, false
	}
	if json.Unmarshal(raw, &b) != nil {
		return b, false
	}
	return b, true
}

func saveGateBaseline(portDir string, b gateBaseline) error {
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(portDir, WorkDir), 0o755); err != nil {
		return err
	}
	return os.WriteFile(gateBaselinePath(portDir), append(raw, '\n'), 0o644)
}

// knownDiffsCheck 让“接受 known-diffs”成为一次明确的决定：上次通过的 gate 之后新增的条目、
// 或超过十分之一的用例被当作 known-diffs 接受，都要用 --accept-known-diffs 点名
// （rust 的 accepted_diffs_check）。
func knownDiffsCheck(portDir string, accepted, total int, opts GateOptions) (Check, bool) {
	entries, err := KnownDiffs(portDir)
	if err != nil {
		return Check{Name: "known-diffs", Passed: false, Detail: err.Error(), Fix: "修正 known-diffs.jsonl"}, true
	}
	if len(entries) == 0 {
		return Check{}, false
	}
	said := 0
	if opts.AcceptKnownDiffs != nil {
		said = *opts.AcceptKnownDiffs
	}
	before := 0
	if base, ok := readGateBaseline(portDir); ok {
		before = base.KnownDiffsAccepted
	}
	added := len(entries) - before
	if added < 0 {
		added = 0
	}
	var problems []string
	if added > said {
		problems = append(problems, fmt.Sprintf(
			"known-diffs.jsonl 上次通过的 gate 之后多了 %d 条（现在共 %d 条）：每一条都让一条有差异的用例算作匹配；"+
				"读一遍，确认是有意的就运行 `golang-anything gate . --accept-known-diffs %d`",
			added, len(entries), len(entries)))
	}
	if total > 0 && accepted*10 > total && accepted > said && accepted > before {
		problems = append(problems, fmt.Sprintf(
			"%d/%d 条用例（%d%%）作为 known-diffs 被接受，超过十分之一：这是另一个端口，不是有意的改动；"+
				"确实如此就运行 `golang-anything gate . --accept-known-diffs %d`",
			accepted, total, accepted*100/total, accepted))
	}
	if len(problems) == 0 {
		return Check{Name: "known-diffs", Passed: true, Detail: fmt.Sprintf("%d 条 known-diffs 条目，%d 条用例被接受", len(entries), accepted)}, true
	}
	return Check{
		Name: "known-diffs", Passed: false, Detail: problems[0],
		Fix: fmt.Sprintf("golang-anything gate . --accept-known-diffs %d", len(entries)),
	}, true
}

// recordingSizeCheck 在录制比上次通过的 gate 更少时失败：用例越少，端口越容易过
// （rust 的 recording_check 中的 tests_baseline 比较）。
func recordingSizeCheck(portDir string, cases int, opts GateOptions) (Check, bool) {
	base, ok := readGateBaseline(portDir)
	if !ok || cases >= base.RecordedCases {
		return Check{}, false
	}
	if opts.AcceptSmallerRecording {
		return Check{Name: "recording-size", Passed: true, Detail: fmt.Sprintf(
			"录制有 %d 条用例，上次通过的 gate 有 %d 条：已用 --accept-smaller-recording 接受",
			cases, base.RecordedCases)}, true
	}
	return Check{
		Name: "recording-size", Passed: false,
		Detail: fmt.Sprintf("录制缩水了：上次通过的 gate 有 %d 条用例，现在 %d 条。用例越少，端口越容易过；"+
			"如果原程序确实少了行为，用 --accept-smaller-recording 在判定里说出来", base.RecordedCases, cases),
		Fix: "重新运行 record，或用 --accept-smaller-recording 明确接受",
	}, true
}
