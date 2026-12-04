// Package mcp 提供最小 MCP stdio 服务，把分析/回放/门禁/报告暴露为工具。
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang-anything/internal/analyze"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
	"golang-anything/internal/wholeapp"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// protocolVersion 与 rust-anything 的 MCP server 相同；initialize 协商客户端版本。
const protocolVersion = "2025-06-18"

var supportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

func negotiateProtocolVersion(requested string) string {
	for _, v := range supportedProtocolVersions {
		if v == requested {
			return v
		}
	}
	return protocolVersion
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func write(w io.Writer, id any, result any, err *rpcError) {
	msg := map[string]any{"jsonrpc": "2.0", "id": id}
	if err != nil {
		msg["error"] = err
	} else {
		msg["result"] = result
	}
	b, _ := json.Marshal(msg)
	fmt.Fprintln(w, string(b))
}

// Handler 执行一个 tool 调用；CLI 用它把工具映射到同一套命令
// （internal/cli.mcpCall）。没有 handler 时用内置的 call（测试与独立使用）。
type Handler func(name string, args map[string]any) (string, error)

// Serve 在 stdin/stdout 上运行 MCP；只在 stdout 写 JSON-RPC。
func Serve(version string, handlers ...Handler) error {
	return ServeIO(os.Stdin, os.Stdout, version, handlers...)
}

// ServeIO 便于测试；每次读取一行 JSON-RPC。
func ServeIO(in io.Reader, out io.Writer, version string, handlers ...Handler) error {
	handler := call
	if len(handlers) > 0 && handlers[0] != nil {
		handler = handlers[0]
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "Content-Length:") {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			write(out, nil, nil, &rpcError{Code: -32700, Message: "parse error"})
			continue
		}
		if req.ID == nil {
			continue // notification
		}
		switch req.Method {
		case "initialize":
			var params struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(req.Params, &params)
			write(out, req.ID, map[string]any{
				"protocolVersion": negotiateProtocolVersion(params.ProtocolVersion),
				"capabilities": map[string]any{
					"tools":   map[string]any{},
					"prompts": map[string]any{},
				},
				"serverInfo": map[string]any{"name": "golang-anything", "version": version},
			}, nil)
		case "ping":
			write(out, req.ID, map[string]any{}, nil)
		case "prompts/list":
			write(out, req.ID, ListPrompts(), nil)
		case "prompts/get":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &params); err != nil {
				write(out, req.ID, nil, &rpcError{Code: -32602, Message: "invalid params"})
				continue
			}
			result, err := GetPrompt(params.Name, params.Arguments)
			if err != nil {
				write(out, req.ID, nil, &rpcError{Code: -32602, Message: err.Error()})
				continue
			}
			write(out, req.ID, result, nil)
		case "tools/list":
			write(out, req.ID, map[string]any{"tools": tools()}, nil)
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &params); err != nil {
				write(out, req.ID, nil, &rpcError{Code: -32602, Message: "invalid params"})
				continue
			}
			text, err := handler(params.Name, params.Arguments)
			if err != nil {
				write(out, req.ID, map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": err.Error()}}}, nil)
				continue
			}
			write(out, req.ID, map[string]any{"isError": false, "content": []any{map[string]any{"type": "text", "text": text}}}, nil)
		default:
			write(out, req.ID, nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method})
		}
	}
	return sc.Err()
}

// toolMeta 是 tools/list 的 title/annotations，与 rust-anything 的 TOOL_META 一致：
// readOnly、destructive、idempotent、openWorld。doctor 是 Go 扩展。
type toolMeta struct {
	title       string
	readOnly    bool
	destructive bool
	idempotent  bool
	openWorld   bool
}

var toolMetas = map[string]toolMeta{
	"analyze":               {"Analyze repository", true, false, true, false},
	"bridge":                {"Scaffold unit crate", false, false, false, false},
	"refresh":               {"Regenerate bindings", false, false, true, false},
	"record":                {"Record original behavior", false, false, false, true},
	"build":                 {"Build crate", false, false, true, true},
	"diff":                  {"Diff port against recording", false, false, true, true},
	"profile":               {"Profile workload", false, false, true, true},
	"go":                    {"Port the hot path end to end", false, true, false, true},
	"enable":                {"Switch a unit on", false, true, true, false},
	"disable":               {"Switch a unit off", false, true, true, false},
	"report":                {"Write a report card", false, false, true, true},
	"bench":                 {"Benchmark port", false, false, true, true},
	"fuzz":                  {"Fuzz port against original", false, false, false, true},
	"shadow":                {"Generate shadow module", false, false, false, true},
	"gate":                  {"Check definition of done", false, false, true, true},
	"selftest":              {"Check that diff and gate catch planted bugs", false, false, true, true},
	"map":                   {"Map the port", true, false, true, false},
	"rules":                 {"Port rules", false, false, true, false},
	"log":                   {"Read the audit log", true, false, true, false},
	"package":               {"Lay out packages", false, false, true, false},
	"app_record":            {"Record whole app", false, false, false, true},
	"app_replay":            {"Replay app cases", false, false, true, true},
	"app_front_door":        {"Scaffold Go front door", false, false, false, true},
	"app_wire":              {"Wire unit into app", false, false, true, true},
	"obligations":           {"List what the original offers", true, false, true, false},
	"obligations_check":     {"Check what blocks the lift", true, false, true, false},
	"obligations_fallbacks": {"Sort the front door's fallbacks", false, false, false, false},
	"app_lift":              {"Lift to pure Go app", false, true, false, true},
	"app_drift":             {"Check app drift", false, false, true, true},
	"new":                   {"Start a new app", false, false, false, false},
	"spec_check":            {"Check app against spec", false, false, true, true},
	"doctor":                {"Check the toolchain", true, false, true, false},
}

func tools() []any {
	def := func(name, desc string, props map[string]any, required []string) map[string]any {
		tool := map[string]any{
			"name": name, "description": desc,
			"inputSchema": map[string]any{"type": "object", "properties": props, "required": append([]string{}, required...)},
		}
		if m, ok := toolMetas[name]; ok {
			tool["title"] = m.title
			tool["annotations"] = map[string]any{
				"title":           m.title,
				"readOnlyHint":    m.readOnly,
				"destructiveHint": m.destructive,
				"idempotentHint":  m.idempotent,
				"openWorldHint":   m.openWorld,
			}
		}
		return tool
	}
	str := func() map[string]any { return map[string]any{"type": "string"} }
	num := func() map[string]any { return map[string]any{"type": "number"} }
	integer := func() map[string]any { return map[string]any{"type": "integer"} }
	boolean := func() map[string]any { return map[string]any{"type": "boolean"} }
	strings := func() map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	}
	enum := func(values ...string) map[string]any {
		items := make([]any, len(values))
		for i, v := range values {
			items[i] = v
		}
		return map[string]any{"type": "string", "enum": items}
	}
	crate := str()
	props := func(kv ...any) map[string]any {
		out := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			out[kv[i].(string)] = kv[i+1]
		}
		return out
	}

	return []any{
		def("analyze", "分析仓库的单元、风险、顺序与对齐计划", props(
			"root", str(), "lang", str(), "whole_app", boolean()), []string{"root"}),
		def("bridge", "为一个单元生成 Go 包与 port.go 桩", props(
			"root", str(), "unit", str(), "kind", enum("napi", "wasm"),
			"out", str(), "name", str(), "force", boolean(), "keep", strings(),
			"batch", strings(), "as_json", strings(), "allocator", enum("mimalloc", "rusty_alloc"),
			"end_state", enum("replace", "bindings", "scaffold")), []string{"root", "unit"}),
		def("refresh", "重新生成绑定（Go 目标没有绑定层，调用会明确报错）", props(
			"crate", crate, "batch", strings()), []string{"crate"}),
		def("record", "运行原程序并保存 cases.jsonl", props(
			"crate", crate, "count", integer(), "inputs", str(), "module", str(),
			"resolve_from", str(), "float_tolerance", num(), "allow_large_tolerance", boolean(),
			"ignore_key_order", boolean(), "node_args", strings(), "test_command", strings(),
			"profile", enum("host", "android"), "device", str(), "pin_clock", boolean(),
			"sandbox", boolean(), "allow_dropped", integer()), []string{"crate"}),
		def("build", "构建端口（缺省 go build ./...；c-shared/wasm 见 kind）", props(
			"crate", crate, "kind", enum("c-shared", "wasm"), "profile", enum("host", "android"),
			"abi", strings(), "api", integer(), "ndk", str(), "jni_libs", str()), []string{"crate"}),
		def("diff", "回放 cases.jsonl 并列出差异", props(
			"crate", crate, "profile", enum("host", "android"), "device", str(), "jni_libs", str(),
			"ignore_key_order", boolean(), "module", str(), "node_args", strings(),
			"float_tolerance", num(), "allow_large_tolerance", boolean(), "redact", boolean()), []string{"crate"}),
		def("profile", "在真实 workload 下找热点函数", props(
			"root", str(), "command", strings(), "lang", enum("ts", "python", "java", "ruby")), []string{"root", "command"}),
		def("go", "热点函数的引导式闭环：profile→bridge→record→gate", props(
			"root", str(), "command", strings(), "agent", str(), "function", str(),
			"lang", enum("ts", "python", "java", "ruby"), "count", integer(), "rounds", integer(),
			"min_cases", integer()), []string{"root", "command"}),
		def("enable", "把已 gate 的单元原位切换到 Go", props(
			"crate", crate, "only", strings(), "partial", boolean(), "force", boolean()), []string{"crate"}),
		def("disable", "移除 enable 写入的块/守卫，字节级恢复", props("crate", crate), []string{"crate"}),
		def("report", "写 Markdown 报告与 SVG 卡片", props(
			"crate", crate, "out", str(), "min_ms", integer(), "node_args", strings(),
			"resolve_from", str()), []string{"crate"}),
		def("bench", "比较原程序与 Go 端口的计时", props(
			"crate", crate, "resolve_from", str(), "min_ms", integer(), "node_args", strings()), []string{"crate"}),
		def("fuzz", "用新种子做差分测试", props(
			"crate", crate, "cases", integer(), "seed", integer(), "time", num(),
			"keep", enum("mismatches", "all"), "resolve_from", str(), "sandbox", boolean(),
			"node_args", strings(), "generator", str()), []string{"crate"}),
		def("shadow", "生成 drop-in 影子模块（原实现回答，Go 只比较）", props(
			"crate", crate, "out", str()), []string{"crate"}),
		def("map", "列出仓库下的端口与状态", props(
			"repo", str(), "crates", strings()), []string{"repo"}),
		def("log", "读取审计账本 go/audit.jsonl", props("repo", str()), []string{"repo"}),
		def("rules", "列出或追加移植规则", props("root", str(), "add", strings()), []string{"root"}),
		def("package", "把 c-shared/WASM 端口安装进宿主项目并回放", props(
			"crate", crate, "name", str(), "version", str(), "out", str(), "fallback", str(),
			"bin", strings(), "original", str(), "dry_run", boolean()), []string{"crate"}),
		def("gate", "端口的完成定义", props(
			"crate", crate, "node_args", strings(), "accept_known_diffs", integer(),
			"accept_smaller_recording", boolean(), "accept_dropped", integer(),
			"held_out_cases", integer(), "held_out_seed", integer()), []string{"crate"}),
		def("selftest", "检查 diff/gate 会不会拒绝植入的错误端口", props(
			"lang", strings(), "keep", boolean(), "strict", boolean()), nil),
		def("app_record", "录制整个 CLI 或 HTTP 应用", props(
			"repo", str(), "inputs", str(), "normalize", strings(), "name", str(),
			"no_traps", boolean(), "timeout", integer(), "http", boolean(), "no_http", boolean(),
			"port", integer(), "no_args", boolean(), "fresh", strings(), "no_fresh", boolean(),
			"pace", integer(), "ready_timeout", integer(), "ready", str(),
			"float_tolerance", num(), "float_file", strings(), "effects", strings(),
			"effect_env", strings(), "effect_response", strings(), "db_reset", str(),
			"db_dump", str(), "command", strings()), []string{"repo"}),
		def("app_replay", "回放整应用用例", props(
			"repo", str(), "build", strings(), "timeout", integer(), "port", integer(),
			"case", str(), "redact", boolean()), []string{"repo"}),
		def("app_front_door", "生成 go/app 前门（未接线的入口回退原程序）", props(
			"repo", str(), "no_check", boolean(), "library", boolean()), []string{"repo"}),
		def("app_wire", "把一个单元接到前门", props(
			"repo", str(), "unit", str(), "command", strings(), "route", strings(),
			"skip_gate", boolean(), "no_check", boolean()), []string{"repo", "unit"}),
		def("obligations", "列出原程序的义务账本（export/command/flag/route/env/error-path）；evidence 时返回录制证据", props(
			"repo", str(), "lang", enum("ts", "python", "go", "ruby", "java", "kotlin", "php", "csharp", "powershell", "swift"), "evidence", boolean()), []string{"repo"}),
		def("obligations_check", "说明 app lift 之前还缺什么：无证据的义务、未 attest 的家族、未解释的 fallback", props(
			"repo", str()), []string{"repo"}),
		def("obligations_fallbacks", "读取前门 fallback journal 并按 refused/recorded/registry/outside/unreadable 分类；write 存盘，inputs 写 app record 输入文件", props(
			"repo", str(), "journals", strings(), "write", boolean(), "inputs", str()), []string{"repo", "journals"}),
		def("app_lift", "把整应用 lift 成纯 Go", props("repo", str()), []string{"repo"}),
		def("app_drift", "检查原程序/构建/文档示例漂移", props(
			"repo", str(), "build", strings(), "timeout", integer()), []string{"repo"}),
		def("new", "按 spec 先行的方式新建一个 Go CLI 应用", props(
			"dir", str(), "name", str()), []string{"dir"}),
		def("spec_check", "检查 spec 用例是否全部批准并通过", props(
			"dir", str(), "only", str()), []string{"dir"}),
		def("doctor", "检查工具链（Go 扩展）", props(), nil),
	}
}

func call(name string, args map[string]any) (string, error) {
	switch name {
	case "analyze":
		repo := str(args["root"], str(args["repo"], "."))
		lang := langArg(str(args["lang"], ""))
		if boolArg(args["whole_app"]) || boolArg(args["wholeApp"]) {
			plan, err := wholeapp.Analyze(repo, lang)
			return mustJSON(plan, err)
		}
		report, err := analyze.Analyze(repo, lang)
		return mustJSON(report, err)
	case "diff":
		port := str(args["crate"], str(args["port"], "."))
		tol, _ := args["float_tolerance"].(float64)
		if tol == 0 {
			tol, _ = args["floatTolerance"].(float64)
		}
		res, err := gotarget.DiffWith(port, tol, boolArg(args["redact"]), boolArg(args["errorMessages"]))
		if err != nil {
			return "", err
		}
		return mustJSON(res.JSON(), nil)
	case "gate":
		port := str(args["crate"], str(args["port"], "."))
		checks, err := gotarget.Gate(port)
		return mustJSON(gotarget.Outcome(checks), err)
	case "report":
		port := str(args["crate"], str(args["port"], "."))
		res, err := gotarget.BuildReport(port, !boolArg(args["noDiff"]), str(args["out"], ""))
		return mustJSON(res, err)
	case "map":
		ports, err := analyze.Ports(str(args["repo"], "."))
		return mustJSON(ports, err)
	case "doctor":
		out := map[string]any{}
		for _, tool := range []string{"go", "python3", "node", "java", "javac", "ruby"} {
			// Windows 的官方 Python 安装通常只有 python.exe；doctor 与
			// record/package 用同一套发现逻辑，避免报告“缺失”却能用。
			if tool == "python3" {
				path, ok := proc.FindPython()
				out[tool] = map[string]any{"found": ok, "path": path}
				continue
			}
			path, err := exec.LookPath(tool)
			out[tool] = map[string]any{"found": err == nil, "path": path}
		}
		out["root"] = filepath.Dir(os.Args[0])
		return mustJSON(out, nil)
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func mustJSON(v any, err error) (string, error) {
	if err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	return string(b), err
}

func str(v any, fallback string) string {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return fallback
}

func boolArg(v any) bool { b, _ := v.(bool); return b }

func langArg(s string) model.Lang {
	switch strings.ToLower(s) {
	case "python", "py":
		return model.Python
	case "java":
		return model.Java
	case "typescript", "ts", "javascript", "js":
		return model.Ts
	case "ruby", "rb":
		return model.Ruby
	case "csharp", "cs", "c#":
		return model.Csharp
	case "swift", "sw":
		return model.Swift
	}
	return ""
}
