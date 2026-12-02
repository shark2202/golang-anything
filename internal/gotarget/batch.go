package gotarget

import (
	"fmt"
	"strings"

	"golang-anything/internal/model"
)

// BatchSource 生成 `bridge --batch function:param` 的批处理类：构造函数接收一组
// 参数值，Run 把函数并行地跑在它们上面，结果按输入顺序返回；数值结果的 Rank
// 返回达到下限的下标，按结果从好到差稳定排序。与 rust-anything 的 batch 类
// 同一语义：数据留在端口侧，只把一次调用跨过边界。
func BatchSource(m model.Manifest) (string, error) {
	if len(m.Batches) == 0 {
		return "", nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "// 由 golang-anything 生成：--batch 的批处理类。\npackage %s\n\n", m.LibName())
	needSort := false
	for _, batch := range m.Batches {
		if fn, result := batchFunction(m, batch); fn != nil && numericKind(result.Kind) {
			needSort = true
		}
	}
	b.WriteString("import (\n\t\"runtime\"\n")
	if needSort {
		b.WriteString("\t\"sort\"\n")
	}
	b.WriteString("\t\"sync\"\n)\n\n")
	for _, batch := range m.Batches {
		fn, result := batchFunction(m, batch)
		if fn == nil {
			return "", fmt.Errorf("--batch：找不到函数 %s", batch.Function)
		}
		paramIdx := -1
		for i, p := range fn.Params {
			if p.Name == batch.Param {
				paramIdx = i
				break
			}
		}
		if paramIdx < 0 {
			return "", fmt.Errorf("--batch：%s 没有参数 %s", fn.Name, batch.Param)
		}
		if len(fn.Results) != 1 || !batchScalarKind(result.Kind) {
			return "", fmt.Errorf("--batch：%s 必须只返回一个标量或字符串结果", fn.Name)
		}
		className := fn.GoName + "Batch"
		itemType := fn.Params[paramIdx].Type.GoType()
		resultType := result.GoType()

		// 固定参数的 Go 名字；与生成代码里的局部变量/导入名冲突时加后缀。
		used := map[string]bool{"b": true, "items": true, "out": true, "errs": true,
			"workers": true, "wg": true, "chunk": true, "start": true, "end": true,
			"i": true, "err": true, "values": true, "idx": true, "runtime": true,
			"sync": true, "sort": true}
		fixed := make([]string, len(fn.Params))
		for i, p := range fn.Params {
			name := model.GoParam(p.Name)
			if name == "" {
				name = fmt.Sprintf("arg%d", i)
			}
			for n := 2; used[name]; n++ {
				name = fmt.Sprintf("%s%d", name, n)
			}
			used[name] = true
			fixed[i] = name
			_ = p
		}
		var fixedDecl, fixedArgs []string
		for i, p := range fn.Params {
			if i == paramIdx {
				continue
			}
			fixedDecl = append(fixedDecl, fixed[i]+" "+p.Type.GoType())
			fixedArgs = append(fixedArgs, fixed[i])
		}

		fmt.Fprintf(&b, "// %s 把 %s 的第 %d 个参数批量跑在输入上。\n", className, fn.Name, paramIdx+1)
		fmt.Fprintf(&b, "type %s struct {\n\titems []%s\n}\n\n", className, itemType)
		fmt.Fprintf(&b, "// New%s 复制输入并返回一个批处理对象。\n", className)
		fmt.Fprintf(&b, "func New%s(items []%s) *%s {\n\treturn &%s{items: append([]%s(nil), items...)}\n}\n\n",
			className, itemType, className, className, itemType)
		fmt.Fprintf(&b, "// Close 释放批处理对象；Go GC 管理内存，这里只清空引用。\nfunc (b *%s) Close() { b.items = nil }\n\n", className)

		ret := "[]" + resultType
		if fn.Fallible {
			ret = "([]" + resultType + ", error)"
		}
		fmt.Fprintf(&b, "// Run 在副本上并行调用 %s，结果保持输入顺序。\n", fn.Name)
		fmt.Fprintf(&b, "func (b *%s) Run(%s) %s {\n", className, strings.Join(fixedDecl, ", "), ret)
		b.WriteString("\tif len(b.items) == 0 {\n")
		if fn.Fallible {
			fmt.Fprintf(&b, "\t\treturn []%s{}, nil\n\t}\n", resultType)
		} else {
			fmt.Fprintf(&b, "\t\treturn []%s{}\n\t}\n", resultType)
		}
		fmt.Fprintf(&b, "\tout := make([]%s, len(b.items))\n", resultType)
		if fn.Fallible {
			b.WriteString("\terrs := make([]error, len(b.items))\n")
		}
		b.WriteString("\tworkers := runtime.NumCPU()\n")
		b.WriteString("\tif workers > len(b.items) {\n\t\tworkers = len(b.items)\n\t}\n")
		b.WriteString("\tif workers < 1 {\n\t\tworkers = 1\n\t}\n")
		b.WriteString("\tvar wg sync.WaitGroup\n")
		b.WriteString("\tchunk := (len(b.items) + workers - 1) / workers\n")
		b.WriteString("\tfor start := 0; start < len(b.items); start += chunk {\n")
		b.WriteString("\t\tend := start + chunk\n\t\tif end > len(b.items) {\n\t\t\tend = len(b.items)\n\t\t}\n")
		b.WriteString("\t\twg.Add(1)\n")
		b.WriteString("\t\tgo func(start, end int) {\n\t\t\tdefer wg.Done()\n")
		b.WriteString("\t\t\tfor i := start; i < end; i++ {\n")
		args := make([]string, len(fn.Params))
		for i := range fn.Params {
			if i == paramIdx {
				args[i] = "b.items[i]"
			} else {
				args[i] = fixed[i]
			}
		}
		call := fmt.Sprintf("%s(%s)", fn.GoName, strings.Join(args, ", "))
		if fn.Fallible {
			fmt.Fprintf(&b, "\t\t\t\tout[i], errs[i] = %s\n", call)
		} else {
			fmt.Fprintf(&b, "\t\t\t\tout[i] = %s\n", call)
		}
		b.WriteString("\t\t\t}\n\t\t}(start, end)\n\t}\n\twg.Wait()\n")
		if fn.Fallible {
			b.WriteString("\tfor _, err := range errs {\n\t\tif err != nil {\n\t\t\treturn out, err\n\t\t}\n\t}\n")
			b.WriteString("\treturn out, nil\n}\n\n")
		} else {
			b.WriteString("\treturn out\n}\n\n")
		}
		if numericKind(result.Kind) {
			fmt.Fprintf(&b, "// Rank 返回结果 >= min 的下标，结果好的在前（稳定排序）。\n")
			rankDecl := append(append([]string{}, fixedDecl...), "min "+resultType)
			fmt.Fprintf(&b, "func (b *%s) Rank(%s) []int {\n",
				className, strings.Join(rankDecl, ", "))
			callArgs := strings.Join(fixedArgs, ", ")
			if fn.Fallible {
				fmt.Fprintf(&b, "\tvalues, err := b.Run(%s)\n\tif err != nil {\n\t\treturn nil\n\t}\n", callArgs)
			} else {
				fmt.Fprintf(&b, "\tvalues := b.Run(%s)\n", callArgs)
			}
			b.WriteString("\tidx := make([]int, 0, len(values))\n")
			b.WriteString("\tfor i, v := range values {\n\t\tif v >= min {\n\t\t\tidx = append(idx, i)\n\t\t}\n\t}\n")
			b.WriteString("\tsort.SliceStable(idx, func(a, c int) bool { return values[idx[a]] > values[idx[c]] })\n")
			b.WriteString("\treturn idx\n}\n\n")
		}
	}
	return b.String(), nil
}

func batchFunction(m model.Manifest, batch model.Batch) (*model.Func, model.Type) {
	for i := range m.Functions {
		if m.Functions[i].Name == batch.Function {
			if len(m.Functions[i].Results) == 0 {
				return &m.Functions[i], model.Type{}
			}
			return &m.Functions[i], m.Functions[i].Results[0]
		}
	}
	return nil, model.Type{}
}

func batchScalarKind(k model.Kind) bool {
	switch k {
	case model.String, model.Int, model.Int64, model.Int32, model.Float64, model.Float32, model.Bool:
		return true
	}
	return false
}

func numericKind(k model.Kind) bool {
	switch k {
	case model.Int, model.Int64, model.Int32, model.Float64, model.Float32:
		return true
	}
	return false
}
