package lang

import (
	"os"
	"strings"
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

func TestRubyRiskHeuristics(t *testing.T) {
	src := `def f(x)
  nil
  fail "bad"
  Regexp.new(x)
  Regexp.new("a+")
  x =~ /a(?=b)/
  x.method(:foo)
  x.send(:bar)
  x.define_method(:baz) { |v| v }
  {a: 1, b: 2}
  x[0]
  Thread.new { x }
end
`
	risks := rubyRisks(strings.Split(src, "\n"))
	titles := map[string]bool{}
	for _, r := range risks {
		titles[r.Title] = true
	}
	for _, want := range []string{
		"空引用", "异常", "动态正则", "Go regexp 缺少的正则特性",
		"动态类型", "运行时修改代码", "有序集合顺序", "字符串偏移与切片", "并发",
	} {
		if !titles[want] {
			t.Fatalf("risks missing %q: %+v", want, risks)
		}
	}
}

// 回调按 rust-anything 的节点数：{} block 和 do block 各一，lambda 一，
// `-> { }` 为 lambda+block 两；哈希字面量、while/for 的 do 和 `:do` 不算。
// heredoc、字符串和正则字面量的内容是数据，不产生风险。
func TestRubyCallbacksHeredocsAndLiterals(t *testing.T) {
	src := `def f(items, x, p)
  s = "nil throw try % x[0]"
  t = 'single def nil'
  u = ` + "`echo nil %`" + `
  items.each { process }
  items.map { |v| v * 2 }
  h = { a: 1, b: 2 }
  h2 = {foo: 1}
  g = items.map do
    process
  end
  while x do
    process
  end
  for i in items do
    process
  end
  lam = lambda { |v| v }
  lam2 = ->(v) { v }
  re = /nil|(?<=a)b/
  sql = <<~SQL
    select nil, x[0], 1 % 2
  SQL
  raw = <<-'TXT'
    throw try nil
  TXT
  sym = :do
end
`
	risks := rubyRisks(strings.Split(src, "\n"))
	counts := map[string]int{}
	for _, r := range risks {
		counts[r.Title] += r.Count
	}
	if counts["回调"] != 6 {
		t.Fatalf("callbacks = %d, want 6: %+v", counts["回调"], risks)
	}
	if counts["动态类型"] != 1 {
		t.Fatalf("dynamic typing = %d: %+v", counts["动态类型"], risks)
	}
	if counts["Go regexp 缺少的正则特性"] != 1 {
		t.Fatalf("regex syntax = %d: %+v", counts["Go regexp 缺少的正则特性"], risks)
	}
	for _, title := range []string{"空引用", "除法与取模", "整数宽度与溢出", "字符串偏移与切片", "异常"} {
		if counts[title] != 0 {
			t.Fatalf("%s from a literal/heredoc: %+v", title, risks)
		}
	}
}

// ruby 的 `#{...}` 是代码：双引号/反引号/%Q 里的调用按 rust-anything 的 AST
// 计数；%q 和字符串静态文字不是；插值花括号不是 block；Ruby 插件没有
// clock-and-random，与 rust-anything 一致。
func TestRubyInterpolationIsCode(t *testing.T) {
	src := `def f(x)
  a = "clock #{Regexp.new('(?=a)b')} set(x)"
  b = 'plain Regexp.new(x)'
  c = %Q(percent #{Regexp.new('(?=a)b')} 10 % 3)
  d = %q(plain Regexp.new(x) 10 % 3)
  e = "blocks #{[x].each { |v| v }}"
  y = 10 % 3
  [a, b, c, d, e, y]
end
`
	risks := rubyRisks(strings.Split(src, "\n"))
	counts := map[string]int{}
	for _, r := range risks {
		counts[r.Title] += r.Count
	}
	if counts["动态正则"] != 2 {
		t.Fatalf("dynamic regex = %d, want 2: %+v", counts["动态正则"], risks)
	}
	if counts["除法与取模"] != 1 {
		t.Fatalf("division = %d, want 1: %+v", counts["除法与取模"], risks)
	}
	if counts["回调"] != 1 {
		t.Fatalf("callbacks = %d, want 1: %+v", counts["回调"], risks)
	}
	if counts["时钟与随机数"] != 0 {
		t.Fatalf("clock is not a Ruby risk in rust-anything: %+v", risks)
	}
}

// rust-anything 把每个 def（method/singleton_method 节点）记为 dynamic-typing，
// 而 `.method(:x)` 调用是 reflection。
func TestRubyMethodDefinitionsAreDynamicTyping(t *testing.T) {
	src := `def a; end
def self.b; end
def c?; true; end
x.method(:foo)
`
	risks := rubyRisks(strings.Split(src, "\n"))
	counts := map[string]int{}
	for _, r := range risks {
		counts[r.Title] += r.Count
	}
	if counts["动态类型"] != 3 {
		t.Fatalf("dynamic typing count = %d: %+v", counts["动态类型"], risks)
	}
	if counts["反射与原型"] != 1 {
		t.Fatalf("reflection count = %d: %+v", counts["反射与原型"], risks)
	}
}
