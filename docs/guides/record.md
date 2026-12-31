# Record a client

Record what a Redfish client sends to a BMC, and what the BMC answers, with `roost record`. The client talks to a relay
on loopback, which passes every request to the BMC unchanged and writes each exchange to a trace. To record the BMC's
own service instead, see [capture.md](capture.md).

A trace holds the client's credentials and the BMC's real values, so treat it as raw data: read
[security.md](../security.md), keep it on the machine where it was taken, and share only a sanitized trace that
`roost record verify` has passed.

Every flag and exit code named here is listed in [cli.md](../reference/cli.md), [config.md](../reference/config.md)
and [exit-codes.md](../reference/exit-codes.md).

## Record

Start the relay, pointed at the BMC:

```
roost record --upstream https://192.0.2.10 --label lab1 --intent read-only --listen 127.0.0.1:18080 --insecure-upstream
```

`--upstream`, `--label` and `--intent` (`read-only` or `write`) are required. `--listen` must be a loopback address
with its port; the default is `127.0.0.1:8443`. The relay makes a certificate for the run and logs its fingerprint on
standard error at start:

```
{"level":"info","msg":"listening",...,"listen":"127.0.0.1:18080","fingerprint":"7ceff671..."}
```

`--insecure-upstream` takes the BMC's first certificate and pins it for the run, as a BMC with a self-signed
certificate needs. It is a flag of the command line alone, and is refused with `ca`. Without it the relay verifies the
BMC's certificate against the system's CAs, or against those of a PEM file named by `ca` in the `--config` file.

Point the client at the relay, and run it as you would against the BMC:

```
curl -sk -u admin:... https://127.0.0.1:18080/redfish/v1/Systems
```

A request must say its length: one with `Transfer-Encoding`, as a client sends that streams its body, is refused. The
client gets a 400 with no body and a closed connection, the BMC gets nothing, and the request's line has the status
`refused-request`. Have the client send `Content-Length`: with curl, give the body with `--data-binary @file`, not with
`-T -` or a `Transfer-Encoding` header; in a library, give it the whole body or its size, not a stream. A client that can
only send chunks cannot be recorded. An answer may be chunked.

The relay sends a few requests of its own, with the client's credentials, to learn the role of the account the client uses.
At the first sign that the credentials are good (a session created, or a 2xx to a request with Basic credentials for a
path that needs them) it reads `/redfish/v1/AccountService/Accounts` and then its members, one by one, until the one with
the client's user name: once in a run, on a connection of its own, GETs alone, at most 65. So the BMC's audit log shows them
under the client's user, and a 401 to one with Basic credentials counts as a refused login. The trace holds each as a line
whose `origin` is `proxy`, with its answer: the BMC's account names and roles, which the client may never have asked for. It
holds the role as a record of its own, `unknown` when it could not be read. No setting turns this off.

Stop the relay with Ctrl-C (SIGINT), SIGTERM or SIGHUP. It stops accepting and gives the requests in flight a fixed drain time
to finish. A second signal cuts them at once, and a third ends the run without waiting for the trace's writes.

The relay sets no deadline of its own on a connection: not on the client's handshake or its wait for a request, nor
on the dial and handshake to the BMC. It waits as long as the client does, so that a trace records the client's own
timeouts against a BMC that stalls, not the relay's. Give the client a timeout. A client that leaves ends what the
relay was doing for it, a dial or handshake to the BMC included, and its line records a timeout. A stop ends a
connection waiting for a request at once, and the drain bounds the rest.

The trace goes to `--out`, a new directory, or by default to `captures/raw/<label>-<UTC time>/` under the root of the
git work tree you run in, or under the working directory outside one. Inside a git work tree the output must be
git-ignored, or the run is refused. It holds `trace.jsonl`, `bodies/` and the `UNSANITIZED` marker.

The relay serves at most 128 client connections at once, and closes one past them before its handshake. Its trace is
held to the size every tool that reads a trace whole can take ([bounds.md](../bounds.md#record-and-traces)): past it the
run says so once in its log, and keeps no more lines, though it goes on relaying.

The relay counts refused logins and stops forwarding credentials after a fixed number (exit 11). Exit 10 means a
record was lost, or a connection was turned away at the relay's cap, so the trace is incomplete, and 13 that the
drain cut a request in flight; the rest are in [exit-codes.md](../reference/exit-codes.md).

The count of refused logins is of the whole run: a login that succeeds does not set it back. Requests already on their way when
the limit is reached still finish, so a client that sends several at once can have more refused than the limit, which matters
where the BMC locks an account.

`--debug` writes a debug log into the output directory. `path-rules`, a key of the `--config` file, names a YAML list
of patterns, each templating a path segment in the trace beside the default ones.

`roost record` reads no environment variable. Like every roost command but `record ipmi` it leaves alone a variable that
another command reads, and refuses, with exit 2, a `ROOST_` variable that no command reads.

## Summarize

```
roost record summarize ~/work/captures/raw/lab1-20261208T130113Z > summary.json
```

The summary is JSON: per method and path template the count, the status counts and timing percentiles, then the
polling cadence, actions, the property names of PATCHes, session and protocol use, and errors. It holds templates,
counts, timings and property names, never a value, and says whether its input carries the marker and the sanitizer's
stamp. A template keeps a path's segments as the trace holds them, so the summary of a raw trace, one still
marked, holds its serials and names as path segments, and is raw too: keep it with the trace, and summarize the
sanitized trace to share.

Two members say what the trace lacks: `lost`, the lines that the run could not write, a connection turned away at its cap among
them, and `cut`, the requests that its end cut short. Where either is not 0, standard error says so too: every other figure is of
the lines the trace has, so a count may be too low and an interval too long. A PATCH whose property names are not all listed has
`propertiesCut`: [some passed a bound](../bounds.md#record-and-traces), or a body was not stored whole.

A run that was killed may leave a trace whose last line is cut short. `record summarize` and `record sanitize` read it up
to that line, leave the line out and say so; `record verify` takes only a whole trace, as the sanitizer writes one.

## Sanitize and verify

```
roost record sanitize --trace ~/work/captures/raw/lab1-20261208T130113Z --trace-out /tmp/lab1-trace --key ~/.roost.key
roost record verify /tmp/lab1-trace
echo $?
```

`record sanitize` takes the optional sanitizer key of [capture.md](capture.md#before-you-start), and writes a new
trace at `--trace-out` and its report beside it. `--metrics` with `--metrics-out` sanitizes an exporter's `/metrics`
file the same way, in the same run, with the same mapping. `--rules`, `--report` and the keys
of the `--config` file are those of `roost capture sanitize`, but for `drop-etags`; `time-shift` moves
[the times that tell when the trace was taken](capture.md#sanitize-a-capture-alone). Inside a git work tree each output
must be git-ignored, as a capture's output must, or the run is refused; a metrics output is
a file, so a pattern for directories alone, such as `metrics/`, does not count for it. Ctrl-C stops a run, which takes back
what it wrote, [as it does there](capture.md#sanitize-a-capture-alone).

In a request, the value of a member, a form field or a header whose name reads as a credential's, as
[the report's page](../reference/sanitize-report.md) lists them for an answer, is redacted where it stands. A form field's
name is read wherever the client writes it beside the value: in an urlencoded body, whatever its type says, in the head
of a multipart body's part, whole, cut short or kept as a sidecar of its own, in a line of text, a command's option or an
XML element. A field named for a user is swept as an account. Every query value but those of Redfish's own
parameters is redacted too.

A credential that a request shows is swept from the whole trace, wherever it stands as a word. One of three characters or
fewer, or that is an ordinary word (`admin`, `root`, `public`), cannot be told from the word: it is redacted where it is the
whole of a string or a header's value, after a credential's name, and in the answer to its own request. Any other is found [in
the usual spellings of a BMC](capture.md#what-a-run-does-with-a-value-it-replaces) too. A place that still holds one as it was
spelled is a `kept-secret` finding, whose context names the member that held it, so the run exits 1: read those places, and
waive each that is only the word. In any text of a trace a value that stands right beside a credential's name, as in
`pass=...`, `--password ...`, `"BindPw": "..."` or `<Password>...</Password>`, and a `Basic` credential are redacted, whether
or not a request showed them.

A BIOS setting that an attribute registry in the trace declares a password is redacted whatever its name is, in an answer's
`Bios` resource and in a request that sets it, and swept from the rest where it looks like a secret; a short or plain one, such
as `0000`, can stay in other text, so look for it yourself. Without that registry in the trace the sanitizer
cannot know such a setting by a name that says nothing, such as `SETUP001`: it is neither redacted nor found. So have the
client read the BIOS attribute registry while you record.

The sanitized trace keeps its marker. When its scan finds nothing, `record sanitize` stamps it, and a clean
`record verify` of the stamped trace then removes the marker. A metrics output is one file, so its marker stands
beside it, as `<metrics-out>.UNSANITIZED`, and `record sanitize` removes it only when the run finds nothing: a run that
exits 1 leaves the metrics output marked, raw until its findings are dealt with. `record verify` exits 0 when clean
and 1 on a finding, which it names by file and place on standard error, never by value:

```
roost record verify: hex finding in "trace.jsonl" at "/3/respHeaderList/5/1"
roost record verify: 1 finding
```

Beside every shape the sanitizer's own scan knows, it finds each credential by the place it stands in, whatever the value
looks like: a credential header, a credential's field in a request's body, a value that a base rule names a secret, a
URL's password and a value beside a credential's name in any text. So it exits 1 for a raw trace that holds a login.

Of a trace without the sanitizer's stamp it says that it cannot vouch for it, and what it checked. Exit 0 then says only that
the scan found nothing: a serial number, a host or a user has no shape for it to find. Such a trace is raw, is the output of a
run with findings, or was changed after; do not share it. A MAC address whose fourth octet is that of a pseudonym, `5a`, is
then a finding, unless the run's report stands beside the trace and lists it.

In a trace declared `read-only`, it also lists each request answered 2xx that is not a GET, a HEAD, or a session's
create or logout.

A finding you have checked is waived in a waiver file: a first line `{"waivers":2}`, then one JSON object per finding
with its `file` (under `trace/`, as the report names it), `pointer`, `offset` and `matcher`, and your `reason`; a
`credential` finding's also gives the member's `name` and the value's `length`. Name
the file as `waivers` in the `--config` file of `record sanitize`, so the output is stamped, and with `--waivers` to
`record verify`:

```
printf 'waivers: waivers.jsonl\n' > sanitize.yaml
roost record sanitize --trace <trace> --trace-out /tmp/lab1-trace --key ~/.roost.key --config sanitize.yaml
roost record verify --waivers waivers.jsonl /tmp/lab1-trace
```

## Log ipmitool calls

`roost record ipmi` stands in front of `ipmitool`. It appends one JSON line per call to `--log`, holding the call's
sub-command words and option names and never a value. `ipmitool` then takes its place, with the arguments unchanged, so a
signal sent to the command reaches it, and it ends as `ipmitool` does:

```
roost record ipmi --log ~/ipmi-calls.jsonl -- -I lanplus -H 192.0.2.10 -U admin -E sdr list
```

That call logs:

```
{"verbs":["sdr","list"],"options":["-I","-H","-U","-E"]}
```

The words are logged up to the first that is not one of ipmitool's own: a vendor's OEM sub-command logs `"verbs":[]`.

`--ipmitool PATH` names the program to run; the default is `ipmitool` on the path. The log is created mode 0600 and
must stay a private regular file. Exit 2 means `ipmitool` was not run. Unlike the other commands, `record ipmi` refuses
no `ROOST_` variable: it passes the environment to `ipmitool` as it is.
