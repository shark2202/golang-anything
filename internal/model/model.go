package model

import (
	"encoding/json"
	"fmt"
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
	// Native 是源语言的参数类型拼写（C#/Swift 用来生成宿主 wrapper 或录制驱动）。
	Native string `json:"native,omitempty"`
	// Label 是 Swift 的外部参数标签；空表示 `_`。
	Label string `json:"label,omitempty"`
}

// Func 是单元中一个导出的函数，已映射到类型方言。
type Func struct {
	Name    string  `json:"name"`    // 源名称
	GoName  string  `json:"goName"`  // 端口声明的 Go 标识符
	Params  []Param `json:"params"`  // 无参数时为 nil
	Results []Type  `json:"results"` // 成功结果，不含尾部 error
	// NativeResults 是源语言的返回类型拼写，与 Results 一一对应。
	NativeResults []string `json:"nativeResults,omitempty"`
	Fallible      bool     `json:"fallible"` // 端口返回尾部 error
	Static        bool     `json:"static,omitempty"`
	Receiver      string   `json:"receiver,omitempty"` // Java 类或 Python 模块
	Doc           string   `json:"doc,omitempty"`
	Line          int      `json:"line,omitempty"`
	Kept          string   `json:"kept,omitempty"` // 非空：留在源语言
	// Async 表示源函数是异步的。Go 端口仍是同步函数；回桥把结果放进
	// 任务，宿主 wrapper 返回 Promise / awaitable / CompletableFuture。
	Async bool `json:"async,omitempty"`
	// Generator 表示源函数是生成器。Results 的第 0 项是元素类型，
	// 但 Go 端口返回的是 `func() (T, bool, error)`（见 Type.Stream）。
	Generator bool `json:"generator,omitempty"`
	// Calls 是函数体里的调用名（源码写法：`helper`、`Class.method`）。只用于
	// bridge 的状态外泄分析，不写进 manifest（与 rust 的 serde(skip) 相同）。
	Calls []string `json:"-"`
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
	Lang    Lang    `json:"lang"`
	Path    string  `json:"path"` // 相对仓库根目录，使用正斜杠
	Module  string  `json:"module"`
	Package string  `json:"package"`
	Lines   int     `json:"lines"`
	Text    string  `json:"-"` // 源文本，用于密度评分
	Funcs   []Func  `json:"functions"`
	Classes []Class `json:"classes,omitempty"`
	Risks   []Risk  `json:"risks,omitempty"`
}

// Field 是桥上可读写的一个类字段。Python/Node 用属性（property/getter）保持
// 原来的属性访问；Java 的 public 字段无法拦截，因此带 public 字段的类留在
// 源语言。
type Field struct {
	Name    string `json:"name"`
	GoName  string `json:"goName"`
	Type    Type   `json:"type"`
	Mutable bool   `json:"mutable,omitempty"`
	Line    int    `json:"line,omitempty"`
}

// EnumMember 是自定义枚举的一个成员。Name 是源语言里的名字，Value 是底层值
// （目前桥只承载字符串底层值）。
type EnumMember struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Class 是一个跨桥的类或自定义枚举。实例以不透明句柄跨过 C ABI / WASM；
// 方法、构造和字段都由回桥分派，宿主 wrapper 保持原来的类/方法 API。
type Class struct {
	Name        string       `json:"name"`
	GoName      string       `json:"goName"`
	Kind        string       `json:"kind,omitempty"` // "" 表示类；"enum" 表示枚举
	Line        int          `json:"line,omitempty"`
	Constructor []Param      `json:"constructor,omitempty"`
	Methods     []Func       `json:"methods,omitempty"`
	Fields      []Field      `json:"fields,omitempty"`
	EnumMembers []EnumMember `json:"enumMembers,omitempty"`
	Kept        string       `json:"kept,omitempty"`
}

// Bridgeable 报告整个类能否跨桥。句柄协议要求指针语义、可桥接的构造参数、
// 方法参数/结果和字段类型；枚举只承载字符串值。
func (c Class) Bridgeable() (bool, string) {
	if c.Kept != "" {
		return false, c.Kept
	}
	if c.Name == "" || c.GoName == "" {
		return false, "类没有名字"
	}
	switch c.Kind {
	case "enum":
		if len(c.EnumMembers) == 0 {
			return false, "枚举没有成员"
		}
		for _, m := range c.EnumMembers {
			if m.Name == "" {
				return false, "枚举成员没有名字"
			}
		}
		return true, ""
	case "", "class":
		for _, p := range c.Constructor {
			if ok, why := p.Type.Bridgeable(); !ok {
				return false, "构造参数 " + p.Name + ": " + why
			}
		}
		for _, fn := range c.Methods {
			if fn.Kept != "" {
				return false, "方法 " + fn.Name + ": " + fn.Kept
			}
			if reservedMember(fn.Name) {
				return false, "方法 " + fn.Name + " 与生成的句柄 close/dispose API 冲突"
			}
			for _, p := range fn.Params {
				if ok, why := p.Type.Bridgeable(); !ok {
					return false, "方法 " + fn.Name + " 参数 " + p.Name + ": " + why
				}
			}
			for _, r := range fn.Results {
				if ok, why := r.Bridgeable(); !ok {
					return false, "方法 " + fn.Name + " 返回值: " + why
				}
			}
		}
		for _, f := range c.Fields {
			if ok, why := f.Type.Bridgeable(); !ok {
				return false, "字段 " + f.Name + ": " + why
			}
			if reservedMember(f.Name) {
				return false, "字段 " + f.Name + " 与生成的句柄 close/dispose API 冲突"
			}
		}
		return true, ""
	}
	return false, "未知类类型 " + c.Kind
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
	Classes       []Class  `json:"classes,omitempty"`
	ErrorMessages bool     `json:"errorMessages,omitempty"`
	PortFiles     []string `json:"portFiles,omitempty"`
	Kept          []Kept   `json:"kept,omitempty"`
	// IgnoreKeyOrder 记录 `record --ignore-key-order` 的请求。Go 的 map 总是按键
	// 比较，所以这是对目标语义的确认，不是开关；写进 manifest 让设置可见。
	IgnoreKeyOrder bool `json:"ignoreKeyOrder,omitempty"`
	// FloatTolerance 是录制时 `record --float-tolerance` 的选择，与 rust-anything 的
	// manifest.float_tolerance 同名。gate 拿它和 recorded-from.json 里保存的值对账：
	// 录制之后再放宽比较必须被发现，而不是悄悄放过差异。
	FloatTolerance *float64 `json:"float_tolerance,omitempty"`
	// LegacyRecording 标记一份在 rust 记录指纹之前做好的录制（rust 的
	// manifest.legacy_recording）：没有 recorded-from 指纹时按现状使用，并在 gate 的
	// notes 里写明。
	LegacyRecording bool `json:"legacy_recording,omitempty"`
	// EndState 是端口走完之后原代码的去向（replace/bindings/scaffold），由
	// `bridge --end-state` 写入；与 rust-anything 的 manifest.end_state 同名。
	EndState string `json:"end_state,omitempty"`
	// Batches 是 `bridge --batch function:param` 生成的批处理类：同一个函数在一组
	// 参数值上运行，数据留在 Go 侧并用多核处理。
	Batches []Batch `json:"batches,omitempty"`
}

// Batch 是一个批处理类：Function 的第 Param 个参数作为被批量处理的值。
type Batch struct {
	Function string `json:"function"`
	Param    string `json:"param"`
}

// EndStates 是 end-state 的取值，与 rust-anything 的 bridge::EndState 相同：
// replace 在切换后删掉原实现，bindings 让调用方长期通过绑定使用，scaffold 在切换时删掉绑定。
var EndStates = []string{"replace", "bindings", "scaffold"}

// CheckEndState 校验 --end-state 的取值。
func CheckEndState(v string) error {
	for _, s := range EndStates {
		if v == s {
			return nil
		}
	}
	return fmt.Errorf("--end-state %q 不支持；可选 %s", v, strings.Join(EndStates, "、"))
}

// LibName 是端口库的名字：Go 包名，和源文件名无关。
func (m Manifest) LibName() string {
	return strings.ReplaceAll(m.Package, "-", "_")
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
	// Loosened 是录制时允许的比较放宽；旧录制没有这个快照（nil），此时不参与对账。
	Loosened *RecordedLoosening `json:"loosened,omitempty"`
	Pin      *pin.Config        `json:"pinClock,omitempty"`
	Coverage *Coverage          `json:"coverage,omitempty"`
	// Dropped 是录制时驱动没能给出结果的用例数（结果无法编码，或原程序结束了运行）。
	Dropped    int    `json:"dropped,omitempty"`
	RecordedAt string `json:"recordedAt"`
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

// reservedMember reports names the generated host wrappers already use for
// handle lifecycle. A source member with the same name cannot keep its API
// through the proxy, so the class stays in its source language.
func reservedMember(name string) bool {
	switch name {
	case "close", "dispose", "_ga_from":
		return true
	}
	return false
}

// EndStateName 是 end-state 的序列化名（rust bridge::EndState::name）。
func EndStateName(state string) string { return state }

// EndStateAfterCutOver 是端口匹配后还要做什么（rust bridge::EndState::after_cut_over）。
func EndStateAfterCutOver(state string) string {
	switch state {
	case "replace":
		return "delete the original once callers use the Go"
	case "bindings":
		return "the bindings stay as public API: version and document them"
	case "scaffold":
		return "delete the bindings at cut-over"
	}
	return ""
}

// RecordedLoosening 是录制时记录下的比较放宽（rust 的 recorded-from.json "loosened"）。
// gate 用它发现 record 之后被改动过的设置；旧录制没有这个快照，不能凭空判它被改过。
type RecordedLoosening struct {
	FloatTolerance *float64 `json:"floatTolerance,omitempty"`
	IgnoreKeyOrder bool     `json:"ignoreKeyOrder"`
}
