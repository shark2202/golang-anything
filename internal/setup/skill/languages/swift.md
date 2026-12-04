# Swift to Go

A unit is the top-level functions of a Swift file (methods, extensions and nested declarations
stay in Swift). `record` generates a driver for the exported signatures, compiles it with
`swiftc`, and runs each case in its own process: a trap stops only that case.

## Constructs

- **Errors**: `throw` becomes a Go `error`. `diff` compares the error type (the text before
  `": "`), not the message, unless recorded with `record --messages`.
- **Traps**: an `Int` overflow, a failed `!` or a `fatalError` stops the Swift process. The
  driver records it as `trap: ...`; a port that returns an error whose type is `trap` matches it.
- **Types**: `String`, integer types, `Double`/`Float`, `Bool`, optional, arrays and
  `[String: T]` cross; `Set`, `Character`, `Substring`, `Decimal`, `Date`, `URL`, `Data`, `Any`,
  closures, `inout`, generics, `async` and custom types stay in Swift with the reason.
- **Numbers**: `Int` is 64-bit; a Go `int64` port must return the `trap` error where the
  original would overflow. `Double`/`Float` are `float64`/`float32`.
- **Strings**: Swift `String` counts grapheme clusters, Go counts bytes/runes. Use
  `range(of:)`/`count` only after recording inputs that reach combining characters.
- **Defaults**: functions with default arguments are kept in Swift today; pass all arguments or
  keep the function.

## Limits

- No effects comparison, bench, profile, coverage, c-shared host wrapper or held-out inputs for
  Swift yet.
- The driver compiles all `.swift` files under the unit directory; SwiftPM package imports must
  resolve with `swiftc` (system modules only in the current fixture).

## Recording

- `record <dir> --swiftc PATH` (or put `swiftc` on PATH). Compilation happens once per recording.
