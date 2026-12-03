package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
)

const tsPort = `package slug

import (
	"fmt"
	"math"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

func Slugify(text string, maxLength float64) (string, error) {
	var b strings.Builder
	lastDash := false
	lower := cases.Lower(language.Und).String(text)
	for _, r := range lower {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	runes := []rune(slug)
	if float64(len(runes)) > maxLength {
		n := int64(maxLength)
		if n < 0 {
			n += int64(len(runes))
			if n < 0 {
				n = 0
			}
		}
		if n > int64(len(runes)) {
			n = int64(len(runes))
		}
		slug = strings.TrimRight(string(runes[:n]), "-")
	}
	return slug, nil
}

func WordCount(text string) (float64, error) {
	return float64(len(strings.Fields(text))), nil
}

func Truncate(text string, limit float64) (string, error) {
	if limit < 0 {
		return "", fmt.Errorf("RangeError: limit must not be negative")
	}
	runes := []rune(text)
	if float64(len(runes)) <= limit {
		return text, nil
	}
	// JS Array.slice(0, NaN) 得到空数组，返回 "..."; Go 的 float→int 转换
	// 在 NaN/越界时是实现相关的（amd64 上是 MinInt64），必须自己定界。
	n := len(runes)
	if math.IsNaN(limit) {
		n = 0
	} else if limit < float64(len(runes)) {
		n = int(limit)
	}
	if n < 0 {
		n = 0
	}
	if n > len(runes) {
		n = len(runes)
	}
	return string(runes[:n]) + "...", nil
}
`

const rubyPort = `package slug

import (
	"fmt"
	"strings"
	"unicode"
)

func Slugify(text string, maxLength int64) (string, error) {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	runes := []rune(slug)
	if int64(len(runes)) > maxLength {
		if maxLength < 0 {
			slug = ""
		} else {
			slug = string(runes[:maxLength])
		}
		slug = strings.TrimRight(slug, "-")
	}
	return slug, nil
}

func WordCount(text string) (int64, error) {
	return int64(len(strings.Fields(text))), nil
}

func Truncate(text string, limit int64) (string, error) {
	if limit < 0 {
		return "", fmt.Errorf("ArgumentError: limit must not be negative")
	}
	runes := []rune(text)
	if int64(len(runes)) <= limit {
		return text, nil
	}
	return string(runes[:limit]) + "...", nil
}
`

func TestTSLoop(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/ts", repo)
	port := filepath.Join(t.TempDir(), "slug")
	if code := run(t, "bridge", repo, "textkit/slug.ts", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	addXText(t, port)
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(tsPort), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port, "--held-out-seed", "1"); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
}

func TestRubyLoop(t *testing.T) {
	if _, err := exec.LookPath("ruby"); err != nil {
		t.Skip("no ruby")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/ruby", repo)
	port := filepath.Join(t.TempDir(), "slug")
	if code := run(t, "bridge", repo, "textkit/slug.rb", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(rubyPort), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
}

// held-out 必须能在与录制不一致的 TS 端口上变红，并给出可重放的种子。
func TestTSHeldOutCatchesWrongPort(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/ts", repo)
	port := filepath.Join(t.TempDir(), "slug")
	if code := run(t, "bridge", repo, "textkit/slug.ts", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	addXText(t, port)
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(tsPort), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	wrong := strings.Replace(tsPort, "return slug, nil", "return \"\", nil", 1)
	if wrong == tsPort {
		t.Fatal("fixture port changed; update the replacement")
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(wrong), 0o644); err != nil {
		t.Fatal(err)
	}
	seed := uint64(7)
	checks, _, err := gotarget.GateStreamWithContext(port, gotarget.GateOptions{HeldOutCases: 5, HeldOutSeed: &seed}, nil)
	if err != nil {
		t.Fatal(err)
	}
	held := false
	for _, c := range checks {
		if c.Name == "held-out" {
			if c.Passed {
				t.Fatalf("held-out 应失败：%+v", c)
			}
			if !strings.Contains(c.Detail, "seed 7") {
				t.Fatalf("held-out 详情应带种子：%+v", c)
			}
			held = true
		}
	}
	if !held {
		t.Fatalf("没有 held-out 检查：%+v", checks)
	}
}
