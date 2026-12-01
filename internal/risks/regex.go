package risks

import "strings"

// NeedsFancy reports whether a source-language regex uses a feature Go's
// `regexp` (RE2) lacks: lookaround, backreferences, or JS's sticky flag. The
// catalog marks only these literals with regex-syntax; a literal both engines
// accept is not a risk by itself.
func NeedsFancy(pattern, flags string) bool {
	if strings.Contains(flags, "y") {
		return true
	}
	if strings.Contains(pattern, `\k<`) {
		return true
	}
	if strings.Contains(pattern, "(?=") || strings.Contains(pattern, "(?!") ||
		strings.Contains(pattern, "(?<=") || strings.Contains(pattern, "(?<!") {
		return true
	}
	// A backreference outside a character class: `\1` ... `\9`.
	bytes := []byte(pattern)
	inClass := false
	for i := 0; i < len(bytes); i++ {
		switch bytes[i] {
		case '\\':
			if !inClass && i+1 < len(bytes) && bytes[i+1] >= '1' && bytes[i+1] <= '9' {
				return true
			}
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		}
	}
	return false
}

// FoldsDifferently reports whether a JS regex matches case-insensitively where
// Rust's `(?i)` folds more: without the `u` or `v` flag JS never folds `ſ` to
// `s` or the Kelvin sign to `k`.
func FoldsDifferently(pattern, flags string) bool {
	if !strings.Contains(flags, "i") || strings.ContainsAny(flags, "uv") {
		return false
	}
	escaped := false
	for _, c := range pattern {
		letter := !escaped && (c == 's' || c == 'S' || c == 'k' || c == 'K')
		if letter {
			return true
		}
		escaped = !escaped && c == '\\'
	}
	return false
}
