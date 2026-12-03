# Java to Go

Only `public static` methods of the public class cross; instance methods, overloads, custom
enums/classes, `char`, `Object`, unordered sets, `BigInteger`/`BigDecimal`, functional
interfaces, streams and generic/variadic methods stay in Java. A method that reads the clock, the
default locale, a singleton or a non-final static field is kept, and so are its callers.

## Constructs

- **Errors**: `throw` becomes a returned `error`, written
  `fmt.Errorf("IllegalArgumentException: message")`. `diff` compares the simple exception name.
- **null**: `Optional<T>` is `*T`; a boxed `Integer` is not optional.
- **Numbers**: `int`/`short`/`byte` are `int32`, `long` is `int64`, `float` is `float32`,
  `double` is `float64`. Java wraps at the declared width; Go does too, but write the width
  explicitly. Integer division by zero throws `ArithmeticException`; return that error.
- **Strings**: Java indexes UTF-16 code units (`charAt`, `substring`, `length`); use
  `utf16.Encode`/`Decode` for offsets. A lone surrogate cannot be a Go string.
- **Collections**: `HashMap`/`HashSet` iterate in hash order; Go's map order is random. Sort
  before output. `List<T>` is `[]T`, `Map<String,T>` is `map[string]T`.
- **Enums**: custom enums cross as string values with `EnumRef`; an enum type with methods or
  fields is kept.

## Traps

- **Rounding**: `Math.round(-2.5)` is `-2` (half up); Go's `math.Round` gives `-3`.
- **Digits/letters**: `Integer.parseInt` accepts any Unicode decimal digit; Go's `strconv.Atoi`
  is ASCII-only. `Character.isLetterOrDigit` works per UTF-16 unit; `unicode.IsLetter` per rune.
- **Whitespace/regex**: Java `\s` and `\w` are ASCII-only; Go's are too, but `strings.Fields`
  splits Unicode space. Write the class explicitly.
- **Locale**: `toLowerCase()` without a `Locale` follows the default locale; `bridge` keeps such
  methods. If the state becomes a parameter, freeze the locale explicitly.
- **JIT**: a leaf Java method takes nanoseconds; a small port may be slower. Port it with its
  callers or batch it.

## Recording

- `record <dir> --java PATH --javac PATH` compiles the source root plus the driver with `javac`
  and invokes methods by reflection.
- A JVM can print `[warning][perf,memops]` on a busy machine; the driver runs with
  `-XX:-UsePerfData`.
