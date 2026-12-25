# A roost from tyto v0.5.1 or earlier

Up to v0.5.1 the tools were a part of tyto, and the files of a roost named their format `apiVersion: tyto/v1`. They now say
`roost/v1`. The format is the same and only the name changed, so an old roost goes on working as it is: roost, and tyto from
v0.6.0, read both names, side by side in one roost too.

Change the name where you want one spelling throughout, and only once no tyto up to v0.5.1 has to read the roost: it refuses
the new name.

The same tyto refuses a capture that roost sanitized, whichever name the roost has: its `capture.json` says how it was sanitized,
a member that tyto up to v0.5.1 does not know.

## Change the name

Commit the roost first, or copy it. Then, from its top:

```sh
find . \( -path ./captures -o -path ./sanitizer -o -path ./.git \) -prune -o -type f -name '*.yaml' \
  -exec perl -pi -e 's{^(apiVersion:\s*["\x27]?)tyto/v1\b}{${1}roost/v1}' {} +
```

It changes that one line of a file and nothing else, comments and order included. Leave two directories as they are, as the
command does:

- `sanitizer/`: a sanitize report holds the SHA-256 of each rule file that its run applied. Change a byte of such a file and
  `roost capture verify` refuses the captures that were sanitized with it: `rule file site differs from the one the report
  lists`. The old name goes on working there.
- `captures/`: they have no `apiVersion`. What a capture says of the tool that wrote it is a record of what happened.

## See that it is well

```sh
git diff --stat
roost check .
```

Each file differs in one line, and the check says what it said before but for the digest after `roost data`, which is of the
files' bytes. With tyto, run `tyto roost check .` too.

A roost that the check refused before is refused still: the name was not the reason.
