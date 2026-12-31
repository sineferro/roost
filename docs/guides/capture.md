# Capture a BMC

Record a BMC's Redfish service with `roost capture`, make the recording safe to share, and check it. To record what a
Redfish client sends to a BMC instead, see [record.md](record.md). [characterize.md](characterize.md) says what a capture
is then used for.

Read [security.md](../security.md) first. A raw capture holds real names, addresses, serials and secrets. It stays on
the machine where it was taken: never commit it, copy it to a shared place or upload it. A sanitized capture is safe to
share only once you have read its report and `roost capture verify` exits 0.

Every flag, setting and exit code named here is listed in the references: [cli.md](../reference/cli.md),
[config.md](../reference/config.md) and [exit-codes.md](../reference/exit-codes.md).

## Before you start

Build the binary: `go build ./cmd/roost` writes `./roost`. The examples assume it is on your path. A tyto binary has the
same commands, as `tyto capture`, with variables that begin `TYTO_`. Neither reads the other's variables: a key exported as
`TYTO_KEY` does nothing for `roost`, whose run then has a key of its own.

Make a roost to hold the captures, unless you have one. A roost is a directory that keeps one site's data; its
`.gitignore` keeps `captures/raw/` and `captures/sanitized/` out of its history.

```
mkdir -p ~/roosts && roost init ~/roosts/lab
```

A sanitizer key is optional. Without one, each run draws a fresh key, uses it and throws it away, and logs
`sanitizing with a key of its own`: pseudonyms agree within the run, but nothing afterwards can match them, or confirm
a guessed original against one. To have the same
pseudonym for the same original in every run, make a key: exactly 32 random bytes, readable by you alone, outside
any git work tree, and give it with `--key`. Keep it as you keep the raw captures.

```
(umask 077; head -c 32 /dev/urandom > ~/.roost.key)
```

The BMC's credentials come from `ROOST_USER` and `ROOST_PASSWORD`, never from a flag or a file. When one is unset and
standard input and standard error are both terminals, capture asks for it. Set them on the capture command alone, not
exported, so that no other program inherits them. A roost command leaves alone a variable that another command reads, and
refuses, with exit 2, a `ROOST_` variable that no command reads; [config.md](../reference/config.md) lists the variables
each command reads. It reads none of tyto's: where `TYTO_KEY` is set and nothing gives roost a key, a warning on standard
error says so, and the run draws a key of its own. The examples pass `--roost`, and `--key` where they use a key.

Log in with a long password, of several kinds of character. The capture redacts the password wherever an answer holds it,
but one of under 8 characters, or of under 16 that are all letters or all digits, such as `admin` or `123456`, cannot be told
from the BMC's own data. The capture then warns before it sends anything. It redacts such a password where it is a whole
word of a text, some of which may say something else, and leaves the same text as it is:

- in a JSON number, a member's name, and a header that is a number alone;
- as a segment of a path, as in the link of a role or an account;
- as the whole value of `Id`, `Name`, `UserName` or `RoleId`;
- as part of a longer word, such as a serial number.

`capture sanitize` does not know the password, and treats what is left as it does any other name or number.

## Capture

```
ROOST_USER=admin ROOST_PASSWORD=... \
    roost capture --target https://192.0.2.10 --tls-fingerprint "$FP" --label lab1 --roost ~/roosts/lab
```

`$FP` is the BMC's certificate fingerprint: see [Pin the certificate](#pin-the-certificate) for how to get it.

`--target` (`https://host[:port]`) and `--label` (one path element, which names the output) are required. Make the
label the unit's model, or its leading part up to a hyphen: a node that serves the capture warns if the label does
not name the model the BMC reports. A roost, from `--roost` or `ROOST_ROOST`, is required unless both `--raw` and
`--out` are given; without one the run exits 2 and sends nothing. So does one whose output would lie in a git work tree
that does not ignore it, or that git cannot read, as below a broken `.git`: the error then gives git's reason.

The run is read-only and polite. It spaces its requests, backs off after failures, and stops at its caps. Once it has
crawled the BMC it sends nothing for a minute, then fetches some resources again to learn what moves, so the smallest
capture takes over a minute. It logs one JSON line per event on standard error. A clean run, its settings line left out and each line trimmed:

```
{"level":"info","msg":"run started",...,"out":".../captures/raw/lab1-20261208T130052Z"}
{"level":"info","msg":"waiting before the second pass",...,"wait_ms":60000}
{"level":"info","msg":"run ended",...,"stop":"complete","exit":0}
{"level":"info","msg":"sanitized",...}
roost capture sanitize: report .../captures/sanitized/lab1-20261208T130052Z.sanitize-report.json
roost capture sanitize: review the report before sharing the output
roost capture sanitize: no rule knows what <n> texts of the output hold: read them in the report's kept
```

The run follows the links of every JSON answer, also one sent with a byte order mark, as `text/plain` or with no
`Content-Type`, and keeps its bytes as sent. It warns `an answer gave no links`, naming the resource, when the service
root or a collection links nothing and does not say that it is empty, when JSON cannot be read whole, and when a resource
right under the root is no JSON: what such an answer should link is not in the capture, though the run ends `complete`.

What the run leaves in the roost:

```
captures/raw/lab1-20261208T130052Z/            the raw capture, marked UNSANITIZED; kept, never shared
captures/sanitized/lab1-20261208T130052Z/      the sanitized capture, when the scan found nothing
captures/sanitized/lab1-20261208T130052Z.sanitize-report.json
```

The run records the BMC first, then sanitizes what it recorded. The sanitized output is written marked, scanned where
it is written, and loses its marker only when the scan finds nothing left. An output with findings stays marked, in
`captures/raw/<name>.sanitized/`, and exit 1 says so. A raw capture directory holds `capture.json`, `requests.jsonl`,
`links.jsonl`, `probes.jsonl`, `volatile.json`, `bodies/` and the `UNSANITIZED` marker.

### Pin the certificate

The run verifies the BMC's certificate, by the system's CAs or those of the PEM file the `ca` key of the `--config`
file names, unless `--tls-fingerprint` pins it. Most BMCs serve a self-signed certificate, which no CA verifies: the run
refuses it, exits 3 before it sends a request, and logs the certificate's fingerprint as `leafSha256`. Check that
fingerprint against the BMC, then pass it as `--tls-fingerprint` (hex, colons allowed): the run then takes the
certificate it names, and no other. A run whose certificate is not the pinned one exits 3 before it logs in. A run
refused at its first connection removes the raw capture it began, which holds no answer. One refused on a later
connection keeps what it read, at `--out` or in the roost, but cannot be resumed.

`--insecure` takes the first certificate unverified, logs its fingerprint once at warn level, and holds the run to
it, as a pin would. It is for a BMC you cannot check otherwise, such as a node of your own on loopback; it cannot be
given with `ca`, and a pin given with it holds. A resume holds to the certificate an earlier run met, if any, as if
pinned, and then refuses `ca`.

### Useful flags

- `--family NAME`: the unit's family, a file of the roost or the built-in `dmtf` baseline. Its seeds join the crawl, and the
  rule files it names under `sanitizerRules` are applied before those of `--rules`. The capture records the name, and
  the tools read the capture as that family unless `tyto serve --family` names another. A capture that records none, or
  one the roost does not hold, cannot be modelled on a platform tree, is refused by the authoring aids
  (`roost gaps` and `roost scaffold`), and is served only with `--family`. Give it its family after the fact, in
  place, with `roost capture tag --in DIR --family NAME`, before they read it. The tag has no roost, so it
  holds the name to a family's form alone, a letter or digit then at most 127 letters, digits, dots, underscores and
  hyphens, and a tool that reads the capture refuses a family that is neither in its roost nor built in. `capture
  verify` scans the family
  of a sanitized capture tagged so as it scans every member, so a family shaped like an identifier is a finding.
- `--rules NAMES`: more rule files, comma-separated, each built in or in the roost's `sanitizer/` directory.
  `base` is always applied. A file is read before anything is sent, so a bad one exits 2.
- `--out DIR`: write the sanitized capture there instead of into the roost. It must be new.
- `--auth basic`: use Basic auth instead of a session. A session works behind a forwarded port too: the BMC may name the one that
  a login made by its own host and port, or in the answer's body alone, and the run takes the path and deletes it at `--target`.
  A name that is no direct child of the session collection it does not take: it exits 11 and says that one may be left on the BMC.
- `--max-requests`, `--max-runtime`: the caps that are flags. A run that reaches one exits 10 and can be resumed.
- `--no-probes`, `--pass2 default|all|none`, `--controller`, `--note`.
- `--only PATHS`: capture a part of the service, [below](#a-part-of-the-service).
- `--state a,b`: the named states the unit was in, which only the operator at the chassis knows, such as `psu2-pulled`: at
  most 8, each of lower-case words joined by hyphens. The capture records them in `capture.json`, and a roost that lists the
  capture must tag it with the same states. A capture already taken is tagged after the fact, in place, with
  `roost capture tag --in DIR --state a,b`, which replaces what it recorded and refuses a capture that is not complete.
  `capture verify` scans the states of a sanitized capture tagged so as it scans every member, so a state shaped like
  an identifier is a finding. Sanitize never rewrites a state: one that holds a value the capture's bodies hold is
  refused, exit 2, and the raw capture must be tagged with another before it is sanitized.
- `--unit LABEL`: the opaque label of the unit the capture is of: lower-case, at most 32 characters, the label a roost's
  controller set gives its capture's `unit`. The capture records it in `capture.json` beside the states, and a roost
  that lists the capture is refused if its entry names another unit; with no unit on one side, nothing is checked. A
  capture already taken gets it with `roost capture tag --in DIR --unit LABEL`, which sets or replaces it. `tag` takes
  `--state`, `--unit`, `--family` or any of them together, and leaves what a flag does not name. Sanitize refuses a unit
  that holds a value of the capture, as it does a state. Like `--state`, it is a first-run setting: a resume refuses a
  changed one.
- `--config FILE`: a YAML file of settings. A flag beats the file. Some settings are keys of the file alone, such as
  `interval`, `timeout`, `max-body`, `denylist` and `waivers`; others are fixed. [config.md](../reference/config.md)
  lists each with where it may be given.

For example, a lab BMC that tolerates a faster crawl:

```
printf 'interval: 10ms\npass2-delay: 1s\n' > fast.yaml
ROOST_USER=admin ROOST_PASSWORD=... \
    roost capture --target https://192.0.2.10 --tls-fingerprint "$FP" --label lab1 --roost ~/roosts/lab --config fast.yaml
```

### A part of the service

A capture of a whole service can take many minutes. `--only` holds one to the paths it is given, comma-separated, with all
that is under each and what lies on the way there from the service root:

```
printf 'log-entries: 0\nkeep-logs: true\n' > part.yaml
ROOST_USER=admin ROOST_PASSWORD=... \
    roost capture --target https://192.0.2.10 --tls-fingerprint "$FP" --label hot1 --roost ~/roosts/lab \
    --config part.yaml --no-probes --pass2 none --only '/redfish/v1/Systems/*/LogServices,/redfish/v1/Chassis/*/Sensors'
```

A `*` stands for one whole segment of a path. At most 32 paths are taken, each below `/redfish/v1`. Links that lead elsewhere are recorded
and not followed, under the rule `scope`. Where a BMC can expand a collection (`ProtocolFeaturesSupported` in its service
root), a path with a query is that one answer and nothing under it, so that a hundred sensors cost one request:
`/redfish/v1/Chassis/1/Sensors?$expand=.($levels=1)`. Such a path takes no `*`.

It is a capture in every other way: it is paced, sanitized and verified as any is. It says of itself that it is partial, in the
member `only` of its `capture.json`, and so no tool takes what it lacks for what the BMC lacks: serve, `roost gaps` and `roost
scaffold` refuse it. Its use is [a series](author.md#a-series-what-a-bmc-says-of-a-fault), which compares it to others of the
same part. Do not list one in a platform tree.

Sanitizing drops log entries unless `keep-logs` is set, and `log-entries: 0` puts no bound on how many entries of a log are followed.
Read the sanitized entries before you share them: the texts are the vendor's.

### Raw only

`--raw` records and sanitizes nothing. `--key` and `--rules` are refused with it. It is a flag of the command line
alone: no file or variable can skip sanitizing. With `--out` it writes the raw capture there and needs no roost;
otherwise it writes into the roost's `captures/raw/`. Sanitize it later with `roost capture sanitize`.
The directory must be new, or hold only what a run killed before its first request left there. `--resume` refuses such a
leftover, which holds nothing to resume: capture again, and remove it if it is in the way.

## Check before you share

Read the report. It lists counts, what was dropped, what was kept in place, and any findings, by location and never by value.
Its `kept` does show text: each string of the output that no rule knows and that is no setting, link or component's name, by the
member, header or label that holds it, the suspicious ones first. What it has no room for is a `not-shown` finding,
which says how many of the texts may hold a secret; a waiver of it gives that number as its `length`. The run's
last words say how many there are. Look in it for your hosts, places, people and customers; put what you find in a rule file or
a denylist, and sanitize the raw capture again. A clean run says that nothing known is left, not that nothing is. Then run the
residual scan alone and read its exit code:

```
roost capture verify --in ~/roosts/lab/captures/sanitized/lab1-20261208T130052Z
echo $?
```

`capture verify` writes nothing. It exits 0 when the scan is clean and 1 when it finds something, naming each
finding's file and JSON pointer on standard error. Run on a raw capture, which has no report beside it:

```
roost capture verify: no report beside --in, so no rule file is held to its digest
roost capture verify: this cannot vouch that --in is a sanitized output. Checked: ...
roost capture verify: finding in "bodies/24.json" at "/UUID"
roost capture verify: finding in "bodies/61.json" at "/MACAddress"
roost capture verify: finding in "bodies/150.json" at "/UUID"
roost capture verify: 3 residual findings
```

A name in a pointer that is not of the DMTF schemas shows as `<match>`, as in `/Oem/<match>/<match>`, since it may be an original
itself, and no command prints it. Open the finding's `file` and look below the members that the pointer does show, for a
value that has the shape of the finding's `context`, as the report gives it, around the finding's `offset`.

With the report beside the output, as a roost run leaves it, verify applies the rule files the report lists. A
`--rules` you give must name the same files in the same order, and a rule file whose name or SHA-256 differs from
the report's exits 2, naming the file. `base` is not held to its digest, since a new release may change it. Without a
report beside the output, verify says so on standard error and holds no file to a digest, and says what it checked and that it
cannot vouch for the rest: exit 0 then says less. It also exits 1 if the output holds a GUID in groups or in pairs, whose
pseudonym only the report tells from an original. Keep the report beside the output. When the rule files are a roost's, give
`--roost`, or verify exits 2 with the file unknown.

`--denylist FILE` adds words the scan reports, one per line. `--waivers FILE` waives findings you have checked: a
first line `{"waivers":2}`, then one JSON object per finding with its `file`, `pointer`, `offset` and `matcher`, as
the report gives them, and your `reason`. A `credential` finding's waiver also gives the member's `name`, as the
output body spells it, and the value's `length`, as the finding's context gives it; it waives no other value that
comes to stand at the place.

Keep the file in the roost as `waivers/<name>.jsonl`, where `<name>` is the sanitized capture's directory. `roost scaffold`
and `roost gaps` find it there by themselves. Give it to `capture verify` as `--waivers`, and to `capture sanitize` as
`waivers` in its `--config` file.

A collected original glued inside a longer token (a serial inside a longer name, a password written against other
text) is left as it stands and reported as a `kept-<class>` finding, which exits 1 until you waive it or fix the rule
that collected it. Past 64 places of one original, one finding counts the rest, and one waiver of it waives them.
[The sanitize report](../reference/sanitize-report.md) says which are reported.

## How a run spares the BMC

The load contract is what keeps a run from making a struggling BMC worse. A run waits after each request in proportion to the
time it took (`latency-factor`). After a 503, a 429, a timeout or `error-run` errors in a row it backs off, then asks for the
service root until that answers. A `Retry-After` is honoured even beyond `backoff-cap`, within `max-unhealthy`, and a request
that times out twice is not sent again, whatever `retries` says.

## When a run does not end clean

- **1**: the sanitized output has findings. It stays marked, staged beside the raw capture as
  `captures/raw/<name>.sanitized/`. Read the report. Remove the staged output and its report, adjust the rules or
  waive what you have checked, then sanitize the raw capture again: a staging name that exists is refused.
- **3**: the BMC could not be reached, or answered the login with neither a 2xx nor a 401 or 403 (a 503, a 429, a
  400), or its answer to the login broke off. The login is sent once. Resume the run once the BMC answers.
- **10**: a cap, the [load contract](#how-a-run-spares-the-bmc), a signal or a write error stopped the run. Nothing is
  sanitized. Resume it, but for a stop of `max-bodies` or `max-line` in `capture.json`: the capture passed a bound no run
  raises, and it ends. After a write error, such as a full disk, make room first: the log says `the output could not be
  written`, and `capture.json` may name no stop. The first SIGINT (Ctrl-C), SIGTERM or SIGHUP stops the run, which then logs out. A
  second gives up on the logout, so a session may be left on the BMC, and a third ends the process at once. A resume deletes
  the sessions left that the capture names. A stop of `session-dropped` is a BMC that took each login and dropped the
  session again within a minute, as one does that ends the oldest session when another client logs in: see what else logs in,
  then resume. A capture takes 100 resumes.
- **11**: the BMC refused the credentials: a login answered 401 or 403, which is never sent again, or a resource the
  run had read before came to answer 401 as well, or, though the login was taken, nothing that needs one could be
  read. A resource that alone answers 401 to a session the BMC still takes does not end the run: its 401 is recorded,
  a warning in the log names it by its path, [which may hold an identifier](../security.md#boundaries), and the run
  goes on. To tell the two apart the run logs in again once, then asks
  again for the first resource it read that needs a login. With Basic auth there is no login, and a 401 to the first
  request that carries credentials ends the run. A session that served and was then dropped is no refusal: see 10.
- **12**: the logout failed, so a session may be left on the BMC; the request log names it. The capture is sanitized
  all the same. If a login had no answer, as when the run was killed while it waited for one, the BMC may hold a session that no
  file names and no resume can delete: the log says so, and so does every resume of that capture. Look for it in the BMC's own
  list of sessions, or wait until the BMC ends it.
- **13**: sanitizing did not finish. The raw capture is kept; run `roost capture sanitize` on it, with `--rules`
  naming the rule files the run applied: the family's, then those of its `--rules`.

When more than one applies, 12 is reported before 13, and 13 before 1. With `--raw` there is no 1 or 13.

### Resume

```
ROOST_USER=admin ROOST_PASSWORD=... \
    roost capture --resume ~/roosts/lab/captures/raw/lab1-20261208T130140Z --target https://192.0.2.10 \
    --max-requests 100000 --roost ~/roosts/lab
```

`--resume` takes the settings the first run recorded. Only these may be given with it: `--target` (required, and the
recorded one), `--max-requests` and `--max-runtime` (only raised), `--tls-fingerprint`, `--insecure`, `--roost`,
`--key`, `--rules`, `--raw` and `--out`. `--out` names the sanitized output, so it is refused with `--raw`. A `--config` file
may give the same settings but the caps; its other keys are ignored, as the first run's stand. Give `--roost` again
if the first run named a family. A resume settles the rule files afresh: the family's apply again, but a name the first
run gave with `--rules` must be given again. The key is taken afresh too: a resume given no key draws one of its own
for the whole capture, and logs `sanitizing with a key of its own`, even when the first run was given `--key`. Give
`--key` again to keep the pseudonyms of your other runs. A resumed run that completes is sanitized as a first run is.

A run locks its capture directory. `--resume`, `roost capture sanitize` and `roost capture tag` do not wait for a directory
that another process holds, even for a moment: they exit 2 at once. Run the command again when the other is done.

A run is resumed by the version of roost that began it, which its `UNSANITIZED` file names; another refuses. The program may
be either: tyto resumes a run of `roost capture`, and roost one of `tyto capture`, when tyto is built with that version, as
`tyto --version` says. A capture that a tyto from before roost was a program of its own began is resumed by that tyto alone.
A build whose version does not name its code, as one of a changed work tree, resumes nothing.

A resume goes on where the run stopped. It asks again for a resource whose answer a signal cut short, and follows what
that answer links; the cut request keeps its line. A failure the BMC gave itself, such as a 503 or a refusal, stands, and is
not asked again. A probe is never sent twice.

## Sanitize a capture alone

`roost capture sanitize` sanitizes a raw capture directory, or a directory of IPMI dumps (one holding any of `fru`,
`sdr`, `sel`, `lan-print`, `mc-info` and `mc-guid`). A directory that fits both forms, or neither, is refused.

```
roost capture sanitize --in ~/roosts/lab/captures/raw/lab1-20261208T130052Z --key ~/.roost.key --out /tmp/lab1-sanitized
```

`--in` is required, and so is `--roost` or `--out`. `--key` is optional: leave it out and the run draws a key of its
own and discards it. With a roost and no `--out`, the output goes into the roost's `captures/sanitized/<input name>/`
as a capture run's does. `--roost` is ignored when `--out` is given, but for finding the rule files `--rules` names.
The report goes beside the output unless `--report` names it, at a path that git must ignore inside a git work tree. The
exit codes are 0 clean, 1 findings (the output stays marked), 2 usage or stopped, 5 internal.

Stop a run with Ctrl-C (SIGINT), SIGTERM or by closing its terminal (SIGHUP): it exits 2 and takes back what it
wrote, the output, the report and the map. One whose output is whole by then ends as it would have. A second signal ends the process at once and leaves what is
written, which is raw data: remove it.

A map of what was replaced goes beside the output, `<output>.sanitize-map.jsonl`. It holds no original, and with it
[you can put values of your own](fill.md) in the places of the stand-ins.

With the same `--key`, later captures of the same units keep the same pseudonyms, but for
[a few](../data-path.md#keys-and-pseudonyms). Nothing that a run writes leads from a pseudonym back to its original: a value that
only another capture tells of is found by [a denylist](../security.md#before-you-share-a-capture) alone.

So look at the event log of IPMI dumps, the `sel`: its texts can name users and sessions, as in `User ada logged in`, which no rule
knows apart from the Redfish capture. The report lists such texts in `kept`; give the names to `--denylist` to have them found.

### Sanitize what tools print on the server itself

This part was built on invented values, on virtual machines and on listings that are public. Read the whole of your first
outputs, and not the report's `kept` alone.

What `lspci`, `lshw`, `dmidecode` and a listing of `/sys/devices` print as root on a server's own operating system is as raw
as a capture: it holds serial numbers, MAC addresses, GUIDs, WWNs and the host's name. Take it so, into a directory that
nothing but you can read:

```
mkdir -m 700 inband
cd inband
sudo dmidecode > dmidecode
sudo lspci -D -nn -vvv > lspci-vvv
sudo lshw -json > lshw.json
sudo find /sys/devices > sys-devices
cd ..
```

An `lspci` with fewer details can stand beside them as `lspci`. Then sanitize the directory as any other input:

```
roost capture sanitize --in inband --key ~/.roost.key --denylist names.txt --out inband-sanitized
```

`names.txt` holds the names you know, one a line: the site, the rack, the customer, the people. Each that is still in the
output is a finding. `--denylist` can be left out.

Files that are called something else are named with their tools: `--tools a.txt=lspci-vvv,b.txt=dmidecode`. The output has the
tools' names, but a default output has the name of `--in`: give `--out` when that is a host's. The settings that a run logs on
standard error hold the whole path of `--in` and of the other files too: do not share that line when a path names a host.

What the output keeps, and anyone you give it to can read:

- The makers' and models' names, part numbers, versions of firmware and drivers, dates of the BIOS, sizes, speeds and states.
- The machine's layout: PCI addresses, ids and registers, slots by number, NUMA nodes, IOMMU groups, the names of sockets and
  DIMMs, and interfaces and disks under the names that the system gives. The number of a VLAN on such an interface stays.
- The first half of each MAC address, which names the card's maker, unless `replace-oui` is set.
- Any other word that a maker or a site wrote into such a text and that nothing marks: a customer's name in a product's name, or
  a rack's in a family's.

What goes:

- Serial numbers, asset tags, UUIDs, MAC and IP addresses, GUIDs, WWNs and hosts' names become pseudonyms, in their own fields
  and wherever else they stand.
- In a text that is kept, so does or is redacted what follows a label such as `SN`, `S/N`, `Serial No`, `SVCTAG`,
  `Service Tag`, `Asset Tag`, `Host`, `User` or `Owner`, further serial numbers as long after a comma, what follows `Tag`,
  `pw`, `password` or `secret` and a colon or an equals sign, a URL, a mail address, and a name with dots whose last part is
  letters. A name with dots stays in the names that `lspci` takes from its list of ids.
- Some labels are read less strictly, as a maker's names look alike. `SN` with its value joined to it is taken from seven
  characters with four digits on, and `Tag:` from four digits on: `SN750` stays, and so does a serial number as short.
- What a vendor or a site may have written as it liked is redacted: the vendor's fields of the Vital Product Data but PN, EC
  and such, OEM strings, labels, mount points, where a board, a power supply or a battery is, words in a slot's name,
  and the texts of a structure that `dmidecode` has no name for. So are addresses in memory.
- What no reader knows is redacted. The run says on standard error how much that is of each file, and the report's `unread` tells
  of it by shape. Where it is most of a file, the file is not as the tool printed it: take it again.

Then read the report's `kept`. It lists each distinct text of the fields that a maker or a site writes, such as a product's name,
a version, a family or a locator, and of any other field each that holds more than a tool's own words, sizes and numbers of up
to three digits. Look in it for serial numbers, hosts, places and owners, and search the output for the names that you know. A
clean run says that nothing known was found, and not that nothing is left. `kept` does not hold all of the output:

- It is absent while a finding is not waived, unless all of these are of the kind `notice`.
- It stops at 1000 texts of a file or 1 MiB of them, and counts the rest.
- It leaves out the registers that `lspci` prints below a capability, whatever a line says, and what is held to a form or a
  list of words: places on a bus and the names in `sys-devices`. Look through those for a name that is yours. [The
  report's reference](../reference/sanitize-report.md) names each.

- One run is one machine. A serial number, MAC address or name has one pseudonym in every file of the run and in every form,
  and with one `--key` in every run. Case makes no other serial number of one, nor does `0x` before it.
- A serial number becomes `serial-` and twelve digits in two groups, so that verify can tell it from an original. It is
  therefore not the pseudonym that the same number has in a sanitized capture. Those of MAC addresses, UUIDs and IP addresses
  are the same.
- Equal pseudonyms in the outputs of two machines prove nothing. A MAC address has 16 bits of its own, an IPv4 address one of
  about 500, and a serial number 48 bits, or 32 where it is a number of 16 digits such as a WWN: among many machines two may
  get the same by chance.
- A serial number shorter than four letters and digits is redacted in its field, and is not looked for elsewhere. A longer one
  of fewer than six characters, or of letters alone and shorter than twelve, is looked for as a word of its own, as is a host's
  name of two or three characters. One of a few digits alone, a name of two hexadecimal digits, and a word that the tools print
  of any machine, as `disk`, stay elsewhere.
- `roost capture verify --in inband-sanitized` searches an output again. It refuses a directory that holds any other file, and
  exits 1 on one that still holds the `UNSANITIZED` marker, as after a run that found a word of the denylist.

### What a run does with a value it replaces

The rules name the schemas' properties that hold an identifier, a place, a person or a host. A member that no rule names, as in a
vendor's `Oem`, is classed by the last words of its name: `ChassisSN`, `serial_number`, `BMCHostName`, `LastLoginUser`,
`SysContact` and `AdminPin` are replaced, and `SerialConsole` or `HostPowerState` are not. A `License` or `ActivationCode` is a
secret where it is a key of five groups (`XXXXX-XXXXX-XXXXX-XXXXX-XXXXX`). There a value of the schemas'
vocabulary, a word such as `true` or `Enabled`, a date, a small number and a link of the tree stay. So it goes with a header and
with a metric's label. The number that a proxy or server gave a request is redacted, and the hosts in `Via`, `X-Served-By` and
`X-Forwarded-For` are replaced. Where such a header has several words, as `node bmc-r07 rack R12`, those are replaced that are
written as a host or an address, with a digit, a dot, a hyphen or a colon; a plain word is left, and the report's `kept` shows
the header.

A `ServiceLabel` is replaced too, but for one that says only which part of the machine it is on: a word for a part or a slot with
a short number, as `SXM1` or `PCIe Slot 3`, up to four of these with commas between, a memory slot with its processor, as
`P1-DIMMA1`, and a slot of a riser, as `RISER 1 slot 2 (12)`. A label with any other word, a maker's or a product's too, is
replaced, since nothing tells it from a site's own.

A value of fewer than four letters and digits, as the user `bob` or the rack `B12`, is replaced where it stands alone under such
a name, and is not looked for elsewhere, where it would be found inside other words. The same goes for a value that only its
member's name says is an identifier, and that the capture has as an `Id`, a model, a part number or a version too. Each such place
is listed for review. A number too short to draw another for becomes 0.

What tells a product stays: a version, a model, a part's number, a menu's path. A `SKU` does too where the `PartNumber` or the
`Model` beside it, in the same JSON object, has the same text, blanks at the ends aside, and so does any other `SKU` with that
text, as a system's with its chassis's. The rest are replaced, as some makers write the unit's tag there. All with that text
are too, and the part number with them, where it holds a shape that the scan finds, as an address or a digest, where the
capture has it, in any case, as anything else that is replaced, such as a `SerialNumber` or an `AssetTag`.

Some controllers write a card's GUID or MAC address in such a member, as the version of a firmware. One written with colons is
replaced: a MAC address, a GUID in eight pairs and, in a version, one in four groups, a label such as `GUID:` before it or not.
In a registry or a schema, which no rule reads, it is a finding instead, unless a resource of the capture shows it too. Members
that hold a digest, as `Thumbprint`, are left whole.
Four groups that start with a common PCI vendor's number are taken for a device's IDs, unless they are plainly made from a
MAC address. Without colons a GUID or an address cannot be told from a version or a digest: it stays, and nothing says so,
unless a member that a rule names, as `NodeGUID`, shows the same number, or one shows the MAC address that the GUID is
made from. Then each is replaced, in whatever spelling either is written, in small letters if it was in both, and [the two still
agree](../data-path.md); but a GUID of decimal digits alone, which may be a serial number, only in the spellings that were found,
unless the address tells it. roost v0.4.0 and earlier left those with colons as well, and told of them in the report's `kept`
alone: verify such an output with this release, and where that finds one, sanitize the raw capture again.

A value a rule classes as a secret is redacted where it stands and swept from the rest of the capture. When the value is an
ordinary word that logs and lists hold all the time, such as `admin`, `operator` or `default`, or has three characters or fewer,
it is redacted only where something says that it is a password: a member or a header by its name, a URL, `password=...` or an
option such as `-P`. `Admin login successful` stays, and is listed for review.

When the value is a member name or enum value of the DMTF schemas, or a string a vocabulary rule's member such as `Manufacturer`
holds alone that no rule also gives as a name, it is redacted where the rule classed it and replaced wherever it stands inside
a longer string. Where a string holds the word whole, as an enum value or an `Id` does, it is kept, since replacing it would
rewrite every schema and resource that uses the word, and each such place is listed for review. Member names keep it as well,
and so does a URL or a pointer where the word is a whole segment of its path, a place also listed for review; text after a URL
or a file's path is swept as any text is. Read those places before you share the capture. A password in a URL is swept the same way, unless it is such a word or has three characters or
fewer: then it is redacted in the URL alone.

The user, the password and every value of the query of a URL are redacted where they stand, in any text: `smb://LAB\ops:pa/ss@h/a?k=v`
becomes `smb://<redacted:7>:<redacted:5>@h/a?k=<redacted:1>`, with another host. A password may hold signs that end a URL, such as a
quote or a slash.

Some texts may hold a login or something else: a port, a path with an `@`, or the words after the URL, as in
`smb://ops:4471/x@h`, `scp a:b@h:/c`, or a line of a log that was cut off after `smb://ops:pa`. All that may be of the login is
redacted there, from the user to the last `@`, and the run ends with a finding of the matcher `login`. If the text was cut off at
the end of a line, the first word of the next line goes too. Look at the text in the raw capture, at the finding's pointer and
offset, and say in a waiver what it is. Both give the finding's place and its `length`:

```json
{"file":"bodies/12.json","pointer":"/Image","offset":8,"matcher":"login","length":28,"reason":"a login: stays hidden"}
{"file":"bodies/12.json","pointer":"/Image","offset":8,"matcher":"login","length":28,"url":"5f0c1d2e3a4b5c6d","notLogin":true,"reason":"a path with an @"}
```

- The first leaves the text hidden: use it for a login, and where you do not know. Look first at what stands behind the
  redaction in the output, as the run cannot tell where such a login ends. A password with an `@` and blanks, as in
  `smb://ops:P@ss for all@h`, or one that a log broke over two lines may go on there. In an IPMI dump or the metrics it does,
  as they are read line by line. If so, have a rule of the roost redact the whole member, or do not share the output. A copy of the finding's `url` in
  this waiver changes one thing: the waiver holds for that text alone.
- The second says by `notLogin` that the text is no login, which no finding does. It needs the finding's `url` and `length`, and
  shows nothing if either is of another text. Read the text to its end first, as a login may stand behind a URL in it. The next
  run reads the URL as one without a login: it replaces the host, the path of an image and the values of the query, and shows
  the rest, such as the path of any other URL. So a password would be shown there. It holds for that text alone, wherever it
  stands in the capture, and for no other that comes to stand in its place. The `url` is made with the run's key, so give both
  runs the same `--key`. Without one each run draws its own, the waiver finds nothing, and the text stays hidden.

A waiver of either kind settles every place of the same text. The names in the path of a URL are not taken for secrets, so look
there for a user, a token or a serial number.

A BMC may repeat a secret in another spelling: `&` as `&amp;`, `%26` or `\u0026`. The sweep finds a secret of four bytes or
more in the usual escapes of HTML, XML, JSON, URLs and program text, also in two of these, one within the other, and in hex or
base64, as in the base64 of `user:password`. It replaces the secret inside a longer word too, unless the secret is common:
shorter than 8 bytes, or shorter than 16 and all letters or all digits. A common one it replaces only where it stands as a
word of its own.

A text may tell of a secret by a name beside it, as `password=...`, `"Token": "..."`, `<Secret>...</Secret>`, `--password ...`
or `ipmitool -P ...`. The value is redacted there, and looked for elsewhere if it looks like a secret. A value in quotes,
escaped or not, or in brackets ends with them. A token or a key ends at a blank or one of ``, ; & | " ' ( ) [ ] { } < > \``. A
password, a community or another word that a person chooses may hold any of these, so where it has no closing quote or bracket
all is redacted up to the next `name=` or `name: ` after a blank or one of `, ; & |`, or else to the end of the line. In `set
password=tall fence failed, user=x` that takes `failed` too, and the length that the redaction gives counts it. Some values
stay, as they are rarely secrets: a plain word after a colon with more words after it, as in `password: the user must set it`,
a word such as `none`, a number of fewer than four digits, and a word in angle brackets. So does a password that no such sign
tells of, as in `password changed to tall`: look for these in the report's `kept`.

A secret, a serial number or any other original goes too where a text spells it by the numbers of its bytes: four or more in
hex or in decimal, with nothing, blanks, commas, colons, dashes, dots or a line's end between them, with `0x` or `\x` before
each or not, one byte a character or two, or in a dump with its offsets and its column of text. So does one in base64 or hex
that line breaks split, and a serial number in base64 of 12 characters or more. The run of numbers is redacted whole. In an
array of JSON whose elements are such bytes, in rows too, each number becomes 0, and the report's `review` lists the first.
Where the elements are lines of a dump, those that the original stands on are redacted. A text in base64 is read, what it holds
is replaced as anywhere, and it is written in base64 again. A long one may then be a `base64` finding, as any is. A name of
letters alone stays in the numbers of bytes.

A MAC address, a UUID and an IPv6 address go also where the numbers are its own bytes, as `11 02 00 5e 5a 7e 91` in an answer
of IPMI, a UUID in the byte orders of IPMI and of SMBIOS too. An IPv4 address has only four bytes, which other numbers may
equal by chance: it goes only where they stand alone or after one more byte, and only if three of them are 10 or more. So `0
10 44 17 93` goes, and `10 0 0 1` stays, as does an address in the middle of longer raw data. Nothing tells of these, so
search a dump for them yourself. Bytes written in reverse, in words with their last byte first, in octal, or one a member of
an object are not read either.

It does not replace a secret that is escaped and then in hex, or that is in another character set, compressed or
hashed. As a check, the run decodes what it wrote, up to three codings deep, and looks for each secret again. One it finds is a
`kept-secret` finding, and the run exits 1. A common secret counts there only where it is the password of a `user:password` in
hex or base64. The check knows only the secrets that the run found. `roost capture verify` knows none: it looks for what has the
shape or the place of a secret, so it cannot find a password that a BMC repeats in plain text.

A capture run removes the password it logs in with before it writes a body, in the same spellings. The JSON of the body counts
as one of the two escapes. So the password can stay in a string that holds JSON which holds it escaped again, and nothing
tells you: the sanitizer does not know that password. Use an account made for the capture, and change its password after it.

A BIOS setting under a name that reads as a credential's is no `credential` finding when the attribute registry the `Bios`
resource names, held in the capture, declares that attribute an enumeration and lists the value: it is one of a fixed set of
choices, not a secret. With that registry missing, unreadable or too large, the value is reported. One kind is not: where the
capture has no such registry, `Setup`, `Always`, `Never`, `Enabled` or `Disabled` says when a password is asked for, under a
name that ends in `PasswordCheck`, `PasswordPrompt`, `PasswordRequired` or `PasswordPolicy`, with `_` and four hex digits after
it or not. A setting that any attribute registry in the capture declares a password is redacted whatever its name is, so take
the registries with the capture. Its value is swept from the rest of the capture only where it looks like a secret: eight
characters or more, of two or more kinds, and no ordinary word. A shorter or plainer one, such as `Auto` or `0000`, is redacted
elsewhere only where a member with a credential's name holds the whole of it, so look for it yourself before you share the
capture.

`--trace` and `--metrics` sanitize a recorded trace and an exporter's `/metrics` file taken with the capture, with the
same mapping, into `--trace-out` and `--metrics-out`. The metrics output is marked by `<metrics-out>.UNSANITIZED`
beside it, which comes off only when the run finds nothing. Inside a git work tree `--out`, `--report`, `--trace-out`
and `--metrics-out` must be git-ignored, or the run is refused. Keys of the `--config` file tune the sweep: `keep-logs` (which `capture` takes too),
`drop-etags`, `time-shift`, `replace-oui`, `max-input` and `max-body`.

A sanitized capture shows when it was taken. `time-shift`, as `-1000h`, hides that as well as it can. It adds one duration, of
whole seconds, to the times that tell it, each in its own form, so their order and distances hold:

- `start`, `end` and each run's `start` in `capture.json`, and the `start` of a trace. `skew` is left out;
- in the headers of a capture and a trace, `Date`, `Last-Modified`, `Expires`, `If-Modified-Since`, `If-Unmodified-Since` and a
  `Retry-After` that is a date;
- in bodies, what the machine's clock wrote under a name of the DMTF schemas, `Oem` included: `DateTime`, `Timestamp`,
  `Created`, `CreatedTime`, `Modified`, `EventTimestamp`, `LastUpdated`, `ReadingTime`, `StartTime`, `EndTime`, `InstallDate` and
  the like, with `LastResetTime`, `ManufacturingDate` and `ProductionDate`. One written with no zone moves too;
- each copy of one of these, to the second, wherever else it stands: in an `Id`, a link, a URL, a message, an `ETag`, without its
  separators or as a count of seconds. A link still leads to what it led to.

**It is no guarantee.** Read the report's `review` before you share the output: it lists the places of the times that may be real
and stay, one entry for each member or header of a file, with a `count` where there are more. A `Date` or a `Created` that
cannot be read, a date alone under a shift of less than a day, a date in a message that is no copy, a member of the
maker's own such as `BootStamp`, a header such as `Warning` or `Sunset`, and a body that is no JSON all come there. So does all
that is not moved at all: the `sel` and the other dumps of IPMI, in-band output, and the values and timestamps of a metrics file.
Change what you find by hand, or do not share the file.

These stay and are not listed:

- a time before 2001, in any form, which tells of a clock that was never set, and one after 2100. So do `0`, `4294967295` and the
  last second that 32 bits hold, which stand for no time;
- dates that a person or a maker set, from which a reader who knows them would tell the shift: those of certificates, licenses,
  passwords, releases, calibrations and maintenance windows, and in `DaylightSavingTime` those of the change to summer time;
- registries and schemas, which are public.

Where a `Last-Modified` moves, the answer's `ETag` goes and is in `droppedETags`, as a server may make the one of the other. A tag
that a request's condition or the body's `@odata.etag` names stays, as a replay needs it, and is listed.

Not looked for, so look yourself where it matters:

- a count of seconds in a text, or under a name that has none of `time`, `date`, `stamp` and `clock` in it; a time of day with no
  date; a year or a month alone; a date in a form of few machines, or coded, as in a tag that is a hexadecimal number;
- what a body holds that could not be decoded, and a password's expiry that the machine worked out from the day it was set;
- the name of the output. One made by default is the raw capture's, `<label>-<time>`: name another with `--out`.

Anyone who knows the true time of one event can work out the shift, so do not share it or use it twice. The run's log on
stderr says the shift, so keep that to yourself too. Releases before v0.6.0 kept the true start of a sanitized capture
whatever the settings were: one that you shared earlier tells when it was taken.

A capture that says it is complete, and whose bodies or probes were numbered past the last line of its `requests.jsonl`, has lost
lines, as in a copy that was cut short. It is refused: copy or capture it again.

## What the capture is for

A sanitized capture is what a simulated node is made from. [characterize.md](characterize.md) goes on from here: it names
the capture in a platform tree of the roost and checks the result. [tyto](https://github.com/sineferro/tyto) then serves it.
[Its guide][tyto: serve.md] says how, and [another][tyto: characterize.md] walks the steps on this page with no BMC, on a
node of your own.

[tyto: characterize.md]: https://github.com/sineferro/tyto/blob/main/docs/guides/characterize.md
[tyto: serve.md]: https://github.com/sineferro/tyto/blob/main/docs/guides/serve.md
