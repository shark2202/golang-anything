package cli

import (
	"encoding/json"
	"testing"

	"golang-anything/internal/gotarget"
)

// gate --json-events：边跑边输出 `{"event":"check",...}`，最后一行是 result；
// 与 --json（一次输出完整报告）互斥。
func TestGateJSONEvents(t *testing.T) {
	_, port := setupPython(t)
	if code := run(t, "gate", port, "--json-events", "--json"); code != 2 {
		t.Fatalf("--json-events 与 --json 同时给出退出码 = %d，期望 2", code)
	}
	// 每得出一个检查就回调一次，条数与最终结果一致（rust 的 gate::emit）。
	var emitted []gotarget.Check
	checks, err := gotarget.GateStream(port, gotarget.GateOptions{}, func(c gotarget.Check) { emitted = append(emitted, c) })
	if err != nil {
		t.Fatal(err)
	}
	if len(emitted) == 0 || len(emitted) != len(checks) {
		t.Fatalf("逐条回调 %d 条，最终检查 %d 条", len(emitted), len(checks))
	}
	for i := range emitted {
		if emitted[i] != checks[i] {
			t.Fatalf("第 %d 条回调 %+v，最终结果 %+v", i, emitted[i], checks[i])
		}
	}
	if code := run(t, "gate", port, "--json-events"); code != 0 {
		t.Fatalf("gate --json-events 退出码 = %d", code)
	}
	line, err := json.Marshal(gotarget.CheckEvent{Event: "check", Name: "fmt", Passed: false, Detail: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"event":"check","name":"fmt","passed":false,"detail":"x"}`; string(line) != want {
		t.Fatalf("事件行 = %s，期望 %s", line, want)
	}
}
