# Development

How roost is laid out and tested, for someone who wants to change it.
[Architecture](architecture.md) has the layers. The rules a change must meet are in
[CONTRIBUTING.md](../CONTRIBUTING.md); [CLAUDE.md](../CLAUDE.md) holds the full check list.

## Packages

`go list -f '{{.ImportPath}}: {{.Doc}}' ./...` prints every package with its purpose. The ones to meet first:

Tools:

- `characterize`: the aids that write a roost from a capture, `scaffold` and `gaps`; their end-to-end tests are in
  `characterize/e2e`.
- `capture`, `internal/record`, `sanitize`: read a BMC, relay a client to one, and make what either wrote safe to share.
- `program/commands`: the command line of those tools, of `characterize`'s, and of `init`, `check` and `pci`; `cmd/roost` is the
  program.
- `program/cli`, `program/config`, `program/exit`, `program/version`: a command line drawn from tables, its settings,
  its exit codes, and its version.

What a node starts from, for tyto at each start and for `characterize`:

- `start/admission`: resolves what a start names, and refuses what cannot be served.
- `start/importer`: a sanitized capture read into the resources and answers of one machine.
- `start/quantity`: which places of a capture one quantity stands at, by the rules that hold of any capture and by a
  set's stated rows.

Formats, those of the files of a roost or a capture under `format/`:

- `format/roostdir`: a roost's layout, its goldens and its digest, and the check of all that one holds.
- `format/machinefile`, `format/scenariofile`, `format/seriesfile`, `format/toolfile`: a machine, a scenario, a series and a tool as their files hold
  them, and what each means.
- `format/snmpfile`: the tables by which a simulated thing is shown by SNMP, as `snmp/<name>.yaml` says them.
- `platform/snmpview`: a thing shown through such a table, as libhootl's SNMP agent takes it; its test in
  `platform/snmpview/e2e` uses the programs of net-snmp, and skips where they are not.
- `format/plantfile`: what feeds, cools and caps a site, as `plants/<name>.yaml` says it. It works out nothing.
- `format/layoutfile`: where things are in a machine, a rack and a hall, as files say it and as readers want it. It knows no
  platform, and is told the parts of one.
- `platform`: a platform tree, with `platform/profile` for a family,
  `platform/statekey` for the names of a machine's state and what may be a number of a part, whose cases for the tests of other
  projects are in `platform/statekey/statekeytest`, `platform/signal` for the expressions its signals are defined by,
  `platform/physics` for the numbers by which it draws power and warms,
  `platform/literal` for how a number is written, and `platform/lanvalue` for how a parameter of IPMI's LAN configuration is.
- `format/naming`: the one grammar of the names in a roost and a capture.
- `format/capdir`, `internal/journal`, `internal/trace`: a capture directory, its journal while it can be resumed, and a trace.
- `internal/heard`: what a BMC said because of what was done to its machine, told from what it says by itself, over a series.
- `internal/inband`: what tools print on a machine's own operating system, taken apart and sanitized in memory.
- `internal/rules`: the sanitizer's rule files.

Underneath:

- `crawl`: which links of a Redfish service a capture follows.
- `yamlfile`, `internal/strictjson`: the one reader of hand-written YAML, and the JSON of a capture directory.
- `internal/fault`: the refusal of a hand-written file, by its place and one cause.
- `internal/atrest`, `format/marker`: files protected at rest, and the `UNSANITIZED` marker.
- `identity`, `internal/scan`: what identifies a machine, and how it is found.

From [libhootl](https://github.com/sineferro/libhootl), which other projects share:

- `clock`: time, and `clock/clocktest` clocks for tests.
- `wire`: HTTP/1.1 kept byte for byte.
- `credential`: what is a secret, and how it is taken out of what is written.
- `ipmi`, with `ipmi/records` and `ipmi/sel`: the numbers of IPMI, its sensor and inventory records, and its event log.
- `rmcp`: the cipher suites of IPMI.
- `pci`: the PCI functions of a server as its operating system lists them, and the tree they form.
- `hwid`: MAC addresses, GUIDs and UUIDs in every way that tools write them.
- `jsondoc`: JSON read strictly, compared and pointed into.
- `redfish`, `redfish/dmtf`: a resource's links and queries, and what the schemas and registries of DMTF say.
- `bounded`, `wholefile`: files read up to a bound, and written whole or not at all.
- `dirlock`, `tlscert`, `listen`: the lock on a directory, a certificate that exists only in memory, and a listener at an
  address that a user gave.
- `redfishtest`, `await`, `isolate`: DMTF's mockups, waits that fail a test by name, and what keeps tests apart.

A package outside `internal/` is there because tyto imports it, or because one that tyto imports has its types. One that
only this module needs goes under `internal/`.

Test support, under `testing/`:

- `stubbmc`: a scripted HTTPS server that answers from a DMTF mockup and from rules, and records what it was asked.
- `fixtures`: synthetic captures and traces, built from a seed, with every value invented and identifiers planted where the
  sanitizer must find them. A seed fixes the output, so a failure reproduces. Nothing it builds is committed.
- `authortest`, `admitted`: roosts of captures the authoring aids' tests read, and starts already admitted.
- `machines`, `build`: the machines of the test roost, and the Redfish tree one describes.
- `testkit`: helpers.
- `tagdump`: the format a package decodes as text, which a golden beside its schema test holds it to.
- `roost`: the test roost, whose machines, families and scenarios are artificial.

The [dev-workflow skill](../.claude/skills/dev-workflow/SKILL.md) has the order to work in, and how to run tyto's tests on a
change that is not released.

## Make targets

`make help` lists them. `make build` writes `./roost`; `make test` runs every test with the testhooks tag and then those that
only the release build has; `make race` runs the race detector; `make lint` checks style; `make gate`
judges the cases that `testing/gates.txt` lists. `make dist` builds and checks the binary of each target.

`make check` runs all that CI does but what needs a container or another project, and names that at its end. It runs every test
again, builds for every system, and needs the network for the schema of the linter's configuration. `make check -j2` runs two of
its parts at a time. In a work tree with changes the binaries carry the version with `-dirty`, which `make dist` alone
refuses.

## CI and releases

`ci.yml` runs on every pull request, on every push to `main` and by hand. Its last job, `ci`, passes only if every other did, and
is the one that branch protection requires. Its steps are make targets, so a failure says by its name what to run here. The name
of each other job begins with its group: `lint` runs no program of the project, `unit` has the Go tests, and `functional` runs
what is built:

- `lint`: `make lint lint-config test-image-names`, and `make cross` for each system but Linux
- `unit / tests`: `make gate` and `make test-release`
- `unit / race`: `make race`
- `functional / release (amd64)`: the binary for the container image, the licenses, and the image
- `functional / release (arm64)`: the binary of each other target, the licenses, and the image

The jobs of `unit` keep every test's events, as `go test -json`, for two weeks as the artifacts `timings-unit-tests` and
`timings-unit-race`, from a run that failed too. The job `ci` records from them where the time of the run went.
`JSONDIR=<dir>` keeps them of a run of your own.

A release starts with a pushed tag, `vX.Y.Z`. `release.yml` re-runs no test, but refuses unless the tagged commit is on
`main` and has passed `ci` there. It builds the binaries with the version's stamp and puts them, an
SBOM for each, the licenses of what they hold and the checksums on a draft release, which is then published by hand. A run
that failed can be run again: it replaces the draft it left. A tag such as `vX.Y.Z-rc.1` rehearses all of it on a draft
marked as a pre-release. Push the tag once `main` has passed: Go's module proxy keeps a version from the first time it is
asked for.

`scripts/version.sh` prints the version: the first seven characters of the commit, after the tag only if the commit itself has
one, and with `-dirty` after it if a file was changed or added. It runs a script of
[libhootl](https://github.com/sineferro/libhootl/blob/main/docs/guides/release.md). `go tool release check`, a tool of libhootl,
refuses a binary with a build tag, so with a test hook, with cgo, with another version, or that links other modules than
`scripts/release-modules.txt` lists. A new module gets its line there, and one that is gone loses it. `scripts/check-mark.sh`
then checks that what the binary writes names the version of roost. Script and tool are of the version that `go.mod` names.

When the release is published, `container.yml` puts its Linux binaries into an image and pushes it to `ghcr.io/sineferro/roost`
under the release's tag, with a build provenance attestation, which GitHub keeps. Then it puts `latest` on the same digest, if
GitHub calls that release the latest: so not for a pre-release, nor for a repair of an older line, which is published with "Set
as the latest release" cleared. A release's image is pushed once. Run the workflow by hand, on `main`, for a release that has
none, or whose run failed: an image that is there is left as it is, and only what is missing is done. `scripts/image-names.sh`
decides that, and `scripts/test-image-names.sh` tests it.

Nothing else pushes an image, and the registry holds the releases' tags and `latest` alone, with an entry without a tag for each
of a release's two architectures. `ci.yml` builds the same image from every change's binary, on a machine
of each, and runs it by `scripts/check-container.sh`; a release runs that on amd64 before its draft.

Dependabot raises the modules of `go.mod`, the actions and the base of the `Dockerfile`. Two pins it does not see
are raised by hand: golangci-lint in the `Makefile`, and the image of buildkit in `container.yml`. syft, in `release.yml`, is of
the version that the pinned `sbom-action` picks, and rises with it.

## The projects that are built on this roost

What roost changes can break the projects that use it, so each is tried on the change at hand. A script takes the directory with
the project's source, and `integration.yml` runs each on every pull request and at each push to `main`:

| Project | Script | What runs |
|---|---|---|
| tyto, its latest release | `scripts/check-tyto.sh DIR` | It is built and vetted on this checkout, by a workspace of its own, and the tests of its packages that import roost |
| parliament, its latest release | `scripts/check-parliament.sh DIR` | The same. No real node runs |
| updraft, its latest release | `scripts/check-updraft.sh DIR` | The same. Its pages are held to what its examples print on this roost |

owlet, whose inventory of a host roost sanitizes, is tried from its own side alone, by its `scripts/check-roost.sh`. What roost
changes in the reading of one shows there, and not here.

A change may break one on purpose, so branch protection need not require this workflow, and a release does not wait on it.
Where it is red, say in the pull request what the next release of that project must change.

tyto's test roost, `testing/roost`, is this one's files with some of its own beside them. A test there fails where a shared file
is not that of the release of roost that tyto requires, so change a shared file here, and tyto takes it with the release. tyto
adds a machine or a scenario of its own without one. Its copy of the DMTF mockups is compared by nothing.

## The testhooks tag and the release build

Tests run with `-tags testhooks`, which compiles in each package's hooks: seams that let a test wait on an event instead of
on time. A package with a hook has an untagged `hook.go` whose functions do nothing, which is what a release links, and a
tagged `hook_testhooks.go` that holds the hooks and the setters tests call. A test that needs a hook lives in a file tagged
`testhooks`; a test of what only the release build does lives in a file tagged `!testhooks`, and runs only in the pass
without the tag. So a change is tested and vetted both ways.

## The driven clock

No logic reads the wall clock. Time comes through libhootl's `clock`. A test passes `clock.NewDriven(epoch)`, which moves only
when the test calls `Advance`. Before advancing, the test waits for the code under test to arm its timer with `BlockUntil`;
advancing first is the classic flake.

## Generated files

Generated output is pinned by a test that compares it with the code. Regenerate only what a change moves, read the diff line
by line, and run the test again without `-update`: a file that changes twice is a bug.

| What | Command |
|---|---|
| Commands, settings and exit codes in `docs/reference/` | `go test ./cmd/roost -run '^TestReferences$' -update` |
| What the physics of the test roost comes to | `go test -tags testhooks ./format/roostdir -run '^TestPhysicsStandsStill$' -update` |
| The capability reference | `go test ./platform -run '^TestCapabilityReference$' -update` |
| The schemas of a roost's files | `go test -tags testhooks ./format/{layoutfile,machinefile,plantfile,roostdir,scenariofile,seriesfile,snmpfile,toolfile} ./platform ./platform/profile ./platform/physics -run '^TestRoostSchema$' -update` |

Five more pages are written by hand and held to the code by a test:

- [roost.md](reference/roost.md) has a row for each key of each file: `TestSchemaReference`, in `format/roostdir`.
- [keys.md](reference/keys.md) has a row for each class and word of a machine's keys: `TestKeysPage`, in `platform/statekey`.
- [sanitize-report.md](reference/sanitize-report.md) and [capture-format.md](reference/capture-format.md) list each member:
  `TestReportPageMembers` and `TestCapturePageMembers`, in `sanitize`.
- [first-roost.md](guides/first-roost.md) prints what it shows: `TestFirstRoostGuide`, in `cmd/roost`, runs its commands.

## Fuzz targets

Native fuzz targets cover the parsers, decoders and guards, seeded from their table cases. Findings stay as seeds under
`testdata/fuzz/`, and seeds run as ordinary tests. `go test -tags testhooks -run '^$' -fuzz '^FuzzX$' <pkg>` fuzzes one.
