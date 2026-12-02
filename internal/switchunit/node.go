package switchunit

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

// declaredFunction 报告 name 是否在 text 里是顶层函数声明。只有这种绑定
// 可以安全重绑；`const f = () => ...` 或类方法留在原实现。
func declaredFunction(text, name string) bool {
	re := regexp.MustCompile(`(?m)^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*` +
		regexp.QuoteMeta(name) + `\s*[<(]`)
	return re.MatchString(text)
}

// nodeBlock 生成 Node/TS/JS 的 enable 块：按相对路径加载回桥，再把顶层函数
// 声明重绑到它。旧模式不加载回桥，因此 kill switch 与加载失败回退都不需要
// 额外分支。
func nodeBlock(m model.Manifest, relWrapper, at string, esm bool, names []string) string {
	start, end := markerComment("//", m.LibName(), at)
	var b strings.Builder
	b.WriteString(start + "\n")
	varName := "__golangAnything_" + ident(m.LibName())
	if esm {
		fmt.Fprintf(&b, "const %s = await (async () => {\n", varName)
	} else {
		fmt.Fprintf(&b, "const %s = (() => {\n", varName)
	}
	b.WriteString("  const mode = process.env.GOLANG_ANYTHING_MODE;\n")
	fmt.Fprintf(&b, "  if (mode === \"old\" || process.env[%s] === \"original\") return null;\n", pyQuote(SwitchName(m)))
	b.WriteString("  try {\n")
	if esm {
		fmt.Fprintf(&b, "    return await import(new URL(%s, import.meta.url).href);\n", pyQuote(filepath.ToSlash(relWrapper)))
	} else {
		fmt.Fprintf(&b, "    const path = require('node:path');\n    return require(path.join(__dirname, %s));\n", pyQuote(filepath.ToSlash(relWrapper)))
	}
	b.WriteString("  } catch (error) {\n    if (mode === \"new\") throw error;\n    return null;\n  }\n")
	if esm {
		b.WriteString("})();\n")
	} else {
		b.WriteString("})();\n")
	}
	fmt.Fprintf(&b, "if (%s) {\n", varName)
	for _, name := range names {
		fmt.Fprintf(&b, "  // @ts-ignore\n  %s = %s[%s];\n", name, varName, pyQuote(name))
		if !esm {
			fmt.Fprintf(&b, "  if (typeof module === 'object' && module.exports) module.exports[%s] = %s[%s];\n",
				pyQuote(name), varName, pyQuote(name))
		}
	}
	b.WriteString("}\n")
	b.WriteString(end + "\n")
	return b.String()
}

// insertAfterPreamble 把块插在 shebang 和 "use strict" 之后；函数声明已提升，
// 因此块里的重绑在模块求值的很早阶段生效。
func insertAfterPreamble(text, block string) string {
	at := 0
	for at < len(text) {
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			end = len(text) - at
		}
		line := strings.TrimSpace(text[at : at+end])
		if line == "" || strings.HasPrefix(line, "#!") ||
			line == `"use strict"` || line == `'use strict'` ||
			line == `"use strict";` || line == `'use strict';` {
			if at+end >= len(text) {
				at = len(text)
				break
			}
			at += end + 1
			continue
		}
		break
	}
	if at == len(text) && text != "" && !strings.HasSuffix(text, "\n") {
		first, rest, _ := strings.Cut(block, "\n")
		return text + "\n" + first + eofNote + "\n" + rest
	}
	return text[:at] + block + text[at:]
}

func enableNode(m model.Manifest, abs, wrapper, libPath string, selected []string, extraSkipped []string) (Result, error) {
	_ = libPath
	allNames, skipped := bridgeableNames(m)
	allNames = filterNames(allNames, selected)
	skipped = append(skipped, extraSkipped...)
	path := sourceFile(m)
	info, err := os.Stat(path)
	if err != nil {
		return Result{}, err
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	text := string(original)
	base, _ := removeBlock(text, m.LibName())
	var names []string
	for _, name := range allNames {
		if declaredFunction(base, name) {
			names = append(names, name)
			continue
		}
		skipped = append(skipped, name+": not a top-level function declaration, so callers keep the original")
	}
	if len(names) == 0 {
		return Result{}, fmt.Errorf("%s 中没有可重绑的顶层函数声明（%s）", m.Unit, strings.Join(skipped, "; "))
	}
	esm, err := gotarget.NodeModuleKind(m)
	if err != nil {
		return Result{}, err
	}
	dir := filepath.Dir(path)
	relWrapper, err := filepath.Rel(dir, wrapper)
	if err != nil {
		return Result{}, fmt.Errorf("无法从 %s 定位 %s：%w", path, wrapper, err)
	}
	relPort, err := filepath.Rel(dir, abs)
	if err != nil {
		return Result{}, fmt.Errorf("无法从 %s 定位 %s：%w", path, abs, err)
	}
	block := nodeBlock(m, relWrapper, relPort, esm, names)
	edited := insertAfterPreamble(base, block)
	result := Result{
		Schema:       "golang-anything/switch@1",
		Port:         abs,
		On:           true,
		Lang:         string(m.Lang),
		Package:      m.LibName(),
		Files:        []string{path},
		Functions:    names,
		Skipped:      skipped,
		Switch:       SwitchName(m),
		BeforeSHA256: map[string]string{path: sha256Hex([]byte(base))},
		AfterSHA256:  map[string]string{path: sha256Hex([]byte(edited))},
	}
	if edited != text {
		if err := os.WriteFile(path, []byte(edited), info.Mode().Perm()); err != nil {
			return Result{}, err
		}
	}
	st, _ := readState(abs)
	st.Lang = string(m.Lang)
	st.Package = m.LibName()
	st.Switch = SwitchName(m)
	st.Files = []stateEntry{{Path: path, BeforeSHA256: result.BeforeSHA256[path]}}
	st.Helper = nil
	st.Copied = nil
	if err := writeState(abs, st); err != nil {
		return Result{}, err
	}
	return result, nil
}

func disableNode(m model.Manifest, abs string) (Result, error) {
	path := sourceFile(m)
	info, err := os.Stat(path)
	if err != nil {
		return Result{}, err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	restored, found := removeBlock(string(text), m.LibName())
	result := baseDisableResult(m, abs)
	if !found {
		result.Detail = "单元未启用；源文件未修改"
		return result, nil
	}
	return finishDisable(m, abs, path, info, string(text), restored, result)
}
