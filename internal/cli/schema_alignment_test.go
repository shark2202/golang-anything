package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"golang-anything/internal/analyze"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

func marshalAny(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// analyze --json 的顶层与 rust-anything 的 Report 同形，Go 的 target/root
// 作为扩展字段保留。
func TestAnalyzeTopLevelFields(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "tools.py"),
		[]byte("import requests\n\ndef add(a, b):\n    return a + b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := analyze.Analyze(repo, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	obj := marshalObject(t, report)
	requireKeys(t, "analyze", obj,
		"schema", "language", "summary", "packages", "units", "start_here",
		"dependencies", "target", "root", "file_units")
	if obj["language"] != "python" {
		t.Fatalf("language = %v", obj["language"])
	}
	summary, ok := obj["summary"].(map[string]any)
	if !ok {
		t.Fatalf("summary = %v", obj["summary"])
	}
	requireKeys(t, "summary", summary,
		"packages", "source_files", "test_files", "ui_files", "loc", "units",
		"ready", "caution", "blocked", "keep", "parse_errors")
	for _, key := range []string{"packages", "dependencies", "units"} {
		if _, ok := obj[key].([]any); !ok {
			t.Fatalf("%s 应为数组：%v", key, obj[key])
		}
	}
	// 空 warnings 与 rust-anything 一样省略。
	requireNoKey(t, "analyze", obj, "warnings")
	deps := obj["dependencies"].([]any)
	if len(deps) != 1 {
		t.Fatalf("dependencies = %v", deps)
	}
	dep := deps[0].(map[string]any)
	requireKeys(t, "dependency", dep, "name", "used_by", "crates", "fit", "note")
	if dep["name"] != "requests" || dep["fit"] != "partial" || dep["crates"] != "net/http" {
		t.Fatalf("dependency = %v", dep)
	}
	if len(obj["packages"].([]any)) != 1 {
		t.Fatalf("packages = %v", obj["packages"])
	}
	pkg := obj["packages"].([]any)[0].(map[string]any)
	requireKeys(t, "package", pkg,
		"name", "dir", "order", "runtime", "workspace_deps", "test_files", "units")
}

// diff --json 带 trend（与 rust-anything 的 DiffOutcome.trend 同形）；
// 没有趋势时省略。
func TestDiffJSONTrend(t *testing.T) {
	res := gotarget.DiffResult{Cases: 2, Passed: 1, Failed: 1}
	if _, ok := marshalObject(t, res.JSON())["trend"]; ok {
		t.Fatal("nil trend 应省略")
	}
	res.Trend = &gotarget.Trend{Passed: []int{0, 1}, Total: 2, Stalled: false}
	obj := marshalObject(t, res.JSON())
	trend, ok := obj["trend"].(map[string]any)
	if !ok {
		t.Fatalf("trend = %v", obj["trend"])
	}
	requireKeys(t, "trend", trend, "passed", "total", "stalled")
	if trend["total"] != float64(2) || trend["stalled"] != false {
		t.Fatalf("trend = %v", trend)
	}
}

// bench --json 是 rust-anything 的 BenchRow 数组；Go 的计时总数是扩展字段。
func TestBenchJSONShape(t *testing.T) {
	rows := []gotarget.BenchRow{{
		Fn: "add", Cases: 3, OriginalNs: 10, RustNs: 5, Speedup: 2,
		OrigCalls: 12, OrigTotalNs: 120, GoCalls: 12, GoTotalNs: 60,
	}}
	value := marshalAny(t, rows)
	list, ok := value.([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("bench = %v", value)
	}
	row := list[0].(map[string]any)
	requireKeys(t, "bench row", row,
		"fn", "cases", "original_ns", "rust_ns", "speedup", "origCalls", "origTotalNs",
		"goCalls", "goTotalNs")
	if row["cases"] != float64(3) || row["original_ns"] != float64(10) || row["rust_ns"] != float64(5) {
		t.Fatalf("bench row = %v", row)
	}
	requireNoKey(t, "bench row", row, "failing")

	failing := gotarget.BenchRow{Fn: "f", Failing: true}
	row = marshalAny(t, []gotarget.BenchRow{failing}).([]any)[0].(map[string]any)
	if row["failing"] != true {
		t.Fatalf("failing 未输出：%v", row)
	}
}

// fuzz --json 与 rust-anything 的 FuzzOutcome 顶层同形：rounds 是轮数，
// 合计计数在顶层；Go 用 round_details 保留每轮明细。
func TestFuzzJSONShape(t *testing.T) {
	res := gotarget.FuzzResult{
		Seed: 7, Rounds: 2, Cases: 4, Passed: 3, Failed: 1,
		Missing: []string{}, Mismatches: []gotarget.Mismatch{},
		Kept: 1, Recording: "/p/cases.jsonl",
	}
	obj := marshalObject(t, res)
	requireKeys(t, "fuzz", obj,
		"schema", "seed", "rounds", "cases", "passed", "failed", "missing",
		"mismatches", "kept", "recording")
	if obj["rounds"] != float64(2) {
		t.Fatalf("rounds 应为轮数而不是数组：%v", obj["rounds"])
	}
	for _, key := range []string{"missing", "mismatches"} {
		if _, ok := obj[key].([]any); !ok {
			t.Fatalf("fuzz.%s 应为数组：%v", key, obj[key])
		}
	}
	requireNoKey(t, "fuzz", obj, "round_details")

	res.RoundDetails = []gotarget.FuzzRound{{Seed: 7, Cases: 2, Passed: 2}}
	obj = marshalObject(t, res)
	details, ok := obj["round_details"].([]any)
	if !ok || len(details) != 1 {
		t.Fatalf("round_details = %v", obj["round_details"])
	}
}
