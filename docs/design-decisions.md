# Design decisions

Why roost is built the way it is. Each entry states a choice a reader or contributor might question, and the reason for
it. The pages that say what the pieces are come first: [concepts](concepts.md), [the data path](data-path.md),
[security](security.md) and [bounds](bounds.md). [How it works, and why this way](implementation-notes.md) says how the
code keeps these choices, mechanism by mechanism.

## Two repositories

**The data tools stand apart from the simulator.** Whoever captures a unit needs neither a simulator nor its
dependencies, and a roost outlives any one release of either. So this module holds the formats, their readers and the
tools that write them, and [tyto](https://github.com/sineferro/tyto) imports it. It never imports tyto.

**One reader for each format, here.** tyto reads captures and roosts with this module's packages, so the two programs
cannot come to disagree on what a file means.

**`roost check` says what it did not check.** Whether a node can be modelled is for the simulator to say. A check that
passed in silence would read as more than it is, so each pass counts what is left to `tyto roost check`.

**Characterizing needs no simulator.** `roost scaffold` and `roost gaps` work on captures and files, so whoever holds the
captures can write the roost with this program alone. What only a started node can tell is left to tyto: it passes the
function that starts one, and without it `roost gaps --propose` says on standard error that none was started.

**roost checks what is possible, and tyto checks what it can do.** A file here is held to its form, to the files it names, to
the specifications and to what no machine can be. Whether the simulator can do what it says is no question of the format, and
no reader here asks it: not of a cipher suite that a family states or a scenario logs in with, nor of the chips, pins and
layouts of an [emulated board](reference/roost.md#emulationcontrolleryaml). tyto holds the one table of each and tells of what
it lacks, with the file and the pointer, in `tyto roost check` and at a node's start. What a family states of its controller
is a fact, which a node does without and remarks on where it can; a recipe or a step asks for something to be done, and is
refused. So a part that tyto comes to play needs no release here, and nothing stated is passed over in silence. A new kind of
part is a change here, since the keys that a kind takes are the format's.

**A folder says who a package is for.** The files of a roost and a capture are read under `format/`, what a command line is made
of lies under `program/`, and what tyto does not need under `internal/`. So the top of the module shows what it does, and the
root holds no Go file. See [architecture](architecture.md).

**The format has roost's name, and its old one is read for good.** The files said `tyto/v1` while the tools were a part of
tyto. The name changed before roost's first release, when it cost least, and the format did not, so a file of either name
reads the same: [an old roost](guides/old-roost.md). What a file says of the tool that made it is no part of the
format: a marker, a capture and a trace name `roost capture` or `roost record` and the version of roost, whichever program ran
it, and a reader takes the names that an older tyto wrote for the same tools.

**The form of data on hardware is defined here.** A program whose own file says what a roost's file says too, as a PCI
function's numbers or a link's speed, writes it as roost does, whether or not it links roost. So a change to such a key reaches
files that no check of roost's reads. What is for one program alone is that program's to define.

## Data over code

**Differences between machines are data.** Redfish facts live in code and the built-in `dmtf` baseline; machine facts
(resource ids, relay prefixes, member names, header and ETag forms, key formats, levels) live in configuration with
generic defaults; anything tied to a named product, controller family or site lives only in a roost. A branch per
vendor grows with every product and is proved only on that product; a parameter is checked once, on every machine. See
[three layers](concepts.md#three-layers).

**Behaviour arrives as capabilities.** A capability is named for what it does, never for who does it. It is off unless
a platform tree names it, and it takes parameters. When two machines differ in a behaviour, they differ in a
parameter; when no parameter can say the difference, the capability is widened or a new one added. Each capability is
proved on an artificial machine in a test roost. Its name and parameters are here, and its behaviour in tyto. See
[capabilities](reference/capabilities.md).

**Families layer over a baseline.** A family names the baseline it starts from and declares only how it differs. So a
family file stays short, and a new standard behaviour reaches every family through the baseline.

**A firmware level can change the tree, not only versions.** Each controller level has its own capture, and a bundle
selects one level per controller; it never patches documents. Firmware goes live only on the reset that realises it, and
a partly activated machine is a real state. A platform tree lists each controller's levels in order: tyto never compares
version strings, since a version string carries no order tyto could rely on.

**Physics is numbers here and equations elsewhere.** The block `physics` has a machine's watts, heat capacities and flows, in units that
a data sheet uses, and hands them on in SI units. Which equation takes them is for the program that works by them, so roost has none,
and links nothing that has. It fills in what a file leaves out and marks each such number: a silent 0 would be a claim, as that a
part's cooling does not follow the flow. The signals that go in and come out are named in the block and not in an expression, so
that a machine without a model of heat reads as it did, and one signal is told by one thing.

**A fan's curve is an expression of a signal, and errs to the fast side.** What a controller does with a temperature is no physics, so
it stands with the signals, which a machine without the block has too. A table's values never fall, so that its last point is the safe
one for a reading that is missing, without a key that says so and that a file could forget. There is no loop that holds a temperature
(PID): it has a state of its own and numbers that are seldom published, and a curve that waits before it falls comes to rest.

## Roosts

**A roost is a kind of repository, not one repository.** Characterization data from real units is a site's own and
usually private; this repository is public. So the data lives beside its captures in a roost the site keeps, and there
can be any number of them. The artificial roost of roost's own tests, `testing/roost/`, is one of them. See
[roosts](concepts.md#roosts) and [your first roost](guides/first-roost.md).

**The roost format is versioned.** Roosts outlive releases, so roost aims for one that `roost check` passes under
one release to pass under every later one: the format grows only by optional keys, new kinds of file and new words in
closed lists. That is an aim, not a guarantee. A change it cannot absorb takes a new format version and a migration
path. The rule, and what it does not cover, is in [compatibility](reference/roost.md#compatibility).

**Decoding is strict.** Every hand-written file goes through one bounded, strict YAML reader: no anchors, aliases, merge
keys or custom tags, no unknown or duplicate keys. A misspelt key is refused, not ignored, so a mistake shows at `roost
check` and not as a quiet default in a run. An older release refuses a roost that uses something newer, whole, rather than
reading part of it. Files the tools write for themselves are JSON, read as strictly.

**Absence is the only way to ask for a default.** A written zero or empty value where leaving the key out means the
default is refused, so a file never holds two spellings of one meaning.

**Errors about a file name the file and a fixed reason.** They never quote a key or value, since both are file content
and file content can be real data.

**Machine files and scenarios are plain data.** They hold no template language and no expressions. Every check over them
is a fixed function with fixed bounds; expansion and evaluation are where unbounded work and bound holes hide.
Repetition is the job of tooling that writes the files, not of what reads them. A layout, a rack and a hall are the
exception: they are written by hand and are all repetition, so a name in them may have a range, a list of whole numbers
with a bound on how many it stands for. There is still no expression.

**Capture and sanitize are tested in Go, not by scenarios.** A scenario sees an exit code, standard output and a node's answers,
and most of what those tools must prove is in standard error, in files or in what was sent. Scenario keys for it were tried
and removed, as they cost more code than they saved.

**A machine file is an independent oracle.** It states, as plain data, the resources and answer forms a machine should
give. Fixture builders, tests and `roost check` read it, so a fixture stays independent of the simulator it checks.

## The threat model and bounds

**A BMC malfunctions; it is not an adversary.** A broken BMC sends huge or endless bodies, malformed JSON, links that
loop or nothing at all. roost defends against that fully. Input crafted to defeat the sanitizer is out of scope:
defending against it costs far more than the realistic risk, and the roost and the operator are trusted anyway. The hard
line is that no real secret leaks from realistic BMC output. See [the threat model](security.md#threat-model).

**Every input is bounded, by count and by bytes.** A count cap alone is not enough: a chain of large items under the
count can still exhaust memory. Each bound, its value and what happens past it are in [bounds](bounds.md).

**One parse path per format.** Every format roost reads has one definition, one bounded reader and one writer. A second
reader, however small, is an unbounded path waiting to be used.

**Errors use fixed words.** An error that quotes what a BMC sent carries a real value into logs and bug reports. Errors
are matched with `errors.Is` and say what went wrong, never with what. A refusal of a hand-written YAML file does name
its line and its key, which are its author's own, and still no value.

**Logout runs on every exit path.** A session left open on a BMC uses one of its few slots and is a leak of its own, so
logout is deferred and runs on errors, signals and panics, and when the reader of the log has gone.

**A run removes only what it made.** Cleanup that removes parents it saw missing can remove what another run, or the
operator, put there.

## Raw data stays on the machine

**Capture sanitizes by default.** Only `--raw` on the command line skips it. An environment variable or a settings file
is easy to leave set and forget; a flag is typed each time.

**Raw output is marked, and the marker comes off last.** An `UNSANITIZED` file marks raw output. It is removed only as
the last write of a run whose output is complete and clean, so an unmarked output never holds an open finding, and `tyto
serve` refuses marked input. See [the marker](data-path.md#what-raw-means-and-the-marker).

**Raw output is written where git ignores it.** Raw files are created readable by their owner alone, only at a new path,
and inside a work tree only where git ignores them. A capture cannot be committed by accident.

**Capture redacts credentials as it writes.** Credential headers and the password field are redacted in what it records,
so the secrets it logged in with do not sit in its raw output. A password that is a common word or number cannot be told
from the BMC's own data: replacing it everywhere would break numbers, links and serial numbers, so it is replaced only as a
word of a text, and the run warns. A raw capture is still raw: it holds every identifier the
BMC sent, and is treated as [security](security.md#assets) says.

**Pseudonyms are keyed and consistent.** Each identifier is replaced by an HMAC-drawn pseudonym, the same one in every
file and notation, so a sanitized capture still serves: links, relations and joins survive. Pseudonyms fall in reserved
documentation ranges so they are recognisable without the key. A run given no key draws its own and throws it away, so
its pseudonyms cannot be matched later; a key given for pseudonyms that agree across runs is never kept in a work tree,
since with it a guessed original can be confirmed.

**A pseudonym tells no distance.** A card's MAC addresses follow one another, and their pseudonyms do not. `identity` can keep the
distances, for a simulator that makes up new machines, and the sanitizer never asks for it: from one known address
they would give away the rest of the card's.

**Findings are named by place, never by value.** The report and `capture verify` say which file, pointer and class a
finding has. A report that quoted the value would spread it.

**Verify needs no key.** `capture verify` scans an output on its own, so whoever holds a capture can check it before
they share it. Sanitize runs the same final scan on what it writes and is never laxer than verify.

**A roost's sanitizer rules may only tighten.** A roost rule can make a property more protected, never less: a rule that
kept original bytes would switch off the checks that catch what no rule foresaw.

**What a tool printed is redacted unless it is known.** The formats of `lspci`, `lshw`, `dmidecode` and `/sys/devices` belong to
others and change without notice. So text that no reader knows is redacted and counted, and what a maker or a site wrote is kept
and listed in the report for a person to read. A new version of a tool then costs data, not a leak.

**Capture is read-only toward the BMC.** It sends GET and the session create and logout it needs; a guard refuses
anything else before it is sent. Characterizing a unit must never change it.

**roost reads its own formats.** The sanitizer takes only captures and traces that roost's tools wrote, plus the
outside forms that [concepts](concepts.md#what-roost-reads) names. Every reader is one more parse path to bound and test;
foreign formats are converted outside roost or recaptured.

## Determinism

**No logic reads the wall clock.** Time comes through libhootl's `clock`. A test drives a `clock.Driven` and advances
it only once the code under test is waiting, so tests wait on events, never on time, and do not flake. The
`testing/synctest` bubble is used only to bound timers that cannot take an injected clock.

**No `math/rand`.** Pseudonyms are drawn by an HMAC over the run's key and the original, so the same key repeats the
same draws. The key itself, where none is given, comes from the system's random source.

## Testing

**Tests come first, and fail on an assertion before the code exists.** A test that fails only to compile proves nothing
about the behaviour.

**Each behaviour has a test that fails when it breaks.** A positive test, a negative one, or both where each catches
what the other misses. A test that restates the code, or only mirrors its partner, earns no place.

**Unit tests sit beside their code; composition tests apart.** `x_test.go` tests `x.go`, and
`x_<aspect>_test.go` one side of it where one file would be too long. A package's end-to-end and composition tests live in a test-only `<package>/e2e`, named for the behaviour they pin, such as `capture/e2e`. A test
never keeps its own copy of a rule another package owns; it uses that package's code.

**Fixtures apply exactly the tool's rules.** A fixture builder that copies a rule drifts from it and then lies. The
capture-directory and trace fixtures are what capture and record write when they run, in the test process, against a
synthetic BMC answering from a public DMTF mockup.

**The release build carries no test hooks.** Hooks compile in only under the `testhooks` tag. Tests run with the tag;
the tests of what only the release build does run without it, because the release binary is the untagged one.

**Fuzz what reads untrusted bytes.** Native fuzz targets cover the parsers, decoders and guards that read BMC output,
roosts, captures or user input, seeded from their table cases; their findings stay as seeds. Tools that read only the
repository's own files are not fuzzed.

**A flaky test is a bug.** It is fixed and proved over hundreds of runs, never rerun until green.

See [development](development.md) for how these run.

## Dependencies and interfaces

**The standard library first, then the de facto library for the job.** Cobra for the command line, the de facto YAML
library under one strict reader, `os.Root` for confined file access. A dependency is less code to own. Custom code needs
a stated reason, and the few there are say so in their package comment: libhootl's `wire` exists because `net/http`
canonicalises headers that must be recorded byte for byte; the sanitizer reads Prometheus metrics text with its own
bounded reader so that there is one parse path and a short module list.

**What describes no hardware and other projects need too is in [libhootl](https://github.com/sineferro/libhootl).**
The clock, HTTP kept byte for byte, the removal of known secrets and the like are changed there, once, and not copied here.
What describes hardware is here, and libhootl never imports it.

**roost's interfaces are the command line and the formats.** Each is versioned on its own. A change one cannot absorb
takes a new version; none is promised forever. The Go packages are public because tyto needs them, and they change with
it. [Compatibility](compatibility.md) says what holds and what does not.

## Unix only

roost builds for Linux, macOS and the BSDs, and only for them. It relies on unix mechanisms throughout: `flock` on a
capture directory, owner-only file modes for raw data and keys, and the kernel's path rules for where raw output may be
written. One family of systems keeps each of those exact, with no second code path to test.
