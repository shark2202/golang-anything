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

// Serve 在 stdin/stdout 上运行 MCP；只在 stdout 写 JSON-RPC。
func Serve(version string) error {
	return ServeIO(os.Stdin, os.Stdout, version)
}

// ServeIO 便于测试；每次读取一行 JSON-RPC。
func ServeIO(in io.Reader, out io.Writer, version string) error {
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
			write(out, req.ID, map[string]any{
				"protocolVersion": "2024-11-05",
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
			text, err := call(params.Name, params.Arguments)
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

func tools() []any {
	def := func(name, desc string, props map[string]any, required []string) map[string]any {
		return map[string]any{
			"name": name, "description": desc,
			"inputSchema": map[string]any{"type": "object", "properties": props, "required": append([]string{}, required...)},
		}
	}
	return []any{
		def("analyze", "分析仓库的单元、风险和对齐计划", map[string]any{
			"repo": map[string]any{"type": "string"}, "lang": map[string]any{"type": "string"},
			"wholeApp": map[string]any{"type": "boolean"},
		}, []string{"repo"}),
		def("diff", "回放端口 cases.jsonl", map[string]any{
			"port": map[string]any{"type": "string"}, "floatTolerance": map[string]any{"type": "number"},
			"errorMessages": map[string]any{"type": "boolean"},
		}, []string{"port"}),
		def("gate", "运行端口的 12 项门禁", map[string]any{"port": map[string]any{"type": "string"}}, []string{"port"}),
		def("report", "生成端口报告", map[string]any{"port": map[string]any{"type": "string"}, "noDiff": map[string]any{"type": "boolean"}}, []string{"port"}),
		def("map", "列出仓库下的端口", map[string]any{"repo": map[string]any{"type": "string"}}, []string{"repo"}),
		def("doctor", "检查工具链", map[string]any{}, nil),
	}
}

func call(name string, args map[string]any) (string, error) {
	switch name {
	case "analyze":
		repo := str(args["repo"], ".")
		lang := langArg(str(args["lang"], ""))
		if boolArg(args["wholeApp"]) {
			plan, err := wholeapp.Analyze(repo, lang)
			return mustJSON(plan, err)
		}
		report, err := analyze.Analyze(repo, lang)
		return mustJSON(report, err)
	case "diff":
		port := str(args["port"], ".")
		tol, _ := args["floatTolerance"].(float64)
		res, err := gotarget.DiffWith(port, tol, false, boolArg(args["errorMessages"]))
		if err != nil {
			return "", err
		}
		return mustJSON(res.JSON(), nil)
	case "gate":
		checks, err := gotarget.Gate(str(args["port"], "."))
		return mustJSON(gotarget.Outcome(checks), err)
	case "report":
		res, err := gotarget.BuildReport(str(args["port"], "."), !boolArg(args["noDiff"]), "")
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
	}
	return ""
}
