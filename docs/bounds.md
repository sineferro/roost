# Bounds

roost reads what a BMC sends, and later what a capture, a trace or a roost holds. This page lists every bound it
holds those inputs to, by count and by bytes: the value, the constant or setting it comes from, and what happens past
it.

## The model

A BMC can malfunction: a body that never ends, broken JSON, links without end, headers by the thousand, or silence on
an open connection. roost treats it as broken, not as an attacker, and trusts the roost and the operator. The threat
model, and the rules that follow from it, are in [security](security.md#threat-model). The hard line is that no real
secret leaks from realistic BMC output.

Values are cited by the constant or setting that holds them, `package.Name`. A lower-case name is unexported and is
found in that package's sources. "Exit N" is the command's exit code.

A bound on YAML nodes is checked twice. Before a file is parsed, a pass over its bytes counts the nodes its structure
could hold, and a file whose count, with what the reader's earlier files already took, is past the bound is refused
unparsed. The count never falls short of the nodes the parser builds, and on a file written one entry to a line it is
close to them; flow forms, `{a: 1, b: 2}` and `[1, 2]`, count up to about twice the nodes they hold, so a reader shared
by several files can refuse a later one written in flow forms though the nodes it holds would fit. The pass does not
tell a scalar or a comment from structure: each `,`, `{`, `?` and `[`, and each `: `, counts wherever it stands, inside
a quoted string or after a `#` too. So a file that holds compact JSON as strings, or long comments full of commas, can
be refused unparsed though the nodes it holds are within the bound, a block scalar (`|`) no less than a quoted one. A
file that passes is held to the bound exactly once parsed.

## Capture: what the BMC sends

### Messages

Package `wire` of [libhootl](https://github.com/sineferro/libhootl) reads each HTTP message under its own bounds:

- One header line: 64 KiB (`wire.maxLine`).
- A whole head: 1 MiB (`wire.maxHead`).
- Headers in one message: 256 (`wire.maxHeaders`). The trailers of a chunked body have as many, and 1 MiB, of their own.
- Interim (1xx) answers before the final one: 8 (`wire.maxInterim`).

Past any of these, the answer is malformed. Its line records the rule it broke, never the bytes, and the run goes on.

### Time

Every request has a deadline, and so does the run. All but `--max-runtime` are set in the `--config` file, or are
fixed (see `roost capture --help`).

- One request: `timeout`, 60 s by default.
- One probe: `probe-timeout`, 270 s, fixed.
- The run: `--max-runtime`, 2 h. Past it, the stop is `max-runtime`, exit 10. A request that is on its way then is not cut
  short, since the capture would say of the BMC that it did not answer: the run may end later by one request's time, or by a
  probe's.
- Health: `health-fails`, 3 failed checks in a row, gives stop `unhealthy`. `max-unhealthy`, 10 min unhealthy in all,
  gives stop `unhealthy-time`. Both fixed; both exit 10.

### Bodies

- One body: `max-body`, 64 MiB by default and at most 1 GiB (`capdir.MaxBody`). A body that comes coded is held to
  the same bound once decoded, and a body file to it as written, its redactions included, since a redaction can be
  longer than what it replaces. Past it, the first `max-body` bytes are kept and the line's `error` reads
  `body over N bytes`, unless the body's reading ended in another error, which the line reads instead. The bound
  holds the body as first written, before a secret met whole later in it is redacted where it came earlier, so a
  body whose final form would fit can still be cut and read `body over N bytes`. A body cut so and read again ends
  short of the cap by what its last bytes leave undecided. A body cut as it is read closes the connection. The run
  goes on, but past a service root, which the crawl is planned from: the stop is `policy`, exit 4, and a resume of the
  capture stops so too. Such a resume stops before it logs in and its journal is removed, so the session of an
  earlier run killed after the root's line is never deleted: it stays on the BMC until the BMC ends it. A session
  collection, a Systems collection or a system past the bound is read as one that did not answer 200.
- Bodies in all: 2 GiB (`capdir.MaxBodies`), the earlier runs' included when resumed. Past it, the stop is
  `max-bodies`, exit 10, and the capture cannot be resumed.

### Links

- One link: 2 KiB (`crawl.MaxLink`). A longer link is skipped with rule `outside`.
- Where a link sits: a JSON pointer of at most 1 KiB (`redfish.maxPointer`), at most 64 levels deep
  (`redfish.maxDepth`). A body past either gives no links, and the run goes on.
- Links held: `max-links`, 500000 (`capture.DefaultMaxLinks`).
- Bytes of link text (pointers, raw forms and keys): `max-link-bytes`, 256 MiB (`capture.DefaultMaxLinkBytes`).
  Past either bound, the stop is `max-links`, exit 10. The links held so far are written. Zero for `max-links`, `max-link-bytes`
  or `max-body` is refused: a run that holds nothing cannot finish.

### Collections and requests

- Members followed per collection, apart from log entry collections, Registries and JsonSchemas: `max-members`, 2000
  (`capture.DefaultMaxMembers`).
- Pages followed per collection, apart from log entry collections: none after the page that reaches `max-members`, or that lists
  no member the pages before it did not, and at most 2000 after the first (`capture.maxPages`), Registries and JsonSchemas
  included.
- Log entry collections: `log-pages`, 2 pages after the first; `log-entries`, 20 entry resources.

  Past these, the crawl reads no further members or pages and lists the collection under `caps` in `capture.json`, which holds
  64 KiB of them (`capture.maxCaps`). A warning in the log counts those past it.
- Systems the host phase reads: 256 (`capture.maxSystems`), each path at most 256 bytes (`capture.maxSystemPath`). Those
  past either are not read, `hostState` in `capture.json` leaves them out, and a warning in the log counts them. A
  `PowerState` longer than 32 bytes (`capture.maxPowerState`) is left empty there, with a warning.
- Changes the second pass keeps per resource: `pass2-changes`, 10000 (`capture.DefaultPass2Changes`). Past it, the
  entry is marked `capped`.
- Paths that `--only` holds a capture to: 32 (`crawl.MaxScope`). More are a usage error, exit 2.
- Requests: `--max-requests`, 50000. Past it, the stop is `max-requests`, exit 10.
- A session token: 16 bytes to 4 KiB (`capture.minToken`, `capture.maxToken`). Outside that range, the stop is
  `policy`, exit 4.
- Credentials of the BMC's headers, such as cookies, that the run looks for in what the BMC sends, its session tokens
  counted among them: 32 (`capture.maxTaken`), each at most 4 KiB. One past either is redacted in its header alone, and a
  warning in the log says so once.

### What the run writes

- One line of `requests.jsonl`: 1 MiB (`capdir.MaxLine`). Past it, the stop is `max-line`, exit 10, and the capture
  cannot be resumed.
- `requests.jsonl` in all: 256 MiB (`capdir.MaxLines`). Past it, the stop is `max-log`, exit 10.
- The journal: 64 KiB (`journal.MaxBytes`).
  - It holds at most 4 undeleted sessions (`journal.MaxSessions`), counting the rest in `sessionsDropped`.
  - It holds digests of at most 8 tokens and other credentials (`journal.MaxSecrets`), counting the rest in `secretsDropped`.
- `capture.json`: 1 MiB (`capdir.MaxLine`), as its readers take. A longer one is refused, as an output that cannot be
  written is, and the one written at the run's start stays.
- Runs of one capture: 101 (`capture.maxRuns`), the first and 100 resumes. Another resume exits 2.

The layout is in [the capture format](reference/capture-format.md).

## Reading a capture directory

The capture directory is the BMC's output at one remove: every reader holds it to bounds no lower than a run
writes. `capture.json` is itself read from the directory, so every bound taken from it has a ceiling of its own.

### Sanitize and verify

`roost capture sanitize` and `roost capture verify` read a capture under `capdir.CaptureBounds`. The two bounds that can be
raised, `max-input` and `max-body`, are flags of `verify`, and for `sanitize` keys of its `--config` file alone:

- Files and bodies in all: `max-input`, 4 GiB (`capdir.DefaultTotal`). It may be raised, never lowered.
- One body: `max-body`, 64 MiB (`capdir.DefaultBody`), raised up to 1 GiB (`capdir.MaxBody`). The bound is the
  lower of this and the `maxBody` the capture records.
- `capture.json` and `probes.jsonl`: 1 MiB each (`capdir.MaxLine`).
- Lines of `requests.jsonl`: the capture's `maxRequests` plus the session DELETEs its runs can add, never more than
  1048576 (`capdir.maxCaptureLines`).
- Headers:
  - per list of one line, 4096 (`capdir.maxLineHeaders`);
  - one header's name and value, 256 KiB (`capdir.maxHeader`);
  - request headers of every line, and response headers of every line, 2097152 each (`capdir.maxListHeaders`).
- What the lines hold once decoded: a sixteenth of the total (`capdir.heldShare`).
- `links.jsonl`: 1 GiB (`capdir.MaxLinkFile`) and 2097152 lines (`capdir.maxCaptureLinks`).
- `volatile.json`: 16 MiB (`capdir.maxVolatile`), its entries decoded to at most 8 times its size
  (`capdir.volatileRatio`).

Past any of these, the run exits 2: "the input passes a limit".

The sanitizer then bounds its own work:

- Identifiers collected: 1048576 values (`sanitize.maxValues`) and 16 MiB of them (`sanitize.maxValueBytes`), the parent domains
  of names and the other spellings of GUIDs included. Three GUIDs are looked for besides for each MAC address among them.
- Secrets that are looked for in other spellings than their own: 1 MiB of them (`sanitize.maxSpelledBytes`), as each byte
  takes up to some 200 bytes of memory. A secret of fewer than 4 bytes or more than 64 KiB is looked for only as it is. Past it,
  exit 2: "the input's secrets are more than 1 MiB together, too many to look for in other spellings".
  The secrets of one request of a trace have the same bound of their own: "the secrets of one of the trace's requests are more
  than 1 MiB together".
- Times that a `time-shift` moves and whose copies it looks for: 1048576 (`sanitize.maxValues`), one with a zone as two.
- Distinct member names: 1048576 (`sanitize.maxMembers`).

  Past any of the others, exit 2: "the input holds too many identifiers".
- Coded bodies: each decoded to at most 64 MiB (`sanitize.maxDecoded`), 1 GiB in all per run (`sanitize.maxInput`).
  A body past either stays coded, unswept, and the report gives an `encoded` notice for it. A trace's is redacted whole.
- Residual findings: 1048576 (`sanitize.maxFindings`). Past it, exit 2: "the input holds too many residual findings".
- Kept places of one collected original glued inside longer text: 64 (`sanitize.maxKeptOf`), each its own finding;
  the 65th is one finding that counts the rest, and the places after it are not held.
- The check for secrets in a coding: three codings deep (`sanitize.maxLayers`), and 16 bytes decoded for each byte of a text
  (`sanitize.maxUndone`). What lies past either is not checked.
- A denylist or a waiver file: 1 MiB (`sanitize.maxList`). Past it, exit 2: the file "cannot be read".
- A [map of variables](reference/sanitize-map.md): 1 GiB, and 1 MiB for a line of it (`variables.maxMap`, `variables.maxLine`). Past
  either, exit 2: the map "is damaged or cut off".
- A file of values: 16 MiB (`variables.MaxValues`). Past it, exit 2: it "is no file that can be read".
- An IPMI dump file: 16 MiB (`sanitize.maxIPMIFile`).
- A file of in-band output: 16 MiB (`sanitize.maxInbandFile`), and a listing of `/sys/devices` 256 MiB
  (`sanitize.maxDevices`). A run reads at most one file of each of the five tools. Past either, exit 2: the tool's file is
  "too large".
- What a report tells of a file of in-band output: 1000 kinds of unread text (`inband.maxUnread`), and 1000 kept texts
  (`inband.maxKept`), each whole, of 1 MiB together (`inband.maxKeptBytes`). One more entry counts the rest, and a `not-shown`
  finding says that there is one.
- A BIOS attribute registry's `Id`, as each value that it gives of an attribute is read under it: 256 bytes
  (`sanitize.maxGivenID`). A longer one is read as none.
- What a report tells of the free texts of a capture that no rule knows: 20000 texts of each of its files, the bodies counting
  as one (`sanitize.maxPassed`), 5000 of one field (`sanitize.maxPassedOf`), each whole, of 1 MiB together
  (`sanitize.maxPassedBytes`), those that look like a secret or a serial number first. One more entry gives the number of the
  others, and a finding, `not-shown`, says how many of them may hold a secret. Past 1048576 of them
  (`sanitize.maxPast`) one met twice counts twice. A field's name is cut to 160 bytes (`sanitize.maxPassedField`).
- The names in paths that a run weighs for those texts: 10000 (`sanitize.maxPassedPaths`), of 1 MiB together, and 32 parts of each
  searched for pseudonyms (`sanitize.maxNameParts`). The others count as not shown.
- A metrics file: 64 MiB (`sanitize.maxMetrics`). Past it, exit 2: "the metrics file passes a limit".

## Importing a capture

`roost scaffold` and `roost gaps`, and what serves a capture, import it under `importer.DefaultLimits`
(`start/importer` package):

- Every file it reads, together: 4 GiB.
- Request lines: 1048576.
- One body: 1 GiB (`capdir.MaxBody`).
- Headers: 1024 per answer, 64 KiB per header, 1048576 over all answers.
- Entries a walk of the directory visits: 2097152, at most 64 directories deep (`importer.maxDepth`).
- What the answers hold once imported: 1 GiB.

Past any of these, the capture is refused, and the two commands exit 4. Importing a capture takes about 4.5 times its bytes
of memory.

## Platform trees

`roost check`, and whatever starts a node on a tree, read each platform tree under these bounds (`platform` package):

- Entries the tree holds: 4096 (`platform.maxEntries`), its directories included. A name that starts with `.` is
  skipped, and does not count.
- Files read: 1024 (`platform.maxFiles`), each at most 32 MiB (`platform.maxFile`), 256 MiB in all (`platform.maxTotal`),
  the bounds of a machine file, since a controller that answers thousands of measures binds each in a row of its set and
  a signal of its hardware file.
- The definition of a signal, its `from`: 256 bytes (`signal.maxDefinition`), calls within calls 8 deep (`signal.maxDepth`), 8
  arguments of a call (`signal.maxArgs`) and 20 points of a table (`signal.mostPoints`). What takes more is made of several signals.
- YAML nodes: 2 Mi in one file (`platform.maxFileNodes`), counted before the file is parsed, and 16 Mi in all
  (`platform.maxNodes`). Entries in one mapping or sequence: 32 Ki (`platform.maxWidth`), which holds a set to 32768
  stated rows, and a hardware file to 32768 signals; the sets a bundle selects bind at most 32768 together
  ([below](#binding-a-capture)).

- The texts of a set's `ipmi` `identify`: 64 bytes each.
- The sensor data records of a set's `ipmi` `sdr`: 1024 (`platform.MaxSDRs`), each at most 260 bytes with its header
  (`platform.maxSDR`). Stated by fields, so many take about 1.5 MB and 100 thousand nodes of the set's file, well within its
  bounds.
- The FRU inventory devices of a set's `ipmi` `fru`: 255, by their ids. One has at most 65535 bytes, and where
  it is stated by its areas 2040 in each of them and 255 in each of its records, with no area starting past byte 2040. These
  are the bounds of IPMI itself. Each read of a device whose texts are places reads each of their Redfish resources once: 22 texts
  in a body of 100 KB cost about 1.6 ms a read.
- `alarms` in a hardware file: 256 (`platform.MaxAlarms`), the keys that one fits 1024 (`platform.MaxAlarmFits`), its logs 8, its
  properties 16, `for` 24 h, each of its texts 512 bytes, and one as a whole, as JSON, 4096 bytes (`statekey.MaxText`), which is what a machine
  holds of one that was set or turned off.
- Rules of `limits` in a hardware file: 64 (`platform.maxRules`), and the signals that have limits:
  1024 (`platform.maxLimited`), so that a machine judges a bounded number of them at each second.
- The BIOS enumerations of a set's `staged-settings`: 4096 attributes (`platform.maxEnumerated`) of 256 values each
  (`platform.maxValues`), as long as the set's file has room for. Any other list or map of a capability holds at most 64
  entries (`platform.maxCapEntries`), and a value 512 bytes (`platform.maxCapValue`).
- The delay of an emulation file's line, for each edge: 1 second (`platform.maxLineDelay`), within which a firmware's
  watchdog for its power good waits for the board.
- The drives of an emulation file's recipe: a flash at most 4 GiB (`platform.maxFlash`), an eMMC at most 64 GiB
  (`platform.maxEMMC`), a piece's `from` and the default environment's `at` within an image of 64 GiB, and the flashes
  at most 16 GiB in all (`platform.MaxWritten`). tyto holds the drives it then builds to the same 16 GiB.

- The listings that a PCI layout is made of, or is compared with: 16 (`platform.MaxPCIListings`). `roost pci` reads each as a
  stream, by libhootl's `pci`: at most 64 MiB (`pci.maxBytes`), 64 KiB in one line (`pci.maxLine`) and 16 Ki functions
  (`pci.maxFunctions`). Past
  any of these, the listing is refused by its line, and nothing is written. The listings of one computer have no more functions
  together than one may, each counted once, or they are refused before a layout is made of them. A comparison takes at most
  1024 root buses on either side (`pci.maxRoots`), and prints at most 20 lines for a class of difference (`commands.pciShown`),
  and as many for a guest's own devices.

A layout, a rack and a hall are each at most 64 KiB (`layoutfile.MaxBytes`), 8 Ki YAML nodes, 1 Ki entries in one mapping or
sequence and 8 levels deep. The ranges in one stand for at most 4096 names in all, and a hall has as many racks at most
(`layoutfile.maxNames`), as each thing is compared with all others beside it. A roost has at most 256 racks and 64 halls
(`roostdir.maxRacks`, `roostdir.maxHalls`).

An SNMP table is at most 64 KiB (`snmpfile.MaxBytes`), with at most 8 Ki YAML nodes, 1024 entries in a mapping or sequence and
12 levels of nesting (`snmpfile.maxDepth`). A number that is set does at most 8 acts (`snmpfile.maxActs`), and a roost has at
most 64 tables (`roostdir.maxSNMPTables`).

A plant is at most 64 KiB (`plantfile.MaxBytes`) with the YAML bounds of a layout, and the names of its ranges are at most
65536 in all, as many as a large site has things. A range that pairs is expanded once, however many entries it is paired with. A
roost has at most 64 plants (`roostdir.maxPlants`). What stands in a plant is at most 65536 units (`plantfile.maxUnits`), each
of at most 64 cords (`plantfile.maxCords`).

A plant resolved that comes as JSON from another program is untrusted: `plantfile.Decode` reads at most 16 MiB of it
(`plantfile.MaxPlantBytes`), and at most 65536 units and racks, 256 files of racks, 256 platforms, 256 devices
(`plantfile.maxHeld`) and 64 halls (`plantfile.maxPlantHalls`). In each hall
at most 4096 stands and pods and three times as many aisles, in each file of a rack 4096 slots, manifolds and names that those
serve, and in each physics 4096 parts, supplies and movers (`plantfile.maxItems`) and 64 circuits of coolant. A feed or PDU of a
plant hangs on at most 64 others (`plantfile.mostAbove`). It is resolved again in a time that grows with its size and no faster.

A line of a fan's curve has at most 16 points (`physics.maxPoints`), and a curve that states its parts at most 64
(`physics.maxFollowed`).

A device's file is at most 64 KiB (`physics.MaxDeviceBytes`), 8 Ki YAML nodes, 1 Ki entries in one mapping or sequence and 8
levels deep, and its ranges stand for at most 4096 names, as those of `physics` below. A roost has at most 256 devices
(`roostdir.maxDevices`).

The ranges and lists of a hardware file's `physics` stand for at most 4096 names in all (`physics.maxNames`), as the places of a stream
are compared with all of its fans.

A family's pattern, as the `version` of its `ipmi`, is at most 1 KiB (`profile.maxPattern`). Its OEM commands are at most 128
rows (`profile.maxOEMRows`), each of which may tell of 255 bytes of a request (`profile.maxOEMData`) and answer 247
(`profile.maxOEMAnswer`), as many as fit every framing.

Past any of these, the tree is refused and `roost check` exits 4, naming the entry or file.

## Machines

`roost check`, and whatever starts a node on a machine, read a roost's machine files under these bounds (`machinefile`
package for one file, `roostdir` for them all). A machine that holds a whole service's resource tree is large: thousands of
resources and several MiB. The bounds leave it room to grow several times over.

- One machine file: 32 MiB (`machinefile.MaxBytes`); 2 Mi YAML nodes (`machinefile.maxNodes`), a node for every 16
  bytes, so that the bytes bind first on a file of realistic bodies; 16384 entries in one mapping or sequence, its
  resources and failures included (`machinefile.maxWidth`); 64 levels deep (`machinefile.maxDepth`).
- Machine files: 1024 (`roostdir.maxMachines`), 256 MiB in all (`roostdir.maxMachineTotal`), 16 Mi YAML nodes in all
  (`roostdir.maxMachineNodes`).

A file whose structure could hold more nodes than the bounds leave it is refused before it is parsed, at the cost of a
pass over its bytes ([the model](#the-model)). The machines are read one at a time. On synthetic machines of realistic
bodies, reading one takes up to about 25 times its bytes of memory at its peak, up to some 400 bytes a node, so up to
about 750 MiB for a file at the bounds; once read, a machine holds about 9 times its bytes, some 160 bytes a node.
Machines read are kept for a reading again within 128 MiB of memory (`machinefile.machinesRead`), so one written from a file
of more than about 13 MiB is read again each time it is needed; readings of one file at once share one parse. Past any
bound, the roost is refused and `roost check` exits 4, naming the file.

## Binding a capture

A node started on a tree, and `roost gaps --propose` for each capture it puts into one, binds the capture's places under
these bounds (`start/quantity` package):

- Stated rows: 32768 (`quantity.maxRows`), those of every set the bundle selects together, and the boot progress rows a
  system's power row derives, two at most for each.
- A row's place or source: 1 KiB (`binding.MaxText`); holes in a row: 8 (`binding.maxHoles`).
- Places the rows bind: 65536 (`quantity.maxPlaces`). Paths and pointers tried against the rows: 16 Mi
  (`quantity.maxTries`). A row whose path and pointer hold no hole is tried at that path and pointer alone, so it costs
  a try and a pointer; one with a hole is tried at every path, and at every pointer of each path it matches.

Past any of these, the start is refused, and what `roost gaps` would propose is judged. `tyto roost check` exits 4.

## Authoring aids

`roost scaffold` and `roost gaps` read a capture under the capture directory's bounds
([above](#reading-a-capture-directory)), and bound what they read of the roost and what they write and list
(`characterize` package):

- A directory they read, such as `captures/sanitized`: 4096 entries (`characterize.maxEntries`). Gaps over every capture: 64
  captures (`characterize.maxCaptures`). Past either, the command exits 4.
- Scaffold: 128 files (`characterize.maxFiles`); a tree file at most 32 MiB (`characterize.maxFileBytes`) and 256 MiB in all
  (`characterize.maxTotalBytes`), the platform reader's own bounds; a machine file within [the bounds of
  one](#machines). Past any of these it writes nothing and exits 4. It derives at most 1024 signals
  (`characterize.maxSignals`), leaving any further measures for you to bind.
- A firmware image's version text, as an image, a firmware or a relay names it: 255 bytes (`characterize.imageBytes`, the
  family's own bound on an image's name). A longer one is not read, as if no member gave a name.
- A content type proposed as a form: its type, its subtype and its charset at most 64 characters each. A longer one
  is left for you to write.
- A key in a file they write: 1024 characters before its colon, YAML's bound on an implicit key. A longer one is
  written as an explicit key (`? key` then `: value`), which YAML does not bound (`characterize.maxImplicit`).
- A series (`roost gaps --series`): a `series.yaml` of at most 1 MiB (`seriesfile.MaxBytes`) and 1024 captures
  (`seriesfile.MaxCaptures`), and 1 GiB of bodies read of them all (`characterize.maxSeriesBytes`). Past the first two the file is no
  valid series, exit 2; past the third, exit 4. The bound of 64 captures above is not on it.
- Gaps lists at most 4096 gaps of one capture (`characterize.maxGaps`) and counts the rest as `more`.
- Gaps `--propose` never proposes what would take a file past the bytes or nodes its loader reads it within (a tree
  file's 32 MiB and 2 Mi nodes, a family file's 384 KiB and 64 Ki nodes), a tree past its 256 MiB and 16 Mi nodes, or the roost's
  trees past the 256 MiB a check reads. It sizes a fragment as written at two spaces to a level, as the aids write
  files, the keys on the way to it included, and counts what every capture of the run proposes. What would not fit is
  counted in one judged fragment of that file and class, and a signal is proposed only with its row. Nor does it propose
  a measure's row past the 32768 stated rows a bundle may hold (`quantity.maxRows`), counting the rows of every set the
  bundle selects, two more for each row of a system's power, which may derive its boot progress, and what the run
  proposes, nor past the tries and places the bundle's rows of a pattern leave its rows of one place each; what would
  pass them is counted in one judged fragment of the set. Nor does it propose a signal past the 32768 entries of a
  hardware file's `signals`, or the key work of its tree past what the loader reads. What it reads of the captures the
  set's bundles start, to tell whether each shows a row's place, is at most 64 MiB a run (`characterize.maxServed`), with what
  the captures of the run show of parts' identities, the captures read within twice an import's bytes; past it, the measure or
  the identity is judged.

## The roost's top

`roost check` looks through at most 4096 entries of the roost's own directory (`roostdir.maxTop`), its dotfiles aside, for a
directory or a link that no roost has. Past that it prints a notice that it did not look, and the check goes on.

It reads at most 1024 scenarios (`roostdir.maxScenarios`), 16 MiB in all (`roostdir.maxScenarioTotal`), and 256 platform
trees (`roostdir.maxPlatforms`) of 256 bundles each (`roostdir.maxBundles`). It admits 1024 starts, those of the bundles and
those that scenarios make on another, and as many captures that sets list beside their primary, each a start of its own
(`roostdir.maxVariants`, for each of the two).

It reads at most 64 tool files (`roostdir.maxTools`) of 64 KiB each (`toolfile.MaxBytes`), 1 MiB in all
(`roostdir.maxToolTotal`), beside at most 64 source directories. Of one of those it counts at most 8192 entries, files and
directories (`roostdir.maxSourceEntries`), 64 MiB of files (`roostdir.maxSourceBytes`) and 32 levels of directories
(`roostdir.maxSourceLevels`), and reads no file. It counts at most 256 goldens (`roostdir.maxGoldens`) of 4 MiB each
(`roostdir.MaxGolden`), 64 MiB in all (`roostdir.maxGoldenTotal`), and reads none. Past any of these, `roost check` exits 4.

## The roost's digest

`roost check` and tyto name a roost by the content digest of its tracked
content (`roostdir` package). The walk is bounded above what `roost check` admits, so only a roost the check refuses can
pass a bound:

- Entries, files, directories and links together: 2 Mi (`roostdir.maxDigestEntries`).
- The elements of one name below the roost: 40 (`roostdir.maxDigestDepth`).
- Bytes read, of files and of the names links hold: 5 GiB (`roostdir.maxDigestBytes`), hashed as they stream.

A special file is refused unread. Past any bound the roost is refused in fixed words, and no partial digest is shown.

## A capture's digest

tyto names each sanitized capture of a roost that it serves by the digest of its content (`roostdir` package). Its bounds
are those tyto imports a capture within:

- Entries, files and directories together: 2 Mi (`roostdir.maxCaptureEntries`).
- Bytes read: 4 GiB (`roostdir.maxCaptureBytes`), hashed as they stream.
- Depth: none of its own.

A link or a special file in the capture is refused unread. Past any bound, or at such an entry, no digest is given.

## Rule files and the sanitizer directory

A rule file comes from the binary or from a roost's `sanitizer/` directory. The roost is trusted, so these bounds
keep a mistaken file from exhausting a run; they are not a defence against a crafted one.

### One rule file

- Bytes: 256 KiB (`rules.MaxFile`).
- YAML nodes: 16384 (`rules.maxNodes`); width 2048 (`rules.maxWidth`); depth 6 (`rules.maxDepth`).
- Its name: 1 to 64 bytes of `a-z`, `0-9`, `-` and `_` (`naming.ValidSanitizer`).
- A property name: 128 bytes (`rules.maxProperty`). A type name: 64 bytes (`rules.maxType`).
- A rule's `members`: 64 (`rules.maxMembers`). A `prefix`: 32 bytes (`rules.maxPrefix`).
- `placeholders`: 256 (`rules.maxPlaceholders`), each at most 64 bytes (`rules.maxPlaceholder`).
- `credentialHeaders`: 64 (`rules.maxHeaders`), each at most 64 bytes (`rules.maxHeader`).
- `parts`: 64 (`rules.maxParts`), each pattern at most 512 bytes (`rules.maxPattern`) and compiled to at most 2000
  instructions (`rules.maxProg`), which bound what matching costs for each byte of a string.

### A run's set

- Files named: 16 (`rules.maxNamed`), beside base.
- Rules over all the files: 4096 (`rules.maxRules`), of which suffix rules: 512 (`rules.maxSuffixes`).

### The sanitizer directory

- Rule files: 64 (`roostdir.maxRuleFiles`). Dotfiles are skipped, and do not count.
- Any other entry is refused: a link, a subdirectory, or a file not named `<name>.yaml`.

Past any of these, `roost capture sanitize`, `roost capture verify` and `roost record sanitize` exit 2, naming the rule
file where they can. `roost check` exits 4:

```console
$ roost check r                              # 65 rule files and a dotfile
roost check: sanitizer holds more entries than allowed
$ roost capture verify --in san2 --roost r
roost capture verify: the roost's sanitizer directory is refused
$ roost capture verify --in san2 --roost r --rules site,big   # big.yaml over 256 KiB
roost capture verify: rule file big is refused
$ roost check r
roost check: sanitizer rules: file big is over the byte limit
```

With 64 rule files and the dotfile, `roost check r` exits 0.

### The report reader

`roost capture verify` reads the report beside its input for the rule files listed there:

- at most 1 GiB of it (`sanitize.maxReport`);
- at most 17 entries (`sanitize.maxRecorded`): base and the 16 files a run may name.

It decodes that one member and skips the rest token by token. A report past either bound, or not as a run writes it,
exits 2: "the report beside --in is not usable". It trusts a report that a run wrote within that bound. See
[the sanitize report](reference/sanitize-report.md#how-verify-reads-the-report).

## Record and traces

`roost record` relays everything a client sends and a BMC answers. Its bounds limit what it stores, never what it
relays.

It sets no deadline on a connection, the client's handshake, its wait for a request, and the dial and handshake to the
BMC included: the client's own timeout bounds each, as a client that leaves ends them. A stop ends at once a connection
that waits for a request, and cuts one with a request in flight at its drain's end (300 s by default,
`record.DefaultDrain`). See [record](guides/record.md).

- The read of the client's role, which no client waits for: 2 minutes in all (`record.RoleReadTime`), 64 accounts
  (`record.MaxRoleMembers`) and 1 MiB of one answer (`record.MaxRoleBody`). Past any, the role is unknown.
- What `roost record summarize` tells apart: 65536 endpoints (`record.maxEndpoints`) and 1048576 connections
  (`record.maxConnections`). Past either it exits 2.
- The property names it lists of PATCHes: 512 of a body and of a path (`record.maxProperties`), 64 objects and arrays deep
  (`record.maxPropertyDepth`), from bodies of at most 1 MiB (`record.maxPropertyBody`). Past any, the path's entry says
  `propertiesCut`.
- An answer that `roost record` searches for the BMC's upload targets and its links, as it streams by: 64 objects and arrays
  deep (`record.maxDepth`), past which the search ends; a member's name of 128 bytes (`record.maxKeyBytes`) and a value of 2048
  (`record.maxValBytes`), past which that member is passed over. At most 16 targets are kept (`record.MaxUploadURIs`). A
  target not found is an upload whose body is stored as any other's.
- One body stored: 64 MiB (`record.DefaultLimits`). Bodies stored in all: 4 GiB.
- A request body stored: 1 MiB (`record.MaxBodyStored`). A longer one is only counted.
- Body bytes the disk has not yet taken: 8 MiB a body (`trace.maxPending`) and 128 MiB in all (`trace.maxPendingTotal`), as
  a slow disk holds no client up. Past either, the rest of that body is counted and not stored, and the run exits 10.
- One trace line: 32 MiB (`trace.MaxLine`).
- Per line: 512 header fields per list (`trace.MaxFields`), 512 query parameters (`trace.MaxParams`), 64 multipart
  parts (`trace.MaxParts`), 8 interim answers (`trace.MaxInterim`).
- A whole trace, for the tools that hold one whole: 1048576 lines and 4 GiB (`trace.RunLimits`).
- The pieces a trace's body that is not one JSON document is read in: 16384 (`sanitize.maxPieces`), and 64
  (`sanitize.maxTries`) brackets in one text that start none. What stands past the pieces is redacted, and what stands
  past the brackets is swept as text.
- The bodies in a request's body that are read for its form fields: parts in a part, 2 deep (`sanitize.maxNested`).
- A stamp's rule files: 64 (`stamp.MaxRuleFiles`).
- Client connections at once: 128 (`record.maxConns`). One past it is closed before its TLS handshake and counted lost
  in a gap record, the run says so once in its log, and it exits 10.

A run's trace is held to `trace.RunLimits`. A line's room in it is held once its place is taken, so the bodies of the
answers after it cannot spend it. Once the trace is at its limits the run says so once in its log, and the lines after
are lost: their bodies are removed, a gap record at the trace's end counts them, and the run exits 10. The relay goes on
relaying. A trace reader refuses a trace past its limits.
