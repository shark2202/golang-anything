package app

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Handler 是 Go 单元通过文档指令暴露的稳定接线入口。
//
// CLI 契约：
//
//	//golang-anything:handle <command>
//	func Name(args []string, stdin io.Reader, stdout, stderr io.Writer) int
//
// HTTP 契约：
//
//	//golang-anything:route <METHOD> <path>
//	func Name(w http.ResponseWriter, r *http.Request)
//
// path 以 "*" 结尾时按前缀匹配，其余按精确路径匹配。
type Handler struct {
	Kind    string `json:"kind"`
	Command string `json:"command,omitempty"`
	Method  string `json:"method,omitempty"`
	Path    string `json:"path,omitempty"`
	Func    string `json:"func"`
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
}

// UnitAdapter 描述一个 Go 单元暴露的 handler 契约及其模块位置。
type UnitAdapter struct {
	Dir        string    `json:"dir"`
	Module     string    `json:"module,omitempty"`
	ModuleRoot string    `json:"moduleRoot,omitempty"`
	Package    string    `json:"package"`
	ImportPath string    `json:"importPath,omitempty"`
	Handlers   []Handler `json:"handlers,omitempty"`
}

const (
	// AdapterCLI 是一个从 args 分发的 CLI handler。
	AdapterCLI = "cli"
	// AdapterHTTP 是一个 http.HandlerFunc 形状的路由 handler。
	AdapterHTTP = "http"

	handleDirective = "golang-anything:handle"
	routeDirective  = "golang-anything:route"
)

// DiscoverAdapter 扫描单元目录的 Go 文件，读取 handler 文档指令。
// 没有指令时返回 nil（保留脚手架回退）；指令或签名不合契约时报错，绝不猜测。
func DiscoverAdapter(dir string) (*UnitAdapter, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("单元目录不存在：%s", abs)
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	adapter := &UnitAdapter{Dir: abs}
	seen := map[string]string{}
	moduleRoot, module, hasModule := findGoModule(abs)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(abs, name), nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("解析 %s：%w", name, err)
		}
		if adapter.Package == "" {
			adapter.Package = file.Name.Name
		} else if adapter.Package != file.Name.Name {
			return nil, fmt.Errorf("%s 的包名是 %s，与 %s 不一致", name, file.Name.Name, adapter.Package)
		}
		imports := importAliases(file)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Doc == nil {
				continue
			}
			kind, arg, ok := findDirective(fn.Doc)
			if !ok {
				continue
			}
			line := fset.Position(fn.Pos()).Line
			handler, err := buildHandler(kind, arg, fn, imports, name, line)
			if err != nil {
				return nil, err
			}
			key := handlerKey(handler)
			if prev, dup := seen[key]; dup {
				return nil, fmt.Errorf("%s:%d 与 %s 重复声明了 %s 入口", name, line, prev, describeHandler(handler))
			}
			seen[key] = fmt.Sprintf("%s:%d", name, line)
			adapter.Handlers = append(adapter.Handlers, handler)
		}
	}
	if len(adapter.Handlers) == 0 {
		return nil, nil
	}
	if adapter.Package == "main" {
		return nil, fmt.Errorf("单元 %s 是 package main，不能被前门 import", abs)
	}
	if !hasModule {
		return nil, fmt.Errorf("单元 %s 暴露了 handler，但没有 go.mod；先运行 bridge 或添加 go.mod", abs)
	}
	adapter.Module = module
	adapter.ModuleRoot = moduleRoot
	rel, err := filepath.Rel(moduleRoot, abs)
	if err != nil {
		return nil, err
	}
	if rel == "." || rel == "" {
		adapter.ImportPath = module
	} else {
		adapter.ImportPath = pathpkg.Join(module, filepath.ToSlash(rel))
	}
	sort.Slice(adapter.Handlers, func(i, j int) bool {
		return handlerKey(adapter.Handlers[i]) < handlerKey(adapter.Handlers[j])
	})
	return adapter, nil
}

func buildHandler(kind, arg string, fn *ast.FuncDecl, imports map[string]string, file string, line int) (Handler, error) {
	if fn.Recv != nil {
		return Handler{}, fmt.Errorf("%s:%d: handler %s 必须是包级函数，不能是方法", file, line, fn.Name.Name)
	}
	if !ast.IsExported(fn.Name.Name) {
		return Handler{}, fmt.Errorf("%s:%d: handler %s 必须导出", file, line, fn.Name.Name)
	}
	if fn.Type.TypeParams != nil && len(fn.Type.TypeParams.List) > 0 {
		return Handler{}, fmt.Errorf("%s:%d: handler %s 不能有类型参数", file, line, fn.Name.Name)
	}
	handler := Handler{Kind: kind, Func: fn.Name.Name, File: file, Line: line}
	switch kind {
	case AdapterCLI:
		command := strings.TrimSpace(arg)
		if command == "" || strings.ContainsAny(command, " \t") {
			return Handler{}, fmt.Errorf("%s:%d: //golang-anything:handle 需要一个命令名", file, line)
		}
		if err := checkSignature(fn, imports,
			[]string{"[]string", "io.Reader", "io.Writer", "io.Writer"},
			[]string{"int"}, "func(args []string, stdin io.Reader, stdout, stderr io.Writer) int"); err != nil {
			return Handler{}, fmt.Errorf("%s:%d: %v", file, line, err)
		}
		handler.Command = command
	case AdapterHTTP:
		method, path, err := parseRoute(arg)
		if err != nil {
			return Handler{}, fmt.Errorf("%s:%d: %v", file, line, err)
		}
		if err := checkSignature(fn, imports,
			[]string{"net/http.ResponseWriter", "*net/http.Request"},
			nil, "func(w http.ResponseWriter, r *http.Request)"); err != nil {
			return Handler{}, fmt.Errorf("%s:%d: %v", file, line, err)
		}
		handler.Method, handler.Path = method, path
	default:
		return Handler{}, fmt.Errorf("%s:%d: 未知 handler 类型 %q", file, line, kind)
	}
	return handler, nil
}

// checkSignature 比较展开后的参数/结果类型；imports 把本地别名映射回导入路径。
func checkSignature(fn *ast.FuncDecl, imports map[string]string, wantParams, wantResults []string, shape string) error {
	params := fieldTypes(fn.Type.Params, imports)
	if strings.Join(params, ",") != strings.Join(wantParams, ",") {
		return fmt.Errorf("handler %s 的签名必须是 %s，实际参数是 (%s)", fn.Name.Name, shape, strings.Join(params, ", "))
	}
	results := fieldTypes(fn.Type.Results, imports)
	if strings.Join(results, ",") != strings.Join(wantResults, ",") {
		return fmt.Errorf("handler %s 的签名必须是 %s，实际返回 %s", fn.Name.Name, shape, describeTypes(results))
	}
	return nil
}

func fieldTypes(list *ast.FieldList, imports map[string]string) []string {
	if list == nil {
		return nil
	}
	var out []string
	for _, field := range list.List {
		typ := canonicalType(field.Type, imports)
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		for i := 0; i < count; i++ {
			out = append(out, typ)
		}
	}
	return out
}

func describeTypes(types []string) string {
	if len(types) == 0 {
		return "空"
	}
	return "(" + strings.Join(types, ", ") + ")"
}

// canonicalType 把 AST 类型写成导入路径形式，例如 io.Reader 或 *net/http.Request。
func canonicalType(expr ast.Expr, imports map[string]string) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + canonicalType(t.X, imports)
	case *ast.ArrayType:
		if t.Len == nil {
			return "[]" + canonicalType(t.Elt, imports)
		}
		return "[" + canonicalType(t.Len, imports) + "]" + canonicalType(t.Elt, imports)
	case *ast.SelectorExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			if imported, ok := imports[id.Name]; ok {
				return imported + "." + t.Sel.Name
			}
			return id.Name + "." + t.Sel.Name
		}
		return t.Sel.Name
	case *ast.Ellipsis:
		return "..." + canonicalType(t.Elt, imports)
	case *ast.InterfaceType:
		return "interface{}"
	}
	return "<unsupported>"
}

func importAliases(file *ast.File) map[string]string {
	aliases := map[string]string{}
	for _, spec := range file.Imports {
		imported := strings.Trim(spec.Path.Value, `"`)
		name := pathpkg.Base(imported)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "_" || name == "." {
			continue
		}
		aliases[name] = imported
	}
	return aliases
}

func findDirective(doc *ast.CommentGroup) (kind, arg string, ok bool) {
	for _, comment := range doc.List {
		text := strings.TrimSpace(strings.TrimPrefix(comment.Text, "//"))
		if value, ok := matchDirective(text, handleDirective); ok {
			return AdapterCLI, value, true
		}
		if value, ok := matchDirective(text, routeDirective); ok {
			return AdapterHTTP, value, true
		}
	}
	return "", "", false
}

func matchDirective(text, directive string) (string, bool) {
	if !strings.HasPrefix(text, directive) {
		return "", false
	}
	rest := text[len(directive):]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// parseRoute 解析 "METHOD /path"；method 用大写，"*" 表示任意方法。
func parseRoute(s string) (method, route string, err error) {
	fields := strings.Fields(s)
	if len(fields) != 2 {
		return "", "", fmt.Errorf("路由必须写成 \"METHOD /path\"：%q", s)
	}
	method = strings.ToUpper(fields[0])
	route = fields[1]
	if method == "" || !strings.HasPrefix(route, "/") {
		return "", "", fmt.Errorf("路由必须写成 \"METHOD /path\"：%q", s)
	}
	return method, route, nil
}

func handlerKey(h Handler) string {
	if h.Kind == AdapterHTTP {
		return "http\x00" + h.Method + " " + h.Path
	}
	return h.Kind + "\x00" + h.Command
}

func wiringKey(h wiringHandler) string {
	if h.Kind == AdapterHTTP {
		return "http\x00" + h.Method + " " + h.Path
	}
	return h.Kind + "\x00" + h.Command
}

// usedWiringHandlers 返回实际被命令/路由分发的 handler，供 wire 结果报告。
func usedWiringHandlers(w wiringConfig) []wiringHandler {
	byCommand := map[string]wiringHandler{}
	byRoute := map[string]wiringHandler{}
	for _, h := range w.Handlers {
		switch h.Kind {
		case AdapterCLI:
			byCommand[h.Command] = h
		case AdapterHTTP:
			byRoute[h.Method+" "+h.Path] = h
		}
	}
	var out []wiringHandler
	seen := map[string]bool{}
	for _, command := range w.Commands {
		if h, ok := byCommand[command]; ok && !seen[wiringKey(h)] {
			seen[wiringKey(h)] = true
			out = append(out, h)
		}
	}
	for _, route := range w.Routes {
		method, path, err := parseRoute(route)
		if err != nil {
			continue
		}
		if h, ok := byRoute[method+" "+path]; ok && !seen[wiringKey(h)] {
			seen[wiringKey(h)] = true
			out = append(out, h)
		}
	}
	return out
}

func describeHandler(h Handler) string {
	if h.Kind == AdapterHTTP {
		return "route " + h.Method + " " + h.Path
	}
	return "command " + h.Command
}

// findGoModule 从 dir 向上找最近的 go.mod，返回模块根、模块路径和是否找到。
func findGoModule(dir string) (root, module string, ok bool) {
	for {
		if b, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			module = modulePath(string(b))
			if module != "" {
				return dir, module, true
			}
			return "", "", false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false
		}
		dir = parent
	}
}

func modulePath(gomod string) string {
	for _, line := range strings.Split(gomod, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`)
		}
	}
	return ""
}

// routeCondition 生成 wiredHTTP 中的匹配条件；第二个返回值表示是否用到 strings。
func routeCondition(method, path string) (string, bool) {
	var parts []string
	if method != "" && method != "*" {
		parts = append(parts, "r.Method == "+strconv.Quote(method))
	}
	usesStrings := false
	if strings.HasSuffix(path, "*") {
		prefix := strings.TrimSuffix(path, "*")
		if prefix != "" {
			parts = append(parts, "strings.HasPrefix(r.URL.Path, "+strconv.Quote(prefix)+")")
			usesStrings = true
		}
	} else {
		parts = append(parts, "r.URL.Path == "+strconv.Quote(path))
	}
	if len(parts) == 0 {
		return "true", usesStrings
	}
	return strings.Join(parts, " && "), usesStrings
}

// aliasFor 为每个导入模块分配稳定别名，避免与 io/os/http/strings 冲突。
func importAliasesFor(imports []string) map[string]string {
	aliases := map[string]string{}
	for i, imported := range imports {
		if i == 0 {
			aliases[imported] = "unitpkg"
		} else {
			aliases[imported] = fmt.Sprintf("unitpkg%d", i+1)
		}
	}
	return aliases
}

// writeWiredFile 根据 wiring.json 生成分发：有 handler 的入口直接调用单元，
// 其余入口回退到 wired_impl.go 的 glue。
func writeWiredFile(dir string, w wiringConfig, needFallback bool) error {
	byCommand := map[string]wiringHandler{}
	byRoute := map[string]wiringHandler{}
	for _, h := range w.Handlers {
		switch h.Kind {
		case AdapterCLI:
			byCommand[h.Command] = h
		case AdapterHTTP:
			byRoute[h.Method+" "+h.Path] = h
		}
	}
	type routeDispatch struct {
		condition string
		handler   wiringHandler
	}
	usedImports := map[string]bool{}
	var routeLines []routeDispatch
	usesStrings := false
	for _, command := range w.Commands {
		if h, ok := byCommand[command]; ok {
			usedImports[h.Import] = true
		}
	}
	for _, route := range w.Routes {
		method, path, err := parseRoute(route)
		if err != nil {
			return err
		}
		h, ok := byRoute[method+" "+path]
		if !ok {
			continue
		}
		usedImports[h.Import] = true
		condition, needsStrings := routeCondition(method, path)
		if needsStrings {
			usesStrings = true
		}
		routeLines = append(routeLines, routeDispatch{condition: condition, handler: h})
	}
	imports := make([]string, 0, len(usedImports))
	for imported := range usedImports {
		if imported != "" {
			imports = append(imports, imported)
		}
	}
	sort.Strings(imports)
	aliases := importAliasesFor(imports)

	var b strings.Builder
	b.WriteString("// 由 golang-anything 生成；分发到单元的 handler 或 wired_impl.go 的 glue。\npackage main\n\nimport (\n")
	b.WriteString("\t\"io\"\n\t\"net/http\"\n\t\"os\"\n")
	if usesStrings {
		b.WriteString("\t\"strings\"\n")
	}
	for _, imported := range imports {
		fmt.Fprintf(&b, "\t%s %q\n", aliases[imported], imported)
	}
	b.WriteString(")\n\nvar (\n\t_ = io.EOF\n\t_ = os.Stdin\n\t_ = http.MethodGet\n)\n\n")
	b.WriteString("func runWired(args []string) (bool, int) {\n\tif len(args) == 0 {\n\t\treturn false, 0\n\t}\n\tswitch args[0] {\n")
	for _, command := range w.Commands {
		if h, ok := byCommand[command]; ok {
			fmt.Fprintf(&b, "\tcase %q:\n\t\treturn true, %s.%s(args[1:], os.Stdin, os.Stdout, os.Stderr)\n", command, aliases[h.Import], h.Func)
		} else {
			fmt.Fprintf(&b, "\tcase %q:\n\t\treturn handleWired(args[0], args[1:], os.Stdin, os.Stdout, os.Stderr)\n", command)
		}
	}
	b.WriteString("\t}\n\treturn false, 0\n}\n\nfunc wiredHTTP(w http.ResponseWriter, r *http.Request) bool {\n")
	if len(routeLines) > 0 {
		b.WriteString("\tswitch {\n")
		for _, dispatch := range routeLines {
			fmt.Fprintf(&b, "\tcase %s:\n\t\t%s.%s(w, r)\n\t\treturn true\n", dispatch.condition, aliases[dispatch.handler.Import], dispatch.handler.Func)
		}
		b.WriteString("\t}\n")
	}
	if needFallback {
		b.WriteString("\treturn handleWiredHTTP(w, r)\n")
	} else {
		b.WriteString("\treturn false\n")
	}
	b.WriteString("}\n")
	return os.WriteFile(filepath.Join(dir, "wired.go"), []byte(b.String()), 0o644)
}

// syncAppGoMod 写入前门 go.mod，并只为实际分发的 handler 添加 require/replace。
func syncAppGoMod(dir string, w wiringConfig) error {
	modules := map[string]string{}
	for _, h := range usedWiringHandlers(w) {
		if h.Import != "" {
			modules[h.Import] = h.Replace
		}
	}
	names := make([]string, 0, len(modules))
	for name := range modules {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("module golang-anything.local/app\n\ngo 1.22\n")
	if len(names) > 0 {
		b.WriteString("\nrequire (\n")
		for _, name := range names {
			fmt.Fprintf(&b, "\t%s v0.0.0\n", name)
		}
		b.WriteString(")\n\nreplace (\n")
		for _, name := range names {
			fmt.Fprintf(&b, "\t%s => %s\n", name, modules[name])
		}
		b.WriteString(")\n")
	}
	return os.WriteFile(filepath.Join(dir, "go.mod"), []byte(b.String()), 0o644)
}
