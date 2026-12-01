package gotarget

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"golang-anything/internal/cases"
)

// Offset 是两段文本第一次不同的字符下标与字节下标。
type Offset struct {
	Char int `json:"char"`
	Byte int `json:"byte"`
}

// Context 是差异两侧各保留的几个字符，差异处用 ⟨⟩ 标出。
type Context struct {
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

// At 是第一个差异的位置：通道、JSON 路径、类型，以及文本差异的字符位置。
type At struct {
	Channel      string   `json:"channel"`
	Path         string   `json:"path,omitempty"`
	Kind         string   `json:"kind"`
	Line         int      `json:"line,omitempty"`
	Column       int      `json:"column,omitempty"`
	Offset       *Offset  `json:"offset,omitempty"`
	ExpectedType string   `json:"expectedType,omitempty"`
	ActualType   string   `json:"actualType,omitempty"`
	ExpectedLen  int      `json:"expectedLen,omitempty"`
	ActualLen    int      `json:"actualLen,omitempty"`
	Context      *Context `json:"context,omitempty"`
}

// Label 是 `return $.rest (value)` 形式的简写。
func (a At) Label() string {
	out := a.Channel
	if a.Path != "" {
		out += " " + a.Path
	}
	return fmt.Sprintf("%s (%s)", out, a.Kind)
}

// Mismatch 是一条不同的录制用例：函数、参数、期望结果、端口结果和第一个差异。
type Mismatch struct {
	Fn       string `json:"fn"`
	Case     int    `json:"case,omitempty"`
	Args     []any  `json:"args"`
	Expected any    `json:"expected"`
	Actual   any    `json:"actual"`
	At       *At    `json:"at,omitempty"`
}

// Group 是一类相同差异：同函数、同通道、同路径（去掉下标）、同类型。
type Group struct {
	ID       string   `json:"id"`
	Function string   `json:"fn,omitempty"`
	Channel  string   `json:"channel"`
	Path     string   `json:"path,omitempty"`
	Kind     string   `json:"kind"`
	Cases    int      `json:"cases"`
	Example  Mismatch `json:"example"`
}

// Label 是 `fn: channel $ (kind)` 形式的简写。
func (g Group) Label() string {
	out := ""
	if g.Function != "" {
		out += g.Function + ": "
	}
	out += g.Channel
	if g.Path != "" {
		out += " " + g.Path
	}
	return fmt.Sprintf("%s (%s)", out, g.Kind)
}

const contextChars = 16

func jsonType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

func keyPath(path, key string) string {
	plain := key != ""
	if key != "" && key[0] >= '0' && key[0] <= '9' {
		plain = false
	}
	for _, c := range key {
		if !(c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			plain = false
			break
		}
	}
	if plain {
		return path + "." + key
	}
	return fmt.Sprintf("%s[%q]", path, key)
}

func stringAt(kind, expected, actual string) At {
	char, byteAt := firstDifference(expected, actual)
	before := expected[:byteAt]
	line := strings.Count(before, "\n") + 1
	last := before
	if i := strings.LastIndexByte(before, '\n'); i >= 0 {
		last = before[i+1:]
	}
	column := utf8.RuneCountInString(last) + 1
	return At{
		Kind:        kind,
		Line:        line,
		Column:      column,
		Offset:      &Offset{Char: char, Byte: byteAt},
		ExpectedLen: utf8.RuneCountInString(expected),
		ActualLen:   utf8.RuneCountInString(actual),
		Context:     &Context{Expected: around(expected, char), Actual: around(actual, char)},
	}
}

func firstDifference(expected, actual string) (int, int) {
	i := 0
	for i < len(expected) && i < len(actual) && expected[i] == actual[i] {
		i++
	}
	return utf8.RuneCountInString(expected[:i]), i
}

func around(text string, at int) string {
	chars := []rune(text)
	if at < 0 {
		at = 0
	}
	if at > len(chars) {
		at = len(chars)
	}
	start := at - contextChars
	if start < 0 {
		start = 0
	}
	end := at + 1 + contextChars
	if end > len(chars) {
		end = len(chars)
	}
	var b strings.Builder
	if start > 0 {
		b.WriteString("…")
	}
	b.WriteString(string(chars[start:at]))
	b.WriteString("⟨")
	if at < len(chars) {
		b.WriteRune(chars[at])
	}
	b.WriteString("⟩")
	if at < len(chars) {
		b.WriteString(string(chars[at+1 : end]))
	}
	if end < len(chars) {
		b.WriteString("…")
	}
	return b.String()
}

func errorValue(v any) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	e, present := m["error"]
	return e, present
}

// equalValue 比较两个已解码的 JSON 值。
func equalValue(a, b any) bool {
	return reflect.DeepEqual(a, b)
}

// DiffOutcome 是一单元回放的逐用例结果，供 known-diffs 与差异聚类使用。
type DiffOutcome struct {
	Total      int
	Passed     int
	Failed     int
	Skipped    int
	Accepted   int
	Mismatches []Mismatch
	StaleKnown []KnownDiff
}

func walkMismatch(expected, actual any, path string) *At {
	at := func(kind string) *At {
		return &At{Path: path, Kind: kind, ExpectedType: jsonType(expected), ActualType: jsonType(actual)}
	}
	switch e := expected.(type) {
	case string:
		a, ok := actual.(string)
		if !ok {
			if jsonType(expected) != jsonType(actual) {
				return at("type")
			}
			return at("value")
		}
		if e == a {
			return nil
		}
		out := stringAt("value", e, a)
		out.Path = path
		out.ExpectedType = "string"
		out.ActualType = "string"
		return &out
	case nil:
		if actual == nil {
			return nil
		}
		return at("type")
	case bool:
		a, ok := actual.(bool)
		if !ok {
			return at("type")
		}
		if a == e {
			return nil
		}
		return at("value")
	case map[string]any:
		a, ok := actual.(map[string]any)
		if !ok {
			if jsonType(expected) != jsonType(actual) {
				return at("type")
			}
			return at("value")
		}
		for k, ev := range e {
			av, present := a[k]
			if !present {
				return &At{Path: keyPath(path, k), Kind: "missing key", ExpectedType: jsonType(ev)}
			}
			if found := walkMismatch(ev, av, keyPath(path, k)); found != nil {
				return found
			}
		}
		for k, av := range a {
			if _, present := e[k]; !present {
				return &At{Path: keyPath(path, k), Kind: "extra key", ActualType: jsonType(av)}
			}
		}
		return at("value")
	case []any:
		a, ok := actual.([]any)
		if !ok {
			if jsonType(expected) != jsonType(actual) {
				return at("type")
			}
			return at("value")
		}
		n := len(e)
		if len(a) < n {
			n = len(a)
		}
		for i := 0; i < n; i++ {
			if found := walkMismatch(e[i], a[i], fmt.Sprintf("%s[%d]", path, i)); found != nil {
				return found
			}
		}
		if len(e) != len(a) {
			return &At{Path: path, Kind: "length", ExpectedLen: len(e), ActualLen: len(a), ExpectedType: "array", ActualType: "array"}
		}
		return at("value")
	}
	if equalValue(expected, actual) {
		return nil
	}
	if jsonType(expected) != jsonType(actual) {
		return at("type")
	}
	return at("value")
}

// LocateIn 返回两个 JSON 值第一个不同的位置，路径从 $ 开始。
func LocateIn(expected, actual any) At {
	if found := walkMismatch(expected, actual, "$"); found != nil {
		return *found
	}
	return At{Path: "$", Kind: "value"}
}

// LocateValue 返回一个单元录制结果与端口结果第一个不同的位置：{ok}/{error}
// 两种结果，或类场景的步骤列表。
func LocateValue(expected, actual any) At {
	eArray, eIsArray := expected.([]any)
	aArray, aIsArray := actual.([]any)
	if eIsArray && aIsArray {
		n := len(eArray)
		if len(aArray) < n {
			n = len(aArray)
		}
		step := -1
		for i := 0; i < n; i++ {
			if equalValue(eArray[i], aArray[i]) {
				continue
			}
			_, eErr := errorValue(eArray[i])
			_, aErr := errorValue(aArray[i])
			if eErr && aErr {
				continue
			}
			step = i
			break
		}
		if step < 0 && len(eArray) != len(aArray) {
			return At{Channel: fmt.Sprintf("call %d", n), Kind: "length", ExpectedLen: len(eArray), ActualLen: len(aArray)}
		}
		if step >= 0 {
			at := LocateValue(eArray[step], aArray[step])
			at.Channel = fmt.Sprintf("call %d", step)
			return at
		}
		return At{Channel: "return", Kind: "value"}
	}
	eMap, _ := expected.(map[string]any)
	aMap, _ := actual.(map[string]any)
	eErr, eHasErr := errorValue(expected)
	aErr, aHasErr := errorValue(actual)
	eOK, eHasOK := eMap["ok"]
	aOK, aHasOK := aMap["ok"]
	switch {
	case eHasErr && aHasErr:
		at := LocateIn(eErr, aErr)
		at.Channel = "throw"
		return at
	case eHasOK && aHasOK:
		at := LocateIn(eOK, aOK)
		at.Channel = "return"
		return at
	case eHasErr != aHasErr:
		return At{Channel: "return vs throw", Kind: "type", ExpectedType: sideKind(eHasOK, eHasErr), ActualType: sideKind(aHasOK, aHasErr)}
	}
	at := LocateIn(expected, actual)
	at.Channel = "return"
	return at
}

func sideKind(ok, err bool) string {
	if err {
		return "throw"
	}
	if ok {
		return "return"
	}
	return "value"
}

// Annotate 给每条还没有 at 的差异补上第一个差异的位置。
func Annotate(outcome *DiffOutcome) {
	for i := range outcome.Mismatches {
		if outcome.Mismatches[i].At != nil {
			continue
		}
		at := LocateValue(outcome.Mismatches[i].Expected, outcome.Mismatches[i].Actual)
		outcome.Mismatches[i].At = &at
	}
}

// readMismatches 读取 diff 驱动写出的逐用例差异；第二个返回值表示文件是否存在。
func readMismatches(path string) ([]Mismatch, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var out []Mismatch
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		var entry map[string]any
		dec := json.NewDecoder(strings.NewReader(line))
		dec.UseNumber()
		if err := dec.Decode(&entry); err != nil {
			continue
		}
		fn, _ := entry["fn"].(string)
		args, _ := cases.Normalize(entry["args"]).([]any)
		m := Mismatch{Fn: fn, Args: args, Expected: cases.Normalize(entry["expected"]), Actual: cases.Normalize(entry["actual"])}
		switch n := entry["case"].(type) {
		case json.Number:
			if i, err := n.Int64(); err == nil {
				m.Case = int(i)
			}
		case float64:
			m.Case = int(n)
		}
		out = append(out, m)
	}
	return out, true
}

// RedactMismatches 去掉差异中的参数和结果值，只留下位置、类型和长度。
func RedactMismatches(mismatches []Mismatch) []Mismatch {
	out := make([]Mismatch, len(mismatches))
	copy(out, mismatches)
	for i := range out {
		at := LocateValue(out[i].Expected, out[i].Actual)
		if out[i].At != nil {
			at = *out[i].At
		}
		at.Context = nil
		at.Offset = nil
		out[i].At = &at
		out[i].Args = []any{fmt.Sprintf("<%d args>", len(out[i].Args))}
		out[i].Expected = at.ExpectedType
		out[i].Actual = at.ActualType
	}
	return out
}

func withoutIndices(path string) string {
	var b strings.Builder
	chars := []rune(path)
	for i := 0; i < len(chars); i++ {
		b.WriteRune(chars[i])
		if chars[i] == '[' && i+1 < len(chars) && chars[i+1] >= '0' && chars[i+1] <= '9' {
			for i+1 < len(chars) && chars[i+1] >= '0' && chars[i+1] <= '9' {
				i++
			}
		}
	}
	return b.String()
}

func fnv64(s string) uint64 {
	var hash uint64 = 0xcbf29ce484222325
	for i := 0; i < len(s); i++ {
		hash ^= uint64(s[i])
		hash *= 0x100000001b3
	}
	return hash
}

func groupID(function string, at At, path string) string {
	key := function + "\x00" + at.Channel + "\x00" + path + "\x00" + at.Kind
	return fmt.Sprintf("%016x", fnv64(key))[:8]
}

// GroupMismatches 把相同差异聚合，按用例数从多到少返回。
func GroupMismatches(mismatches []Mismatch) []Group {
	var groups []Group
	index := map[string]int{}
	seen := map[string]map[int]bool{}
	for i, m := range mismatches {
		at := LocateValue(m.Expected, m.Actual)
		if m.At != nil {
			at = *m.At
		}
		path := withoutIndices(at.Path)
		id := groupID(m.Fn, at, path)
		if pos, ok := index[id]; ok {
			if seen[id] == nil {
				seen[id] = map[int]bool{}
			}
			if !seen[id][i] {
				seen[id][i] = true
				groups[pos].Cases++
			}
			continue
		}
		index[id] = len(groups)
		groups = append(groups, Group{ID: id, Function: m.Fn, Channel: at.Channel, Path: path, Kind: at.Kind, Cases: 1, Example: m})
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].Cases > groups[j].Cases })
	return groups
}
