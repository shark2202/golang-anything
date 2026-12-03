# Python to Go

Types come from annotations; an unhinted parameter with a default takes the default's type,
otherwise `any`. `*args`, `**kwargs`, keyword-only parameters and generators stay in Python.

## Constructs

- **Errors**: `raise` becomes a returned `error`, written `fmt.Errorf("ValueError: message")`.
  `diff` compares the exception type, not the message (both after `record --messages`).
- **None**: `Optional[T]` and `T | None` are `*T`. A parameter whose default is not a literal is
  also optional: `nil` means the caller left it out.
- **Numbers**: Python `int` is unbounded; the Go dialect uses `int64`. Generated cases stay inside
  `int64`. Python `/` returns a float even for ints; Go integer division truncates, so write the
  float division explicitly.
- **Strings**: `len`, indexes and slices count code points: use `[]rune`, never byte offsets.
- **Collections**: `dict` keeps insertion order; Go maps do not. Sort keys before output or keep
  an insertion-ordered slice. Tuples and sets have no Go type in the dialect; those functions stay
  in Python.
- **Classes**: instance state crosses as an opaque handle; classes with fields or inheritance
  that the handle protocol cannot reproduce stay in Python.

## Traps

- **Floor division and modulo**: `-7 // 2` is `-4` and `-7 % 2` is `1`; Go truncates.
- **Rounding**: `round(2.5)` is `2` (half to even); Go's `math.Round` goes away from zero.
- **NaN**: `max(nan, 1)` is `nan`, and comparisons involving NaN are always false.
- **Letters**: `str.isalpha` and `str.isalnum` follow Unicode categories; Go's
  `unicode.IsLetter`/`IsNumber` differ for some marks and numeric characters. Match the rule.
- **Regex**: Go's `regexp` is RE2 and `\w`/`\b`/`\d` are ASCII-only; Python's are Unicode-aware.
- **Clock/random**: `record --pin-clock` fixes them; a function that reads them is marked `kept`
  and callers inherit the reason.
- **numpy/numba**: `record` cannot generate array arguments; keep that code in Python or port a
  caller that takes plain lists.

## Recording

- `record <dir> --from-tests -- pytest` records every call the suite makes to the unit.
- Untyped code: every fourth case passes integral numbers as ints, which exposes a float-only port.
