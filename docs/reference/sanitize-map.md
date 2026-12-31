# The map of variables

`roost capture sanitize` writes a map beside its output, `<output>.sanitize-map.jsonl`. It says which of the values in the output
are stand-ins, what each one is of the machine, and where it stands. [`roost capture fill`](cli.md) reads it to write the capture
again with other values, as [the guide](../guides/fill.md) shows. It goes with the output: a clean one moves with it into the
roost's `captures/sanitized/`.

The map holds no original, and no hash of one or of anything else by which a guess could be tried. Before it is written, what was
drawn of its values is searched for the originals of 8 characters or more. Should a value hold one by chance, its variable is
left out and stays as the run wrote it, and the run says of which kind it is. What a stand-in keeps on purpose, as the maker's
part of a MAC address, or what is the same in all, as the `5a5a5a5a` of a UUID, is not searched. What was
hidden as a secret is in it only as places. A map may be shared with its capture.

One thing it tells that the output does not: where a host's name is said to follow from a serial number, by `from`, the real
host's name holds the real serial number. Neither of the two is shown.

There is one of a capture, of IPMI dumps and of the output of the tools that a server runs on itself. A trace and a metrics file
have none, and `fill` does not write them.

## Lines

It is a file of JSON lines, of which each is at most 1 MiB, and all together at most 1 GiB.

```
{"sanitizeMap":1,"variables":3,"places":5}
{"variable":"gpu1.serial","kind":"serial","value":"JAOHN84987","min":1,"max":128,"letters":"A-Za-z0-9_.-"}
{"variable":"bmc.mac","kind":"mac","value":"0e:11:22:5a:66:b1"}
{"variable":"bmc.ipv6","kind":"ip","value":"2001:db8:3858:c722:c11:22ff:fe5a:66b1","from":"bmc.mac"}
{"in":"bodies/2.json","at":[30,47],"is":"bmc.mac","notation":"00:00:00:00:00:00"}
{"in":"bodies/2.json","at":[59,76],"is":"bmc.mac","notation":"AA-AA-AA-AA-AA-AA"}
{"in":"bodies/3.json","at":[4,14],"is":"gpu1.serial","base64":[{"at":[159,191]}]}
{"in":"bodies/4.json","at":[54,67],"hidden":true}
{"in":"bodies/5.json","at":[18,902],"certificate":1,"break":"\\n"}
```

The first line has the version of the map, and how many lines of each sort follow, by which one that was cut off is told. A build
refuses a map of a later version than its own.

A variable:

- `variable`: its name. See below.
- `kind`: `mac`; `uuid`; `hex`, a number of hex digits, such as a GUID; `ip`; `serial`; `number`, a serial number that JSON has
  as a number; `host`, the first label of a host's name; `domain`, the rest of it; `words`, the name of a city or of an
  organisation; `user`; `dn`, a domain as a distinguished name has it, such as `dc=lab,dc=example`, which follows
  from the domain; and `print`, the hash of a certificate. Nobody sets the last two.
- `value`: what stands in the output.
- `from`: the variable that this one follows from while it is not given itself: the MAC address in an address of IPv6, the
  domain in a `dn`, or the serial number in a host's name. The latter shows that the
  real host's name holds the real serial number, though neither is shown.
- `min`, `max`, `letters`: how long a value of it may be, and of which characters, as between the brackets of a regular expression.
  A `mac`, `uuid`, `hex`, `ip`, `dn` or `print` has none of them.

A place:

- `in`: the file, by its path in the output. `../report` is the report beside it. The offsets in `capture.json` are those in its
  text without `family`, `states`, `unit` and `sanitized`, which are written later.
- `at`: the bytes from the first to before the second. With `base64` they count in the decoded text, whose own place each entry of
  `base64` has, the innermost first. A body that was sent compressed is counted as it is once unpacked.
- `is`: the variable; or `hidden`, for a secret; or `certificate`, the number of a certificate in PEM, and `break`, what stands at
  the ends of its lines.
- `notation`, `case`, `derived`, `escapes`: how the value is written there: with which marks between the digits, in which case, made
  into which GUID, and with which signs escaped.

## Names

A name says the part of the machine and what of it the value is, such as `gpu1.serial`, `nic1.port1.mac`, `psu2.serial`,
`account.2.user`, `bmc.host`. It is made from where the value stands: from the resource and its member, and in a listing of IPMI
from the words before the colon. The names of one capture are the same under every key.

The plain names are those of the members that say it: `.serial` is the `SerialNumber`, `.uuid` the `UUID`, `.mac` the `MACAddress`,
`.host` the `HostName`, or the `FQDN` if there is no other, `.asset` the `AssetTag`. A port that has no address of its own has as
`.mac` the first that it is associated with. Any other member gives its own name: `drive3.durable-name`,
`system.service-tag`, `bmc.permanent-mac`, `chassis.rack`. One deeper in the part has the steps to it as well, as in
`system.graphics-controllers.gpu1.serial`, and so has one of a service that is no part: `event-service.smtp.server-address`.
`bmc.target` is the name by which the capture reached the BMC, if the BMC does not show it.

- **Numbers.** A number is the last one in the resource's `Id`, counted from 1 where the machine counts from 0, or the place in an
  array. A resource whose `Id` was itself replaced is counted in the order of the capture. An `Id` with no number stands there
  itself: `pcie-riser.serial`. An account always has its `Id`: `account.service.user`.
- **Several of one name.** The first system, manager or chassis that the BMC lists has the plain name, as do its parts, and
  another has its `Id` with it: `system-other.serial`, `system-other.cpu1.serial`. So does the second interface of a BMC, in
  `bmc-eth1.mac`. A second drive 1 is named by its storage: `storage2.drive1.serial`.
- **The site.** What belongs to the place and not to the machine begins with `site.`: `site.domain`, `site.ntp1` and `site.dns1` are
  the domain and the servers that the BMC has. Any other domain is named by what it is the domain of, such as
  `system.eth1.host.domain`.
- **One value, one name.** A value that several parts show has the name of one of them, so what else the capture shows of
  the same value can change its name.

What stands in no resource and in no listing of IPMI that says its part is numbered by its kind, such as `serial3`, as all of
in-band output is. The report lists those under [`unplaced`](sanitize-report.md#members).

A value too short to be told from the text around it, fewer than 8 characters, is no variable if the input has it elsewhere as well.
It stays as the run wrote it.
