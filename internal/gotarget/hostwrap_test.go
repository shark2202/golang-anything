package gotarget

import (
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func hostTestManifest(lang model.Lang, unit, module, pkg string, funcs []model.Func) model.Manifest {
	dir := "java"
	if lang == model.Ts {
		dir = "ts"
	}
	return model.Manifest{
		Lang:       lang,
		Unit:       unit,
		Module:     module,
		Package:    pkg,
		SourceRoot: filepath.Join("..", "..", "testdata", "sub2", dir),
		Functions:  funcs,
	}
}

// TestJavaJNAWrapperKeepsCallSiteAPI checks the generated Java class has the
// original static signatures, loads the shared library through JNA, and does
// not silently emit methods that stay in Java.
func TestJavaJNAWrapperKeepsCallSiteAPI(t *testing.T) {
	m := hostTestManifest(model.Java,
		"demo/src/main/java/com/example/Numbers.java", "com.example.Numbers", "numbers",
		[]model.Func{
			{Name: "add", GoName: "Add", Static: true,
				Params:  []model.Param{{Name: "a", Type: model.Type{Kind: model.Int32}}, {Name: "b", Type: model.Type{Kind: model.Int32}}},
				Results: []model.Type{{Kind: model.Int32}}, Fallible: true},
			{Name: "concat", GoName: "Concat", Static: true,
				Params:  []model.Param{{Name: "a", Type: model.Type{Kind: model.String}}, {Name: "b", Type: model.Type{Kind: model.String}}},
				Results: []model.Type{{Kind: model.String}}, Fallible: true},
			{Name: "sumList", GoName: "SumList", Static: true,
				Params:  []model.Param{{Name: "xs", Type: model.Type{Kind: model.List, Elem: &model.Type{Kind: model.Int32}}}},
				Results: []model.Type{{Kind: model.Int32}}, Fallible: true},
			{Name: "kept", GoName: "Kept", Static: false, Kept: "非静态方法"},
		})
	files, err := wrapperFiles(m)
	if err != nil {
		t.Fatal(err)
	}
	src, ok := files["wrapper/java/com/example/Numbers.java"]
	if !ok {
		t.Fatalf("缺少 Java wrapper：%v", keys(files))
	}
	for _, want := range []string{
		"package com.example;",
		"public static int add(int a, int b)",
		"public static String concat(String a, String b)",
		"public static int sumList(java.util.List<Integer> xs)",
		"Native.load(path, GaLib.class)",
		"GoCall(byte[] fn, byte[] args)",
		"private static byte[] utf8(String s)",
		"GoFree(Pointer p)",
		`Class.forName("java.lang." + name)`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Java wrapper 缺少 %q", want)
		}
	}
	if strings.Contains(src, " kept(") {
		t.Error("保留在 Java 的方法不应出现在 wrapper")
	}
	if _, ok := files["wrapper/java/GolangAnythingAbiProbe.java"]; !ok {
		t.Error("缺少 JNA ABI 探针")
	}
}

// TestNodeFfiNapiWrapperKeepsCallSiteAPI checks the generated module exports
// the original functions and uses ffi-napi/ref-napi with GoFree.
func TestNodeFfiNapiWrapperKeepsCallSiteAPI(t *testing.T) {
	m := hostTestManifest(model.Ts, "textkit/num.ts", "textkit/num", "num",
		[]model.Func{
			{Name: "add", GoName: "Add", Static: true,
				Params:  []model.Param{{Name: "a", Type: model.Type{Kind: model.Float64}}, {Name: "b", Type: model.Type{Kind: model.Float64}}},
				Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
			{Name: "concat", GoName: "Concat", Static: true,
				Params:  []model.Param{{Name: "a", Type: model.Type{Kind: model.String}}, {Name: "b", Type: model.Type{Kind: model.String}}},
				Results: []model.Type{{Kind: model.String}}, Fallible: true},
			{Name: "scale", GoName: "Scale", Static: true,
				Params: []model.Param{
					{Name: "a", Type: model.Type{Kind: model.Float64}},
					{Name: "factor", Type: model.Type{Kind: model.Float64}, HasDefault: true, Default: "2"},
				},
				Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
		})
	files, err := wrapperFiles(m)
	if err != nil {
		t.Fatal(err)
	}
	src, ok := files["wrapper/node/textkit/num.ts"]
	if !ok {
		t.Fatalf("缺少 Node wrapper：%v", keys(files))
	}
	for _, want := range []string{
		"export function add(a, b)",
		"export function concat(a, b)",
		"export function scale(a, factor = 2)",
		`__gaCall("add", [a, b])`,
		`__gaCall("scale", [a, factor])`,
		"'ffi-napi', '@2060.io/ffi-napi'",
		"'ref-napi', '@2060.io/ref-napi'",
		"GoCall: ['pointer', ['string', 'string']]",
		"GoFree: ['void', ['pointer']]",
		"__gaLib.GoFree(ptr)",
		"export default { add, concat, scale }",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Node wrapper 缺少 %q", want)
		}
	}
	if _, ok := files["wrapper/node/abi_probe.mjs"]; !ok {
		t.Error("缺少 ffi-napi ABI 探针")
	}
}

// TestNodeWrapperPreservesCopyableDefaults 检查自包含的默认表达式被写进
// 宿主 wrapper 的默认参数；依赖原始模块的表达式保持必填并留下原因注释。
func TestNodeWrapperPreservesCopyableDefaults(t *testing.T) {
	m := hostTestManifest(model.Ts, "textkit/defaults.ts", "textkit/defaults", "defaults",
		[]model.Func{
			{Name: "arith", Params: []model.Param{
				{Name: "x", Type: model.Type{Kind: model.Float64}, HasDefault: true, Default: "2*3"},
			}, Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
			{Name: "builtin", Params: []model.Param{
				{Name: "x", Type: model.Type{Kind: model.Float64}, HasDefault: true, Default: "Math.max(1,2)"},
			}, Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
			{Name: "arr", Params: []model.Param{
				{Name: "x", Type: model.Type{Kind: model.List, Elem: &model.Type{Kind: model.Float64}}, HasDefault: true, Default: "[1,2]"},
			}, Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
			{Name: "local", Params: []model.Param{
				{Name: "x", Type: model.Type{Kind: model.Float64}, HasDefault: true},
			}, Results: []model.Type{{Kind: model.Float64}}, Fallible: true},
		})
	files, err := wrapperFiles(m)
	if err != nil {
		t.Fatal(err)
	}
	src := files["wrapper/node/textkit/defaults.ts"]
	if src == "" {
		t.Fatalf("缺少 Node wrapper：%v", keys(files))
	}
	for _, want := range []string{
		"export function arith(x = 2*3)",
		"export function builtin(x = Math.max(1,2))",
		"export function arr(x = [1,2])",
		"export function local(x)",
		"// x defaults to an expression that depends on the original module; pass it explicitly.",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Node wrapper 缺少 %q", want)
		}
	}

	wasm, err := wasmWrapperSource(m, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"export function arith(x = 2*3)",
		"export function local(x)",
	} {
		if !strings.Contains(wasm, want) {
			t.Errorf("WASM wrapper 缺少 %q", want)
		}
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
