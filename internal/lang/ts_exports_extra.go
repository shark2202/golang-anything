package lang

import (
	"strings"

	"golang-anything/internal/model"
	"golang-anything/internal/tsparse"
)

// LocalType 是文件顶层的 interface 或 type 别名。
type LocalType struct {
	Name string
	// Text 是 interface 的整体或类型别名的右侧。
	Text string
	// Alias 表示没有类型参数的类型别名，使用时可直接用 Text 替换。
	Alias bool
}

// LocalTypes 返回文件顶层的接口和类型别名。语法错误时退回原 token 扫描器。
func LocalTypes(relPath string, src []byte) []LocalType {
	file, err := tsparse.Parse(tsGrammar(relPath), src)
	if err == nil {
		defer file.Close()
		if !file.HasError() {
			parsed := file.TSLocalTypes()
			var out []LocalType
			for _, t := range parsed {
				out = append(out, LocalType{Name: t.Name, Text: t.Text, Alias: t.Alias})
			}
			return out
		}
	}
	p := newTSParser(src)
	p.parse()
	return p.localTypes
}

// DeclaredFunctions 返回文件里声明的函数（含未导出），按声明顺序。
// 语法错误时退回原 token 扫描器。
func DeclaredFunctions(relPath string, src []byte) []model.Func {
	file, err := tsparse.Parse(tsGrammar(relPath), src)
	if err == nil {
		defer file.Close()
		if !file.HasError() {
			parsed := file.TS()
			resolver := &tsParser{aliases: parsed.Aliases}
			module := strings.TrimSuffix(relPath, extOf(relPath))
			// The old scanner kept one entry per name: the first declaration
			// position with the last parsed signature (overloads collapse).
			var order []string
			latest := map[string]model.Func{}
			for _, decl := range parsed.Funcs {
				if _, ok := latest[decl.Name]; !ok {
					order = append(order, decl.Name)
				}
				latest[decl.Name] = tsFunc(decl, decl.Name, module, resolver)
			}
			var out []model.Func
			for _, name := range order {
				out = append(out, latest[name])
			}
			return out
		}
	}
	return declaredFunctionsLegacy(relPath, src)
}

func declaredFunctionsLegacy(relPath string, src []byte) []model.Func {
	p := newTSParser(src)
	p.parse()
	module := strings.TrimSuffix(relPath, extOf(relPath))
	out := make([]model.Func, 0, len(p.order))
	for _, name := range p.order {
		r, ok := p.raw[name]
		if !ok {
			continue
		}
		out = append(out, p.function(name, r, module))
	}
	return out
}

func extOf(path string) string {
	if i := strings.LastIndexByte(path, '.'); i >= 0 {
		return path[i:]
	}
	return ""
}

// ExportedClass 是一个导出的类：构造参数和公开实例方法，或它必须留在
// TS 里的原因。
type ExportedClass struct {
	Name        string
	File        string
	Line        int
	Constructor []model.Param
	Methods     []model.Func
	Blocker     string
}

// ExportedClasses 返回顶层 `export class` 声明。类、成员与参数来自
// tree-sitter AST；语法错误时退回原 token 扫描器。
func ExportedClasses(relPath string, src []byte) []ExportedClass {
	file, err := tsparse.Parse(tsGrammar(relPath), src)
	if err == nil {
		defer file.Close()
		if !file.HasError() {
			parsed := file.TS()
			classes := file.TSClasses()
			resolver := &tsParser{aliases: parsed.Aliases}
			var out []ExportedClass
			for _, class := range classes {
				if class.Name == "" {
					continue
				}
				exported := ExportedClass{Name: class.Name, File: relPath, Line: class.Line}
				var blockers []string
				if class.Extends {
					blockers = append(blockers, "extends another class")
				}
				for _, member := range class.Members {
					switch member.Kind {
					case "constructor":
						exported.Constructor = tsClassParams(member.Params, resolver)
					case "field":
						if !member.Hidden && member.Name != "" {
							blockers = append(blockers, "public field `"+member.Name+"`")
						}
					case "method":
						if member.Hidden {
							continue
						}
						if member.Accessor {
							blockers = append(blockers, "accessor `"+member.Name+"`")
							continue
						}
						if member.Static {
							blockers = append(blockers, "static method `"+member.Name+"`")
							continue
						}
						fn := model.Func{
							Name:     member.Name,
							GoName:   model.GoName(member.Name),
							Params:   tsClassParams(member.Params, resolver),
							Receiver: class.Name,
							Line:     member.Line,
						}
						if member.HasReturn {
							if ret := resolver.resolveType(member.Return); ret.Kind != model.Void {
								fn.Results = []model.Type{ret}
							}
						} else {
							fn.Results = []model.Type{{Kind: model.Any}}
						}
						exported.Methods = append(exported.Methods, fn)
					}
				}
				exported.Blocker = strings.Join(blockers, ", ")
				out = append(out, exported)
			}
			return out
		}
	}
	return exportedClassesLegacy(relPath, src)
}

func tsClassParams(params []tsparse.Param, resolver *tsParser) []model.Param {
	var out []model.Param
	for _, p := range params {
		if p.This || p.Destructured || p.Variadic || p.Name == "" {
			continue
		}
		var t model.Type
		switch {
		case p.HasType:
			t = resolver.resolveType(p.Type)
		case p.HasDefault:
			t = inferTS(p.Default)
		default:
			t = model.Type{Kind: model.Any}
		}
		if p.Optional {
			inner := t
			t = model.Type{Kind: model.Optional, Elem: &inner}
		}
		param := model.Param{Name: p.Name, Type: t, HasDefault: p.HasDefault}
		if p.HasDefault {
			param.Default = tsDefaultLiteral(p.Default)
		}
		out = append(out, param)
	}
	return out
}

// exportedClassesLegacy is the pre-tree-sitter token scanner. It runs only
// when the grammar reports an error.
func exportedClassesLegacy(relPath string, src []byte) []ExportedClass {
	p := newTSParser(src)
	p.parse()
	toks := p.toks
	var out []ExportedClass
	for i := 0; i < len(toks); i++ {
		if toks[i].text != "class" {
			continue
		}
		exported := i > 0 && toks[i-1].text == "export"
		if !exported && i > 1 && toks[i-1].text == "default" && toks[i-2].text == "export" {
			exported = true
		}
		if !exported || i+1 >= len(toks) || !isTSIdent(toks[i+1].text) {
			continue
		}
		name := toks[i+1].text
		line := toks[i].line
		j := i + 2
		var blockers []string
		for j < len(toks) && toks[j].text != "{" {
			if toks[j].text == "extends" {
				blockers = append(blockers, "extends another class")
			}
			j++
		}
		if j >= len(toks) {
			continue
		}
		end := matchBrace(toks, j)
		class := ExportedClass{Name: name, File: relPath, Line: line}
		k := j + 1
		for k < end {
			if toks[k].text == ";" || toks[k].text == "," {
				k++
				continue
			}
			startLine := toks[k].line
			hidden, static, accessor := false, false, false
		modifiers:
			for k < end {
				switch toks[k].text {
				case "public":
					k++
				case "private", "protected":
					hidden = true
					k++
				case "readonly":
					k++
				case "async":
					k++
				case "static":
					static = true
					k++
				case "get", "set":
					accessor = true
					k++
				case "*":
					k++
				default:
					break modifiers
				}
			}
			if k >= end {
				break
			}
			nameTok := toks[k]
			if nameTok.kind != tsIdent {
				k = skipClassField(toks, k, end, startLine)
				continue
			}
			memberName := nameTok.text
			nk := k + 1
			if nk < end && toks[nk].text == "<" {
				nk = skipAngle(toks, nk)
			}
			if nk < end && toks[nk].text == "(" {
				pp := &tsParser{toks: toks, i: nk, aliases: p.aliases}
				paramsText, _ := pp.collectParens()
				nk = pp.i
				ret := ""
				if nk < end && toks[nk].text == ":" {
					ret = collectReturnType(toks, &nk, end)
				}
				if nk < end && toks[nk].text == "{" {
					nk = matchBrace(toks, nk) + 1
				} else if nk < end && toks[nk].text == ";" {
					nk++
				}
				params, _, _ := p.params(paramsText)
				if memberName == "constructor" {
					class.Constructor = params
				} else if hidden {
					// 私有/受保护方法不进入契约。
				} else if accessor {
					blockers = append(blockers, "accessor `"+memberName+"`")
				} else if static {
					blockers = append(blockers, "static method `"+memberName+"`")
				} else {
					fn := model.Func{
						Name:     memberName,
						GoName:   model.GoName(memberName),
						Params:   params,
						Receiver: name,
						Line:     nameTok.line,
					}
					if strings.TrimSpace(ret) != "" {
						t := p.resolveType(ret)
						if t.Kind != model.Void {
							fn.Results = []model.Type{t}
						}
					} else {
						fn.Results = []model.Type{{Kind: model.Any}}
					}
					class.Methods = append(class.Methods, fn)
				}
				k = nk
				continue
			}
			// 公开字段：留在 TS 里。
			if !hidden {
				blockers = append(blockers, "public field `"+memberName+"`")
			}
			k = skipClassField(toks, k, end, startLine)
		}
		class.Blocker = strings.Join(blockers, ", ")
		out = append(out, class)
		i = end
	}
	return out
}

// matchBrace 返回与 open 处 `{` 匹配的 `}` 的下标。
func matchBrace(toks []tsToken, open int) int {
	depth := 0
	for i := open; i < len(toks); i++ {
		switch toks[i].text {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(toks) - 1
}

func skipAngle(toks []tsToken, open int) int {
	depth := 0
	for i := open; i < len(toks); i++ {
		switch toks[i].text {
		case "<":
			depth++
		case ">":
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(toks)
}

func collectReturnType(toks []tsToken, k *int, end int) string {
	*k++ // :
	var parts []string
	depth := 0
	for *k < end {
		t := toks[*k].text
		if depth == 0 && (t == "{" || t == ";") {
			break
		}
		switch t {
		case "<", "(", "[":
			depth++
		case ">", ")", "]":
			if depth > 0 {
				depth--
			}
		}
		parts = append(parts, t)
		*k++
	}
	return joinTokensText(parts)
}

// skipClassField 跳过一个字段，直到 `;`、类体结束，或下一条不同行上的成员。
func skipClassField(toks []tsToken, k, end, startLine int) int {
	depth := 0
	for k < end {
		t := toks[k].text
		switch t {
		case "{", "(", "[":
			depth++
		case "}", ")", "]":
			if depth == 0 {
				return k
			}
			depth--
		case ";":
			if depth == 0 {
				return k + 1
			}
		}
		if depth == 0 && toks[k].line > startLine {
			return k
		}
		k++
	}
	return k
}
