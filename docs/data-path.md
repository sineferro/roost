# The data path

A real unit goes in at one end and data that can be shared comes out of the other. Capture is read-only toward the BMC.
Every hop that touches real data writes marked output, and the marker comes off only after a sanitizer's scan is clean.

```
real BMC --capture--> raw capture --sanitize--> sanitized capture --> roost --> check, and tyto's serve
                      (marked, kept) (staged, marked until clean)

client <--record--> real BMC
            \-> raw trace --record sanitize--> stamped trace --record verify--> clean trace
                (marked)                       (still marked)                  (marker removed)
```

`roost capture` runs the sanitize step itself once the capture is complete; `roost capture sanitize` runs it alone on a
raw capture kept from an earlier run.

## Capture

`roost capture` crawls a BMC's Redfish service and writes a capture directory. It is read-only: it sends GET, plus the
session create and logout it needs, and nothing else; a guard refuses any other request before it is sent. It is polite:
it spaces requests, backs off after failures, stops at its caps, and logs out on every exit path. A run that stops
before it is complete is partial and is not sanitized; one whose stop allows it goes on with `--resume`, and is
sanitized once the resumed run completes it.

Capture sanitizes by default, with the key file `--key` names or a key of its own. Only the command line can skip
that, with `--raw`: the settings file refuses a `raw` key, and the environment has no variable for it. The raw
capture is always kept in a roost, so a roost (`--roost` or `ROOST_ROOST`) is required unless both `--raw` and `--out`
are given.

## Record

`roost record` sits between a client and a BMC: a relay on loopback, with a certificate made for the run, forwards the
client's requests and writes a trace of them. It is not read-only: it relays whatever the client sends, writes
included, with the Host header set to the upstream's. After a fixed number of refused logins it stops forwarding any
session create or request with an `Authorization` header, and refuses it instead. `--intent` (`read-only` or `write`)
is required and only declares what the run should have been; `record verify` reports afterwards any write that succeeded in
a trace declared read-only.

The trace holds each exchange as sent: method, raw and templated path, query, every header with its value, status,
timings, and body hashes and sizes, with the bodies in sidecar files under caps. A raw trace therefore holds the
client's credentials. It is marked and must be sanitized before it is shared. Its format is in
[reference/trace-format.md](reference/trace-format.md).

## What raw means, and the marker

Raw output holds real names, addresses, serials and secrets. It is marked with an `UNSANITIZED` file in its directory.

1. Capture and record create the marker with the output, as its first file, before any real value is written.
2. Sanitizing never edits the raw output. It writes a new output, marked, and scans it where it is written. A default
   output is staged and moved to its destination after a clean run. A run with findings leaves the output marked and
   says where.
3. A capture output loses its marker when the sanitizer's scan finds nothing. A trace output is different: the sanitizer
   writes it with a fresh marker and stamps it, and `record verify` removes the marker, and only from a stamped output
   that is unchanged, holds only what the trace names, and whose marker the sanitizer wrote.
   Of a trace with no stamp `record verify` says that it cannot vouch for it.
4. `capture verify` runs the scan alone over a sanitized capture and writes nothing. Without the run's report beside the
   capture it says that it cannot vouch for it.
5. A run that fails after the marker went puts it back.
6. `tyto serve` refuses a capture that carries a marker, in its directory, in one below it or in any above it.

A raw output inside a git work tree must be a path git ignores; a run refuses one that is not, before it writes.

## Sanitize

Stages, in order: collect the original identifiers (serials, addresses, names, UUIDs, tokens) by shape and by where they
sit; draw a pseudonym for each and settle what is kept, shifted or dropped; sweep the originals out of bodies,
headers, free text and log entries; scan what was written for anything still found, plus the operator's denylist;
write the report of counts, drops, what was kept in place (by location, never value), the rule files applied, and
findings.

Rule files say how a property is treated by its name. `base`, which is built in, always applies. A family adds the rule
files its captures apply, and `--rules` adds more, each from the roost's `sanitizer/` directory; a roost's rule file
may only make sanitizing stricter. The report lists each file it applied with its SHA-256 digest. `capture verify`,
given the output with its report beside it, applies the same files and refuses (exit 2) a roost or family file whose
digest has changed; `base` is not compared, so an output made by an older build still verifies. The version of
`base` is told where it differs: rules that a newer build added have not been applied to an older output, so sanitize it again
from the raw capture, and an output of a newer build is best verified with that build. `capture verify`, `roost gaps` and
`roost scaffold` say so in one line, with the number of the outputs where there are more, and their exit codes are as they
would be without it.

`base` carries public vocabulary taken from vendors' published documentation, such as attribute names and support and
download hosts. Other vendors' public names are welcome as additions, as are field reports of names the rules miss.

### Keys and pseudonyms

Pseudonyms are keyed. By default a run draws a fresh 32-byte key and throws it away, so its pseudonyms cannot be
matched afterwards. With `--key`, a 32-byte key file the operator holds, private to its owner and outside any git work
tree, the same key gives the same pseudonym for the same original, so captures of one fleet stay consistent. The
identity map says which original became which pseudonym and holds originals: it is raw data, written only on request
(`--emit-map`), to a new directory outside the output. Only a run given the key that wrote a map can read it back with
`--map-in`, so the map of a run with no key can never be.

The report, a sanitized capture and a sanitized trace each say under `pseudonyms` by which `scheme` theirs were drawn. The
report alone says by which key, as `keyId`: the id tells nothing of the key, but it is the same in every report of that key, so
whoever gets two of them learns that one key made both. Outputs that agree on both have the same pseudonym for the same
original, in every release that has the scheme, with seven exceptions. A serial number has another form in the sanitized
output of the tools that a server runs on itself. `replace-oui` gives a MAC address another, and `time-shift` a time. A
pseudonym that a run cannot take, since it is an original of that run or another original's already, is drawn again, and so
is that of a serial number where the scan would report the first; `--map-in` with the earlier run's map refuses such a run
rather than let the two differ. An IPv4 address has one of 508 numbers, so it is drawn again often. Addresses
of one /24 stay together in one of two reserved networks until it fills up, and two subnets may become one, so read no
machine's network layout from a sanitized capture. No two pseudonyms
prove one original: a short one may fall to two. A serial number that is written with blanks at its ends has another in an output
of a release up to v0.4.1, as below. And a GUID has another in an output of a release up to v0.4.1, as below, unless
no MAC address is in it and it is written in a row and in lower case.

A serial number keeps its shape, a letter for each letter and a digit for each digit, but for a GUID made from a MAC address, as
below. One that is padded to a width, as some places write it, with blanks, control characters such as NUL, or 0xFF (`U+00FF`,
`U+FFFD`), is drawn without them, so it has one pseudonym in every place, and so have a name, an address and the other
identifiers. The padding stays as it is around it, and the width with it, but where a letter beyond ASCII takes one of fewer
bytes. A value that a client reads as hex stays hex:

- a GUID of 64 bits, as InfiniBand's are: 16 hex digits in a row, in four groups or in eight pairs, joined by colons or by
  dashes, in either case and with or without `0x` or `0X` before them. The number has one pseudonym, whatever its spelling, and
  each place keeps its own. Once a member tells a GUID that has a letter among its digits, it is replaced wherever else the
  capture has it, in any of these spellings. A MAC address that the capture tells has the GUIDs that may be made from it, as
  below, replaced so too, though no member tells them;
- a name of a disk or namespace that says its kind: `naa.`, `eui.` or `wwn-0x` before 16 or 32 hex digits;
- pairs of hex digits joined by colons, as a certificate's number is written, or eight pairs or more joined by dashes. Eight are
  drawn as a GUID is, since nothing tells a certificate's number of 64 bits from one.

Any other form is a serial like another, and draws its own. So is a serial number of 16 decimal digits, which stays one: its
pseudonym is that of the GUID of the same digits, should there be one.

A GUID is often its card's MAC address with `fffe` or `0300` in the middle, as digits 7 to 10. Its pseudonym is then the
address's pseudonym with the same in the middle, whether or not the capture shows the address, so a client that relates the two
still can, and captures of one key agree. It keeps the maker's half as the address does, and `replace-oui` replaces that in
both. So does a serial number of 16 hex digits, a letter among them, that is no GUID and happens to have `fffe` or `0300` there:
it keeps its first six digits. What address is in a GUID is read from it alone:

- with `0300`, the digits around it;
- with `fffe`, the same, but that the bit `0x02` of the first octet, which some makers turn, is cleared where it is set, and set
  again in the pseudonym. A card's own address has the bit clear. One that was given locally has it set, and is not found so:
  its GUID with `fffe` has the pseudonym of another address in it, and is related to nothing.

Each address is drawn by itself, so a card whose addresses follow one another has pseudonyms that do not. That is meant: a kept
distance would tell which addresses are of one card, and whoever knows one would have the others.

Three kinds are drawn as any other GUID: one of decimal digits alone, which may be a serial number; one with no address but
zeros or another digit repeated around the middle; and one of which a rule keeps a longer prefix than the address does. So is
one whose pseudonym is an original of the run, or taken. An address in a GUID that the run does not show takes no pseudonym from
one that it shows, and is drawn again itself. With `--map-in`, a GUID that the map has stays, and one that it lacks follows the
address that it has.

A GUID in the output of the tools that a server runs on itself agrees with a capture's where a MAC address is in it so. There an
address that the output shows is found in a GUID by its digits too, so one given locally keeps its relation there alone. Any other
GUID is drawn apart in that output.

A capture sanitized before a form stayed hex shows other letters there, and for the `0x` another digit and letter, and nothing
in it says what they were: sanitize the raw capture again to have them hex. One sanitized before a GUID had one pseudonym in
every spelling shows another for each: that of the digits in a row and in lower case, with `0x` or without, is as it was where
no MAC address is in it, and all others are new. So does one from before blanks were no part of a serial number, for one that
has some. Sanitize it again to have them agree. With `--map-in`, a map from then keeps the pseudonyms it gave, each for the
spelling it has, the blanks included; a spelling that it lacks gets the new one.

A clean report is necessary to share and not sufficient: read it.

## Where outputs live

Raw output stays at git-ignored paths. A capture's raw directory is kept in its roost's `captures/raw/`, unless `--raw`
and `--out` name another place. A clean sanitized capture is moved into the roost's `captures/sanitized/` with its report
beside it; one with findings stays staged in `captures/raw/`, marked. A trace goes to `--out`, or to `captures/raw/` at
the root of the git work tree. The guides to [capturing a BMC](guides/capture.md) and
[recording a client](guides/record.md) give every flag and path.

## From the roost on

A set of a platform tree names the sanitized captures it is made from, `captures/sanitized/<name>`, the first the primary,
and may tag each with the host's power, named states and a unit. A capture may declare the answers in it that strict JSON
refuses, which are served as captured and read for nothing else; see
[the roost reference](reference/roost.md#controller-sets-controllerscontrollerlevelyaml).

`roost check` reads no capture: it holds the names and the tags to the roost's files. `roost scaffold` and `roost gaps`
read one, only after its report verifies. tyto reads them when it checks a roost and when it serves one. It refuses a
capture that carries a marker. [tyto's own page](https://github.com/sineferro/tyto/blob/main/docs/data-path.md) goes on
from there.
