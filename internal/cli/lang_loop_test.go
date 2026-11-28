package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const tsPort = `package slug

import (
	"fmt"
	"strings"
	"unicode"
)

func Slugify(text string, maxLength float64) (string, error) {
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
	return string(runes[:int64(limit)]) + "...", nil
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
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(tsPort), 0o644); err != nil {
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
