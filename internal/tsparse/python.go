package tsparse

import "strings"

// Param is one parameter as the grammar sees it. Type and Default are source
// text; mapping them to the model dialect is the caller's job.
type Param struct {
	Name         string
	Type         string
	HasType      bool
	Default      string
	HasDefault   bool
	Variadic     bool
	KeywordOnly  bool
	Optional     bool
	Destructured bool
	This         bool
}

// Func is one top-level function declaration.
type Func struct {
	Name       string
	Line       int
	Params     []Param
	Return     string // annotation text, without the leading `:` or `->`
	HasReturn  bool
	Async      bool
	Generator  bool
	Generic    bool
	Static     bool
	Public     bool
	Receiver   string
	Decorators []string
	Body       string
	Throws     bool
	Native     bool // no body (Java native/abstract, TS declaration)
	// Calls 是函数体里调用/引用的函数名，按源码写法保存（`helper`、`Class.method`）；
	// bridge 用它把「读应用状态」的阻塞传给调用者。
	Calls []string
	// Locals 是方法体里声明的局部名字（Java 的静态字段读取要排除它们）。
	Locals []string
}

// PythonFile is the top level of a Python module.
type PythonFile struct {
	Funcs  []Func
	All    []string // names from a non-empty __all__
	HasAll bool
}

// Python extracts top-level `def`/`async def` declarations and `__all__`.
//
// Nested functions are ignored, matching the old line scanner. Decorated
// definitions are unwrapped; the decorator texts are kept in source order.
func (f *File) Python() PythonFile {
	var out PythonFile
	seen := map[string]bool{}
	for _, node := range f.TopLevel() {
		def := node
		var decorators []string
		if f.Type(node) == "decorated_definition" {
			for i := 0; i < node.NamedChildCount(); i++ {
				c := node.NamedChild(i)
				switch f.Type(c) {
				case "decorator":
					decorators = append(decorators, f.Text(c))
				case "function_definition":
					def = c
				}
			}
		}
		switch f.Type(def) {
		case "function_definition":
			fn := f.pythonFunc(def, decorators)
			if fn.Name == "" || seen[fn.Name] {
				continue
			}
			seen[fn.Name] = true
			out.Funcs = append(out.Funcs, fn)
		case "assignment":
			if f.Text(f.NamedChild(def, "identifier")) == "__all__" {
				names := f.pythonAllNames(def)
				if len(names) > 0 {
					out.All = names
					out.HasAll = true
				}
			}
		}
	}
	return out
}

func (f *File) pythonFunc(def *gotreesitterNode, decorators []string) Func {
	fn := Func{
		Name:       f.Text(f.Field(def, "name")),
		Line:       f.Line(def),
		Decorators: decorators,
	}
	fn.Async = f.HasChild(def, "async")
	if params := f.Field(def, "parameters"); params != nil {
		fn.Params = f.pythonParams(params)
	}
	if ret := f.Field(def, "return_type"); ret != nil {
		fn.Return = strings.TrimSpace(f.Text(ret))
		fn.HasReturn = fn.Return != ""
	}
	if body := f.Field(def, "body"); body != nil {
		fn.Body = f.Text(body)
		fn.Generator = len(f.Descendants(body, "yield")) > 0
		fn.Calls = f.pythonCalls(body)
	}
	return fn
}

// pythonCalls 收集函数体里的调用名（`call` 节点的 function 字段文本）。
func (f *File) pythonCalls(body *gotreesitterNode) []string {
	var out []string
	seen := map[string]bool{}
	for _, node := range f.Descendants(body, "call") {
		name := cleanCallName(f.Text(f.Field(node, "function")))
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// cleanCallName 去掉空白，只保留 `a.b.c` 这样的调用名。
func cleanCallName(text string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(text)), "")
}

func (f *File) pythonParams(params *gotreesitterNode) []Param {
	var out []Param
	for i := 0; i < params.NamedChildCount(); i++ {
		c := params.NamedChild(i)
		switch f.Type(c) {
		case "identifier":
			out = append(out, Param{Name: f.Text(c)})
		case "typed_parameter":
			p := Param{
				Name:    f.Text(f.pythonParamName(c)),
				Type:    f.Text(f.Field(c, "type")),
				HasType: true,
			}
			out = append(out, p)
		case "default_parameter":
			out = append(out, Param{
				Name:       f.Text(f.Field(c, "name")),
				Default:    strings.TrimSpace(f.Text(f.Field(c, "value"))),
				HasDefault: true,
			})
		case "typed_default_parameter":
			out = append(out, Param{
				Name:       f.Text(f.Field(c, "name")),
				Type:       f.Text(f.Field(c, "type")),
				HasType:    true,
				Default:    strings.TrimSpace(f.Text(f.Field(c, "value"))),
				HasDefault: true,
			})
		case "list_splat_pattern":
			out = append(out, Param{Name: f.pythonSplatName(c), Variadic: true})
		case "dictionary_splat_pattern":
			out = append(out, Param{Name: f.pythonSplatName(c), Variadic: true})
		case "keyword_separator":
			// A bare `*`: every following parameter is keyword-only.
			out = append(out, Param{KeywordOnly: true})
		case "positional_separator":
			// `/` only marks the preceding parameters as positional-only.
		}
	}
	return out
}

func (f *File) pythonParamName(n *gotreesitterNode) *gotreesitterNode {
	if name := f.Field(n, "name"); name != nil {
		return name
	}
	return f.NamedChild(n, "identifier")
}

func (f *File) pythonSplatName(n *gotreesitterNode) string {
	if id := f.NamedChild(n, "identifier"); id != nil {
		return f.Text(id)
	}
	return strings.TrimLeft(strings.TrimSpace(f.Text(n)), "*")
}

func (f *File) pythonAllNames(assignment *gotreesitterNode) []string {
	var out []string
	f.Walk(assignment, func(n *gotreesitterNode) bool {
		if f.Type(n) != "string" {
			return true
		}
		if content := f.NamedChild(n, "string_content"); content != nil {
			out = append(out, f.Text(content))
			return false
		}
		if s, ok := Unquote(f.Text(n)); ok {
			out = append(out, s)
		}
		return false
	})
	return out
}
