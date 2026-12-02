package schema_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"golang-anything/internal/analyze"
	apppkg "golang-anything/internal/app"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
	"golang-anything/internal/schema"
	"golang-anything/internal/wholeapp"
)

func writePythonRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	src := "import sys\n\ndef add(a, b):\n    return a + b\n\ndef head(s):\n    return s[:1]\n\nif __name__ == '__main__':\n    print(add(1, 2))\n"
	require.NoError(t, os.WriteFile(filepath.Join(repo, "tools.py"), []byte(src), 0o644))
	return repo
}

// TestSchemasCompile 确认每个 checked-in schema 都能被 jsonschema/v6 编译，
// 名称和文件一一对应。
func TestSchemasCompile(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range schema.Names {
		require.False(t, seen[name], "重复 schema 名 %q", name)
		seen[name] = true
		_, err := schema.Schema(name)
		require.NoErrorf(t, err, "schema %q", name)
		raw, err := schema.Bytes(name)
		require.NoError(t, err)
		require.NotEmpty(t, raw)
	}
}

func TestAnalyzeSchema(t *testing.T) {
	repo := writePythonRepo(t)
	report, err := analyze.Analyze(repo, model.Python)
	require.NoError(t, err)
	require.NoError(t, schema.Validate("analyze", report))

	plan, err := wholeapp.Analyze(repo, model.Python)
	require.NoError(t, err)
	require.NotNil(t, plan.WholeApp)
	require.NoError(t, schema.Validate("analyze", plan))
}

func TestDiffSchema(t *testing.T) {
	at := &gotarget.At{
		Channel: "return", Path: "$", Kind: "value",
		Offset:  &gotarget.Offset{Char: 2, Byte: 2},
		Context: &gotarget.Context{Expected: "aé", Actual: "ae"},
	}
	example := gotarget.Mismatch{
		Fn: "add", Case: 2, Args: []any{float64(1), float64(2)},
		Expected: float64(3), Actual: float64(4), At: at,
	}
	res := gotarget.DiffResult{
		Cases: 2, Passed: 1, Failed: 1, Missing: []string{"head"},
		Mismatches: []gotarget.Mismatch{example},
		Groups: []gotarget.Group{{
			ID: "g1", Function: "add", Channel: "return", Path: "$",
			Kind: "value", Cases: 1, Example: example,
		}},
		StaleKnown: []gotarget.KnownDiff{{
			Fn: "head", Args: []any{}, Actual: nil, Reason: "known difference",
		}},
		Trend: &gotarget.Trend{Passed: []int{1, 2}, Total: 2},
	}
	require.NoError(t, schema.Validate("diff", res.JSON()))

	// 空结果也必须符合契约。
	empty := gotarget.DiffResult{}.JSON()
	require.NoError(t, schema.Validate("diff", empty))
	if diff := cmp.Diff([]gotarget.Mismatch{}, empty.Mismatches); diff != "" {
		t.Fatalf("空 mismatches 不是空数组 (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{}, empty.Missing); diff != "" {
		t.Fatalf("空 missing 不是空数组 (-want +got):\n%s", diff)
	}
}

func TestGateSchema(t *testing.T) {
	outcome := gotarget.Outcome([]gotarget.Check{
		{Name: "fmt", Passed: true, Detail: "ok"},
		{Name: "behavior", Passed: false, Detail: "", Fix: "运行 diff"},
	})
	require.NoError(t, schema.Validate("gate", outcome))
	require.NoError(t, schema.Validate("gate", gotarget.Outcome(nil)))

	withContext := gotarget.OutcomeFrom([]gotarget.Check{{Name: "fmt", Passed: true, Detail: "ok"}},
		gotarget.GateContext{
			Behavior: &gotarget.Count{Matched: 3, Total: 3},
			Comparison: gotarget.Loosening{
				FloatTolerance: func() *float64 { f := 1e-9; return &f }(),
				IgnoreKeyOrder: true, KnownDiffs: 1, Dropped: 2,
			},
			Notes: []string{"note"},
		})
	require.NoError(t, schema.Validate("gate", withContext))
}

func TestAppSchemas(t *testing.T) {
	record := apppkg.RecordResult{
		Schema: "golang-anything/app-record@1", Repo: "/r", Name: "app",
		Run: []string{"python3", "cli.py"}, Cases: 1, Unstable: []string{"logs"},
		Config: "/r/go/app-cases/golang-anything.json", CasesFile: "/r/go/app-cases/cases.jsonl",
		Dir: "/r", Examples: 1, Inputs: 2, Traps: 3, TrapsDropped: 0,
		Noisy: []string{}, Noise: []any{}, TimedOut: []string{},
		Recorded: []string{"add"}, Stale: []string{}, Kept: []string{},
	}
	require.NoError(t, schema.Validate("app-record", record))

	replay := apppkg.ReplayResult{
		Schema: "golang-anything/app-replay@1", Repo: "/r",
		Command: []string{"./app"}, Cases: 1, Passed: 1,
		Rows: []apppkg.ReplayRow{{
			Name: "add", Passed: true, ExitWant: 0, ExitGot: 0,
			Diff: []string{"- 3", "+ 3"},
		}},
		Report: "/r/go/app-cases/replay-report.md",
		Build:  []string{"./app"}, Total: 1, Skipped: 0,
		Failures: []apppkg.ReplayFailure{},
	}
	require.NoError(t, schema.Validate("app-replay", replay))

	drift := apppkg.DriftResult{
		Schema: "golang-anything/app-drift@1", OriginalChanged: false, BuildFailed: true,
		Original: replay, BuildResult: replay, Report: "/r/go/app-cases/drift-report.md",
		Build: []string{"./app"}, Cases: 1, Changed: []apppkg.ReplayRow{},
		Failing: []apppkg.ReplayRow{}, New: []string{}, Drifted: true,
	}
	require.NoError(t, schema.Validate("app-drift", drift))

	// 没有 Go 构建命令时 Drift 留下空回放；它仍必须符合 app-replay 契约。
	emptyBuild := apppkg.DriftResult{
		Schema: "golang-anything/app-drift@1", Original: replay,
		BuildResult: apppkg.ReplayResult{
			Schema: "golang-anything/app-replay@1", Repo: "/r",
			Build: []string{}, Total: 0, Failures: []apppkg.ReplayFailure{},
		},
		Report: "/r/go/app-cases/drift-report.md",
		Build:  nil, Cases: 0, Changed: []apppkg.ReplayRow{},
		Failing: []apppkg.ReplayRow{}, New: []string{}, Drifted: false,
	}
	require.NoError(t, schema.Validate("app-drift", emptyBuild))

	front := apppkg.FrontDoorResult{
		Schema: "golang-anything/app-front-door@1", Repo: "/r",
		Main: "/r/go/app/main.go", Binary: "/r/go/app/app", Replay: &replay,
		Dir: "/r/go/app", Commands: []string{"add"}, Routes: []string{},
		Api: []any{}, Flags: map[string]any{}, Files: []string{"/r/go/app/main.go"},
	}
	require.NoError(t, schema.Validate("app-front-door", front))

	wire := apppkg.WireResult{
		Schema: "golang-anything/app-wire@1", Repo: "/r", Unit: "/r/unit",
		Wired: "/r/go/app/wired.go", Commands: []string{"add"}, Routes: []string{"GET /add"},
		Handlers: []apppkg.Handler{{
			Kind: "cli", Command: "add", Func: "Add", File: "wired.go", Line: 3,
		}},
		Scaffold: false, Binary: "/r/go/app/app", Replay: &replay,
		CrateDir: "/r/unit", Switch: "GOLANG_ANYTHING_UNIT_UNIT",
		Glue: "/r/go/app/wired_impl.go", GluePending: false,
	}
	require.NoError(t, schema.Validate("app-wire", wire))

	lift := apppkg.LiftResult{
		Schema: "golang-anything/app-lift@1", Repo: "/r", Binary: "/r/go/app/app",
		Cases: 1, Passed: 1, Fallback: 0, Handlers: 1,
		Scaffold: false, StrictPassed: true, Pure: true,
		Report: "/r/go/app-cases/lift-report.md",
		Lifted: true, Blockers: []string{}, Checklist: []any{},
		Units: []string{}, Removed: []string{}, Replay: &replay,
	}
	require.NoError(t, schema.Validate("app-lift", lift))

	shadow := apppkg.ShadowResult{
		Schema: "golang-anything/app-shadow@1", Repo: "/r", Listen: 9000,
		Requests: 2, Effects: 1,
		Mismatches: []apppkg.ShadowMismatch{{
			Method: "GET", PathHash: "abc", Diff: []string{"status 200 != 500"},
		}},
		MismatchFile: "/r/go/app-cases/http/shadow/inputs.jsonl",
	}
	require.NoError(t, schema.Validate("app-shadow", shadow))
}

// TestSchemaRejectsUnknownAndMissingFields 证明契约是收紧的：多出字段或缺少
// 必填字段都会失败，而不是静默通过。
func TestSchemaRejectsUnknownAndMissingFields(t *testing.T) {
	require.Error(t, schema.Validate("gate", map[string]any{
		"passed": true, "checks": []any{}, "extra": true,
	}))
	require.Error(t, schema.Validate("gate", map[string]any{"passed": true}))
	require.Error(t, schema.Validate("diff", map[string]any{
		"schema": "wrong", "total": 0, "passed": 0, "failed": 0, "skipped": 0,
		"missing": []any{}, "sourceChanged": false, "mismatches": []any{}, "output": "",
	}))
}
