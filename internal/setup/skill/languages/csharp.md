# C# to Go

A unit is the public static methods of public classes. `record` compiles the unit's project into
a temporary console driver and calls the methods by reflection, so the .NET SDK is needed
(`--dotnet PATH` when it is not on PATH). `bridge --kind c-shared` also generates
`wrapper/csharp/GolangAnything.cs`, keeping the original classes and static methods under
`<namespace>.Rust` and calling the Go library through P/Invoke (set `GOLANG_ANYTHING_LIB` or put
the library next to the program). `--batch`, `shadow`, `enable`/`disable`, `package` and held-out
inputs do not apply.

## Constructs

- **Errors**: return .NET's full type name, e.g.
  `fmt.Errorf("System.ArgumentException: message")`; nested types use `+`
  (`System.ArgumentException`, `Acme.Outer+Boom`). `diff` compares the type, not the message.
- **null**: `int?` is `*int32`; a null record/class argument is a Go `map[string]any` whose fields
  the port reads with zero defaults, as C# does after JSON deserialization.
- **Numbers**: `int`/`short`/`byte` are `int32`, `uint`/`long` are `int64`, `float` is `float32`,
  `double` is `float64`. C# wraps at the declared width; Go does too. Integer division by zero
  throws `System.DivideByZeroException`; return that error, never panic.
- **Strings**: C# indexes UTF-16 code units (`Length`, `Substring`, `IndexOf`); use
  `utf16.Encode`/`Decode`. A lone surrogate is recorded as `{"$utf16":[units]}`; a Go string cannot
  hold it, so `diff` reports the difference and known-diffs is the accepted way out.
- **Collections**: `List<T>` is `[]T`, `Dictionary<string,T>` is `map[string]T`. `Dictionary` and
  `HashSet` iterate in hash order; sort before output. LINQ is lazy: port the materialized result.
- **Records/classes**: a public record or plain class crosses as a JSON object
  (`map[string]any`) when it has no base list, no constructor with arguments, only automatic
  get/set properties and no public fields; write the port against the JSON field names. A type
  that fails these rules, a recursive type or a duplicate declaration stays in C#.
- **Defaults**: the driver writes omitted trailing arguments back with their C# default, so the
  Go port receives the values the original used.
- **Effects**: the recording carries `post` and compares `stdout` and the arguments after the
  call. A port that prints nothing where the original printed, or leaves a map/record unchanged
  where the original mutated it, fails `diff`.

## Traps

- **Rounding**: `Math.Round(2.5)` is `2` (half to even); Go's `math.Round` goes away from zero.
  `(int)2.7` truncates.
- **Culture**: `ToString()` and interpolation format with the current culture; record on the
  culture the app runs with. These functions are kept when they read the default culture.
- **Casing**: `ToLowerInvariant` leaves `İ` alone, and `OrdinalIgnoreCase` never folds `ı`/`ſ` to
  ASCII; fold per character as .NET does.
- **Regex**: Go's `regexp` is RE2; `System.Text.RegularExpressions` supports constructs Go does
  not. Record the patterns and keep the complex ones in C#.
- **`GetHashCode`** differs between processes: a result built from it cannot be recorded.

## Recording

- `record <dir>` (or `--dotnet PATH`) builds the unit's project directory and calls each method
  with generated and `--inputs` cases; optional arguments are written back with defaults.
- `bench` uses the same driver; small methods are often slower than .NET, as the call crosses a
  process boundary.
