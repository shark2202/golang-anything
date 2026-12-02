package switchunit

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/javaparse"
	"golang-anything/internal/model"
)

// javaGuardStart/End 是方法体守卫的起止标记；disable 只删除这两行之间的
// enable 写入内容。
func javaGuardStart(pkg, fn string) string {
	return fmt.Sprintf("%s %s (method %s) is on.", startTag, pkg, fn)
}

func javaGuardEnd(pkg, fn string) string {
	return fmt.Sprintf("%s %s (method %s)", endTag, pkg, fn)
}

func hasJavaGuards(text, pkg string) bool {
	return strings.Contains(text, startTag+" "+pkg+" (method ")
}

// removeJavaGuards 删除所有方法体守卫。插入时在起始标记前加了一个换行，
// 删除时一起删掉，因此恢复后的字节与 enable 前一致。
func removeJavaGuards(text, pkg string) (string, bool) {
	type span struct{ start, end int }
	var spans []span
	startTagLine := startTag + " " + pkg + " (method "
	endTagLine := endTag + " " + pkg + " (method "
	for i := 0; i <= len(text); {
		lineEnd := strings.IndexByte(text[i:], '\n')
		next := len(text)
		line := text[i:]
		if lineEnd >= 0 {
			line = text[i : i+lineEnd]
			next = i + lineEnd + 1
		}
		if strings.Contains(line, startTagLine) {
			start := i
			for j := next; ; {
				if j > len(text) {
					break
				}
				end := strings.IndexByte(text[j:], '\n')
				nextJ := len(text)
				endLine := text[j:]
				if end >= 0 {
					endLine = text[j : j+end]
					nextJ = j + end + 1
				}
				if strings.Contains(endLine, endTagLine) {
					if start > 0 && text[start-1] == '\n' {
						start--
					}
					spans = append(spans, span{start, nextJ})
					i = nextJ
					goto nextLine
				}
				if end < 0 {
					break
				}
				j = nextJ
			}
			i = next
			continue
		}
		if lineEnd < 0 {
			break
		}
		i = next
	nextLine:
	}
	if len(spans) == 0 {
		return text, false
	}
	sort.Slice(spans, func(a, b int) bool { return spans[a].start > spans[b].start })
	for _, s := range spans {
		text = text[:s.start] + text[s.end:]
	}
	return text, true
}

// javaArgName 回写原参数名；不是合法标识符时用 argN。
func javaArgName(name string, index int) string {
	if name == "" {
		return fmt.Sprintf("arg%d", index)
	}
	for i, r := range name {
		ok := r == '_' || r == '$' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')
		if !ok {
			return fmt.Sprintf("arg%d", index)
		}
	}
	return name
}

// javaHelperName 是 enable 生成的 JNA 回桥类名。
func javaHelperName(m model.Manifest) string {
	_, class, err := gotarget.SplitJavaModule(m.Module)
	if err != nil || class == "" {
		class = m.LibName()
	}
	return "GolangAnything" + ident(class)
}

// javaGuard 生成方法体开头的守卫。active 时调用 helper；LlinkageError 表示
// helper/库加载失败，除非 mode=new，否则落回原方法体。
func javaGuard(m model.Manifest, fn model.Func, helper string) string {
	var args []string
	for i, p := range fn.Params {
		args = append(args, javaArgName(p.Name, i))
	}
	call := fmt.Sprintf("%s.%s(%s)", helper, fn.Name, strings.Join(args, ", "))
	var b strings.Builder
	b.WriteString("        // " + javaGuardStart(m.LibName(), fn.Name) + "\n")
	fmt.Fprintf(&b, "        if (!\"original\".equals(System.getenv(%s)) && !\"old\".equals(System.getenv(\"GOLANG_ANYTHING_MODE\"))) {\n", pyQuote(SwitchName(m)))
	b.WriteString("            try {\n")
	if len(fn.Results) == 0 {
		fmt.Fprintf(&b, "                %s;\n                return;\n", call)
	} else {
		fmt.Fprintf(&b, "                return %s;\n", call)
	}
	b.WriteString("            } catch (LinkageError __gaLinkage) {\n")
	b.WriteString("                if (\"new\".equals(System.getenv(\"GOLANG_ANYTHING_MODE\"))) throw __gaLinkage;\n")
	b.WriteString("            }\n        }\n")
	b.WriteString("        // " + javaGuardEnd(m.LibName(), fn.Name) + "\n")
	return b.String()
}

// enableJava 在每个可桥接 public static 方法体开头写入守卫，并把 JNA 回桥
// helper 类放到同一个包目录。调用点不改；disable 删除守卫、helper 和复制的库。
func enableJava(m model.Manifest, abs, wrapper, libPath string, selected []string, extraSkipped []string) (Result, error) {
	_ = wrapper
	allNames, skipped := bridgeableNames(m)
	_ = allNames
	skipped = append(skipped, extraSkipped...)
	if len(allNames) == 0 {
		return Result{}, fmt.Errorf("%s 中没有可切换到 Go 的静态方法（%s）", m.Unit, strings.Join(skipped, "; "))
	}
	helper := javaHelperName(m)
	bridgeSrc, err := gotarget.JavaBridgeClass(m, helper)
	if err != nil {
		return Result{}, err
	}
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
	base, _ := removeJavaGuards(text, m.LibName())

	type insert struct {
		at    int
		guard string
	}
	var inserts []insert
	var names []string
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		if selected != nil && !contains(selected, fn.Name) {
			continue
		}
		at, ok := javaparse.BodyOpen([]byte(base), fn.Name, fn.Line)
		if !ok {
			skipped = append(skipped, fn.Name+": 没有可插入守卫的方法体，调用方保留原实现")
			continue
		}
		inserts = append(inserts, insert{at: at, guard: javaGuard(m, fn, helper)})
		names = append(names, fn.Name)
	}
	if len(names) == 0 {
		return Result{}, fmt.Errorf("%s 中没有可插入守卫的静态方法（%s）", m.Unit, strings.Join(skipped, "; "))
	}
	sort.Slice(inserts, func(a, b int) bool { return inserts[a].at > inserts[b].at })
	edited := base
	for _, ins := range inserts {
		edited = edited[:ins.at] + "\n" + ins.guard + edited[ins.at:]
	}

	helperPath := filepath.Join(filepath.Dir(path), helper+".java")
	if old, err := os.ReadFile(helperPath); err == nil {
		if !bytes.Contains(old, []byte("golang-anything")) {
			return Result{}, fmt.Errorf("%s 已存在且不是 golang-anything 生成的；先移走它", helperPath)
		}
	}
	copied, err := copySharedIntoRoot(m, libPath)
	if err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(helperPath, []byte(bridgeSrc), 0o644); err != nil {
		return Result{}, err
	}
	if edited != text {
		if err := os.WriteFile(path, []byte(edited), info.Mode().Perm()); err != nil {
			return Result{}, err
		}
	}
	result := Result{
		Schema:       "golang-anything/switch@1",
		Port:         abs,
		On:           true,
		Lang:         string(m.Lang),
		Package:      m.LibName(),
		Files:        []string{path},
		Generated:    []string{helperPath},
		Functions:    names,
		Skipped:      skipped,
		Switch:       SwitchName(m),
		BeforeSHA256: map[string]string{path: sha256Hex([]byte(base))},
		AfterSHA256:  map[string]string{path: sha256Hex([]byte(edited))},
	}
	st, _ := readState(abs)
	st.Lang = string(m.Lang)
	st.Package = m.LibName()
	st.Switch = SwitchName(m)
	st.Files = []stateEntry{{Path: path, BeforeSHA256: result.BeforeSHA256[path]}}
	st.Helper = []string{helperPath}
	st.Copied = mergePaths(st.Copied, copied)
	if err := writeState(abs, st); err != nil {
		return Result{}, err
	}
	return result, nil
}

// mergePaths 合并两份路径列表并去重；重复 enable 时保留第一次复制的库。
func mergePaths(old, added []string) []string {
	out := append(append([]string{}, old...), added...)
	return sortedUnique(out)
}

// copySharedIntoRoot 把共享库复制到宿主项目根目录，让 helper 的
// findLibrary 从编译输出向上查找时能找到它。已存在同名文件时：内容相同就
// 复用，不同则报错，避免静默覆盖。
func copySharedIntoRoot(m model.Manifest, libPath string) ([]string, error) {
	target := filepath.Join(m.Root, filepath.Base(libPath))
	libBytes, err := os.ReadFile(libPath)
	if err != nil {
		return nil, err
	}
	if existing, err := os.ReadFile(target); err == nil {
		if bytes.Equal(existing, libBytes) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s 已存在且与端口共享库不同；先移走它", target)
	}
	if err := os.WriteFile(target, libBytes, 0o644); err != nil {
		return nil, err
	}
	return []string{target}, nil
}

func disableJava(m model.Manifest, abs string) (Result, error) {
	path := sourceFile(m)
	info, err := os.Stat(path)
	if err != nil {
		return Result{}, err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	restored, found := removeJavaGuards(string(text), m.LibName())
	result := baseDisableResult(m, abs)
	if found {
		return finishDisable(m, abs, path, info, string(text), restored, result)
	}
	st, ok := readState(abs)
	if !ok {
		result.Detail = "单元未启用；源文件未修改"
		return result, nil
	}
	cleanState(abs, st, &result)
	result.Restored = true
	result.Detail = "源文件没有 enable 块；已删除 enable 生成的辅助文件和复制的共享库"
	return result, nil
}
