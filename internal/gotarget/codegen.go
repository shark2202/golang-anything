// Package gotarget 生成端口的 Go 侧：包骨架、录制和
// diff 驱动和 gate。
package gotarget

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang-anything/internal/model"
)

// ManifestFile 是端口 manifest 的文件名，由 record、diff 和 gate 读取。
const ManifestFile = "golang-anything.json"

// WorkDir 是端口内生成的临时目录。
const WorkDir = ".golang-anything"

// WritePort 把 go.mod、port.go 和 manifest 写入 outDir。
func WritePort(m model.Manifest, outDir string, force bool) error {
	if entries, err := os.ReadDir(outDir); err == nil && len(entries) > 0 && !force {
		return fmt.Errorf("%s is not empty; pass --force to write into it", outDir)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	files := map[string]string{
		"go.mod":  portGoMod(m),
		"port.go": portSource(m),
	}
	if batch, err := BatchSource(m); err != nil {
		return err
	} else if batch != "" {
		files["batch.go"] = batch
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(text), 0o644); err != nil {
			return err
		}
	}
	switch m.Kind {
	case "c-shared":
		// c-shared 回桥是独立 crate：gate 的 unsafe/cgo 检查只看 portFiles，
		// 因此把纯 Go 的 port.go 列为端口范围，cabi 由 ABI 检查单独验收。
		if len(m.PortFiles) == 0 {
			m.PortFiles = []string{PortFile}
		}
		if err := WriteBridge(m, outDir); err != nil {
			return err
		}
	case "wasm":
		// WASM 回桥同样在独立子包里；port.go 保持纯 Go，wasm/ 由 wasm 检查验收。
		if len(m.PortFiles) == 0 {
			m.PortFiles = []string{PortFile}
		}
		if err := WriteWasmBridge(m, outDir); err != nil {
			return err
		}
	}
	return WriteManifest(outDir, m)
}

// WriteManifest 把 manifest 写在 port.go 旁边。
func WriteManifest(dir string, m model.Manifest) error {
	m.Schema = "golang-anything/manifest@1"
	m.Target = "go"
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(filepath.Join(dir, ManifestFile), b, 0o644)
}

// ReadManifest 从端口目录读取 manifest。
func ReadManifest(dir string) (model.Manifest, error) {
	var m model.Manifest
	b, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return m, fmt.Errorf("%s 中没有 %s；请先运行 bridge：%w", ManifestFile, dir, err)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	// 旧 manifest 可能保存相对 root；按端口目录解析成绝对路径（rust 的
	// Manifest::parse），后续命令都在别的目录里运行。
	if m.Root != "" && !filepath.IsAbs(m.Root) {
		m.Root = filepath.Join(dir, filepath.FromSlash(m.Root))
		if abs, err := filepath.Abs(m.Root); err == nil {
			m.Root = abs
		}
	}
	return m, nil
}

// PortFile 是 agent 实现的文件。
const PortFile = "port.go"

func portSource(m model.Manifest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "// 由 golang-anything 生成。保留签名，实现函数体。\n")
	fmt.Fprintf(&b, "package %s\n\n", m.LibName())
	fmt.Fprintf(&b, "import \"errors\"\n\n")
	fmt.Fprintf(&b, "var _ = errors.New\n")
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		names := paramNames(fn)
		var params []string
		for i, p := range fn.Params {
			params = append(params, names[i]+" "+p.Type.GoType())
		}
		results := make([]string, len(fn.Results))
		for i, r := range fn.Results {
			results[i] = r.GoType()
		}
		if fn.Fallible {
			results = append(results, "error")
		}
		var ret string
		switch len(results) {
		case 0:
			ret = ""
		case 1:
			ret = " " + results[0]
		default:
			ret = " (" + strings.Join(results, ", ") + ")"
		}
		fmt.Fprintf(&b, "\n// %s 移植自 %s（第 %d 行）。\n", fn.GoName, m.Unit, fn.Line)
		fmt.Fprintf(&b, "func %s(%s)%s {\n", fn.GoName, strings.Join(params, ", "), ret)
		var zeros []string
		for _, r := range fn.Results {
			zeros = append(zeros, r.Zero())
		}
		errValue := fmt.Sprintf("errors.New(%q)", "尚未移植: "+fn.Name)
		if fn.Fallible {
			if len(zeros) == 0 {
				fmt.Fprintf(&b, "\treturn %s\n", errValue)
			} else {
				fmt.Fprintf(&b, "\treturn %s, %s\n", strings.Join(zeros, ", "), errValue)
			}
		} else {
			if len(zeros) == 0 {
				b.WriteString("\t// TODO：移植函数体。\n")
			} else {
				fmt.Fprintf(&b, "\treturn %s\n", strings.Join(zeros, ", "))
			}
		}
		b.WriteString("}\n")
	}
	b.WriteString(portClassSource(m))
	return b.String()
}

// portClassSource emits the Go shapes the handle bridge dispatches to:
// string-valued enums, pointer classes with exported fields, a New<Class>
// constructor and pointer-receiver methods. Function bodies are TODO stubs,
// just like package-level functions.
func portClassSource(m model.Manifest) string {
	var b strings.Builder
	for _, class := range m.Classes {
		if ok, _ := class.Bridgeable(); !ok {
			continue
		}
		if class.Kind == "enum" {
			fmt.Fprintf(&b, "\n// %s 是自定义枚举（字符串底层）。\ntype %s string\n\nconst (\n", class.GoName, class.GoName)
			for _, member := range class.EnumMembers {
				fmt.Fprintf(&b, "\t%s%s %s = %s\n", class.GoName, model.GoName(member.Name), class.GoName, strconv.Quote(member.Value))
			}
			b.WriteString(")\n")
			continue
		}
		fmt.Fprintf(&b, "\n// %s 移植自 %s（第 %d 行）。实例以不透明句柄跨桥。\ntype %s struct {\n", class.GoName, m.Unit, class.Line, class.GoName)
		for _, field := range class.Fields {
			fmt.Fprintf(&b, "\t%s %s\n", field.GoName, field.Type.GoType())
		}
		b.WriteString("}\n")
		params := classParams(class.Constructor, "ctor")
		fmt.Fprintf(&b, "\n// New%s 是 %s 的构造函数。\nfunc New%s(%s) (*%s, error) {\n", class.GoName, class.Name, class.GoName, strings.Join(params, ", "), class.GoName)
		fmt.Fprintf(&b, "\treturn nil, errors.New(%q)\n}\n", "尚未移植构造函数: "+class.Name)
		for _, method := range class.Methods {
			names := methodParamNames(method)
			var decl []string
			for i, p := range method.Params {
				decl = append(decl, names[i]+" "+p.Type.GoType())
			}
			results := make([]string, len(method.Results))
			for i, r := range method.Results {
				results[i] = r.GoType()
			}
			if method.Fallible {
				results = append(results, "error")
			}
			ret := ""
			switch len(results) {
			case 0:
			case 1:
				ret = " " + results[0]
			default:
				ret = " (" + strings.Join(results, ", ") + ")"
			}
			fmt.Fprintf(&b, "\n// %s 移植自 %s（第 %d 行）。\n", method.GoName, m.Unit, method.Line)
			fmt.Fprintf(&b, "func (o *%s) %s(%s)%s {\n", class.GoName, method.GoName, strings.Join(decl, ", "), ret)
			var zeros []string
			for _, r := range method.Results {
				zeros = append(zeros, r.Zero())
			}
			errValue := fmt.Sprintf("errors.New(%q)", "尚未移植: "+class.Name+"."+method.Name)
			if method.Fallible {
				if len(zeros) == 0 {
					fmt.Fprintf(&b, "\treturn %s\n", errValue)
				} else {
					fmt.Fprintf(&b, "\treturn %s, %s\n", strings.Join(zeros, ", "), errValue)
				}
			} else if len(zeros) > 0 {
				fmt.Fprintf(&b, "\treturn %s\n", strings.Join(zeros, ", "))
			} else {
				b.WriteString("\t// TODO：移植方法体。\n")
			}
			b.WriteString("}\n")
		}
	}
	return b.String()
}

func classParams(params []model.Param, prefix string) []string {
	var out []string
	for i, p := range params {
		name := model.GoParam(p.Name)
		if name == "" {
			name = fmt.Sprintf("%s%d", prefix, i)
		}
		out = append(out, name+" "+p.Type.GoType())
	}
	return out
}

func methodParamNames(fn model.Func) []string {
	used := map[string]bool{"err": true, "o": true}
	out := make([]string, len(fn.Params))
	for i, p := range fn.Params {
		name := model.GoParam(p.Name)
		base := name
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s%d", base, n)
		}
		used[name] = true
		out[i] = name
	}
	return out
}

func paramNames(fn model.Func) []string {
	used := map[string]bool{"err": true}
	out := make([]string, len(fn.Params))
	for i, p := range fn.Params {
		name := model.GoParam(p.Name)
		if name == "errors" {
			name = "errorsValue"
		}
		base := name
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s%d", base, n)
		}
		used[name] = true
		out[i] = name
	}
	return out
}

// SetEndState 把端口走完后原代码的去向写进 manifest（rust bridge::set_end_state）。
func SetEndState(portDir, state string) error {
	if err := model.CheckEndState(state); err != nil {
		return err
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return err
	}
	m.EndState = state
	return WriteManifest(portDir, m)
}
