// Package audit 是实现账本：生产里跑的是什么，以及每一次改动。
//
// 每行一条 JSON，落在 <repo>/go/audit.jsonl（rust-anything 是 rust/audit.jsonl；
// 目标是 Go，目录随之改变，字段与 rust 的 audit::Entry 相同）。只追加，不改写、
// 不裁剪；enable/disable/app wire/app lift/gate 都会写一条。条目不记录用户名、
// 邮箱或绝对路径，可以随端口一起提交。
package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang-anything/internal/version"
)

// File 是账本相对仓库的落点。rust-anything 用 rust/audit.jsonl，Go 目标用 go/audit.jsonl。
const File = "go/audit.jsonl"

// Count 是匹配到的用例数（rust 的 audit::Count）。
type Count struct {
	Matched int `json:"matched"`
	Total   int `json:"total"`
}

// GateResult 是一次 gate 的摘要。
type GateResult struct {
	Passed       bool     `json:"passed"`
	ChecksPassed int      `json:"checks_passed"`
	Checks       int      `json:"checks"`
	Failed       []string `json:"failed,omitempty"`
}

// Entry 与 rust-anything 的 audit::Entry 同字段。
type Entry struct {
	Time        string      `json:"time"`
	Command     string      `json:"command"`
	Change      string      `json:"change"`
	Unit        string      `json:"unit,omitempty"`
	CrateName   string      `json:"crate,omitempty"`
	CrateDir    string      `json:"crate_dir,omitempty"`
	Functions   []string    `json:"functions,omitempty"`
	Files       []string    `json:"files,omitempty"`
	Forced      bool        `json:"forced,omitempty"`
	Selection   string      `json:"selection,omitempty"`
	SkippedGate bool        `json:"skipped_gate,omitempty"`
	Cases       *Count      `json:"cases,omitempty"`
	Gate        *GateResult `json:"gate,omitempty"`
	Routes      []string    `json:"routes,omitempty"`
	Units       []string    `json:"units,omitempty"`
	Version     string      `json:"version"`
	Commit      string      `json:"commit,omitempty"`
	Notes       []string    `json:"notes,omitempty"`
}

// Log 是 log --json 的形状。
type Log struct {
	Schema     string  `json:"schema"`
	File       string  `json:"file"`
	Entries    []Entry `json:"entries"`
	Unreadable int     `json:"unreadable"`
}

// Read 读取仓库的账本；没有账本时返回空条目、不创建文件。
func Read(repo string) (Log, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return Log{}, err
	}
	path := filepath.Join(repo, File)
	text, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return Log{}, err
	}
	out := Log{Schema: "golang-anything/log@1", File: path, Entries: []Entry{}}
	for _, line := range strings.Split(string(text), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var entry Entry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			out.Unreadable++
			continue
		}
		out.Entries = append(out.Entries, entry)
	}
	return out, nil
}

// Append 追加一行。最后一行的换行被截断时先补一个换行，已有内容不变。
func Append(repo string, entry Entry) error {
	path := filepath.Join(repo, File)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if info.Size() > 0 {
		last := make([]byte, 1)
		rf, err := os.Open(path)
		if err == nil {
			_, _ = rf.Seek(-1, 2)
			_, _ = rf.Read(last)
			_ = rf.Close()
		}
		if len(last) == 1 && last[0] != '\n' {
			if _, err := f.Write([]byte("\n")); err != nil {
				return err
			}
		}
	}
	_, err = f.Write(append(line, '\n'))
	return err
}

// Record 打上时间/版本/提交并追加；账本写不进去只警告，不让已经发生的改动失败。
func Record(repo string, entry Entry) bool {
	entry.Time = time.Now().UTC().Format("2006-01-02T15:04:05Z")
	entry.Version = version.Version
	entry.Commit = commit(repo)
	if err := Append(repo, entry); err != nil {
		fmt.Fprintf(os.Stderr, "warning: 审计账本未写入：%v\n", err)
		return false
	}
	return true
}

func commit(repo string) string {
	cmd := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "HEAD")
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	hash := strings.TrimSpace(string(out))
	if len(hash) < 40 {
		return ""
	}
	for _, r := range hash {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return ""
		}
	}
	return hash
}

// Switched 记录 enable/disable。change 是 "on" 或 "off"。
func Switched(repo, command, change string, functions, files []string, forced bool, selection string, cases *Count, notes []string) bool {
	return Record(repo, Entry{
		Command: command, Change: change,
		Functions: functions, Files: files, Forced: forced, Selection: selection,
		Cases: cases, Notes: notes,
	})
}

// Gate 记录一次 gate（通过或失败）。
func Gate(repo string, passed bool, checksPassed, checks int, failed, notes []string, cases *Count) bool {
	return Record(repo, Entry{
		Command: "gate", Change: "gate", Cases: cases, Notes: notes,
		Gate: &GateResult{Passed: passed, ChecksPassed: checksPassed, Checks: checks, Failed: failed},
	})
}

// Wired 记录 app wire。
func Wired(repo, unit, crateDir string, routes []string, skippedGate bool, cases *Count) bool {
	return Record(repo, Entry{
		Command: "app wire", Change: "wire", Unit: unit, CrateDir: crateDir,
		Routes: routes, SkippedGate: skippedGate, Cases: cases,
	})
}

// Lifted 记录一次成功的 app lift；被拒绝的 lift 什么也没改，不记。
func Lifted(repo string, units []string, cases *Count) bool {
	return Record(repo, Entry{
		Command: "app lift", Change: "lift", Units: units, Cases: cases,
	})
}

// Text 是 log 的人读输出。
func Text(log Log) string {
	if len(log.Entries) == 0 {
		return fmt.Sprintf("No changes logged yet in %s.\n", log.File)
	}
	var b strings.Builder
	for _, e := range log.Entries {
		dir := e.CrateDir
		if dir == "" {
			dir = "go/app"
		}
		fmt.Fprintf(&b, "%s  %s  %s  %s\n", e.Time, e.Command, dir, Summary(e))
		if len(e.Functions) > 0 {
			label := "in Go"
			if e.Change == "off" {
				label = "back in the original"
			}
			fmt.Fprintf(&b, "    %s: %s\n", label, strings.Join(e.Functions, ", "))
		}
		if len(e.Units) > 0 {
			fmt.Fprintf(&b, "    units: %s\n", strings.Join(e.Units, ", "))
		}
		for _, note := range e.Notes {
			fmt.Fprintf(&b, "    note: %s\n", note)
		}
		fmt.Fprintf(&b, "    golang-anything %s", e.Version)
		if e.Commit != "" {
			c := e.Commit
			if len(c) > 12 {
				c = c[:12]
			}
			fmt.Fprintf(&b, ", commit %s", c)
		}
		b.WriteString("\n")
	}
	if log.Unreadable > 0 {
		fmt.Fprintf(&b, "%d 行无法解析，已跳过\n", log.Unreadable)
	}
	return b.String()
}

// Summary 是一行“改了什么”。
func Summary(e Entry) string {
	switch e.Change {
	case "on":
		if len(e.Files) == 0 {
			return "switched on (it was already on)"
		}
		return "switched on " + count(e.Cases)
	case "off":
		return "switched off " + count(e.Cases)
	case "gate":
		if e.Gate == nil {
			return "gate"
		}
		return fmt.Sprintf("gate %s: %d/%d checks", map[bool]string{true: "passed", false: "failed"}[e.Gate.Passed], e.Gate.ChecksPassed, e.Gate.Checks)
	case "wire":
		return "wired " + strings.Join(e.Routes, ", ") + " " + count(e.Cases)
	case "lift":
		return "lifted " + count(e.Cases)
	}
	return e.Change
}

func count(c *Count) string {
	if c == nil {
		return ""
	}
	return fmt.Sprintf("%d/%d", c.Matched, c.Total)
}

// LastSwitch 返回该单元/路径最近一次非 gate 的改动；map/report 用它说“现在跑的是什么”。
func LastSwitch(entries []Entry, crateDir, crateName string) *Entry {
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Change == "gate" {
			continue
		}
		if e.CrateDir == crateDir {
			return &entries[i]
		}
		for _, u := range e.Units {
			if u == crateName {
				return &entries[i]
			}
		}
	}
	return nil
}
