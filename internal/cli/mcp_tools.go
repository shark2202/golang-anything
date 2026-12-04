package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// mcpCall 把 MCP 工具映射到同一条 CLI 命令：工具名与参数和 rust-anything 的
// MCP schema 对齐，执行仍走 Run，所以 CLI 与 MCP 不会各有一套语义。
func mcpCall(name string, a map[string]any) (string, error) {
	argv, err := mcpArgv(name, a)
	if err != nil {
		return "", err
	}
	// obligations_check 的结论是 standing，不是错误：open registry 是正常答案
	// （rust-anything 的同名工具也把 standing 作为结果返回）。
	if name == "obligations_check" {
		return mcpCaptureRunAllowed(argv, 1)
	}
	return mcpCaptureRun(argv)
}

func mcpArgv(name string, a map[string]any) ([]string, error) {
	argv := []string{}
	required := func(key string) (string, error) {
		value := mstr(a, key)
		if value == "" {
			return "", fmt.Errorf("%s：缺少 %s", name, key)
		}
		return value, nil
	}
	switch name {
	case "analyze":
		root, err := required("root")
		if err != nil {
			return nil, err
		}
		argv = []string{"analyze", root, "--json"}
		argv = addStr(argv, a, "lang", "--lang")
		if mbool(a, "whole_app") {
			argv = append(argv, "--whole-app")
		}
	case "bridge":
		root, err := required("root")
		if err != nil {
			return nil, err
		}
		unit, err := required("unit")
		if err != nil {
			return nil, err
		}
		argv = []string{"bridge", root, unit}
		if mstr(a, "kind") == "wasm" {
			argv = append(argv, "--kind", "wasm")
		}
		argv = addStr(argv, a, "out", "--out")
		argv = addStr(argv, a, "name", "--name")
		if mbool(a, "force") {
			argv = append(argv, "--force")
		}
		argv = addList(argv, a, "keep", "--keep")
		argv = addList(argv, a, "batch", "--batch")
		argv = addStr(argv, a, "end_state", "--end-state")
	case "refresh":
		return nil, errors.New("refresh 不适用于 Go 目标：Go 端口没有生成的绑定层，改签名后直接编辑 port.go")
	case "record":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"record", crate}
		argv = addInt(argv, a, "count", "--count")
		argv = addStr(argv, a, "inputs", "--inputs")
		argv = addStr(argv, a, "module", "--module")
		argv = addStr(argv, a, "resolve_from", "--resolve-from")
		argv = addNum(argv, a, "float_tolerance", "--float-tolerance")
		if mbool(a, "allow_large_tolerance") {
			argv = append(argv, "--allow-large-tolerance")
		}
		if mbool(a, "ignore_key_order") {
			argv = append(argv, "--ignore-key-order")
		}
		argv = addList(argv, a, "node_args", "--node-arg")
		argv = addStr(argv, a, "profile", "--profile")
		argv = addStr(argv, a, "device", "--device")
		if mbool(a, "pin_clock") {
			argv = append(argv, "--pin-clock")
		}
		if mbool(a, "sandbox") {
			argv = append(argv, "--sandbox")
		}
		argv = addInt(argv, a, "allow_dropped", "--allow-dropped")
		if test := mlist(a, "test_command"); len(test) > 0 {
			argv = append(argv, "--from-tests", "--")
			argv = append(argv, test...)
		}
	case "build":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"build", crate, "--json"}
		argv = addStr(argv, a, "kind", "--kind")
		argv = addStr(argv, a, "profile", "--profile")
		argv = addList(argv, a, "abi", "--abi")
		argv = addInt(argv, a, "api", "--api")
		argv = addStr(argv, a, "ndk", "--ndk")
		argv = addStr(argv, a, "jni_libs", "--jni-libs")
	case "diff":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"diff", crate, "--json"}
		argv = addStr(argv, a, "profile", "--profile")
		argv = addStr(argv, a, "device", "--device")
		argv = addStr(argv, a, "jni_libs", "--jni-libs")
		if mbool(a, "ignore_key_order") {
			argv = append(argv, "--ignore-key-order")
		}
		argv = addStr(argv, a, "module", "--module")
		argv = addList(argv, a, "node_args", "--node-arg")
		argv = addNum(argv, a, "float_tolerance", "--float-tolerance")
		if mbool(a, "allow_large_tolerance") {
			argv = append(argv, "--allow-large-tolerance")
		}
		if mbool(a, "redact") {
			argv = append(argv, "--redact")
		}
	case "profile":
		root, err := required("root")
		if err != nil {
			return nil, err
		}
		command := mlist(a, "command")
		if len(command) == 0 {
			return nil, errors.New("profile：缺少 command")
		}
		argv = []string{"profile", root, "--json"}
		argv = addStr(argv, a, "lang", "--lang")
		argv = append(argv, "--")
		argv = append(argv, command...)
	case "go":
		root, err := required("root")
		if err != nil {
			return nil, err
		}
		command := mlist(a, "command")
		if len(command) == 0 {
			return nil, errors.New("go：缺少 command")
		}
		argv = []string{"go", "--root", root, "--json"}
		argv = addStr(argv, a, "function", "--function")
		argv = addStr(argv, a, "lang", "--lang")
		argv = addStr(argv, a, "agent", "--agent")
		argv = addInt(argv, a, "count", "--count")
		argv = addInt(argv, a, "rounds", "--rounds")
		argv = addInt(argv, a, "min_cases", "--min-cases")
		argv = append(argv, "--")
		argv = append(argv, command...)
	case "enable":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"enable", crate, "--json"}
		argv = addList(argv, a, "only", "--only")
		if mbool(a, "partial") {
			argv = append(argv, "--partial")
		}
		if mbool(a, "force") {
			argv = append(argv, "--force")
		}
	case "disable":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"disable", crate, "--json"}
	case "report":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"report", crate, "--json"}
		argv = addStr(argv, a, "out", "--out")
		argv = addInt(argv, a, "min_ms", "--min-ms")
		argv = addList(argv, a, "node_args", "--node-arg")
		argv = addStr(argv, a, "resolve_from", "--resolve-from")
	case "bench":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"bench", crate, "--json"}
		argv = addStr(argv, a, "resolve_from", "--resolve-from")
		argv = addInt(argv, a, "min_ms", "--min-ms")
		argv = addList(argv, a, "node_args", "--node-arg")
	case "fuzz":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"fuzz", crate, "--json"}
		argv = addInt(argv, a, "cases", "--cases")
		argv = addInt(argv, a, "seed", "--seed")
		argv = addNum(argv, a, "time", "--time")
		argv = addStr(argv, a, "keep", "--keep")
		argv = addStr(argv, a, "resolve_from", "--resolve-from")
		argv = addStr(argv, a, "generator", "--generator")
		if mbool(a, "sandbox") {
			argv = append(argv, "--sandbox")
		}
		argv = addList(argv, a, "node_args", "--node-arg")
	case "shadow":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"shadow", crate, "--json"}
		argv = addStr(argv, a, "out", "--out")
	case "map":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		argv = []string{"map", repo, "--json"}
		argv = addList(argv, a, "crates", "--crates")
	case "log":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		argv = []string{"log", repo, "--json"}
	case "rules":
		root, err := required("root")
		if err != nil {
			return nil, err
		}
		argv = []string{"rules", root, "--json"}
		argv = addList(argv, a, "add", "--add")
	case "package":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"package", crate, "--json"}
		argv = addStr(argv, a, "out", "--target")
		if mbool(a, "dry_run") {
			argv = append(argv, "--dry-run")
		}
	case "gate":
		crate, err := required("crate")
		if err != nil {
			return nil, err
		}
		argv = []string{"gate", crate, "--json"}
		argv = addList(argv, a, "node_args", "--node-arg")
		argv = addInt(argv, a, "accept_known_diffs", "--accept-known-diffs")
		if mbool(a, "accept_smaller_recording") {
			argv = append(argv, "--accept-smaller-recording")
		}
		argv = addInt(argv, a, "accept_dropped", "--accept-dropped")
		argv = addInt(argv, a, "held_out_cases", "--held-out-cases")
		argv = addInt(argv, a, "held_out_seed", "--held-out-seed")
	case "selftest":
		argv = []string{"selftest", "--json"}
		argv = addList(argv, a, "lang", "--lang")
		if mbool(a, "keep") {
			argv = append(argv, "--keep")
		}
		if mbool(a, "strict") {
			argv = append(argv, "--strict")
		}
	case "app_record":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		argv = []string{"app", "record", repo, "--json"}
		argv = addStr(argv, a, "inputs", "--inputs")
		argv = addList(argv, a, "normalize", "--normalize")
		argv = addStr(argv, a, "name", "--name")
		if mbool(a, "no_traps") {
			argv = append(argv, "--no-traps")
		}
		argv = addInt(argv, a, "timeout", "--timeout")
		if mbool(a, "http") {
			argv = append(argv, "--http")
		}
		if mbool(a, "no_http") {
			argv = append(argv, "--no-http")
		}
		argv = addInt(argv, a, "port", "--port")
		if mbool(a, "no_args") {
			argv = append(argv, "--no-args")
		}
		argv = addList(argv, a, "fresh", "--fresh")
		if mbool(a, "no_fresh") {
			argv = append(argv, "--no-fresh")
		}
		argv = addInt(argv, a, "pace", "--pace")
		argv = addInt(argv, a, "ready_timeout", "--ready-timeout")
		argv = addStr(argv, a, "ready", "--ready")
		argv = addNum(argv, a, "float_tolerance", "--float-tolerance")
		argv = addList(argv, a, "float_file", "--float-file")
		argv = addList(argv, a, "effects", "--effects")
		argv = addList(argv, a, "effect_env", "--effect-env")
		argv = addList(argv, a, "effect_response", "--effect-response")
		argv = addStr(argv, a, "db_reset", "--db-reset")
		argv = addStr(argv, a, "db_dump", "--db-dump")
		if command := mlist(a, "command"); len(command) > 0 {
			argv = append(argv, "--")
			argv = append(argv, command...)
		}
	case "app_replay":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		argv = []string{"app", "replay", repo, "--json"}
		argv = addJoined(argv, a, "build", "--build")
		argv = addInt(argv, a, "timeout", "--timeout")
		argv = addInt(argv, a, "port", "--port")
		argv = addStr(argv, a, "case", "--case")
		if mbool(a, "redact") {
			argv = append(argv, "--redact")
		}
	case "app_front_door":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		argv = []string{"app", "front-door", repo, "--json"}
		if mbool(a, "no_check") {
			argv = append(argv, "--no-check")
		}
		if mbool(a, "library") {
			argv = append(argv, "--library")
		}
	case "app_wire":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		unit, err := required("unit")
		if err != nil {
			return nil, err
		}
		argv = []string{"app", "wire", repo, unit, "--json"}
		argv = addList(argv, a, "command", "--command")
		argv = addList(argv, a, "route", "--route")
		if mbool(a, "skip_gate") {
			argv = append(argv, "--skip-gate")
		}
		if mbool(a, "no_check") {
			argv = append(argv, "--no-check")
		}
	case "obligations":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		argv = []string{"obligations", repo, "--json"}
		argv = addStr(argv, a, "lang", "--lang")
		if mbool(a, "evidence") {
			argv = append(argv, "--evidence")
		}
	case "obligations_check":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		argv = []string{"obligations", repo, "--check", "--json"}
	case "obligations_fallbacks":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		journals := mlist(a, "journals")
		if len(journals) == 0 {
			return nil, errors.New("obligations_fallbacks：缺少 journals")
		}
		argv = []string{"obligations", "fallbacks"}
		argv = append(argv, journals...)
		argv = append(argv, "--repo", repo, "--json")
		if mbool(a, "write") {
			argv = append(argv, "--write")
		}
		argv = addStr(argv, a, "inputs", "--inputs")
	case "app_lift":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		argv = []string{"app", "lift", repo, "--json"}
	case "app_drift":
		repo, err := required("repo")
		if err != nil {
			return nil, err
		}
		argv = []string{"app", "drift", repo, "--json"}
		argv = addJoined(argv, a, "build", "--build")
		argv = addInt(argv, a, "timeout", "--timeout")
	case "new":
		dir, err := required("dir")
		if err != nil {
			return nil, err
		}
		argv = []string{"new", dir, "--json"}
		argv = addStr(argv, a, "name", "--name")
	case "spec_check":
		dir, err := required("dir")
		if err != nil {
			return nil, err
		}
		argv = []string{"spec", "check", dir, "--json"}
		argv = addStr(argv, a, "only", "--case")
	case "doctor":
		argv = []string{"doctor", "--json"}
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
	return argv, nil
}

// mcpCaptureRun 执行 Run 并捕获 stdout/stderr；MCP 的 JSON-RPC 只在返回后写。
func mcpCaptureRun(argv []string) (string, error) {
	return mcpCaptureRunAllowed(argv)
}

// mcpCaptureRunAllowed 把列出的退出码也当作正常结果（obligations 的 standing）。
func mcpCaptureRunAllowed(argv []string, allowed ...int) (string, error) {
	oldOut, oldErr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	os.Stdout, os.Stderr = w, w
	defer func() {
		os.Stdout, os.Stderr = oldOut, oldErr
	}()
	outCh := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		outCh <- string(b)
	}()
	code := Run(argv)
	_ = w.Close()
	out := strings.TrimSpace(<-outCh)
	if code != 0 {
		ok := false
		for _, a := range allowed {
			if code == a {
				ok = true
			}
		}
		if !ok {
			if out == "" {
				out = fmt.Sprintf("%s exited %d", strings.Join(argv, " "), code)
			}
			return "", errors.New(out)
		}
	}
	return out, nil
}

func mstr(a map[string]any, key string) string {
	s, _ := a[key].(string)
	return s
}

func mbool(a map[string]any, key string) bool {
	b, _ := a[key].(bool)
	return b
}

func mnum(a map[string]any, key string) (float64, bool) {
	switch v := a[key].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	}
	return 0, false
}

func mint(a map[string]any, key string) (int, bool) {
	v, ok := mnum(a, key)
	return int(v), ok
}

func mlist(a map[string]any, key string) []string {
	switch v := a[key].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func addStr(argv []string, a map[string]any, key, flag string) []string {
	if value := mstr(a, key); value != "" {
		return append(argv, flag, value)
	}
	return argv
}

func addInt(argv []string, a map[string]any, key, flag string) []string {
	if value, ok := mint(a, key); ok {
		return append(argv, flag, strconv.Itoa(value))
	}
	return argv
}

func addNum(argv []string, a map[string]any, key, flag string) []string {
	if value, ok := mnum(a, key); ok {
		return append(argv, flag, strconv.FormatFloat(value, 'g', -1, 64))
	}
	return argv
}

func addList(argv []string, a map[string]any, key, flag string) []string {
	for _, value := range mlist(a, key) {
		argv = append(argv, flag, value)
	}
	return argv
}

// addJoined 把数组拼成一个 shell 可解析的命令字符串（CLI 的 --build 是字符串）。
func addJoined(argv []string, a map[string]any, key, flag string) []string {
	values := mlist(a, key)
	if len(values) == 0 {
		return argv
	}
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = mcpShellQuote(value)
	}
	return append(argv, flag, strings.Join(quoted, " "))
}

func mcpShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			strings.ContainsRune("-._/:=@%+,", r) {
			continue
		}
		safe = false
		break
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
