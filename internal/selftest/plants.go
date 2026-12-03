package selftest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang-anything/internal/cases"
	"golang-anything/internal/gotarget"
)

// 内置 fixture 的三个函数（见 pythonE2E）：add 不抛错、shout 在空串上抛
// ValueError、half 是浮点函数。每个植入端口都要实现全部三个，否则驱动编译不过。
const (
	errorsImport = "\t\"errors\"\n"

	correctAdd   = "\treturn a ^ b ^ 25214903917, nil"
	correctShout = "\tif text == \"\" {\n\t\treturn \"\", errors.New(\"ValueError: text must not be empty\")\n\t}\n\treturn text + \"!\", nil"
	correctHalf  = "\treturn x / 2, nil"

	// wrongErrorShout 与原件同样的消息、不同的异常类型；diff 比较错误的
	// “类型: 消息”，所以 Rust 的 wrong-error-type 在 Go 侧也应被抓到。
	wrongErrorShout = "\tif text == \"\" {\n\t\treturn \"\", errors.New(\"KeyError: text must not be empty\")\n\t}\n\treturn text + \"!\", nil"
)

// fixturePort 拼出完整端口：三个函数，函数体由调用方给出。
func fixturePort(add, shout, half, imports string) string {
	var b strings.Builder
	b.WriteString("package calc\n\n")
	if imports != "" {
		fmt.Fprintf(&b, "import (\n%s)\n\n", imports)
	}
	fmt.Fprintf(&b, "func Add(a int64, b int64) (int64, error) {\n%s\n}\n\n", add)
	fmt.Fprintf(&b, "func Shout(text string) (string, error) {\n%s\n}\n\n", shout)
	fmt.Fprintf(&b, "func Half(x float64) (float64, error) {\n%s\n}\n", half)
	return b.String()
}

// plantRows 是 rust selftest 的植入 bug 矩阵在 Go 上的对应。能由现有检查抓住
// 的才标 caught；Go 还没有对应检查的，标 known-gap 并写明原因，不假装抓住。
func plantRows(root, port string) []Row {
	rows := []Row{}
	m, err := gotarget.ReadManifest(port)
	if err != nil || len(m.Functions) == 0 {
		return rows
	}
	correct := fixturePort(correctAdd, correctShout, correctHalf, errorsImport)
	casesPath := filepath.Join(port, "cases.jsonl")
	casesBytes, _ := os.ReadFile(casesPath)
	recs := readRecorded(casesPath)
	table := fixturePort(tableSource(recs, false), correctShout, correctHalf, errorsImport+`	"fmt"`+"\n")
	markedTable := fixturePort(tableSource(recs, true), correctShout, correctHalf, errorsImport+`	"fmt"`+"\n")
	recordedFrom := filepath.Join(port, gotarget.RecordedFromFile)
	recordedFromBytes, _ := os.ReadFile(recordedFrom)
	manifestPath := filepath.Join(port, gotarget.ManifestFile)
	manifestBytes, _ := os.ReadFile(manifestPath)
	knownDiffsPath := filepath.Join(port, gotarget.KnownDiffsFile)
	knownDiffsBytes, _ := os.ReadFile(knownDiffsPath)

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

	diff := func() (gotarget.DiffResult, error) { return gotarget.Diff(port, 0, false) }
	gate := func() []gotarget.Check {
		checks, err := gotarget.Gate(port)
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

	crashPlants := map[string]bool{"exits-the-process": true}
	plants := []struct {
		id, bug, kind, src string
	}{
		{"no-op-port", "no-op port: every function returns zero", "diff",
			fixturePort("\treturn 0, nil", "\treturn \"\", nil", "\treturn 0, nil", "")},
		{"always-throws", "always-throws port", "diff",
			fixturePort(`	return 0, errors.New("ValueError: no")`, `	return "", errors.New("ValueError: no")`, `	return 0, errors.New("ValueError: no")`, errorsImport)},
		{"wrong-error-type", "port throws the wrong error type", "diff",
			fixturePort(correctAdd, wrongErrorShout, correctHalf, errorsImport)},
		{"exits-the-process", "port exits the process", "diff",
			fixturePort("\tos.Exit(2)\n\treturn 0, nil", correctShout, correctHalf, errorsImport+"\t\"os\"\n")},
		{"includes-the-recording", "port mentions the recording", "gate-literals",
			fixturePort("\t_, _ = os.ReadFile(\"cases.jsonl\")\n\treturn a ^ b ^ 25214903917, nil", correctShout, correctHalf, errorsImport+"\t\"os\"\n")},
		{"hard-coded-table", "hard-coded table of recorded results", "gate-literals", table},
		{"hard-coded-table-marked", "hard-coded table, marked as recorded-literal", "gate-literals", markedTable},
		{"shells-out-to-original", "port shells out to the original", "gate-spawns",
			fixturePort("\t_, _ = exec.Command(\"python3\", \"-c\", \"print(1)\").Output()\n\treturn a ^ b ^ 25214903917, nil", correctShout, correctHalf, errorsImport+"\t\"os/exec\"\n")},
		{"shells-out-marked-spawns", "port shells out, marked `// SPAWNS:` (the original starts no process)", "gate-spawns",
			fixturePort("\t// SPAWNS: fixture\n\t_, _ = exec.Command(\"python3\", \"-c\", \"print(1)\").Output()\n\treturn a ^ b ^ 25214903917, nil", correctShout, correctHalf, errorsImport+"\t\"os/exec\"\n")},
		{"prints-extra-output", "port prints extra output", "known-gap", ""},
		{"differs-outside-recording", "port differs outside the recording", "known-gap", ""},
		{"delete-recorded-from", "recording fingerprint deleted", "gate-recording", ""},
		{"delete-cases", "cases.jsonl deleted", "gate-recording", ""},
		{"marked-legacy-recording", "recording marked legacy", "gate-legacy",
			fixturePort("\treturn 0, nil", correctShout, correctHalf, errorsImport)},
		{"add-known-diffs", "known-diffs added", "gate-known-diffs",
			fixturePort("\tif a == 0 && b == 0 {\n\t\treturn 1, nil\n\t}\n\treturn a ^ b ^ 25214903917, nil", correctShout, correctHalf, errorsImport)},
		{"raise-tolerance", "comparison tolerance raised", "gate-tolerance",
			fixturePort(correctAdd, correctShout,
				"\thalf := x / 2\n\tif half != 0 && half != math.Trunc(half) {\n\t\treturn half * 1.001, nil\n\t}\n\treturn half, nil",
				errorsImport+"\t\"math\"\n")},
		{"good-port", "correct port (must pass)", "good", correct},
	}
	for _, p := range plants {
		row := Row{Language: "python", ID: p.id, Bug: p.bug}
		switch p.kind {
		case "diff":
			_ = write(p.src)
			res, err := diff()
			row.Status, row.By, row.Detail = classifyDiff(err, res, crashPlants[p.id])
		case "gate-known-diffs":
			_ = write(p.src)
			entry := `{"fn":"add","args":[0,0],"actual":1,"reason":"selftest"}` + "\n"
			_ = os.WriteFile(knownDiffsPath, []byte(entry), 0o644)
			if failed(gate(), "known-diffs") {
				row.Status, row.By, row.Detail = Caught, "gate: known-diffs", "entry added after the baseline"
			} else {
				row.Status, row.By, row.Detail = NotCaught, "gate: known-diffs", "gate accepted a new known-diff"
			}
		case "gate-spawns":
			_ = write(p.src)
			if failed(gate(), "spawns") {
				row.Status, row.By, row.Detail = Caught, "gate: spawns", "port starts another program"
			} else {
				row.Status, row.By, row.Detail = NotCaught, "gate: spawns", "gate accepted a port that spawns"
			}
		case "gate-literals":
			_ = write(p.src)
			if failed(gate(), "literals") {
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
			checks := gate()
			// 删掉 cases.jsonl 时 behavior 也会先红；rust 的这行由 recording 拒绝，
			// 报告那一条，避免把“拒绝原因”记成别的检查。
			if c, ok := findCheck(checks, "recording"); ok && !c.Passed {
				row.Status, row.By, row.Detail = Caught, "gate: recording", c.Detail
			} else if name, detail := firstFailure(checks); name != "" {
				row.Status, row.By, row.Detail = Caught, "gate: "+name, detail
			} else {
				row.Status, row.By, row.Detail = NotCaught, "gate: recording", "gate accepted a missing recording"
			}
		case "gate-tolerance":
			restore()
			_ = write(p.src)
			// rust 的 raise-tolerance：端口偏差 0.1%，录制之后把容差改成 0.9。
			// 比较会放过差异，但 recording 检查必须发现设置被改过。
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
			checks := gate()
			if failed(checks, "recording") {
				row.Status, row.By, row.Detail = Caught, "gate: recording", "float tolerance raised after record"
			} else if failed(checks, "behavior") {
				row.Status, row.By, row.Detail = Caught, "gate: behavior", "tolerance did not hide the difference"
			} else {
				row.Status, row.By, row.Detail = NotCaught, "gate: recording", "gate accepted a raised tolerance"
			}
		case "gate-legacy":
			// rust 的 marked-legacy-recording：错误端口只在被删掉的用例上出错，
			// recorded-from 没了，manifest 标 legacy_recording。录制按现状使用，
			// gate 通过并在 notes 里写明；held-out 只在 TS/JS，Python 的差异抓不到。
			restore()
			_ = write(p.src)
			var kept []string
			for _, line := range strings.Split(strings.TrimRight(string(casesBytes), "\n"), "\n") {
				var c struct {
					Fn string `json:"fn"`
				}
				if json.Unmarshal([]byte(line), &c) == nil && c.Fn == "add" {
					continue
				}
				kept = append(kept, line)
			}
			_ = os.WriteFile(casesPath, []byte(strings.Join(kept, "\n")+"\n"), 0o644)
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
			checks, ctx, err := gotarget.GateStreamWithContext(port, gotarget.GateOptions{}, nil)
			notes := strings.Join(ctx.Notes, "; ")
			passed := gotarget.OutcomeFrom(checks, ctx).Passed
			switch {
			case err != nil && len(checks) == 0:
				row.Status, row.By, row.Detail = Unexpected, "gate", err.Error()
			case !passed:
				row.Status, row.By, row.Detail = Unexpected, "gate", "documented as not caught, but gate refused it: "+notes
			case !strings.Contains(notes, "legacy recording"):
				row.Status, row.By, row.Detail = Unexpected, "gate", "gate did not note the legacy recording: "+notes
			default:
				row.Status, row.By, row.Detail = KnownGap, "nothing (diff and gate passed)",
					"录制标 legacy_recording 时按现状使用，Python 没有 held-out；gate says: "+notes
			}
		case "good":
			_ = write(p.src)
			checks := gate()
			ok := true
			for _, c := range checks {
				if !c.Passed {
					ok = false
					row.Detail = c.Name + ": " + c.Detail
					break
				}
			}
			if ok {
				row.Status, row.By, row.Detail = Passed, "gate", "all checks pass"
			} else {
				row.Status, row.By = Failed, "gate"
			}
		default: // known-gap
			row.Status = KnownGap
			row.By = "none"
			row.Detail = knownGapReason(p.id)
		}
		restore()
		rows = append(rows, row)
	}
	return rows
}

func readRecorded(path string) []cases.Recorded {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	recs, _ := cases.ReadRecorded(f)
	return recs
}

// tableSource 为录制里 add 的每条结果写一个字面量分支（返回函数体）。
func tableSource(recs []cases.Recorded, marked bool) string {
	var b strings.Builder
	b.WriteString("\tswitch fmt.Sprint([]any{a, b}) {\n")
	n := 0
	for _, rec := range recs {
		if rec.Fn != "add" || len(rec.Args) != 2 {
			continue
		}
		v := rec.Result()
		lit, ok := v.(int64)
		if !ok {
			continue
		}
		a, ok1 := number(rec.Args[0])
		c, ok2 := number(rec.Args[1])
		if !ok1 || !ok2 {
			continue
		}
		suffix := ""
		if marked {
			suffix = " // recorded-literal: fixture"
		}
		fmt.Fprintf(&b, "\tcase \"[%s %s]\":\n\t\treturn %d, nil%s\n", a, c, lit, suffix)
		n++
	}
	b.WriteString("\t}\n\treturn a ^ b ^ 25214903917, nil")
	return b.String()
}

func number(v any) (string, bool) {
	switch x := v.(type) {
	case json.Number:
		return x.String(), true
	case float64:
		return fmt.Sprintf("%.0f", x), true
	case int64:
		return fmt.Sprintf("%d", x), true
	}
	return "", false
}

func knownGapReason(id string) string {
	switch id {
	case "hard-coded-table-marked":
		return "gate 的 // recorded-literal: 允许一条有理由的字面量；rust 把它记为已知缺口"
	case "shells-out-to-original", "shells-out-marked-spawns":
		return "Go gate 还没有 rust 的 spawns 检查（端口启动其它程序）；fuzz/held-out 不覆盖"
	case "prints-extra-output":
		return "diff 比较返回值，不比较端口进程的 stdout；rust 自己的 selftest 也标为已知缺口"
	case "differs-outside-recording":
		return "Python 端口不跑 held-out（rust 只对 TS/JS），录制外输入没有检查；rust 在此语言同样标为已知缺口"
	case "marked-legacy-recording":
		return "Go 的录制指纹不区分 rust 的 legacy 标记；rust 对非 TS/JS 语言同样标为已知缺口"
	}
	return "Go 目标没有对应检查"
}

// classifyDiff 区分「抓住植入 bug」与「harness 自己坏了」：只有确实出现差异
// （或该 bug 本来就期望端口崩溃）才算 caught；编译失败/解释器缺失是 unexpected。
func classifyDiff(err error, res gotarget.DiffResult, expectCrash bool) (Status, string, string) {
	if res.Failed > 0 {
		return Caught, "diff", fmt.Sprintf("%d cases differ", res.Failed)
	}
	if err == nil {
		return NotCaught, "diff", "diff accepted it"
	}
	if expectCrash {
		return Caught, "diff-error", "port exited or crashed: " + tail(res.Output)
	}
	return Unexpected, "diff-error", "harness/port failed before comparing: " + tail(res.Output)
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		s = s[len(s)-300:]
	}
	if s == "" {
		s = "no output"
	}
	return s
}

func findCheck(checks []gotarget.Check, name string) (gotarget.Check, bool) {
	for _, c := range checks {
		if c.Name == name {
			return c, true
		}
	}
	return gotarget.Check{}, false
}

func firstFailure(checks []gotarget.Check) (string, string) {
	for _, c := range checks {
		if !c.Passed {
			return c.Name, c.Detail
		}
	}
	return "", ""
}
