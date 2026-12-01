package model

import (
	"encoding/json"
	"strings"

	"golang-anything/internal/pin"
)

// Param 是一个源参数。
type Param struct {
	Name       string `json:"name"`
	Type       Type   `json:"type"`
	HasDefault bool   `json:"hasDefault,omitempty"`
	// Default 是默认值的源码字面量，保留给宿主 wrapper 还原调用签名。
	// 只保存能直接写回的简单字面量；其他表达式留空。
	Default  string `json:"default,omitempty"`
	Variadic bool   `json:"variadic,omitempty"`
}

// Func 是单元中一个导出的函数，已映射到类型方言。
type Func struct {
	Name     string  `json:"name"`     // 源名称
	GoName   string  `json:"goName"`   // 端口声明的 Go 标识符
	Params   []Param `json:"params"`   // 无参数时为 nil
	Results  []Type  `json:"results"`  // 成功结果，不含尾部 error
	Fallible bool    `json:"fallible"` // 端口返回尾部 error
	Static   bool    `json:"static,omitempty"`
	Receiver string  `json:"receiver,omitempty"` // Java 类或 Python 模块
	Doc      string  `json:"doc,omitempty"`
	Line     int     `json:"line,omitempty"`
	Kept     string  `json:"kept,omitempty"` // 非空：留在源语言
}

// Bridgeable 报告每个参数和结果是否都能跨到 Go。
func (f Func) Bridgeable() (bool, string) {
	if f.Kept != "" {
		return false, f.Kept
	}
	for _, p := range f.Params {
		if ok, why := p.Type.Bridgeable(); !ok {
			return false, why
		}
	}
	for _, r := range f.Results {
		if ok, why := r.Bridgeable(); !ok {
			return false, why
		}
	}
	return true, ""
}

// Risk 是源语言中存在、而 Go 行为不同的语义风险。
//
// Risk 和 Samples 是 rust-anything 的风险形状（kebab-case 枚举和 `file:line`
// 样本）；Title、Line、Text 是 Go 目标的扩展，保留行号与中文标题。Samples
// 由 analyze 汇总，每个文件给出一个首次出现位置。
type Risk struct {
	Title    string   `json:"title"`
	Risk     string   `json:"risk,omitempty"`
	Severity string   `json:"severity"` // high、medium 或 low
	Line     int      `json:"line"`
	Count    int      `json:"count"`
	Text     string   `json:"text,omitempty"`
	Samples  []string `json:"samples,omitempty"`
	// Lines 是解析器记录的全部命中行；analyze 用它生成 path:line 样本。
	Lines []int `json:"-"`
}

// Unit 是一个源文件的导出和风险。
type Unit struct {
	Lang    Lang   `json:"lang"`
	Path    string `json:"path"` // 相对仓库根目录，使用正斜杠
	Module  string `json:"module"`
	Package string `json:"package"`
	Lines   int    `json:"lines"`
	Text    string `json:"-"` // 源文本，用于密度评分
	Funcs   []Func `json:"functions"`
	Risks   []Risk `json:"risks,omitempty"`
}

// Kept 是留在源语言中的函数及其原因。
type Kept struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Line   int    `json:"line,omitempty"`
}

// Manifest 写入端口目录，由 record、diff 和 gate 读取。
type Manifest struct {
	Schema string `json:"schema"`
	// Target 是端口的目标语言。rust-anything 的 manifest 隐含 Rust；Go 端口写明
	// "go"，让工具能区分两份同构的 JSON。
	Target      string `json:"target,omitempty"`
	Lang        Lang   `json:"lang"`
	Root        string `json:"root"`       // 仓库绝对根目录
	Unit        string `json:"unit"`       // 相对源文件
	SourceRoot  string `json:"sourceRoot"` // 源语言导入解析的绝对目录
	Module      string `json:"module"`     // Python 点分模块或 Java 全限定类名
	Package     string `json:"package"`    // Go 包名
	GoModule    string `json:"goModule"`   // Go 模块路径
	SourceLines int    `json:"sourceLines"`
	// Kind 是回桥产物。空表示纯 Go 包；"c-shared" 表示同时生成 C ABI 共享库。
	Kind          string   `json:"kind,omitempty"`
	Functions     []Func   `json:"functions"`
	ErrorMessages bool     `json:"errorMessages,omitempty"`
	PortFiles     []string `json:"portFiles,omitempty"`
	Kept          []Kept   `json:"kept,omitempty"`
	// IgnoreKeyOrder 记录 `record --ignore-key-order` 的请求。Go 的 map 总是按键
	// 比较，所以这是对目标语义的确认，不是开关；写进 manifest 让设置可见。
	IgnoreKeyOrder bool `json:"ignoreKeyOrder,omitempty"`
}

// LibName 是端口库的名字：Go 包名，和源文件名无关。
func (m Manifest) LibName() string {
	return strings.ReplaceAll(m.Package, "-", "_")
}

// RecordedFrom 保存原始程序和录制用例的指纹。
type RecordedFrom struct {
	Schema         string      `json:"schema"`
	Lang           Lang        `json:"lang"`
	Unit           string      `json:"unit"`
	SourceHash     string      `json:"sourceHash"`
	CasesHash      string      `json:"casesHash"`
	Cases          int         `json:"cases"`
	FloatTolerance float64     `json:"floatTolerance,omitempty"`
	Pin            *pin.Config `json:"pinClock,omitempty"`
	Coverage       *Coverage   `json:"coverage,omitempty"`
	RecordedAt     string      `json:"recordedAt"`
}

// Coverage 是录制用例跑过的原始程序行覆盖。
type Coverage struct {
	Lines   int            `json:"lines"`
	Reached int            `json:"reached"`
	Files   []CoverageFile `json:"files,omitempty"`
}

// CoverageFile 是单个文件的行覆盖；Missed 是未执行的行区间（如 "3-5, 9"）。
type CoverageFile struct {
	File    string `json:"file"`
	Lines   int    `json:"lines"`
	Reached int    `json:"reached"`
	Missed  string `json:"missed,omitempty"`
}

// Case 是一次录制调用。Args 和 Kwargs 是原生 Go 值；写出时经过
// 标记编解码器。
type Case struct {
	Fn     string          `json:"fn"`
	Args   []any           `json:"args"`
	Kwargs map[string]any  `json:"kwargs,omitempty"`
	OK     json.RawMessage `json:"ok,omitempty"`
	Err    *string         `json:"err,omitempty"`
}
