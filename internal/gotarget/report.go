package gotarget

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// PortReport 是一个端口的可读报告。
type PortReport struct {
	Schema      string     `json:"schema"`
	Port        string     `json:"port"`
	Lang        model.Lang `json:"lang"`
	Unit        string     `json:"unit"`
	Package     string     `json:"package"`
	SourceLines int        `json:"sourceLines"`
	Functions   int        `json:"functions"`
	Kept        int        `json:"kept"`
	Cases       int        `json:"cases"`
	Fallback    int        `json:"fallback"`
	RecordedAt  string     `json:"recordedAt,omitempty"`
	Coverage    string     `json:"coverage,omitempty"`
	Machine     string     `json:"machine"`
	Bench       []BenchRow `json:"bench,omitempty"`
	Speedup     float64    `json:"speedup,omitempty"`
	Diff        *DiffJSON  `json:"diff,omitempty"`
	Markdown    string     `json:"markdown"`
	SVG         string     `json:"svg,omitempty"`
	Path        string     `json:"path"`
	SVGPath     string     `json:"svgPath"`
	GeneratedAt string     `json:"generatedAt"`
}

// ReportOptions 控制 report 是否回放、是否计时，以及运行 TS/JS 原程序时
// 传给 Node 的解析参数。MinMs 为 0 时不运行 bench。
type ReportOptions struct {
	RunDiff     bool
	Out         string
	MinMs       int
	ResolveFrom string
	NodeArgs    []string
}

// FallbackRate 是原始程序回答的用例占比（端口没有该函数的用例）。
func (r PortReport) FallbackRate() float64 {
	if r.Cases == 0 {
		return 0
	}
	return float64(r.Fallback) / float64(r.Cases)
}

// Machine 是 CPU 名称、核数和操作系统；bench 数字必须和它一起发布。
func Machine() string {
	name := ""
	switch runtime.GOOS {
	case "darwin":
		if out, err := proc.Run(exec.Command("sysctl", "-n", "machdep.cpu.brand_string"), 5*time.Second); err == nil {
			name = strings.TrimSpace(out)
		}
	case "linux":
		if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(line, "model name") {
					if _, value, ok := strings.Cut(line, ":"); ok {
						name = strings.TrimSpace(value)
						break
					}
				}
			}
		}
	}
	if name == "" {
		name = runtime.GOARCH
	}
	osName := runtime.GOOS
	switch runtime.GOOS {
	case "darwin":
		osName = "macOS"
	case "linux":
		osName = "Linux"
	case "windows":
		osName = "Windows"
	}
	return fmt.Sprintf("%s, %d cores, %s", name, runtime.NumCPU(), osName)
}

func fallbackCases(portDir string, m model.Manifest) int {
	provided := map[string]bool{}
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); ok {
			provided[fn.Name] = true
		}
	}
	recs, err := readRecorded(filepath.Join(portDir, "cases.jsonl"))
	if err != nil {
		return 0
	}
	n := 0
	for _, rec := range recs {
		if !provided[rec.Fn] {
			n++
		}
	}
	return n
}

// BuildReport 读取端口并可选回放，写出 PORT_REPORT.md。它不运行 bench；
// CLI 的 report 命令使用 BuildReportWith 并传入 --min-ms。
func BuildReport(portDir string, runDiff bool, out string) (PortReport, error) {
	return BuildReportWith(portDir, ReportOptions{RunDiff: runDiff, Out: out})
}

// BuildReportWith 在 BuildReport 的基础上可运行 bench；MinMs 大于 0 时
// 用同一份 cases.jsonl 给原程序和 Go 端口计时，并把 ResolveFrom/NodeArgs
// 传给 TS/JS 原程序。
func BuildReportWith(portDir string, opts ReportOptions) (PortReport, error) {
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return PortReport{}, err
	}
	if opts.MinMs <= 0 && (opts.ResolveFrom != "" || len(opts.NodeArgs) > 0) {
		return PortReport{}, fmt.Errorf("--resolve-from/--node-arg 需要运行原程序计时；请同时给出正数 --min-ms")
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return PortReport{}, err
	}
	report := PortReport{
		Schema: "golang-anything/report@1", Port: portDir, Lang: m.Lang, Unit: m.Unit,
		Package: m.Package, SourceLines: m.SourceLines, Functions: len(m.Functions), Kept: len(m.Kept),
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Machine:     Machine(),
	}
	if rf, err := readRecordedFrom(portDir); err == nil {
		report.Cases = rf.Cases
		report.RecordedAt = rf.RecordedAt
	}
	report.Fallback = fallbackCases(portDir, m)
	if coverage := SavedCoverage(portDir); coverage != nil {
		report.Coverage = CoverageLine(coverage)
	}
	if opts.RunDiff {
		d, err := DiffWith(portDir, 0, false, m.ErrorMessages)
		if err != nil {
			return report, err
		}
		dj := d.JSON()
		report.Diff = &dj
	}
	if opts.MinMs > 0 {
		bench, err := Bench(portDir, opts.MinMs, BenchOptions{
			Timeout: 10 * time.Minute, ResolveFrom: opts.ResolveFrom, NodeArgs: opts.NodeArgs,
		})
		if err != nil {
			return report, err
		}
		report.Bench = bench.Rows
		report.Speedup = geometricSpeedup(bench.Rows)
	}
	var b strings.Builder
	b.WriteString("# Port report\n\n")
	fmt.Fprintf(&b, "- Source: `%s`\n", m.Unit)
	fmt.Fprintf(&b, "- Language: `%s`\n", m.Lang)
	fmt.Fprintf(&b, "- Package: `%s`\n", m.Package)
	fmt.Fprintf(&b, "- Source lines: %d\n", m.SourceLines)
	fmt.Fprintf(&b, "- Functions: %d; kept: %d\n", len(m.Functions), len(m.Kept))
	fmt.Fprintf(&b, "- Cases: %d; recorded: %s\n", report.Cases, report.RecordedAt)
	fmt.Fprintf(&b, "- Machine: %s\n", report.Machine)
	if report.Fallback > 0 {
		fmt.Fprintf(&b, "- Fallback: %d cases (%.0f%%) answered by the original\n", report.Fallback, report.FallbackRate()*100)
	}
	if report.Coverage != "" {
		fmt.Fprintf(&b, "- Coverage: %s\n", report.Coverage)
	}
	if report.Diff != nil {
		fmt.Fprintf(&b, "- Diff: **%d/%d** match\n", report.Diff.Passed, report.Diff.Total)
	}
	if len(report.Bench) > 0 {
		fmt.Fprintf(&b, "- Speedup: **%.2fx** (geometric mean over %d function(s), call included)\n", report.Speedup, len(report.Bench))
	}
	b.WriteString("\n## Functions\n\n| Function | Bridgeable | Kept |\n|---|---|---|\n")
	for _, fn := range m.Functions {
		ok, _ := fn.Bridgeable()
		state := "yes"
		if !ok {
			state = "no"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", fn.GoName, state, fn.Kept)
	}
	if len(report.Bench) > 0 {
		b.WriteString("\n## Bench\n\n| Function | Original ns/call | Go ns/call | Speedup |\n|---|---:|---:|---:|\n")
		for _, row := range report.Bench {
			fmt.Fprintf(&b, "| `%s` | %.0f | %.0f | %.2fx |\n", row.Fn, row.OriginalNs, row.RustNs, row.Speedup)
		}
	}
	if len(m.Kept) > 0 {
		b.WriteString("\n## Kept\n\n")
		for _, k := range m.Kept {
			fmt.Fprintf(&b, "- `%s`: %s\n", k.Name, k.Reason)
		}
	}
	report.Markdown = b.String()
	out := opts.Out
	if out == "" {
		out = filepath.Join(portDir, "PORT_REPORT.md")
	}
	if err := os.WriteFile(out, []byte(report.Markdown), 0o644); err != nil {
		return report, err
	}
	report.Path = out
	report.SVG = reportSVG(m, report, report.Diff)
	report.SVGPath = filepath.Join(filepath.Dir(out), "PORT_REPORT.svg")
	if err := os.WriteFile(report.SVGPath, []byte(report.SVG), 0o644); err != nil {
		return report, err
	}
	return report, nil
}

// geometricSpeedup 是各函数加速比的几何平均，忽略没有有效计时的行。
func geometricSpeedup(rows []BenchRow) float64 {
	var product float64
	n := 0
	for _, row := range rows {
		if row.Speedup > 0 {
			product += math.Log(row.Speedup)
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return math.Exp(product / float64(n))
}

func reportSVG(m model.Manifest, r PortReport, d *DiffJSON) string {
	diff := "not run"
	if d != nil {
		diff = fmt.Sprintf("%d/%d", d.Passed, d.Total)
	}
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "&", "&amp;")
		s = strings.ReplaceAll(s, "<", "&lt;")
		s = strings.ReplaceAll(s, ">", "&gt;")
		return strings.ReplaceAll(s, `"`, "&quot;")
	}
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="720" height="260" viewBox="0 0 720 260">`)
	b.WriteString(`<rect width="720" height="260" fill="#111827"/>`)
	b.WriteString(`<text x="32" y="48" fill="#f9fafb" font-family="monospace" font-size="22">golang-anything port report</text>`)
	fmt.Fprintf(&b, `<text x="32" y="86" fill="#9ca3af" font-family="monospace" font-size="14">%s</text>`, esc(m.Unit))
	fmt.Fprintf(&b, `<text x="32" y="126" fill="#e5e7eb" font-family="monospace" font-size="16">package %s · %d functions · %d kept</text>`, esc(m.Package), len(m.Functions), len(m.Kept))
	fmt.Fprintf(&b, `<text x="32" y="158" fill="#e5e7eb" font-family="monospace" font-size="16">cases %d · diff %s</text>`, r.Cases, esc(diff))
	fmt.Fprintf(&b, `<text x="32" y="190" fill="#9ca3af" font-family="monospace" font-size="12">recorded %s</text>`, esc(r.RecordedAt))
	b.WriteString(`</svg>` + "\n")
	return b.String()
}
