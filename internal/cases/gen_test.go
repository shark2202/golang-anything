package cases

import (
	"testing"

	"golang-anything/internal/model"
)

func TestStringCorpusIncludesNumericAndDateShapes(t *testing.T) {
	seen := map[string]bool{}
	for _, value := range values(model.Type{Kind: model.String}) {
		if s, ok := value.(string); ok {
			seen[s] = true
		}
	}
	for _, want := range []string{"0", "-1", "42", "3.14", "00123", "2024-01-01"} {
		if !seen[want] {
			t.Fatalf("字符串语料缺少 %q", want)
		}
	}
}
