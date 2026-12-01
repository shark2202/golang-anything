package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ListPrompts 是 MCP `prompts/list` 的结果：把移植手册做成可直接发送的
// 消息，供只加载 prompts 的 agent 使用。
func ListPrompts() map[string]any {
	return map[string]any{"prompts": []any{
		map[string]any{
			"name":        "port_unit",
			"title":       "Port one unit to Go",
			"description": "Port one unit of a repository to Go: analyze, bridge, record, port, diff, gate.",
			"arguments": []any{
				map[string]any{"name": "path", "description": "Repository root.", "required": true},
				map[string]any{"name": "unit", "description": "Unit id from analyze; the best first port from `start_here` when omitted.", "required": false},
			},
		},
		map[string]any{
			"name":        "port_whole_app",
			"title":       "Port a whole app to Go",
			"description": "Rewrite a whole app (CLI, server or library) as a pure Go app: record the app, write the front door, port every unit, lift.",
			"arguments": []any{
				map[string]any{"name": "path", "description": "Repository root.", "required": true},
			},
		},
	}}
}

// GetPrompt 是 MCP `prompts/get` 的结果。
func GetPrompt(name string, arguments map[string]any) (map[string]any, error) {
	path := str(arguments["path"], "")
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("prompt `%s` needs the `path` argument", name)
	}
	var description, text string
	switch name {
	case "port_unit":
		unit := str(arguments["unit"], "")
		target := "Port one unit of the repository at " + path +
			" to Go with golang-anything: run analyze on it first and take the best first port from `start_here`."
		if unit != "" {
			target = fmt.Sprintf("Port the unit `%s` of the repository at %s to Go with golang-anything.", unit, path)
		}
		description = "Port one unit to Go"
		text = target + " Call the port done only when gate passes.\n\n" + unitPlaybook()
	case "port_whole_app":
		description = "Port a whole app to Go"
		text = "Rewrite the app at " + path + " as a pure Go app with golang-anything, keeping the original only as reference.\n\n" +
			wholeAppPlaybook() + "\n\nEach unit goes through the per-unit loop:\n\n" + unitPlaybook()
	default:
		return nil, fmt.Errorf("unknown prompt `%s`", name)
	}
	if rules := readRules(path); rules != "" {
		text += "\n\n## Project rules\n\n" + rules
	}
	return map[string]any{
		"description": description,
		"messages": []any{
			map[string]any{"role": "user", "content": map[string]any{"type": "text", "text": text}},
		},
	}, nil
}

func unitPlaybook() string {
	return strings.TrimSpace(`1. ` + "`golang-anything analyze <repo>`" + ` lists units, risks and ` + "`start_here`" + `.
2. ` + "`golang-anything bridge <unit>`" + ` reads the exports and writes the port manifest.
3. ` + "`golang-anything record <port>`" + ` records the original's behavior into ` + "`cases.jsonl`" + `.
4. Implement ` + "`port.go`" + `: keep the same observable behavior, including error text and number formatting.
5. ` + "`golang-anything diff <port>`" + ` compares the port with the recording; fix every mismatch.
6. ` + "`golang-anything gate <port>`" + ` runs gofmt, vet, build, tests and the behavior checks.`)
}

func wholeAppPlaybook() string {
	return strings.TrimSpace(`1. ` + "`golang-anything analyze <repo> --whole-app`" + ` finds entry points, dependencies and decisions.
2. ` + "`golang-anything app record <repo> -- <command>`" + ` records the whole app's behavior.
3. ` + "`golang-anything app front-door <repo>`" + ` writes the Go entry point that dispatches to ported units and falls back to the original.
4. Port each unit through the per-unit loop and wire it into the front door.
5. ` + "`golang-anything app lift <repo>`" + ` replays the app and reports the fallback rate; a pure Go app has none.`)
}

func readRules(root string) string {
	text, err := os.ReadFile(filepath.Join(root, "RULES.md"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(text))
}
