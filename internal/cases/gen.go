package cases

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"strings"

	"golang-anything/internal/model"
)

// DefaultMax 是单个函数生成用例数的上限。
const DefaultMax = 150

// Call 是一次生成的调用。
type Call struct {
	Fn     string
	Args   []any
	Kwargs map[string]any
}

// Generate 按参数类型生成确定性边界用例：一个基础用例、每次只变
// 一个参数、只传必选参数的调用，以及少量全组合。
func Generate(funcs []model.Func, max int) []Call {
	if max <= 0 {
		max = DefaultMax
	}
	var out []Call
	for _, fn := range funcs {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		// 回调参数需要一个宿主函数，无法从类型生成；生成器的迭代次数
		// 也无法从参数边界推断（n 可能是 9e18），物化会挂住录制。
		// 这两类函数都必须用 --inputs 提供用例。
		if hasCallbackParam(fn) || fn.Generator {
			continue
		}
		corpus := make([][]any, len(fn.Params))
		for i, p := range fn.Params {
			corpus[i] = values(p.Type)
		}
		seen := map[string]bool{}
		start := len(out)
		add := func(args []any) {
			// --count 是每个函数的用例数（rust-anything 同义）；按全局总数截断会让
			// 参数多的前一个函数吃掉全部预算，后面的函数一条也录不到。
			if len(out)-start >= max {
				return
			}
			key := argsKey(args)
			if seen[key] {
				return
			}
			seen[key] = true
			out = append(out, Call{Fn: fn.Name, Args: args})
		}

		base := make([]any, len(fn.Params))
		for i := range corpus {
			base[i] = corpus[i][0]
		}
		add(base)

		// 只传必选参数。
		lastRequired := -1
		for i, p := range fn.Params {
			if !p.HasDefault {
				lastRequired = i
			}
		}
		if lastRequired+1 < len(base) {
			add(append([]any(nil), base[:lastRequired+1]...))
		}

		// 每次只变一个参数。
		for i := range corpus {
			for _, v := range corpus[i][1:] {
				args := append([]any(nil), base...)
				args[i] = v
				add(args)
			}
		}

		// 少量全组合。
		longest := 0
		for _, c := range corpus {
			if len(c) > longest {
				longest = len(c)
			}
		}
		for k := 1; k < longest; k++ {
			args := make([]any, len(corpus))
			for i, c := range corpus {
				args[i] = c[k%len(c)]
			}
			add(args)
		}
	}
	return out
}

func argsKey(args []any) string {
	b, err := json.Marshal(Encode(args))
	if err != nil {
		return fmt.Sprint(args)
	}
	return string(b)
}

func values(t model.Type) []any {
	switch t.Kind {
	case model.String:
		// 与 rust-anything 的 STRINGS 语料对齐：空串、大小写、空白、非 ASCII、星形
		// 平面、组合字符，以及 ß/İ/希腊词尾 sigma 这些会让简单大小写映射出错的
		// 输入。Go 扩展的数字/日期形状留在后面，锁住 Number/日期语义。
		return []any{"", "a", "ab", "abc", "hello", "hello world", "Hello World", "HELLO",
			"  padded  ", "a.b.c", "ns:key.path", "a:b:c", ":", ".leading", "trailing.",
			"a..b", "src/a/b.ts", "./x/**/*.json", "key_name-1", "{name} has {count} items",
			"line1\nline2", "tab\tseparated", "ünïcödé", "straße", "İstanbul", "ΣΊΣΥΦΟΣ",
			"日本語のテキスト", "emoji 👍🏽 mix", "😀", "a😀b😀c", "é", "\uFEFFbom",
			"héllo", "日本語", "\t\n", "-0", "A1b2", "Hello, World!", "abcdefghij",
			"  two  spaces  ", "0", "-1", "42", "3.14", "00123", "1e3", "2024-01-01"}
	case model.Int, model.Int64:
		return []any{int64(0), int64(1), int64(-1), int64(2), int64(-2), int64(42), int64(-42), int64(127), int64(128), int64(-128), int64(2147483647), int64(-2147483648), int64(9223372036854775807)}
	case model.Int32:
		return []any{int32(0), int32(1), int32(-1), int32(2), int32(-2), int32(42), int32(-42), int32(127), int32(128), int32(-128), int32(math.MaxInt32), int32(math.MinInt32)}
	case model.Float64:
		return []any{0.0, math.Copysign(0, -1), 1.0, -1.0, 0.5, -0.5, 1e308, -1e308, math.NaN(), math.Inf(1), math.Inf(-1)}
	case model.Float32:
		return []any{float32(0), float32(1), float32(-1), float32(0.5), float32(-0.5), float32(math.Inf(1)), float32(math.Inf(-1))}
	case model.Bool:
		return []any{true, false}
	case model.Bytes:
		return []any{[]byte{}, []byte("abc"), []byte{0, 1, 255}}
	case model.List:
		e := values(elemType(t))
		out := []any{[]any{}}
		if len(e) > 0 {
			out = append(out, []any{e[0]})
		}
		if len(e) > 1 {
			out = append(out, []any{e[0], e[1]})
		}
		return out
	case model.Map:
		e := values(elemType(t))
		out := []any{map[string]any{}}
		if len(e) > 0 {
			out = append(out, map[string]any{"a": e[0]})
		}
		if len(e) > 1 {
			out = append(out, map[string]any{"a": e[0], "b": e[1]})
		}
		return out
	case model.Optional:
		out := []any{nil}
		return append(out, values(elemType(t))...)
	}
	return []any{"x", int64(1), 1.5, true, nil, []any{"x"}, map[string]any{"k": "v"}}
}

func elemType(t model.Type) model.Type {
	if t.Elem == nil {
		return model.Type{Kind: model.Any}
	}
	return *t.Elem
}

// hasCallbackParam 报告函数是否有回调参数（含 Optional/容器内的回调）。
func hasCallbackParam(fn model.Func) bool {
	for _, p := range fn.Params {
		if containsCallback(p.Type) {
			return true
		}
	}
	return false
}

func containsCallback(t model.Type) bool {
	switch t.Kind {
	case model.Callback:
		return true
	case model.Optional:
		return containsCallback(elemType(t))
	case model.List:
		return containsCallback(elemType(t))
	case model.Map:
		return containsCallback(elemType(t))
	}
	return false
}

// WriteCalls 每行写一个 {"fn": name, "args": [...]} 对象。
func WriteCalls(w io.Writer, calls []Call) error {
	bw := bufio.NewWriter(w)
	for _, c := range calls {
		entry := map[string]any{"fn": c.Fn, "args": Encode(c.Args)}
		if len(c.Kwargs) > 0 {
			entry["kwargs"] = Encode(c.Kwargs)
		}
		line, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		if _, err := bw.Write(append(line, '\n')); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// Trace 是录制时一次宿主回调的调用记录。Go 回放用它在没有宿主时
// 依次回答端口发起的回调。
type Trace struct {
	Args []any   `json:"args"`
	OK   any     `json:"ok,omitempty"`
	Err  *string `json:"err,omitempty"`
}

// Recorded 是 record 写出的 cases.jsonl 中的一行。
type Recorded struct {
	Fn        string             `json:"fn"`
	Args      []any              `json:"args"`
	Kwargs    map[string]any     `json:"kwargs,omitempty"`
	OK        json.RawMessage    `json:"ok"`
	Err       *string            `json:"err,omitempty"`
	Callbacks map[string][]Trace `json:"callbacks,omitempty"`
	// Post marks a case whose driver observed the call's effects: stdout and
	// the arguments after the call. diff compares both when it is set.
	Post      bool    `json:"post,omitempty"`
	ArgsAfter []any   `json:"args_after,omitempty"`
	Stdout    *string `json:"stdout,omitempty"`
}

// HasOK 表示该用例是否记录了结果。
func (r Recorded) HasOK() bool { return len(r.OK) > 0 }

// Result 解码录制结果，并规范化标记。
func (r Recorded) Result() any {
	var v any
	dec := json.NewDecoder(bytes.NewReader(r.OK))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return Opaque{S: string(r.OK)}
	}
	return Normalize(v)
}

// ReadRecorded 读取 cases.jsonl。无法解码的用例直接报错，绝不跳过。
func ReadRecorded(r io.Reader) ([]Recorded, error) {
	var out []Recorded
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	n := 0
	for sc.Scan() {
		n++
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec Recorded
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.UseNumber()
		if err := dec.Decode(&rec); err != nil {
			return nil, fmt.Errorf("cases.jsonl 第 %d 行：%w", n, err)
		}
		out = append(out, rec)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ReadCalls 读取 --inputs 的 JSONL：每行 {"fn": name, "args": [...]}。
func ReadCalls(path string) ([]Call, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Call
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	line := 0
	for sc.Scan() {
		line++
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue
		}
		var rec struct {
			Fn     string         `json:"fn"`
			Args   []any          `json:"args"`
			Kwargs map[string]any `json:"kwargs"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&rec); err != nil {
			return nil, fmt.Errorf("%s 第 %d 行：%w", path, line, err)
		}
		if rec.Fn == "" {
			return nil, fmt.Errorf("%s 第 %d 行：缺少 fn", path, line)
		}
		args := make([]any, len(rec.Args))
		for i, a := range rec.Args {
			args[i] = Normalize(a)
		}
		var kwargs map[string]any
		if len(rec.Kwargs) > 0 {
			kwargs = map[string]any{}
			for k, v := range rec.Kwargs {
				kwargs[k] = Normalize(v)
			}
		}
		out = append(out, Call{Fn: rec.Fn, Args: args, Kwargs: kwargs})
	}
	return out, sc.Err()
}

// GenerateFresh 用种子生成新的随机输入，供 fuzz 发现录制遗漏。
func GenerateFresh(funcs []model.Func, count int, rng *rand.Rand) []Call {
	var out []Call
	for _, fn := range funcs {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		for i := 0; i < count; i++ {
			args := make([]any, len(fn.Params))
			for j, p := range fn.Params {
				args[j] = randomValue(p.Type, rng)
			}
			out = append(out, Call{Fn: fn.Name, Args: args})
		}
	}
	return out
}

var fuzzStrings = []string{
	"", "a", "abc", "héllo", "日本語", "😀", " padded ", "a-b", "A1b2",
	"fuzz", "İstanbul", "ß", "line1\nline2", "-0", "zz", "Hello, World!",
}

var fuzzAlphabet = []rune("abcxyzABC019 -_.\t\né日😀")

func randomString(rng *rand.Rand) string {
	if rng.Intn(4) == 0 {
		return fuzzStrings[rng.Intn(len(fuzzStrings))]
	}
	n := rng.Intn(13)
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteRune(fuzzAlphabet[rng.Intn(len(fuzzAlphabet))])
	}
	return b.String()
}

func randomInt(rng *rand.Rand) int64 {
	edges := []int64{0, 1, -1, 2, -2, 42, -42, 127, 128, -128, 2147483647, -2147483648}
	if rng.Intn(3) == 0 {
		return edges[rng.Intn(len(edges))]
	}
	return int64(rng.Intn(2001) - 1000)
}

func randomFloat(rng *rand.Rand) float64 {
	edges := []float64{0, math.Copysign(0, -1), 1, -1, 0.5, -0.5, 1e308, -1e308, math.NaN(), math.Inf(1), math.Inf(-1)}
	if rng.Intn(3) == 0 {
		return edges[rng.Intn(len(edges))]
	}
	return rng.Float64()*200 - 100
}

func randomValue(t model.Type, rng *rand.Rand) any {
	switch t.Kind {
	case model.String:
		return randomString(rng)
	case model.Int, model.Int64:
		return randomInt(rng)
	case model.Int32:
		return int32(randomInt(rng))
	case model.Float64:
		return randomFloat(rng)
	case model.Float32:
		return float32(randomFloat(rng))
	case model.Bool:
		return rng.Intn(2) == 0
	case model.Bytes:
		n := rng.Intn(9)
		b := make([]byte, n)
		rng.Read(b)
		return b
	case model.List:
		n := rng.Intn(4)
		items := make([]any, n)
		for i := range items {
			items[i] = randomValue(elemType(t), rng)
		}
		return items
	case model.Map:
		n := rng.Intn(3)
		m := map[string]any{}
		keys := []string{"a", "b", ""}
		for i := 0; i < n; i++ {
			m[keys[i]] = randomValue(elemType(t), rng)
		}
		return m
	case model.Optional:
		if rng.Intn(4) == 0 {
			return nil
		}
		return randomValue(elemType(t), rng)
	}
	switch rng.Intn(7) {
	case 0:
		return randomString(rng)
	case 1:
		return randomInt(rng)
	case 2:
		return randomFloat(rng)
	case 3:
		return rng.Intn(2) == 0
	case 4:
		return nil
	case 5:
		return []any{randomString(rng)}
	default:
		return map[string]any{"k": randomString(rng)}
	}
}
