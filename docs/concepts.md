# Concepts

roost makes a description of one real machine, as data, so that a simulator can answer as that machine's management
controller does. This page says what the pieces are. [The data path](data-path.md) says how data moves through them, and
[design decisions](design-decisions.md) why they are so.

## What a machine's description is made from

1. You **capture** a unit: `roost capture` reads its BMC's Redfish service and writes every answer down.
2. You may **record** a client: `roost record` stands between a client and a BMC and writes down what passes.
3. Both outputs are **sanitized** before they go anywhere: what identifies the machine and its site is replaced by
   pseudonyms, the same one for the same original wherever it stands.
4. What the captures show is written down as **characterization data**: how the controller family answers, what the machine
   holds, which generic behaviours it has and with what parameters, and which client flows run against it.
5. `roost check` holds the data together. [tyto](https://github.com/sineferro/tyto) then serves a node from it and compares
   what it serves with the capture.

roost makes no claim of how closely such a description follows the hardware. A capture says what one unit answered at one
time. The rest is what its author wrote down, and each value says which of the two it is.

## Roosts

A roost is a kind of repository, not one repository. It holds one site's characterization data beside its captures.
There can be any number. A site keeps its own, usually private, for its real units; this repository keeps a small
artificial one for its tests (`testing/roost/`). `roost init` makes one and `roost check` checks it. A roost's `.gitignore`
keeps raw captures and sanitized ones (`captures/raw/` and `captures/sanitized/*`) out of its history. Once a sanitized
capture has been reviewed, add it with `git add -f`, its directory and its report together.

- **Family**: how one controller family answers: its baseline, its own answer forms, key rule, relay naming, the
  not-ready answer a controller gives while it boots, **image** rows, and the sanitizer rule files its captures apply.
  An image is one firmware release of the family; each row says how that release differs. A **fingerprint** is the mark
  by which a family's controllers are told apart in a capture, such as the name of a relayed controller.
- **Sanitizer rule files**: YAML files that tell the sanitizer how to treat a property by its name. `base` is built in, and
  every run applies it; a roost adds its own in `sanitizer/`, and a roost's rule file may only make sanitizing stricter. A
  sanitize report lists each rule file it applied with its digest, and `roost capture verify` holds the output to the
  roost's and the family's files it names.
- **Platform tree**: what the machine is, its hardware and power, its topology (which controllers it has and which
  answers for which), and one **controller set** per controller and firmware level, naming the capabilities it runs. A
  set names the captures it is built from, the first its primary, by reference to machines of the roost or sanitized
  captures; the tree holds no captures of its own. An optional file of **firmware steps** says which bundle may follow
  which. A **relayed controller** is one that answers behind another and is reached through it.
- **Machine**: the resources and answer forms a machine should give, as plain data. Tests build a synthetic capture from
  it, and it stays independent of the simulator it checks.
- **Scenario**: a client flow and its expected outcomes, as plain data. roost checks its form; tyto runs it.
- **Tools** and **goldens**: how a tool under test is built and run, and the output it must give.
- **Captures**: a unit's sanitized capture directories in `captures/sanitized/`, each with its report beside it. The
  raw ones stay in `captures/raw/`, git-ignored.

A roost is trusted: the site that runs it writes it. Every hand-written file still goes through one bounded, strict
YAML reader, so a mistake is refused, not misread. A refusal names the file, the line, the place in it, such as
`/steps/3/request/path`, a JSON Pointer whose indexes count from 0, and what is wrong or read there. It never quotes a
value, as one may be a password.
[The roost reference](reference/roost.md) lists every file and key, and [the keys of a machine](reference/keys.md) are the names
of its state.

## Three layers

- **Redfish facts**: standard paths, schema and registry text, query semantics. They live in code and in the built-in
  **baseline**, `dmtf`, the standard behaviour a family starts from.
- **Machine facts**: resource ids, relay prefixes, member names, header and ETag forms, firmware levels, capability
  parameters. They live in a roost's files, with generic defaults.
- **Vendor and site facts**: a named product, a named controller family and its levels, real captures. They live in a
  roost, never in this repository.

So a difference between two machines is a difference between two data files, not a branch in code.

## Capabilities

A capability is behaviour that a controller's data cannot say: a reset that reboots a controller, a boot override that
expires, a staged settings write, a virtual-media mount. It is named for what it does, never for who does it. A controller
set switches it on by name and gives it parameters, and one not named is off. This module defines the names and the
parameters and checks them, and [the capability reference](reference/capabilities.md) lists them; tyto has the behaviour.

## What roost reads

roost reads its own formats: captures and traces that `roost capture` and `roost record` wrote, and the files of a roost.
The sanitizer also takes outside forms: ipmitool's text dumps and an exporter's `/metrics` file, taken beside a capture, and what
`lspci`, `lshw`, `dmidecode` and `find /sys/devices` print on a server's own system. `roost pci` reads the PCI listings too.

## From a capture to a tree

`roost scaffold` writes the repetitive files of a platform tree from one sanitized capture, and `roost gaps` lists what a
capture shows that the roost does not say, or prints the YAML that would say it. The judgements stay yours, and a value of a
capture is never printed but for what [the guide](guides/author.md) names. Neither starts a node: tyto's `tyto roost gaps`
does.

## Two checks

- `roost check` checks a roost's **data**: every file by itself, and each against the others it names. It says what it did
  not check.
- `tyto roost check` makes the same check, then starts each node the roost describes as `tyto serve` would, and holds the
  scenarios' operator steps to tyto's operator API, and their IPMI commands and the emulation recipes to what tyto can do. Use
  it before you serve a roost.
