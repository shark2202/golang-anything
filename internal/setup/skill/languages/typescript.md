# TypeScript and JavaScript to Go

The bridge is a plain Go package: `bridge` writes `port.go` with the same exported names and
types, and `diff` calls it directly. Types come from TS annotations, JSDoc or a sibling `.d.ts`.
`record` runs Node on the original module.

## Constructs

- **Errors**: `throw` becomes a returned `error`, written `fmt.Errorf("TypeError: message")`.
  `diff` compares the text before the first `": "` (the class), and the whole message only with
  `record --messages`.
- **undefined/null**: `T | undefined`, `T | null` and parameters with defaults are `*T` in Go
  (`Optional`); a missing trailing argument arrives as `nil`.
- **Numbers**: TS `number` is `float64`. Bitwise operators truncate to `int32`; write that
  conversion yourself. `NaN`, `±Inf` and `-0` cross as `$num` markers.
- **Strings**: JS indexes UTF-16 code units; Go indexes bytes and `[]rune` indexes code points.
  Use a UTF-16 offset helper for `length`, `slice`, `indexOf` and `substring`.
- **Collections**: `Map`/`Set` and object keys keep insertion order; Go maps do not. Sort before
  output or keep an ordered slice when order is visible.
- **Classes**: instance state crosses as an opaque handle; `bridge` keeps a class whose methods
  cannot be reproduced with the handle protocol.

## Traps

- **Printing numbers**: `${n}` gives `1e+21` and `1e-7`; `strconv.FormatFloat` differs. Record
  cases that reach output and match JS formatting explicitly.
- **Rounding**: `Math.round(-2.5)` is `-2`; Go's `math.Round` gives `-3`.
- **parseInt/sort**: `parseInt("12px")` is 12, and `sort()` without a comparator compares strings
  (`[10,9,1]` → `[1,10,9]`).
- **Regex**: Go's `regexp` is RE2: no lookaround or backreferences. A case-insensitive class
  matches more than JS `/i` without `u`; write `(?i)` carefully or spell out ASCII classes.
- **Date/URL/Intl**: `Date.parse`, `URL` and `Intl` differ at the edges; record the formats the
  data actually holds.
- **Clock/random**: `record --pin-clock` fixes them; a port that reads the clock is kept by
  `bridge` unless the state becomes a parameter.

## Recording

- `record <dir> --from-tests -- npx jest` (or another runner) records the calls the suite makes.
- TS Node cannot run directly: build first and pass `--module dist/x.mjs`, or `--node-arg=--import=tsx`.
