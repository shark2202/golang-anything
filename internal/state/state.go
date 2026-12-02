// Package state 保存每次运行留下的结果与其戳记，对应 rust-anything 的 state.rs：
// 每个结果是"什么时候、在哪个端口版本上"跑出来的，端口一改，旧结果就不算数。
package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// WorkDir 是端口里放运行时文件的目录（与 gotarget.WorkDir 同一个名字，
// 这里不 import 它是为了不被 gotarget 反过来 import 时成环）。
const WorkDir = ".golang-anything"

const (
	LastGate = WorkDir + "/last-gate.json"
	LastDiff = WorkDir + "/last-diff.json"
)

// Schema 是各命令 JSON 的版本标识，形如 rust-anything/<command>@1。
// 只有删除字段或改变字段含义时才升版本；新增字段不变。
func Schema(command string) string {
	return "rust-anything/" + command + "@1"
}

// Schemas 是 JSON 带 schema 字段的命令（rust-anything 的 state::SCHEMAS 同名同序）。
var Schemas = []string{
	"map", "gate", "diff", "report", "enable", "disable", "selftest", "error",
	"spec-check", "spec-approved",
}

// inputs 是决定端口行为的文件：其中任何一个变了，端口就是另一个版本。
var inputs = map[string]bool{
	"port.go":              true,
	"go.mod":               true,
	"cases.jsonl":          true,
	"known-diffs.jsonl":    true,
	"golang-anything.json": true,
}

// PortVersion 是端口输入（含相对路径）的 SHA-256 前 16 位十六进制。
// 只看源与录制（*.go、wrapper/ 下的文件、inputs），不看构建产物，所以
// 重新构建不会让上一次 diff 的结果作废。
func PortVersion(portDir string) string {
	type entry struct{ rel, path string }
	var entries []entry
	err := filepath.Walk(portDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, relErr := filepath.Rel(portDir, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		base := filepath.Base(rel)
		if strings.HasPrefix(base, ".") || rel == WorkDir || strings.HasPrefix(rel, WorkDir+"/") {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info.IsDir() {
			if base == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if inputs[rel] || strings.HasSuffix(rel, ".go") || strings.HasPrefix(rel, "wrapper/") {
			entries = append(entries, entry{rel: rel, path: path})
		}
		return nil
	})
	if err != nil {
		return ""
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })
	h := sha256.New()
	for _, e := range entries {
		h.Write([]byte(e.rel))
		h.Write([]byte{0})
		body, readErr := os.ReadFile(e.path)
		if readErr == nil {
			h.Write(body)
		}
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Now 是 UTC 到秒，形如 2026-11-28T10:15:03Z。
func Now() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05Z")
}

// Stamp 是每份保存/打印的结果都带的戳记：schema、时间、跑在哪个端口版本上。
type Stamp struct {
	Schema string `json:"schema"`
	At     string `json:"at"`
	Port   string `json:"port"`
}

// New 取端口当前的版本并生成戳记。
func New(portDir, command string) Stamp {
	return Of(PortVersion(portDir), command)
}

// Of 用调用方在运行前取到的版本生成戳记：运行中改端口不算到被检查的代码上。
func Of(port, command string) Stamp {
	return Stamp{Schema: Schema(command), At: Now(), Port: port}
}

// Save 把结果写到 portDir/rel。结果已经打印过了，写不进去只警告。
func Save(portDir, rel string, value any) {
	path := filepath.Join(portDir, rel)
	body, err := json.MarshalIndent(value, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	if err == nil {
		err = os.WriteFile(path, append(body, '\n'), 0o644)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "警告：%s 没有写成：%v\n", path, err)
	}
}

// Load 读回 Save 写的结果；文件不存在或不是 JSON 时返回 false。
func Load(portDir, rel string, out any) bool {
	body, err := os.ReadFile(filepath.Join(portDir, rel))
	if err != nil {
		return false
	}
	return json.Unmarshal(body, out) == nil
}

// RelativeToRepo 把绝对路径里的仓库前缀去掉，让输出不绑在这台机器上。
// 同时认 /private 前缀与仓库的 realpath（macOS 的 /var、/tmp）。
func RelativeToRepo(text, repo string) string {
	if repo == "" {
		return text
	}
	roots := []string{repo}
	if real, err := filepath.EvalSymlinks(repo); err == nil && real != repo {
		roots = append(roots, real)
	}
	// 长的先替换，避免短前缀把长前缀切一半。
	sort.Slice(roots, func(i, j int) bool { return len(roots[i]) > len(roots[j]) })
	out := text
	for _, root := range roots {
		root = strings.TrimRight(root, "/\\")
		if len(root) < 2 {
			continue
		}
		out = strings.ReplaceAll(out, root+"/", "")
		out = strings.ReplaceAll(out, root+"\\", "")
	}
	return out
}
