# How it works, and why this way

This page says how the mechanisms a contributor is most likely to trip on work: what each guarantees, why it is built
that way, and what breaks if it is "simplified". [Design decisions](design-decisions.md) says what roost holds to; this
page says how the code keeps it. Each section is a summary: the precise contract is in the package doc comment it links
to, and wins where the two differ.

## Time: the clock

**Guarantee.** No logic reads the wall clock. Time comes from [package
clock](https://github.com/sineferro/libhootl/blob/main/clock/doc.go) of libhootl, and an advance of a test's `Driven` steps
through every instant a timer falls due on its way.

Why it steps, and how a test waits before it advances, are in libhootl's
[notes](https://github.com/sineferro/libhootl/blob/main/docs/implementation-notes.md#a-clock-that-is-advanced-clock) and its
[guide to such tests](https://github.com/sineferro/libhootl/blob/main/docs/guides/tests.md).

## Waiting on events, and the testhooks tag

**Guarantee.** A test waits on an event, never on time. Where the code has no event to wait on, a hook supplies one,
compiled in only under the `testhooks` build tag: an untagged `hook.go` holds the no-op the release links, and a tagged
`hook_testhooks.go` holds the hook and the exported setter that other packages' tests call. A function or a bound that
only the package's own tests replace is declared the same way: plain in `hook.go`, a variable in `hook_testhooks.go`. No
hook may reach the untagged binary.

**Why.** A sleep is either too short on a loaded machine or wasted on an idle one; an event is exact. A hook in the
release build would be a seam into timing and state that users run but no user needs.

**Trap.** Tests run tagged; only the tests in `!testhooks` files run again untagged, because the release is untagged.
A test that needs a hook goes in a file tagged `testhooks`; one left untagged fails to build in the untagged lint and
vet. See
[development.md](development.md#the-testhooks-tag-and-the-release-build).

## Wire bytes: wire

**Guarantee.** Capture and record speak HTTP/1.1 through libhootl's
[wire](https://github.com/sineferro/libhootl/blob/main/net/wire/doc.go), byte for byte and bounded.

**Why.** `net/http` changes the case and the order of headers and adds some, so it cannot record a BMC's bytes. tyto serves with
wire too.

**Trap.** Swapping in `net/http` "for simplicity" silently changes every recorded header. What else is easy to get wrong is in
[libhootl's notes](https://github.com/sineferro/libhootl/blob/main/docs/implementation-notes.md#http-as-it-was-sent-netwire).

## One bounded parse path per input

**Guarantee.** Each kind of input has one reader, bounded by bytes and by count: hand-written YAML through
[yamlfile](../yamlfile/doc.go); BMC bodies through the decoders of libhootl's
[redfish](https://github.com/sineferro/libhootl/blob/main/redfish/redfish.go); a capture directory's own JSON through
[internal/strictjson](../internal/strictjson/strictjson.go).

**Why.** A bound is only as good as the path that skips it. The second reader is the one nobody fuzzes, and the one a
malfunctioning BMC's endless body finds.

**Trap.** "Just unmarshal it" in a new place, a test fixture builder included, is a second, unbounded path. Add to the
existing reader instead. The limits themselves are listed in [bounds.md](bounds.md).

## The trace writer's holds

**Guarantee.** A recording run's trace stays within the limits every tool that reads a trace whole takes. A line's
bytes of the trace are held once its place in the queue is taken, sized for the bodies it will name, so the bodies of
answers after it cannot spend them. Past the limit the lines after are lost, counted in a gap record at the trace's
end, and their bodies removed. See [package record](../internal/record/doc.go) and `Hold` in
[internal/trace](../internal/trace/writer.go).

**Why.** A body is stored as it streams, but its line waits for the writer. When bytes went to whatever reached the
writer first, the bodies of later answers spent the room earlier lines needed, and under load a run kept none of its
lines. The writer also keeps room past the limit for the gap and stop records, so a full trace still says what it lost.

**Trap.** Taking a line's bytes when the writer reaches it, rather than when its place is taken, brings the starvation
back. So does sizing a place without the upload parts its line will name: the line comes out larger than its hold, and a
second hold races the bodies after it.

## Raw-data flow

**Guarantee.** Raw output is marked by an `UNSANITIZED` file, its first file, written before any real value. The
marker comes off only after a clean scan, and a run that fails after that puts it back. A marker rewritten in place is
renamed over the old one, never removed and written again. Pseudonyms are drawn from a keyed HMAC, the same in every
file of a run. See [data-path.md](data-path.md#what-raw-means-and-the-marker), [security.md](security.md) and
[marker](../format/marker/doc.go).

**Why.** `tyto serve` refuses marked input, so the marker is what keeps raw data from being served by mistake; the only
unmarked output is one a scan has passed.

**Trap.** Removing and recreating a marker leaves an instant with none, which a crash makes permanent; removing it
before the output is complete unmarks what was never scanned.

## The sanitizer's two readings

**Guarantee.** No output is written before every input was read. The sanitizer collects the originals of all of a run's files,
draws one pseudonym for each, sweeps them out of every file, and then scans what it wrote. Only when that scan finds nothing
does the marker come off. See [package sanitize](../sanitize/doc.go), which names the file
of each stage, and [data-path.md](data-path.md#sanitize).

**Why.** A serial number that a rule finds in one file stands in the free text of another, where no rule could know it. The scan
goes by shape and by name, as `capture verify` does with the output alone, so it can find what collecting missed. What
the run knows besides never makes it laxer than `verify`.

**Trap.** Replacing a value where it is met, in one pass, leaves it in every file already written. Using what the
sweep did to excuse a text from the scan would have the two agree on a mistake, and `verify` would then find more than
sanitize did.

## Resuming a capture

**Guarantee.** A resumed run goes on as the first would have. While a capture can still be resumed, a
[journal](../internal/journal/journal.go) beside its lines keeps what no line can rebuild: the settings, the counters and the
sessions still open on the BMC. It never holds a credential, only a digest by which a run knows one again. A resume takes the
directory's lock, holds the target to the recorded one, and refuses a capture of another build.

A login is counted in the journal before it is sent, at the cost of one more journal, synced and renamed, for each login. Until
its answer is in a line, a kill would leave a session on the BMC that nothing tells of. The count of an earlier run never goes
down, as no run can see such a session end.

**Why.** The order of a crawl and what it skips are decided by the code. Two builds in one capture would give a directory that
neither would have written.

A kill at any point leaves a capture that can be resumed. A loss of power may not: the journal and `capture.json` are whole
after one, but lines and bodies are not synced as they are written, and the last of them may be missing. A resume then
finds the journal ahead of the lines, or a body that is not as its line says, and refuses the capture rather than go on
from it. Capture the BMC again. A recorded trace is not synced either, and one cut short has no stop record.

**Trap.** A new setting or counter that changes what a run sends belongs in the journal. Left out, a resume starts it afresh
and spends its cap twice. Every kind of stop is one that can be resumed or one that ends the capture: a new one has to say which.

## The program behind the commands

**Guarantee.** The commands are one set of tables in [package commands](../program/commands/doc.go), which a program
binds under its own name and variable prefix ([config.Program](../program/config/program.go)). Their help and errors say
`{program}`, `{roost}` and `{env}`, filled as they are printed, so `roost capture` and `tyto capture` are one command,
and so are `roost gaps` and `tyto roost gaps`, but that tyto gives the second the function that starts a node.

**Why.** Two copies of a command that guards raw data would drift, and the drift would show as a leak.

**Trap.** Writing a program's name into a flag's help or an error shows the wrong name in the other program. Tests in
`commands` and `cmd/roost` fail on it.

## Test layout

**Guarantee.** `x_test.go` and `x_<aspect>_test.go` test `x.go`. Composition and end-to-end tests live in a test-only
`<package>/e2e`, named for the behaviour they pin (`capture/e2e`, `internal/record/e2e`, `sanitize/e2e`). Helpers that several
packages need are under `testing/`.

**Why.** A reader looking for what pins `x.go` finds it beside it, and a composition test sees only the exported API, as
a user does.
