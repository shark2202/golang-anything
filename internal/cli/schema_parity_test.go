package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang-anything/internal/analyze"
	apppkg "golang-anything/internal/app"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
	"golang-anything/internal/setup"
	"golang-anything/internal/wholeapp"
)

func marshalObject(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

func requireKeys(t *testing.T, what string, obj map[string]any, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if _, ok := obj[key]; !ok {
			t.Fatalf("%s JSON 缺少字段 %q：%v", what, key, obj)
		}
	}
}

func requireNoKey(t *testing.T, what string, obj map[string]any, key string) {
	t.Helper()
	if _, ok := obj[key]; ok {
		t.Fatalf("%s JSON 不应再有字段 %q：%v", what, key, obj)
	}
}

// analyze --json 的顶层形状与 rust-anything 对齐：schema、target、
// units 和 snake_case 的 start_here；units[] 同时保留 Go 目标字段。
func TestAnalyzeJSONShape(t *testing.T) {
	repo := t.TempDir()
	src := "def add(a, b):\n    return a + b\n\ndef head(s):\n    return s[:1]\n"
	if err := os.WriteFile(filepath.Join(repo, "tools.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := analyze.Analyze(repo, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	obj := marshalObject(t, report)
	requireKeys(t, "analyze", obj, "schema", "target", "root", "units", "start_here", "file_units")
	if obj["schema"] != "rust-anything/analyze@1" {
		t.Fatalf("schema = %v", obj["schema"])
	}
	if obj["target"] != "go" {
		t.Fatalf("target = %v", obj["target"])
	}
	requireNoKey(t, "analyze", obj, "startHere")
	units, ok := obj["units"].([]any)
	if !ok || len(units) == 0 {
		t.Fatalf("units = %v", obj["units"])
	}
	unit, ok := units[0].(map[string]any)
	if !ok {
		t.Fatalf("unit = %v", units[0])
	}
	// rust-anything 的 units[] 形状。
	requireKeys(t, "analyze unit", unit,
		"id", "package", "files", "loc", "wave", "readiness", "status", "bridge",
		"platforms", "risks", "internal_deps", "workspace_deps", "external_deps",
		"direct_tests", "fan_in", "density", "priority", "exports", "bridgeable", "notes")
	// Go 目标字段仍然保留。
	requireKeys(t, "analyze unit", unit,
		"path", "lang", "lines", "functions")
	for _, key := range []string{"files", "platforms", "internal_deps", "workspace_deps",
		"external_deps", "notes", "risks"} {
		if _, ok := unit[key].([]any); !ok {
			t.Fatalf("unit.%s 应为数组（即使为空）：%v", key, unit[key])
		}
	}
	if unit["id"] != unit["path"] {
		t.Fatalf("id = %v, path = %v", unit["id"], unit["path"])
	}
	if unit["status"] != "ready" || unit["bridge"] != "pyo3" {
		t.Fatalf("status/bridge = %v/%v", unit["status"], unit["bridge"])
	}
	if unit["exports"] != float64(2) || unit["bridgeable"] != float64(2) {
		t.Fatalf("exports/bridgeable = %v/%v", unit["exports"], unit["bridgeable"])
	}
	// loc 是逻辑行（非空、非注释），lines 仍是物理行。
	if unit["loc"] != float64(4) || unit["lines"] != float64(6) {
		t.Fatalf("loc = %v, lines = %v", unit["loc"], unit["lines"])
	}
	risks, ok := unit["risks"].([]any)
	if !ok || len(risks) == 0 {
		t.Fatalf("risks = %v", unit["risks"])
	}
	risk := risks[0].(map[string]any)
	requireKeys(t, "analyze risk", risk, "title", "risk", "severity", "line", "count", "samples")
	if risk["risk"] != "string-offsets" || risk["severity"] != "high" {
		t.Fatalf("risk = %v", risk)
	}
	if samples, ok := risk["samples"].([]any); !ok || len(samples) == 0 {
		t.Fatalf("risk samples = %v", risk["samples"])
	}
	// file_units 保留逐文件视图；在只有一个文件时 id/path 相同。
	fileUnits, ok := obj["file_units"].([]any)
	if !ok || len(fileUnits) != 1 {
		t.Fatalf("file_units = %v", obj["file_units"])
	}
	if fileUnits[0].(map[string]any)["id"] != "tools.py" {
		t.Fatalf("file unit = %v", fileUnits[0])
	}
}

// --whole-app 把计划嵌入普通 analyze JSON 的 whole_app 字段，与
// rust-anything 的 Report.whole_app 相同；普通 analyze 不输出该字段。
func TestWholeAppEmbedded(t *testing.T) {
	repo := t.TempDir()
	src := "import sys\n\ndef add(a, b):\n    return a + b\n\nif __name__ == '__main__':\n    print(add(1, 2))\n"
	if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := wholeapp.Analyze(repo, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	obj := marshalObject(t, report)
	requireKeys(t, "whole-app analyze", obj, "schema", "root", "language", "units", "whole_app")
	plan, ok := obj["whole_app"].(map[string]any)
	if !ok {
		t.Fatalf("whole_app = %v", obj["whole_app"])
	}
	requireKeys(t, "whole-app", plan, "shape", "entry_points", "dependencies", "pieces", "decisions")
	requireNoKey(t, "whole-app", plan, "schema")
	plain, err := analyze.Analyze(repo, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	requireNoKey(t, "analyze", marshalObject(t, plain), "whole_app")
}

// gate --json 是和 rust-anything 相同的 {passed, checks}，且 detail
// 始终存在（即使为空）；checks 不能是 null。
func TestGateJSONShape(t *testing.T) {
	outcome := gotarget.Outcome([]gotarget.Check{
		{Name: "fmt", Passed: true, Detail: "ok"},
		{Name: "behavior", Passed: false, Detail: "", Fix: "运行 diff"},
	})
	obj := marshalObject(t, outcome)
	requireKeys(t, "gate", obj, "passed", "failed", "checks", "comparison", "notes")
	if obj["passed"] != false {
		t.Fatalf("passed = %v", obj["passed"])
	}
	failed, ok := obj["failed"].([]any)
	if !ok || len(failed) != 1 || failed[0] != "behavior" {
		t.Fatalf("failed = %#v", obj["failed"])
	}
	comparison, ok := obj["comparison"].(map[string]any)
	if !ok {
		t.Fatalf("comparison = %#v", obj["comparison"])
	}
	requireKeys(t, "gate comparison", comparison, "float_tolerance", "ignore_key_order", "known_diffs", "dropped")
	checks, ok := obj["checks"].([]any)
	if !ok || len(checks) != 2 {
		t.Fatalf("checks = %v", obj["checks"])
	}
	second := checks[1].(map[string]any)
	requireKeys(t, "gate check", second, "name", "passed", "detail", "fix")
	if _, ok := second["detail"]; !ok {
		t.Fatalf("空 detail 也应出现：%v", second)
	}
	empty := marshalObject(t, gotarget.Outcome(nil))
	if _, ok := empty["checks"].([]any); !ok {
		t.Fatalf("空 checks 应为数组：%v", empty["checks"])
	}
	if _, ok := empty["failed"].([]any); !ok {
		t.Fatalf("空 failed 应为数组：%v", empty["failed"])
	}
	if _, ok := empty["notes"].([]any); !ok {
		t.Fatalf("空 notes 应为数组：%v", empty["notes"])
	}

	ctx := gotarget.GateContext{
		Behavior: &gotarget.Count{Matched: 2, Total: 3},
		Comparison: gotarget.Loosening{FloatTolerance: func() *float64 { f := 1e-9; return &f }(),
			KnownDiffs: 1, Dropped: 2},
		Notes: []string{"accepted 1 known-diffs entry"},
	}
	full := marshalObject(t, gotarget.OutcomeFrom([]gotarget.Check{{Name: "fmt", Passed: true, Detail: "ok"}}, ctx))
	behavior, ok := full["behavior"].(map[string]any)
	if !ok || behavior["matched"] != float64(2) || behavior["total"] != float64(3) {
		t.Fatalf("behavior = %#v", full["behavior"])
	}
	if comparison, ok := full["comparison"].(map[string]any); !ok || comparison["dropped"] != float64(2) {
		t.Fatalf("comparison = %#v", full["comparison"])
	}
	if notes, ok := full["notes"].([]any); !ok || len(notes) != 1 {
		t.Fatalf("notes = %#v", full["notes"])
	}
}

// gate --json 失败时退出码必须是 1，而不是 printJSON 的 0。
func TestGateJSONExitCode(t *testing.T) {
	dir := t.TempDir()
	m := model.Manifest{Lang: model.Python, Unit: "x.py", Package: "x"}
	if err := gotarget.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "gate", dir, "--json"); code != 1 {
		t.Fatalf("失败的 gate --json 退出码 = %d，期望 1", code)
	}
}

func TestDiffJSONShape(t *testing.T) {
	res := gotarget.DiffResult{Output: "1/2 条用例匹配", Cases: 2, Passed: 1, Failed: 1, Accepted: 0}
	obj := marshalObject(t, res.JSON())
	requireKeys(t, "diff", obj, "schema", "total", "passed", "failed", "missing",
		"skipped", "sourceChanged", "mismatches", "output")
	if obj["schema"] != "golang-anything/diff@1" || obj["total"] != float64(2) {
		t.Fatalf("diff = %v", obj)
	}
	// 戳记与放宽说明：有值才出现（rust 的 at/port/notes）。
	stamped := marshalObject(t, gotarget.DiffResult{Cases: 1, At: "2026-12-01T00:00:00Z",
		Port: "0123456789abcdef", Notes: []string{"浮点容差 1e-9：数字按相对误差比较，不是逐位相同"}}.JSON())
	if stamped["at"] != "2026-12-01T00:00:00Z" || stamped["port"] != "0123456789abcdef" {
		t.Fatalf("diff 戳记 = %v", stamped)
	}
	if notes, ok := stamped["notes"].([]any); !ok || len(notes) != 1 {
		t.Fatalf("diff.notes = %v", stamped["notes"])
	}
	if _, ok := obj["at"]; ok {
		t.Fatal("没有戳记时不应输出 at")
	}
	// rust-anything 用 total 而不是 cases；旧的 cases 字段不再出现。
	requireNoKey(t, "diff", obj, "cases")
	// missing 和 mismatches 即使为空也是数组，与 Rust 的 Vec 一致。
	empty := marshalObject(t, gotarget.DiffResult{}.JSON())
	for _, key := range []string{"missing", "mismatches"} {
		if _, ok := empty[key].([]any); !ok {
			t.Fatalf("diff.%s 应为数组（即使为空）：%v", key, empty[key])
		}
	}
}

// 端口构建失败是操作/用法错误（2），不是差异（1）；对齐 rust-anything
// 把 harness 错误交给 main 返回 2 的行为。
func TestDiffOperationalErrorExitCode(t *testing.T) {
	dir := t.TempDir()
	m := model.Manifest{
		Lang: model.Python, Unit: "x.py", Package: "x", SourceRoot: dir,
		Module: "x", GoModule: "golang-anything.local/x",
	}
	if err := gotarget.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cases.jsonl"),
		[]byte(`{"fn":"add","args":[1,2],"ok":3}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "diff", dir, "--json"); code != 2 {
		t.Fatalf("构建失败的 diff --json 退出码 = %d，期望 2", code)
	}
}

func TestReportJSONShape(t *testing.T) {
	report := gotarget.PortReport{
		Schema: "golang-anything/report@1", Port: "/p", Lang: model.Python,
		Unit: "x.py", Package: "x", Cases: 3, Path: "/p/PORT_REPORT.md",
		SVGPath: "/p/card.svg", GeneratedAt: "now",
		Diff: &gotarget.DiffJSON{Schema: "golang-anything/diff@1", Total: 3, Passed: 3},
	}
	obj := marshalObject(t, report)
	requireKeys(t, "report", obj, "schema", "port", "lang", "unit", "package",
		"sourceLines", "functions", "kept", "cases", "markdown", "path", "svgPath", "generatedAt")
	nested, ok := obj["diff"].(map[string]any)
	if !ok {
		t.Fatalf("report.diff = %v", obj["diff"])
	}
	requireKeys(t, "report.diff", nested, "schema", "total", "passed", "failed", "output")
}

func TestAppJSONShapes(t *testing.T) {
	record := apppkg.RecordResult{
		Schema: "golang-anything/app-record@1", Repo: "/r", Name: "app",
		Run: []string{"python3", "cli.py"}, Cases: 1, Config: "{}", CasesFile: "/r/cases.jsonl",
		Unstable: []string{}, Dir: "/r", Noise: []any{}, Noisy: []string{},
		TimedOut: []string{}, Recorded: []string{}, Stale: []string{}, Kept: []string{},
	}
	obj := marshalObject(t, record)
	requireKeys(t, "app record", obj, "schema", "repo", "name", "run", "cases", "config", "cases_file",
		"dir", "examples", "inputs", "traps", "noisy", "noise", "unstable",
		"timed_out", "recorded", "stale", "kept")

	replay := apppkg.ReplayResult{
		Schema: "golang-anything/app-replay@1", Repo: "/r", Command: []string{"./app"},
		Cases: 1, Passed: 1, Rows: []apppkg.ReplayRow{}, Report: "/r/report.md",
		Build: []string{"./app"}, Total: 1, Failures: []apppkg.ReplayFailure{},
	}
	obj = marshalObject(t, replay)
	requireKeys(t, "app replay", obj, "schema", "repo", "command", "cases", "passed", "failed", "rows", "report",
		"build", "total", "skipped", "failures", "fallback")

	drift := apppkg.DriftResult{
		Schema: "golang-anything/app-drift@1", Original: replay, BuildResult: replay, Report: "/r/drift.md",
		Build: []string{"./app"}, Cases: 1, Changed: []apppkg.ReplayRow{},
		Failing: []apppkg.ReplayRow{}, New: []string{}, Drifted: false,
	}
	obj = marshalObject(t, drift)
	requireKeys(t, "app drift", obj, "schema", "original_changed", "build_failed", "original", "build_result", "report",
		"build", "cases", "changed", "failing", "new", "drifted")
}

func TestDoctorJSONShape(t *testing.T) {
	obj := marshalObject(t, doctorReport{Checks: []doctorCheck{{
		Name: "go", Status: "ok", Required: true, Detail: "go1.26", Version: "go1.26", OK: true,
	}}})
	requireKeys(t, "doctor", obj, "checks")
	checks, ok := obj["checks"].([]any)
	if !ok || len(checks) != 1 {
		t.Fatalf("doctor checks = %#v", obj["checks"])
	}
	check := checks[0].(map[string]any)
	requireKeys(t, "doctor check", check, "name", "status", "required", "detail", "ok")
	if check["status"] != "ok" || check["required"] != true {
		t.Fatalf("doctor check = %#v", check)
	}
}

func TestSetupReportShape(t *testing.T) {
	report, err := setup.ApplyMany(setup.Options{
		Repo: t.TempDir(), Binary: "/tmp/golang-anything", DryRun: true,
	}, []string{"claude", "codex"})
	if err != nil {
		t.Fatal(err)
	}
	obj := marshalObject(t, report)
	requireKeys(t, "setup", obj, "schema", "repo", "agents", "results", "changed",
		"command", "changes", "dry_run")
	if obj["command"] != "/tmp/golang-anything" || obj["dry_run"] != true {
		t.Fatalf("setup rust 同形字段 = %#v", obj)
	}
	if changes, ok := obj["changes"].([]any); !ok || len(changes) != 2 {
		t.Fatalf("setup changes = %#v", obj["changes"])
	}
	if len(report.Results) != 2 || len(report.Agents) != 2 {
		t.Fatalf("setup 多 agent = %#v", report)
	}
}

func TestManifestShapeIncludesTargetAndIgnoreKeyOrder(t *testing.T) {
	dir := t.TempDir()
	m := model.Manifest{
		Lang: model.Python, Unit: "x.py", Package: "x", IgnoreKeyOrder: true,
	}
	if err := gotarget.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, gotarget.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	requireKeys(t, "manifest", obj, "schema", "target", "lang", "unit", "ignoreKeyOrder")
	if obj["target"] != "go" || obj["ignoreKeyOrder"] != true {
		t.Fatalf("manifest = %v", obj)
	}
}

// bridge/record 的 manifest 参数 schema 保留默认值：TS/JS 和 Python 一样
// 输出 hasDefault/default，宿主 wrapper 和录制驱动据此还原省略的尾参。
func TestManifestParamDefaults(t *testing.T) {
	dir := t.TempDir()
	m := model.Manifest{
		Lang: model.Ts, Unit: "mod.ts", Package: "mod",
		Functions: []model.Func{{
			Name: "slugify", GoName: "Slugify",
			Params: []model.Param{
				{Name: "text", Type: model.Type{Kind: model.String}},
				{Name: "maxLength", Type: model.Type{Kind: model.Float64}, HasDefault: true, Default: "42"},
				{Name: "sep", Type: model.Type{Kind: model.String}, HasDefault: true, Default: `"-"`},
				// 自包含的非字面量表达式原样保存，宿主 wrapper 和录制驱动都能复制。
				{Name: "factor", Type: model.Type{Kind: model.Float64}, HasDefault: true, Default: "Math.max(1,2)"},
				// 依赖原始模块的表达式只保留 hasDefault；没有可复制的 default。
				{Name: "limit", Type: model.Type{Kind: model.Float64}, HasDefault: true},
			},
		}},
	}
	if err := gotarget.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, gotarget.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	fns, ok := obj["functions"].([]any)
	if !ok || len(fns) != 1 {
		t.Fatalf("functions = %v", obj["functions"])
	}
	params, ok := fns[0].(map[string]any)["params"].([]any)
	if !ok || len(params) != 5 {
		t.Fatalf("params = %v", fns[0])
	}
	max := params[1].(map[string]any)
	requireKeys(t, "manifest param", max, "name", "type", "hasDefault", "default")
	if max["hasDefault"] != true || max["default"] != "42" {
		t.Fatalf("maxLength = %v", max)
	}
	sep := params[2].(map[string]any)
	if sep["default"] != `"-"` {
		t.Fatalf("sep = %v", sep)
	}
	factor := params[3].(map[string]any)
	if factor["default"] != "Math.max(1,2)" {
		t.Fatalf("factor = %v", factor)
	}
	limit := params[4].(map[string]any)
	if limit["hasDefault"] != true {
		t.Fatalf("limit = %v", limit)
	}
	requireNoKey(t, "manifest param", limit, "default")
}

// Node 解析参数用在 Python 单元上必须明确报错，而不是静默忽略。
func TestRecordRejectsNodeOptionsForPython(t *testing.T) {
	dir := t.TempDir()
	m := model.Manifest{Lang: model.Python, Unit: "x.py", Package: "x"}
	if err := gotarget.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	_, err := gotarget.Record(dir, gotarget.RecordOptions{Module: "mod.js"})
	if err == nil {
		t.Fatal("Python 单元上的 --module 应报错")
	}
	if !contains(err.Error(), "--module") || !contains(err.Error(), "TypeScript") {
		t.Fatalf("错误应点名 --module 和 TS：%v", err)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// Go 目标没有 Android/JNI 绑定：rust-anything 的这些参数必须被接受后
// 明确报错（退出码 2），而不是“flag 未定义”或静默忽略。
func TestUnsupportedAndroidAndProfileFlags(t *testing.T) {
	if err := rejectAndroidFlags("build", "host", "", nil, 0, "", ""); err != nil {
		t.Fatalf("--profile host 应被接受：%v", err)
	}
	port := t.TempDir()
	m := model.Manifest{Lang: model.Python, Unit: "x.py", Package: "x"}
	if err := gotarget.WriteManifest(port, m); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"record", port, "--profile", "android"},
		{"record", port, "--device", "emulator-5554"},
		{"diff", port, "--profile", "android"},
		{"diff", port, "--device", "emulator-5554"},
		{"diff", port, "--jni-libs", "/tmp/jni"},
		{"diff", port, "--module", "built.js"},
		{"diff", port, "--node-arg", "--import=tsx"},
		{"gate", port, "--node-arg", "--import=tsx"},
		{"build", port, "--profile", "android"},
		{"build", port, "--abi", "arm64-v8a"},
		{"build", port, "--api", "26"},
		{"build", port, "--ndk", "/tmp/ndk"},
		{"build", port, "--jni-libs", "/tmp/jni"},
		{"bench", port, "--resolve-from", port},
		{"fuzz", port, "--resolve-from", port},
		{"report", port, "--no-diff", "--resolve-from", port},
	} {
		if code := run(t, args...); code != 2 {
			t.Fatalf("%v 退出码 = %d，期望 2", args, code)
		}
	}
}

// --ignore-key-order 是 Go 的目标语义，但必须写进 manifest 让设置可见；
// --no-ignore-key-order 无法实现，必须明确报错而不是假装接受。
func TestRecordIgnoreKeyOrderFlags(t *testing.T) {
	dir := t.TempDir()
	m := model.Manifest{Lang: model.Python, Unit: "x.py", Package: "x", SourceRoot: dir}
	if err := gotarget.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", dir, "--ignore-key-order", "--no-ignore-key-order"); code != 2 {
		t.Fatalf("冲突标志退出码 = %d，期望 2", code)
	}
	if code := run(t, "record", dir, "--no-ignore-key-order"); code != 2 {
		t.Fatalf("--no-ignore-key-order 退出码 = %d，期望 2", code)
	}
	// record 可能因为单元没有函数而失败，但 manifest 在运行驱动前已经保存。
	_ = run(t, "record", dir, "--ignore-key-order")
	saved, err := gotarget.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.IgnoreKeyOrder {
		t.Fatalf("manifest 未保存 ignoreKeyOrder：%#v", saved)
	}
}

func writeJSONLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	content := ""
	for _, line := range lines {
		content += line + "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readCaseOK(t *testing.T, path string) []any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []any
	for _, line := range splitLines(string(b)) {
		if line == "" {
			continue
		}
		var rec struct {
			OK any `json:"ok"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		out = append(out, rec.OK)
	}
	return out
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// --module 让 TS 单元导入构建产物，而不是源文件。
func TestRecordModuleImportsBuiltFile(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "main.ts"), []byte("export function f(x: number): number { return x; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	built := filepath.Join(repo, "built.js")
	if err := os.WriteFile(built, []byte("exports.f = (x) => x * 2;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "main.ts", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	writeJSONLines(t, inputs, `{"fn":"f","args":[3]}`)
	if code := run(t, "record", port, "--count", "0", "--inputs", inputs, "--module", built); code != 0 {
		t.Fatalf("record --module 退出码 = %d", code)
	}
	ok := readCaseOK(t, filepath.Join(port, "cases.jsonl"))
	// --inputs 追加在生成的用例之后，所以最后一条是 args [3]。
	if len(ok) == 0 || ok[len(ok)-1] != float64(6) {
		t.Fatalf("--module 结果 = %v，期望最后一条为 6", ok)
	}
}

// --resolve-from 让原程序从另一个 node_modules 解析 npm 包。
func TestRecordResolveFromNodeModules(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "main.ts"),
		[]byte("import { add } from 'adder';\nexport function f(x: number): number { return add(x, 1); }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolve := filepath.Join(t.TempDir(), "resolve")
	pkg := filepath.Join(resolve, "node_modules", "adder")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"adder","main":"index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "index.js"), []byte("exports.add = (a, b) => a + b;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "main.ts", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	writeJSONLines(t, inputs, `{"fn":"f","args":[3]}`)
	if code := run(t, "record", port, "--count", "0", "--inputs", inputs, "--resolve-from", resolve); code != 0 {
		t.Fatalf("record --resolve-from 退出码 = %d", code)
	}
	ok := readCaseOK(t, filepath.Join(port, "cases.jsonl"))
	if len(ok) == 0 || ok[len(ok)-1] != float64(4) {
		t.Fatalf("--resolve-from 结果 = %v，期望最后一条为 4", ok)
	}
}
