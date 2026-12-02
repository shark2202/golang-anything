package jdk

import (
	"encoding/base64"
	"fmt"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"math"
	"math/bits"
	"strconv"
	"strings"
)

func ToRadix(value, radix int32) (string, error) {
	r := int(radix)
	if r < 2 || r > 36 {
		r = 10
	}
	return strconv.FormatInt(int64(value), r), nil
}

func ParseRadix(text string, radix int32) (int32, error) {
	if radix < 2 {
		return 0, fmt.Errorf("NumberFormatException: radix %d less than Character.MIN_RADIX", radix)
	}
	if radix > 36 {
		return 0, fmt.Errorf("NumberFormatException: radix %d greater than Character.MAX_RADIX", radix)
	}
	n, err := strconv.ParseInt(text, int(radix), 32)
	if err != nil {
		return 0, fmt.Errorf("NumberFormatException: For input string: %q under radix %d", text, radix)
	}
	return int32(n), nil
}

func ToBinary(value int32) (string, error) {
	return strconv.FormatUint(uint64(uint32(value)), 2), nil
}

func ToHex(value int64) (string, error) {
	return strconv.FormatUint(uint64(value), 16), nil
}

func ReverseBits(value int32) (int32, error) {
	return int32(bits.Reverse32(uint32(value))), nil
}

func FloorMod(a, b int32) (int32, error) {
	if b == 0 {
		return 0, fmt.Errorf("ArithmeticException: / by zero")
	}
	r := a % b
	if r != 0 && (r < 0) != (b < 0) {
		r += b
	}
	return r, nil
}

func AddExact(a, b int32) (int32, error) {
	sum := int64(a) + int64(b)
	if sum < math.MinInt32 || sum > math.MaxInt32 {
		return 0, fmt.Errorf("ArithmeticException: integer overflow")
	}
	return int32(sum), nil
}

func FormatDouble(value float64) (string, error) {
	return javaDoubleString(value), nil
}

func UrlEncode(text string) (string, error) {
	const digits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '*' {
			b.WriteByte(c)
			continue
		}
		if c == ' ' {
			b.WriteByte('+')
			continue
		}
		b.WriteByte('%')
		b.WriteByte(digits[c>>4])
		b.WriteByte(digits[c&0xF])
	}
	return b.String(), nil
}

func Base64(text string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(text)), nil
}

// Java 的 toUpperCase(Locale.ROOT) 是完整的 Unicode 大小写映射（ß -> SS、ﬄ -> FFL），
// Go 的 strings.ToUpper 只做逐字符简单映射；x/text 的 cases.Upper 才是等价实现。
func Upper(text string) (string, error) {
	return cases.Upper(language.Und).String(text), nil
}

func javaDoubleString(f float64) string {
	if math.IsNaN(f) {
		return "NaN"
	}
	if math.IsInf(f, 1) {
		return "Infinity"
	}
	if math.IsInf(f, -1) {
		return "-Infinity"
	}
	if f == 0 {
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	a := math.Abs(f)
	if a >= 1e-3 && a < 1e7 {
		s := strconv.FormatFloat(f, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	i := strings.IndexAny(s, "eE")
	mant := s[:i]
	exp := s[i+1:]
	if !strings.Contains(mant, ".") {
		mant += ".0"
	}
	sign := ""
	if strings.HasPrefix(exp, "-") {
		sign = "-"
		exp = exp[1:]
	} else {
		exp = strings.TrimPrefix(exp, "+")
	}
	exp = strings.TrimLeft(exp, "0")
	if exp == "" {
		exp = "0"
	}
	return mant + "E" + sign + exp
}
