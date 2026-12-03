# Ruby to Go

The adapter reads `module_function`/`def` exports. Types come from YARD tags; an untagged
parameter takes its default's type, otherwise `any`. `*args`, `**options`, blocks and methods
that `yield` stay in Ruby.

## Constructs

- **Errors**: `raise` becomes a returned `error`, written `fmt.Errorf("ArgumentError: message")`.
  `diff` compares the exception class.
- **nil**: `[String, nil]` is `*string`. An out-of-range index returns `nil` instead of failing;
  the next call on it raises `NoMethodError` — port that raise, never a panic.
- **Numbers**: Ruby `Integer` is unbounded; the Go dialect uses `int64`. Integer `/` and `%` floor
  (`-7 / 2` is `-4`, `-7 % 2` is `1`); Go truncates.
- **Strings/symbols**: a symbol is a string in the port type. Ruby indexes by character; use
  `[]rune` for offsets.
- **Collections**: `Hash` keeps insertion order; Go maps do not. A hash with non-string keys stays
  in Ruby.
- **Dynamic values**: methods built on `to_s`/`inspect`, `method_missing`, `define_method` and
  reopened core classes have no Go form; keep them in Ruby.

## Traps

- **Float printing**: `Float#to_s` switches to exponent form from 1e15 (`1e15.to_s` is
  `"1.0e+15"`); Go's `strconv.FormatFloat` differs.
- **Array#sum**: Ruby uses compensated summation and starts from integer zero, so `[-0.0].sum` is
  `0.0`.
- **Case mapping**: `downcase` lowers each character alone (`ΣΑΣ` → `σασ`); `strings.ToLower`
  applies the final-sigma rule. Use `golang.org/x/text/cases` when matching Go's full Unicode
  behavior, and record the inputs that distinguish them.
- **Regex**: Ruby's Onigmo and Go's RE2 differ (`\h`, lookaround, backreferences). Keep regex-heavy
  methods in Ruby unless the pattern is simple.
- **Clock/random**: `record` does not pin Ruby's clock; a function that reads it is marked `kept`.

## Recording

- `record <dir> --ruby PATH` runs the original with `ruby`; the driver invokes the exported
  module functions by name.
