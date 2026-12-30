---
name: dev-workflow
description: Use when changing roost's Go code, tests, generated references or gates file, or a change that tyto needs too.
---

# Make a change in roost

`CLAUDE.md` holds the rules and the full check list. This is the order to work in and the traps that cost a rerun.

## Work in this order

1. Read the package comment of the package you change; `docs/development.md` lists the packages and the test support.
2. Write the tests, positive and negative, and see each fail on an assertion, not on the build.
3. Implement until they pass.
4. Regenerate what the change moves, by the table under "Generated files" in `docs/development.md`. Read the diff line by
   line, then run the same test without `-update`: a file that changes twice is a bug.
5. Run the checks of `CLAUDE.md`'s "Verify by exit code" on the changed packages and their importers, in both tag sets.

## Where a change reaches

- A flag or setting: its row in the tool's table (`capture`, `internal/record`, `commands` for the sanitizer's), then
  `TestReferences`. Help says `{program}`, `{roost}` and `{env}`, never a program's name, for tyto has the same
  commands.
- What `roost gaps` finds or proposes: `characterize`, `docs/guides/author.md`, and tyto's `internal/command/e2e`, which tries
  it with a node started.
- A key of a roost's file: the struct, its check, its row in `docs/reference/roost.md`, the schemas, and the test roost in
  `testing/roost`.
- A member of a capture or a report: the format's page in `docs/reference/`. Old files must still be read.
- An exported name, a format or a message: tyto. Its tests are not run here, so run them as below.

## With tyto

tyto imports this module by its release. To try a change against tyto before there is one, join the two checkouts in a
workspace outside both:

```
mkdir <scratch>/ws && cd <scratch>/ws && go work init <roost checkout> <tyto checkout>
export GOWORK=<scratch>/ws/go.work
cd <tyto checkout> && go build ./... && go vet -tags testhooks ./... && go test -tags testhooks <the packages it reaches>
```

`scripts/check-tyto.sh <tyto checkout>` does all of that by itself. `scripts/check-parliament.sh` tries the other project that
uses roost, on its source.

Commit neither the `go.work` nor a `replace`. tyto's release tests (`release_test.go`) and `TestGoIPMI` build without the
workspace, so they need the release. Land the change here first; tyto takes it with the release that has it.

## Gate cases and flakes

- `testing/gates.txt` lists the case ids, such as `T-CAP-042`, that name subtests. The next free number in a suite:
  `git grep -ohE 'T-CAP-[0-9]+' -- testing/gates.txt '*.go' | sort -t- -k3n -u | tail -1`. After an edit, `make gate`.
- Time comes from libhootl's `clock`. In tests use `clock.NewDriven(epoch)`, and `BlockUntil` before `Advance`: advancing first
  is the classic flake. Fix a flake, and prove the fix with `-count=500 -run '^TestName$'`.
- Keep `TMPDIR` short: some tests open a unix socket under `t.TempDir()`.
