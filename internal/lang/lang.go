// Package lang 是源语言适配器注册表。Python 和 Java 的解析器在
// internal/pyparse、internal/javaparse；其余语言在这里实现，统一走
// Parse / SourceRoot / Record 三个入口。
package lang

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"golang-anything/internal/model"
	"golang-anything/internal/pin"
	"golang-anything/internal/sandbox"
)

// Options 是各语言驱动可用的运行时路径；空字符串表示使用 PATH。
type Options struct {
	Timeout time.Duration
	Node    string
	Ruby    string
	Clang   string
	Php     string
	Pwsh    string
	Kotlin  string
	Dotnet  string
	Swift   string
	// Pin 与 PinDir 固定原始运行时的时钟和随机种子；目前 Node 驱动使用。
	Pin    *pin.Config
	PinDir string
	// Module 让 TypeScript/JavaScript 驱动导入这个模块（如构建产物）而不是
	// 源文件；ResolveFrom 让 Node 从该目录的 node_modules 解析 npm 包；
	// NodeArgs 是额外的 node 参数。其他语言不支持这些选项。
	Module      string
	ResolveFrom string
	NodeArgs    []string
	// CoverageDir 让 Node 把 V8 覆盖写到该目录（NODE_V8_COVERAGE）。
	CoverageDir string
	// Sandbox 非空时把原程序放进受限进程；目前 TS/JS 驱动使用。
	Sandbox *sandbox.Options
}

// Adapter 是一种源语言的适配器。
type Adapter interface {
	Lang() model.Lang
	Extensions() []string
	Parse(relPath string, src []byte) model.Unit
	SourceRoot(root, relPath string) string
	Record(work string, m model.Manifest, casesIn, out string, opts Options) error
}

var adapters = map[model.Lang]Adapter{}

func register(a Adapter) { adapters[a.Lang()] = a }

func init() {
	register(tsAdapter{})
	register(rubyAdapter{})
}

// Get 返回一种已注册语言的适配器。
func Get(l model.Lang) (Adapter, bool) {
	a, ok := adapters[l]
	return a, ok
}

// Detect 根据扩展名判断语言；Python/Java/C# 由调用方先处理。
func Detect(relPath string) (model.Lang, bool) {
	ext := strings.ToLower(filepath.Ext(relPath))
	for _, a := range adapters {
		for _, e := range a.Extensions() {
			if e == ext {
				return a.Lang(), true
			}
		}
	}
	return "", false
}

// Parse 调用已注册语言的解析器。
func Parse(l model.Lang, relPath string, src []byte) (model.Unit, error) {
	a, ok := adapters[l]
	if !ok {
		return model.Unit{}, fmt.Errorf("尚不支持的源语言：%s", l)
	}
	return a.Parse(relPath, src), nil
}

// SourceRoot 返回该语言的导入根目录。
func SourceRoot(l model.Lang, root, relPath string) string {
	if a, ok := adapters[l]; ok {
		return a.SourceRoot(root, relPath)
	}
	return root
}

// Record 运行该语言的录制驱动。
func Record(l model.Lang, work string, m model.Manifest, casesIn, out string, opts Options) error {
	a, ok := adapters[l]
	if !ok {
		return fmt.Errorf("record 尚不支持 %s", l)
	}
	return a.Record(work, m, casesIn, out, opts)
}

// Languages 返回已注册语言，按固定顺序。
func Languages() []model.Lang {
	order := []model.Lang{model.Ts, model.Python, model.C, model.Ruby, model.Java, model.Kotlin, model.Php, model.Csharp, model.Powershell}
	var out []model.Lang
	for _, l := range order {
		if _, ok := adapters[l]; ok {
			out = append(out, l)
		}
	}
	return out
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func isNumberText(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' || s[0] == '+' {
		i++
	}
	digits := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			digits++
			continue
		}
		if c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' || c == 'x' || c == 'X' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' {
			continue
		}
		return false
	}
	return digits > 0
}
