# Security

roost handles real BMC data: it reads a machine's, and writes what can be shared of it. This page says what it protects,
against what, and where the lines are drawn. Read it before you capture a BMC.

## Assets

| Asset | Why it matters |
|---|---|
| Credentials | A BMC login grants control of the machine |
| Identifiers | Serials, MAC and IP addresses, hostnames, UUIDs, certificates. They identify a real machine and site |
| The sanitizer key | Seeds the pseudonyms; with it, a guessed original can be confirmed. A keyless run discards it |
| Raw captures and traces | All of the above, unsanitized |

## Threat model

- **A BMC malfunctions; it is not an adversary.** A broken BMC sends huge or endless bodies, malformed JSON, odd headers,
  links that loop, or nothing at all. roost bounds every input by count and by bytes, gives up on a BMC that stops
  answering, parses strictly, reports in fixed words that quote nothing of what it read but [a path in a capture's
  log](#boundaries), and logs out on every exit path.
- **The sanitizer's hard line is that no real secret leaks from realistic BMC output.** Input crafted to defeat it
  (tokens shaped like its markers, values built to slip past its recall, bodies built to burn its CPU) is out of scope.
- **A roost is trusted.** The site that runs it writes it. Its files are still read through one bounded, strict reader,
  so a mistake in one is refused with words that name the file, not misread.
- **The operator is trusted.** roost does not defend against someone who already controls the machine it runs on.

## Boundaries

- **Capture is read-only.** It sends GET and the session create and logout it needs; a guard refuses anything else
  before it is sent. Credential headers and the password field are redacted in what it writes, and so is each copy, in a
  body or elsewhere, of the password, of a session token, and of another credential that a header gave: a cookie's or a
  challenge's value of eight characters or more with a letter and a digit, or of sixteen digits. Of a password that is a
  common word or number, a copy may be left where it reads as the BMC's own data, and the run [warns of
  it](guides/capture.md#before-you-start). The session is logged out on every exit path. It verifies the BMC's
  certificate, or holds it to a pin (`--tls-fingerprint`) that fixes which BMC it talks to; `--insecure` alone takes
  it unverified.
- **Record is not.** It relays what the client sends and writes each header verbatim, `Authorization`, `X-Auth-Token` and
  `Cookie` included, and stores bodies, passwords included. A raw trace holds the client's credentials until it is
  sanitized.
- **Record sends requests of its own.** Once the client's credentials are seen to work, the relay reads the BMC's accounts
  with the client's session token or Basic credentials, by GET alone and once in a run, to learn the client's role. The
  trace then holds the BMC's account names and roles, whatever the client asked for. [record.md](guides/record.md#record)
  says which requests.
- **The recording proxy listens on loopback alone.** Whoever can reach it can reach the BMC through it. It serves with a
  certificate made for the run.
- **Raw output is marked.** An `UNSANITIZED` file marks it, and it comes off only as [data-path.md](data-path.md)
  describes. `tyto serve` refuses marked input. Output files are created readable by their owner alone, and only at a new
  path; inside a git work tree a raw output must be at a path git ignores.
- **Inputs.** roost reads its own formats, and the outside forms that [concepts.md](concepts.md#what-roost-reads) names.

- **The log of a capture is raw.** It goes to standard error alone. Where the run goes on without a resource, which
  answered 401 or gave no links, a warning names its path, since that is what you need to look into it on your BMC. The
  path is the BMC's own, at most 2 KiB, with each secret the run knows of redacted, but a serial or a name in it is not.
  No other line holds what a BMC sent but the certificate's fingerprint. Keep such a log as you keep the raw capture, and
  give the line's `seq`, its number in `requests.jsonl`, in place of the path when you report one.

## Malformed-input rules

`CLAUDE.md` lists the rules. Their reasons: an error that echoes a BMC's bytes carries a real value into logs and bug
reports; a count cap alone once let a chain of large links exhaust memory; a second, unbounded parse path is a hole; a
session left open on a BMC is a leak of its own; and a run that removes more than it made can remove what it should
not.

## Before you share a capture

1. Read the sanitize report: counts, drops, what was kept in place, findings, and above all `kept`, the texts of the output that
   no rule knows. A run with no finding and a long `kept` is not done until you have read it.
2. Run `roost capture verify --in <output>`, with the report beside the output, or `roost record verify <output>` for a trace,
   and check that it exits 0 and does not say that it cannot vouch for the output. `capture verify` does not compare the
   capture with the report's `outputSha256`: compare them yourself if the capture may have been changed after its run.
3. Confirm no `UNSANITIZED` marker remains in the directory (a trace output keeps it until `record verify` is clean).
4. [The map of variables](reference/sanitize-map.md) beside a capture holds no original and may go with it. If you
   [filled](guides/fill.md) the capture, its values are those that you gave: be sure that none is a real machine's.
5. Keep the key file (if you gave one) and the raw capture out of what you share, and out of any git
   work tree. A run with no key throws its key away, so its pseudonyms cannot be matched or confirmed later; give
   `--key` only when you need the same pseudonyms across runs.
6. Search the output for your own site's names, domains and hostnames, which no generic rule can know; give the sanitizer
   a denylist of them. The event log of IPMI can hold the names of users and the ids of sessions in its texts, which no rule
   knows when the dumps are sanitized apart from the Redfish capture: `kept` lists those texts, and a denylist finds the names.
7. Read the free text yourself, the output's `note` and `platformId` among it. The sanitizer knows a credential by the
   member that holds it, by a name paired with it in an object, by a name right beside it in a text (`password=...`,
   `X-Auth-Token: ...`), or by its own shape, and a serial number in a text by its label (`S/N`, `SN`,
   `serial number`, `service tag`). The escapes of JSON and URLs, the colors of a console and what a syslog daemon writes for a
   control character are read through; an HTML entity or a line break between a name and its value is not. One in prose, or in a list of arguments such as `MessageArgs` apart from its name, is not found, unless the same value also stands
   where it is known. Of a distinguished name in prose the domain is replaced where it is known from elsewhere, and what stands
   before it, such as `CN=...,OU=...`, stays unless it is known too.
8. Share only what you have reviewed. A clean run means that what the rules name, what a member's name says is an identifier,
   and every known shape is replaced. It does not mean that nothing is left: a name in a sentence, in a resource's `Id` or in a
   vendor's own field is known to nobody but you.

A machine file that `roost scaffold --machine` writes holds bodies copied from a sanitized capture, out of reach of
its report and of `capture verify`. Review it as you review the capture before you commit or share it.

A sanitized capture still shows, by design, what a tool under test needs and what identifies only a product: the manufacturer,
model, part numbers, firmware and software versions, and each MAC address's OUI, the vendor's prefix. A `ServiceLabel` stays
where it is made of the words of the schemas, or is one of a closed list of words for a place in a machine (`plainPlace` in
`internal/rules/words.go`) by itself or with an index of up to two digits, as `SXM1`, `PCIe Slot 3` and `DIMM A1` are, or is
up to four of these with commas between, as `NIC 1, Slot 2` is. So does a memory slot with its processor, as `P1-DIMMA1`, and
a slot of a riser, as `RISER 1 slot 2 (12)`. Any other is replaced as a name, and so is each text that holds it. A `SKU` stays
where the part number or the model beside it has the same text, so a unit's own tag that a maker writes in both places stays
too. What stands in such a member and does not read as one, such as the host a firmware was built on, stays too, and is in the
report's `kept`.

By default a sanitized capture shows when it was taken: in the `Date` of each answer, in the start and end of the run, and in
the times that the machine's clock wrote in bodies. [`time-shift`](guides/capture.md#sanitize-a-capture-alone) adds one
duration to all of these and to their copies, so their order and distances stay. It hides the date as well as it can and is no
guarantee: other times stay, as those of IPMI event logs, in-band output and metrics do, and the report's `review`, to be read
before sharing, lists where. The default name of the output is not in it. Anyone who knows the true time of one event can work
out the shift.

The certificates and signatures in a system's Secure Boot databases stay as they were, since they are nearly always a vendor's
public ones. Each is listed for review: check that none is of a key of your own. `ETag` headers stay unless `drop-etags` is set.
A BMC may make a tag from the body, and such a tag lets somebody test a guess at the values that were replaced.

Some things stay and are told of nowhere, so look for them yourself: a short or plain password that only a BIOS attribute
registry tells of, where it stands in other text, a serial number that stands alone where a part number goes, a long number
under a name that does not say it identifies, a machine's name among those that a vendor gave its BIOS attributes, the prose
of a message registry, what an `@odata.context` ends in, and the headers of HTTP's own, such as `Strict-Transport-Security`.

## Reporting a leak

If you find real data in an output of roost or in this repository, report it privately, through the repository's private
security advisories on GitHub, never in a public issue. Say where it is, what class it is (a serial, an address,
a credential, a name), its length and its shape. Never include the value: a report that quotes it spreads it. The same
rule holds for roost's own errors, logs and test failures.
