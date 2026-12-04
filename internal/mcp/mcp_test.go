package mcp

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestInitializeNegotiatesProtocolVersion(t *testing.T) {
	init := func(params string) string {
		in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"` + params + `}` + "\n")
		var out bytes.Buffer
		if err := ServeIO(in, &out, "test"); err != nil {
			t.Fatal(err)
		}
		var reply map[string]any
		if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &reply); err != nil {
			t.Fatal(err)
		}
		return reply["result"].(map[string]any)["protocolVersion"].(string)
	}
	for _, v := range []string{"2025-06-18", "2025-03-26", "2024-11-05"} {
		if got := init(`, "params":{"protocolVersion":"` + v + `"}`); got != v {
			t.Errorf("requested %s, got %s", v, got)
		}
	}
	if got := init(`, "params":{"protocolVersion":"1999-01-01"}`); got != "2025-06-18" {
		t.Errorf("unsupported version -> %s", got)
	}
	if got := init(""); got != "2025-06-18" {
		t.Errorf("omitted version -> %s", got)
	}
}

func TestToolsCarryAnnotations(t *testing.T) {
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	var out bytes.Buffer
	if err := ServeIO(in, &out, "test"); err != nil {
		t.Fatal(err)
	}
	var reply map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &reply); err != nil {
		t.Fatal(err)
	}
	list := reply["result"].(map[string]any)["tools"].([]any)
	want := map[string]bool{"obligations": true, "obligations_check": true, "obligations_fallbacks": false}
	for _, item := range list {
		tool := item.(map[string]any)
		name, _ := tool["name"].(string)
		if _, ok := tool["title"].(string); !ok {
			t.Errorf("%s 没有 title", name)
		}
		ann, ok := tool["annotations"].(map[string]any)
		if !ok {
			t.Errorf("%s 没有 annotations", name)
			continue
		}
		for _, key := range []string{"title", "readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"} {
			if _, ok := ann[key]; !ok {
				t.Errorf("%s 的 annotations 缺 %s", name, key)
			}
		}
		if readOnly, ok := want[name]; ok && ann["readOnlyHint"] != readOnly {
			t.Errorf("%s readOnlyHint = %v, want %v", name, ann["readOnlyHint"], readOnly)
		}
	}
}

func TestInitializeAndToolsList(t *testing.T) {
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
`)
	var out bytes.Buffer
	if err := ServeIO(in, &out, "test"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("responses = %d: %s", len(lines), out.String())
	}
	var init map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &init); err != nil {
		t.Fatal(err)
	}
	result := init["result"].(map[string]any)
	if result["protocolVersion"] != "2025-06-18" {
		t.Fatalf("init = %#v", result)
	}
	var list map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &list); err != nil {
		t.Fatal(err)
	}
	tools := list["result"].(map[string]any)["tools"].([]any)
	if len(tools) < 6 {
		t.Fatalf("tools = %#v", tools)
	}
}
