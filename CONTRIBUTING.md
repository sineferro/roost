# Contributing to roost

Thanks for helping. Start with [the concepts page](docs/concepts.md), then read the package comment of the package you
want to change. [How it works, and why this way](docs/implementation-notes.md) says what the mechanisms you are most
likely to trip on guarantee. This page says what a change needs to be merged and why.

You need Go 1.27 and a unix system (Linux, macOS or a BSD). Windows is not supported.

## Keep real data out

BMC captures, recorded traces, identity maps and sanitizer keys hold real names, addresses, serials and secrets.

- Captures belong in a roost of your own, not in this repository. A raw capture or trace is written only where git
  ignores it, so a run refuses to leave one inside a checkout.
- Don't attach raw data to an issue or a pull request, and don't paste from it. If you think something leaks, describe
  it by where it is, what kind of value it is, and its length and shape, never the value itself.
  [The security page](docs/security.md) explains why.
- `testing/testdata/` holds only the vendored public DMTF mockups, and `testing/roost/` only invented values.

## What roost expects of a change

A pull request is complete: it includes the tests for what it changes, and CI passes. How you write them is up to you.
[`CLAUDE.md`](CLAUDE.md) says what we ask of AI coding agents; take what helps.

A few things work differently from most Go projects:

- **Time.** Code never reads the wall clock or uses `math/rand`. Time comes from the `clock` package. A test advances a
  `clock.Driven` once the code under test is waiting (`Driven.BlockUntil`), and never sleeps.
- **Wire bytes.** The `wire` package exists because `net/http` rewrites headers that a capture and a trace must hold byte
  for byte. Don't replace it with `net/http`.
- **Test hooks.** Tests run with the `testhooks` build tag, and again without it, as the release build has no hooks.
- **Errors** use fixed words, are matched with `errors.Is`, and never quote their input, but for the line
  and the key of a hand-written YAML file.
- **Form.** Plain ASCII, lines of at most 130 columns, and every `.go` file starts with
  `// SPDX-License-Identifier: BSD-3-Clause`.
- **No import of tyto**, in tests neither. tyto is built on this module.

### The formats are promises to others

Captures, traces, reports and roosts outlive the program that wrote them, and tyto reads them too.

- [What holds from release to release](docs/compatibility.md) is said in one place.
  [Compatibility](docs/reference/roost.md#compatibility) says how the roost format may grow, and
  [how the format changes](docs/reference/capture-format.md#how-the-format-changes) how a capture's may.
- Old files say `tyto` where new ones say `roost` (`tyto/v1`, the marker's `tyto capture`). Those names are part of the
  formats, and are read for good.
- A new key of a roost needs its row in [the reference](docs/reference/roost.md); a test holds the page to the decoders.
- A new capability, or a new parameter of one, does nothing until the simulator has its behaviour. It starts here and
  goes on in tyto: [add a capability](https://github.com/sineferro/tyto/blob/main/docs/guides/add-a-capability.md) walks
  through both.

### Machines differ in data, not code

A difference between machines belongs in a roost's data. Don't branch on a vendor, product or firmware level, and don't
put a real product's values, a real site or a non-public tool in code, tests, data or docs. There are two exceptions.
`platform/testdata/emulation` describes public boards and firmware images. And the built-in `base` sanitizer rules and the
lists beside them, in `internal/rules/files`, may hold public vocabulary taken from what vendors publish, such as attribute
names and domains. Additions to that vocabulary are welcome, and so are reports of names the rules miss, described by shape.

The same goes for what gives a product away without a name: an artificial machine must not have the combination of behaviours of
one real unit.

### Sources

Take facts from public sources only. Don't cite, quote or paraphrase a document that is marked confidential or that you got under
an agreement, even where a copy can be found. roost is under BSD-3-Clause alone, so take facts from code under another licence,
and neither the code nor code generated from its definitions. A test may use something under the GPL or a similar licence only
as an outside dependency that is fetched when the test runs: don't vendor it, copy from it or commit data derived from it.

### Malformed input

roost expects a BMC to malfunction, not to attack it, and it trusts the roost it is given. Code that reads from a BMC
bounds every input by count and by bytes, parses each kind of input one bounded way, and cleans up on every exit path. The
one hard line: no real secret may leak from realistic BMC output.

## Checks

```
test -z "$(gofmt -l .)"
go vet ./... && go vet -tags testhooks ./...
scripts/check-spdx.sh
go test -tags testhooks ./... && go test ./...
```

[How roost is laid out and tested](docs/development.md) explains the test support, the hooks and the generated files.

## Commits and pull requests

- Commit messages say what changed and why.
- Keep the repository self-contained: code, comments, docs and commit messages explain themselves rather than pointing at
  an outside document, ticket or planning note.
