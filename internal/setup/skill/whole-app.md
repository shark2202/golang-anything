# Port a whole app to Go

Use this when the user wants the app rewritten in Go, with the original kept only as reference.
The goal is a pure Go front door that needs no fallback; `app lift` decides when that is true.

## 1. Plan

```sh
golang-anything analyze <repo> --whole-app --json
```

It returns entry points, the app's shape (CLI, HTTP server or library), every dependency with a
Go module and fit, pieces in port order (units that import each other together), and numbered
decisions with a recommended answer. **Grill the user on the decisions** (storage, routes,
library or binary, what stays) and wait for answers before working.

## 2. Record what the app does

```sh
golang-anything app record <repo> -- <command>          # CLI
golang-anything app record <repo> --http -- <command>   # HTTP server
```

- CLI: exit code, stdout, stderr and files written per case.
- HTTP: status, headers and body per request; `--ready 'GET /health'` waits for the server.
- Examples: commands the repository's Markdown and `.sh` run, and (with `--http`) local `curl`
  examples, become cases. `--no-docs` turns that off.
- `--fresh` snapshots files each case starts from; `--effects`, `--effect-env`,
  `--effect-response`, `--db-reset` and `--db-dump` keep outbound side effects local.
- `--float-tolerance` and `--float-file` are the same bounded settings as `record`.

## 3. Put a Go front door in front of the original

```sh
golang-anything app front-door <repo>        # go/app: unported commands/requests fall back
golang-anything app replay <repo>            # must stay 100%
```

`app front-door --json` reports the commands and flags inferred from successful cases.
`GOLANG_ANYTHING_FALLBACK_LOG` counts what still runs the original;
`GOLANG_ANYTHING_NO_FALLBACK=1` turns any fallback into a failure.
`golang-anything obligations <repo> --check` inventories the original's exports, commands,
flags, routes, environment variables and error paths and lists what no recorded case exercises.
`app lift` refuses while it is not standing. `obligations fallbacks <journal>...` reads the
journal a front door writes when `GOLANG_ANYTHING_FALLBACK_JOURNAL` is set; `--write` stores the
unexplained entries and `--inputs` turns them into `app record --inputs` lines. waive/attest/bind
are the user's decisions, not yours.

## 4. Move one unit at a time

For each unit, run the unit loop (`analyze` -> `bridge` -> `record` -> port `port.go` ->
`build` -> `diff` -> `gate`), then wire it:

```sh
golang-anything app wire <repo> <unit> --command <name>
# or, for a server:
golang-anything app wire <repo> <unit> --route 'GET /path'
```

A unit that exposes an adapter is called directly:

```go
//golang-anything:handle <command>
func HandleCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int
```

or, for HTTP:

```go
//golang-anything:route GET /path
func HandleRoute(w http.ResponseWriter, r *http.Request)
```

Without an adapter, `app wire` writes `wired_impl.go` as glue and the fallback stays. Write that
glue (or the adapter) so the command/route is answered by Go; run `app replay` after each unit:
it must stay at 100% while `app lift`'s fallback count drops.

## 5. Watch for drift

```sh
golang-anything app drift <repo> --json
```

- `changed`: the original no longer matches the recording.
- `failing`: the Go build no longer matches the recording.
- `new`: documented examples (commands, or local `curl` for HTTP) no case covers;
  `app record` adds them.

A non-empty list exits 1. After an upstream pull, re-record and re-diff before porting further.

## 6. Leave a pure Go app

```sh
golang-anything app lift <repo>
```

`app lift` requires 0 failed cases, a clean strict replay, 0 fallbacks and no scaffold glue; then
it removes the glue/fallback, builds the pure Go binary, replays again and writes `LIFTED`.
If it refuses, read the blockers: they name the units that still fall back or the cases that
differ. Do not loosen the recording or the checks to get a pass.

## Report

Tell the user: units wired, replay and fallback counts, drift findings, gate results, and what
remains in the plan. Wait for their go-ahead before the next unit.
