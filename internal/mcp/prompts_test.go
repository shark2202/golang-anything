package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromptsListAndGet(t *testing.T) {
	list := ListPrompts()
	prompts, ok := list["prompts"].([]any)
	if !ok || len(prompts) != 2 {
		t.Fatalf("prompts = %#v", list)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "RULES.md"), []byte("# Rules\n\n- Keep line endings.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := GetPrompt("port_unit", map[string]any{"path": root, "unit": "slug.ts"})
	if err != nil {
		t.Fatal(err)
	}
	text := result["messages"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	if !strings.Contains(text, "slug.ts") || !strings.Contains(text, "Keep line endings") {
		t.Fatalf("prompt text = %q", text)
	}
	if _, err := GetPrompt("nope", map[string]any{"path": root}); err == nil {
		t.Fatal("unknown prompt should fail")
	}
	if _, err := GetPrompt("port_unit", map[string]any{}); err == nil {
		t.Fatal("missing path should fail")
	}
}

func TestPromptsOverRPC(t *testing.T) {
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"prompts/list"}
{"jsonrpc":"2.0","id":2,"method":"prompts/get","params":{"name":"port_unit","arguments":{"path":"."}}}
`)
	var out bytes.Buffer
	if err := ServeIO(in, &out, "test"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("responses = %d: %s", len(lines), out.String())
	}
	var list map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &list); err != nil {
		t.Fatal(err)
	}
	if len(list["result"].(map[string]any)["prompts"].([]any)) != 2 {
		t.Fatalf("list = %#v", list)
	}
	var get map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &get); err != nil {
		t.Fatal(err)
	}
	if _, ok := get["result"].(map[string]any)["messages"]; !ok {
		t.Fatalf("get = %#v", get)
	}
}
