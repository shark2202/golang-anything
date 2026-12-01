// 由 golang-anything 生成。保留签名，实现函数体。
package wasm

import (
	"fmt"
	"unicode/utf16"
)

// Add 移植自 textkit/wasm.ts（第 1 行）。
func Add(a float64, b float64) (float64, error) {
	return a + b, nil
}

// Concat 移植自 textkit/wasm.ts（第 5 行）。
func Concat(a string, b string) (string, error) {
	return a + b, nil
}

// Utf16Length 移植自 textkit/wasm.ts（第 9 行）。
func Utf16Length(text string) (float64, error) {
	return float64(len(utf16.Encode([]rune(text)))), nil
}

// SumList 移植自 textkit/wasm.ts（第 13 行）。
func SumList(xs []float64) (float64, error) {
	var total float64
	for _, x := range xs {
		total += x
	}
	return total, nil
}

// Divide 移植自 textkit/wasm.ts（第 19 行）。
func Divide(a float64, b float64) (float64, error) {
	return a / b, nil
}

// FailIfNegative 移植自 textkit/wasm.ts（第 23 行）。
func FailIfNegative(n float64) (float64, error) {
	if n < 0 {
		return 0, fmt.Errorf("RangeError: must not be negative")
	}
	return n, nil
}
