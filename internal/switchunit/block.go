// Package switchunit 实现可替换性 S3：把原调用点切到 c-shared Go 回桥
// （enable）、字节级恢复（disable），以及单元级 shadow（原实现回答，Go 只比较）。
//
// 三种宿主都在原单元文件上落标记，调用点源码不动：Python 在模块里重绑函数；
// Node/TS 在模块里重绑顶层函数声明；Java 在每个 public static 方法体开头写
// 环境守卫，并生成同包的 JNA helper 类。disable 删除的正是 enable 写入的字节，
// 恢复后必须与 enable 前记录的 SHA-256 一致。
package switchunit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	startTag    = ">>> golang-anything:"
	endTag      = "<<< golang-anything:"
	eofNote     = " (newline added)"
	stateDir    = ".golang-anything"
	stateFile   = "enable.json"
	stateSchema = "golang-anything/enable@1"
)

// Result 是一次 enable/disable 的结果。
type Result struct {
	Schema    string   `json:"schema"`
	Port      string   `json:"port"`
	On        bool     `json:"on"`
	Lang      string   `json:"lang,omitempty"`
	Package   string   `json:"package"`
	Files     []string `json:"files"`
	Generated []string `json:"generated,omitempty"`
	Functions []string `json:"functions,omitempty"`
	Skipped   []string `json:"skipped,omitempty"`
	Switch    string   `json:"switch"`
	// BeforeSHA256/AfterSHA256 按源文件给出 enable 前和写入后（disable 时是恢复后）
	// 的 SHA-256；disable 用 BeforeSHA256 核对字节级恢复。
	BeforeSHA256 map[string]string `json:"beforeSha256,omitempty"`
	AfterSHA256  map[string]string `json:"afterSha256,omitempty"`
	Restored     bool              `json:"restored,omitempty"`
	Verified     bool              `json:"verified,omitempty"`
	Detail       string            `json:"detail,omitempty"`
}

type enableState struct {
	Schema  string       `json:"schema"`
	Lang    string       `json:"lang,omitempty"`
	Package string       `json:"package"`
	Switch  string       `json:"switch"`
	Files   []stateEntry `json:"files"`
	// Helper 是 enable 生成的辅助文件（目前是 Java 回桥类），disable 会删除。
	Helper []string `json:"helper,omitempty"`
	// Copied 是 enable 复制进宿主项目的共享库，disable 会删除。
	Copied []string `json:"copied,omitempty"`
}

type stateEntry struct {
	Path         string `json:"path"`
	BeforeSHA256 string `json:"beforeSha256"`
}

// sha256Hex 返回字节的 SHA-256 小写十六进制。
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func readState(portDir string) (enableState, bool) {
	var st enableState
	b, err := os.ReadFile(filepath.Join(portDir, stateDir, stateFile))
	if err != nil {
		return st, false
	}
	if json.Unmarshal(b, &st) != nil {
		return st, false
	}
	return st, true
}

func writeState(portDir string, st enableState) error {
	st.Schema = stateSchema
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Join(portDir, stateDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, stateFile), append(b, '\n'), 0o644)
}

// marker 返回 Python enable 块的起止行（不含换行）。
func marker(pkg, at string) (string, string) {
	return markerComment("#", pkg, at)
}

// markerComment 生成宿主语言的注释标记。at 只出现在提示里，不写入绝对路径。
func markerComment(comment, pkg, at string) (string, string) {
	return fmt.Sprintf("%s %s %s is on. `golang-anything disable %s` removes this block.", comment, startTag, pkg, at),
		fmt.Sprintf("%s %s %s", comment, endTag, pkg)
}

// findBlock 返回 enable 块在 text 中的字节范围，以及起始行是否带了
// “(newline added)” 标记（插入到没有末尾换行的文件时补的那个换行要一起删掉）。
func findBlock(text, pkg string) (start, end int, added, ok bool) {
	startLine := fmt.Sprintf("%s %s is on.", startTag, pkg)
	endLine := fmt.Sprintf("%s %s", endTag, pkg)
	start = -1
	for i := 0; ; {
		if i > len(text) {
			break
		}
		lineEnd := strings.IndexByte(text[i:], '\n')
		var line string
		next := len(text)
		if lineEnd < 0 {
			line = text[i:]
		} else {
			line = text[i : i+lineEnd]
			next = i + lineEnd + 1
		}
		switch {
		case start < 0 && strings.Contains(line, startLine):
			start = i
			added = strings.HasSuffix(line, eofNote)
		case start >= 0 && strings.HasSuffix(strings.TrimRight(line, " \t\r"), endLine):
			return start, next, added, true
		}
		if lineEnd < 0 {
			break
		}
		i = next
	}
	return 0, 0, false, false
}

// removeBlock 删除 enable 块，返回恢复后的文本以及是否找到块。
func removeBlock(text, pkg string) (string, bool) {
	start, end, added, ok := findBlock(text, pkg)
	if !ok {
		return text, false
	}
	if added && end == len(text) && start > 0 && text[start-1] == '\n' {
		start--
	}
	return text[:start] + text[end:], true
}

// insertBlock 把块插到 Python 顶部 main guard 之前；没有 guard 时插到末尾。
// 文件末尾没有换行时补一个，并在起始标记里记下，removeBlock 会把它删掉，
// 因此 enable/disable 前后字节完全一致。
func insertBlock(text, block string) string {
	at := len(text)
	for i := 0; ; {
		if i >= len(text) {
			break
		}
		lineEnd := strings.IndexByte(text[i:], '\n')
		var line string
		if lineEnd < 0 {
			line = text[i:]
		} else {
			line = text[i : i+lineEnd]
		}
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, `if __name__ == "__main__"`) ||
			strings.HasPrefix(trimmed, `if __name__ == '__main__'`) {
			at = i
			break
		}
		if lineEnd < 0 {
			break
		}
		i += lineEnd + 1
	}
	if at == len(text) && text != "" && !strings.HasSuffix(text, "\n") {
		first, rest, _ := strings.Cut(block, "\n")
		return text + "\n" + first + eofNote + "\n" + rest
	}
	return text[:at] + block + text[at:]
}
