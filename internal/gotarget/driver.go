package gotarget

import (
	"fmt"
	"strings"

	"golang-anything/internal/model"
)

// convRuntime 是 diff 驱动和 c-shared 回桥共用的值转换与编码逻辑。
// 两份产物看到同一套标记语义，避免 JSON 边界上的行为漂移。
const convRuntime = `type wildcard struct{}
type opaque struct{ s string }
type utf16Value struct{ units []uint16 }

type convPanic struct {
	msg string
	typ string
}

// bridgeResolve / bridgeEncodeValue 是类句柄协议接入通用转换的钩子。
// diff 驱动不安装它们，因此录制回放不会凭空产生句柄。
var (
	bridgeResolve     func(map[string]any) (any, bool)
	bridgeEncodeValue func(reflect.Value) (any, bool)
)

// bridgedEnum 由回桥生成的枚举标记实现。convert 看到它时按目标类型的底层
// 字符串转换，这样枚举参数可以写成 Go 的命名字符串类型。
type bridgedEnum interface {
	gaEnumType() string
	gaEnumMember() string
	gaEnumValue() string
}

type caseRec struct {
	Fn        string                    ` + "`json:\"fn\"`" + `
	Args      []any                     ` + "`json:\"args\"`" + `
	Kwargs    map[string]any            ` + "`json:\"kwargs,omitempty\"`" + `
	OK        json.RawMessage           ` + "`json:\"ok\"`" + `
	Err       *string                   ` + "`json:\"err,omitempty\"`" + `
	Callbacks map[string][]bridgeTrace ` + "`json:\"callbacks,omitempty\"`" + `
	Post      bool                      ` + "`json:\"post,omitempty\"`" + `
	ArgsAfter []any                     ` + "`json:\"args_after,omitempty\"`" + `
	Stdout    *string                   ` + "`json:\"stdout,omitempty\"`" + `
}

func (c caseRec) result() any {
	var v any
	dec := json.NewDecoder(bytes.NewReader(c.OK))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return opaque{string(c.OK)}
	}
	return normalize(v)
}

func normalize(v any) any {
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
			out[i] = normalize(x[i])
		}
		return out
	case map[string]any:
		if m, ok := marker(x); ok {
			return m
		}
		for k := range x {
			x[k] = normalize(x[k])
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
			return wildcard{}, true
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
		if b, err := base64.StdEncoding.DecodeString(s); err == nil {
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
		return utf16Value{units}, true
	}
	if v, ok := m["$repr"]; ok {
		s, _ := v.(string)
		return opaque{s}, true
	}
	return nil, false
}

func as[T any](v any) T {
	return asWith[T](nil, v)
}

// asWith 在会回调宿主时携带会话；回调参数的 JSON 句柄只有会话存在时
// 才能变成可调用的 Go func。diff 回放没有宿主，会话为 nil。
func asWith[T any](s *bridgeSession, v any) T {
	t := reflect.TypeOf((*T)(nil)).Elem()
	if t.Kind() == reflect.Interface && v == nil {
		var zero T
		return zero
	}
	return convertWith(v, t, s).Interface().(T)
}

func convert(v any, t reflect.Type) reflect.Value {
	return convertWith(v, t, nil)
}

func convertWith(v any, t reflect.Type, s *bridgeSession) reflect.Value {
	if m, ok := v.(map[string]any); ok && bridgeResolve != nil {
		if resolved, ok := bridgeResolve(m); ok {
			v = resolved
		}
	}
	if enum, ok := v.(bridgedEnum); ok {
		if t.Kind() != reflect.String {
			panic(convPanic{msg: fmt.Sprintf("枚举 %s 不能转换为 %s", enum.gaEnumType(), t)})
		}
		return reflect.ValueOf(enum.gaEnumValue()).Convert(t)
	}
	if v != nil {
		rv := reflect.ValueOf(v)
		if rv.Type().AssignableTo(t) {
			return rv
		}
	}
	if t.Kind() == reflect.Func {
		if v == nil {
			return reflect.Zero(t)
		}
		handle, ok := callbackHandle(v)
		if !ok {
			panic(convPanic{msg: fmt.Sprintf("期望回调句柄，实际 %T", v), typ: convErrorType(t)})
		}
		return reflect.MakeFunc(t, func(args []reflect.Value) []reflect.Value {
			if s == nil {
				return replayCallback(t, handle, args)
			}
			return bridgeInvokeCallback(s, handle, t, args)
		})
	}
	if v == nil {
		return reflect.Zero(t)
	}
	switch t.Kind() {
	case reflect.Interface:
		return reflect.ValueOf(v)
	case reflect.Pointer:
		p := reflect.New(t.Elem())
		p.Elem().Set(convertWith(v, t.Elem(), s))
		return p
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			if b, ok := v.([]byte); ok {
				return reflect.ValueOf(b)
			}
			if str, ok := v.(string); ok {
				return reflect.ValueOf([]byte(str))
			}
		}
		items, ok := v.([]any)
		if !ok {
			panic(convPanic{msg: fmt.Sprintf("期望 %s 的列表，实际 %T", t, v), typ: convErrorType(t)})
		}
		sl := reflect.MakeSlice(t, len(items), len(items))
		for i, item := range items {
			sl.Index(i).Set(convertWith(item, t.Elem(), s))
		}
		return sl
	case reflect.Map:
		m, ok := v.(map[string]any)
		if !ok {
			panic(convPanic{msg: fmt.Sprintf("期望 %s 的对象，实际 %T", t, v), typ: convErrorType(t)})
		}
		out := reflect.MakeMapWithSize(t, len(m))
		for k, item := range m {
			key := reflect.ValueOf(k).Convert(t.Key())
			out.SetMapIndex(key, convertWith(item, t.Elem(), s))
		}
		return out
	case reflect.String:
		str, ok := v.(string)
		if !ok {
			panic(convPanic{msg: fmt.Sprintf("期望字符串，实际 %T", v), typ: convErrorType(t)})
		}
		return reflect.ValueOf(str).Convert(t)
	case reflect.Bool:
		b, ok := v.(bool)
		if !ok {
			panic(convPanic{msg: fmt.Sprintf("期望布尔值，实际 %T", v), typ: convErrorType(t)})
		}
		return reflect.ValueOf(b).Convert(t)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return reflect.ValueOf(toInt(v)).Convert(t)
	case reflect.Float32, reflect.Float64:
		return reflect.ValueOf(toFloat(v)).Convert(t)
	}
	panic(convPanic{msg: fmt.Sprintf("无法把 %T 转换为 %s", v, t), typ: convErrorType(t)})
}

func callbackHandle(v any) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	h, ok := m["$callback"]
	return h, ok
}

func toInt(v any) int64 {
	switch x := v.(type) {
	case int:
		return int64(x)
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case int64:
		return x
	case uint:
		return int64(x)
	case uint8:
		return int64(x)
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	case json.Number:
		i, _ := x.Int64()
		return i
	}
	panic(convPanic{msg: fmt.Sprintf("期望数字，实际 %T", v)})
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int8:
		return float64(x)
	case int16:
		return float64(x)
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case uint:
		return float64(x)
	case uint8:
		return float64(x)
	case uint16:
		return float64(x)
	case uint32:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	panic(convPanic{msg: fmt.Sprintf("期望数字，实际 %T", v)})
}

func encode(v any) any {
	if v == nil {
		return nil
	}
	return encodeValue(reflect.ValueOf(v))
}

func encodeValue(rv reflect.Value) any {
	if !rv.IsValid() {
		return nil
	}
	if bridgeEncodeValue != nil {
		if out, ok := bridgeEncodeValue(rv); ok {
			return out
		}
	}
	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer:
		if rv.IsNil() {
			return nil
		}
		return encodeValue(rv.Elem())
	case reflect.Float32, reflect.Float64:
		return rv.Float()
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
			return rv.Bytes()
		}
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = encodeValue(rv.Index(i))
		}
		return out
	case reflect.Array:
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = encodeValue(rv.Index(i))
		}
		return out
	case reflect.Map:
		out := map[string]any{}
		for _, k := range rv.MapKeys() {
			if k.Kind() != reflect.String {
				return map[string]any{"$repr": fmt.Sprint(rv.Interface())}
			}
			out[k.String()] = encodeValue(rv.MapIndex(k))
		}
		return out
	}
	return map[string]any{"$repr": fmt.Sprint(rv.Interface())}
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
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		if math.Trunc(x) == x && x >= math.MinInt64 && x <= math.MaxInt64 {
			return int64(x), true
		}
	}
	return 0, false
}

func convErrorType(t reflect.Type) string {
	if conversionType == "Error" && (t.Kind() == reflect.Map || t.Kind() == reflect.Interface) {
		return "TypeError"
	}
	return ""
}
`

// diffRuntime 是生成 diff 驱动中固定的那一半：值转换、编码和
// 比较逻辑。它与生成的 switch 分开成文件，让 switch 保持简短。
const diffRuntime = `package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

` + convRuntime + `

func expectedShape(got []any) any {
	if len(got) == 0 {
		return nil
	}
	if len(got) == 1 {
		return got[0]
	}
	return got
}

func equal(want, got any, tol float64) (bool, string) {
	if _, ok := want.(wildcard); ok {
		return true, ""
	}
	if w, ok := want.(utf16Value); ok {
		if g, ok := got.(utf16Value); ok && reflect.DeepEqual(w.units, g.units) {
			return true, ""
		}
		return false, fmt.Sprintf("期望 UTF-16 %v，实际 %s", w.units, show(got))
	}
	if o, ok := want.(opaque); ok {
		return fmt.Sprint(got) == o.s, fmt.Sprintf("期望（opaque）%s，实际 %s", o.s, show(got))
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
			if ok, why := equal(w[i], g[i], tol); !ok {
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
			if ok, why := equal(v, gv, tol); !ok {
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
	}
	return 0, false
}

func shape(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return fmt.Sprintf("string(%d, %08x)", len([]rune(x)), fnv(x))
	case float64, int64, int32, int, uint64:
		return "number"
	case bool:
		return "bool"
	case []byte:
		return fmt.Sprintf("bytes(%d, %08x)", len(x), fnv(string(x)))
	case []any:
		return fmt.Sprintf("array(%d)", len(x))
	case map[string]any:
		return fmt.Sprintf("object(%d)", len(x))
	}
	return fmt.Sprintf("%T", v)
}

func displayErr(s string) string {
	if redact {
		return "error(" + errType(s) + ")"
	}
	return strconv.Quote(s)
}

func fnv(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

func show(v any) string {
	if redact {
		return shape(v)
	}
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
	case wildcard:
		return "(any)"
	case opaque:
		return "(opaque) " + x.s
	case utf16Value:
		return fmt.Sprintf("(utf16) %v", x.units)
	}
	b, err := json.Marshal(encode(v))
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func errType(s string) string {
	if i := strings.IndexByte(s, ':'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}
`

// diffMain 为一个 manifest 生成函数分发 switch。
func diffMain(m model.Manifest, redact, errorMessages bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	port %q
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "用法：diff <cases.jsonl> [float-tolerance]")
		os.Exit(2)
	}
	tol := 0.0
	if len(os.Args) > 2 {
		tol, _ = strconv.ParseFloat(os.Args[2], 64)
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	pass, fail, skip := 0, 0, 0
	caseNo := 0
	var failures []string
	var mismatches []map[string]any
	mismatchPath := ""
	if len(os.Args) > 3 {
		mismatchPath = os.Args[3]
	}
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		caseNo++
		var c caseRec
		dec := json.NewDecoder(strings.NewReader(line))
		dec.UseNumber()
		if err := dec.Decode(&c); err != nil {
			fail++
			failures = append(failures, fmt.Sprintf("用例 %%d：JSON 无效：%%v", caseNo, err))
			continue
		}
		args := make([]any, len(c.Args))
		for i, a := range c.Args {
			args[i] = normalize(a)
		}
		bridgeResetTraces(c.Callbacks)
		if c.Err != nil && *c.Err != "" {
			got, gotErr, _, printed := captureCall(c.Fn, args)
			if good, why := checkEffects(c, printed); !good {
				fail++
				failures = append(failures, fmt.Sprintf("%%s 用例 %%d：%%s", c.Fn, caseNo, why))
				mismatches = append(mismatches, map[string]any{"fn": c.Fn, "case": caseNo, "args": args, "expected": map[string]any{"effects": why}, "actual": expectedShape(got)})
				continue
			}
			if left := bridgeLeftoverTraces(); len(left) != 0 {
				fail++
				failures = append(failures, fmt.Sprintf("%%s 用例 %%d：端口没有调用录制的回调 %%s", c.Fn, caseNo, strings.Join(left, ", ")))
				mismatches = append(mismatches, map[string]any{"fn": c.Fn, "case": caseNo, "args": args, "expected": map[string]any{"error": *c.Err}, "actual": expectedShape(got)})
				continue
			}
			if gotErr == nil {
				fail++
				failures = append(failures, fmt.Sprintf("%%s 用例 %%d：期望错误 %%s，实际是值", c.Fn, caseNo, displayErr(*c.Err)))
				mismatches = append(mismatches, map[string]any{"fn": c.Fn, "case": caseNo, "args": args, "expected": map[string]any{"error": *c.Err}, "actual": expectedShape(got)})
				continue
			}
			if errType(gotErr.Error()) != errType(*c.Err) || (errorMessages && gotErr.Error() != *c.Err) {
				fail++
				if errType(gotErr.Error()) != errType(*c.Err) {
					failures = append(failures, fmt.Sprintf("%%s 用例 %%d：错误类型：期望 %%q，实际 %%q", c.Fn, caseNo, errType(*c.Err), errType(gotErr.Error())))
				} else {
					failures = append(failures, fmt.Sprintf("%%s 用例 %%d：错误消息：期望 %%q，实际 %%q", c.Fn, caseNo, *c.Err, gotErr.Error()))
				}
				mismatches = append(mismatches, map[string]any{"fn": c.Fn, "case": caseNo, "args": args, "expected": map[string]any{"error": *c.Err}, "actual": map[string]any{"error": gotErr.Error()}})
				continue
			}
			pass++
			continue
		}
		want := c.result()
		if _, ok := want.(opaque); ok {
			skip++
			continue
		}
		got, gotErr, _, printed := captureCall(c.Fn, args)
		if good, why := checkEffects(c, printed); !good {
			fail++
			failures = append(failures, fmt.Sprintf("%%s 用例 %%d：%%s", c.Fn, caseNo, why))
			mismatches = append(mismatches, map[string]any{"fn": c.Fn, "case": caseNo, "args": args, "expected": map[string]any{"effects": why}, "actual": expectedShape(got)})
			continue
		}
		if left := bridgeLeftoverTraces(); len(left) != 0 {
			fail++
			failures = append(failures, fmt.Sprintf("%%s 用例 %%d：端口没有调用录制的回调 %%s", c.Fn, caseNo, strings.Join(left, ", ")))
			mismatches = append(mismatches, map[string]any{"fn": c.Fn, "case": caseNo, "args": args, "expected": want, "actual": expectedShape(got)})
			continue
		}
		if gotErr != nil {
			fail++
			failures = append(failures, fmt.Sprintf("%%s 用例 %%d：期望 %%s，实际错误 %%s", c.Fn, caseNo, show(want), displayErr(gotErr.Error())))
			mismatches = append(mismatches, map[string]any{"fn": c.Fn, "case": caseNo, "args": args, "expected": want, "actual": map[string]any{"error": gotErr.Error()}})
			continue
		}
		if ok, why := equal(want, expectedShape(got), tol); ok {
			pass++
		} else {
			fail++
			failures = append(failures, fmt.Sprintf("%%s 用例 %%d：%%s", c.Fn, caseNo, why))
			mismatches = append(mismatches, map[string]any{"fn": c.Fn, "case": caseNo, "args": args, "expected": want, "actual": expectedShape(got)})
		}
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Printf("golang-anything diff：%%d/%%d 条用例匹配", pass, pass+fail)
	if fail > 0 {
		fmt.Printf("，%%d 条不同", fail)
	}
	if skip > 0 {
		fmt.Printf("，跳过 %%d 条（opaque）", skip)
	}
	fmt.Println()
	limit := len(failures)
	if limit > 50 {
		limit = 50
	}
	for _, f := range failures[:limit] {
		fmt.Println("  " + f)
	}
	if len(failures) > limit {
		fmt.Printf("  ……还有 %%d 条\n", len(failures)-limit)
	}
	if mismatchPath != "" {
		if f, err := os.Create(mismatchPath); err == nil {
			enc := json.NewEncoder(f)
			for _, m := range mismatches {
				_ = enc.Encode(m)
			}
			_ = f.Close()
		}
	}
	if fail > 0 {
		os.Exit(1)
	}
}

// lastArgsAfter holds the arguments as the port left them; call's defer fills
// it for the effect comparison.
var lastArgsAfter []any

func captureCall(fn string, args []any) (res []any, err error, ok bool, printed string) {
	old := os.Stdout
	r, w, e := os.Pipe()
	if e != nil {
		res, err, ok = call(fn, args)
		return
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		var b strings.Builder
		_, _ = io.Copy(&b, r)
		done <- b.String()
	}()
	res, err, ok = call(fn, args)
	_ = w.Close()
	os.Stdout = old
	printed = <-done
	_ = r.Close()
	return
}

// checkEffects compares a C# case's recorded stdout and post-call arguments.
// Cases without post (other languages and older recordings) are not compared.
func checkEffects(c caseRec, printed string) (bool, string) {
	if !c.Post {
		return true, ""
	}
	want := ""
	if c.Stdout != nil {
		want = *c.Stdout
	}
	if printed != want {
		return false, fmt.Sprintf("stdout：期望 %%q，实际 %%q", want, printed)
	}
	got := make([]any, len(lastArgsAfter))
	for i, v := range lastArgsAfter {
		got[i] = normalize(v)
	}
	// call() pads omitted trailing arguments with nil before calling the port,
	// so compare against the padded list too.
	if len(c.ArgsAfter) > 0 {
		wantAfter := make([]any, len(got))
		for i, v := range c.ArgsAfter {
			if i < len(wantAfter) {
				wantAfter[i] = normalize(v)
			}
		}
		if ok, why := equal(wantAfter, got, 0); !ok {
			return false, "调用后的参数：" + why
		}
		return true, ""
	}
	passed := make([]any, len(got))
	for i, v := range c.Args {
		if i < len(passed) {
			passed[i] = normalize(v)
		}
	}
	if ok, why := equal(passed, got, 0); !ok {
		return false, "调用后的参数变了，但录制没有 args_after：" + why
	}
	return true, ""
}

func call(fn string, args []any) (res []any, err error, ok bool) {
	// A conversion can panic before a parameter's defer is registered; do not
	// let the previous case's arguments stand in for this one.
	lastArgsAfter = nil
	defer func() {
		if r := recover(); r != nil {
			if c, ok := r.(convPanic); ok {
				typ := c.typ
				if typ == "" {
					typ = conversionType
				}
				res, err, ok = nil, fmt.Errorf("%%s: %%s", typ, c.msg), false
			} else {
				res, err, ok = nil, fmt.Errorf("panic：%%v", r), false
			}
		}
	}()
	switch fn {
`, m.GoModule)

	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		required := len(fn.Params)
		for i := len(fn.Params) - 1; i >= 0; i-- {
			p := fn.Params[i]
			if p.HasDefault || p.Type.Kind == model.Optional {
				required = i
				continue
			}
			break
		}
		fmt.Fprintf(&b, "\tcase %q:\n", fn.Name)
		fmt.Fprintf(&b, "\t\tif len(args) < %d || len(args) > %d {\n\t\t\treturn nil, fmt.Errorf(\"期望 %d..%d 个参数，实际 %%d\", len(args)), false\n\t\t}\n", required, len(fn.Params), required, len(fn.Params))
		fmt.Fprintf(&b, "\t\tfor len(args) < %d {\n\t\t\targs = append(args, nil)\n\t\t}\n", len(fn.Params))
		var callArgs, afterArgs []string
		for i, p := range fn.Params {
			name := fmt.Sprintf("a%d", i)
			fmt.Fprintf(&b, "\t\t%s := as[%s](args[%d])\n", name, p.Type.GoType(), i)
			callArgs = append(callArgs, name)
			if handleType(p.Type) {
				// 回调、生成器和类句柄是宿主给出的不透明值；端口不会原地改
				// 它们，重新编码只会得到一个指针形状。
				afterArgs = append(afterArgs, fmt.Sprintf("args[%d]", i))
			} else {
				afterArgs = append(afterArgs, "encode("+name+")")
			}
		}
		// Defer runs even on an early error return: the recording compares the
		// arguments after the call.
		fmt.Fprintf(&b, "\t\tdefer func(){ lastArgsAfter = []any{%s} }()\n", strings.Join(afterArgs, ", "))
		argList := strings.Join(callArgs, ", ")
		if fn.Generator {
			if fn.Fallible {
				fmt.Fprintf(&b, "\t\tnext, e := port.%s(%s)\n", fn.GoName, argList)
				fmt.Fprintf(&b, "\t\tif e != nil {\n\t\t\treturn nil, e, false\n\t\t}\n")
			} else {
				fmt.Fprintf(&b, "\t\tnext := port.%s(%s)\n", fn.GoName, argList)
			}
			b.WriteString("\t\titems := []any{}\n\t\tfor next != nil {\n\t\t\tv, more, err := next()\n\t\t\tif err != nil {\n\t\t\t\treturn nil, err, false\n\t\t\t}\n\t\t\tif !more {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\titems = append(items, encode(v))\n\t\t}\n\t\treturn []any{map[string]any{\"$iter\": items}}, nil, true\n")
			continue
		}
		switch {
		case len(fn.Results) == 0 && fn.Fallible:
			fmt.Fprintf(&b, "\t\te := port.%s(%s)\n", fn.GoName, argList)
			fmt.Fprintf(&b, "\t\tif e != nil {\n\t\t\treturn nil, e, false\n\t\t}\n")
			fmt.Fprintf(&b, "\t\treturn nil, nil, true\n")
		case len(fn.Results) == 0:
			fmt.Fprintf(&b, "\t\tport.%s(%s)\n", fn.GoName, argList)
			fmt.Fprintf(&b, "\t\treturn nil, nil, true\n")
		default:
			var names []string
			for i := range fn.Results {
				names = append(names, fmt.Sprintf("r%d", i))
			}
			lhs := strings.Join(names, ", ")
			if fn.Fallible {
				fmt.Fprintf(&b, "\t\t%s, e := port.%s(%s)\n", lhs, fn.GoName, argList)
				fmt.Fprintf(&b, "\t\tif e != nil {\n\t\t\treturn nil, e, false\n\t\t}\n")
			} else {
				fmt.Fprintf(&b, "\t\t%s := port.%s(%s)\n", lhs, fn.GoName, argList)
			}
			var enc []string
			for _, n := range names {
				enc = append(enc, "encode("+n+")")
			}
			fmt.Fprintf(&b, "\t\treturn []any{%s}, nil, true\n", strings.Join(enc, ", "))
		}
	}
	b.WriteString(`	}
	return nil, fmt.Errorf("未知函数 %q", fn), false
}
`)
	fmt.Fprintf(&b, "\nvar conversionType = %q\nvar redact = %v\nvar errorMessages = %v\n", conversionErrorType(m.Lang), redact, errorMessages)
	return b.String()
}

// handleType 报告参数是否以不透明句柄跨桥。
func handleType(t model.Type) bool {
	switch t.Kind {
	case model.Callback, model.Stream, model.Named:
		return true
	case model.Optional:
		return t.Elem != nil && handleType(*t.Elem)
	}
	return false
}

func conversionErrorType(l model.Lang) string {
	switch l {
	case model.Ts:
		return "Error"
	case model.Python:
		return "TypeError"
	case model.Java:
		return "IllegalArgumentException"
	case model.Csharp:
		return "System.ArgumentException"
	case model.Ruby:
		return "TypeError"
	}
	return "Error"
}

func diffGoMod(m model.Manifest) string {
	return fmt.Sprintf("module golang-anything.local/diff\n\ngo 1.22\n\nrequire %s v0.0.0\n\nreplace %s => ../..\n", m.GoModule, m.GoModule)
}

func portGoMod(m model.Manifest) string {
	return fmt.Sprintf("module %s\n\ngo 1.22\n", m.GoModule)
}
