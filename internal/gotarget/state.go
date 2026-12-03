package gotarget

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang-anything/internal/csparse"
	"golang-anything/internal/javaparse"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
	"golang-anything/internal/pyparse"
	walkpkg "golang-anything/internal/walk"
)

// StateThroughCalls 是 rust-anything 的 bridge::state_through_calls：对每个函数
// 说明它为什么碰到原程序拥有的状态（读时钟、默认 locale、单例/应用状态），
// 理由沿调用链传下去。Go 的类句柄承载类实例状态，所以这里的「状态」是端口
// 无法携带的那部分：单例、静态/模块状态、机器环境。
func StateThroughCalls(fns []model.Func) []string {
	return StateThroughCallsWith(fns, nil)
}

// StateThroughCallsWith 再加上其它单元里被调用的函数（outside）：它们把链继续
// 下去的理由带回来，例如「调用了 `Helper.now`，它 reads the clock」。
func StateThroughCallsWith(fns, outside []model.Func) []string {
	all := make([]model.Func, 0, len(fns)+len(outside))
	all = append(all, fns...)
	all = append(all, outside...)
	inside := len(fns)
	state := make([]string, len(all))
	for i := range all {
		if i >= inside {
			// outside 的理由已经是链（由 OutsideState 算好），原样保留。
			state[i] = all[i].Kept
		} else if holdsState(all[i].Kept) {
			state[i] = all[i].Kept
		}
	}
	for {
		before := append([]string(nil), state...)
		for i := range all {
			if state[i] != "" {
				continue
			}
			for _, call := range all[i].Calls {
				found := false
				for j := range all {
					if j == i || before[j] == "" {
						continue
					}
					// 单元内的裸调用按名字匹配；跨单元的调用必须写成 `Owner.name`。
					if j >= inside && !strings.Contains(call, ".") {
						continue
					}
					if !isCallTo(call, all[j]) {
						continue
					}
					state[i] = "calls `" + call + "`, which " + before[j]
					found = true
					break
				}
				if found {
					break
				}
			}
		}
		if equalStrings(state, before) {
			break
		}
	}
	return state[:inside]
}

// holdsState 与 rust-anything 的 lang::holds_state 相同：只有这些理由会沿调用
// 链传播；签名类的保留（重载、回调）不阻塞调用者。
func holdsState(reason string) bool {
	for _, prefix := range []string{
		"uses the class `",
		"reads app state (",
		"reads the clock (",
		"reads the default locale (",
		"prints to standard output",
	} {
		if strings.HasPrefix(reason, prefix) {
			return true
		}
	}
	return false
}

// isCallTo 判断源码里的调用名是否指向这个函数（rust 的 bridge::is_call_to）。
func isCallTo(call string, f model.Func) bool {
	if !strings.Contains(call, ".") {
		return call == f.Name
	}
	qualified := f.Name
	if f.Receiver != "" {
		qualified = f.Receiver + "." + f.Name
	}
	return qualified == call || strings.HasSuffix(qualified, "."+call)
}

// OutsideState 扫描仓库里同一语言的所有导出函数，返回碰到状态的那些函数，
// Kept 里是链式理由（rust 的 bridge::outside_state）。
func OutsideState(lang model.Lang, root string) []model.Func {
	exts := extensionsFor(lang)
	if len(exts) == 0 {
		return nil
	}
	var out []model.Func
	_ = walkpkg.Walk(root, nil, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		if !hasExtension(path, exts) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		var unit model.Unit
		switch lang {
		case model.Java:
			unit = javaparse.Parse(rel, src)
		case model.Csharp:
			unit = csparse.Parse(rel, src)
		case model.Python:
			unit = pyparse.Parse(rel, src)
		case model.Ts:
			u, err := langpkg.Parse(model.Ts, rel, src)
			if err != nil {
				return nil
			}
			unit = u
		default:
			return nil
		}
		reasons := StateThroughCalls(unit.Funcs)
		for i, f := range unit.Funcs {
			if reasons[i] == "" {
				continue
			}
			f.Kept = reasons[i]
			f.Calls = nil
			out = append(out, f)
		}
		return nil
	})
	return out
}

// OutsideStateCalls 从 OutsideState 的结果里挑出单元真正调用到的函数（rust 的
// bridge::outside_state_calls）。TS/JS 按 rust 的行为不跨单元追踪。
func OutsideStateCalls(lang model.Lang, root string, index *[]model.Func, fns []model.Func) []model.Func {
	if lang == model.Ts {
		return nil
	}
	wanted := map[string]bool{}
	for _, f := range fns {
		for _, call := range f.Calls {
			if i := strings.LastIndexByte(call, '.'); i >= 0 {
				wanted[call[i+1:]] = true
			}
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	if *index == nil {
		*index = OutsideState(lang, root)
	}
	var out []model.Func
	for _, f := range *index {
		if wanted[f.Name] {
			out = append(out, f)
		}
	}
	return out
}

func extensionsFor(lang model.Lang) []string {
	switch lang {
	case model.Java:
		return []string{".java"}
	case model.Python:
		return []string{".py"}
	case model.Csharp:
		return []string{".cs"}
	case model.Ts:
		return []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}
	}
	return nil
}

func hasExtension(path string, exts []string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	for _, e := range exts {
		if ext == e {
			return true
		}
	}
	return false
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
