package gotarget

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// runtimeCheck 是 rust-anything `gate` 的 runtime 检查的 Go 对应：端口必须自己
// 算出结果，不能加载插件/共享库，也不能读端口目录之外的文件（原程序、别的项目）。
// 启动子进程由 spawns 检查拒绝；录制文件本身由 literals 检查拒绝。
func runtimeCheck(files []string) Check {
	var found []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, f, b, 0)
		if err != nil {
			continue
		}
		imports := importNames(parsed)
		ast.Inspect(parsed, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg := runtimePackage(sel.X, imports)
			if pkg == "" {
				return true
			}
			line := fset.Position(call.Pos()).Line
			switch pkg + "." + sel.Sel.Name {
			case "plugin.Open", "syscall.Dlopen", "syscall.LoadLibrary":
				found = append(found, fmt.Sprintf("%s:%d 加载插件或共享库", rel(f), line))
			case "os.Open", "os.OpenFile", "os.ReadFile", "ioutil.ReadFile":
				if len(call.Args) == 0 {
					return true
				}
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				path, err := strconv.Unquote(lit.Value)
				if err == nil && outsidePortPath(path) {
					found = append(found, fmt.Sprintf("%s:%d 读取端口外的文件 %q", rel(f), line, path))
				}
			}
			return true
		})
	}
	if len(found) == 0 {
		return Check{Name: "runtime", Passed: true,
			Detail: "不加载插件/共享库，不读端口外的文件；启动程序由 spawns 检查"}
	}
	return Check{Name: "runtime", Passed: false,
		Detail: "端口必须自己算出结果，不能运行原程序或读它的文件：\n" + strings.Join(found, "\n"),
		Fix:    "删掉加载库/读外部文件的代码；输入从参数来"}
}

// importNames 把文件里的 import 本地名映射到包路径（处理别名）。
func importNames(f *ast.File) map[string]string {
	out := map[string]string{}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path
		if i := strings.LastIndexByte(path, '/'); i >= 0 {
			name = path[i+1:]
		}
		if imp.Name != nil {
			name = imp.Name.Name
		}
		out[name] = path
	}
	return out
}

// runtimePackage 返回选择器左边的包路径（只认会影响 runtime 检查的几个包）。
func runtimePackage(expr ast.Expr, imports map[string]string) string {
	id, ok := expr.(*ast.Ident)
	if !ok {
		return ""
	}
	path := imports[id.Name]
	switch path {
	case "plugin", "syscall", "os", "io/ioutil":
		return path
	}
	return ""
}

func outsidePortPath(p string) bool {
	if p == "" {
		return false
	}
	if filepath.IsAbs(p) {
		return true
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	return clean == ".." || strings.HasPrefix(clean, "../")
}
