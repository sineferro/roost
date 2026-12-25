---
name: characterize-machine
description: Use when describing a machine in a roost from captures of its BMC, writing its family, its platform tree and
  its machine file, or when working through what roost gaps lists.
---

# Characterize a machine

`docs/guides/characterize.md` walks through the work, `docs/guides/author.md` says what scaffold and gaps write and what each
gap class means, and `docs/reference/roost.md` has every key. Placeholders: `<roost>`, `<capture>` (a name under
`<roost>/captures/sanitized/`), `<tree>`, `<machine>`, `<label>`.

Code proposes; you drive the loop and make the judgement calls. Name the roost in every command, so that none reads the one
`ROOST_ROOST` names.

## The loop

1. **Capture each unit, sanitized into the roost,** by the `capture-safely` skill. Give every capture of a site the same
   `--key`, so pseudonyms agree across captures. Record the unit and the states it was in with `--unit` and `--state`, or
   afterwards with `roost capture tag --in <roost>/captures/sanitized/<capture>`.
2. **Measure the vendor's delta against the baseline.** Read the family as the generic `dmtf` one, and propose:

   ```
   roost capture tag --in <roost>/captures/sanitized/<capture> --family dmtf
   roost gaps --roost <roost> --propose > <scratch>/proposals.yaml   # exit 1 while it proposes anything
   ```

   The first fragment creates `families/<capture>.yaml` on `baseline: dmtf`; its `# then:` line retags the capture to
   it (its path is relative to the roost). Put each fragment in its `# file:` at its `# at:` (a list there is appended
   to), at its `# replaces:`, or as a new file where it says `# create`. Then run `roost check <roost>` and propose again,
   until only judgements are left. Only the first capture of a family is tagged `dmtf`: take later ones with
   `--family <the family made>`, or tag them so, and gaps measures them against it. Settle the family's fingerprint
   and image key before step 3: scaffold keys each set by the level the family's key reads, and never writes into a
   tree that exists.
3. **Scaffold the tree and the machine,** then propose again for what the tree binds (quantities, states, levels):

   ```
   roost scaffold --roost <roost> --capture <capture> --platform <tree> --machine <machine>
   ```

4. **Make the judgement calls.** Each `# judgement:` line is yours. Sort what the captures show:
   - what every unit at every level agrees on goes in the family;
   - what differs by firmware level goes in a set per controller and level, `controllers/<controller>/<level>.yaml`,
     and the bundles that combine them;
   - what differs by unit is unit data: tag each capture `--unit <label>` and give its set entry that `unit`.

   A set may list several captures; the first is the primary. Gaps reads the family's forms over every capture of the
   family. Neither aid writes anything of IPMI over LAN, a surface a Redfish capture does not show.
5. **Take a capability gap to tyto.** A `# needs capability:` line, or a behaviour that no key here and no entry of
   `docs/reference/capabilities.md` can say, is the one thing this loop cannot close by itself: what a capability does is
   tyto's code. Never state something near it instead. Record the gap in the roost, by what the machine does and without its
   name, tell the user, and follow
   [add a capability](https://github.com/sineferro/tyto/blob/main/docs/guides/add-a-capability.md): its name and parameters are
   declared here, in `platform`, and its behaviour is made there. The rest of the loop goes on without it.
6. **Write the PCI layout** where you have listings of the machine's functions: `roost pci`, by
   `docs/guides/characterize.md#the-pci-layout`.
7. **Check** after every edit: `roost check <roost>` exits 0, or 4 with the file and the refusal.
8. **Record what is left** in the roost beside the machine: each stand-in, each judgement and why you made it. Then go round
   again with the next capture.

roost serves nothing. Whether a model answers as the machine did is tyto's to show:
[its guide](https://github.com/sineferro/tyto/blob/main/docs/guides/characterize.md) goes on with serving it and comparing what
is served with what was captured.

## Done when

`roost check <roost>` exits 0, and `roost gaps --roost <roost> --propose` proposes nothing that is not a recorded judgement or
a capability gap taken to tyto.

## Rules that bind

- Captures, identity maps and keys stay in the roost and on this machine: never in this repository, never committed, never
  uploaded. Read `CLAUDE.md`'s raw-data rules first.
- Nothing in this repository names the machine, its vendor, its serials or its site. The roost holds that.
