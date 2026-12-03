package gotarget

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	runtimeLoadCall = regexp.MustCompile(`\b(?:plugin\.Open|syscall\.Dlopen|syscall\.LoadLibrary)\s*\(`)
	runtimeFileRead = regexp.MustCompile(`\b(?:os|ioutil)\.(?:Open|OpenFile|ReadFile)\s*\(\s*"([^"]*)"`)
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
		text := string(b)
		for _, loc := range runtimeLoadCall.FindAllStringIndex(text, -1) {
			found = append(found, fmt.Sprintf("%s:%d 加载插件/共享库", rel(f), lineAt(text, loc[0])))
		}
		for _, m := range runtimeFileRead.FindAllStringSubmatchIndex(text, -1) {
			path := text[m[2]:m[3]]
			if !outsidePortPath(path) {
				continue
			}
			found = append(found, fmt.Sprintf("%s:%d 读取端口外的文件 %q", rel(f), lineAt(text, m[0]), path))
		}
	}
	if len(found) == 0 {
		return Check{Name: "runtime", Passed: true,
			Detail: "不加载插件/共享库，不读端口外的文件；启动程序由 spawns 检查"}
	}
	return Check{Name: "runtime", Passed: false,
		Detail: "端口必须自己算出结果，不能运行原程序或读它的文件：\n" + strings.Join(found, "\n"),
		Fix:    "删掉加载库/读外部文件的代码；输入从参数来"}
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

func lineAt(text string, offset int) int {
	if offset > len(text) {
		offset = len(text)
	}
	return strings.Count(text[:offset], "\n") + 1
}
