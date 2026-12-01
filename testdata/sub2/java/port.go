// 由 golang-anything 生成。保留签名，实现函数体。
package numbers

import (
	"fmt"
	"unicode/utf16"
)

// Add 移植自 demo/src/main/java/com/example/Numbers.java（第 9 行）。
func Add(a int32, b int32) (int32, error) {
	return a + b, nil
}

// MulLong 移植自 demo/src/main/java/com/example/Numbers.java（第 13 行）。
func MulLong(a int64, b int64) (int64, error) {
	return a * b, nil
}

// Concat 移植自 demo/src/main/java/com/example/Numbers.java（第 17 行）。
func Concat(a string, b string) (string, error) {
	return a + b, nil
}

// Utf16Length 移植自 demo/src/main/java/com/example/Numbers.java（第 21 行）。
func Utf16Length(text string) (int32, error) {
	return int32(len(utf16.Encode([]rune(text)))), nil
}

// SumList 移植自 demo/src/main/java/com/example/Numbers.java（第 25 行）。
func SumList(xs []int32) (int32, error) {
	var total int32
	for _, x := range xs {
		total += x
	}
	return total, nil
}

// Divide 移植自 demo/src/main/java/com/example/Numbers.java（第 31 行）。
func Divide(a int32, b int32) (int32, error) {
	if b == 0 {
		return 0, fmt.Errorf("ArithmeticException: / by zero")
	}
	return a / b, nil
}

// IsEven 移植自 demo/src/main/java/com/example/Numbers.java（第 35 行）。
func IsEven(x int32) (bool, error) {
	return x%2 == 0, nil
}
