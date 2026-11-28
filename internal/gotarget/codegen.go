// Package gotarget 生成端口的 Go 侧：包骨架、录制和
// diff 驱动和 gate。
package gotarget

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(text), 0o644); err != nil {
			return err
		}
	}
	return WriteManifest(outDir, m)
}

// WriteManifest 把 manifest 写在 port.go 旁边。
func WriteManifest(dir string, m model.Manifest) error {
	m.Schema = "golang-anything/manifest@1"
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
	return m, nil
}

// PortFile 是 agent 实现的文件。
const PortFile = "port.go"

func portSource(m model.Manifest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "// 由 golang-anything 生成。保留签名，实现函数体。\n")
	fmt.Fprintf(&b, "package %s\n\n", m.Package)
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
	return b.String()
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
