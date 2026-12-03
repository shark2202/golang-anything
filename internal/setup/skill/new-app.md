# A new app in Go

Use this when there is nothing to port and the user wants a new command-line tool. The user's
approved cases stand in for an original: write the spec first, let the user approve its cases,
then implement until `spec check` passes.

## 1. Start from a spec

```sh
golang-anything new <dir> --name <name>
```

It writes `spec/SPEC.md`, a `spec/cases/` folder and a hello case. Read `SPEC.md` with the user
and fill it in: purpose, commands, flags, inputs, outputs, exit codes, errors and what is out of
scope. Do not write product code before the scope is agreed.

## 2. Cases are the contract

Each case is a command line plus the expected exit code, stdout, stderr and files. Add cases for
the flags, defaults, error paths and edge inputs the spec names. Ask the user to approve them:

```sh
golang-anything spec approve <dir>
golang-anything spec approve <dir> --case <name>
```

Approval is the user's decision; do not approve cases on your own. A changed case must be
approved again.

## 3. Implement and check

Write the Go program in the generated layout. Run:

```sh
golang-anything spec check <dir>
```

It replays every approved case and fails on any difference. Fix the program, never the approved
cases. Only the user may add or change a case, and only with a reason.

## 4. Finish

`spec check` passing is the definition of done; report the command, the case count and anything
left out of scope. Run `go test ./...`, `gofmt` and `go vet` before saying it is finished.
