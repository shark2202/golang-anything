package lang

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"golang-anything/internal/drivers"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

type rubyAdapter struct{}

func (rubyAdapter) Lang() model.Lang { return model.Ruby }

func (rubyAdapter) Extensions() []string { return []string{".rb"} }

func (rubyAdapter) SourceRoot(root, _ string) string { return root }

func (a rubyAdapter) Parse(relPath string, src []byte) model.Unit { return parseRuby(relPath, src) }

func (a rubyAdapter) Record(work string, m model.Manifest, casesIn, out string, opts Options) error {
	driver := filepath.Join(work, "record_driver.rb")
	if err := os.WriteFile(driver, []byte(drivers.RubyRecord), 0o644); err != nil {
		return err
	}
	ruby := opts.Ruby
	if ruby == "" {
		ruby = "ruby"
	}
	cmd := exec.Command(ruby, driver, m.SourceRoot, m.Unit, casesIn, out, m.Module)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "CI=1")
	output, err := proc.Run(cmd, opts.Timeout)
	if err != nil {
		return &driveError{what: "Ruby 驱动失败", err: err, output: output}
	}
	return nil
}

type rubyYard struct {
	params map[string]model.Type
	ret    model.Type
	hasRet bool
}

func parseRuby(relPath string, src []byte) model.Unit {
	lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	unit := model.Unit{
		Lang:    model.Ruby,
		Path:    relPath,
		Module:  strings.TrimSuffix(relPath, filepath.Ext(relPath)),
		Package: model.PackageName(relPath),
		Lines:   len(lines),
		Text:    string(src),
	}
	module := ""
	class := ""
	moduleFunction := false
	moduleFnNames := map[string]bool{}
	var yard rubyYard
	for i, line := range lines {
		raw := strings.TrimSpace(line)
		if strings.HasPrefix(raw, "#") {
			parseYard(raw, &yard)
			continue
		}
		trimmed := strings.TrimSpace(stripRubyComment(line))
		if trimmed == "" {
			continue
		}
		indent := rubyIndent(line)
		if trimmed == "module_function" || strings.HasPrefix(trimmed, "module_function ") {
			moduleFunction = true
			for _, name := range strings.Fields(strings.TrimPrefix(trimmed, "module_function")) {
				moduleFnNames[strings.TrimPrefix(name, ":")] = true
			}
			continue
		}
		if indent == 0 {
			if strings.HasPrefix(trimmed, "module ") {
				module = strings.TrimSpace(strings.TrimPrefix(trimmed, "module "))
				class = ""
				moduleFunction = false
				yard = rubyYard{}
				continue
			}
			if strings.HasPrefix(trimmed, "class ") {
				class = strings.TrimSpace(strings.TrimPrefix(trimmed, "class "))
				if j := strings.Index(class, "<"); j >= 0 {
					class = strings.TrimSpace(class[:j])
				}
				module = ""
				moduleFunction = false
				yard = rubyYard{}
				continue
			}
			if trimmed == "end" {
				module = ""
				class = ""
				moduleFunction = false
			}
		}
		if !strings.HasPrefix(trimmed, "def ") {
			if !strings.HasPrefix(trimmed, "#") {
				yard = rubyYard{}
			}
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "def "))
		receiver := module
		if class != "" {
			receiver = class
		}
		instanceMethod := false
		if strings.HasPrefix(rest, "self.") {
			rest = strings.TrimPrefix(rest, "self.")
		} else if class != "" {
			instanceMethod = true
		} else if module != "" && !moduleFunction && !moduleFnNames[restName(rest)] {
			instanceMethod = true
		}
		name, paramsText := rubyNameParams(rest)
		if name == "" {
			yard = rubyYard{}
			continue
		}
		params, variadic, keyword, block := parseRubyParams(paramsText, yard.params)
		fn := model.Func{
			Name:     name,
			GoName:   model.GoName(name),
			Params:   params,
			Fallible: true,
			Static:   true,
			Receiver: receiver,
			Line:     i + 1,
		}
		switch {
		case instanceMethod:
			fn.Kept = "实例方法"
		case variadic:
			fn.Kept = "可变参数"
		case keyword:
			fn.Kept = "关键字参数"
		case block:
			fn.Kept = "块参数"
		}
		if yard.hasRet {
			if yard.ret.Kind != model.Void {
				fn.Results = []model.Type{yard.ret}
			}
		} else {
			fn.Results = []model.Type{{Kind: model.Any}}
		}
		unit.Funcs = append(unit.Funcs, fn)
		yard = rubyYard{}
	}
	unit.Risks = rubyRisks(lines)
	if len(unit.Funcs) > 0 && unit.Funcs[0].Receiver != "" {
		unit.Module = unit.Funcs[0].Receiver
	}
	return unit
}

func restName(rest string) string {
	name, _ := rubyNameParams(rest)
	return name
}

func rubyNameParams(rest string) (string, string) {
	rest = strings.TrimSpace(rest)
	open := strings.IndexByte(rest, '(')
	if open < 0 {
		return strings.TrimSpace(rest), ""
	}
	close := strings.LastIndexByte(rest, ')')
	if close < open {
		return strings.TrimSpace(rest[:open]), ""
	}
	return strings.TrimSpace(rest[:open]), strings.TrimSpace(rest[open+1 : close])
}

func parseRubyParams(text string, types map[string]model.Type) ([]model.Param, bool, bool, bool) {
	var out []model.Param
	variadic, keyword, block := false, false, false
	for _, part := range model.SplitTop(text, ',') {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		switch {
		case strings.HasPrefix(part, "&"):
			block = true
			continue
		case strings.HasPrefix(part, "**"):
			keyword = true
			continue
		case strings.HasPrefix(part, "*"):
			variadic = true
			continue
		}
		left, _, hasDefault := splitFirst(part, '=')
		name := strings.TrimSpace(left)
		if strings.HasSuffix(name, ":") {
			keyword = true
			name = strings.TrimSuffix(name, ":")
		}
		if i := strings.IndexByte(name, ':'); i >= 0 {
			name = strings.TrimSpace(name[:i])
		}
		if name == "" {
			continue
		}
		t, ok := types[name]
		if !ok {
			if hasDefault {
				t = inferRuby(left)
			} else {
				t = model.Type{Kind: model.Any}
			}
		}
		out = append(out, model.Param{Name: name, Type: t, HasDefault: false})
	}
	return out, variadic, keyword, block
}

func inferRuby(expr string) model.Type {
	expr = strings.TrimSpace(expr)
	switch {
	case expr == "nil":
		return model.Type{Kind: model.Optional, Elem: &model.Type{Kind: model.Any}}
	case expr == "true" || expr == "false":
		return model.Type{Kind: model.Bool}
	case strings.HasPrefix(expr, `"`) || strings.HasPrefix(expr, `'`) || strings.HasPrefix(expr, ":"):
		return model.Type{Kind: model.String}
	case isNumberText(expr):
		return model.Type{Kind: model.Int64}
	}
	return model.Type{Kind: model.Any}
}

func parseYard(line string, yard *rubyYard) {
	if yard.params == nil {
		yard.params = map[string]model.Type{}
	}
	text := strings.TrimSpace(strings.TrimPrefix(line, "#"))
	switch {
	case strings.HasPrefix(text, "@param "):
		rest := strings.TrimSpace(strings.TrimPrefix(text, "@param "))
		name := rest
		if i := strings.IndexAny(rest, " \t"); i >= 0 {
			name = rest[:i]
			rest = strings.TrimSpace(rest[i:])
		}
		typ := strings.TrimSpace(rest)
		typ = strings.TrimPrefix(typ, "[")
		typ = strings.TrimSuffix(typ, "]")
		yard.params[strings.TrimSuffix(name, ":")] = model.ParseRubyType(typ)
	case strings.HasPrefix(text, "@return "):
		typ := strings.TrimSpace(strings.TrimPrefix(text, "@return "))
		typ = strings.TrimPrefix(typ, "[")
		typ = strings.TrimSuffix(typ, "]")
		yard.ret = model.ParseRubyType(typ)
		yard.hasRet = true
	}
}

func rubyIndent(line string) int {
	n := 0
	for _, r := range line {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 8
		default:
			return n
		}
	}
	return n
}

func stripRubyComment(line string) string {
	var quote byte
	esc := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '#':
			return line[:i]
		}
	}
	return line
}

type rubyRisk struct {
	title    string
	severity string
	re       *regexp.Regexp
}

var rubyRisksList = []rubyRisk{
	{"动态代码（eval）", "high", regexp.MustCompile(`\b(eval|instance_exec|class_eval)\b`)},
	{"动态类型", "medium", regexp.MustCompile(`\b(send|method|is_a\?|respond_to\?|instance_variable_get)\b`)},
	{"Go regexp 缺少的正则特性", "high", regexp.MustCompile(`\bRegexp\.new|\.match\s*\(|\.sub\s*\(|\.gsub\s*\(|\.split\s*\(`)},
	{"异常", "low", regexp.MustCompile(`^\s*(raise|begin|rescue)\b`)},
	{"哈希迭代顺序", "high", regexp.MustCompile(`\.(keys|values|each_pair)\b|\bSet\b`)},
	{"整数宽度与溢出", "medium", regexp.MustCompile(`\*\*|<<|>>`)},
	{"除法与取模", "medium", regexp.MustCompile(`[^/]/[^/]|%`)},
	{"时钟与随机数", "low", regexp.MustCompile(`\b(Time\.now|Random\.|rand\()`)},
	{"生成器", "medium", regexp.MustCompile(`\byield\b`)},
	{"类继承", "medium", regexp.MustCompile(`^\s*class\s+\w+\s*<`)},
	{"JSON 往返", "low", regexp.MustCompile(`\bJSON\.(parse|generate|dump)\b`)},
	{"字符串偏移与切片", "high", regexp.MustCompile(`\[[^\]]*\.\.|\.(slice|split|sub|gsub|index|rindex)\s*\(`)},
	{"反射与原型", "medium", regexp.MustCompile(`\b(send|define_method|method_missing|instance_eval)\b`)},
	{"并发", "medium", regexp.MustCompile(`\b(Thread|Mutex|Queue)\b`)},
}

func rubyRisks(lines []string) []model.Risk {
	byTitle := map[string]*model.Risk{}
	var order []string
	for i, line := range lines {
		code := stripRubyComment(line)
		for _, p := range rubyRisksList {
			if !p.re.MatchString(code) {
				continue
			}
			if r, ok := byTitle[p.title]; ok {
				r.Count++
				continue
			}
			byTitle[p.title] = &model.Risk{Title: p.title, Severity: p.severity, Line: i + 1, Count: 1}
			order = append(order, p.title)
		}
	}
	out := make([]model.Risk, 0, len(order))
	for _, title := range order {
		out = append(out, *byTitle[title])
	}
	return out
}
