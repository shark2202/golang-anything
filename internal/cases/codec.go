// Package cases 生成、编码并比较录制调用。JSON 无法表达 NaN、
// Infinity、-0、bytes 或 undefined，所以值通过标记跨语言（与 rust-anything
// 使用）：{"$num":"NaN"}、{"$num":"-0"}、{"$bytes":"..."}、{"$any":true} 和 {"$repr":"..."}。
package cases

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
)

// Wildcard 匹配任意值。record 在原始程序两次运行不一致时使用它。
type Wildcard struct{}

// UTF16 是一个无法放进 Go string 的 UTF-16 值（例如孤立代理项）。
// 它与任何 Go 字符串都不相等，因此 diff 会报差异，known-diffs 是唯一的出路。
type UTF16 struct {
	Units []uint16
}

// Opaque 是源语言能产生但桥接无法建模的值。期望结果是
// 期望结果是 opaque 的用例会被跳过，而不是判失败。
type Opaque struct {
	S string
}

// Encode 把原生 Go 值转换成 json.Marshal 可写的形式，并带上标记。
func Encode(v any) any {
	if v == nil {
		return nil
	}
	return enc(reflect.ValueOf(v))
}

func enc(rv reflect.Value) any {
	if !rv.IsValid() {
		return nil
	}
	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer:
		if rv.IsNil() {
			return nil
		}
		return enc(rv.Elem())
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		switch {
		case math.IsNaN(f):
			return map[string]any{"$num": "NaN"}
		case math.IsInf(f, 1):
			return map[string]any{"$num": "Infinity"}
		case math.IsInf(f, -1):
			return map[string]any{"$num": "-Infinity"}
		case f == 0 && math.Signbit(f):
			return map[string]any{"$num": "-0"}
		}
		return f
	case reflect.String:
		return rv.String()
	case reflect.Bool:
		return rv.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return rv.Uint()
	case reflect.Slice:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			if rv.IsNil() {
				return nil
			}
			return map[string]any{"$bytes": base64.StdEncoding.EncodeToString(rv.Bytes())}
		}
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = enc(rv.Index(i))
		}
		return out
	case reflect.Array:
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = enc(rv.Index(i))
		}
		return out
	case reflect.Map:
		out := map[string]any{}
		for _, k := range rv.MapKeys() {
			if k.Kind() != reflect.String {
				return map[string]any{"$repr": fmt.Sprint(rv.Interface())}
			}
			out[k.String()] = enc(rv.MapIndex(k))
		}
		return out
	}
	return map[string]any{"$repr": fmt.Sprint(rv.Interface())}
}

// Normalize 是 Encode 的逆操作：JSON 数字变为 int64 或 float64，标记
// 还原为对应的 Go 值。
func Normalize(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil {
			return f
		}
		return x.String()
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = Normalize(x[i])
		}
		return out
	case map[string]any:
		if m, ok := marker(x); ok {
			return m
		}
		for k := range x {
			x[k] = Normalize(x[k])
		}
		return x
	}
	return v
}

func marker(m map[string]any) (any, bool) {
	if len(m) != 1 {
		return nil, false
	}
	if v, ok := m["$any"]; ok {
		if b, _ := v.(bool); b {
			return Wildcard{}, true
		}
	}
	if v, ok := m["$num"]; ok {
		s, _ := v.(string)
		switch s {
		case "NaN":
			return math.NaN(), true
		case "Infinity":
			return math.Inf(1), true
		case "-Infinity":
			return math.Inf(-1), true
		case "-0":
			return math.Copysign(0, -1), true
		}
	}
	if v, ok := m["$bytes"]; ok {
		s, _ := v.(string)
		b, err := base64.StdEncoding.DecodeString(s)
		if err == nil {
			return b, true
		}
	}
	if v, ok := m["$utf16"]; ok {
		list, _ := v.([]any)
		units := make([]uint16, 0, len(list))
		for _, x := range list {
			n, ok := asInt(x)
			if !ok {
				return nil, false
			}
			units = append(units, uint16(n))
		}
		return UTF16{Units: units}, true
	}
	if v, ok := m["$repr"]; ok {
		s, _ := v.(string)
		return Opaque{S: s}, true
	}
	return nil, false
}

// IsOpaque 报告期望值是否无法建模。
func IsOpaque(v any) bool {
	_, ok := v.(Opaque)
	return ok
}

// Equal 比较期望值（来自 Normalize）与实际值（来自 Encode）。
func Equal(want, got any, tol float64) (bool, string) {
	if _, ok := want.(Wildcard); ok {
		return true, ""
	}
	if w, ok := want.(UTF16); ok {
		if g, ok := got.(UTF16); ok && reflect.DeepEqual(w.Units, g.Units) {
			return true, ""
		}
		return false, fmt.Sprintf("期望 UTF-16 %v，实际 %s", w.Units, show(got))
	}
	if o, ok := want.(Opaque); ok {
		if g, ok := got.(Opaque); ok {
			return g.S == o.S, fmt.Sprintf("期望（opaque）%s，实际（opaque）%s", o.S, g.S)
		}
		return fmt.Sprint(got) == o.S, fmt.Sprintf("期望（opaque）%s，实际 %s", o.S, show(got))
	}
	switch w := want.(type) {
	case nil:
		if got == nil {
			return true, ""
		}
		return false, fmt.Sprintf("期望 null，实际 %s", show(got))
	case string:
		if g, ok := got.(string); ok && g == w {
			return true, ""
		}
		return false, fmt.Sprintf("期望 %s，实际 %s", show(w), show(got))
	case bool:
		if g, ok := got.(bool); ok && g == w {
			return true, ""
		}
		return false, fmt.Sprintf("期望 %v，实际 %s", w, show(got))
	case int64:
		if g, ok := asInt(got); ok && g == w {
			return true, ""
		}
		if g, ok := asFloat(got); ok {
			return false, fmt.Sprintf("期望 %d，实际 %s", w, strconv.FormatFloat(g, 'g', -1, 64))
		}
		return false, fmt.Sprintf("期望 %d，实际 %s", w, show(got))
	case uint64:
		if g, ok := asFloat(got); ok {
			return float64(w) == g, fmt.Sprintf("期望 %d，实际 %s", w, show(got))
		}
		return false, fmt.Sprintf("期望 %d，实际 %s", w, show(got))
	case float64:
		g, ok := asFloat(got)
		if !ok {
			return false, fmt.Sprintf("期望 %s，实际 %s", show(w), show(got))
		}
		if math.IsNaN(w) || math.IsNaN(g) {
			return math.IsNaN(w) && math.IsNaN(g), fmt.Sprintf("期望 %s，实际 %s", show(w), show(got))
		}
		if math.IsInf(w, 1) || math.IsInf(w, -1) || math.IsInf(g, 1) || math.IsInf(g, -1) {
			return w == g, fmt.Sprintf("期望 %s，实际 %s", show(w), show(got))
		}
		scale := math.Max(1, math.Max(math.Abs(w), math.Abs(g)))
		if math.Abs(w-g) <= tol*scale {
			return true, ""
		}
		return false, fmt.Sprintf("期望 %s，实际 %s", show(w), show(got))
	case []byte:
		if g, ok := got.([]byte); ok && bytes.Equal(g, w) {
			return true, ""
		}
		return false, fmt.Sprintf("期望 %s，实际 %s", show(w), show(got))
	case []any:
		g, ok := got.([]any)
		if !ok {
			return false, fmt.Sprintf("期望列表，实际 %s", show(got))
		}
		if len(g) != len(w) {
			return false, fmt.Sprintf("期望 %d 项，实际 %d 项", len(w), len(g))
		}
		for i := range w {
			if ok, why := Equal(w[i], g[i], tol); !ok {
				return false, fmt.Sprintf("[%d]: %s", i, why)
			}
		}
		return true, ""
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return false, fmt.Sprintf("期望对象，实际 %s", show(got))
		}
		for k, v := range w {
			gv, present := g[k]
			if !present {
				return false, fmt.Sprintf("缺少键 %q", k)
			}
			if ok, why := Equal(v, gv, tol); !ok {
				return false, fmt.Sprintf("[%q]: %s", k, why)
			}
		}
		for k := range g {
			if _, present := w[k]; !present {
				return false, fmt.Sprintf("多余的键 %q", k)
			}
		}
		return true, ""
	}
	return reflect.DeepEqual(want, got), fmt.Sprintf("期望 %s，实际 %s", show(want), show(got))
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func asInt(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, true
		}
		if f, err := x.Float64(); err == nil && math.Trunc(f) == f {
			return int64(f), true
		}
	case int:
		return int64(x), true
	case int8:
		return int64(x), true
	case int16:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case uint:
		return int64(x), true
	case uint8:
		return int64(x), true
	case uint16:
		return int64(x), true
	case uint32:
		return int64(x), true
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x), true
		}
	case float64:
		if math.Trunc(x) == x && x >= math.MinInt64 && x <= math.MaxInt64 {
			return int64(x), true
		}
	}
	return 0, false
}

func show(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return strconv.Quote(x)
	case float64:
		if math.IsNaN(x) {
			return "NaN"
		}
		if math.IsInf(x, 1) {
			return "Infinity"
		}
		if math.IsInf(x, -1) {
			return "-Infinity"
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case []byte:
		return fmt.Sprintf("%q", x)
	case Wildcard:
		return "(any)"
	case Opaque:
		return "(opaque) " + x.S
	}
	b, err := json.Marshal(Encode(v))
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
