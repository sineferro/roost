# roost

<img src="docs/roost.svg" alt="" width="150" align="right">

[![ci][ci badge]][ci] [![integration][integration badge]][integration]
[![Belfry Nightly][nightly badge]][nightly] [![release][release badge]][releases]

[ci badge]: https://github.com/sineferro/roost/actions/workflows/ci.yml/badge.svg?branch=main
[ci]: https://github.com/sineferro/roost/actions/workflows/ci.yml?query=branch%3Amain
[integration badge]: https://github.com/sineferro/roost/actions/workflows/integration.yml/badge.svg?branch=main
[integration]: https://github.com/sineferro/roost/actions/workflows/integration.yml?query=branch%3Amain
[nightly badge]: https://github.com/sineferro/belfry/actions/workflows/nightly.yml/badge.svg?branch=main
[nightly]: https://github.com/sineferro/belfry/actions/workflows/nightly.yml?query=branch%3Amain
[release badge]: https://img.shields.io/github/v/release/sineferro/roost
[releases]: https://github.com/sineferro/roost/releases

roost turns a real server's management controller (BMC) into data that a simulator can serve. It captures what a BMC's
Redfish service answers, records what a client asks of one, replaces what identifies the machine and its site, and makes
and checks the directory that holds the result: a **roost**.

It is a command, `roost`, and the Go packages behind it. The simulator that serves nodes from a roost is
[tyto](https://github.com/sineferro/tyto), a separate project built on these packages.
[Compatibility](docs/compatibility.md) says what a later release keeps, and what it may change.

A roost holds what a machine answered when it was captured, and what its author stated besides. roost makes no claim that a
node served from it behaves as the hardware does.

## Start here

Read [the concepts](docs/concepts.md) first, and [security](docs/security.md) before you capture a real BMC. Then pick what
you want to do:

1. **Make a roost by hand**, with a family, a machine and a platform tree: [your first roost](docs/guides/first-roost.md).
   It needs no hardware.
2. **Capture a BMC**, sanitize the capture and verify it: [capture a BMC](docs/guides/capture.md).
3. **Record a client**, to see what it asks of a BMC: [record a client](docs/guides/record.md).
4. **Characterize a machine**, from its captures to a roost that describes it:
   [characterize a machine](docs/guides/characterize.md). [Start a platform tree from a capture](docs/guides/author.md) has the
   two commands that write most of it.
5. **Say where things are** in a machine, a rack and a hall: [layouts](docs/guides/layouts.md). For what feeds and cools
   them: [plants](docs/guides/plants.md).

To serve a node, write and run scenarios, or run a controller's own firmware, go on to
[tyto's guides](https://github.com/sineferro/tyto#start-here).

## The commands

```
roost capture                          capture a BMC's Redfish service, read-only, and sanitize it
roost capture sanitize|verify|tag      sanitize a raw capture, scan a sanitized one, record its family or states
roost record                           relay a client to a BMC and write a trace of what passed
roost record sanitize|verify           sanitize a trace, and scan a sanitized one
roost record summarize|ipmi            count what a trace holds, and log calls of ipmitool
roost init DIR                         make a directory a roost
roost check [DIR]                      check a roost's data
roost scaffold                         write a platform tree's repetitive files from a sanitized capture
roost gaps                             list what a capture shows that the roost does not say, and propose it
roost layout PLACE                     print where things are in a machine, a rack or a hall
roost pci                              write a computer's PCI layout from what lspci or sysfs lists, or compare the two
```

A tyto binary has them too, as `tyto capture`, `tyto record` and `tyto roost`. What starts a node needs tyto: its
`tyto roost check` also starts each node that the roost describes, and `tyto roost gaps --propose` one on each capture it
puts into a tree.

## Read

- Concepts: [what a roost is](docs/concepts.md), [how data moves](docs/data-path.md),
  [how roost is put together](docs/architecture.md), [security](docs/security.md), [bounds](docs/bounds.md),
  [design decisions](docs/design-decisions.md), [compatibility](docs/compatibility.md),
  [how it works, and why this way](docs/implementation-notes.md).
- Formats: [the roost](docs/reference/roost.md), its [capabilities](docs/reference/capabilities.md) and
  [the keys of a machine](docs/reference/keys.md),
  [the capture directory](docs/reference/capture-format.md), [the trace](docs/reference/trace-format.md),
  [the sanitize report](docs/reference/sanitize-report.md) and [map](docs/reference/sanitize-map.md).
- References: [commands](docs/reference/cli.md), [settings](docs/reference/config.md),
  [exit codes](docs/reference/exit-codes.md), [glossary](docs/reference/glossary.md).
- Contributing: [CONTRIBUTING.md](CONTRIBUTING.md), [how roost is laid out and tested](docs/development.md).

## Build and test

You need Go 1.27 and a unix system: Linux, macOS or a BSD.

```
go build ./cmd/roost                                  # the roost binary, ./roost
go install github.com/sineferro/roost/cmd/roost@latest   # installed on the Go bin path
go test -tags testhooks ./...                         # the tests
```

## Container image

`ghcr.io/sineferro/roost:<release>`, such as `v0.4.1`, for amd64 and arm64, runs a release's own binary. Work on the directory
you are in, as yourself, so that the files are yours and git takes the work tree for its owner's:

```
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD:$PWD" -w "$PWD" ghcr.io/sineferro/roost:<release> check my-roost
```

Under a rootless engine leave `--user` out, as root there is you. Mount the top of the git work tree that a roost is in, or
roost cannot tell that a capture's raw data would be committed. Give a file that holds a password or a key by a mount too.
To try it, `ghcr.io/sineferro/roost:latest` is the latest release; anything that must not change under you names a release, or
better its digest. The image has git and no `ipmitool`. `make container` builds one from a checkout, as `roost:local`.

## License

Licensed under BSD-3-Clause (`LICENSE`). The DMTF data built into the binary keeps its own
BSD-3-Clause license: `internal/rules/files/public-documents.txt` under the `LICENSE-DMTF.md` beside it, and the names and
messages of [libhootl](https://github.com/sineferro/libhootl#licence) under the one there.

Redfish is a trademark of DMTF. roost is not affiliated with or endorsed by DMTF.
