// Package csparse 无需编译即可读取 C# 文件的 public static 方法。
//
// 与 rust-anything 的 C# 插件同口径：一个单元是文件里 public 类的 public
// static 方法；实例方法、泛型、async、ref/out、params 和无法用 Go 方言承载
// 的类型都留在 C#，并在 Kept 里说明原因。record 通过反射调用同一个类。
package csparse

import (
	"regexp"
	"strings"

	"golang-anything/internal/model"
	"golang-anything/internal/tsparse"
)

// Parse 读取一个 C# 源文件，不知道其它文件中的 record/class 形状。
func Parse(relPath string, src []byte) model.Unit {
	return ParseWith(relPath, src, nil)
}

// ParseWith 读取一个 C# 源文件。shapes 是 CollectShapes 的结果：已知的
// record/普通类作为 JSON 对象（map[string]any）跨桥，与 rust-anything 的
// serde_json::Value 同口径。
func ParseWith(relPath string, src []byte, shapes map[string]Shape) model.Unit {
	unit := model.Unit{
		Lang:    model.Csharp,
		Path:    relPath,
		Package: model.PackageName(relPath),
		Lines:   strings.Count(string(src), "\n") + 1,
		Text:    string(src),
	}
	file, err := tsparse.Parse(tsparse.CSharp, src)
	if err != nil {
		unit.Risks = risks(string(src))
		return unit
	}
	defer file.Close()
	parsed := file.CSharp()
	unit.Module = parsed.Namespace
	if unit.Module == "" {
		for _, t := range parsed.Types {
			if t.Public {
				unit.Module = t.Name
				break
			}
		}
	}
	syntaxErr := file.HasError()
	for _, t := range parsed.Types {
		if !t.Public {
			continue
		}
		receiver := t.Name
		if t.Namespace != "" {
			receiver = t.Namespace + "." + t.Name
		}
		for _, m := range t.Methods {
			if !m.Public {
				continue
			}
			fn := model.Func{
				Name:     m.Name,
				GoName:   model.GoName(m.Name),
				Fallible: true,
				Static:   m.Static,
				Receiver: receiver,
				Line:     m.Line,
				Calls:    m.Calls,
			}
			switch {
			case syntaxErr:
				fn.Kept = "源文件有语法错误，导出可能不完整"
			case t.Generic:
				fn.Kept = "泛型类型"
			case !m.Static:
				fn.Kept = "非静态方法"
			case m.Generic:
				fn.Kept = "泛型方法"
			case m.Async || isAsyncReturn(m.Return):
				fn.Kept = "异步（Task）"
			case strings.HasPrefix(strings.TrimSpace(m.Return), "ref "):
				fn.Kept = "返回 ref 值"
			case m.Body == "":
				fn.Kept = "没有方法体"
			}
			for _, p := range m.Params {
				if p.Variadic && fn.Kept == "" {
					fn.Kept = "可变参数"
				}
				if p.ByRef && fn.Kept == "" {
					fn.Kept = "有 ref/out 参数"
				}
				typ := shapeType(p.Type, shapes)
				fn.Params = append(fn.Params, model.Param{
					Name: p.Name, Type: typ, HasDefault: p.HasDefault,
					Default: p.Default, Variadic: p.Variadic, Native: p.Type,
				})
			}
			if fn.Kept == "" {
				if reason := stateReason(m.Calls, m.Body, t.MutableStatic, localNames(m.Params, m.Locals)); reason != "" {
					fn.Kept = reason
				}
			}
			if fn.Kept == "" && m.HasReturn && !isVoid(m.Return) && !isAsyncReturn(m.Return) {
				r := shapeType(m.Return, shapes)
				if r.Kind != model.Void {
					fn.Results = append(fn.Results, r)
					fn.NativeResults = append(fn.NativeResults, strings.TrimSpace(m.Return))
				}
			}
			unit.Funcs = append(unit.Funcs, fn)
		}
	}
	overloads(&unit)
	unit.Risks = risks(string(src))
	return unit
}

// SourceRoot 是 C# 项目的源码根目录。import 由项目文件决定，调用方在
// record 时再定位最近的 .csproj；这里与 Java 一样返回仓库根。
func SourceRoot(root, _ string) string { return root }

// Usings 返回文件里的 using 指令指向的命名空间。
func Usings(src string) []string {
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(stripLineComment(raw))
		line = strings.TrimSpace(strings.TrimPrefix(line, "global "))
		if !strings.HasPrefix(line, "using ") {
			continue
		}
		line = strings.TrimSuffix(line, ";")
		line = strings.TrimSpace(strings.TrimPrefix(line, "using "))
		line = strings.TrimSpace(strings.TrimPrefix(line, "static "))
		if i := strings.IndexByte(line, '='); i >= 0 {
			line = strings.TrimSpace(line[i+1:])
		}
		if line == "" || strings.ContainsAny(line, "()") {
			continue
		}
		out = append(out, line)
	}
	return out
}

func stripLineComment(line string) string {
	inString := false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inString = !inString
		case '/':
			if !inString && i+1 < len(line) && line[i+1] == '/' {
				return line[:i]
			}
		}
	}
	return line
}

func isVoid(s string) bool {
	s = strings.TrimSpace(s)
	return s == "" || s == "void" || s == "System.Void"
}

func isAsyncReturn(s string) bool {
	name, _ := model.SplitGeneric(strings.TrimSpace(s))
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	return name == "Task" || name == "ValueTask"
}

func localNames(params []tsparse.CSharpParam, locals []string) map[string]bool {
	out := map[string]bool{}
	for _, p := range params {
		out[p.Name] = true
	}
	for _, name := range locals {
		out[name] = true
	}
	return out
}

// overloads 把同一个类里重名的 public 方法全部标记为重载：Go 端口按名字
// 生成一个函数，选其中一个签名会让另一个的行为悄悄消失。
func overloads(unit *model.Unit) {
	counts := map[string]int{}
	for _, fn := range unit.Funcs {
		counts[fn.Receiver+"\x00"+fn.Name]++
	}
	for i := range unit.Funcs {
		fn := &unit.Funcs[i]
		if counts[fn.Receiver+"\x00"+fn.Name] > 1 && fn.Kept == "" {
			fn.Kept = "重载方法 " + fn.Name
		}
	}
}

// stateReason 说明方法为什么读到了端口无法携带的状态。
func stateReason(calls []string, body string, mutableStatic []string, skip map[string]bool) string {
	code := mask(body)
	if call := findCall(calls, clockCalls); call != "" {
		return "reads the clock (`" + call + "`)"
	}
	if call := findText(code, clockCalls); call != "" {
		return "reads the clock (`" + call + "`)"
	}
	if call := findText(code, localeCalls); call != "" {
		return "reads the default locale (`" + call + "`)"
	}
	if call := singletonRead(code); call != "" {
		return "reads app state (`" + call + "`)"
	}
	if call := findCall(calls, environmentCalls); call != "" {
		return "reads app state (`" + call + "`)"
	}
	for _, name := range mutableStatic {
		if skip[name] {
			continue
		}
		if readsStaticIdentifier(code, name) {
			return "reads app state (the static field `" + name + "`)"
		}
	}
	return ""
}

var (
	clockCalls = []string{
		"DateTime.Now",
		"DateTime.UtcNow",
		"DateTimeOffset.Now",
		"DateTimeOffset.UtcNow",
		"Environment.TickCount",
		"Environment.TickCount64",
		"Stopwatch.GetTimestamp",
	}
	// 这些是属性读取而不是调用，按文本匹配。
	localeCalls = []string{
		"CultureInfo.CurrentCulture",
		"CultureInfo.CurrentUICulture",
		"CultureInfo.DefaultThreadCurrentCulture",
		"CultureInfo.DefaultThreadCurrentUICulture",
	}
	environmentCalls = []string{
		"Environment.GetEnvironmentVariable",
		"Environment.CurrentDirectory",
		"Environment.MachineName",
		"Environment.UserName",
		"Environment.ProcessId",
		"ConfigurationManager.AppSettings",
		"AppDomain.CurrentDomain",
	}
)

func findCall(calls, names []string) string {
	for _, call := range calls {
		for _, name := range names {
			if call == name || strings.HasSuffix(call, "."+name) {
				return call
			}
		}
	}
	return ""
}

func findText(code string, names []string) string {
	for _, name := range names {
		if strings.Contains(code, name) {
			return name
		}
	}
	return ""
}

var singletonFieldRe = regexp.MustCompile(`\b[A-Z][A-Za-z0-9_]*\.(Instance|Default|Shared)\b`)

// singletonRead 找 `Type.Instance` 这类单例读取；CultureInfo 的 Current
// 已在 localeCalls 里按更具体的名字处理。
func singletonRead(code string) string {
	hit := singletonFieldRe.FindString(code)
	if hit == "" {
		return ""
	}
	return hit
}

// readsStaticIdentifier 判断掩码后的方法体是否读了裸字段、`this.字段`
// 或 `类名.字段`。方法名、其他对象的同名字段和局部变量不算。
func readsStaticIdentifier(code, name string) bool {
	for i := 0; i < len(code); {
		j := strings.Index(code[i:], name)
		if j < 0 {
			return false
		}
		at := i + j
		end := at + len(name)
		beforeOK := at == 0 || !isIdentByte(code[at-1])
		afterOK := end >= len(code) || !isIdentByte(code[end])
		if !beforeOK || !afterOK {
			i = end
			continue
		}
		if end < len(code) && code[end] == '(' {
			i = end
			continue
		}
		// 前面是 `.` 时，只接受 `this.` 或 `类名.`。
		if at > 0 && code[at-1] == '.' {
			ownerEnd := at - 1
			ownerStart := ownerEnd
			for ownerStart > 0 && isIdentByte(code[ownerStart-1]) {
				ownerStart--
			}
			owner := code[ownerStart:ownerEnd]
			if owner != "this" && owner != "base" && !isUpperIdent(owner) {
				i = end
				continue
			}
		}
		return true
	}
	return false
}

func isUpperIdent(s string) bool {
	if s == "" {
		return false
	}
	return s[0] >= 'A' && s[0] <= 'Z'
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// prints 报告方法体是否写标准输出/错误。
func prints(body string) bool {
	code := mask(body)
	return strings.Contains(code, "Console.Write") || strings.Contains(code, "Console.Error")
}

// mask 把注释与字符串内容替换成空格（保留换行），让状态扫描不把文档或
// 字面量里的名字当成读取。
func mask(src string) string {
	out := []byte(src)
	blank := func(from, to int) {
		if to > len(out) {
			to = len(out)
		}
		for i := from; i < to; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			j := i
			for j < len(src) && src[j] != '\n' {
				j++
			}
			blank(i, j)
			i = j
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			j := i + 2
			for j+1 < len(src) && !(src[j] == '*' && src[j+1] == '/') {
				j++
			}
			j = minInt(j+2, len(src))
			blank(i, j)
			i = j
		case c == '"':
			j := i + 1
			if i > 0 && (src[i-1] == '@' || src[i-1] == '$') {
				for j < len(src) {
					if src[j] == '"' && j+1 < len(src) && src[j+1] == '"' {
						j += 2
						continue
					}
					if src[j] == '"' {
						j++
						break
					}
					j++
				}
			} else {
				for j < len(src) {
					if src[j] == '\\' {
						j += 2
						continue
					}
					if src[j] == '"' || src[j] == '\n' {
						j++
						break
					}
					j++
				}
			}
			j = minInt(j, len(src))
			blank(i, j)
			i = j
		case c == '\'':
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == '\'' || src[j] == '\n' {
					j++
					break
				}
				j++
			}
			j = minInt(j, len(src))
			blank(i, j)
			i = j
		default:
			i++
		}
	}
	return string(out)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var riskPatterns = []struct {
	title    string
	severity string
	re       *regexp.Regexp
}{
	{"反射与原型", "medium", regexp.MustCompile(`\b(System\.Reflection|GetType|GetMethod|GetProperty|GetField|CreateInstance|Invoke)\b`)},
	{"并发", "medium", regexp.MustCompile(`\b(lock|volatile|Interlocked|Thread|ThreadPool|Task|async|await|SemaphoreSlim|ConcurrentDictionary)\b`)},
	{"动态类型", "medium", regexp.MustCompile(`\bdynamic\b`)},
	{"空引用", "medium", regexp.MustCompile(`\bnull\b`)},
	{"回调", "medium", regexp.MustCompile(`\bdelegate\b|\b(Func|Action)\s*<`)},
	{"哈希迭代顺序", "high", regexp.MustCompile(`\b(HashSet|Dictionary|ConcurrentDictionary)\s*<`)},
	{"整数宽度与溢出", "medium", regexp.MustCompile(`<<|>>|\bunchecked\b|\bGetHashCode\b`)},
	{"除法与取模", "medium", regexp.MustCompile(`[^/*]/[^/*]|%`)},
	{"异常", "low", regexp.MustCompile(`\b(throw|try|catch)\b`)},
	{"JSON 往返", "low", regexp.MustCompile(`\b(Newtonsoft\.Json|System\.Text\.Json|JsonSerializer|JsonConvert)\b`)},
	{"时钟与随机数", "low", regexp.MustCompile(`\b(DateTime\.(Now|UtcNow)|DateTimeOffset\.(Now|UtcNow)|new Random|Random\.Shared|Guid\.NewGuid)\b`)},
	{"类继承", "medium", regexp.MustCompile(`\b(class|record|struct)\s+\w+[^\n]*:`)},
	{"字符串偏移与切片", "high", regexp.MustCompile(`\.(Substring|IndexOf|LastIndexOf|Remove|Insert|PadLeft|PadRight)\s*\(`)},
}

var (
	regexImportRe = regexp.MustCompile(`^\s*using\s+(?:static\s+)?System\.Text\.RegularExpressions\s*;`)
	regexCallRe   = regexp.MustCompile(`\b(?:new\s+Regex|Regex\.(?:IsMatch|Match|Matches|Replace|Split))\s*\(`)
)

// risks 是 C# 语义与 Go 不同之处的行级清单。字符串与注释先被掩码，避免
// 字面量里的关键字被当成代码。
func risks(src string) []model.Risk {
	lines := strings.Split(src, "\n")
	masked := strings.Split(mask(src), "\n")
	byTitle := map[string]*model.Risk{}
	var order []string
	add := func(title, severity string, line, count int) {
		if count <= 0 {
			return
		}
		if r, ok := byTitle[title]; ok {
			r.Count += count
			for i := 0; i < count; i++ {
				r.Lines = append(r.Lines, line)
			}
			return
		}
		r := &model.Risk{Title: title, Severity: severity, Line: line, Count: count}
		for i := 0; i < count; i++ {
			r.Lines = append(r.Lines, line)
		}
		byTitle[title] = r
		order = append(order, title)
	}
	for i, code := range masked {
		if regexImportRe.MatchString(lines[i]) {
			add("正则特性", "high", i+1, 1)
		}
		if regexCallRe.MatchString(code) {
			add("正则特性", "high", i+1, 1)
		}
		for _, p := range riskPatterns {
			add(p.title, p.severity, i+1, len(p.re.FindAllStringIndex(code, -1)))
		}
	}
	out := make([]model.Risk, 0, len(order))
	for _, title := range order {
		out = append(out, *byTitle[title])
	}
	return out
}
