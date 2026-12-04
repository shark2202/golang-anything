---
name: golang-anything
description: Port or migrate TypeScript/JavaScript, Python, Java, Ruby or C# to Go with the golang-anything CLI, from one hot function up to a whole app rewritten as a pure Go app - analyze, bridge one unit at a time, record the original's behavior, port port.go, diff, bench, shadow and gate; enable a unit in place, package it into a host, or lift the whole app to pure Go. Use when asked to rewrite, port or migrate code or an app to Go, to plan such a migration, or to make slow code faster with Go.
---

# Migration to Go with golang-anything

golang-anything gives you ground truth; you write the Go. Port one unit at a time, even when the
goal is the whole app, and call a port done only when `gate` passes.

## The loop

```sh
golang-anything analyze <repo> --json          # units, risks, waves, start_here
golang-anything bridge <repo> <unit> --out <dir>   # go package with port.go stubs
golang-anything record <dir>                   # the original's behavior -> cases.jsonl
# write port.go (keep the generated signatures)
golang-anything build <dir>
golang-anything diff <dir>                     # must be N/N
golang-anything bench <dir>                    # is the port faster as callers call it?
golang-anything shadow <dir>                   # drop-in; original answers, Go compares
golang-anything gate <dir>                     # done means gate passes
```

The original is the source of truth. Fix the port, never the recording.

## 1. Plan, then wait

- Present `start_here`, the wave order, `keep` units and their reasons, and dependencies with
  fit `none`/`unknown`. Ask for the first unit and its end state (`bridge --end-state
  replace|bindings|scaffold`).
- `record` compares what a function returns or throws; every supported language also records
  the arguments after the call and what it wrote to standard output, and `diff` compares both.
  Read the risks at their `file:line` before writing code.
- Run `golang-anything rules <repo>` before porting, and add every correction the user makes
  with `rules --add "<rule>"`.

## 2. Record enough

- If the original has tests: `record <dir> --from-tests -- npx jest` (TS/JS) or `-- pytest`
  (Python). Python without a command falls back to literal pytest calls; TS/JS requires one.
- Add real inputs with `--inputs cases-input.jsonl` when generated ones miss a path.
- Numeric code: only with the user's yes, `--float-tolerance 1e-9` (their number); above 1e-6
  also `--allow-large-tolerance`. Never widen a tolerance to hide a mismatch.
- `record --messages` compares the full error message as well as its type; `--no-messages`
  clears the setting. Use it when callers read messages, and only with the user's yes.
- When the generated inputs cannot reach the domain, `fuzz <dir> --generator "<command>"` takes
  each round's inputs from the command's stdout in `--inputs` format; it gets
  `RUST_ANYTHING_SEED`/`RUST_ANYTHING_CASES` (and the `GOLANG_ANYTHING_*` aliases).
- Do not edit `cases.jsonl`, `recorded-from.json` or a recorded case.

## 3. Port port.go

- Keep the generated signatures: parameters and results map from the original's types; errors
  are returned as `error` (`fmt.Errorf("TypeName: message")`), never panics.
- Before writing a port, read the file for the unit's language: [typescript.md](languages/typescript.md)
  (TS and JS), [python.md](languages/python.md), [java.md](languages/java.md),
  [ruby.md](languages/ruby.md), [csharp.md](languages/csharp.md), [swift.md](languages/swift.md).
- C# is the widest case: public static methods of public classes, `record` needs the .NET SDK,
  omitted optional arguments are written back with their C# default, and public
  records/plain classes cross as JSON objects (`map[string]any`). Its language file has the full
  type map, the `$utf16` rule for lone surrogates and the shape rules. C# supports pure Go ports
  only: `bridge --kind c-shared`, `--batch`, `shadow`, `enable`/`disable`, `package` and held-out
  inputs do not apply.
- Java and C# strings are UTF-16; use `utf16.Encode`/`Decode` where offsets matter. Go's
  `strings.ToLower/Upper` does not do final sigma or `ß -> SS`; use `golang.org/x/text/cases`
  when the original does full Unicode casing.
- Regexes are RE2: no lookaround/backreferences. `\w`, `\b`, `\d` and case-insensitive matching
  treat non-ASCII text differently from JS/Java; add `--inputs` with real text and spell out
  ASCII classes where the original's are ASCII-only.
- No `unsafe`, `import "C"`, `//go:linkname` or `//go:noescape`. A port that starts another
  program or loads a plugin fails `gate` (`spawns`/`runtime`).
- Compute every result. A table copied from `cases.jsonl` fails the literals check.
- Add Go tests for what you reason about, but the recorded cases are the proof.

## 3b. Batch a hot loop

```sh
golang-anything bridge <repo> <unit> --batch fn:param
```

Generates a `<Fn>Batch` type in the package: build it once with the `param` values, then call
`Run(<other args>)` per query on all cores, or `Rank(<other args>, min)` for item indexes best
first. Items and results must be numbers, booleans or strings.

## 4. Prove and ship

- `diff --json`: groups differ; fix the largest group first. `--redact` gives shapes only.
  `trend.stalled` means three edits in a row gained nothing: stop and ask the user.
- A mismatch is a behavior difference. An intended one needs the user's yes and one line per
  case in `known-diffs.jsonl` (`{"fn","args","actual","reason"}`), copied from `diff --json`.
- `bench`: follow the verdict. A port that is slower as callers call it is not shipped silently.
- `shadow`: `GOLANG_ANYTHING_MODE=shadow|new|old`; the public API does not change.
- Not for C#: `enable`/`disable` and `package` need a c-shared host wrapper, which the Go target
  does not generate for C#. Use the pure Go package directly.
- `enable <dir>` switches a gated unit on in place (Python/Java/Node c-shared; Node/TS WASM):
  one marked block or method guard; `disable` restores byte for byte;
  `GOLANG_ANYTHING_MODE=old` or `GOLANG_ANYTHING_UNIT_<NAME>=original` runs the original.
  Ask before editing the user's source.
- `package <dir> --target <host>` installs the c-shared library and Python ctypes, Java JNA or
  Node ffi-napi wrapper (or the WASM module) into a host project and replays the cases.
- The same steps are available as MCP tools (`golang-anything mcp`); if they are not available,
  use the CLI.

## 5. Done means gate passes

```sh
golang-anything gate <dir>
```

fmt (gofmt), vet, build, tests, every recorded case matching, every export present with the
original's signature, no unsafe/cgo, no panic where the original returns an error, no hard-coded
recorded values, no dropped tests, an unedited recording, a size bound, and held-out inputs for
TS/JS (C# and other languages say the check was skipped). A failure carries a `fix`: run that
first.

**Never loosen a verdict to turn it green.** Only the user decides to use
`--accept-known-diffs`, `--accept-smaller-recording`, `--accept-dropped`,
`record --allow-dropped`, a float tolerance, `--ignore-key-order`, or `enable --force`. The
verdict's first line says what was loosened; quote it.

## New app

When there is nothing to port and the user wants a new command-line tool, read
[new-app.md](new-app.md): `golang-anything new <dir>` writes a spec, the user approves its cases
with `spec approve`, and `spec check` decides when the app is done.

## Whole app

Read `whole-app.md` when the user wants the app rewritten. Short form:

```sh
golang-anything analyze <repo> --whole-app --json
golang-anything app record <repo> -- <command>        # or --http -- <command>
golang-anything app front-door <repo>                 # go/app, unported commands fall back
golang-anything app wire <repo> <unit> --command <name>  # one unit at a time; glue stub if needed
golang-anything app replay <repo>                     # must stay 100% while fallback drops
golang-anything app drift <repo>                      # original changed? port regression? new docs examples?
golang-anything app lift <repo>                       # pure Go only when nothing falls back
```

`app record` scans the repository's Markdown and `.sh` for commands that run the original, and
with `--http` the local `curl` examples; `--no-docs` turns that off. `app wire` uses a
`//golang-anything:handle <command>` or `//golang-anything:route GET /path` adapter when present,
otherwise leaves `wired_impl.go` as a scaffold. `app lift` refuses pure Go while any glue or
fallback remains.

## Signals

- If held-out inputs differ but the recording passes, the recording is too narrow: add inputs,
  do not accept the difference.
- If `gate` says the recording is stale, the original changed: record again.
- `selftest` checks that `diff` and `gate` refuse planted wrong ports; it is not part of a port.
- Report what changed, gate/diff/bench numbers, and what is left in the plan; wait for the
  user's go-ahead before the next unit.
