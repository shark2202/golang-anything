package gotarget

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"golang-anything/internal/cases"
	"golang-anything/internal/model"
)

// RecordedFromFile 保存原始程序指纹、录制用例哈希和覆盖。
const RecordedFromFile = "recorded-from.json"

// KnownDiffsFile 列出端口被允许与原始程序不同的录制用例。
const KnownDiffsFile = "known-diffs.jsonl"

// HistoryFile 保存 port.go 每次变化后的回放结果。
const HistoryFile = "diff-history.jsonl"

// StallAfter 是连续多少次修改端口没有多匹配任何用例就视为停滞。
const StallAfter = 3

// Trend 是端口最近几次修改的通过数。
type Trend struct {
	Passed  []int `json:"passed"`
	Total   int   `json:"total"`
	Stalled bool  `json:"stalled"`
}

// KnownDiff 是一条允许的差异：端口对给定参数给出的结果和原因。
type KnownDiff struct {
	Fn     string `json:"fn"`
	Args   []any  `json:"args"`
	Actual any    `json:"actual"`
	Reason string `json:"reason"`
}

func writeRecordedFrom(portDir string, rf model.RecordedFrom) error {
	b, err := json.MarshalIndent(rf, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(portDir, RecordedFromFile), append(b, '\n'), 0o644)
}

// SaveFingerprint 把原始程序指纹、录制用例哈希、覆盖和已有录制设置写入
// recorded-from.json。
func SaveFingerprint(portDir string, m model.Manifest, coverage *model.Coverage) error {
	rf, _ := readRecordedFrom(portDir)
	rf.Schema = "golang-anything/recorded-from@1"
	rf.Lang = m.Lang
	rf.Unit = m.Unit
	if rf.RecordedAt == "" {
		rf.RecordedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if hash, err := SourceHash(m); err == nil {
		rf.SourceHash = hash
	}
	casesPath := filepath.Join(portDir, "cases.jsonl")
	if hash, count, err := CasesHash(casesPath, 0); err == nil {
		rf.CasesHash = hash
		rf.Cases = count
	}
	rf.Coverage = coverage
	return writeRecordedFrom(portDir, rf)
}

// SavedCoverage 返回 record 保存的覆盖；没有时返回 nil。
func SavedCoverage(portDir string) *model.Coverage {
	rf, err := readRecordedFrom(portDir)
	if err != nil {
		return nil
	}
	return rf.Coverage
}

// CoverageLine 是一行给人看的覆盖摘要；没有覆盖或总行数为 0 时返回空串。
func CoverageLine(c *model.Coverage) string {
	if c == nil || c.Lines == 0 {
		return ""
	}
	files := make([]model.CoverageFile, 0, len(c.Files))
	for _, f := range c.Files {
		if f.Missed != "" {
			files = append(files, f)
		}
	}
	sort.SliceStable(files, func(i, j int) bool {
		return files[i].Lines-files[i].Reached > files[j].Lines-files[j].Reached
	})
	var missed []string
	for i, f := range files {
		if i >= 4 {
			break
		}
		missed = append(missed, f.File+": "+f.Missed)
	}
	if len(files) > 4 {
		missed = append(missed, fmt.Sprintf("另有 %d 个文件，见 %s", len(files)-4, RecordedFromFile))
	}
	line := fmt.Sprintf("录制用例跑过原始程序的 %d/%d 行（%s）", c.Reached, c.Lines, percent(c.Reached, c.Lines))
	if len(missed) > 0 {
		line += "；从未运行：" + strings.Join(missed, "; ") + "（添加能到达它们的输入，例如 record --from-tests）"
	}
	return line
}

func percent(reached, lines int) string {
	if reached >= lines {
		return "100%"
	}
	if lines <= 0 {
		return "100%"
	}
	return fmt.Sprintf("%d%%", reached*100/lines)
}

// Stale 说明录制是否已经不再描述原始程序；没有变化或没有指纹时返回空串。
func Stale(portDir string, m model.Manifest) string {
	rf, err := readRecordedFrom(portDir)
	if err != nil || rf.SourceHash == "" {
		return ""
	}
	now, err := SourceHash(m)
	if err != nil || now == rf.SourceHash {
		return ""
	}
	return fmt.Sprintf("%s 在录制后发生变化：重新运行 record，让端口对照原始程序现在的行为", m.Unit)
}

// LastDiff 返回上一次记录在案的回放通过数。
func LastDiff(portDir string) (int, int, bool) {
	text, err := os.ReadFile(filepath.Join(portDir, WorkDir, HistoryFile))
	if err != nil {
		return 0, 0, false
	}
	lines := strings.Split(strings.TrimRight(string(text), "\n"), "\n")
	if len(lines) == 0 || lines[len(lines)-1] == "" {
		return 0, 0, false
	}
	var last struct {
		Passed int `json:"passed"`
		Total  int `json:"total"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		return 0, 0, false
	}
	return last.Passed, last.Total, true
}

// Track 在 port.go 变化时记录这次回放，并返回最近的趋势。
func Track(portDir string, passed, total int) *Trend {
	port, err := os.ReadFile(filepath.Join(portDir, "port.go"))
	if err != nil {
		return nil
	}
	portHash := fmt.Sprintf("%016x", fnv64(string(port)))
	path := filepath.Join(portDir, WorkDir, HistoryFile)
	var runs []struct {
		Port   string `json:"port"`
		Passed int    `json:"passed"`
		Total  int    `json:"total"`
	}
	if text, err := os.ReadFile(path); err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(text)))
		sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
		for sc.Scan() {
			var run struct {
				Port   string `json:"port"`
				Passed int    `json:"passed"`
				Total  int    `json:"total"`
			}
			if json.Unmarshal(sc.Bytes(), &run) == nil && run.Total == total {
				runs = append(runs, run)
			}
		}
	}
	if n := len(runs); n > 0 && runs[n-1].Port == portHash {
		runs[n-1].Passed = passed
	} else {
		runs = append(runs, struct {
			Port   string `json:"port"`
			Passed int    `json:"passed"`
			Total  int    `json:"total"`
		}{portHash, passed, total})
	}
	if len(runs) > 10 {
		runs = runs[len(runs)-10:]
	}
	var b strings.Builder
	for _, run := range runs {
		line, _ := json.Marshal(run)
		b.Write(line)
		b.WriteByte('\n')
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(b.String()), 0o644)
	passedList := make([]int, len(runs))
	for i, run := range runs {
		passedList[i] = run.Passed
	}
	return trend(passedList, total)
}

func trend(passed []int, total int) *Trend {
	n := len(passed)
	stalled := false
	if n > StallAfter && passed[n-1] < total {
		best := 0
		for _, p := range passed[:n-StallAfter] {
			if p > best {
				best = p
			}
		}
		stalled = true
		for _, p := range passed[n-StallAfter:] {
			if p > best {
				stalled = false
				break
			}
		}
	}
	return &Trend{Passed: passed, Total: total, Stalled: stalled}
}

// NodeCoverage 读取 Node 写到 dir 的 V8 覆盖（NODE_V8_COVERAGE），返回单元
// 文件的行覆盖。被 Node 转译过的文件（有 source map）跳过，因为偏移指向转译文本。
func NodeCoverage(dir string, m model.Manifest) *model.Coverage {
	if dir == "" {
		return nil
	}
	root := m.Root
	if root == "" {
		root = m.SourceRoot
	}
	unit := filepath.Join(root, filepath.FromSlash(m.Unit))
	text, err := os.ReadFile(unit)
	if err != nil {
		return nil
	}
	type v8Range struct {
		StartOffset int `json:"startOffset"`
		EndOffset   int `json:"endOffset"`
		Count       int `json:"count"`
	}
	type v8Function struct {
		Ranges []v8Range `json:"ranges"`
	}
	type v8Script struct {
		URL       string       `json:"url"`
		Functions []v8Function `json:"functions"`
	}
	type v8Report struct {
		Result         []v8Script                 `json:"result"`
		SourceMapCache map[string]json.RawMessage `json:"source-map-cache"`
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var reports []v8Report
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var report v8Report
		if json.Unmarshal(b, &report) == nil {
			reports = append(reports, report)
		}
	}
	if len(reports) == 0 {
		return nil
	}
	abs, err := filepath.Abs(unit)
	if err != nil {
		return nil
	}
	units := len(utf16.Encode([]rune(string(text))))
	ran := make([]bool, units)
	seen := false
	for _, report := range reports {
		transformed := false
		for key := range report.SourceMapCache {
			if sameCoverageFile(key, abs) {
				transformed = true
				break
			}
		}
		if transformed {
			continue
		}
		for _, script := range report.Result {
			if !sameCoverageFile(script.URL, abs) {
				continue
			}
			seen = true
			counts := make([]int, units)
			for _, fn := range script.Functions {
				for _, r := range fn.Ranges {
					start, end := r.StartOffset, r.EndOffset
					if start < 0 {
						start = 0
					}
					if end > units {
						end = units
					}
					if start < end {
						for i := start; i < end; i++ {
							counts[i] = r.Count
						}
					}
				}
			}
			for i := range ran {
				ran[i] = ran[i] || counts[i] > 0
			}
		}
	}
	if !seen {
		return nil
	}
	var codeLines []struct {
		line int
		hit  bool
	}
	line := 1
	code, hit := false, false
	at := 0
	for _, r := range string(text) {
		if r == '\n' {
			if code {
				codeLines = append(codeLines, struct {
					line int
					hit  bool
				}{line, hit})
			}
			line++
			code, hit = false, false
		} else if !unicode.IsSpace(r) {
			code = true
			if at < len(ran) && ran[at] {
				hit = true
			}
		}
		if r > 0xFFFF {
			at += 2
		} else {
			at++
		}
	}
	if code {
		codeLines = append(codeLines, struct {
			line int
			hit  bool
		}{line, hit})
	}
	reached := 0
	var missed []int
	for _, l := range codeLines {
		if l.hit {
			reached++
		} else {
			missed = append(missed, l.line)
		}
	}
	label := strings.TrimPrefix(filepath.ToSlash(unit), filepath.ToSlash(root)+"/")
	cov := &model.Coverage{
		Lines:   len(codeLines),
		Reached: reached,
		Files: []model.CoverageFile{{
			File: label, Lines: len(codeLines), Reached: reached, Missed: lineSpans(missed),
		}},
	}
	return cov
}

// PythonCoverage 读取 Python 驱动写出的 python-*.json：每个文件的可执行行与
// 到达行取并集。
func PythonCoverage(dir string, m model.Manifest) *model.Coverage {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	root := m.Root
	if root == "" {
		root = m.SourceRoot
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	type reportFile struct {
		Lines   []int `json:"lines"`
		Reached []int `json:"reached"`
	}
	files := map[string]*reportFile{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "python-") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var report map[string]reportFile
		if json.Unmarshal(b, &report) != nil {
			continue
		}
		for path, data := range report {
			f := files[path]
			if f == nil {
				f = &reportFile{}
				files[path] = f
			}
			f.Lines = append(f.Lines, data.Lines...)
			f.Reached = append(f.Reached, data.Reached...)
		}
	}
	if len(files) == 0 {
		return nil
	}
	cov := &model.Coverage{Files: []model.CoverageFile{}}
	for path, data := range files {
		lines := uniqueInts(data.Lines)
		reached := uniqueInts(data.Reached)
		inLines := map[int]bool{}
		for _, n := range lines {
			inLines[n] = true
		}
		var hit []int
		for _, n := range reached {
			if inLines[n] {
				hit = append(hit, n)
			}
		}
		var missed []int
		hitSet := map[int]bool{}
		for _, n := range hit {
			hitSet[n] = true
		}
		for _, n := range lines {
			if !hitSet[n] {
				missed = append(missed, n)
			}
		}
		label := path
		if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
			label = filepath.ToSlash(rel)
		}
		cov.Lines += len(lines)
		cov.Reached += len(hit)
		cov.Files = append(cov.Files, model.CoverageFile{
			File: label, Lines: len(lines), Reached: len(hit), Missed: lineSpans(missed),
		})
	}
	sort.Slice(cov.Files, func(i, j int) bool { return cov.Files[i].File < cov.Files[j].File })
	return cov
}

func uniqueInts(in []int) []int {
	seen := map[int]bool{}
	out := make([]int, 0, len(in))
	for _, n := range in {
		if n > 0 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

func sameCoverageFile(rawURL, abs string) bool {
	if !strings.HasPrefix(rawURL, "file://") {
		return false
	}
	p, err := url.PathUnescape(strings.TrimPrefix(rawURL, "file://"))
	if err != nil {
		return false
	}
	a, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(abs)
}

func lineSpans(lines []int) string {
	var spans []string
	for i := 0; i < len(lines); {
		start := lines[i]
		end := start
		j := i + 1
		for j < len(lines) && lines[j] == end+1 {
			end = lines[j]
			j++
		}
		if start == end {
			spans = append(spans, fmt.Sprintf("%d", start))
		} else {
			spans = append(spans, fmt.Sprintf("%d-%d", start, end))
		}
		i = j
	}
	return strings.Join(spans, ", ")
}

// KnownDiffs 读取 known-diffs.jsonl。每条都要有 fn、args、actual 和非空的 reason。
func KnownDiffs(portDir string) ([]KnownDiff, error) {
	path := filepath.Join(portDir, KnownDiffsFile)
	text, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var entries []KnownDiff
	for i, raw := range strings.Split(string(text), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		var entry map[string]any
		dec := json.NewDecoder(strings.NewReader(line))
		dec.UseNumber()
		if err := dec.Decode(&entry); err != nil {
			return nil, fmt.Errorf("%s:%d：不是 JSON：%w", path, i+1, err)
		}
		for _, key := range []string{"fn", "args", "actual"} {
			if _, ok := entry[key]; !ok {
				return nil, fmt.Errorf("%s:%d：缺少 `%s`", path, i+1, key)
			}
		}
		reason, _ := entry["reason"].(string)
		if strings.TrimSpace(reason) == "" {
			return nil, fmt.Errorf("%s:%d：缺少 `reason`：说明端口为什么在这里不同", path, i+1)
		}
		fn, _ := entry["fn"].(string)
		args, _ := cases.Normalize(entry["args"]).([]any)
		entries = append(entries, KnownDiff{
			Fn: fn, Args: args, Actual: cases.Normalize(entry["actual"]), Reason: reason,
		})
	}
	return entries, nil
}

// ApplyKnown 把端口结果与条目完全一致的差异计为通过，并记录不再发生的条目。
// 只匹配完全相同的 actual：另一个错误结果仍然失败。
func ApplyKnown(outcome *DiffOutcome, entries []KnownDiff) {
	if len(entries) == 0 {
		return
	}
	used := make([]bool, len(entries))
	kept := outcome.Mismatches[:0]
	for _, m := range outcome.Mismatches {
		hit := -1
		for i, e := range entries {
			if e.Fn == m.Fn && equalValue(e.Args, m.Args) && equalValue(e.Actual, m.Actual) {
				hit = i
				break
			}
		}
		if hit >= 0 {
			used[hit] = true
			outcome.Accepted++
			continue
		}
		kept = append(kept, m)
	}
	outcome.Mismatches = kept
	outcome.Failed = len(kept)
	outcome.Passed += outcome.Accepted
	if outcome.Passed+outcome.Failed+outcome.Skipped > outcome.Total {
		outcome.Passed = outcome.Total - outcome.Failed - outcome.Skipped
	}
	for i, e := range entries {
		if !used[i] {
			outcome.StaleKnown = append(outcome.StaleKnown, KnownDiff{Fn: e.Fn, Args: e.Args, Reason: e.Reason})
		}
	}
}
