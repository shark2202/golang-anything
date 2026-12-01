package gotarget

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang-anything/internal/model"
)

// Raise 是原始程序中会故意失败（throw/raise/返回 error）的导出函数，以及失败处。
type Raise struct {
	Export string
	Site   string
}

// Panic 是端口中的一次 panic 类调用。
type Panic struct {
	Function string
	Line     int
	What     string
}

// Infallible 是允许端口 panic 的标记：原始程序也把该状态当作不可能。
const Infallible = "INFALLIBLE:"

var (
	throwRe = regexp.MustCompile(`\bthrow\b`)
	raiseRe = regexp.MustCompile(`\braise\b`)
	panicRe = regexp.MustCompile(`\b(panic\s*\(|log\.Fatal|os\.Exit\s*\()`)
	funcRe  = regexp.MustCompile(`^\s*(?:func\s+)(?:\([^)]*\)\s*)?([A-Za-z_][A-Za-z0-9_]*)`)
)

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

func isSourceComment(lang model.Lang, line string) bool {
	t := strings.TrimSpace(line)
	if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*") {
		return true
	}
	switch lang {
	case model.Python, model.Ruby, model.Php, model.Powershell:
		return strings.HasPrefix(t, "#")
	}
	return false
}

// bodyRange 返回从 start 行开始的函数体行范围 [start, end)。
func bodyRange(lang model.Lang, lines []string, start int) (int, int) {
	if start < 0 || start >= len(lines) {
		return start, start
	}
	switch lang {
	case model.Python:
		base := indentOf(lines[start])
		end := start + 1
		for end < len(lines) && (strings.TrimSpace(lines[end]) == "" || indentOf(lines[end]) > base) {
			end++
		}
		return start, end
	case model.Ruby:
		base := indentOf(lines[start])
		for i := start + 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "end" && indentOf(lines[i]) == base {
				return start, i + 1
			}
		}
		return start, len(lines)
	}
	// 花括号语言：从第一个 { 开始数到配对的 }。
	depth := 0
	opened := false
	for i := start; i < len(lines); i++ {
		if isSourceComment(lang, lines[i]) {
			continue
		}
		for _, c := range lines[i] {
			switch c {
			case '{':
				depth++
				opened = true
			case '}':
				depth--
			}
		}
		if opened && depth <= 0 {
			return start, i + 1
		}
		if !opened && i > start+10 {
			break
		}
	}
	if start+1 < len(lines) {
		return start, start + 1
	}
	return start, len(lines)
}

// raiseLine 返回函数体中故意失败的行号（0 起），没有则返回 -1。
func raiseLine(lang model.Lang, lines []string, start, end int) int {
	find := func(re *regexp.Regexp) int {
		for i := start; i < end && i < len(lines); i++ {
			if !isSourceComment(lang, lines[i]) && re.MatchString(lines[i]) {
				return i
			}
		}
		return -1
	}
	switch lang {
	case model.Python, model.Ruby:
		return find(raiseRe)
	case model.C:
		return -1
	}
	return find(throwRe)
}

// Raises 返回原始程序中会故意失败的导出函数及其位置。
func Raises(lang model.Lang, root, unit string, funcs []model.Func) []Raise {
	text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(unit)))
	if err != nil {
		return nil
	}
	lines := strings.Split(string(text), "\n")
	var out []Raise
	for _, fn := range funcs {
		if fn.Line <= 0 {
			continue
		}
		start, end := bodyRange(lang, lines, fn.Line-1)
		if at := raiseLine(lang, lines, start, end); at >= 0 {
			out = append(out, Raise{Export: fn.Name, Site: fmt.Sprintf("%s:%d", unit, at+1)})
		}
	}
	return out
}

// RecordedErrors 返回至少有一条失败录制用例的函数名。Go 端用 err 字段；
// error/panic/results[].error 也接受，和 rust-anything 的录制格式一致。
func RecordedErrors(casesText string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(casesText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rec struct {
			Fn      string            `json:"fn"`
			Class   string            `json:"class"`
			Err     *string           `json:"err"`
			Error   json.RawMessage   `json:"error"`
			Panic   json.RawMessage   `json:"panic"`
			Results []json.RawMessage `json:"results"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		failed := rec.Err != nil && *rec.Err != "" || len(rec.Error) > 0 || len(rec.Panic) > 0
		for _, r := range rec.Results {
			var step struct {
				Error json.RawMessage `json:"error"`
			}
			if json.Unmarshal(r, &step) == nil && len(step.Error) > 0 {
				failed = true
			}
		}
		if !failed {
			continue
		}
		name := rec.Fn
		if name == "" {
			name = rec.Class
		}
		if name != "" {
			out[name] = true
		}
	}
	return out
}

// Panics 返回端口源码中未标记 INFALLIBLE 的 panic 类调用，按函数归类。
func Panics(port string) []Panic {
	lines := strings.Split(port, "\n")
	var out []Panic
	current := ""
	for i, line := range lines {
		if m := funcRe.FindStringSubmatch(line); m != nil {
			current = m[1]
		}
		code := stripLineComment(line)
		m := panicRe.FindStringSubmatch(code)
		if m == nil {
			continue
		}
		if strings.Contains(line, Infallible) {
			continue
		}
		marked := false
		for j := i - 1; j >= 0; j-- {
			t := strings.TrimSpace(lines[j])
			if !strings.HasPrefix(t, "//") {
				break
			}
			if strings.Contains(t, Infallible) {
				marked = true
				break
			}
		}
		if marked {
			continue
		}
		out = append(out, Panic{Function: current, Line: i + 1, What: strings.TrimSpace(m[1])})
	}
	return out
}

func panicsInFiles(files []string) []struct {
	file string
	p    Panic
} {
	var out []struct {
		file string
		p    Panic
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, p := range Panics(string(b)) {
			out = append(out, struct {
				file string
				p    Panic
			}{f, p})
		}
	}
	return out
}

// Checks 返回 gate 的 "error cases" 与 "panic" 两项检查：原始程序故意失败的
// 地方是否有录制用例，以及端口在原始程序返回错误处是否 panic。
func Checks(portDir string, m model.Manifest, files []string) []Check {
	raised := Raises(m.Lang, m.Root, m.Unit, m.Functions)
	casesText, _ := os.ReadFile(filepath.Join(portDir, "cases.jsonl"))
	failed := RecordedErrors(string(casesText))
	var unreached []string
	for _, r := range raised {
		if !failed[r.Export] {
			unreached = append(unreached, fmt.Sprintf("%s 在 %s 失败", r.Export, r.Site))
		}
	}
	errorCases := Check{Name: "error cases", Passed: len(unreached) == 0}
	switch {
	case len(raised) == 0:
		errorCases.Detail = "原始程序没有故意失败的地方"
	case len(unreached) == 0:
		if len(raised) == 1 {
			errorCases.Detail = "原始程序中 1 个会失败的函数已有录制失败用例"
		} else {
			errorCases.Detail = fmt.Sprintf("原始程序中 %d 个会失败的函数都已有录制失败用例", len(raised))
		}
	default:
		errorCases.Detail = "没有录制用例到达这些错误路径：添加会失败的输入（record --inputs）\n" + strings.Join(unreached, "\n")
		errorCases.Fix = "添加会触发 throw/raise 的输入并重新 record"
	}

	var bad []string
	for _, hit := range panicsInFiles(files) {
		bad = append(bad, fmt.Sprintf("%s:%d `%s` in %s", rel(hit.file), hit.p.Line, hit.p.What, hit.p.Function))
	}
	panicCheckResult := Check{Name: "panic", Passed: len(bad) == 0}
	if len(bad) == 0 {
		panicCheckResult.Detail = "原始程序返回错误处没有 panic"
	} else {
		panicCheckResult.Detail = "原始程序返回错误处必须返回 error，或标记 // INFALLIBLE: <原因>\n" + strings.Join(bad, "\n")
		panicCheckResult.Fix = "返回错误，或标记 // INFALLIBLE: <原因>"
	}
	return []Check{errorCases, panicCheckResult}
}
