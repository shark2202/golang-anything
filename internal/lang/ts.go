package lang

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang-anything/internal/drivers"
	"golang-anything/internal/model"
	"golang-anything/internal/pin"
	"golang-anything/internal/proc"
	"golang-anything/internal/risks"
	"golang-anything/internal/sandbox"
	"golang-anything/internal/tsparse"
)

type tsAdapter struct{}

func (tsAdapter) Lang() model.Lang { return model.Ts }

func (tsAdapter) Extensions() []string {
	return []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte", ".astro"}
}

func (tsAdapter) SourceRoot(root, _ string) string { return root }

func (a tsAdapter) Parse(relPath string, src []byte) model.Unit {
	text := ScriptOf(relPath, string(src))
	return parseTS(relPath, []byte(text))
}

func (a tsAdapter) Record(work string, m model.Manifest, casesIn, out string, opts Options) error {
	driver := filepath.Join(work, "record_driver.mjs")
	if err := os.WriteFile(driver, []byte(drivers.TSRecord), 0o644); err != nil {
		return err
	}
	node := opts.Node
	if node == "" {
		node = "node"
	}
	var args []string
	switch strings.ToLower(filepath.Ext(m.Unit)) {
	case ".ts", ".tsx", ".mts", ".cts":
		args = append(args, "--experimental-strip-types")
	}
	resolveFrom := ""
	if opts.ResolveFrom != "" {
		dir, register, err := PrepareNodeResolve(work, opts.ResolveFrom)
		if err != nil {
			return err
		}
		resolveFrom = dir
		args = append(args, "--import="+fileURL(register))
	}
	// 额外的 node 参数放在驱动脚本之前，与 rust-anything 的 --node-arg 一致。
	args = append(args, opts.NodeArgs...)
	modulePath := ""
	if opts.Module != "" {
		abs, err := filepath.Abs(opts.Module)
		if err != nil {
			return fmt.Errorf("--module：%w", err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return fmt.Errorf("--module：%w", err)
		}
		if info.IsDir() {
			return fmt.Errorf("--module 需要文件：%s", opts.Module)
		}
		modulePath = abs
	}
	// 录制驱动用这份表把省略的参数补成原始默认值，让 cases.jsonl 保存
	// 实际生效的完整调用（Go 没有默认参数）。只写能原样求值的字面量；
	// 其他表达式留在源语言，调用方需要显式传参。
	defaultsPath := filepath.Join(work, "defaults.json")
	if err := os.WriteFile(defaultsPath, tsDefaultsJSON(m.Functions), 0o644); err != nil {
		return err
	}
	args = append(args, driver, m.SourceRoot, m.Unit, casesIn, out, modulePath, defaultsPath)
	cmd := exec.Command(node, args...)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "CI=1", "NODE_NO_WARNINGS=1")
	if resolveFrom != "" {
		cmd.Env = append(cmd.Env, "GOLANG_ANYTHING_RESOLVE_FROM="+resolveFrom)
	}
	cmd.Env = pin.ApplyNodeEnv(cmd.Env, opts.Pin, opts.PinDir)
	if opts.CoverageDir != "" {
		cmd.Env = append(cmd.Env, "NODE_V8_COVERAGE="+opts.CoverageDir)
	}
	if opts.Sandbox != nil {
		wrapped, err := sandbox.Wrap(cmd, *opts.Sandbox)
		if err != nil {
			return err
		}
		cmd = wrapped
	}
	output, err := proc.Run(cmd, opts.Timeout)
	if err != nil {
		return tsError("Node 驱动失败", err, output)
	}
	return nil
}

// PrepareNodeResolve 校验 --resolve-from 目录，并在 work 下写出 Node 的
// resolve 钩子。返回钩子注册文件路径和绝对解析目录；record、bench 等所有
// 需要运行 TS/JS 原程序的命令共用这一份实现。
func PrepareNodeResolve(work, resolveFrom string) (dir, register string, err error) {
	dir, err = filepath.Abs(resolveFrom)
	if err != nil {
		return "", "", fmt.Errorf("--resolve-from：%w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", "", fmt.Errorf("--resolve-from：%w", err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("--resolve-from 需要文件夹：%s", resolveFrom)
	}
	if err := os.WriteFile(filepath.Join(work, "resolve.mjs"), []byte(tsResolveHook), 0o644); err != nil {
		return "", "", err
	}
	register = filepath.Join(work, "register.mjs")
	if err := os.WriteFile(register, []byte(tsRegisterHook), 0o644); err != nil {
		return "", "", err
	}
	return dir, register, nil
}

// fileURL 把绝对路径变成 Node 能作为 --import 参数使用的 file: URL。
func fileURL(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// tsRegisterHook 注册下面的 resolve 钩子。
const tsRegisterHook = "import { register } from 'node:module';\nregister('./resolve.mjs', import.meta.url);\n"

// tsResolveHook 复刻 rust-anything 的 Node 解析行为：相对导入可以省略扩展名
// （打包器风格），npm 包可以从 --resolve-from 的 node_modules 解析。
const tsResolveHook = `import { existsSync, statSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const extra = process.env.GOLANG_ANYTHING_RESOLVE_FROM;
const extensions = ['.ts', '.tsx', '.mts', '.cts', '.js', '.jsx', '.mjs', '.cjs'];

function isFile(p) {
  try {
    return !statSync(p).isDirectory();
  } catch {
    return false;
  }
}

function tryFile(base) {
  if (isFile(base)) return base;
  for (const ext of extensions) {
    if (isFile(base + ext)) return base + ext;
  }
  for (const ext of extensions) {
    const index = path.join(base, 'index' + ext);
    if (isFile(index)) return index;
  }
  return null;
}

export async function resolve(specifier, context, nextResolve) {
  if (specifier.startsWith('.') && context.parentURL) {
    const base = fileURLToPath(new URL(specifier, context.parentURL));
    const found = tryFile(base);
    if (found) return { url: pathToFileURL(found).href, shortCircuit: true };
  }
  if (extra && !specifier.startsWith('.') && !specifier.startsWith('/') &&
      !specifier.startsWith('file:') && !specifier.startsWith('data:') &&
      !specifier.startsWith('node:') && !path.isAbsolute(specifier)) {
    try {
      const require = createRequire(path.join(extra, 'noop.js'));
      const resolved = require.resolve(specifier);
      if (path.isAbsolute(resolved) && existsSync(resolved)) {
        return { url: pathToFileURL(resolved).href, shortCircuit: true };
      }
    } catch {}
  }
  return nextResolve(specifier, context);
}
`

func tsError(what string, err error, output string) error {
	return &driveError{what: what, err: err, output: output}
}

type driveError struct {
	what   string
	err    error
	output string
}

func (e *driveError) Error() string {
	return e.what + "：" + e.err.Error() + "\n" + tail(e.output, 30)
}

func (e *driveError) Unwrap() error { return e.err }

// ---- 词法 ----

type tsKind int

const (
	tsIdent tsKind = iota
	tsString
	tsNumber
	tsPunct
	tsTemplate
	tsEOF
)

type tsToken struct {
	kind tsKind
	text string
	line int
}

func tsLex(src string) []tsToken {
	var out []tsToken
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				if src[i] == '\n' {
					line++
				}
				i++
			}
			i += 2
		case c == '"' || c == '\'':
			start := i
			q := c
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == q {
					i++
					break
				}
				if src[i] == '\n' {
					line++
				}
				i++
			}
			out = append(out, tsToken{tsString, src[start:i], line})
		case c == '`':
			start := i
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '`' {
					i++
					break
				}
				if src[i] == '\n' {
					line++
				}
				i++
			}
			out = append(out, tsToken{tsTemplate, src[start:i], line})
		case isTSIdentStart(c):
			start := i
			for i < len(src) && isTSIdentPart(src[i]) {
				i++
			}
			out = append(out, tsToken{tsIdent, src[start:i], line})
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9':
			start := i
			for i < len(src) && (isTSIdentPart(src[i]) || src[i] == '.') {
				i++
			}
			out = append(out, tsToken{tsNumber, src[start:i], line})
		default:
			matched := false
			for _, p := range []string{"...", "===", "!==", "=>", "?.", "??", "==", "!=", "<=", ">=", "&&", "||", "**", "<<<", "<<", ">>>", ">>", "++", "--", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^="} {
				if strings.HasPrefix(src[i:], p) {
					out = append(out, tsToken{tsPunct, p, line})
					i += len(p)
					matched = true
					break
				}
			}
			if !matched {
				out = append(out, tsToken{tsPunct, string(c), line})
				i++
			}
		}
	}
	out = append(out, tsToken{tsEOF, "", line})
	return out
}

func isTSIdentStart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isTSIdentPart(c byte) bool {
	return isTSIdentStart(c) || c >= '0' && c <= '9'
}

// ---- 语法 ----

type tsRaw struct {
	params  string
	ret     string
	async   bool
	gen     bool
	generic bool
	line    int
}

type tsParser struct {
	toks        []tsToken
	i           int
	raw         map[string]tsRaw
	order       []string
	exported    map[string]bool
	exportOrder []string
	exportAlias map[string]string
	aliases     map[string]string
	localTypes  []LocalType
}

func newTSParser(src []byte) *tsParser {
	return &tsParser{
		toks:        tsLex(string(src)),
		raw:         map[string]tsRaw{},
		exported:    map[string]bool{},
		exportAlias: map[string]string{},
		aliases:     map[string]string{},
	}
}

// parseTS reads top-level exports with the tree-sitter grammar. The old token
// parser remains only as an isolated fallback when the grammar reports an
// error (for example an extension the grammar does not cover).
func parseTS(relPath string, src []byte) model.Unit {
	unit := tsUnit(relPath, src)
	file, err := tsparse.Parse(tsGrammar(relPath), src)
	if err != nil {
		return parseTSLegacy(relPath, src)
	}
	defer file.Close()
	if file.HasError() {
		return parseTSLegacy(relPath, src)
	}
	parsed := file.TS()
	byName := make(map[string]tsparse.Func, len(parsed.Funcs))
	for _, decl := range parsed.Funcs {
		byName[decl.Name] = decl
	}
	resolver := &tsParser{aliases: parsed.Aliases}
	seen := map[string]bool{}
	for _, ref := range parsed.Exports {
		if ref.Name == "" || seen[ref.Name] {
			continue
		}
		seen[ref.Name] = true
		decl, ok := byName[ref.Local]
		if !ok {
			continue
		}
		unit.Funcs = append(unit.Funcs, tsFunc(decl, ref.Name, unit.Module, resolver))
	}
	unit.Classes = tsClasses(file, resolver)
	model.LinkClasses(unit.Classes, unit.Funcs)
	unit.Risks = tsRisks(strings.Split(string(src), "\n"))
	return unit
}

// tsGrammar picks the grammar by extension: JSX needs the TSX grammar, plain
// JavaScript uses the JS grammar (which also keeps its JSX-in-.js recovery).
func tsGrammar(relPath string) tsparse.Lang {
	switch strings.ToLower(filepath.Ext(relPath)) {
	case ".js", ".mjs", ".cjs":
		return tsparse.JavaScript
	case ".tsx", ".jsx":
		return tsparse.TSX
	}
	return tsparse.TypeScript
}

func tsUnit(relPath string, src []byte) model.Unit {
	return model.Unit{
		Lang:    model.Ts,
		Path:    relPath,
		Module:  strings.TrimSuffix(relPath, filepath.Ext(relPath)),
		Package: model.PackageName(relPath),
		Lines:   strings.Count(string(src), "\n") + 1,
		Text:    string(src),
	}
}

// tsFunc maps a tree-sitter declaration to the dialect. Kept precedence is
// async > generator > generic > variadic > destructured, then the Promise
// return rule, matching the old parser.
func tsFunc(decl tsparse.Func, name, module string, resolver *tsParser) model.Func {
	fn := model.Func{
		Name:     name,
		GoName:   model.GoName(name),
		Fallible: true,
		Static:   true,
		Receiver: module,
		Line:     decl.Line,
		Calls:    decl.Calls,
	}
	variadic, destructured := false, false
	for _, p := range decl.Params {
		if p.This {
			continue
		}
		if p.Destructured {
			destructured = true
			continue
		}
		if p.Variadic {
			variadic = true
			continue
		}
		if p.Name == "" {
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
		fn.Params = append(fn.Params, param)
	}
	switch {
	case decl.Generic:
		fn.Kept = "generic function"
	case variadic:
		fn.Kept = "variadic parameters"
	case destructured:
		fn.Kept = "destructured parameter"
	}
	fn.Async = decl.Async
	fn.Generator = decl.Generator || isGeneratorReturn(decl.Return)
	if decl.Async && fn.Generator {
		fn.Kept = "async generator"
	}
	switch {
	case fn.Generator:
		yield, unsupported := generatorYield(decl.Return, resolver)
		if unsupported != "" {
			fn.Kept = unsupported
			break
		}
		fn.Results = []model.Type{{Kind: model.Stream, Elem: &yield}}
	case fn.Async:
		if decl.HasReturn {
			if ret := asyncResult(decl.Return, resolver); ret.Kind != model.Void {
				fn.Results = []model.Type{ret}
			}
		} else {
			fn.Results = []model.Type{{Kind: model.Any}}
		}
	case decl.HasReturn:
		if ret := resolver.resolveType(decl.Return); ret.Kind != model.Void {
			fn.Results = []model.Type{ret}
		}
	default:
		fn.Results = []model.Type{{Kind: model.Any}}
	}
	return fn
}

// parseTSLegacy is the pre-tree-sitter token parser. It runs only when the
// grammar reports an error.
func parseTSLegacy(relPath string, src []byte) model.Unit {
	p := newTSParser(src)
	p.parse()
	unit := tsUnit(relPath, src)
	seen := map[string]bool{}
	for _, name := range p.exportOrder {
		if seen[name] {
			continue
		}
		seen[name] = true
		source := name
		if alias, ok := p.exportAlias[name]; ok {
			source = alias
		}
		r, ok := p.raw[source]
		if !ok {
			continue
		}
		unit.Funcs = append(unit.Funcs, p.function(name, r, unit.Module))
	}
	unit.Risks = tsRisks(strings.Split(string(src), "\n"))
	return unit
}

func (p *tsParser) parse() {
	depth := 0
	for p.i < len(p.toks) {
		t := p.toks[p.i]
		if t.kind == tsEOF {
			return
		}
		if t.text == "{" {
			depth++
			p.i++
			continue
		}
		if t.text == "}" {
			if depth > 0 {
				depth--
			}
			p.i++
			continue
		}
		if depth != 0 {
			p.i++
			continue
		}
		switch t.text {
		case "export":
			p.parseExport()
		case "function", "async":
			p.parseDecl(false)
		case "const", "let", "var":
			p.parseDecl(false)
		case "type":
			p.parseAlias()
		case "interface":
			p.skipInterface()
		case "class":
			p.skipClass()
		case "module", "exports":
			p.parseCJS()
		default:
			p.i++
		}
	}
}

func (p *tsParser) parseExport() {
	p.i++ // export
	if p.i >= len(p.toks) {
		return
	}
	switch p.toks[p.i].text {
	case "default":
		p.i++
		p.skipDecl()
	case "{":
		p.parseExportList()
	case "type":
		p.parseAlias()
	case "interface":
		p.skipInterface()
	case "class":
		p.skipClass()
	default:
		p.parseDecl(true)
	}
}

func (p *tsParser) parseExportList() {
	p.i++ // {
	for p.i < len(p.toks) && p.toks[p.i].text != "}" {
		if p.toks[p.i].text == "type" {
			p.i++
			continue
		}
		local := p.toks[p.i].text
		if !isTSIdent(local) {
			p.i++
			continue
		}
		p.i++
		exported := local
		if p.i < len(p.toks) && p.toks[p.i].text == "as" {
			p.i++
			if p.i < len(p.toks) {
				exported = p.toks[p.i].text
				p.i++
			}
		}
		p.exportAlias[exported] = local
		p.addExport(exported)
		if p.i < len(p.toks) && p.toks[p.i].text == "," {
			p.i++
		}
	}
	if p.i < len(p.toks) {
		p.i++ // }
	}
}

func (p *tsParser) parseCJS() {
	start := p.i
	if p.toks[p.i].text == "module" {
		if p.i+2 >= len(p.toks) || p.toks[p.i+1].text != "." || p.toks[p.i+2].text != "exports" {
			p.i++
			return
		}
		p.i += 3
	} else if p.toks[p.i].text == "exports" {
		p.i++
	} else {
		p.i++
		return
	}
	if p.i < len(p.toks) && p.toks[p.i].text == "." {
		p.i++
		if p.i < len(p.toks) && isTSIdent(p.toks[p.i].text) {
			p.addExport(p.toks[p.i].text)
			p.i++
		}
		p.skipToSemicolon()
		return
	}
	if p.i < len(p.toks) && p.toks[p.i].text == "=" {
		p.i++
		if p.i < len(p.toks) && p.toks[p.i].text == "{" {
			p.i++
			for p.i < len(p.toks) && p.toks[p.i].text != "}" {
				if !isTSIdent(p.toks[p.i].text) {
					p.i++
					continue
				}
				name := p.toks[p.i].text
				p.i++
				if p.i < len(p.toks) && p.toks[p.i].text == ":" {
					p.i++
					if p.i < len(p.toks) && isTSIdent(p.toks[p.i].text) {
						name = p.toks[p.i].text
						p.i++
					}
				}
				p.addExport(name)
				if p.i < len(p.toks) && p.toks[p.i].text == "," {
					p.i++
				}
			}
			if p.i < len(p.toks) {
				p.i++ // }
			}
			p.skipToSemicolon()
			return
		}
		if p.i < len(p.toks) && (p.toks[p.i].text == "function" || p.toks[p.i].text == "async") {
			p.parseDecl(true)
			return
		}
		p.skipToSemicolon()
		return
	}
	_ = start
	p.skipToSemicolon()
}

func (p *tsParser) parseDecl(exported bool) {
	line := p.toks[p.i].line
	async := false
	if p.toks[p.i].text == "async" {
		async = true
		p.i++
	}
	if p.i >= len(p.toks) {
		return
	}
	if p.toks[p.i].text == "function" {
		p.i++
		gen := false
		if p.i < len(p.toks) && p.toks[p.i].text == "*" {
			gen = true
			p.i++
		}
		if p.i >= len(p.toks) || !isTSIdent(p.toks[p.i].text) {
			p.skipToSemicolon()
			return
		}
		name := p.toks[p.i].text
		p.i++
		generic := false
		if p.i < len(p.toks) && p.toks[p.i].text == "<" {
			p.collectAngle()
			generic = true
		}
		if p.i >= len(p.toks) || p.toks[p.i].text != "(" {
			p.skipToSemicolon()
			return
		}
		params, _ := p.collectParens()
		ret := ""
		if p.i < len(p.toks) && p.toks[p.i].text == ":" {
			p.i++
			ret = p.collectType("{", ";", "=>")
		}
		if p.i < len(p.toks) && p.toks[p.i].text == "{" {
			p.skipBlock()
		} else if p.i < len(p.toks) && p.toks[p.i].text == ";" {
			p.i++
		}
		p.record(name, tsRaw{params, ret, async, gen, generic, line}, exported)
		return
	}
	if p.toks[p.i].text == "const" || p.toks[p.i].text == "let" || p.toks[p.i].text == "var" {
		p.i++
		if p.i >= len(p.toks) || !isTSIdent(p.toks[p.i].text) {
			p.skipToSemicolon()
			return
		}
		name := p.toks[p.i].text
		p.i++
		if p.i < len(p.toks) && p.toks[p.i].text == ":" {
			p.i++
			p.collectType("=", ";")
		}
		if p.i >= len(p.toks) || p.toks[p.i].text != "=" {
			p.skipToSemicolon()
			return
		}
		p.i++
		if p.i < len(p.toks) && p.toks[p.i].text == "async" {
			async = true
			p.i++
		}
		if p.i < len(p.toks) && p.toks[p.i].text == "function" {
			p.parseDecl(exported)
			return
		}
		if p.i >= len(p.toks) || p.toks[p.i].text != "(" {
			p.skipToSemicolon()
			return
		}
		params, _ := p.collectParens()
		ret := ""
		if p.i < len(p.toks) && p.toks[p.i].text == ":" {
			p.i++
			ret = p.collectType("=>", "{", ";")
		}
		if p.i < len(p.toks) && p.toks[p.i].text == "=>" {
			p.i++
		}
		if p.i < len(p.toks) && p.toks[p.i].text == "{" {
			p.skipBlock()
		} else {
			p.skipExpression()
		}
		p.record(name, tsRaw{params, ret, async, false, false, line}, exported)
		return
	}
	p.skipToSemicolon()
}

func (p *tsParser) record(name string, r tsRaw, exported bool) {
	if name == "" || !isTSIdent(name) {
		return
	}
	if _, ok := p.raw[name]; !ok {
		p.order = append(p.order, name)
	}
	p.raw[name] = r
	if exported {
		p.addExport(name)
	}
}

func (p *tsParser) addExport(name string) {
	if !p.exported[name] {
		p.exported[name] = true
		p.exportOrder = append(p.exportOrder, name)
	}
}

func (p *tsParser) parseAlias() {
	p.i++ // type
	if p.i >= len(p.toks) || !isTSIdent(p.toks[p.i].text) {
		p.skipToSemicolon()
		return
	}
	name := p.toks[p.i].text
	p.i++
	generic := false
	if p.i < len(p.toks) && p.toks[p.i].text == "<" {
		p.collectAngle()
		generic = true
	}
	if p.i >= len(p.toks) || p.toks[p.i].text != "=" {
		p.skipToSemicolon()
		return
	}
	p.i++
	text := p.collectType(";")
	if strings.HasPrefix(strings.TrimSpace(text), "{") {
		p.aliases[name] = "Record<string, any>"
	} else {
		p.aliases[name] = text
	}
	p.localTypes = append(p.localTypes, LocalType{Name: name, Text: text, Alias: !generic})
	if p.i < len(p.toks) && p.toks[p.i].text == ";" {
		p.i++
	}
}

func (p *tsParser) skipInterface() {
	p.i++
	name := ""
	if p.i < len(p.toks) && isTSIdent(p.toks[p.i].text) {
		name = p.toks[p.i].text
		p.aliases[name] = "Record<string, any>"
		p.i++
	}
	for p.i < len(p.toks) && p.toks[p.i].text != "{" && p.toks[p.i].text != ";" {
		p.i++
	}
	if p.i < len(p.toks) && p.toks[p.i].text == "{" {
		body := p.collectBlockText()
		if name != "" {
			p.localTypes = append(p.localTypes, LocalType{Name: name, Text: "{" + body + "}", Alias: false})
		}
	} else if p.i < len(p.toks) {
		p.i++
	}
}

func (p *tsParser) skipClass() {
	p.i++
	for p.i < len(p.toks) && p.toks[p.i].text != "{" && p.toks[p.i].text != ";" {
		p.i++
	}
	if p.i < len(p.toks) && p.toks[p.i].text == "{" {
		p.skipBlock()
	} else if p.i < len(p.toks) {
		p.i++
	}
}

func (p *tsParser) skipDecl() {
	if p.i >= len(p.toks) {
		return
	}
	switch p.toks[p.i].text {
	case "function", "async", "const", "let", "var":
		p.parseDecl(false)
	case "{":
		p.skipBlock()
	default:
		p.skipToSemicolon()
	}
}

func (p *tsParser) collectParens() (string, bool) {
	if p.i >= len(p.toks) || p.toks[p.i].text != "(" {
		return "", false
	}
	start := p.i
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				text := joinTokens(p.toks[start+1 : p.i])
				p.i++
				return text, true
			}
		}
		p.i++
	}
	return "", false
}

func (p *tsParser) collectAngle() {
	if p.i >= len(p.toks) || p.toks[p.i].text != "<" {
		return
	}
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "<":
			depth++
		case ">":
			depth--
			if depth == 0 {
				p.i++
				return
			}
		}
		p.i++
	}
}

func (p *tsParser) collectType(stops ...string) string {
	var parts []string
	depth := 0
	for p.i < len(p.toks) {
		t := p.toks[p.i].text
		if depth == 0 && contains(stops, t) {
			break
		}
		switch t {
		case "<", "(", "[", "{":
			depth++
		case ">", ")", "]", "}":
			if depth > 0 {
				depth--
			}
		}
		parts = append(parts, t)
		p.i++
	}
	return joinTokensText(parts)
}

func (p *tsParser) skipBlock() {
	if p.i >= len(p.toks) || p.toks[p.i].text != "{" {
		return
	}
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				p.i++
				return
			}
		}
		p.i++
	}
}

// collectBlockText 读取一个 `{...}` 块，返回其中的 token 文本，并把 p.i 移到
// 右花括号之后。
func (p *tsParser) collectBlockText() string {
	if p.i >= len(p.toks) || p.toks[p.i].text != "{" {
		return ""
	}
	start := p.i + 1
	depth := 1
	p.i++
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				body := joinTokens(p.toks[start:p.i])
				p.i++
				return body
			}
		}
		p.i++
	}
	return joinTokens(p.toks[start:p.i])
}

func (p *tsParser) skipExpression() {
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			if depth == 0 {
				return
			}
			depth--
		case ";":
			if depth == 0 {
				p.i++
				return
			}
		}
		p.i++
	}
}

func (p *tsParser) skipToSemicolon() {
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			if depth == 0 {
				return
			}
			depth--
		case ";":
			if depth == 0 {
				p.i++
				return
			}
		}
		p.i++
	}
}

func (p *tsParser) function(name string, r tsRaw, module string) model.Func {
	params, variadic, destructured := p.params(r.params)
	fn := model.Func{
		Name:     name,
		GoName:   model.GoName(name),
		Params:   params,
		Fallible: true,
		Static:   true,
		Receiver: module,
		Line:     r.line,
	}
	switch {
	case r.generic:
		fn.Kept = "generic function"
	case variadic:
		fn.Kept = "variadic parameters"
	case destructured:
		fn.Kept = "destructured parameter"
	}
	fn.Async = r.async
	fn.Generator = r.gen || isGeneratorReturn(r.ret)
	if r.async && fn.Generator {
		fn.Kept = "async generator"
	}
	switch {
	case fn.Generator:
		yield, unsupported := generatorYield(r.ret, p)
		if unsupported != "" {
			fn.Kept = unsupported
			break
		}
		fn.Results = []model.Type{{Kind: model.Stream, Elem: &yield}}
	case fn.Async:
		if strings.TrimSpace(r.ret) != "" {
			ret := asyncResult(r.ret, p)
			if ret.Kind != model.Void {
				fn.Results = []model.Type{ret}
			}
		} else {
			fn.Results = []model.Type{{Kind: model.Any}}
		}
	case strings.TrimSpace(r.ret) != "":
		ret := p.resolveType(r.ret)
		if ret.Kind != model.Void {
			fn.Results = []model.Type{ret}
		}
	default:
		fn.Results = []model.Type{{Kind: model.Any}}
	}
	return fn
}

// isGeneratorReturn 报告返回注解是否是生成器/迭代器容器。没有 `*` 的
// 函数也可能声明返回 Generator<T> 并返回一个已有序列。
func isGeneratorReturn(ret string) bool {
	name, _ := model.SplitGeneric(strings.TrimSpace(ret))
	switch name {
	case "Generator", "Iterator", "Iterable", "IterableIterator", "AsyncGenerator", "AsyncIterator", "AsyncIterable":
		return true
	}
	return false
}

// asyncResult 取 Promise<T> 的 T；不是 Promise 时按声明类型本身处理。
func asyncResult(text string, p *tsParser) model.Type {
	text = strings.TrimSpace(text)
	name, args := model.SplitGeneric(text)
	switch name {
	case "Promise", "PromiseLike":
		if len(args) == 1 {
			return p.resolveType(args[0])
		}
		return model.Type{Kind: model.Any}
	}
	return p.resolveType(text)
}

// generatorYield 取 Generator<T, ...> / Iterator<T> / Iterable<T> /
// IterableIterator<T> 的 T。异步生成器与无法识别的返回类型留在源语言。
func generatorYield(text string, p *tsParser) (model.Type, string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return model.Type{Kind: model.Any}, ""
	}
	name, args := model.SplitGeneric(text)
	switch name {
	case "AsyncGenerator", "AsyncIterable", "AsyncIterator", "AsyncIterableIterator":
		return model.Type{}, "async generator"
	case "Generator", "IterableIterator", "Iterator", "Iterable", "ReadonlyArray", "Array":
		if len(args) == 0 {
			return model.Type{Kind: model.Any}, ""
		}
		return p.resolveType(args[0]), ""
	case "Promise":
		// Promise<Iterator<T>> is not a generator; the declared function is
		// async without yield state we can reproduce.
		return model.Type{}, "async generator"
	}
	return p.resolveType(text), ""
}

func (p *tsParser) params(text string) ([]model.Param, bool, bool) {
	var out []model.Param
	variadic := false
	destructured := false
	for _, part := range model.SplitTop(text, ',') {
		part = strings.TrimSpace(part)
		if part == "" || part == "this" || strings.HasPrefix(part, "this:") {
			continue
		}
		if strings.HasPrefix(part, "...") {
			variadic = true
			continue
		}
		if strings.HasPrefix(part, "{") || strings.HasPrefix(part, "[") {
			destructured = true
			continue
		}
		left, def, hasDefault := splitFirst(part, '=')
		name, typeText := left, ""
		if i := indexTop(left, ':'); i >= 0 {
			name = strings.TrimSpace(left[:i])
			typeText = strings.TrimSpace(left[i+1:])
		}
		optional := strings.HasSuffix(strings.TrimSpace(name), "?")
		name = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(name), "?"))
		if name == "" {
			continue
		}
		var t model.Type
		switch {
		case typeText != "":
			t = p.resolveType(typeText)
		case hasDefault:
			t = inferTS(def)
		default:
			t = model.Type{Kind: model.Any}
		}
		if optional {
			inner := t
			t = model.Type{Kind: model.Optional, Elem: &inner}
		}
		// 默认值让参数在调用方可以省略。能脱离原始模块求值的自包含表达式
		// （字面量、运算、数组/对象、确定性内置调用）保存为紧凑文本，供生成
		// 的宿主 wrapper 和录制驱动还原默认调用；依赖原始模块运行时的表达式
		// 留空（调用方需显式传参，wrapper 会留下注释）。
		out = append(out, model.Param{
			Name:       name,
			Type:       t,
			HasDefault: hasDefault,
			Default:    tsDefaultLiteral(def),
		})
	}
	return out, variadic, destructured
}

// tsDefaultsJSON 生成录制驱动的参数默认值表：函数名 -> 参数下标 -> 字面量。
// 驱动用 `new Function('return (literal)')()` 求值，所以只包含 tsDefaultLiteral
// 认可的表达式；缺省时驱动保持原调用不变。
func tsDefaultsJSON(fns []model.Func) []byte {
	defaults := map[string]map[string]string{}
	for _, fn := range fns {
		for i, p := range fn.Params {
			lit := tsDefaultLiteral(p.Default)
			if !p.HasDefault || lit == "" {
				continue
			}
			if defaults[fn.Name] == nil {
				defaults[fn.Name] = map[string]string{}
			}
			defaults[fn.Name][strconv.Itoa(i)] = lit
		}
	}
	b, err := json.Marshal(defaults)
	if err != nil {
		return []byte("{}")
	}
	return b
}

func (p *tsParser) resolveType(text string) model.Type {
	text = strings.TrimSpace(text)
	if parts := model.SplitTop(text, '|'); len(parts) > 1 {
		for i, part := range parts {
			parts[i] = p.expandAlias(strings.TrimSpace(part))
		}
		text = strings.Join(parts, " | ")
	} else {
		text = p.expandAlias(text)
	}
	return model.ParseTSType(text)
}

func (p *tsParser) expandAlias(text string) string {
	for depth := 0; depth < 10; depth++ {
		name, args := model.SplitGeneric(text)
		if len(args) != 0 {
			break
		}
		alias, ok := p.aliases[strings.TrimSpace(name)]
		if !ok || strings.TrimSpace(alias) == text {
			break
		}
		text = alias
	}
	return text
}

func inferTS(expr string) model.Type {
	expr = strings.TrimSpace(expr)
	switch {
	case expr == "true" || expr == "false":
		return model.Type{Kind: model.Bool}
	case expr == "null" || expr == "undefined":
		return model.Type{Kind: model.Optional, Elem: &model.Type{Kind: model.Any}}
	case expr == "[]":
		return model.Type{Kind: model.List, Elem: &model.Type{Kind: model.Any}}
	case expr == "{}":
		return model.Type{Kind: model.Map, Key: &model.Type{Kind: model.String}, Elem: &model.Type{Kind: model.Any}}
	case len(expr) >= 2 && (expr[0] == '"' || expr[0] == '\'' || expr[0] == '`'):
		return model.Type{Kind: model.String}
	case isNumberText(expr):
		return model.Type{Kind: model.Float64}
	}
	return model.Type{Kind: model.Any}
}

func joinTokens(toks []tsToken) string {
	parts := make([]string, len(toks))
	for i, t := range toks {
		parts[i] = t.text
	}
	return joinTokensText(parts)
}

func joinTokensText(parts []string) string {
	return strings.Join(parts, " ")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func isTSIdent(s string) bool {
	if s == "" || !isTSIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isTSIdentPart(s[i]) {
			return false
		}
	}
	return true
}

func splitFirst(s string, sep byte) (string, string, bool) {
	depth := 0
	var quote byte
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			if depth > 0 {
				depth--
			}
		default:
			if c == sep && depth == 0 {
				return s[:i], strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return s, "", false
}

func indexTop(s string, sep byte) int {
	depth := 0
	var quote byte
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			if depth > 0 {
				depth--
			}
		default:
			if c == sep && depth == 0 {
				return i
			}
		}
	}
	return -1
}

// ---- 风险 ----

type tsRisk struct {
	title    string
	severity string
	re       *regexp.Regexp
}

var tsRisksList = []tsRisk{
	{"动态代码（eval、new Function）", "high", regexp.MustCompile(`\b(eval|Function)\s*\(`)},
	{"异常", "low", regexp.MustCompile(`\b(throw|try)\b`)},
	{"有序集合顺序", "medium", regexp.MustCompile(`Object\.(keys|entries|values|fromEntries)|new (Map|Set)\b|for\s*\([^)]*\bin\b[^)]*\)`)},
	{"时钟与随机数", "low", regexp.MustCompile(`Date\.now\s*\(|Math\.random|performance\.now|crypto\.(randomUUID|getRandomValues)`)},
	{"异步与 Promise", "medium", regexp.MustCompile(`\basync\b|\bawait\b`)},
	{"生成器", "medium", regexp.MustCompile(`function\s*\*|\byield\b`)},
	{"类继承", "medium", regexp.MustCompile(`\bclass\b[^\n{]*\bextends\b`)},
	{"JSON 往返", "low", regexp.MustCompile(`JSON\.(parse|stringify)`)},
	{"字符串偏移与切片", "high", regexp.MustCompile(`\.(slice|substring|substr|charAt|charCodeAt|codePointAt|indexOf|lastIndexOf|padStart|padEnd|matchAll|exec|indices|lastIndex)\s*\(|\.(?:indices|lastIndex)\b`)},
	{"Intl 与区域感知字符串", "high", regexp.MustCompile(`\bIntl\.|localeCompare|toLocale|\.normalize\s*\(\s*(?:["'` + "`" + `]NF|\))`)},
	{"URL 与编码 API", "medium", regexp.MustCompile(`new URL|URLSearchParams|TextEncoder|TextDecoder|atob|btoa`)},
	{"反射与原型", "medium", regexp.MustCompile(`\b(Proxy|WeakRef|FinalizationRegistry|Symbol)\b|(?:Object\.)?(?:get|set)PrototypeOf|defineProperty|Object\.freeze`)},
	{"动态类型", "medium", regexp.MustCompile(`:\s*any\b|\bas\s+any\b|<any>`)},
	{"数字语义", "low", regexp.MustCompile(`\bparseInt\b|\bparseFloat\b|Math\.round|toFixed|Number\.parse(Int|Float)`)},
}

// 回调按 rust-anything 的 AST 计数：TSFunctionType（类型位置的
// `(...) => T`）和 TSMethodSignature（interface/type 字面量里的方法签名），
// 不算箭头函数表达式。类型位置不只在 `:` 后：泛型实参、约束、联合/交叉、
// 元组、返回值里的函数类型都算（见 tsIsFunctionType）。
var (
	tsFuncTypeCandidate = regexp.MustCompile(`\([^()]*\)\s*=>`)
	tsMethodSignature   = regexp.MustCompile(`^\s*(?:readonly\s+)?(?:get\s+|set\s+)?[A-Za-z_$][\w$]*\s*\??\s*(?:<[^>]*>)?\s*\(`)
	tsTypeBracePrefix   = regexp.MustCompile(`\b(?:interface\s+[A-Za-z_$][\w$]*[^{]*|type\s+[A-Za-z_$][\w$]*\s*(?:<.*>)?\s*=|enum\s+[A-Za-z_$][\w$]*)\s*$`)
	tsClassBracePrefix  = regexp.MustCompile(`\bclass\s+[A-Za-z_$][\w$]*[^{]*$`)
	tsObjectPrefix      = regexp.MustCompile(`(?:[=(\[,:]|\breturn|\?)\s*$`)
	tsTypeAliasPending  = regexp.MustCompile(`^\s*(?:export\s+)?type\s+[A-Za-z_$][\w$]*\s*(?:<.*>)?\s*=\s*$`)
	tsTypeAliasPrefix   = regexp.MustCompile(`^\s*(?:export\s+)?(?:declare\s+)?type\s+[A-Za-z_$][\w$]*`)
	tsVarDeclPrefix     = regexp.MustCompile(`^\s*(?:export\s+)?(?:declare\s+)?(?:const|let|var)\s+`)
	tsAsType            = regexp.MustCompile(`\b(?:as|satisfies)\s*$`)
)

type tsRiskCtx struct {
	typeDepth     int
	objectDepth   int
	typeAliasLine bool
}

// tsBraceKind classifies a `{` from the text before it: a type body, an object
// literal (whose arrow values are expressions, not function types), or a block.
func tsBraceKind(prefix string) byte {
	if tsTypeBracePrefix.MatchString(prefix) {
		return 't'
	}
	if tsClassBracePrefix.MatchString(prefix) {
		return 'b'
	}
	if tsObjectPrefix.MatchString(prefix) {
		return 'o'
	}
	return 'b'
}

func scanTSBraces(code string, from, to int, ctx *tsRiskCtx) {
	if to > len(code) {
		to = len(code)
	}
	for i := from; i < to; i++ {
		switch code[i] {
		case '{':
			kind := byte('t')
			if ctx.typeDepth == 0 {
				if ctx.typeAliasLine && strings.TrimSpace(code[:i]) == "" {
					kind = 't'
				} else {
					kind = tsBraceKind(code[:i])
				}
			}
			switch kind {
			case 't':
				ctx.typeDepth++
			case 'o':
				ctx.objectDepth++
			}
		case '}':
			if ctx.typeDepth > 0 {
				ctx.typeDepth--
			} else if ctx.objectDepth > 0 {
				ctx.objectDepth--
			}
		}
	}
}

func isTSIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// tsValueAssignment finds the `=` that starts a const/let/var initializer,
// skipping `=>`, `==`, `<=`, `>=`, `!=` and compound assignments. Arrows after
// it are expressions; arrows before it are type annotations.
func tsValueAssignment(prefix string) int {
	if !tsVarDeclPrefix.MatchString(prefix) {
		return -1
	}
	for i := 0; i < len(prefix); i++ {
		if prefix[i] != '=' {
			continue
		}
		if i+1 < len(prefix) && (prefix[i+1] == '>' || prefix[i+1] == '=') {
			i++
			continue
		}
		if i > 0 && strings.ContainsRune("=!<>+-*/%&|^?", rune(prefix[i-1])) {
			continue
		}
		return i
	}
	return -1
}

func tsInValuePosition(prefix string) bool {
	eq := tsValueAssignment(prefix)
	return eq >= 0 && len(prefix) > eq
}

// tsTypeAliasBefore reports whether the text is the right-hand side of a type
// alias (`type X = ...`), where every function type is a type position.
func tsTypeAliasBefore(prefix string) bool {
	return tsTypeAliasPrefix.MatchString(prefix)
}

// tsAnnotationBefore reports whether a type annotation's `:` precedes the
// text. A `?` before the colon in a non-type line is a ternary, not a type.
func tsAnnotationBefore(prefix string) bool {
	colon := strings.LastIndexByte(prefix, ':')
	if colon < 0 {
		return false
	}
	head := strings.TrimRight(prefix[:colon], " \t")
	if head == "" {
		return false
	}
	last := head[len(head)-1]
	if !isTSIdentByte(last) && last != ')' && last != ']' && last != '>' {
		return false
	}
	// `cb?: T` is an optional marker, not a ternary.
	if !strings.HasSuffix(head, "?") && strings.Contains(prefix[:colon], "?") && !tsTypeAliasBefore(prefix) {
		return false
	}
	return true
}

// tsInsideTypeArgs follows unmatched `<...>` pairs that start after an
// identifier, `)`, `]` or `>`, so `Array<(x) => void>` is a type position but
// `a < b, (x) => y` is not.
func tsInsideTypeArgs(prefix string) bool {
	depth := 0
	for i := 0; i < len(prefix); i++ {
		switch prefix[i] {
		case '<':
			if i > 0 {
				prev := prefix[i-1]
				if isTSIdentByte(prev) || prev == ')' || prev == ']' || prev == '>' {
					depth++
				}
			}
		case '>':
			if i > 0 && prefix[i-1] == '=' {
				continue
			}
			if depth > 0 {
				depth--
			}
		}
	}
	return depth > 0
}

func tsIsFunctionType(code string, start int, ctx tsRiskCtx) bool {
	if ctx.objectDepth > 0 {
		return false
	}
	prefix := code[:start]
	before := strings.TrimRight(prefix, " \t")
	// A constructor type (`new (x) => A`) is TSConstructorType, which
	// rust-anything does not count as a callback.
	if strings.HasSuffix(before, "new") {
		return false
	}
	if ctx.typeDepth > 0 || ctx.typeAliasLine || tsTypeAliasBefore(prefix) {
		return true
	}
	value := tsInValuePosition(prefix)
	switch {
	case strings.HasSuffix(before, ":"):
		return true
	case tsAsType.MatchString(before):
		return true
	case strings.HasSuffix(before, "extends"), strings.HasSuffix(before, "implements"):
		return true
	case strings.HasSuffix(before, "keyof"), strings.HasSuffix(before, "typeof"),
		strings.HasSuffix(before, "infer"), strings.HasSuffix(before, "readonly"):
		return true
	case tsInsideTypeArgs(prefix):
		return true
	}
	if value {
		return false
	}
	if tsAnnotationBefore(prefix) {
		switch {
		case strings.HasSuffix(before, "=>"), strings.HasSuffix(before, "|"),
			strings.HasSuffix(before, "&"), strings.HasSuffix(before, "("),
			strings.HasSuffix(before, ","), strings.HasSuffix(before, "["),
			strings.HasSuffix(before, ">"):
			return true
		}
	}
	// A union split over lines starts with `|` or `&`.
	trimmed := strings.TrimLeft(prefix, " \t")
	if strings.HasPrefix(trimmed, "|") || strings.HasPrefix(trimmed, "&") {
		return true
	}
	return false
}

// tsCallbackHits counts function types and interface/type-literal method
// signatures on a line while tracking which braces are type bodies and which
// are object literals.
func tsCallbackHits(code string, ctx *tsRiskCtx) int {
	hits := 0
	pos := 0
	for _, m := range tsFuncTypeCandidate.FindAllStringIndex(code, -1) {
		scanTSBraces(code, pos, m[0], ctx)
		if tsIsFunctionType(code, m[0], *ctx) {
			hits++
		}
		pos = m[1]
	}
	scanTSBraces(code, pos, len(code), ctx)
	if ctx.typeDepth > 0 && !tsConstructorSignature(code) && tsMethodSignature.MatchString(code) {
		hits++
	}
	ctx.typeAliasLine = tsTypeAliasPending.MatchString(code)
	return hits
}

// tsConstructorSignature excludes `new (...)` and `abstract new (...)`, which
// rust-anything parses as construct/constructor signatures, not callbacks.
func tsConstructorSignature(code string) bool {
	trimmed := strings.TrimLeft(code, " \t")
	if strings.HasPrefix(trimmed, "new") {
		rest := strings.TrimLeft(trimmed[len("new"):], " \t")
		return strings.HasPrefix(rest, "(") || strings.HasPrefix(rest, "<")
	}
	if strings.HasPrefix(trimmed, "abstract") {
		rest := strings.TrimLeft(trimmed[len("abstract"):], " \t")
		return strings.HasPrefix(rest, "new")
	}
	return false
}

var tsPromiseRef = regexp.MustCompile(`\bPromise\b`)

// tsPromiseRiskCount counts `Promise` references that are values, not types:
// `Promise.resolve()` is async work, `Promise<string>` is only a type.
func tsPromiseRiskCount(code string, start tsRiskCtx) int {
	hits := 0
	pos := 0
	for _, m := range tsPromiseRef.FindAllStringIndex(code, -1) {
		scanTSBraces(code, pos, m[0], &start)
		if !tsInTypePosition(code, m[0], start) {
			hits++
		}
		pos = m[1]
	}
	return hits
}

// tsInTypePosition reports whether at sits in a type annotation, type alias,
// type argument list, constraint or declaration body.
func tsInTypePosition(code string, at int, ctx tsRiskCtx) bool {
	prefix := code[:at]
	if ctx.typeDepth > 0 || ctx.typeAliasLine || tsTypeAliasBefore(prefix) {
		return true
	}
	if tsInsideTypeArgs(prefix) {
		return true
	}
	before := strings.TrimRight(prefix, " \t")
	if strings.HasSuffix(before, "extends") || strings.HasSuffix(before, "implements") {
		return true
	}
	if !tsInValuePosition(prefix) && tsAnnotationBefore(prefix) {
		return true
	}
	return false
}

// tsBitwiseRiskCount counts bitwise operators that rust-anything's AST sees as
// BinaryExpression nodes: `&`, `|`, `^`, `<<`, `>>`, `>>>`. A union or
// intersection in a type is not an expression, and `&&`/`||` are logical, so
// neither is counted. Compound assignment (`|=`) is an AssignmentExpression in
// rust-anything and is skipped too.
func tsBitwiseRiskCount(code string, ctx tsRiskCtx, typeContinuation bool) int {
	// A `|`/`&` at the start of a line continues a union/intersection that was
	// split over lines; it is type syntax even though the `type X =` line is
	// no longer current. The caller tracks the continuation so the same shape
	// in a value expression (`const x = a` newline `& b`) is still counted.
	if typeContinuation {
		return 0
	}
	hits := 0
	for i := 0; i < len(code); i++ {
		var width int
		switch code[i] {
		case '>':
			if i+1 < len(code) && code[i+1] == '>' {
				width = 2
				if i+2 < len(code) && code[i+2] == '>' {
					width = 3
				}
			}
		case '<':
			if i+1 < len(code) && code[i+1] == '<' {
				width = 2
			}
		case '&', '|':
			if i+1 < len(code) && code[i+1] == code[i] {
				i++ // `&&` / `||`
				continue
			}
			width = 1
		case '^':
			width = 1
		}
		if width == 0 {
			continue
		}
		after := i + width
		if after < len(code) && code[after] == '=' {
			i = after // compound assignment
			continue
		}
		if !tsInTypePosition(code, i, ctx) {
			hits++
		}
		i = after - 1
	}
	return hits
}

var tsRegexpCtor = regexp.MustCompile(`\bRegExp\s*\(`)

// tsRegexpTitle decides the risk of a RegExp constructor from the text after
// `RegExp(`. Whitespace includes newlines, so a pattern on the next line is
// read like rust-anything's AST does.
func tsRegexpTitle(rest string) string {
	pattern, flags, ok := tsFirstStringArg(rest)
	if !ok {
		return "动态正则"
	}
	if regexNeedsFancy(pattern, flags) || regexFoldsDifferently(pattern, flags) {
		return "Go regexp 缺少的正则特性"
	}
	return ""
}

func isTSSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

// tsDateRisks mirrors rust-anything's Date nodes: Date.parse is date parsing,
// new Date() reads the clock, and new Date(arg) with a non-number argument is
// date parsing. Arguments may sit on the next line.
func tsDateRisks(masked, raw string) []struct {
	title string
	line  int
} {
	var out []struct {
		title string
		line  int
	}
	add := func(title string, at int) {
		out = append(out, struct {
			title string
			line  int
		}{title, 1 + strings.Count(masked[:at], "\n")})
	}
	for _, loc := range tsDateParse.FindAllStringIndex(masked, -1) {
		add("日期解析", loc[0])
	}
	for _, loc := range tsNewDate.FindAllStringIndex(masked, -1) {
		if loc[1] > len(raw) {
			continue
		}
		rest := raw[loc[1]:]
		i := 0
		for i < len(rest) && isTSSpace(rest[i]) {
			i++
		}
		if i >= len(rest) || rest[i] == ')' {
			add("时钟与随机数", loc[0])
			continue
		}
		if isTSNumberStart(rest[i:]) {
			continue
		}
		add("日期解析", loc[0])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].line < out[j].line })
	return out
}

var (
	tsDateParse = regexp.MustCompile(`\bDate\s*\.\s*parse\s*\(`)
	tsNewDate   = regexp.MustCompile(`\bnew\s+Date\s*\(`)
)

func isTSNumberStart(s string) bool {
	if s == "" {
		return false
	}
	c := s[0]
	if c >= '0' && c <= '9' {
		return true
	}
	if c == '.' && len(s) > 1 && s[1] >= '0' && s[1] <= '9' {
		return true
	}
	if (c == '-' || c == '+') && len(s) > 1 {
		n := s[1]
		return n >= '0' && n <= '9' || n == '.'
	}
	return false
}

// tsRegexpRisks returns the risk and line of every RegExp constructor call.
// The call is found in masked (strings blanked), while its first argument is
// read from raw so a string literal can still be checked for RE2 features.
func tsRegexpRisks(masked, raw string) []struct {
	title string
	line  int
} {
	var out []struct {
		title string
		line  int
	}
	for _, loc := range tsRegexpCtor.FindAllStringIndex(masked, -1) {
		if loc[1] > len(raw) {
			continue
		}
		if title := tsRegexpTitle(raw[loc[1]:]); title != "" {
			out = append(out, struct {
				title string
				line  int
			}{title, 1 + strings.Count(masked[:loc[0]], "\n")})
		}
	}
	return out
}

// tsFirstStringArg reads a quoted literal and optional flags from the start of
// `rest`, the text after `RegExp(`. It accepts ' and " only: rust-anything's
// `string_arg` does not treat a template literal as a static pattern, so
// `new RegExp(`...`)` is a dynamic regex.
func tsFirstStringArg(rest string) (pattern, flags string, ok bool) {
	i := 0
	for i < len(rest) && isTSSpace(rest[i]) {
		i++
	}
	if i >= len(rest) || (rest[i] != '\'' && rest[i] != '"') {
		return "", "", false
	}
	quote := rest[i]
	i++
	var b strings.Builder
	for i < len(rest) {
		c := rest[i]
		if c == '\\' && i+1 < len(rest) {
			b.WriteByte(rest[i+1])
			i += 2
			continue
		}
		if c == quote {
			i++
			break
		}
		b.WriteByte(c)
		i++
	}
	for i < len(rest) && isTSSpace(rest[i]) {
		i++
	}
	if i < len(rest) && rest[i] == ',' {
		i++
		for i < len(rest) && isTSSpace(rest[i]) {
			i++
		}
		if i < len(rest) && (rest[i] == '\'' || rest[i] == '"') {
			q := rest[i]
			i++
			var f strings.Builder
			for i < len(rest) && rest[i] != q {
				f.WriteByte(rest[i])
				i++
			}
			flags = f.String()
		}
	}
	return b.String(), flags, true
}

func tsRisks(lines []string) []model.Risk {
	// 风险按 rust-anything 的 AST 节点计数：注释和字符串字面量里的文字不是
	// 代码，模板字符串的静态文字也不是；正则字面量只在检查 RE2 特性时保留。
	masked, raw := tsLexLines(lines)
	byTitle := map[string]*model.Risk{}
	var order []string
	add := func(title, severity string, line, count int) {
		if count <= 0 {
			return
		}
		if r, ok := byTitle[title]; ok {
			r.Count += count
			for i := 0; i < count; i++ {
				r.Lines = append(r.Lines, line)
			}
			return
		}
		r := &model.Risk{Title: title, Severity: severity, Line: line, Count: count}
		for i := 0; i < count; i++ {
			r.Lines = append(r.Lines, line)
		}
		byTitle[title] = r
		order = append(order, title)
	}
	ctx := tsRiskCtx{}
	typeContinuation := false
	table := make([]string, len(masked))
	for i, line := range masked {
		table[i] = maskTSRegexBody(line)
		startCtx := ctx
		if n := tsCallbackHits(table[i], &ctx); n > 0 {
			add("回调", "medium", i+1, n)
		}
		for _, p := range tsRisksList {
			add(p.title, p.severity, i+1, len(p.re.FindAllStringIndex(table[i], -1)))
		}
		// A `Promise` identifier is an async risk in a value position; in a
		// type annotation it is only a type, which rust-anything does not count.
		if n := tsPromiseRiskCount(table[i], startCtx); n > 0 {
			add("异步与 Promise", "medium", i+1, n)
		}
		// rust-anything counts bitwise `BinaryExpression` operators as number
		// semantics. `|` and `&` in type positions (unions, intersections,
		// constraints) and the logical `||`/`&&` are not binary expressions.
		if n := tsBitwiseRiskCount(table[i], startCtx, typeContinuation); n > 0 {
			add("数字语义", "low", i+1, n)
		}
		trimmed := strings.TrimSpace(table[i])
		inType := startCtx.typeAliasLine || startCtx.typeDepth > 0 || tsTypeAliasBefore(table[i])
		if inType || typeContinuation {
			// `;` ends the type alias; otherwise the next line continues when
			// this one begins or ends with a union/intersection operator.
			typeContinuation = !strings.HasSuffix(trimmed, ";") &&
				(strings.HasPrefix(trimmed, "|") || strings.HasPrefix(trimmed, "&") ||
					strings.HasSuffix(trimmed, "|") || strings.HasSuffix(trimmed, "&"))
		}
		if n := tsRegexRiskCount(line); n > 0 {
			add("Go regexp 缺少的正则特性", "high", i+1, n)
		}
	}
	// Constructor calls can span lines; rust-anything counts their AST nodes.
	// Find them outside strings and regex literals, but read the pattern from
	// the source so a string argument is still a literal.
	maskedCode := strings.Join(table, "\n")
	rawCode := strings.Join(raw, "\n")
	for _, hit := range tsRegexpRisks(maskedCode, rawCode) {
		add(hit.title, "high", hit.line, 1)
	}
	for _, hit := range tsDateRisks(maskedCode, rawCode) {
		severity := "high"
		if hit.title == "时钟与随机数" {
			severity = "low"
		}
		add(hit.title, severity, hit.line, 1)
	}
	out := make([]model.Risk, 0, len(order))
	for _, title := range order {
		out = append(out, *byTitle[title])
	}
	return out
}

// TS lexer frames. A template literal's static text is not code, but a
// `${...}` substitution is: rust-anything's AST still visits calls and
// operators inside it. The stack keeps nested templates and strings apart.
const (
	lexCode = iota
	lexSubExpr
	lexSingle
	lexDouble
	lexTemplate
	lexLineComment
	lexBlockComment
)

type tsLexFrame struct {
	kind  int
	depth int // braces open inside a ${...} substitution
}

// tsLexLines blanks comments, string contents and a template literal's static
// text while keeping the line count and byte offsets; rust-anything's AST
// never treats their text as code. `${...}` substitutions are code and stay
// visible. The raw lines keep all non-comment text, so a RegExp constructor's
// string argument can still be read.
func tsLexLines(lines []string) (masked, raw []string) {
	masked = make([]string, len(lines))
	raw = make([]string, len(lines))
	stack := []tsLexFrame{{kind: lexCode}}
	top := func() *tsLexFrame { return &stack[len(stack)-1] }
	pop := func() {
		if len(stack) > 1 {
			stack = stack[:len(stack)-1]
		}
	}
	for i, line := range lines {
		var m, r strings.Builder
		m.Grow(len(line))
		r.Grow(len(line))
		for j := 0; j < len(line); {
			c := line[j]
			switch f := top(); f.kind {
			case lexLineComment:
				m.WriteByte(' ')
				r.WriteByte(' ')
				j++
			case lexBlockComment:
				m.WriteByte(' ')
				r.WriteByte(' ')
				if c == '*' && j+1 < len(line) && line[j+1] == '/' {
					m.WriteByte(' ')
					r.WriteByte(' ')
					j += 2
					pop()
					continue
				}
				j++
			case lexSingle, lexDouble:
				quote := byte('\'')
				if f.kind == lexDouble {
					quote = '"'
				}
				if c == '\\' && j+1 < len(line) {
					m.WriteString("  ")
					r.WriteString(line[j : j+2])
					j += 2
					continue
				}
				m.WriteByte(' ')
				r.WriteByte(c)
				j++
				if c == quote {
					pop()
				}
			case lexTemplate:
				if c == '\\' && j+1 < len(line) {
					m.WriteString("  ")
					r.WriteString(line[j : j+2])
					j += 2
					continue
				}
				if c == '`' {
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					pop()
					continue
				}
				if c == '$' && j+1 < len(line) && line[j+1] == '{' {
					// The `$` and `{` are template syntax, not code.
					m.WriteString("  ")
					r.WriteString(line[j : j+2])
					j += 2
					stack = append(stack, tsLexFrame{kind: lexSubExpr})
					continue
				}
				m.WriteByte(' ')
				r.WriteByte(c)
				j++
			default: // lexCode or lexSubExpr
				inSub := f.kind == lexSubExpr
				switch {
				case c == '/' && j+1 < len(line) && line[j+1] == '/':
					m.WriteString("  ")
					r.WriteString("  ")
					j += 2
					stack = append(stack, tsLexFrame{kind: lexLineComment})
				case c == '/' && j+1 < len(line) && line[j+1] == '*':
					m.WriteString("  ")
					r.WriteString("  ")
					j += 2
					stack = append(stack, tsLexFrame{kind: lexBlockComment})
				case c == '\'':
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					stack = append(stack, tsLexFrame{kind: lexSingle})
				case c == '"':
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					stack = append(stack, tsLexFrame{kind: lexDouble})
				case c == '`':
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					stack = append(stack, tsLexFrame{kind: lexTemplate})
				case inSub && c == '{':
					m.WriteByte(c)
					r.WriteByte(c)
					j++
					f.depth++
				case inSub && c == '}':
					if f.depth > 0 {
						m.WriteByte(c)
						r.WriteByte(c)
						j++
						f.depth--
						continue
					}
					// Closing `}` of the substitution: syntax, not code.
					m.WriteByte(' ')
					r.WriteByte(c)
					j++
					pop()
				default:
					m.WriteByte(c)
					r.WriteByte(c)
					j++
				}
			}
		}
		masked[i] = m.String()
		raw[i] = r.String()
		// A line comment ends at the newline.
		if top().kind == lexLineComment {
			pop()
		}
	}
	return masked, raw
}

// maskTSRegexBody blanks the pattern and flags of each regex literal in an
// already string-masked line, so keywords inside `/.../` are not risks.
func maskTSRegexBody(line string) string {
	matches := tsRegexLiteral.FindAllStringSubmatchIndex(line, -1)
	if len(matches) == 0 {
		return line
	}
	b := []byte(line)
	for _, m := range matches {
		for _, span := range [][2]int{{m[2], m[3]}, {m[4], m[5]}} {
			for i := span[0]; i >= 0 && i < span[1] && i < len(b); i++ {
				b[i] = ' '
			}
		}
	}
	return string(b)
}

// stripBlockComments 把 /* ... */ 注释清空（可能跨行），避免 JSDoc 里的
// 单词被风险正则命中。字符串里的 /* 不受影响。
func stripBlockComments(lines []string) []string {
	out := make([]string, len(lines))
	inBlock := false
	for i, line := range lines {
		var b strings.Builder
		var quote byte
		esc := false
		for j := 0; j < len(line); {
			if inBlock {
				if k := strings.Index(line[j:], "*/"); k >= 0 {
					j += k + 2
					inBlock = false
					continue
				}
				break
			}
			c := line[j]
			if quote != 0 {
				b.WriteByte(c)
				if esc {
					esc = false
				} else if c == '\\' {
					esc = true
				} else if c == quote {
					quote = 0
				}
				j++
				continue
			}
			if c == '"' || c == '\'' || c == '`' {
				quote = c
				b.WriteByte(c)
				j++
				continue
			}
			if c == '/' && j+1 < len(line) && line[j+1] == '*' {
				inBlock = true
				j += 2
				continue
			}
			b.WriteByte(c)
			j++
		}
		out[i] = b.String()
	}
	return out
}

// tsRegexNeedsRisk 是 rust-anything 对正则字面量的检查：环视、反向引用、
// y 标志，以及不带 u/v 的 i 标志下 s/S/k/K 的折叠差异。
var tsRegexLiteral = regexp.MustCompile(`(?:^\s*|[=(,:!&|?{;~]\s*)/((?:\\.|[^/\n])+)/([a-z]*)`)

func tsRegexNeedsRisk(line string) bool {
	return tsRegexRiskCount(line) > 0
}

// tsRegexRiskCount counts literal regexes on a line that need features Go's
// regexp lacks; each literal is one AST node in rust-anything.
func tsRegexRiskCount(line string) int {
	n := 0
	for _, m := range tsRegexLiteral.FindAllStringSubmatch(line, -1) {
		pattern, flags := m[1], m[2]
		if regexNeedsFancy(pattern, flags) || regexFoldsDifferently(pattern, flags) {
			n++
		}
	}
	return n
}

func regexNeedsFancy(pattern, flags string) bool {
	return risks.NeedsFancy(pattern, flags)
}

func regexFoldsDifferently(pattern, flags string) bool {
	return risks.FoldsDifferently(pattern, flags)
}

func stripTSComment(line string) string {
	var quote byte
	esc := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '/':
			if i+1 < len(line) && line[i+1] == '/' {
				return line[:i]
			}
		}
	}
	return line
}
