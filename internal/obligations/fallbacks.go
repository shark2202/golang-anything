package obligations

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	apppkg "golang-anything/internal/app"
)

// FallbacksSchema 是 fallbacks 报告的格式。
const FallbacksSchema = "golang-anything/fallbacks@1"

// JournalEntry 是前门写的一行回退记录。
type JournalEntry struct {
	V      int      `json:"v"`
	Kind   string   `json:"kind"`
	Args   []string `json:"args,omitempty"`
	Method string   `json:"method,omitempty"`
	Path   string   `json:"path,omitempty"`
	Status *int     `json:"status,omitempty"`
	Bytes  int      `json:"bytes,omitempty"`
	FNV    string   `json:"fnv,omitempty"`
	Lossy  bool     `json:"lossy,omitempty"`
}

// FallbackEntry 是排序后的一条回退。
type FallbackEntry struct {
	ID             string   `json:"id"`
	Kind           string   `json:"kind"`
	Summary        string   `json:"summary"`
	Status         *int     `json:"status,omitempty"`
	Served         bool     `json:"served"`
	Classification string   `json:"classification"`
	Reason         string   `json:"reason,omitempty"`
	Args           []string `json:"args,omitempty"`
	Method         string   `json:"method,omitempty"`
	Path           string   `json:"path,omitempty"`
	Bytes          int      `json:"bytes,omitempty"`
	FNV            string   `json:"fnv,omitempty"`
}

// FallbacksReport 是 obligations fallbacks 的结果。
type FallbacksReport struct {
	Schema  string          `json:"schema"`
	Entries []FallbackEntry `json:"entries"`
	Counts  map[string]int  `json:"counts"`
}

// ReadJournals reads journal files strictly; a bad line refuses the whole run.
func ReadJournals(paths []string) ([]JournalEntry, error) {
	var out []JournalEntry
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		line := 0
		for sc.Scan() {
			line++
			text := strings.TrimSpace(sc.Text())
			if text == "" {
				continue
			}
			var entry JournalEntry
			dec := json.NewDecoder(strings.NewReader(text))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&entry); err != nil {
				f.Close()
				return nil, fmt.Errorf("%s:%d: %w", path, line, err)
			}
			if entry.V != 1 || (entry.Kind != "cli" && entry.Kind != "http" && entry.Kind != "skipped" && entry.Kind != "truncated") {
				f.Close()
				return nil, fmt.Errorf("%s:%d: 未知 journal 行", path, line)
			}
			out = append(out, entry)
		}
		err = sc.Err()
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RunFallbacks reads journals, classifies each distinct entry and optionally
// stores the outside ones or writes app record inputs.
func RunFallbacks(journals []string, root string, write bool, inputs string) (FallbacksReport, error) {
	report := FallbacksReport{Schema: FallbacksSchema, Entries: []FallbackEntry{}, Counts: map[string]int{}}
	entries, err := ReadJournals(journals)
	if err != nil {
		return report, err
	}
	ledger, err := Build(root, "")
	if err != nil {
		return report, err
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		return report, err
	}
	dec, err := LoadDecisions(root)
	if err != nil {
		return report, err
	}
	cases, _ := apppkg.ReadCases(root)
	httpCases := readHTTPRoutes(root)
	seen := map[string]bool{}
	for _, entry := range entries {
		classified := classifyFallback(entry, ledger, dec, cases, httpCases)
		if seen[classified.ID] {
			continue
		}
		seen[classified.ID] = true
		report.Entries = append(report.Entries, classified)
		report.Counts[classified.Classification]++
	}
	sort.Slice(report.Entries, func(i, j int) bool { return report.Entries[i].ID < report.Entries[j].ID })
	if write {
		if err := writeStoredFallbacks(root, report.Entries); err != nil {
			return report, err
		}
	}
	if inputs != "" {
		if err := writeFallbackInputs(inputs, report.Entries); err != nil {
			return report, err
		}
	}
	_ = ev
	return report, nil
}

type httpRoute struct {
	Name   string
	Method string
	Path   string
}

func readHTTPRoutes(root string) []httpRoute {
	b, err := os.ReadFile(filepath.Join(apppkg.CasesPath(root), "http", "cases.jsonl"))
	if err != nil {
		return nil
	}
	var out []httpRoute
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var c httpCase
		if json.Unmarshal([]byte(line), &c) != nil {
			continue
		}
		method := c.Request.Method
		if method == "" {
			method = "GET"
		}
		out = append(out, httpRoute{Name: c.Name, Method: method, Path: c.Request.Path})
	}
	return out
}

func classifyFallback(entry JournalEntry, ledger Ledger, dec Decisions, cases []apppkg.Case, httpCases []httpRoute) FallbackEntry {
	out := FallbackEntry{Kind: entry.Kind, Status: entry.Status, Args: entry.Args, Method: entry.Method, Path: entry.Path, Bytes: entry.Bytes, FNV: entry.FNV}
	out.ID = fallbackID(entry)
	switch {
	case entry.Kind == "skipped" || entry.Kind == "truncated":
		out.Classification = "unreadable"
		out.Reason = fmt.Sprintf("journal 行太长或文件已满（%d 字节）", entry.Bytes)
		out.Summary = "(unreadable)"
		return out
	case entry.Kind == "cli":
		out.Summary = strings.Join(entry.Args, " ")
		out.Served = entry.Status != nil && *entry.Status == 0
	case entry.Kind == "http":
		out.Summary = entry.Method + " " + entry.Path
		out.Served = entry.Status != nil && *entry.Status >= 200 && *entry.Status < 300
	}
	if !out.Served {
		out.Classification = "refused"
		out.Reason = "original 没有成功服务这条回退"
		return out
	}
	if dec.Waived(out.ID) || dec.Bound(out.ID) {
		out.Classification = "explained"
		out.Reason = "已由人 waive/bind"
		return out
	}
	if entry.Kind == "cli" {
		for _, c := range cases {
			if stringSlicesEqual(c.Args, entry.Args) {
				out.Classification = "recorded"
				out.Reason = "已有录制用例：" + c.Name
				return out
			}
		}
		if why := registryCLI(ledger, entry.Args); why != "" {
			out.Classification = "registry"
			out.Reason = why
			return out
		}
	} else {
		for _, c := range httpCases {
			if c.Method == entry.Method && c.Path == entry.Path {
				out.Classification = "recorded"
				out.Reason = "已有录制用例：" + c.Name
				return out
			}
		}
		for _, o := range ledger.Obligations {
			if o.Family != FamilyRoute {
				continue
			}
			method, path := splitRoute(o.Name)
			if (method == entry.Method || method == "ANY" || method == "ALL") && routeMatches(path, entry.Path) {
				out.Classification = "registry"
				out.Reason = "义务账本：" + o.ID
				return out
			}
		}
	}
	out.Classification = "outside"
	out.Reason = "没有录制用例、义务账本或 waive/bind 解释它"
	return out
}

func registryCLI(ledger Ledger, args []string) string {
	if len(args) == 0 {
		return ""
	}
	commands := map[string]bool{}
	flags := map[string]bool{}
	for _, o := range ledger.Obligations {
		switch o.Family {
		case FamilyCommand:
			commands[o.Name] = true
		case FamilyFlag:
			flags[o.Name] = true
		}
	}
	if !commands[args[0]] {
		return ""
	}
	seenFlag := false
	for _, arg := range args[1:] {
		if strings.HasPrefix(arg, "--") {
			name, _, _ := strings.Cut(arg[2:], "=")
			if !flags[name] {
				return ""
			}
			seenFlag = true
		} else if strings.HasPrefix(arg, "-") && len(arg) == 2 {
			if !flags[string(arg[1])] {
				return ""
			}
			seenFlag = true
		}
	}
	if seenFlag {
		return "命令和 flag 都在义务账本里"
	}
	return "命令在义务账本里"
}

func fallbackID(entry JournalEntry) string {
	canonical := entry.Kind + "\x00"
	switch entry.Kind {
	case "cli":
		canonical += strings.Join(entry.Args, "\x00")
	case "http":
		canonical += entry.Method + "\x00" + entry.Path
	case "skipped", "truncated":
		canonical += fmt.Sprintf("%d\x00%s", entry.Bytes, entry.FNV)
	}
	return "fallback:" + entry.Kind + "#" + fnv16([]byte(canonical))
}

func fnv16(data []byte) string {
	var h uint64 = 0xcbf29ce484222325
	for _, b := range data {
		h ^= uint64(b)
		h *= 0x100000001b3
	}
	return fmt.Sprintf("%016x", h)
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func writeStoredFallbacks(root string, entries []FallbackEntry) error {
	path := filepath.Join(root, filepath.FromSlash(FallbacksFile))
	if err := checkInside(root, path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var lines []string
	for _, e := range entries {
		if e.Classification != "outside" && e.Classification != "unreadable" {
			continue
		}
		entry := JournalEntry{V: 1, Kind: e.Kind, Args: e.Args, Method: e.Method, Path: e.Path, Status: e.Status, Bytes: e.Bytes, FNV: e.FNV}
		b, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		lines = append(lines, string(b))
	}
	sort.Strings(lines)
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func writeFallbackInputs(path string, entries []FallbackEntry) error {
	var b strings.Builder
	for _, e := range entries {
		if e.Classification == "recorded" || e.Classification == "refused" {
			continue
		}
		name := "fallback-" + strings.TrimPrefix(e.ID, "fallback:"+e.Kind+"#")
		var line map[string]any
		if e.Kind == "http" {
			line = map[string]any{"name": name, "method": e.Method, "path": e.Path}
		} else {
			line = map[string]any{"name": name, "args": e.Args}
		}
		data, err := json.Marshal(line)
		if err != nil {
			return err
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(b.String())
	return err
}

// StoredFallbacks reads go/obligations-fallbacks.jsonl.
func StoredFallbacks(root string) ([]JournalEntry, error) {
	path := filepath.Join(root, filepath.FromSlash(FallbacksFile))
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, nil
	}
	return ReadJournals([]string{path})
}
