# Compatibility

What a later release of roost is meant to keep, from v0.1.0 on, and what it may change. Each is an aim, not a guarantee:
where one cannot be kept, the release notes say so.

## What holds

- **The formats.** Each kind names the version of its format, and a version that a build does not read is refused, never
  read in part. The refusal says that a later release may read the file and, where the file names a build of ours, which wrote
  it. A build reads what every release before it wrote, those of tyto from before roost was a project of its own included:
  - a roost's files, `roost/v1`, which grows [as the format's page says](reference/roost.md#compatibility), and which
    [old files](guides/old-roost.md) call `tyto/v1`;
  - a capture, `format` 1, which grows [as its page says](reference/capture-format.md#how-the-format-changes);
  - a trace, [`format` 1](reference/trace-format.md). A release up to v0.9.2 refuses a trace of a later one that says of a part
    of an upload that it [could not be stored](reference/trace-format.md#body-record);
  - a sanitize report, [`report` 2 and 3](reference/sanitize-report.md), that of in-band output and of IPMI dumps included.
    Members may be added within a version, so a script skips those it does not know. A run writes `3` only where the output holds
    a GUID's pseudonym in groups or in pairs, which a release up to v0.4.1 would take for an original. Such a release's
    `capture verify`, `gaps` and `scaffold` refuse that report and say that a later release may read it. Its `check` and
    `capture tag` read no report and work as before, and so do the checks, the compare and the serve of a tyto built on it. Its
    `record verify` reports each such GUID of a trace as a finding;
  - a waiver file, whose first line is `{"waivers": 2}`. Its form holds. Whether a waiver still finds its place does not: a
    later release may find the value at another offset or by another matcher, and the finding is then open again. So does one
    that waived what may be a URL's login under the matcher `credential`, which is `login` since: the text is hidden now;
  - a map of variables, [`sanitizeMap` 1](reference/sanitize-map.md), beside the output that it is of.
- **The keys of a machine**, such as `host.power`: within `roost/v1` a key that [their page](reference/keys.md) documents keeps
  its form and its meaning, all but the inner ones that it lists. More keys may come, and more words that a key's value may be,
  so a reader passes over those that it does not know.
- **The key file**: 32 bytes and nothing else, readable by its owner alone.
- **The pseudonyms**: one key and one [scheme](data-path.md#keys-and-pseudonyms) give one original the same pseudonym in every
  release, with the exceptions stated there, of which three are a change: the release after v0.4.1 draws GUIDs of 64 bits
  otherwise, and serial numbers that have blanks at their ends. A certificate is a third, whose bytes the release with the map
  of variables makes otherwise. A later release may replace more than an earlier one did, as its rules find more, so an output
  of each may differ in what is still there to read, and not in what both replaced. A new way of drawing is a new scheme, which
  the report and the stamps say.
- **The names in a roost's `captures/`**: `captures/raw/` for what is raw, `captures/sanitized/<name>/` for a capture,
  `<name>.sanitize-report.json` beside it, and `waivers/<name>.jsonl` at the roost's top. The `<label>-<time>` that a run
  makes up as a name is no more than a default: read the time from `capture.json`.
- **The report's name**: `<output>.sanitize-report.json` beside any output, unless `--report` names another.
- **The map's name**: `<output>.sanitize-map.jsonl` beside a capture, IPMI dumps or in-band output.
- **The `--config` file**: a mapping of settings to values, whose keys are the flags' names. It has no version, and holds as the
  flags do.
- **`roost gaps --json`**: its members keep their names and meanings. It has no version, and gains members and classes of gap.
- **`roost record summarize`**: `summary` 1, which gains members as a report does.
- **`--version` and `roost version`**, which print the same: the first line is the build's version and nothing else. The lines
  after it are a name, a space and a version each, as `format roost/v1`, and more of them may come, so look for a line by its
  name.
- **The command line.** The commands, their flags and settings, and the `ROOST_` variables keep their names and meanings.
- **Exit codes.** A [code](reference/exit-codes.md) keeps its meaning.

## What is not promised

- **The journal** of a capture that can still be resumed. Only the same version of roost resumes it, by either program; another
  refuses, and says which build to resume it with. Finish or repeat a capture before you upgrade.
- **What `tool` and `sanitizer` say**, past that they name a tool or a module and its version: they tell a person what wrote a
  file.
- **An output byte for byte.** The same input and key may give other bytes in another release, so compare an output with its
  report's `outputSha256`, not with an output of another build.
- **The Go packages**, before v1. They are public because tyto is built on them, and any release may change them.
- **Everything under `testing/`**, the test roost and the fixtures included.
- **Messages**: the words on standard error, and those of a report or a notice that are written for a person. Go by the exit
  code.
- **What the sanitizer finds.** A release may find more than the one before it.

## Which roost a tyto has

A release of [tyto](https://github.com/sineferro/tyto) is built on one release of roost: the one its `go.mod` requires, which
`tyto --version` prints too. It reads the formats as that release does.
