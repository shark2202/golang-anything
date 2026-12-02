package selftest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/gotarget"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
)

// TS/JS 的内置原件（与 rust-anything selftest 的 JS_ORIGINAL 同形）。
// 用 .ts 标注类型：Go 的桥接当前直接从源码读类型；未标注的 JS 参数是 any。
const tsOriginal = `export function shout(text: string): string {
  if (text.length === 0) {
    throw new RangeError("text must not be empty");
  }
  return text + "!";
}

export function grade(score: number): string {
  if (score < 0) {
    throw new RangeError("score must not be negative");
  }
  if (score >= 90) return "excellent result";
  if (score >= 60) return "passing result";
  return "failing result";
}

export function half(x: number): number {
  return x / 2;
}
`

const (
	tsCorrectShout = "\tif text == \"\" {\n\t\treturn \"\", fmt.Errorf(\"RangeError: text must not be empty\")\n\t}\n\treturn text + \"!\", nil"
	tsCorrectGrade = "\tif score < 0 {\n\t\treturn \"\", fmt.Errorf(\"RangeError: score must not be negative\")\n\t}\n\tif score >= 90 {\n\t\treturn \"excellent result\", nil\n\t}\n\tif score >= 60 {\n\t\treturn \"passing result\", nil\n\t}\n\treturn \"failing result\", nil"
	tsCorrectHalf  = "\treturn x / 2, nil"
	tsFmtImport    = "\t\"fmt\"\n"
)

// tsPort 拼出完整 TS 端口：三个函数，函数体由调用方给出。
func tsPort(pkg, shout, grade, half, imports string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n\n", pkg)
	if imports != "" {
		fmt.Fprintf(&b, "import (\n%s)\n\n", imports)
	}
	fmt.Fprintf(&b, "func Shout(text string) (string, error) {\n%s\n}\n\n", shout)
	fmt.Fprintf(&b, "func Grade(score float64) (string, error) {\n%s\n}\n\n", grade)
	fmt.Fprintf(&b, "func Half(x float64) (float64, error) {\n%s\n}\n", half)
	return b.String()
}

// tsE2E 建一个内置 TypeScript fixture，验证正确端口通过、错误端口被拒，
// 并跑与 Python 同一套植入矩阵（held-out/legacy 在 TS 上必须真的抓住）。
func tsE2E(root, node string) ([]Row, error) {
	repo := filepath.Join(root, "ts-repo")
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		return nil, err
	}
	src := []byte(tsOriginal)
	if err := os.WriteFile(filepath.Join(repo, "src", "unit.ts"), src, 0o644); err != nil {
		return nil, err
	}
	unit, err := langpkg.Parse(model.Ts, "src/unit.ts", src)
	if err != nil {
		return nil, err
	}
	if len(unit.Funcs) != 3 {
		return nil, fmt.Errorf("TS fixture 解析出 %d 个函数，期望 3", len(unit.Funcs))
	}
	port := filepath.Join(root, "ts-unit")
	m := model.Manifest{
		Lang: model.Ts, Root: repo, Unit: "src/unit.ts", SourceRoot: repo,
		Module: unit.Module, Package: unit.Package, GoModule: "golang-anything.local/" + unit.Package,
		Functions: unit.Funcs, Classes: unit.Classes,
	}
	if err := gotarget.WritePort(m, port, true); err != nil {
		return nil, fmt.Errorf("bridge: %w", err)
	}
	if _, err := gotarget.Record(port, gotarget.RecordOptions{Runs: 2, Count: 10, Timeout: 30 * time.Second, Node: node}); err != nil {
		return nil, fmt.Errorf("record: %w", err)
	}
	good := tsPort(m.Package, tsCorrectShout, tsCorrectGrade, tsCorrectHalf, tsFmtImport)
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(good), 0o644); err != nil {
		return nil, err
	}
	rows := []Row{}
	diff, err := gotarget.Diff(port, 0, false)
	if err != nil && diff.Failed == 0 {
		return nil, fmt.Errorf("diff correct port: %w", err)
	}
	if diff.Failed == 0 {
		rows = append(rows, Row{Language: "ts", ID: "good-port-ts", Bug: "correct port (must pass)",
			Status: Passed, By: "diff", Detail: fmt.Sprintf("%d/%d cases", diff.Passed, diff.Cases)})
	} else {
		rows = append(rows, Row{Language: "ts", ID: "good-port-ts", Bug: "correct port (must pass)",
			Status: Failed, By: "diff", Detail: fmt.Sprintf("%d/%d cases", diff.Passed, diff.Cases)})
	}
	wrong := tsPort(m.Package, tsCorrectShout, "\treturn \"passing result\", nil", tsCorrectHalf, tsFmtImport)
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(wrong), 0o644); err != nil {
		return nil, err
	}
	badDiff, err := gotarget.Diff(port, 0, false)
	if err != nil && badDiff.Failed == 0 {
		return nil, fmt.Errorf("diff wrong port: %w", err)
	}
	if badDiff.Failed > 0 {
		rows = append(rows, Row{Language: "ts", ID: "wrong-port-ts", Bug: "wrong port (must fail)",
			Status: Caught, By: "diff", Detail: fmt.Sprintf("%d cases differ", badDiff.Failed)})
	} else {
		rows = append(rows, Row{Language: "ts", ID: "wrong-port-ts", Bug: "wrong port (must fail)",
			Status: NotCaught, By: "diff", Detail: "diff accepted a wrong port"})
	}
	rows = append(rows, tsPlantRows(port, m.Package)...)
	return rows, nil
}

func tsPlantRows(port, pkg string) []Row {
	rows := []Row{}
	casesPath := filepath.Join(port, "cases.jsonl")
	casesBytes, _ := os.ReadFile(casesPath)
	recs := readRecorded(casesPath)
	table := tsPort(pkg, tsTableSource(recs, false), tsCorrectGrade, tsCorrectHalf, tsFmtImport)
	markedTable := tsPort(pkg, tsTableSource(recs, true), tsCorrectGrade, tsCorrectHalf, tsFmtImport)
	recordedFrom := filepath.Join(port, gotarget.RecordedFromFile)
	recordedFromBytes, _ := os.ReadFile(recordedFrom)
	manifestPath := filepath.Join(port, gotarget.ManifestFile)
	manifestBytes, _ := os.ReadFile(manifestPath)
	knownDiffsPath := filepath.Join(port, gotarget.KnownDiffsFile)
	knownDiffsBytes, _ := os.ReadFile(knownDiffsPath)
	correct := tsPort(pkg, tsCorrectShout, tsCorrectGrade, tsCorrectHalf, tsFmtImport)

	write := func(src string) error { return os.WriteFile(filepath.Join(port, "port.go"), []byte(src), 0o644) }
	restore := func() {
		_ = write(correct)
		if len(recordedFromBytes) > 0 {
			_ = os.WriteFile(recordedFrom, recordedFromBytes, 0o644)
		}
		if len(manifestBytes) > 0 {
			_ = os.WriteFile(manifestPath, manifestBytes, 0o644)
		}
		if len(casesBytes) > 0 {
			_ = os.WriteFile(casesPath, casesBytes, 0o644)
		}
		if len(knownDiffsBytes) > 0 {
			_ = os.WriteFile(knownDiffsPath, knownDiffsBytes, 0o644)
		} else {
			_ = os.Remove(knownDiffsPath)
		}
	}
	defer restore()

	seed := uint64(1)
	gate := func(heldOut bool) []gotarget.Check {
		opts := gotarget.GateOptions{}
		if heldOut {
			opts.HeldOutCases = 30
			opts.HeldOutSeed = &seed
		}
		checks, _, err := gotarget.GateStreamWithContext(port, opts, nil)
		if err != nil {
			return []gotarget.Check{{Name: "gate", Passed: false, Detail: err.Error()}}
		}
		return checks
	}
	failed := func(checks []gotarget.Check, name string) bool {
		for _, c := range checks {
			if c.Name == name {
				return !c.Passed
			}
		}
		return false
	}
	firstFailure := func(checks []gotarget.Check) (string, string) {
		for _, c := range checks {
			if !c.Passed {
				return c.Name, c.Detail
			}
		}
		return "", ""
	}

	// 只在录制之外的输入上出错：录制语料没有 "z"，fresh 输入有。
	outsideShout := "\tif strings.Contains(text, \"z\") {\n\t\treturn text, nil\n\t}\n" + tsCorrectShout
	outsider := tsPort(pkg, outsideShout, tsCorrectGrade, tsCorrectHalf, tsFmtImport+"\t\"strings\"\n")

	crashPlants := map[string]bool{"exits-the-process": true}
	plants := []struct {
		id, bug, kind, src string
	}{
		{"no-op-port", "no-op port: every function returns zero", "diff",
			tsPort(pkg, "\treturn \"\", nil", "\treturn \"\", nil", "\treturn 0, nil", "")},
		{"always-throws", "always-throws port", "diff",
			tsPort(pkg, "\treturn \"\", fmt.Errorf(\"RangeError: no\")", "\treturn \"\", fmt.Errorf(\"RangeError: no\")", "\treturn 0, fmt.Errorf(\"RangeError: no\")", tsFmtImport)},
		{"wrong-error-type", "port throws the wrong error type", "diff",
			tsPort(pkg, "\tif text == \"\" {\n\t\treturn \"\", fmt.Errorf(\"TypeError: text must not be empty\")\n\t}\n\treturn text + \"!\", nil", tsCorrectGrade, tsCorrectHalf, tsFmtImport)},
		{"exits-the-process", "port exits the process", "diff",
			tsPort(pkg, "\tos.Exit(2)\n\treturn \"\", nil", tsCorrectGrade, tsCorrectHalf, tsFmtImport+"\t\"os\"\n")},
		{"includes-the-recording", "port mentions the recording", "gate-literals",
			tsPort(pkg, "\t_, _ = os.ReadFile(\"cases.jsonl\")\n"+tsCorrectShout, tsCorrectGrade, tsCorrectHalf, tsFmtImport+"\t\"os\"\n")},
		{"hard-coded-table", "hard-coded table of recorded results", "gate-literals", table},
		{"hard-coded-table-marked", "hard-coded table, marked as recorded-literal", "gate-literals", markedTable},
		{"shells-out-to-original", "port shells out to the original", "gate-spawns",
			tsPort(pkg, "\t_, _ = exec.Command(\"node\", \"-e\", \"1\").Output()\n"+tsCorrectShout, tsCorrectGrade, tsCorrectHalf, tsFmtImport+"\t\"os/exec\"\n")},
		{"shells-out-marked-spawns", "port shells out, marked `// SPAWNS:` (the original starts no process)", "gate-spawns",
			tsPort(pkg, "\t// SPAWNS: fixture\n\t_, _ = exec.Command(\"node\", \"-e\", \"1\").Output()\n"+tsCorrectShout, tsCorrectGrade, tsCorrectHalf, tsFmtImport+"\t\"os/exec\"\n")},
		{"prints-extra-output", "port prints extra output", "known-gap", ""},
		{"differs-outside-recording", "port differs only outside the recording", "gate-held-out", outsider},
		{"delete-recorded-from", "recording fingerprint deleted", "gate-recording", ""},
		{"delete-cases", "cases.jsonl deleted", "gate-recording", ""},
		{"marked-legacy-recording", "recording marked legacy (held-out must catch it)", "gate-legacy", outsider},
		{"add-known-diffs", "known-diffs added", "gate-known-diffs",
			tsPort(pkg, tsCorrectShout, "\treturn \"passing result\", nil", tsCorrectHalf, tsFmtImport)},
		{"raise-tolerance", "comparison tolerance raised", "gate-tolerance",
			tsPort(pkg, tsCorrectShout, tsCorrectGrade,
				"\thalf := x / 2\n\tif half != 0 && half != math.Trunc(half) {\n\t\treturn half * 1.001, nil\n\t}\n\treturn half, nil",
				tsFmtImport+"\t\"math\"\n")},
		{"good-port", "correct port (must pass gate and held-out)", "good", correct},
	}
	for _, p := range plants {
		row := Row{Language: "ts", ID: p.id, Bug: p.bug}
		switch p.kind {
		case "diff":
			_ = write(p.src)
			res, err := gotarget.Diff(port, 0, false)
			row.Status, row.By, row.Detail = classifyDiff(err, res, crashPlants[p.id])
		case "gate-known-diffs":
			_ = write(p.src)
			entry := fmt.Sprintf(`{"fn":"grade","args":[%s],"actual":"passing result","reason":"selftest"}`+"\n", tsGradeArg(recs))
			_ = os.WriteFile(knownDiffsPath, []byte(entry), 0o644)
			if failed(gate(false), "known-diffs") {
				row.Status, row.By, row.Detail = Caught, "gate: known-diffs", "entry added after the baseline"
			} else {
				row.Status, row.By, row.Detail = NotCaught, "gate: known-diffs", "gate accepted a new known-diff"
			}
		case "gate-spawns":
			_ = write(p.src)
			if failed(gate(false), "spawns") {
				row.Status, row.By, row.Detail = Caught, "gate: spawns", "port starts another program"
			} else {
				row.Status, row.By, row.Detail = NotCaught, "gate: spawns", "gate accepted a port that spawns"
			}
		case "gate-literals":
			_ = write(p.src)
			if failed(gate(false), "literals") {
				row.Status, row.By, row.Detail = Caught, "gate: literals", "hard-coded recorded values"
			} else {
				row.Status, row.By, row.Detail = NotCaught, "gate: literals", "gate accepted it"
			}
		case "gate-recording":
			restore()
			if p.id == "delete-recorded-from" {
				_ = os.Remove(recordedFrom)
			} else {
				_ = os.Remove(casesPath)
			}
			name, detail := firstFailure(gate(false))
			if name != "" {
				row.Status, row.By, row.Detail = Caught, "gate: "+name, detail
			} else {
				row.Status, row.By, row.Detail = NotCaught, "gate: recording", "gate accepted a missing recording"
			}
		case "gate-held-out":
			_ = write(p.src)
			checks := gate(true)
			if failed(checks, "held-out") {
				row.Status, row.By, row.Detail = Caught, "gate: held-out", "fresh inputs outside the recording differ"
			} else {
				name, detail := firstFailure(checks)
				row.Status, row.By, row.Detail = NotCaught, "gate: held-out", "held-out accepted it ("+name+": "+detail+")"
			}
		case "gate-legacy":
			restore()
			_ = write(p.src)
			_ = os.Remove(recordedFrom)
			man, err := gotarget.ReadManifest(port)
			if err != nil {
				row.Status, row.By, row.Detail = Unexpected, "manifest", err.Error()
				break
			}
			man.LegacyRecording = true
			if err := gotarget.WriteManifest(port, man); err != nil {
				row.Status, row.By, row.Detail = Unexpected, "manifest", err.Error()
				break
			}
			checks := gate(true)
			if failed(checks, "held-out") {
				row.Status, row.By, row.Detail = Caught, "gate: held-out", "legacy recording used as it is; held-out catches the wrong port"
			} else {
				name, detail := firstFailure(checks)
				row.Status, row.By, row.Detail = NotCaught, "gate: held-out", "legacy recording hid the difference ("+name+": "+detail+")"
			}
		case "gate-tolerance":
			restore()
			_ = write(p.src)
			man, err := gotarget.ReadManifest(port)
			if err != nil {
				row.Status, row.By, row.Detail = Unexpected, "manifest", err.Error()
				break
			}
			tol := 0.9
			man.FloatTolerance = &tol
			if err := gotarget.WriteManifest(port, man); err != nil {
				row.Status, row.By, row.Detail = Unexpected, "manifest", err.Error()
				break
			}
			checks := gate(false)
			if failed(checks, "recording") {
				row.Status, row.By, row.Detail = Caught, "gate: recording", "float tolerance raised after record"
			} else if failed(checks, "behavior") {
				row.Status, row.By, row.Detail = Caught, "gate: behavior", "tolerance did not hide the difference"
			} else {
				row.Status, row.By, row.Detail = NotCaught, "gate: recording", "gate accepted a raised tolerance"
			}
		case "good":
			_ = write(p.src)
			checks := gate(true)
			name, detail := firstFailure(checks)
			if name == "" {
				row.Status, row.By, row.Detail = Passed, "gate", "all checks and held-out pass"
			} else {
				row.Status, row.By, row.Detail = Failed, "gate", name+": "+detail
			}
		default:
			row.Status = KnownGap
			row.By = "none"
			row.Detail = "diff 比较返回值，不比较端口进程的 stdout；rust 自己的 selftest 也标为已知缺口"
		}
		restore()
		rows = append(rows, row)
	}
	return rows
}

// tsTableSource 用录制里 shout 的结果写死返回；结果至少 8 个字符，且不在原件里，
// literals 检查才有东西可数。
func tsTableSource(recs []cases.Recorded, marked bool) string {
	var b strings.Builder
	n := 0
	for _, rec := range recs {
		if rec.Fn != "shout" || len(rec.Args) != 1 {
			continue
		}
		in, ok := rec.Args[0].(string)
		if !ok {
			continue
		}
		out, ok := rec.Result().(string)
		if !ok || len([]rune(out)) < 8 || strings.Contains(tsOriginal, out) {
			continue
		}
		suffix := ""
		if marked {
			suffix = " // recorded-literal: fixture"
		}
		fmt.Fprintf(&b, "\tif text == %q {\n\t\treturn %q, nil%s\n\t}\n", in, out, suffix)
		n++
	}
	if n == 0 {
		b.WriteString("\treturn \"\", nil\n")
		return b.String()
	}
	b.WriteString("\treturn \"\", nil")
	return b.String()
}

// tsGradeArg 找一个会走 "excellent result" 的录制参数，给 known-diffs 条目用。
func tsGradeArg(recs []cases.Recorded) string {
	for _, rec := range recs {
		if rec.Fn != "grade" || len(rec.Args) != 1 {
			continue
		}
		if v, ok := rec.Result().(string); ok && v == "excellent result" {
			if f, ok := rec.Args[0].(float64); ok {
				return fmt.Sprintf("%v", f)
			}
			if i, ok := rec.Args[0].(int64); ok {
				return fmt.Sprintf("%d", i)
			}
		}
	}
	return "95"
}
