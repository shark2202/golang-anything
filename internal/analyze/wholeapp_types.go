package analyze

// WholeApp 是 `analyze --whole-app` 的附加计划，嵌入普通 analyze JSON 的
// `whole_app` 字段（rust-anything 的 Report 也是这样）。
//
// Go 扩展：Dependency.GoModule 记录对照表给出的 Go 模块（rust-anything 的
// `crates` 字段保留 Rust crate 名）；顶层 analyze 仍保留 target/root/
// file_units。除这些扩展外，字段名和嵌套形状与 rust-anything 相同。
type WholeApp struct {
	// Shape 是 `cli`、`server` 或 `library`：前门需要什么形态。
	Shape string `json:"shape"`
	// EntryPoints 是清单和代码里发现的入口。
	EntryPoints []WholeAppEntryPoint `json:"entry_points"`
	// Dependencies 是每个外部依赖（导入的或只在清单声明的）。
	Dependencies []WholeAppDependency `json:"dependencies"`
	// Pieces 是移植批次：互相导入的单元一起移动。
	Pieces []WholeAppPiece `json:"pieces"`
	// Decisions 是移植前要问用户的问题，按顺序编号。
	Decisions []WholeAppDecision `json:"decisions"`
}

// WholeAppEntryPoint 是一个应用入口。
type WholeAppEntryPoint struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Name     string `json:"name,omitempty"`
	Evidence string `json:"evidence"`
}

// WholeAppDependency 是一个外部依赖及它在目标语言中的对应物。
type WholeAppDependency struct {
	// Name 是清单里的拼写；没有声明时是代码导入的拼写。
	Name string `json:"name"`
	// Names 是同一个库的所有拼写（如 yaml 与 pyyaml）。
	Names []string `json:"names"`
	// Declared 表示清单（package.json、pyproject、go.mod、Gemfile、pom.xml
	// 等）声明的运行时依赖。
	Declared bool `json:"declared"`
	// UsedBy 是导入它的单元数。
	UsedBy int `json:"used_by"`
	// Crates 是对照表里的目标 crate；null 表示没有这一行。
	Crates *string `json:"crates"`
	// Fit 是 good、partial、none 或 unknown。
	Fit  string `json:"fit"`
	Note string `json:"note"`
	// GoModule 是 Go 扩展：同一个对照表行给出的 Go 模块路径。
	GoModule string `json:"go_module,omitempty"`
}

// WholeAppPiece 是一批一起移植的单元。
type WholeAppPiece struct {
	Wave    int      `json:"wave"`
	Units   []string `json:"units"`
	LOC     int      `json:"loc"`
	Tangled bool     `json:"tangled"`
}

// WholeAppDecision 是移植前需要用户确认的问题。
type WholeAppDecision struct {
	ID             string `json:"id"`
	Topic          string `json:"topic"`
	Question       string `json:"question"`
	Recommendation string `json:"recommendation"`
}
