package cases

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand"
	"reflect"
	"testing"

	"golang-anything/internal/model"
)

func TestMarkersRoundTrip(t *testing.T) {
	values := []any{
		math.NaN(),
		math.Inf(1),
		math.Inf(-1),
		math.Copysign(0, -1),
		1.5,
		"x",
		true,
		[]byte("abc"),
		[]any{int64(1), "a"},
		map[string]any{"k": int64(2)},
	}
	for _, v := range values {
		encoded := Encode(v)
		raw, err := json.Marshal(encoded)
		if err != nil {
			t.Fatalf("marshal %v: %v", v, err)
		}
		var decoded any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&decoded); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
		back := Normalize(decoded)
		ok, why := Equal(v, back, 0)
		if !ok {
			t.Errorf("%v round trip: %s", v, why)
		}
	}
}

func TestOpaque(t *testing.T) {
	if ok, _ := Equal(Opaque{S: "set()"}, Opaque{S: "set()"}, 0); !ok {
		t.Fatal("identical opaque values should match")
	}
	if ok, _ := Equal(Opaque{S: "set()"}, Opaque{S: "set(1)"}, 0); ok {
		t.Fatal("different opaque values should differ")
	}
}

func TestWildcard(t *testing.T) {
	if ok, _ := Equal(Wildcard{}, "anything", 0); !ok {
		t.Fatal("wildcard should match")
	}
}

func TestEqualNumbers(t *testing.T) {
	if ok, _ := Equal(1.0, 1.0000000001, 1e-9); !ok {
		t.Fatal("within tolerance should match")
	}
	if ok, _ := Equal(1.0, 1.1, 1e-9); ok {
		t.Fatal("outside tolerance should differ")
	}
	if ok, _ := Equal(math.NaN(), math.NaN(), 0); !ok {
		t.Fatal("NaN should match NaN")
	}
	if ok, _ := Equal(int64(3), 3.0, 0); !ok {
		t.Fatal("int and float should compare by value")
	}
	if ok, _ := Equal(int64(3), "3", 0); ok {
		t.Fatal("int and string should differ")
	}
}

func TestEqualContainers(t *testing.T) {
	want := []any{int64(1), map[string]any{"a": "b"}}
	got := []any{int64(1), map[string]any{"a": "b"}}
	if ok, why := Equal(want, got, 0); !ok {
		t.Fatalf("containers differ: %s", why)
	}
	if ok, _ := Equal([]any{int64(1)}, []any{int64(1), int64(2)}, 0); ok {
		t.Fatal("different lengths should differ")
	}
	if ok, _ := Equal(map[string]any{"a": int64(1)}, map[string]any{"b": int64(1)}, 0); ok {
		t.Fatal("different keys should differ")
	}
}

func TestGenerate(t *testing.T) {
	fn := model.Func{
		Name: "f", GoName: "F",
		Params: []model.Param{
			{Name: "s", Type: model.Type{Kind: model.String}},
			{Name: "n", Type: model.Type{Kind: model.Int}, HasDefault: true},
		},
		Results:  []model.Type{{Kind: model.String}},
		Fallible: true,
	}
	calls := Generate([]model.Func{fn}, 0)
	if len(calls) < 10 {
		t.Fatalf("generated %d cases", len(calls))
	}
	seen := map[string]bool{}
	for _, c := range calls {
		key, _ := json.Marshal(Encode(c.Args))
		if seen[string(key)] {
			t.Fatalf("duplicate case %s", key)
		}
		seen[string(key)] = true
	}
	// 只传必选参数的用例会省略默认值。
	foundShort := false
	for _, c := range calls {
		if len(c.Args) == 1 {
			foundShort = true
		}
	}
	if !foundShort {
		t.Fatal("expected a call without the default parameter")
	}
}

func TestGenerateSkipsKept(t *testing.T) {
	fn := model.Func{Name: "f", GoName: "F", Kept: "异步函数"}
	if calls := Generate([]model.Func{fn}, 0); len(calls) != 0 {
		t.Fatalf("kept function generated %d cases", len(calls))
	}
}

func TestWriteReadCalls(t *testing.T) {
	calls := []Call{{Fn: "f", Args: []any{math.NaN(), "-0", int64(1)}}}
	var buf bytes.Buffer
	if err := WriteCalls(&buf, calls); err != nil {
		t.Fatal(err)
	}
	recs, err := ReadRecorded(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Fn != "f" {
		t.Fatalf("recs = %+v", recs)
	}
	args := recs[0].Args
	if len(args) != 3 {
		t.Fatalf("args = %+v", args)
	}
	if got := Normalize(args[0]); !reflect.ValueOf(got).IsValid() {
		t.Fatal("normalize")
	}
	if f, ok := Normalize(args[0]).(float64); !ok || !math.IsNaN(f) {
		t.Fatalf("NaN arg = %#v", Normalize(args[0]))
	}
}

func TestGenerateFreshDeterministic(t *testing.T) {
	fn := model.Func{
		Name: "f", GoName: "F",
		Params: []model.Param{
			{Name: "s", Type: model.Type{Kind: model.String}},
			{Name: "n", Type: model.Type{Kind: model.Int}},
			{Name: "xs", Type: model.Type{Kind: model.List, Elem: &model.Type{Kind: model.String}}},
		},
		Results: []model.Type{{Kind: model.String}},
	}
	a := GenerateFresh([]model.Func{fn}, 20, rand.New(rand.NewSource(7)))
	b := GenerateFresh([]model.Func{fn}, 20, rand.New(rand.NewSource(7)))
	if len(a) != 20 {
		t.Fatalf("cases = %d", len(a))
	}
	ja, _ := json.Marshal(Encode(a))
	jb, _ := json.Marshal(Encode(b))
	if string(ja) != string(jb) {
		t.Fatal("same seed produced different cases")
	}
}
