# Architecture

How roost is put together. [Concepts](concepts.md) says what the pieces of a roost are, and [the data path](data-path.md) how
data moves. Read [how it works, and why this way](implementation-notes.md) next, for the mechanisms.

## The shape

```
      real BMC                         client
         |                                |
         v                                v
   +-----------+                    +------------+
   |  capture  |                    |   record   |-----> real BMC
   +-----------+                    +------------+
         | raw, marked                    | raw, marked
         v                                v
   +---------------------------------------------+
   |  sanitize: collect, plan, sweep, scan       |<---- rule files, key
   +---------------------------------------------+
         | clean, and its report
         v
   +---------------------------------------------+
   |  a roost: families, platform trees,         |
   |  machines, scenarios, tools, captures       |-----> roost check
   +---------------------------------------------+
         |
         v
       tyto, which reads all of it with this module's packages
```

## Layers

From the top down.

- **Commands.** `cmd/roost` is the program and has little in it. `program/commands` holds the commands, which tyto has too under
  its own name, and `program/cli` draws a command line from tables.
- **Tools.** `capture` crawls a BMC, `internal/record` relays a client to one, and `sanitize` makes what either wrote safe to
  share, with `internal/inband` for what tools print on a server's own system. Each works without a command line: prompts and
  signals are the commands'.
- **From captures to a roost.** `characterize` writes a platform tree's repetitive files from a sanitized capture, and lists and
  proposes what a capture shows that the roost does not say. It reads a capture and resolves a start by the packages below.
- **What a node starts from.** `start/admission` resolves what a start names, a capture or a platform tree at a bundle, and says
  why a node cannot start on it. `start/importer` reads a capture into a store, and `start/quantity` finds the places in it that
  show one quantity. tyto loads each node by these three, and `characterize` proposes by them, so a node and a proposal read a
  capture alike. The linter keeps the tools and `characterize` out of them.
- **The roost.** `format/roostdir` lays a roost out and checks all that it holds, each file against the others.
- **What a roost says of a machine.** `platform` is a platform tree and `platform/profile` a controller family.
  `platform/statekey` has the names of a machine's state and what may be a number of a part, `platform/signal` the expressions its signals are defined by,
  `platform/physics` the numbers by which a machine draws power and warms, `platform/literal` how a number is written, and `platform/lanvalue` how a parameter of IPMI's LAN configuration is.
  `format/layoutfile` is where things are in a machine, a rack and a hall, and `format/plantfile` what feeds and cools them. The ranges of names in it are read by libhootl.
  `platform/snmpview` shows a thing of a simulation by SNMP, through a table of the roost and the thing's JSON document.
  `format/machinefile`, `format/scenariofile`, `format/seriesfile` and `format/toolfile` are the other hand-written files.
- **What the tools write.** `format/capdir` is a capture directory, `internal/trace` a trace, and `format/marker` the marker of
  raw output.
- **Protocols.** `crawl` says which links of a service a capture follows. Redfish itself, IPMI and the listings of PCI functions
  are in [libhootl](https://github.com/sineferro/libhootl).
- **Underneath.** `yamlfile` and `internal/strictjson` are the bounded readers, and `internal/rules` the sanitizer's rule files.
  `identity` and `internal/scan` say what identifies a machine and what stands in for it, and `internal/atrest` writes protected
  files.
- **Shared with other projects.** [libhootl](https://github.com/sineferro/libhootl) has what describes no hardware: `wire` is
  HTTP/1.1 kept byte for byte, `credential` knows a secret and takes it out of what is written, `ipmi` has the
  numbers and records of IPMI and `rmcp` its cipher suites, `pci` is the functions of a server and the tree they form, `hwid`
  reads and writes MAC addresses, GUIDs and UUIDs, `tlscert` makes a certificate, `dirlock` locks a directory, and `clock` is
  time.

Three packages of `program/` serve the layers above the formats too. `program/config` settles a tool's settings from flags,
environment and file, `program/exit` says how a run ends, and `program/version` names the build in what it writes.

## Rules that shape it

- **tyto imports roost, never the other way.** The linter refuses it.
- **A folder says who a package is for.** The files of a roost and a capture are under `format/`, what loads what a node starts
  from under `start/`, what a command line is made of under `program/`, and what no other module needs under `internal/`. The
  root holds no Go file.
- **One reader and one writer for each format.** The tools, the check and tyto all read through them.
- **Raw data has one way out.** Only a clean scan takes the marker off, and `sanitize` has the one scanner.
- **Bounded everywhere.** Each place where bytes enter has its limits, by count and by size. See [bounds](bounds.md).
- **No node starts here.** `start` only loads what one starts from, and `characterize` takes a function that starts one. roost
  gives it none, and says so in what it prints; tyto gives it its own.
- **A capability is only described here.** Its name and its parameters are checked in `platform`; what it does is tyto's.
