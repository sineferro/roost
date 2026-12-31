# Sanitize report

Every sanitize run writes a report: a JSON file of what it found, what it changed and what it ran with. A trace
output also carries a stamp, a short form of the report written into the trace itself. This page lists every member
of both. The run's stages (classify, plan, sweep, scan, report) are described in [the data path](../data-path.md).

A clean report is necessary before an output is shared, and it is not enough on its own: read it. The report names
places and counts and never an original value. Its `kept` member holds text of the output, no more. Even so, keep it
with its output.

## What may be a login

In `smb://ops:4471/x@h` a login of the user `ops` may stand, or a host, its port and a path. A run cannot tell, so it takes all up
to the last `@` for the login: `smb://<redacted:10>@h`, with `h` replaced as a host. It gives a finding of the matcher `login` and
the kind `notice`, and is not clean until a waiver settles that. The finding's `offset` is where the text starts in the string as
the run read it, not as the output has it, so that a waiver holds whatever else changes in the string. Of a text that stands more
than 64 times (`maxKeptOf`) only the first places are findings.

A waiver that gives the place and the `length` says that somebody has looked, and the text stays hidden. So does one with the
finding's `url` besides, for that text alone. One that also has `"notLogin": true`, which stands in no finding, says that the
text is no login: the run then reads the URL as any other, and replaces its host, the path of an image and the values of its
query. A waiver with a `url` and no `length`, or with `notLogin` and no `url`, is refused. See [the
guide](../guides/capture.md#what-a-run-does-with-a-value-it-replaces).

`roost capture verify` cannot see that a text was hidden, so it finds nothing there. Where such a text stands, as in an output
that no run wrote, in a member's name, or where the report beside the output is missing, it is a finding of the kind `scan`.

## Where it is written

- `roost capture sanitize --out DIR`: `DIR.sanitize-report.json`, beside `DIR`.
- `roost capture sanitize` into a roost: beside the staging directory, then moved with a clean output to
  `captures/sanitized/<name>.sanitize-report.json`.
- `roost capture`, when it sanitizes: as one of the two above, by whether `--out` was given.
- `roost record sanitize --trace-out DIR`: `DIR.sanitize-report.json`; with no trace, the `--metrics-out` file's name
  and the same suffix.
- `roost capture sanitize` or `roost record sanitize` with `--report FILE`: `FILE`, a new path outside the input and
  the output, which git must ignore inside a git work tree, as `kept` holds text of the output. `roost capture` has no
  `--report`.

The report is written with mode 0600. `roost capture verify` looks for the report only at `<in>.sanitize-report.json`.

## Example

From `roost capture sanitize --in raw --out san3 --key key --config scfg.yaml`, where `scfg.yaml` names a denylist that
holds a model name of the synthetic test machine. Two of the three findings are cut. The digests are illustrative:
they are not those of any shipped file.

```json
{
  "report": 2,
  "sanitizer": "roost/v0.1.0",
  "counts": {
    "classes": {
      "account": 1,
      "mac": 1,
      "name": 1,
      "serial": 2,
      "session": 1,
      "uuid": 1
    },
    "types": {
      "EthernetInterface": 1,
      "Manager": 4,
      "ManagerAccount": 1,
      "Processor": 2,
      "Session": 4,
      "SessionCollection": 3
    },
    "fallbacks": 0,
    "redacted": 0,
    "errorPages": 5
  },
  "drops": [],
  "droppedETags": [],
  "findings": [
    {
      "file": "bodies/5.json",
      "pointer": "/Model",
      "offset": 0,
      "matcher": "denylist",
      "kind": "scan",
      "sha256": "e2a1686bc5a2171634584f9099fe338bfaa33d70afd05b340772411216d8c5e4",
      "context": "\u003cmatch\u003e",
      "waived": false
    }
  ],
  "unusedWaivers": [],
  "rules": [
    {
      "name": "base",
      "version": 4,
      "sha256": "c494441c4dc1b31b6aa4723c5553134a185667e84e44387b0bde0cf594c736c7"
    }
  ],
  "pseudonyms": {
    "scheme": 1,
    "keyId": "ad92796ec57cba6979a0cc2f8bb864818a0b7d9640cf712e7f7e9715aa42c690"
  },
  "outputSha256": "ea87f28b2643ef5c5edbc497fb8cde8d0514404be3eb0210915bdbf056588c62",
  "review": [
    {
      "file": "bodies/17.json",
      "pointer": "/MinPasswordLength"
    }
  ],
  "ignored": 0
}
```

The run exited 1, because three findings were not waived, and the output kept its `UNSANITIZED` marker. The JSON
encoder escapes `<` and `>`, so `\u003cmatch\u003e` is `<match>`.

## Members

A member path puts `.` between a member and its child, and `[]` after a list whose entries hold the members that
follow. The stage that fills a member is in parentheses. Every member but `unread` and `kept` is always present, and a list with no
entries is `[]`, never `null`.

<!-- members: report. A test in package sanitize holds this list to the report's Go type. -->
- `report` (report): the report's format, `2` or `3`, which are the ones that are read. A report of another is refused by
  `roost capture verify`, `roost gaps` and `roost scaffold`, and one of a later says that a later release may read it. The two
  have the same members. It is `3` where the output holds a pseudonym that nothing but `guids` tells from an original, a GUID's
  in groups or in pairs: a release up to v0.4.1 does not know that list and would report the pseudonym as a finding, so it is
  to refuse the report instead. Any other output has `2`, which such a release still verifies.
- `sanitizer` (report): the version of roost that ran, after `roost/`, whichever program it ran in. When a release mends
  the sanitizer, it tells which outputs to make again.
- `counts`: the counts below.
- `counts.classes` (classify): for each identifier class, the number of distinct originals collected. The keys are
  classes: `serial`, `uuid`, `mac`, `ip`, `name`, `account`, `cert`, `freetext`, `timestamp`, `session`, `secret`. A
  class with none is absent.
- `counts.types` (sweep): for each schema type, how many values the run replaced in bodies of that type. A type that
  is not a plain name of letters, digits and `_` shows as `<match>`, and an original inside a name is hidden the same
  way.
- `counts.fallbacks` (classify): values that did not parse as their class and were taken as serials, each once.
- `counts.redacted` (sweep): credentials, query values and private keys redacted in place.
- `counts.errorPages` (sweep): small error pages swept as text: a 4xx or 5xx status, a text type or none, and at most
  4096 bytes.
- `drops` (sweep): the log entries the run dropped, each `{"url": ...}` once, with any original in the URL hidden.
  Without `keep-logs`, log entries are dropped.
- `droppedETags` (sweep): the answers whose `ETag` the run removed, each `{"url": ...}` once, hidden as in `drops`: under
  `drop-etags`, and under a `time-shift` where the answer's `Last-Modified` moved.
- `findings` (scan): what the residual scan found in the output. At most 1048576 (`maxFindings`); past it the run
  exits 2, "the input holds too many residual findings".
- `findings[].file`: the file, relative to the output: `capture.json`, `requests.jsonl`, `bodies/<seq>.json` and so
  on; `trace/...` or `metrics.prom` for a paired output.
- `findings[].pointer`: the JSON pointer in the file. A segment that is neither an array index nor a member name of
  the shipped DMTF vocabulary shows as `<match>`. When several places would show alike, the last hidden segment takes
  an ordinal: `<match>#2`. In `metrics.prom` it is the line, from 1, as `/3`.
- `findings[].offset`: where the match starts in the value, in bytes; in `metrics.prom`, in the line.
- `findings[].matcher`: what found it. For a scan finding, a shape (such as `mac`, `ipv4`, `ipv6`, `uuid`, `hex`, `host`,
  `base64` or `email`), `denylist`, `credential`, or `ruled`: a name or an account under a member
  that names one, which is no pseudonym. The run replaces each in a resource, so `capture verify` gives it of an output
  that was changed since, and both give it in a schema or registry, whose values stay: there what a JSON Schema says of
  the property itself, such as its `description`, is none. Two shapes are credentials whatever they stand under: `crypt`, a
  password hash as crypt(5) writes one (its method `1`, `2`, `2a`, `2b`, `2x`, `2y`, `5`, `6`, `7`, `y` or `gy`
  between dollar signs, one or two fields, and a digest of 22 characters or more), and `jwt`, a JSON web token of
  three parts. A long part of either may be a `base64` finding too. A `credential` finding is a value in a capture's
  body or a trace's that no rule classes, under a member name, past array indexes, that is no annotation or
  action and does not end in `Status`, `Policy`, `Mode`, `State`, `Type`, `Required`, `Enabled`, `Support` or
  `Layout`; where that member, or a member it is under, reads as a credential's: case aside, it holds `password`,
  `passwd`, `pwd`, `passphrase`, `secret`, `token`, `community`, `credential`, `authorization` or `psk`, ends in
  `key`, `keys`, `cookie` or `cookies` with any digits after, or is `pass`, or its last word is `pass`, `pw` or
  `passcode`, with any digits after (`SmtpPass`, `bind_pw`; not `Compass`, `Bypass` nor `ByPass`), and it does not end
  as above. Where no capital or other character parts that word from the one before it, as in `bindpw` or `ADMINPW`,
  it counts only after one of `account`, `admin`, `administrator`, `auth`, `bind`, `bios`, `bmc`, `ftp`, `guest`,
  `http`, `https`, `ipmi`, `kvm`, `ldap`, `login`, `mail`, `operator`, `priv`, `proxy`, `radius`, `root`, `service`,
  `smtp`, `snmp`, `sql`, `ssh`, `supervisor`, `user`, `vnc`, `web` or `wifi`. A property name the DMTF schemas give,
  spelled as they spell it and not under `Attributes` or `Oem`, is base's to rule and reads as none; an enum value of
  the schemas is no property name. The value is a string of four letters or digits or more that is no redaction, or a
  whole number of four digits or more whose member name does not end in `Length`, `Count`, `Days`, `Seconds`,
  `Minutes`, `Timeout` or `Port`. Any rule, a keep or a review rule too, classes it. A string at `/Attributes/<name>`
  of a capture's `Bios` body is none when the attribute registry the body names gives that attribute `Type`
  `Enumeration` and lists the string, spelled exactly, as a `ValueName`: the registry of that `Id` the capture holds,
  else those the registry files' `Location`s give for the name. Copies list only what all of them list, in any order;
  a location where the capture holds no registry, or registries past the scan's bound, list none. Where the capture holds no
  registry for the body, a setting that says when a password is asked for is none either, by
  [a closed list of names and words](../guides/capture.md#what-a-run-does-with-a-value-it-replaces). Such a finding's
  context ends with why no registry exempted it: `no attribute registry found`, `registry lacks the attribute`,
  `registry types it <type>` (`Enumeration`, `String`, `Integer`, `Boolean`, `Password`, or `other` for any other),
  `value not listed`, `registry bound passed`, or `registry copies disagree` when the copies give different reasons.
  It never names the attribute, the value or the registry. A trace's bodies get no such exemption. A string there
  whose attribute the registry the body names gives `Type` `Password` is a credential whatever its name, as is one that
  registry does not give, or whose registry the capture, or the trace, does not hold, where any other gives it so:
  sanitize redacts it, and `roost capture verify` or `roost record verify`
  finds one left standing. The same value
  elsewhere is swept as a secret where it looks one: eight characters or more, two or more of lower case, upper case,
  digits and signs among them, and neither a word of the vocabulary nor plain words (`Administrator`, `Not Installed`).
  Any other, such as `Auto` or `0000`, is redacted elsewhere only where it is the whole string of a member whose name
  reads as a credential's. A number there but zero,
  and any string or number inside an array or an object there, is not redacted and is a finding. All this holds at
  `Attributes/<name>` of a `Bios` wherever it stands in a body, and of any object whose `AttributeRegistry` names a
  registry held; and a registry is known by its attributes, whatever its type. A registry
  cut short tells what it gives before the cut. With no such registry held, a name
  that says nothing tells nothing, and the value stays with no finding. A value in JSON that a string holds, two
  documents deep, is judged by its path in the document below the string's own, unless the string itself is found or a
  rule classes it. A string `Value` in an object whose `Name`, `Key` or `AttributeName`, these four with their first
  letter small or not, is a string that reads as a credential's name is one too, but for digits alone beside a name
  that measures or counts. A credential that a text tells by a name right beside it
  (`snmp_password=...` in a log's message, a header or a text body) is redacted, and one that stands is a finding; after a colon
  a plain word is one only where its clause ends with it, so `Token: Enabled` stays. What stands apart from its name, as an
  entry of `MessageArgs` beside its message, or a plain word in prose, is no finding unless its own shape is one or the run
  collected the same value elsewhere. In a schema or registry
  document only a password's value is one: an attribute's `CurrentValue` or `DefaultValue` string where its `Type` is
  `Password`. Its offset is 0, or where the value starts in the string that holds its document, and its context gives
  the value's length alone. A trace's bodies are read by the run's rules, and by base's alone in `roost record
  verify`. In a trace a value is a `credential` finding too wherever one stands by its place, whatever it holds and
  whether or not a rule classes it: in a credential header, a credential's field of a request's body, a string that a
  rule names a secret, and a URL's password. A rule in the roost settles it, or a waiver that gives, beside its place, the member's `name` as the output
  spells it and the value's `length`: a value under another name, or of another length, that comes to stand at the
  place is not waived. For a text that may be the login of a URL and may be something else, `login`: see
  [below](#what-may-be-a-login). For a kept finding, `kept-<class>`. For a notice, a word such as `encoded`, `not-json`,
  `registry`, `schema`, `embedded`, `field` or `not-shown`. `registry` is a registry served outside the registries, or one served
  there that is not JSON to its end, so what it types past where it stops is unknown. In a trace, a body that is not one
  JSON document is read for those in it: each event's data in an event stream, each of several in a row, one that stands
  whole in other text, and one cut short as far as its members are whole. Its `not-json` notice says how it was read, and
  its findings' pointers start with the piece they are in, from `/0`, where there are several. What cannot be read, such
  as the rest of a cut document or packed bytes no header declares, is redacted; so is a whole body with an `encoded`
  notice, whose coding is unknown, broken or past a bound. A capture's body is left as it was there.
- `findings[].kind`: `scan`, something still found; `kept`, an original the output must hold where it stands, such as
  in a member name or a pointer; `notice`, a whole file or value the run left as it was. A collected original glued
  inside a longer token, a letter or digit right before or after it (a serial inside a longer name, a MAC's bare
  digits inside a host label), is left as it stands and is a `kept` finding,
  matcher `kept-<class>`, at the string and the offset where it starts, the class as the sweep collected it
  (`kept-serial`, `kept-mac`, `kept-secret` and so on). One inside a longer JSON number is reported by the same rule.
  An identifier is reported where it is unlikely to stand there by chance: one of 8 characters or more, a letter and
  a digit among them, one of 16 digits or more, or a MAC, UUID or certificate fingerprint of 12 hex digits or more. A
  secret is replaced there and is no finding, unless it is common: shorter than 8 bytes, or shorter than 16 and of letters
  alone or of digits alone. A common one is reported unless it is an ordinary word, or shorter than 6 characters and of
  letters alone or of digits alone (`root`, `public`, `12`); `123456` and `pa55` are reported. A secret in a coding that the
  sweep does not replace, such as an escaped one in hex, is a `kept-secret` finding at the start of the coded text. At each offset the longest is reported, and none
  inside another that is. An address that a further hex digit continues is none. The same masking hides a glued
  original in `drops`, `droppedETags` and `counts.types`. An original glued in a TLS subject or issuer is reported at
  `capture.json` `/tls/subject` or `/tls/issuer`. Of one original, the first 64 places (`maxKeptOf`) are each a
  finding. The 65th is one finding that counts the rest, its context `and more places of the same original, counted
  in this finding`; the places after it are not listed. A waiver names a kept finding as any other: its `file`,
  `pointer`, `offset` and `matcher` (`kept-<class>`), and a waiver of the counted finding waives every place it
  counts.
- `findings[].sha256`: the SHA-256 of the place (file, pointer, offset, matcher and kind, joined by NUL bytes). It
  names the finding. It is never a hash of the value.
- `findings[].context`: the shape of up to 32 bytes (`window`) on each side of the match, never their text, which may
  be an original that no rule knows: each letter as `A` or `a`, each digit as `9`, each byte that is not printable ASCII as `?`,
  and a sign or a blank as it is. The match, and every identifier shape, URL credential, query value and original near it, show
  as `<match>`: `Accepted from 192.0.2.77 port 22` may give `Aaaaaaaa aaaa <match> aaaa 99`. To read the words themselves, open
  the output at the finding's `file`, `pointer` and `offset`. A `kept-secret` finding's context names the
  rules that classed the secret, as their files write them, at most four and then `and more`:
  `<match> classed by base/Password suffix, site/Token on Manager`. A secret no rule classed, such as a URL credential
  or a query value, or one found in a coding, reads `<match> classed by no rule`. In a trace, an ordinary word that a request gave as a credential
  reads `<match> classed by trace/` and the member or header that held it, `<match>` if the vocabulary lacks its name. Any other kept
  finding's context is `<match>`, as is that of a word of the denylist in in-band output.
- `findings[].length`: of a `login` finding, the bytes of the text as the run read it, which its waiver gives.
- `findings[].url`: of a `login` finding of a run, a mark of the text, 16 hex digits, by which a waiver says that it is no
  login. It is a MAC under the run's key: the same text has the same mark, and without the key nobody can check a guess.
- `findings[].waived`: whether a waiver waived it. A waiver waives one finding at most, but for that of a `login` finding, which
  waives all of the same text.
- `unusedWaivers` (scan): the waivers no finding used, as the waiver file gave them.
- `unusedWaivers[].file`, `unusedWaivers[].pointer`, `unusedWaivers[].offset`, `unusedWaivers[].matcher`,
  `unusedWaivers[].length`, `unusedWaivers[].url`, `unusedWaivers[].notLogin` and `unusedWaivers[].reason`: as in the waiver file.
- `unusedWaivers[].name`: never written. A credential waiver's member name stays in the waiver file, as a pointer
  shows no name the vocabulary does not.
- `rules` (report): the rule files the run applied, in order: `base` first, then each file named. At most 17
  (`maxRecorded`): base and the 16 files a run may name (`maxNamed` in `internal/rules`).
- `rules[].name`: the file's name: 1 to 64 bytes of `a-z`, `0-9`, `-` and `_`, not starting with `-` or `_`.
- `rules[].version`: the `version` the file declares, at least 1.
- `rules[].sha256`: the SHA-256 of the file's bytes, in lower-case hex.
- `pseudonyms` (report): how the pseudonyms were drawn. Two outputs that agree on it give the same original the same pseudonym,
  but for what [data path](../data-path.md#keys-and-pseudonyms) names; two that do not agree cannot be joined. A report
  of before v0.1.0 has none: its pseudonyms are those of scheme `1` but for some
  [identifiers of hex digits](../data-path.md#keys-and-pseudonyms), which were drawn from every letter.
- `pseudonyms.scheme`: the way of drawing, `1`. It rises when a later release draws another pseudonym for an original.
- `pseudonyms.keyId`: the id of the key: an HMAC-SHA256 under the key of a fixed text that no
  pseudonym is drawn from, in hex. The output does not have it, as it is the same in every report of one key. It tells nothing of a key of 32 random bytes, and whoever holds the key can make it. A run
  given no key has the id of the one it drew and threw away: what it wrote shares it, and no other output has it. The report of a
  [filled](../guides/fill.md) capture has the id of the first run, which says nothing of the values that were given or drawn since.
- `unplaced` (list of strings, only where there are some): the variables of [the map](sanitize-map.md) whose place says
  nothing of the machine, so that they have a numbered name of their kind, such as `serial1`.
- `outputSha256` (report): the hash of the output, defined below.
- `review` (scan): places for a person to read before sharing: what a `review` rule names, kept as it was; a value replaced
  there and nowhere else, as it is too short or a word of the capture; what the sweep left of such a word elsewhere;
  and, under a `time-shift`, a time of 2001 to 2100 that stays, a trace's header by its line alone, a metric and a line of a
  dump by the line. Those under one member, header or metric of a file are one entry, at the first of them.
- `review[].file` and `review[].pointer`: as for a finding.
- `review[].count`: how many places the entry stands for, left out for one.
- `ignored` (report): entries of the input the output does not carry: files outside the format, body files no line
  names, and a capture's `journal`. For an IPMI input, the files that are not dump files, and for in-band output, the entries that hold no
  file that was read.
- `unread` (sweep): of in-band output alone, and left out when there is none: the text that no reader knows, which the
  output holds redacted, by its kind. It is no finding: it says what was lost, and a line of a common shape met often is a
  form that the sanitizer should learn.
- `unread[].file`: the output's file, which has its tool's name.
- `unread[].place`: what the reader took it for, as `line`, `label`, `register`, `component` of a path or `value`. An entry
  with none counts the rest, past the first 1000 of a file (`inband.maxUnread`).
- `unread[].shape`: its first 40 bytes with each letter as `A` or `a`, each digit as `9` and each byte that is not printable
  ASCII as `?`.
- `unread[].length` and `unread[].count`: its bytes, and how often it was met.
- `macs` (report): the pseudonyms that the run wrote for MAC addresses, their 12 digits in lower case, each once and in order.
  They are text of the output. A pseudonym keeps the address's first three octets, unless `replace-oui` is set, and has `5a` for its
  fourth, as a machine's own address may, so a verify tells the two apart by this list.
- `guids` (report): the pseudonyms that the run drew for GUIDs of 64 bits, and for serial numbers of 16 digits, their 16
  digits in lower case, each once and in order. One that the run drew and wrote nowhere is among them, as is a serial number's
  that came to look like a GUID. That of a GUID which only a MAC address of the capture tells of is there where it was written
  alone. Such a pseudonym has no form that tells it: one made from a MAC address has `5a` after its middle, as an original may.
  So a verify tells it from an original by this list.
- `urls` (report): the texts of the output that look like the login of a URL and are none, as a waiver's `notLogin` said, as the
  output has them, with names and hosts replaced. A verify passes these and no others. It is left out when there is none.
- `kept` (sweep, scan): left out when there is none or when a finding that is no `notice` is unwaived: each distinct text that the output holds
  as it came, but for what was replaced in it, so that a person can read one page and not all of the output. It holds text of
  the output, no more: a name in it that should not be there is in the output too. Not in it are the registries and schemas,
  but for what a registry says that a BIOS attribute is set to, nor, but for those that the paragraphs below name, member
  names, numbers that are no strings, and the names in links and URLs.
  Of a capture, its trace and its metrics it holds each string that no rule and no name's words class, under a member, header or
  label, the note and `platformId` of `capture.json`, and the `label` and `role` of the trace. It leaves out a value of the
  schemas' vocabulary, a date, a duration, a number of up to three digits, a link of the tree, a pseudonym, a text made only
  of the vocabulary's words and such numbers, as `Fan 3 Speed`, a BIOS setting that its registry lists, and the headers whose
  values are HTTP's own. Of IPMI dumps it holds, less the same, the fields of a FRU that a maker or a site writes and any
  field no table knows, those of an identifier too when their value was not replaced, each sensor's name, what each event
  says, and a line that is of no field; it leaves out the fields that `ipmitool` fills with words and numbers of its own,
  such as a LAN channel's settings. Of in-band output, of the fields that a maker or a site writes, such as a product's name,
  a version or a locator, it holds every text. Of the
  others it leaves out one made only of words that the tools print of any machine, of a size or a speed, of up to three
  digits, and of numbers after `0x` of up to four, unless a word such as `serial`, `number` or `rack` stands beside a number.
  It leaves out, whatever they say, the lines of `lspci` below a capability and those on memory and ports: a word that is no
  register's is in the output and not here. And it leaves out what the sanitizer holds to a form or a list of words, any
  other text of which it redacts or lists: in `lspci` the lines `Control`, `Status`, `Secondary status`, `BridgeCtl`, `Bus`,
  `Interrupt` and `Latency`; in `lshw` a node's `class`, `handle`, `physid`, `businfo`, `dev`, `units`, `size`, `capacity`,
  `clock` and `width`; in `dmidecode` the handles, the lines above the first, a processor's `ID`, a maker of memory given as
  a number and a management controller's port; and every name below `/sys/devices`.
  The `CurrentValue` and `DefaultValue` that a registry gives of a BIOS attribute are read as the attribute's value in the
  `Bios` resource is, so they are replaced, found or here on the same terms, under the attribute's name.
  A text in which a host's, a domain's or an account's pseudonym stands is here whatever its other words are, unless there are
  none: of `gpu-build7.site.example`, with the domain replaced, the machine's label is left. A host's port is not such a word, nor
  are a link's scheme and the names in its path, which are told of as names in a path are. In a metrics file's help, the
  `field` is `help`, and in a cell of an IPMI table that `ipmitool` writes itself, `cell`.
  A `DefaultValue` that is a word of settings, such as `Enabled`, stays whatever its attribute's name.
  A body's member name is here when it is not as a schema writes one (a capital, then letters and digits), or holds a long
  number or changing letters and digits as a serial number does, and is not made of a component's words; the `field` is then
  the member that holds it. The names under `Oem` and those of BIOS attributes are the maker's and are not. A JSON number of
  six digits or more is here when its name says that it identifies: `Serial`, `Asset`, `Tag`, `Inventory`, `Rack`, `Id` and the like.
  A number under any other name, such as a counter, is not.
  A name in a path is here where it may be a serial number or a machine's: a link in a body, a request's URL, a `Location`,
  `Link` or `Content-Location` header, and a trace's `path` and `rawPath` are read alike. It is here once in a run, under the
  first file and field that hold it, and `count` says how often it was met; where a member such as `Id` holds the same name,
  that entry alone is here. A component's name (`1`, `Self`, `RVX_GPU_SXM_1`), a log entry's number, a pseudonym and the names
  of schemas, actions and a vendor's own resources are not.
  The values that an annotation of a property gives (`HostName@Redfish.AllowableValues`) are here under the annotation's name,
  and an `ETag`, a member's or a header's, where it is not made of a digest, a date, a number or base64.
  A number that a `MetricValue` or a `Reading` gives as a string is not here: it changes from one pass to the next.
  A string that a keep rule names, or a `SKU` with the text of the part number or the model beside one, stays, but for a MAC
  address or a GUID written with colons in it, as [the capture guide](../guides/capture.md) says, and is here unless it is
  plainly what its member promises, a `SKU` a part number. A version, a part number or a model is that if it is made of numbers,
  codes of capitals and digits, words of up to three letters and the words of the vocabulary and of releases (`dirty`, `beta`),
  and holds no shape that the scan finds, no sign but those a version has, no eight digits in a row but a date's, no address
  where a part number goes, and, of a version, no code that a serial number may be. A hash or a signature is that if it is hex
  digits or base64. A serial number written alone where a part number goes, and an address where a version goes, cannot be told
  from one.
- `kept[].file` and `kept[].field`: the output's file, `bodies` standing for all of a capture's, and the label, member or
  header that the text stands under; `body` for an error page. An entry with no text gives the number of those that it does not
  show: of the field past its first 5000 (`sanitize.maxPassedOf`), or with no field of the file past its first 20000
  (`sanitize.maxPassed`; `inband.maxKept`, 1000) or 1 MiB of texts (`inband.maxKeptBytes`, `sanitize.maxPassedBytes`). Each
  file with such an entry has a `not-shown` finding, so the run exits 1. Its context gives the field that most of them are of,
  and how many of them may hold a secret: name what is known in a rule file, or waive the finding once you have searched the
  output yourself. The waiver gives that last number as its `length`, 0 where left out, and does not waive the finding of a run
  that has more. The texts that a capture holds stand with those first that have a word such as `password` or `secret` in them
  or their field, then those with a word such as `key`, then those that may hold a serial number.
  A file of in-band output has no such order, and its finding's number is 0.
- `kept[].text` and `kept[].length`: the whole text, and its bytes.
- `kept[].count`: how often it was met; with no text, how many texts are not shown.
<!-- end members -->

### The output's hash

`outputSha256` is the SHA-256 of the sorted lines `<path> NUL <SHA-256 of the file, hex> LF`, one per regular file of
the output, paths relative to it. The root `UNSANITIZED` marker is left out when the output has no open finding, so
the hash still holds once the marker is gone. With open findings the marker is hashed in.

For a run with paired outputs, a trace's files are listed under `trace/` and a metrics file as `metrics.prom`. Every
trace file is hashed with its opening record's stamp left out.

To check it by hand, on a clean output:

```sh
cd san && find . -type f | sed 's|^\./||' | while read -r f; do
  printf '%s\0%s\n' "$f" "$(sha256sum "$f" | cut -d' ' -f1)"; done | LC_ALL=C sort | sha256sum
```

On macOS use `shasum -a 256` for `sha256sum`.

## What capture verify holds to the report

`roost capture verify --in DIR` reads `DIR.sanitize-report.json` when it is there, for its `report`, `rules`, `macs`,
`guids`, `urls` and `pseudonyms` alone.

- With no `--rules`, verify applies the files the report lists, after base, from the binary or from `--roost`'s
  `sanitizer/` directory.
- With `--rules`, the list must equal the report's, in order. A file left out, added or moved exits 2, naming it.
- Each named file's SHA-256 must equal the one the report lists. A file that differs exits 2, naming it.
- Base is never held to its digest. It is the binary's own and cannot be named, and verify scans with the current base. An
  output made by an older build still verifies after an upgrade, unless this build's scan finds what the older one's did not,
  as a GUID written as a version. Verify says on standard error where the report's `version` of base is older than this
  build's, as newer rules have then not been applied, or newer.
- A `report` other than `2` and `3` exits 2, and so does a `pseudonyms.scheme` above this build's, in the report or in the
  capture's own stamp. `roost record verify` holds a trace's stamp to the same.
- A MAC address whose fourth octet is `5a` and that `macs` does not list is a finding: the run did not write it.
- A GUID in four groups or in eight pairs that `guids` does not list is a finding, unless it starts `5a5a5a5a`, as the
  pseudonyms of an older build do. A report of one has no `guids`, and the build wrote no other GUID that verify would find.
  In a member that tells of a product, as `Version` does, it is one
  [in fewer spellings](../guides/capture.md#what-a-run-does-with-a-value-it-replaces).
- With no report beside `--in`, verify says so on standard error and holds no file to a digest. It says too that it cannot
  vouch for the output, and what it checked: identifiers by their shape, credentials, the hosts and users that a capture's
  members name, and the denylist's words, and not a serial number or any other word that has no shape of its own. Such an
  output may be a good one whose report lies elsewhere, so this alone does not change the exit code.
- With no `macs`, for want of a report or in one of an older build, verify says how many addresses have the form of a
  pseudonym, that it cannot tell whether they are, and where the first is. They are no findings, but for each in a schema or a
  registry: no rule reads those, so it may well be an original. Its line says that the report would tell.
- With no report, every GUID in groups or in pairs is a finding, a pseudonym too, and its line says that the report would
  tell. Keep the report with the output.

```console
$ roost capture verify --in san4 --roost r --rules site
roost capture verify: rule file more is left out of --rules, though the report lists it
$ roost capture verify --in san4 --roost r --rules more,site
roost capture verify: rule file more is not the one the report lists there
$ roost capture verify --in san2 --roost r        # after site.yaml was edited
roost capture verify: rule file site differs from the one the report lists
$ roost capture verify --in copy --roost r --rules site
roost capture verify: no report beside --in, so no rule file is held to its digest
roost capture verify: this cannot vouch that --in is a sanitized output. Checked: ...
```

The first three exit 2. The last scans and exits 0, since the scan found nothing.

### How verify reads the report

The report reader opens the file without following a link and refuses anything but a regular file. It reads at most
1 GiB of it (`maxReport`). It decodes the `rules`, `macs`, `guids`, `urls` and `pseudonyms` members and skips every other member token by
token, so a large `findings` list is never held. The list must look as a run writes it:

- `base` first;
- at most 17 entries (`maxRecorded`);
- every name valid and none repeated;
- every version at least 1;
- every digest 64 lower-case hex digits;
- every entry of `macs` 12 lower-case hex digits with `5a` for the fourth octet;
- every entry of `guids` 16 lower-case hex digits.

Any other report exits 2: "the report beside --in is not usable". The reader trusts a report that a run wrote within that
bound. It is not built to withstand a report someone crafted.

## The stamp on a trace

`roost record sanitize` writes the stamp into the opening record of the trace it outputs, as the member `sanitized`.
It is the last thing a run writes, and only a run that exits 0 writes it.

<!-- members: stamp. A test in package sanitize holds this list to the stamp's Go type. -->
- `sanitized.sanitizer`: the build that wrote it, as `sanitizer` above. Printable, never empty.
- `sanitized.rules`: the rule files the run applied, as in the report. A trace reader takes at most 64
  (`stamp.MaxRuleFiles`).
- `sanitized.rules[].name`: printable, never empty.
- `sanitized.rules[].version`: not negative.
- `sanitized.rules[].sha256`: the SHA-256 of the file, 64 lower-case hex digits.
- `sanitized.pseudonyms` and `sanitized.pseudonyms.scheme`: the scheme the pseudonyms were drawn by, as in
  the report. A stamp of before v0.1.0 has none.
- `sanitized.output`: the output's hash, as `outputSha256` defines it, with the stamp left out of `trace.jsonl`.
- `sanitized.report`: the SHA-256 of the report file's bytes.
<!-- end members -->

A trace reader refuses an opening record whose stamp breaks one of these rules. `roost record verify` holds a stamped
trace to its stamp:

- It must hold no entry that no line of its trace names.
- `output` must equal the hash of what is there.

A stamped output that passes, with a marker the sanitizer wrote, loses the marker. `record verify` does not compare
`report` or `rules`: to tie a trace to its report, hash the report and compare it with `report`.

A trace with no stamp is a raw one, the output of a run with findings, or one that was changed. `record verify` says that it
cannot vouch for it, and what it checked: identifiers by their shape, credentials by their place and shape, and the denylist's
words. A serial number, a host, a user or any other word that has no shape of its own is not told. It exits 0 when that finds
nothing, and the marker stays. A MAC address with the fourth octet of a pseudonym is a finding unless the report beside the
trace lists it in `macs`, and a GUID in groups or pairs unless it lists it in `guids`: with no report, each is one, as a raw
trace holds no pseudonym. In a registry or a JSON schema it is one of a stamped trace too.
