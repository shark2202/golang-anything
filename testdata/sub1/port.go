// 由 golang-anything 生成。保留签名，实现函数体。
package slug

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// Slugify 移植自 textkit/slug.py。
func Slugify(text string, maxLength int64) (string, error) {
	var b strings.Builder
	lastDash := false
	for _, r := range cases.Lower(language.Und).String(text) {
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
		n := maxLength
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

// WordCount 移植自 textkit/slug.py。
func WordCount(text string) (int64, error) {
	return int64(len(strings.Fields(text))), nil
}

// Truncate 移植自 textkit/slug.py。
func Truncate(text string, limit int64) (string, error) {
	if limit < 0 {
		return "", fmt.Errorf("ValueError: limit must not be negative")
	}
	runes := []rune(text)
	if int64(len(runes)) <= limit {
		return text, nil
	}
	return string(runes[:limit]) + "...", nil
}
