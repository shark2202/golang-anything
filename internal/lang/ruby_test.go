package lang

import (
	"os"
	"testing"

	"golang-anything/internal/model"
)

func TestParseRuby(t *testing.T) {
	src, err := os.ReadFile("../../testdata/ruby/textkit/slug.rb")
	if err != nil {
		t.Fatal(err)
	}
	unit := parseRuby("textkit/slug.rb", src)
	if unit.Lang != model.Ruby || unit.Package != "slug" || unit.Module != "TextKit" {
		t.Fatalf("unit = %+v", unit)
	}
	byName := map[string]model.Func{}
	for _, fn := range unit.Funcs {
		byName[fn.Name] = fn
	}
	slug := byName["slugify"]
	if slug.Receiver != "TextKit" || slug.Kept != "" {
		t.Fatalf("slugify = %+v", slug)
	}
	if len(slug.Params) != 2 || slug.Params[0].Type.String() != "string" || slug.Params[1].Type.String() != "int64" {
		t.Fatalf("params = %+v", slug.Params)
	}
	if len(slug.Results) != 1 || slug.Results[0].String() != "string" {
		t.Fatalf("results = %+v", slug.Results)
	}
	if byName["word_count"].Results[0].String() != "int64" {
		t.Fatalf("word_count = %+v", byName["word_count"])
	}
	if !slug.Fallible || !slug.Static {
		t.Fatalf("fallible/static = %v/%v", slug.Fallible, slug.Static)
	}
}

func TestParseRubyKept(t *testing.T) {
	src := []byte(`module Demo
  module_function

  def plain(a, b)
    a
  end

  def variadic(*args)
    args
  end

  def keyword(a:, b: 1)
    a
  end

  def blocky(&blk)
    blk
  end
end

class Thing
  def instance_method(x)
    x
  end
end
`)
	unit := parseRuby("demo.rb", src)
	byName := map[string]model.Func{}
	for _, fn := range unit.Funcs {
		byName[fn.Name] = fn
	}
	if byName["plain"].Kept != "" {
		t.Fatalf("plain kept = %q", byName["plain"].Kept)
	}
	if byName["variadic"].Kept != "可变参数" {
		t.Fatalf("variadic kept = %q", byName["variadic"].Kept)
	}
	if byName["keyword"].Kept != "关键字参数" {
		t.Fatalf("keyword kept = %q", byName["keyword"].Kept)
	}
	if byName["blocky"].Kept != "块参数" {
		t.Fatalf("blocky kept = %q", byName["blocky"].Kept)
	}
	if byName["instance_method"].Kept != "实例方法" {
		t.Fatalf("instance kept = %q", byName["instance_method"].Kept)
	}
}

func TestParseRubyYard(t *testing.T) {
	src := []byte(`module M
  module_function

  # @param name [String, nil]
  # @param items [Array<Integer>]
  # @return [Hash{String => Integer}]
  def f(name, items)
    {}
  end
end
`)
	unit := parseRuby("m.rb", src)
	fn := unit.Funcs[0]
	if fn.Params[0].Type.String() != "opt[string]" {
		t.Fatalf("name = %s", fn.Params[0].Type)
	}
	if fn.Params[1].Type.String() != "[]int64" {
		t.Fatalf("items = %s", fn.Params[1].Type)
	}
	if fn.Results[0].String() != "map[string]int64" {
		t.Fatalf("ret = %s", fn.Results[0])
	}
}
