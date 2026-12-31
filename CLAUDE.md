# roost

roost captures what a server's BMC answers, records what a client asks of one, sanitizes both, and makes and checks roosts:
directories of characterization data that a simulator serves nodes from. The simulator is
[tyto](https://github.com/sineferro/tyto), which imports this module; this module never imports it. Module
`github.com/sineferro/roost`, Go 1.27, unix only (Linux, macOS, the BSDs). Windows is out of scope and settled: no Windows
code paths, shims, CI, install notes or review findings.

Read `docs/concepts.md` first, then the package comment of the package you are changing; `docs/development.md` lists the
packages. `CONTRIBUTING.md` is the human version of the rules below. Rules for this machine alone, if any, are in
`CLAUDE.local.md` (git-ignored); read it too when it exists.

## Raw data (hard rules)

A BMC capture, a recorded trace, an identity map and a sanitizer key hold real names, addresses, serials and secrets.

- Never read, list, grep, copy, upload or commit raw data. Raw data is:
  - anything under a `captures/raw/` directory: a roost's, or one a run made at a work tree's root;
  - any directory holding an `UNSANITIZED` marker file;
  - any file marked by an `<name>.UNSANITIZED` file beside it, such as a `--metrics-out` output;
  - any other git-ignored path: `--out`, `--emit-map`, `--trace-out` and `--metrics-out` accept any ignored path;
  - an identity map (`--emit-map` output) and a sanitizer key file;
  - any further path `CLAUDE.local.md` names.
- A sanitized capture is not yet safe to share: it may be shared once its report has been read, `roost capture verify`
  exits 0 and it was looked through as `docs/security.md` says. A clean run does not prove that nothing is left.
  Captures live in a roost of their own, never in this repository.
- `testing/roost/` holds only invented values. The public mockups of DMTF are in libhootl. Fixtures the tests
  build from a seed are never committed.
- Describe a suspected leak by location, class, length and shape, never by value, in reports, commits and issues alike.
- Before any run against a real BMC, read the `capture-safely` skill.
- Nothing in this repository names a real vendor or its product, a real site, a real unit or a client tool that is not
  public, with two exceptions: the public boards and firmware images that `platform/testdata/emulation` describes, and the
  public vocabulary in `internal/rules/files`, such as attribute names and domains, taken from what vendors publish. A test
  may use a word of that vocabulary, or a registered prefix or id of a WWN, a GUID or a PCI device, where the form is what it
  tests and the rest is invented.
- That holds for shapes too. An artificial machine is not a real one with its names taken out: never give it the combination of
  behaviours that one real unit shows, nor an OEM member, a header quirk or a rule copied from a private roost, which can tell
  its vendor without a name. Invent another that tests the same thing, and spread behaviours over several machines. What a
  public implementation or client does may be used.
- Take facts from public sources only, and never cite, quote or paraphrase a document marked confidential. Take facts, and no
  code, from sources under another licence, nor code generated from their definitions: roost is under BSD-3-Clause alone. A
  source under the GPL or a similar licence serves a test only as an outside dependency fetched when the test runs.
- Agents push or change a remote only when the user asks.

## Verify by exit code

Judge every check by its exit code under `set -euo pipefail`. Never grep output for "PASS" or "ok".

```
test -z "$(gofmt -l .)"
go vet ./... && go vet -tags testhooks ./...
make lint
go test -tags testhooks -count=1 $PKGS && go test -count=1 $PKGS     # untagged too: the release build has no hooks
go test -tags testhooks -race -count=1 $PKGS                         # where the change touches concurrency
```

- `$PKGS` is each changed package `$t` (its import path) and every package that depends on it, tests included:

  ```
  { echo $t; go list -test -f '{{if .ForTest}}{{.ForTest}}{{else}}{{.ImportPath}}{{end}} {{join .Deps " "}}' ./... |
    awk -v p=$t '{for(i=2;i<=NF;i++) if($i==p){print $1;break}}'; } | grep -v '\.test$' | sort -u
  ```

- `make check` is all that CI runs but what needs a container, which it names at its end, `make gate` for the cases of
  `testing/gates.txt` among it: before a merge.
- A change to an exported name or to a format reaches tyto, which this repository's tests do not run. Say so in the report.
- Regenerate what a change moves by the table in `docs/development.md`, read the diff, and rerun without `-update`.
- Fuzz only the targets whose code changed: `go test -tags testhooks -run '^$' -fuzz '^FuzzX$' <pkg>`.
- A flaky test is a bug. Fix it, and prove the fix with `-count=500` on that test alone (`-run`).
- Report exit codes, not "green". Whoever merges reruns the checks.

## Code standards

- Tight code: no slop, no API without a caller, no knob nothing sets.
- Standard library first, then the de facto library for the job: Cobra (only in `program/cli` and `cmd/roost`), `log/slog`,
  `os.Root`, `go.yaml.in/yaml/v3` through `yamlfile`. Custom code needs a stated reason, as libhootl's
  `wire` has: `net/http` canonicalises headers and hides the bytes a capture must hold. Avoiding a dependency is not a reason.
- What describes no hardware and another project needs too is in [libhootl](https://github.com/sineferro/libhootl), and is changed
  there: `clock`, `wire`, `credential`, `dirlock`, `tlscert`, `rmcp`, `ipmi`, `pci`, `hwid`. No copy of it
  here.
- A package is public only because tyto imports it. Anything else goes under `internal/`. The root holds no Go file: the files
  of a roost and a capture are read under `format/`, what a node starts from is loaded under `start/`, and what a command is
  made of lies under `program/`.
- No wall clock and no `math/rand` in logic. Time comes through libhootl's `clock`.
- Vendor-neutral: a difference between machines is a difference in roost data. Never a branch on a vendor, product or
  firmware level.
- The names in files are part of the formats: `roost/v1`, and a tool as `roost capture` and so on (`marker.Tool`). Old files
  say `tyto/v1`, `tyto capture` and `tyto record`: every reader takes those too, for good.
- A command's words say `{program}`, `{roost}` and `{env}`, never a program's name: tyto has the same commands under its own.
  What starts a node is tyto's, and is named so.
- Comments: doc comments state an exported item's contract; others say why, for choices a reader would not guess. Never
  narrate how the code works.
- Errors: package sentinels in fixed words, matched with `errors.Is`, never quoting input but the line and the key of a
  hand-written YAML file (`internal/fault`). A failure of the tool itself shows only the words given to `exit.Internalf`, which
  hold nothing a BMC sent, or the system's own for its error. Exit codes come from `exit`: 0 to 5 shared by every command, 6 to
  9 left to a program a command runs, and a tool's own from 10 up, listed in its help.
- Plain ASCII in code, comments and docs unless the character is test data. Lines at most 130 columns (tab width 4). Every
  `.go` file starts with `// SPDX-License-Identifier: BSD-3-Clause`.

## Test standards

- Tests first: write the cases, see them fail, then implement.
- Every behaviour has a test that fails when it breaks: a positive one, a negative one, or both where each catches
  something the other misses. No near-duplicates, and none that passes on a stub's zero values.
- The tests of `x.go` are in `x_test.go`, or `x_<aspect>_test.go`. `x_internal_test.go` is only for tests that need the
  package's own names where `x_test.go` is an external test (`package p_test`).
- Tests run with `-tags testhooks`. Hooks never reach the release build.
- Some subtests are named by a case id, such as `T-CAP-042`. Keep the id with its case.
- Test helpers never take names the implementation would naturally use (`session`, `usage`); prefer `login`, `wantUsage`.
- Wait on events, never on time: `Driven.BlockUntil`, then advance. Add a hook where no event exists.
- Parsers, decoders, encoders and guards have native fuzz targets seeded from their table cases.

## Malformed input

The threat model: a BMC malfunctions; it is not an adversary. A roost is trusted. Defend against what a broken BMC does:
huge or endless bodies, malformed JSON, odd headers, hangs. Input crafted against the sanitizer is out of scope. The hard
line: no real secret leaks from realistic BMC output. A review looks for that, and for a broken BMC hanging or exhausting a
run.

- Errors and logs never quote input bytes; they use a fixed vocabulary, locations and counts. One exception: a capture's
  log names the path of a resource that the run went on without, scrubbed of the run's secrets (`docs/security.md`).
- Stream bodies under a size cap. Bound every input per item, per link and in total, by count and by bytes: a count cap
  alone once let a chain of large links exhaust memory. `docs/bounds.md` lists each bound; a new one gets its line.
- One bounded parse path per kind of input. A second, unbounded decode path is a hole.
- Logout and cleanup run on every exit path, panics included (deferred).
- A run removes only what it made itself, never a parent it found missing. Raw output never loses its marker except by a
  clean sanitize, or for a stamped trace output, a clean `record verify`.
- Fixture builders apply exactly the rules the tool applies, or the fixtures lie.
- For a memory finding, measure peak RSS before and after the fix.

## Commits

- The repository is self-contained. Code, comments, docs, file names and commit messages never cite outside documents,
  decision numbers, requirement ids, planning phases or PR numbers. Write the reason itself.
- Stage explicit paths. Never `git add -A`, `git add .` or `commit -a`.
- One change per commit, its message saying what changed and why.

## Working with agents

- An agent works in its own scratch copy, never in this repository. Raw output can sit at any git-ignored path, so the copy
  leaves out every ignored path, not a list, by patterns that are anchored:
  `rsync -a --exclude-from=<(git -C <this repo> ls-files -oi --exclude-standard --directory |`
  `sed 's|^|/|') <this repo>/ <scratch>/roost/`, plus an `--exclude` for each path `CLAUDE.local.md` names.
- Searches name their paths (`git ls-files -- capture internal platform ...`, explicit package directories). Never a
  whole-tree `grep -r` or `git grep` that relies on an exclusion.
- Stop only the processes you started, by PID. Never `pkill` or `killall`.
- Brief an agent fully: it knows only its prompt. Give it these rules, the scratch directory, the packages it owns and the
  checks it must pass.
- Never trust an agent's "green": rerun its checks by exit code.
- Depth scales with the change: a doc tweak needs only the checks; contained logic needs tests first and one review; a new
  parser, anything guarding raw data, and concurrency get tests first, fuzz targets and an adversarial review.
