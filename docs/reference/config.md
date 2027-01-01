<!-- Generated from the code by go test ./cmd/roost -run '^TestReferences$' -update. Do not edit. -->

# Settings

Each setting of a command, and where it may be given. A value is taken from the command line first,
then the environment, then the `--config` file, then the default. The file is one YAML mapping of setting names
to values, at most 1 MiB, and an unknown or repeated key is refused. A credential is read from the environment alone.
A fixed setting is no setting: its default always stands. A `ROOST_` variable whose name no command
reads is refused, naming it, except those that begin `ROOST_TEST_`, which belong to the tests. tyto has these
commands too and reads `TYTO_` variables: where one is set, and nothing gives roost the same setting, roost says so on
standard error and goes on without it.

## `roost capture`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `target` | flag, file |  | https://host[:port] of the BMC; required |
| `label` | flag, file |  | the label of the run, one path element; required |
| `controller` | flag, file | `bmc` | the controller's role |
| `note` | flag, file |  | an operator note |
| `state` | flag, file |  | the named states the capture shows, comma-separated: at most 8 ids of lower-case words joined by hyphens |
| `unit` | flag, file |  | the opaque label of the unit the capture is of: lower-case, at most 32 characters |
| `out` | flag, file |  | the output directory: the sanitized capture, or with --raw the raw one; default: in the roost |
| `auth` | flag, file | `session` | session or basic |
| `tls-fingerprint` | flag, file |  | SHA-256 of the expected leaf certificate, in hex, colons allowed |
| `ca` | file |  | a PEM file of the CAs that verify the target when nothing pins its certificate; default: the system's |
| `interval` | file | `250ms` | least time between request starts |
| `timeout` | file | `60s` | time allowed to each request |
| `max-body` | file | `64MiB` | largest body kept, in bytes, KiB or MiB; above zero |
| `backoff-base` | fixed | `5s` | first wait after a failure |
| `backoff-cap` | fixed | `5m` | longest wait after a failure |
| `retries` | fixed | `3` | times a failed request is retried |
| `error-run` | fixed | `5` | error answers in a row that set off a back-off wait and a health check |
| `max-requests` | flag, file | `50000` | requests after which the run stops |
| `max-runtime` | flag, file | `2h` | time after which the run stops |
| `relogin-window` | fixed | `60s` | time after a login within which a 401 sets off no other |
| `latency-factor` | fixed | `1` | times the previous request's time to wait after its end; 0 turns it off |
| `health-fails` | fixed | `3` | failed health checks in a row that stop the run |
| `max-unhealthy` | fixed | `10m` | cumulative unhealthy time that stops the run |
| `probe-timeout` | fixed | `270s` | time allowed to each probe |
| `no-probes` | flag, file | `false` | send no probe |
| `only` | flag, file |  | the part of the service to capture: paths under /redfish/v1, comma-separated, each with all under it; a segment that is * stands for any one, and a path with a query is that one answer |
| `family` | flag, file |  | the platform family, of the roost or built in: its seeds are added and its relay systems named |
| `roost` | flag, `ROOST_ROOST`, file |  | the roost the run is for; read on each run, never recorded in the capture |
| `log-pages` | file | `2` | pages fetched after the first, per log entry collection |
| `log-entries` | file | `20` | entry resources fetched per log entry collection |
| `max-members` | file | `2000` | members followed per collection over all its pages, but for log entry collections, Registries and JsonSchemas |
| `max-links` | file | `500000` | links the crawl holds before the run stops; above zero |
| `max-link-bytes` | file | `256MiB` | bytes of link text the crawl holds before the run stops, in bytes, KiB or MiB; above zero |
| `pass2` | flag, file | `default` | what the second pass fetches again: default, all or none |
| `pass2-delay` | file | `60s` | wait before the second pass |
| `pass2-changes` | fixed | `10000` | changes kept per resource in volatile.json |
| `user` | `ROOST_USER` |  | a credential |
| `password` | `ROOST_PASSWORD` |  | a credential |
| `key` | flag, `ROOST_KEY`, file |  | a file of 32 random bytes, private to its owner, outside any git work tree; optional: without it the run draws a key and throws it away, so its pseudonyms cannot be matched later |
| `rules` | flag, file |  | names of rule files, embedded in the binary or in the roost's sanitizer directory, comma-separated; base is always applied; those the --family file names come first |
| `denylist` | file |  | a file of words the residual scan reports, one per line |
| `waivers` | file |  | a file of waivers for residual findings |
| `keep-logs` | file | `false` | keep log entries, swept in place, instead of dropping them |
| `raw` | flag |  | write the raw capture only, and sanitize nothing |
| `insecure` | flag |  | take the target's certificate unverified when nothing pins it |
| `config` | flag |  | YAML file of flag values |
| `resume` | flag |  | a capture directory to go on with; --target is required with it, and only --max-requests, --max-runtime, --tls-fingerprint, --insecure, --roost, --key, --rules, --out, --raw and --config may be given beside them |

## `roost capture fill`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `in` | flag |  | a sanitized capture directory or directory of IPMI dumps or of in-band output; required |
| `map` | flag |  | its map; default: \<name of --in\>.sanitize-map.jsonl beside it |
| `values` | flag |  | a YAML file with the values of variables of the map; required but with --print-variables |
| `out` | flag |  | the output, a new path; required but with --print-variables |
| `key` | flag |  | a file of 32 random bytes, private to its owner, outside any git work tree, from which the variables that --values leaves out are drawn anew; without it they stay |
| `print-variables` | flag | `false` | write the variables and what each is now as a file for --values, and nothing else |

## `roost capture sanitize`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `in` | flag, file |  | a capture directory or directory of IPMI dumps or of in-band output; required |
| `tools` | flag, file |  | the files of --in that hold in-band output, each as FILE=TOOL, comma-separated, where TOOL is lspci, lspci-vvv, lshw.json, dmidecode or sys-devices; default: the files that have a tool's name |
| `out` | flag, file |  | the output, in the input's form; default: staged in the roost and moved into it when clean |
| `roost` | flag, `ROOST_ROOST`, file |  | the roost a default output goes into, required without --out, and whose sanitizer directory holds the rule files --rules names |
| `key` | flag, `ROOST_KEY`, file |  | a file of 32 random bytes, private to its owner, outside any git work tree; optional: without it the run draws a key and throws it away, so its pseudonyms cannot be matched later |
| `rules` | flag, file |  | names of rule files, embedded in the binary or in the roost's sanitizer directory, comma-separated; base is always applied |
| `denylist` | flag, file |  | a file of words the residual scan reports, one per line |
| `waivers` | file |  | a file of waivers for residual findings |
| `report` | flag, file |  | the report file; default \<output name\>.sanitize-report.json beside the output; inside a git work tree it must be git-ignored |
| `keep-logs` | file | `false` | keep log entries, swept in place, instead of dropping them |
| `replace-oui` | file | `false` | replace each MAC's OUI with 02:5A:5A |
| `time-shift` | file | `0s` | add this, in whole seconds, to the times that tell when the input was taken: the dates in HTTP headers, the start and end of a run, and in bodies the times that a machine's clock wrote or that a part was made at, with their copies; it hides dates as well as it can, so read the report's review before sharing; IPMI dumps, in-band output and metrics keep theirs, which it lists |
| `drop-etags` | file | `false` | drop the ETag of each body the run changed, which hashes the original values |
| `max-input` | file | `4294967296` | the most bytes a capture directory's files and bodies may total; raises 4 GiB |
| `max-body` | file | `67108864` | the most bytes of one body of a capture directory; raises 64 MiB, up to 1 GiB |
| `trace` | flag, file |  | a recorded trace directory taken with the input, sanitized with the same mapping |
| `trace-out` | flag, file |  | the trace's output, a new directory; required with --trace |
| `metrics` | flag, file |  | an exporter /metrics file taken with the input, sanitized with the same mapping |
| `metrics-out` | flag, file |  | the metrics file's output, a new file; required with --metrics |
| `config` | flag |  | YAML file of flag values |

## `roost capture tag`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `in` | flag |  | the capture directory, raw or sanitized, which must be complete; required |
| `state` | flag |  | the states the capture shows, comma-separated, in place of any it records |
| `unit` | flag |  | the opaque label of the unit the capture is of, in place of any it records |
| `family` | flag |  | the family the capture is read as, in place of any it records |

## `roost capture verify`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `in` | flag |  | the sanitized output: a capture directory or directory of IPMI dumps or of in-band output; required |
| `roost` | flag, `ROOST_ROOST` |  | the roost whose sanitizer directory holds the rule files the output was made with |
| `rules` | flag |  | names of rule files, embedded in the binary or in the roost's sanitizer directory, comma-separated; base is always applied; default: those the output's report lists |
| `denylist` | flag |  | a file of words the residual scan reports, one per line |
| `waivers` | flag |  | a file of waivers for residual findings |
| `max-input` | flag | `4294967296` | the most bytes a capture directory's files and bodies may total; raises 4 GiB |
| `max-body` | flag | `67108864` | the most bytes of one body of a capture directory; raises 64 MiB, up to 1 GiB |

## `roost check`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `roost` | flag, `ROOST_ROOST` | `.` | the roost; the working directory by default |

## `roost gaps`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `capture` | flag |  | a sanitized capture of the roost, by its name in captures/sanitized or its directory there; every capture of the roost by default |
| `json` | flag |  | print the gaps as one JSON object |
| `propose` | flag |  | print the YAML that would close each gap, in place of the gaps; not with --json |
| `series` | flag |  | a directory with a series.yaml and the captures that it lists: print what followed from each trouble of them, held to what the roost states, in place of the gaps; not with --capture |
| `set` | flag |  | the controller set that --series is held to, by its file in the roost, platforms/\<tree\>/controllers/\<controller\>/\<level\>.yaml; the only one whose hardware has its signals by default |
| `against` | flag |  | a directory with another series of the same troubles, as of a simulated BMC: hold --series to it in place of the roost; not with --set or --propose |
| `roost` | flag, `ROOST_ROOST` | `.` | the roost; the working directory by default |
| `denylist` | flag |  | a file of words the residual scan reports, one per line, as capture verify takes it |
| `waivers` | flag |  | a file of waivers for residual findings, as capture verify takes it |

## `roost layout`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `roost` | flag, `ROOST_ROOST` | `.` | the roost; the working directory by default |
| `json` | flag |  | print one JSON object |

## `roost pci`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `roost` | flag, `ROOST_ROOST` | `.` | the roost; the working directory by default |
| `platform` | flag |  | the platform tree to write into, or that has the layout; required |
| `computer` | flag |  | the computer of its hardware that was listed; required |
| `name` | flag |  | the name of the layout, as that of the firmware level; required, but with --against |
| `from` | flag |  | where the listings were taken, in words that the file keeps; required, but with --against |
| `firmware` | flag |  | the firmware the listings were taken at, as \<kind\>[/\<class\>].\<firmware\>=\<version\>, with commas between |
| `parts` | flag |  | the components that functions are of, as \<address\>=\<component\>, with commas between |
| `replace` | flag |  | write in place of a layout of that name |
| `against` | flag |  | the name of a layout to compare the listings with, in place of writing one; with no flag but --roost, --platform, --computer and --guest |
| `guest` | flag |  | the listings to compare are of a guest that is shown the layout |

## `roost plant`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `roost` | flag, `ROOST_ROOST` | `.` | the roost; the working directory by default |
| `json` | flag |  | print one JSON object |

## `roost record`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `upstream` | flag, file |  | https://host[:port] of the BMC; required |
| `label` | flag, file |  | the label of the run, one path element; required |
| `intent` | flag, file |  | read-only or write; required. It is stated and not enforced: record verify lists the writes of a read-only run |
| `listen` | flag, file | `127.0.0.1:8443` | the loopback address to listen on |
| `out` | flag, file |  | the output directory; default captures/raw/\<label\>-\<UTC\>/ |
| `path-rules` | file |  | a YAML file listing patterns that template a path segment |
| `ca` | file |  | a PEM file of the CAs that verify the upstream |
| `insecure-upstream` | flag |  | take the upstream's first certificate and pin it for the run |
| `max-auth-failures` | fixed | `2` | refused logins after which credentials are no longer forwarded |
| `drain` | fixed | `5m0s` | how long a stop lets requests in flight run |
| `debug` | flag, file | `false` | write a debug log into the output directory |
| `config` | flag |  | YAML file of flag values |

## `roost record ipmi`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `log` | flag |  | the file each call is logged to; required |
| `ipmitool` | flag | `ipmitool` | the ipmitool to run |

## `roost record sanitize`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `trace` | flag, file |  | a recorded trace directory |
| `trace-out` | flag, file |  | the trace's output, a new directory; required with --trace |
| `metrics` | flag, file |  | an exporter /metrics file |
| `metrics-out` | flag, file |  | the metrics file's output, a new file; required with --metrics |
| `roost` | flag, `ROOST_ROOST`, file |  | the roost whose sanitizer directory holds the rule files --rules names |
| `key` | flag, `ROOST_KEY`, file |  | a file of 32 random bytes, private to its owner, outside any git work tree; optional: without it the run draws a key and throws it away, so its pseudonyms cannot be matched later |
| `rules` | flag, file |  | names of rule files, embedded in the binary or in the roost's sanitizer directory, comma-separated; base is always applied |
| `denylist` | file |  | a file of words the residual scan reports, one per line |
| `waivers` | file |  | a file of waivers for residual findings |
| `report` | flag, file |  | the report file; default \<output name\>.sanitize-report.json beside the output; inside a git work tree it must be git-ignored |
| `keep-logs` | file | `false` | keep log entries, swept in place, instead of dropping them |
| `replace-oui` | file | `false` | replace each MAC's OUI with 02:5A:5A |
| `time-shift` | file | `0s` | add this, in whole seconds, to the times that tell when the input was taken: the dates in HTTP headers, the start and end of a run, and in bodies the times that a machine's clock wrote or that a part was made at, with their copies; it hides dates as well as it can, so read the report's review before sharing; IPMI dumps, in-band output and metrics keep theirs, which it lists |
| `max-input` | file | `4294967296` | the most bytes a capture directory's files and bodies may total; raises 4 GiB |
| `max-body` | file | `67108864` | the most bytes of one body of a capture directory; raises 64 MiB, up to 1 GiB |
| `config` | flag |  | YAML file of flag values |

## `roost record verify`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `denylist` | flag |  | a file of words that must not appear, one a line |
| `waivers` | flag |  | a file of waived findings, each naming its file relative to the trace |

## `roost scaffold`

| Setting | Given by | Default | Meaning |
| ------- | -------- | ------- | ------- |
| `capture` | flag |  | a sanitized capture of the roost: its name in captures/sanitized, or its directory there; required |
| `platform` | flag |  | the name of the platform tree to write, which must not be there; required |
| `machine` | flag |  | the name of a machine to write too, from the capture's answers, which must not be there; the tree's set then lists it beside the capture |
| `roost` | flag, `ROOST_ROOST` | `.` | the roost; the working directory by default |
| `denylist` | flag |  | a file of words the residual scan reports, one per line, as capture verify takes it |
| `waivers` | flag |  | a file of waivers for residual findings, as capture verify takes it |
