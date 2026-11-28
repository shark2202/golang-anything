package model

import "encoding/json"

// Param 是一个源参数。
type Param struct {
	Name       string `json:"name"`
	Type       Type   `json:"type"`
	HasDefault bool   `json:"hasDefault,omitempty"`
	Variadic   bool   `json:"variadic,omitempty"`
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
type Risk struct {
	Title    string `json:"title"`
	Severity string `json:"severity"` // high、medium 或 low
	Line     int    `json:"line"`
	Count    int    `json:"count"`
	Text     string `json:"text,omitempty"`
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
	Schema      string `json:"schema"`
	Lang        Lang   `json:"lang"`
	Root        string `json:"root"`       // 仓库绝对根目录
	Unit        string `json:"unit"`       // 相对源文件
	SourceRoot  string `json:"sourceRoot"` // 源语言导入解析的绝对目录
	Module      string `json:"module"`     // Python 点分模块或 Java 全限定类名
	Package     string `json:"package"`    // Go 包名
	GoModule    string `json:"goModule"`   // Go 模块路径
	SourceLines int    `json:"sourceLines"`
	Functions   []Func `json:"functions"`
	Kept        []Kept `json:"kept,omitempty"`
}

// RecordedFrom 保存原始程序和录制用例的指纹。
type RecordedFrom struct {
	Schema         string  `json:"schema"`
	Lang           Lang    `json:"lang"`
	Unit           string  `json:"unit"`
	SourceHash     string  `json:"sourceHash"`
	CasesHash      string  `json:"casesHash"`
	Cases          int     `json:"cases"`
	FloatTolerance float64 `json:"floatTolerance,omitempty"`
	RecordedAt     string  `json:"recordedAt"`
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
