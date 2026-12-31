# Make up a machine from a capture

A sanitized capture has stand-ins where the MAC addresses, serial numbers, names and addresses of the real machine stood.
`roost capture fill` puts values of your own in their places, so that the capture reads as that of a machine that you made up.

Sanitize a capture, which writes [the map of its variables](../reference/sanitize-map.md) beside the output:

```
roost capture sanitize --in raw/lab1 --out lab1
```

Print the variables, each with what it is now, as a file to begin from:

```
roost capture fill --in lab1 --print-variables > values.yaml
```

Change what you like in it and leave out the rest:

```yaml
apiVersion: roost/v1
kind: VariableValues
values:
  bmc.mac: 02:00:5e:10:00:01
  bmc.host: alpha-bmc
  site.domain: alpha.example
  gpu1.serial: ALPHA-GPU-0001
  account.2.user: ada
```

Write the new capture:

```
roost capture fill --in lab1 --values values.yaml --out alpha
```

Each value now stands wherever its variable stood, written as that place has it: `02-00-5E-10-00-01` where the BMC writes dashes,
inside base64, in paths and in the links to them. What follows from a value changes with it: an address of IPv6 that is made from
the MAC address, a GUID, a host's name that holds a serial number (of two that hold the same one, the second then ends in `-2`),
the certificates that name the host, and the lengths and hashes of the bodies in `requests.jsonl`. `alpha` has a map and a report
of its own, so it can be filled again. Filled with the first values it is `lab1` again, byte for byte.

What you left out stays as it is. With `--key FILE`, a file of 32 random bytes, it is drawn anew.

Check the result as any other:

```
roost capture verify --in alpha
```

It says how many variables hold values that are no stand-ins. It has no way to tell whether they are made up, so do not give those
of a real machine.

## What is refused

Nothing is written, and the exit code is 2, for:

- a variable that the map does not have;
- a value that its variable does not take: a MAC address that is short, a serial number with a character that the place cannot hold;
- two variables that would become the same, or two resources whose URL would;
- a map that is not of this capture, or a capture that was changed after it was sanitized. `capture tag` changes nothing that
  matters here;
- a capture that is not sanitized, or whose run had findings: it still has its marker.

## What it does not do

- It does not look whether a value of yours stands in the capture already, but for a resource's URL. An account that you name
  `root` beside one that is `root` already gives two of one name.
- The report's [`keyId`](../reference/sanitize-report.md#members) stays that of the first run, also with `--key`.
- A trace and a metrics file are not filled.
- `verify` trusts the map beside a capture for what was filled. Without the map it reports the values that you gave.
- A certificate is issued anew from the names, addresses, dates and serial number that it shows. Its key follows from those, so
  anybody can make it: use none of them to protect anything.
- `outputSha256` in the new report is that of the filled capture alone, where the first run had a trace or a metrics file too.
- In the output of the tools that a server runs on itself, and in an IPMI dump but for `fru`, `lan-print` and `mc-guid`, no rule
  tells the part that a value belongs to, so the variables are numbered by their kind: `serial1`, `mac1`.
- In a listing whose columns are lined up, a longer value moves what stands after it.
