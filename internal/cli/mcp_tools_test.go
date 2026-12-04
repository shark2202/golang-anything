package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/mcp"
)

// MCP 的工具面与 rust-anything 对齐：31 个同名工具（外加 Go 的 doctor）。
func TestMCPToolNamesMatchRustSurface(t *testing.T) {
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var out bytes.Buffer
	if err := mcp.ServeIO(in, &out, "test", mcpCall); err != nil {
		t.Fatal(err)
	}
	var reply map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &reply); err != nil {
		t.Fatal(err)
	}
	result, _ := reply["result"].(map[string]any)
	list, _ := result["tools"].([]any)
	have := map[string]bool{}
	for _, item := range list {
		tool, _ := item.(map[string]any)
		name, _ := tool["name"].(string)
		have[name] = true
		if _, ok := tool["inputSchema"].(map[string]any); !ok {
			t.Fatalf("%s 没有 inputSchema", name)
		}
	}
	for _, name := range []string{
		"analyze", "bridge", "refresh", "record", "build", "diff", "profile", "go",
		"enable", "disable", "report", "bench", "fuzz", "shadow", "map", "log",
		"rules", "package", "gate", "selftest", "app_record", "app_replay",
		"app_front_door", "app_wire", "obligations", "obligations_check",
		"obligations_fallbacks", "app_lift", "app_drift", "new", "spec_check",
	} {
		if !have[name] {
			t.Fatalf("tools/list 缺少 %s：%v", name, have)
		}
	}
}

// 工具调用走同一条 CLI：log/rules/build/analyze 的输出与 CLI 的 --json 一致。
func TestMCPCallRunsTheCLI(t *testing.T) {
	dir := t.TempDir()
	if text, err := mcpCall("log", map[string]any{"repo": dir}); err != nil {
		t.Fatalf("log: %v", err)
	} else if !strings.Contains(text, `"entries"`) {
		t.Fatalf("log = %s", text)
	}
	if text, err := mcpCall("rules", map[string]any{
		"root": dir, "add": []any{"keep the line endings exactly"},
	}); err != nil {
		t.Fatalf("rules: %v", err)
	} else if !strings.Contains(text, "keep the line endings exactly") {
		t.Fatalf("rules = %s", text)
	}

	goDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module example.test/x\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "x.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text, err := mcpCall("build", map[string]any{"crate": goDir}); err != nil {
		t.Fatalf("build: %v", err)
	} else if !strings.Contains(text, `"ok": true`) {
		t.Fatalf("build = %s", text)
	}

	pyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pyDir, "x.py"), []byte("def f(a: int) -> int:\n    return a + 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text, err := mcpCall("analyze", map[string]any{"root": pyDir}); err != nil {
		t.Fatalf("analyze: %v", err)
	} else if !strings.Contains(text, `"units"`) {
		t.Fatalf("analyze = %s", text)
	}
	if text, err := mcpCall("obligations", map[string]any{"repo": pyDir}); err != nil {
		t.Fatalf("obligations: %v", err)
	} else if !strings.Contains(text, `"families"`) {
		t.Fatalf("obligations = %s", text)
	}
	// An open registry is the normal answer: the standing is the result, not
	// an error (rust-anything's obligations_check behaves the same way).
	if text, err := mcpCall("obligations_check", map[string]any{"repo": pyDir}); err != nil {
		t.Fatalf("obligations_check: %v", err)
	} else if !strings.Contains(text, `"passed"`) {
		t.Fatalf("obligations_check = %s", text)
	}
}

// 三个 obligations 工具名与 rust-anything 相同，参数映射到同一条 CLI。
func TestMCPObligationsToolsMapToCLI(t *testing.T) {
	argv, err := mcpArgv("obligations", map[string]any{"repo": "/r", "lang": "ts", "evidence": true})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(argv, " "); got != "obligations /r --json --lang ts --evidence" {
		t.Fatalf("obligations argv = %q", got)
	}
	argv, err = mcpArgv("obligations_check", map[string]any{"repo": "/r"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(argv, " "); got != "obligations /r --check --json" {
		t.Fatalf("obligations_check argv = %q", got)
	}
	argv, err = mcpArgv("obligations_fallbacks", map[string]any{
		"repo": "/r", "journals": []any{"/j1", "/j2"}, "write": true, "inputs": "/in",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(argv, " "); got != "obligations fallbacks /j1 /j2 --repo /r --json --write --inputs /in" {
		t.Fatalf("obligations_fallbacks argv = %q", got)
	}
	if _, err := mcpArgv("obligations_fallbacks", map[string]any{"repo": "/r"}); err == nil || !strings.Contains(err.Error(), "缺少 journals") {
		t.Fatalf("missing journals = %v", err)
	}
}

// 必填参数与未知工具要明确报错；refresh 在 Go 目标上明确不适用。
func TestMCPCallErrors(t *testing.T) {
	if _, err := mcpCall("analyze", map[string]any{}); err == nil || !strings.Contains(err.Error(), "缺少 root") {
		t.Fatalf("analyze 缺少 root = %v", err)
	}
	if _, err := mcpCall("nope", nil); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("unknown = %v", err)
	}
	if _, err := mcpCall("refresh", map[string]any{"crate": "."}); err == nil || !strings.Contains(err.Error(), "不适用") {
		t.Fatalf("refresh = %v", err)
	}
}

// spec check 失败时仍要把 JSON 作为错误文本交给调用方（isError + 结构）。
func TestMCPCallSpecCheckReportsFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "app")
	created, err := mcpCall("new", map[string]any{"dir": dir, "name": "demo"})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if !strings.Contains(created, `"files"`) {
		t.Fatalf("new = %s", created)
	}
	if _, err := mcpCall("spec_check", map[string]any{"dir": dir}); err == nil {
		t.Fatal("未批准的 spec check 应失败")
	} else if !strings.Contains(err.Error(), "done") {
		t.Fatalf("spec check 错误 = %v", err)
	}
}
