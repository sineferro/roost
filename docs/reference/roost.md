# Roost reference

A roost is a directory that holds one site's characterization data: its families, platform trees, machines, scenarios,
tools and sanitizer rule files, beside its captures. This page lists every file a roost holds and every key each file takes.
[tyto](https://github.com/sineferro/tyto), the simulator, serves nodes from one, and the format has its name: `roost/v1`.
What a key makes a node do is told here as what tyto does with it.
[first-roost.md](../guides/first-roost.md) builds one from nothing; [capabilities.md](capabilities.md) lists the
capabilities a controller set switches on; [glossary.md](glossary.md) defines the terms.

A test, `TestSchemaReference` in package `roost`, holds this page to the decoders: it fails when a key any roost file
decodes is missing here, or when this page names a key no decoder has. Each key table follows a hidden marker naming
the block it documents.

## Layout

```
roost.yaml                                   marks the directory a roost
.gitignore                                   keeps captures/raw/ and captures/sanitized/ out of the roost's history
families/<family>.yaml                       a family: a baseline, what it adds, its rules
sanitizer/<name>.yaml                        a sanitizer rule file, which may only make sanitizing stricter
platforms/<tree>/topology.yaml               the controllers and their joins
platforms/<tree>/bundles/<bundle>.yaml       a level for each controller, a version for each firmware
platforms/<tree>/hardware.yaml               the machine: parts, power, signals, wiring, statechart, hosts, enclosure
platforms/<tree>/divergences.yaml            stated differences from the hardware (optional)
platforms/<tree>/states.yaml                 the named states a capture of the tree may show (optional)
platforms/<tree>/firmware-steps.yaml         which bundle a move may take the node to from which (optional)
platforms/<tree>/images.yaml                 the firmware images an update service is pushed, by digest (optional)
platforms/<tree>/placement.yaml              what the machine shows of where it stands, which a start gives (optional)
platforms/<tree>/layout.yaml                 where the parts of the machine are, and what air and coolant pass (optional)
platforms/<tree>/emulation/<controller>.yaml  how a controller's own firmware image is run on an emulated board (optional)
platforms/<tree>/pci/<computer>/<name>.yaml  the PCI functions a computer's operating system sees, at one level of its
                                             firmware (optional)
platforms/<tree>/controllers/<controller>/<level>.yaml  a controller set: its key, where its templates come from, its
                                             capabilities and its hand-written binding rows
machines/<machine>.yaml                      a machine: the oracle a test builds its fixture from
racks/<rack>.yaml                            a rack: the machines in its units, its manifolds, its door (optional)
halls/<hall>.yaml                            a hall: its rows of racks, its contained aisles and its pods (optional)
devices/<device>.yaml                        a thing with physics that is no emulated machine (optional)
snmp/<table>.yaml                            what a thing of a site shows by SNMP (optional)
plants/<plant>.yaml                          what feeds, cools and caps a site (optional)
scenarios/<scenario>.yaml                    a scenario: steps run against every machine that has what it needs
tools/<tool>.yaml                            a tool under test: how it is built or found, run, and what it writes
tools/<directory>/                           the sources that the builds of tools copy, by default the directory of the tool's
                                             name (optional)
goldens/<name>                               the output a client or tool step's standard output must equal (optional)
captures/sanitized/<name>/                   a sanitized capture, which a set may name
waivers/<name>.jsonl                         the findings of that capture that were read and waived (optional)
captures/                                    other captures, which no roost check reads
networks/, sites/                            files of other programs that read a roost, which no roost check reads (optional)
```

`roost init DIR` makes the marker, the `.gitignore` and the `families` and `platforms` directories. The other
directories are optional; a roost without one has none of its kind. `roost check` reads nothing of `waivers/`;
[the capture guide](../guides/capture.md#check-before-you-share) says what a waiver file holds and what reads it.

### Rules every file follows

- A file is one YAML document. Anchors, aliases, merge keys, tags outside the core schema and a key given twice are
  refused.
- Decoding is strict: a key this page does not list is refused, and so is a value of the wrong type.
- A whole number is decimal digits with no leading zero, or `0x` and hexadecimal digits, as `0x3d`. Any other form,
  as `010`, `00`, `0o10`, `0b1`, `1_0` or `+8`, is refused at its place, so `010` is never read as 8. A `-` is refused
  where the value is a count, a size or an offset, which none is below zero. A value that may be a fraction also takes a
  point and an exponent, as `0.5` and `1e-3`.
- Every file opens with `apiVersion` and `kind`, below. A file of another kind or version is refused.
- A key is camelCase (`perPage`, `shutdownTime`). A word a value takes and a name the author chooses are
  kebab-case (`as-captured`, `host-boot-complete`, `duplicate-name`). A map key that is a word, as the capabilities of
  a controller set (`virtual-media`), the surfaces of `numbers`, the events of a statechart's `parentEvents` and the
  `auth` words of a tool's `run.auth`, follows the word rule, not the key rule.
- A name in the layout (a family, tree, bundle, machine, scenario or tool file name, a controller, a level) starts with a
  letter or digit and holds letters, digits, `.`, `_` and `-`, at most 128 of them; a tool's, and its source
  directory's, at most 64.
- A file or directory whose name starts with `.` is skipped and does not count toward a limit. Anything else in a kind's
  directory that is not laid out as above is refused, and so is anything but a directory, a symbolic link included, where a
  kind's directory belongs.
- At the roost's top, a file of any other name, such as a README, is left alone. So is a directory, but `roost check`
  prints a notice of it, since it may be a kind's name misspelled: nothing in `scenario/` is ever read. A symbolic link
  there has the same notice, unless it leads to a file in the roost.
- `networks/` and `sites/` at the top are for other programs that read a roost. What is in them has a form of its own, which
  those programs check. `roost check` reads nothing there and prints no notice of it, so a roost that passes says nothing of
  them.
- `roost check` prints a notice, and passes, for what is allowed and is probably a mistake:
  - a set that no bundle uses, or of a level that the topology does not list;
  - a set whose image has no row in a family that has rows;
  - the source of a stated row or of a sensor, or the key of a log's entry, that begins with nothing the hardware has;
  - a signal with a name kept for [the identity of a part](#the-identity-of-a-part) that the hardware has;
  - a part of the kind `accelerator`, as a GPU's kind is `gpu`;
  - a signal that is shown in another unit than its [`kind`](#hardwareyaml) has;
  - thresholds of a sensor that are out of order, or that round the limits of its signal;
  - an `event-service` in a set with no `event-log`, whose entries it would send;
  - a rule of `limits` for signals of several kinds, a captured limit that no stated row shows, and a limit that a sensor record does not compare its reading with;
  - a `hysteresis` of `limits` that is less than a signal swings by its noise, or than twice what the sensor of a part drops by at
    once [as the limit lowers its cap](#physics), either of which has the limit passed again and again; or that is as much as the
    limit itself, or cannot be told in the byte of a sensor record;
  - a `hysteresis(x, h)` that waits for less than the noise behind `x` swings by;
  - a symbolic link to a file that [the digest](#digests) leaves out, as one whose name starts with `.`;
  - a member of a machine's `collection` that is no resource of the machine;
  - a host-off edit of what is no resource of it that answers with JSON while the host is off;
  - a `version` with no `build`;
  - a `messageId` that the DMTF Base registry does not have, in a machine, a family or an update's refusal;
  - such a refusal of the form `empty` with a `messageId`, or with more or fewer `messageArgs` than its message has places
    for, or a machine's error with fewer `args`;
  - a relay's `skew` that is not whole seconds;
  - the `modes` of a `mirrored-boot-order` with no `modePointer`;
  - a family's `generated` rule that takes no answer;
  - a place of `placement.yaml` that is an annotation other than `@odata`;
  - a path of `divergences.yaml` or `placement.yaml` that no machine of the tree has, where the tree lists no sanitized
    capture;
  - a place that [an alarm](#alarms) sets and that no machine of the tree has, by its path or its pointer, where the tree lists no
    sanitized capture;
  - a scenario that no machine can run;
  - a scenario with no `start` for a machine that runs it and whose tree has more than one bundle;
  - numbers of a [device](#devices-devicesyaml) that are `invented`;
  - numbers of [physics](#physics) that are `invented`, a signal it takes that is of another kind, a load, a speed or an
    `open` whose signal can be outside of 0 to 1, a `cap` that can be below `idle`, as one in kW, and what a stream of the
    layout passes that it has no numbers for;
  - a part that [a layout](#layoutyaml) with places gives none, one that moves a stream of it and is no fan, pump or supply, a machine on no [manifold](#racks-racksyaml) that takes a
    coolant, and one that breathes a [contained hot aisle](#halls-hallsyaml) or blows into a cold one;
  - what a scenario gives under `machines` to one that does not run it;
  - in `captures/sanitized`, a capture that carries the marker `UNSANITIZED`, one whose `capture.json` does not read, captures
    without the sanitizer's stamp, and one that a set lists and that is not there.
- Errors name the file and a fixed reason, at most with an id the file declares, such as a controller's. They never
  quote a value.

<!-- keys platform.Header -->

| Key | Holds |
|---|---|
| `apiVersion` | `roost/v1`, or its old name `tyto/v1`, which reads the same; any other is refused |
| `kind` | the file's kind, named in each part below |

### Compatibility

Every file of a roost names its format with `apiVersion: roost/v1`, or as `tyto/v1` in
[an old roost](../guides/old-roost.md), which is the same format. This is an aim, not a guarantee: roost tries hard to
keep it, and where it cannot, the format moves to a new version and the release notes give the migration path. Under the
aim, a roost that `roost check` passes under one release of roost passes under every later one, unless passing it was a
bug that the release notes name. A tyto follows the roost release it is built on. The format grows only by new optional
keys, new kinds of file in new places, new words in a closed list (a capability, a need, a value) and higher limits, and
a key a file leaves out keeps the meaning it had before. Within `roost/v1` no key, kind or word is renamed, removed or
made required, no value changes its type or its meaning, no limit falls, and no form written inside a value (a place
`<path>#<pointer>`, a stated source, a signal, constraint or guard expression, a firmware key
`<kind>[/<class>].<firmware>`, a placeholder `{name}`, `{$name}` or `${name}`) is read differently. The built-in `base`
rule file and `dmtf` baseline may change between releases: a roost rule that `base` comes to cover is reported, not
refused, and a new value a node needs has a default in the baseline. Decoding stays strict: a release refuses a key,
kind, word or version it does not know, so a roost that uses something added later is refused by an older one, never
read in part. Every refusal of a file names the file, the line, the place in it as a JSON Pointer whose indexes count from
0, and what is wrong or read there, as `line 12: /resources/3/pth: the keys here are ...`, and of a key or an `apiVersion` it does
not know that a later release may read it; it quotes no value, as one may
be a password. A null in a list, and one in place of a value that has keys of its own, is refused wherever nothing here
gives it a meaning, as it would read as if nothing were there. Client names, their options and operator acts that a
scenario names follow the harness and the operator API, not this rule. A tool's placeholders and their meaning follow
this rule; what a tool does is the roost's own. A change this rule does not allow waits for `tyto/v2`, which comes with
a way to move a roost to it.

A machine, a scenario's requests and every key of a profile but `ipmi` describe the Redfish surface. A second surface
comes as new keys and new kinds of file, never as a change to these. The keys of IPMI over LAN are the first: `ipmi` in a
profile and `ipmi` in a controller set. [The IPMI guide][tyto: ipmi.md] says what a node does with them.

### Limits

| What | At most |
|---|---|
| `roost.yaml` | 4 KiB |
| a family or scenario file | 384 KiB |
| families | 256 files, 16 MiB in all |
| scenarios | 1024 files, 16 MiB in all |
| a machine file | 32 MiB; 2 Mi YAML nodes, 16384 entries in one mapping or sequence, 64 levels deep |
| machines | 1024 files, 256 MiB and 16 Mi YAML nodes in all |
| a tool file | 64 KiB |
| tool files | 64, 1 MiB in all |
| a golden | 4 MiB |
| goldens | 256 files, 64 MiB in all |
| a tool's source directory | 8192 entries (files and directories), 64 MiB of files, 32 levels of directories |
| a tool's build steps | 16, each an argv of 1 to 64 arguments of at most 1 KiB |
| a tool's run `argv` | 1 to 64 arguments of at most 1 KiB; an `auth` fragment 0 to 16 |
| a tool's `env` | 32 entries, each value at most 1 KiB |
| a tool's timeouts | build 1 hour (15 minutes if absent), run 15 minutes (2 minutes if absent) |
| checks of one expect | 64: each pointer of its `at`, each of its `excludes` and each of its `headers`, and one for each of `outcome`, `status`, `exit`, `captured`, `contains` and `golden` that is given |
| platform trees | 256, with 256 bundles each, and 256 MiB read by one check in all |
| entries of one platform tree | 4096, its dotfiles not counted |
| dotfiles beside families, scenarios, machines, goldens, bundles or platform trees | not counted in their limit; 4096 past it are read, and more is refused as too many |
| a platform tree file | 32 MiB, and 2 Mi YAML nodes |
| a PCI layout | made of 1 to 16 listings |
| a layout, a rack or a hall | 64 KiB, and 4096 names that its ranges stand for |
| a device | 64 KiB, and 4096 names that its ranges stand for |
| a plant | 64 KiB, and 65536 names that its ranges stand for |
| an SNMP table | 64 KiB, nested at most 12 deep, 1 to 8 acts for a number that is set |
| racks, halls, devices, plants, SNMP tables | 256, 64, 256, 64 and 64 files |
| sanitizer rule files | 64 files of 256 KiB each, and 16 named by one family |
| starts one check admits | 1024: one for each bundle, and one for each other bundle that a scenario starts a machine on |
| captures that sets list beside their primary | 1024, each a start more |

## `roost.yaml`

`kind: Roost`. It holds `apiVersion` and `kind` and nothing else.

## Families: `families/*.yaml`

`kind: Family`. A family is how one controller family answers, as data. It overlays one of the built-in baselines (today
`dmtf`); its `defaults` are merged over the baseline's, and each image's `profile` over the defaults. A family is
named by its file. A name that a baseline or another family has is refused.

<!-- keys profile.family -->

| Key | Holds |
|---|---|
| `baseline` | the baseline it overlays: `dmtf` |
| `defaults` | a profile (below) merged over the baseline's |
| `images` | the profiles of its BMC images, each merged over `defaults` |
| `fingerprint` | the marks that tell which controller made an answer |
| `seeds` | absolute paths a capture reads beside the common ones; at most 256 |
| `roles` | a map of role to resource path under `/redfish/v1`; at most 32. Scenarios and key rules name resources by role |
| `key` | where a capture's platform key is read from |
| `aliases` | members the alias rules read |
| `sanitizerRules` | the rule files its captures apply after `base`, in order; at most 16, none twice, never `base` |

Each entry of `images` names a BMC image by the parts the image pattern of `key` gives, and no others:

<!-- keys profile.family.images -->

| Key | Holds |
|---|---|
| `line` | the image's line |
| `channel` | its build channel |
| `version` | its version |
| `profile` | a profile merged over the family's `defaults` |

<!-- keys profile.Fingerprint -->

| Key | Holds |
|---|---|
| `controllers` | the marks of each controller's answers, by controller id; at most 16 |
| `generated` | the rule for answers the BMC makes itself rather than relays |

A mark left out is not read of that controller. Each value of a mark belongs to one controller, so that it tells them
apart. `charset` and `pragma` are set on every controller or on none: a family that sets either on some controllers
only is refused.

<!-- keys profile.Marks -->

| Key | Holds |
|---|---|
| `etag` | the hex digits of its ETag, 1 to 64; a zero is refused |
| `bare` | true: an answer with a charset and no ETag is its own |
| `charset` | whether its JSON content types carry a charset parameter |
| `pragma` | whether its answers carry a `Pragma` header |
| `nameContains` | a name token: a system whose `Name` holds it is this controller's, the relayed one; on at most one controller |

<!-- keys profile.Generated -->

| Key | Holds |
|---|---|
| `pathContains` | a path holding this text, with no ETag and a body over several lines, is the BMC's own, where `bare`, `charset` or `pragma` tells that the controller `bmc` made it; at most 256 bytes |

The key is read from the BMC image's name, cut into the parts of an image key by the named groups `line`, `channel` and
`version` of a pattern, and from the model and the board. A key names both `model` and `board`, or nothing at all.

<!-- keys profile.KeyRule -->

| Key | Holds |
|---|---|
| `image` | the member that names the BMC image, and the pattern that cuts it |
| `model` | the member that names the model |
| `board` | the member that names the board |
| `relays` | the image rule of each relayed controller by its id, as `image` is the BMC's; an id with marks, never `bmc` |

A source is a member of the resource a role names. A pattern matches the whole value and is at most 1 KiB. An image
pattern names the group `version`, and may name `line` and `channel`, and no other group; a model or board pattern names
no group.

<!-- keys profile.Source profile.ImageSource -->

| Key | Holds |
|---|---|
| `role` | a role of `roles` |
| `pointer` | a JSON Pointer into that resource |
| `pattern` | a regular expression the value must match whole |

<!-- keys profile.Aliases -->

| Key | Holds |
|---|---|
| `sensorNumber` | the JSON Pointer at which a sensor resource gives its number, which a legacy member names |

### What the `dmtf` baseline gives

A roost that declares nothing gets these, each `provisional`, and a run's status lists the ones it uses. A family's
`defaults` replace any of them.

- Errors: a `redfish` not-found form in the `direct` envelope; error codes and message ids under the prefix
  `Base.1.20.`, a Base registry version that holds every message tyto answers with; `GeneralError` for the answer to a
  method a resource does not allow (`errors.notAllowedMessageId`).
- Sessions: at most 4096; a 30 minute idle timeout; `401` with `WWW-Authenticate: Basic` for a request without a
  session and for a refused login; `503` when full, `400` for a malformed login, `403` when forbidden, `204` on logout;
  sessions of type `#Session.v1_9_0.Session` named `User Session`, with tokens of 32 lower-case hex digits.
- Bodies: a fresh ETag of 20 hex digits for a body a write changes. A family whose fingerprint tells controllers by
  their ETag digits gives each controller the form it fingerprints, or a fresh tag is told as no controller's.
- Writes: every write form but `precondition` and `annotated` (below), `transition` only where the family gives no
  `machine` form.
- IPMI: every value of a profile's `ipmi` but `commandLevels`, each with the default given [below](#ipmi). The role
  `Administrator` up to `administrator`, `Operator` up to `operator`, `ReadOnly` up to `user`, and any other role without
  access.

### Profiles: `defaults` and `images[].profile`

A profile is how one controller at one image answers what its capture does not show. Every value in a family is written
as `{value: <value>, from: <source>}`, and a family whose value lacks `from` is refused. A value an image or the
defaults give replaces the value under it whole, none of its parts kept; one given without its `value`, or as `{}`, is
refused. A value is known by its place in the profile, not by its keys, so a relayed controller may be named `value` or
`from`.

<!-- keys profile.Value -->

| Key | Holds |
|---|---|
| `value` | the value |
| `from` | where it came from: `capture`, `manual`, `emulated` or `provisional`, as below; the status lists only values not from a capture |

The `from` words say who stands behind a value, and the status lists the values in use that are not `capture`:

- `capture`: tyto read it from a capture of the machine. It is the only word tyto gives a behaviour: the status never
  lists such a value.
- `manual`: the author wrote it in, from a manual or from watching a machine. tyto treats it as it treats `emulated`.
- `emulated`: the author wrote it in, as a stand-in for what a machine does. It is a label for the author; tyto gives it
  no behaviour of its own.
- `provisional`: nothing the roost holds says what the machine does, so tyto chose a default. The status lists it as a
  value to read before trusting a result.

<!-- keys profile.Profile -->

| Key | Holds |
|---|---|
| `errors` | how the BMC answers what it holds no capture for |
| `queries` | how it answers query parameters |
| `relays` | how the BMC relays each other controller's tree, by the relayed controller's id; at most 16 |
| `sessions` | how it authenticates clients and keeps their sessions |
| `listener` | what its clients can hold |
| `writes` | how it answers the writes it judges |
| `bodies` | how it writes the readings in its bodies |
| `ipmi` | how it opens IPMI sessions and refuses what it does not take |

<!-- keys profile.Errors -->

| Key | Holds |
|---|---|
| `notFound` | the form of a not-found answer: `page`, `empty` or `redfish` |
| `members` | the form of a not-found member of a collection, by the collection's type; at most 256 |
| `page` | the not-found page where the capture holds none; at most 64 KiB |
| `envelope` | how an error body is written: `wrapped` (a GeneralError around the message) or `direct` (the message's own code) |
| `code` | the prefix an error code's name follows, as `Base.1.20.` |
| `messageId` | the prefix an extended message id follows |
| `notAllowedMessageId` | the message of the answer to a method the resource does not allow, but a DELETE |
| `heads` | by form (`page`, `empty`, `redfish`), the head of an error answer in that form, as `[name, value]` pairs in order, where the capture holds no not-found answer of the form to take it from; the `redfish` one also heads the controller's other Redfish errors there, a method not allowed and a write's refusal. A `Content-Length` and a `Date` keep their places and are filled in. At most 64 headers; `Transfer-Encoding`, `ETag`, `Allow` and `Link` are refused. A form left out takes the head of the controller's own answers |

<!-- keys profile.Queries -->

| Key | Holds |
|---|---|
| `all` | a refusal that answers every query, for an image that reads none; the status then lists no other query value, its relays' included, but `perPage` |
| `allAfter` | how long the `all` answer takes |
| `expand` | how `$expand` is answered, by resource type; `""` for every type not named |
| `perPage` | members per page, by collection type; a type not named is not paged |
| `select` | the rule for `$select` |
| `topSkip` | the rule for `$top` and `$skip` |
| `only` | the rule for `only` |
| `unknown` | the refusal of a `$` parameter the family does not take, where the capture holds no answer to that path and query |
| `malformed` | the refusal of a parameter whose value cannot be read, where the capture holds no answer to that path and query |
| `range` | the refusal of a count past its rule's `most` |
| `combination` | the refusal of parameters the family takes only alone: `$expand` with `$select`, or `only` with anything |

<!-- keys profile.Rule -->

| Key | Holds |
|---|---|
| `support` | `served`, `refused` (answered with `refusal`) or `ignored` (answered as if absent) |
| `most` | for a count, the largest one served; 0 bounds nothing |
| `paths` | true: `$select` names properties within properties, `a/b`, too |
| `refusal` | the answer when the parameter is refused, or on a target it does not apply to |

<!-- keys profile.Expansion -->

| Key | Holds |
|---|---|
| `levels` | the deepest `$levels` expanded; 0 expands nothing |
| `refusal` | the answer to an expand it does not serve |
| `checked` | true: serve the expand only where every expand of the type in the capture rebuilds from its bodies |

These rules answer every query of a GET, whoever holds the resource: the capture, or the controller itself, as it does its
accounts, its sessions, the tasks of its updates, its subscriptions and a log that it grows. A family that pages a
collection by `perPage` pages it there too, and an answer that the capture holds to that very query is no answer to one of
those. Nothing switches this on: it holds in a roost of any age.

A refusal is a fixed answer. Its status is 200 to 599.

<!-- keys profile.Refusal -->

| Key | Holds |
|---|---|
| `status` | the HTTP status |
| `form` | the body: `page`, `empty` or `redfish` |
| `messageId` | a Redfish body's message id, without its registry prefix |
| `location` | a redirect's scheme; the target is the request's host, path and query |

<!-- keys profile.Sessions -->

| Key | Holds |
|---|---|
| `cap` | the most live sessions; over 0 |
| `timeout` | how long a session may idle where the capture holds no usable `SessionTimeout`; over 0 and at most a day |
| `unauthorized` | the answer to missing, bad or expired credentials; a 4xx |
| `loginRefused` | the answer to a session create with wrong credentials |
| `full` | the answer to a session create while the table is full |
| `malformed` | the answer to a body that is not what the request needs |
| `forbidden` | the answer to a request the credentials' role may not make |
| `deleteOwnAccount` | true: a DELETE of an account that its own request is logged in as is carried out, and the account's sessions end as for any deleted account, that one's among them; by default not set, and it is refused with the `forbidden` answer. A configured account is never deleted |
| `accountsByName` | true: an account's `Id` and the last segment of its path are its user name, as `Accounts/root`, so a rename moves the path; by default not set, and accounts are numbered in the order they are made. A user name that makes no such segment is refused as one of the wrong form where a client gives it, and at the start where an account the controller is configured with has it: one of anything but ASCII letters, digits and `-._~!$&'()*+,;=@`, or `.` or `..` |
| `notFound` | the answer to a session that is not live; none answers it as any path not found |
| `logout` | the answer to a logout; a 2xx |
| `session` | the session resource's type and name |
| `token` | how a session token is printed |
| `collection` | the session collection's body where the capture holds none; one JSON object |

<!-- keys profile.Answer -->

| Key | Holds |
|---|---|
| `status` | the HTTP status, 200 to 599 |
| `headers` | the head, in order: a list of `[name, value]`, the name an HTTP token and the value on one line |
| `body` | the body; at most 64 KiB |

<!-- keys profile.Named -->

| Key | Holds |
|---|---|
| `type` | the resource's `@odata.type` |
| `name` | its `Name` |

<!-- keys profile.Token -->

| Key | Holds |
|---|---|
| `alphabet` | the token's characters, distinct printable ASCII |
| `length` | its length; the token holds 96 to 256 bits |

<!-- keys profile.Listener -->

| Key | Holds |
|---|---|
| `conns` | the most open connections, over 0; the listener's default where left out. A zero or a negative cap is refused |
| `guard` | how long a socket may wait on its client, over 0; the listener's default, 10 s, where left out. A zero is refused. It is renewed for each part of an answer, but an answer that a level move or a restore waits for has one in all |

The `dmtf` baseline gives every write form but `precondition` and `annotated`, the standard Base messages, as
`provisional`, and the run's status lists them as such. A family gives a form only to differ from them, and one it gives
replaces the baseline's whole. A form is an empty body or a Base message with a status, any of the DMTF's Base registry
whose text takes no arguments or the ones the refusal has, said alike: the property for `notWritable` and `missing`, the
value and the property for `notInList`, `typeError` and `format`, the type, property and value for `exists`, and the
action for `unsupported`; the others have none. `ServiceTemporarilyUnavailable` alone is served with its wait left open.

<!-- keys profile.Writes -->

| Key | Holds |
|---|---|
| `done` | the answer to a write applied |
| `notReady` | any write while the controller is not ready |
| `lockdown` | a configuration or firmware write in lockdown |
| `notWritable` | a property outside the writable set |
| `notInList` | a value outside the property's allowable values |
| `typeError` | a value of another JSON type than the property's |
| `format` | a value longer than the controller holds |
| `malformed` | a body that is not one JSON object, a PATCH of `{}` or of annotations alone, or an action body naming none of its parameters |
| `unsupported` | an action the controller does not carry out |
| `machine` | a write the machine did not carry out |
| `transition` | a power request or a reset that the machine did not carry out because another is under way; without it `machine` answers, as it does where a family gives `machine` and not this |
| `exists` | a create naming what the controller already holds |
| `missing` | a create lacking a property it must set |
| `limit` | a create past the most the controller holds |
| `precondition` | a PATCH whose `If-Match` names no tag of the resource; without it `If-Match` is taken as it comes |
| `annotated` | true: a property's refusal is written under `<property>@Message.ExtendedInfo`, with no error object |

<!-- keys profile.Bodies -->

| Key | Holds |
|---|---|
| `numbers` | by surface (`sensor-reading`, `legacy`, `listed`, `report`), `as-captured`, `shortest` or `int-string`; a `report` entry captured as a string or null is written as a string once its quantity is read, keeps an exponent form it was captured in, and takes `shortest` where it held no number, unless the form is `int-string`; a signal fixed in exponent form is then its own text, trailing zeros too |
| `etag` | how a body whose readings changed is tagged |
| `unreadNull` | true: a reading the controller cannot read is written null, outside metric reports |
| `report` | how a metric report entry's value is written beyond its number form |
| `invalid` | by surface (`sensor-reading`, `legacy`, `listed`), how a reading the controller cannot read is written; a surface left out writes it as `unreadNull` says, and so does one given an empty form, `{}`, which sets aside a form the defaults gave. The metric reports' entries have forms of their own |

<!-- keys profile.Invalid -->

| Key | Holds |
|---|---|
| `reading` | `null`, `omitted` (the member left out) or `last` (as the machine last read it); as `unreadNull` says where left out |
| `state` | the word the `Status/State` beside the reading is written as; as the capture shows where left out |
| `health` | the word the `Status/Health` beside the reading is written as; as the capture shows where left out |
| `resource` | `kept`, `dropped` or `unlisted`: whether what holds the reading stays listed. Dropped, a sensor whose reading is a resource's own leaves every array that links it, a collection's members included, on every page of a collection captured in pages, and is not found at its own path, in the family's not-found form; a member holding a reading leaves its array, each count beside them lessened, and the members after it keep the `@odata.id` fragments they were captured with, so a fragment naming the member left out no longer resolves. Each is listed and found again once its reading can be read. Unlisted is dropped with the sensor still answering at its own path, which is provisional: no capture shows a controller doing it. Kept where left out |

<!-- keys profile.ETag -->

| Key | Holds |
|---|---|
| `kept` | true: the tag stays the one first served |
| `digits` | how many hex digits of the body's digest a fresh tag has, at most 64; none drops the tag |
| `upper` | true: the digits are upper case |
| `withoutDateTime` | true: the body's `DateTime` is left out of the digest |
| `seeded` | true: a fresh tag is the HMAC-SHA256 of the path and the body under the controller's seed, which the run's seed gives each controller and each life of it, in place of the body's digest; needs `digits`, 1 to 64, and refuses `kept` |
| `inBody` | `header`: a body that repeats its tag as `@odata.etag` repeats the tag its head gives, character for character, wherever it is served, and leaves it out where the head carries none; a body captured without one never gains one, but the account collection's where none is captured. Left out, a body repeats a fresh tag only where it repeated the captured one |

<!-- keys profile.EntryForms -->

Unstated, each form keeps what the capture shows: a boolean keeps its captured spelling, an entry whose quantity
cannot be read keeps its captured value, and no mark is written.

| Key | Holds |
|---|---|
| `bools` | `as-captured`, `words` (`"true"`, `"false"`) or `digits` (`"1"`, `"0"`), for an entry captured as a string |
| `invalid` | the value, printable and at most 64 bytes, of an entry captured as a string whose quantity the controller cannot read |
| `stale` | a pointer within an entry, other than `/MetricValue`, to a mark written true while its quantity cannot be read and false while it can, where the entry was captured holding it as a JSON `true` or `false` |

<!-- keys profile.Relay -->

| Key | Holds |
|---|---|
| `skew` | how far the relayed `Date` runs behind the BMC's own: over 0 and at most a day, and in whole seconds, which are all that a `Date` has; left out where it runs with it |
| `errors` | the relayed controller's errors |
| `queries` | the relayed controller's queries |
| `bodies` | the relayed controller's bodies |
| `notReady` | the body the BMC answers the relayed paths with while the relay is shut, with a 503 |
| `notReadyMatch` | how a captured answer is told to be the not-ready one: `message-id` (the default) or `status` |

#### `ipmi`

How a controller answers IPMI over LAN, where its set says that it serves it (see [IPMI](#ipmi-1)). Where the set does,
the status lists the keys as it lists a profile's other values, the defaults as `provisional`.

```yaml
# families/<family>.yaml
defaults:
  ipmi:
    cipherSuites: {value: [{id: 17}, {id: 3, limit: operator}], from: manual}
    suiteLimits: {value: true, from: manual}
    sessions:
      cap: {value: 4, from: manual}
    roles:
      ReadOnly: {value: none, from: manual}
```

```yaml
# platforms/<platform>/controllers/<controller>/<level>.yaml
ipmi:
  channel: {number: 8, limit: operator}
```

State what the controller does, whether or not tyto simulates it: the check holds these keys to the IPMI specification alone.
Where a node cannot do a thing that is stated, it does without it and says so, or refuses to start: see [the IPMI
guide][tyto: ipmi.md#what-a-node-does-without]. tyto serves RMCP+ sessions, IPMI v2.0's, and no IPMI 1.5 ones.

A level is `callback`, `user`, `operator`, `administrator` or `oem`, the lowest first. A whole number, here and in a set's `ipmi`, is decimal digits with no leading zero, or `0x` and
hexadecimal digits, as `0x3d`, after a `-` where it is below zero. Any other form is refused: `010` is 8 to YAML. The
numbers of a set's [`event-log`](capabilities.md#event-log) and of its `surface-life.ipmi` are held to the same two
forms. A list
given empty is refused, and so is an item given twice and a null within a value. A null takes away a role, `roles` whole,
`commandLevels`, `unservedBootOptions` or `oem`, and is refused in place of any other value, which IPMI needs. A refusal by
these rules or those below names the place in the file, `/defaults/ipmi/...` or `/images/<n>/profile/ipmi/...`. Each
default is written below as the status lists it.

<!-- keys profile.IPMI -->

| Key | Holds |
|---|---|
| `authentication` | what the controller reports of how its users may log in; by default `no IPMI 1.5 type; login other-names` |
| `cipherSuites` | the cipher suites offered, 1 to 16 in order, each with the highest level that it is said to be for; by default `3, 17`, neither with one |
| `sessions` | the bounds on its sessions |
| `statuses` | the status code that refuses the setup of a session, by what is wrong |
| `codes` | the completion code that refuses a command, by what is wrong |
| `commandLevels` | the commands that need another level than the IPMI specification gives them; one that tyto does not serve changes nothing. See the warning below |
| `users` | whose the users of IPMI are: `joined`, the accounts of Redfish, or `split`, a table of their own. See [below](#a-user-table-of-its-own); by default `joined` |
| `roles` | by Redfish role, the highest level its accounts may have, where `split` those of the accounts file alone, or `none`; a role not named has no access. Where none has any, the status lists `no role has access`. A name is printable ASCII of 1 to 64 bytes |
| `hideUsers` | true: a login that names no user, or one that may not log in, is answered as one with a wrong password. Offering suite 0, which asks for no password, defeats it; by default `false` |
| `lockout` | whether an IPMI login counts for the lockout of its account, which it shares with Redfish unless the users are `split`: a failed one toward it, and a right one clears the count; by default `false`, where none moves the count. An account that is locked has no IPMI login either way |
| `suiteLimits` | whether a login is held to the `limit` of its suite; by default `false`: the LAN configuration tells the limits, and no login heeds them. `roost check` reports a family that states a limit and leaves this out |
| `badPasswords` | whether the LAN configuration has its parameter 26, the threshold of bad passwords, which tells the lockout where `lockout` is true and zeros elsewhere; by default `false`, the code 80h |
| `device` | what Get Device ID says the controller is; by default `id 0, revision 0, manufacturer 0, product 0, supports what is served` |
| `invalidSensor` | how a sensor without a valid reading answers Get Sensor Reading, as one of a part that is absent or has no power; by default `raw 0x00, reading unavailable, scanned` |
| `fruRead` | the most bytes of a FRU inventory device that one Read FRU Data gives, 1 to 246; by default `246`, as much as fits an answer. Under 8 it breaks a common client, which reads the 8 bytes of a device's header at once and takes what it gets for all of them |
| `selAddsDropped` | true: every Add SEL Entry, of whatever type, stores nothing and answers with the id `FFFFh`, as a controller does whose log is its own to write; by default `false`, which stores events. A record of any other type than 02h is dropped whatever this says |
| `selReadsWhole` | true: Get SEL Entry gives whole records alone, and an offset other than 0 or a count other than `FFh` has the code `CAh`; by default `false` |
| `solNotices` | true: serial over LAN tells its console when the host goes off or on and when another session ends it, and refuses what is typed while the host is off; by default `false`, which tells nothing, and acknowledges and loses what is typed to a host that is off. See [the IPMI guide][tyto: ipmi.md#serial-over-lan] |
| `version` | the pattern that finds the major and the minor of the firmware revision in the controller's version, by its groups `major` and `minor`. See [below](#the-firmware-revision-over-ipmi); by default `(?P<major>[0-9]+)\.(?P<minor>[0-9]+)` |
| `bootFlagsExpire` | whether the controller clears the valid bit of boot flags where no boot begins within 60 seconds, after a restart of the controller and after a loss of AC, as the IPMI specification has it, and lets parameter 3 of the boot options keep it; by default `false`: the flags stay until a boot takes them, and parameter 3 only reads back. See [the IPMI guide][tyto: ipmi.md#where-boot-flags-expire] |
| `unservedBootOptions` | the parameters of the system boot options that the controller does not support and answers with 80h: of 0 to 7, which IPMI defines, and 96 to 127, which are a vendor's. tyto has 0, 3, 4 and 5 and answers any other with 80h, stated here or not. Left out, it has those four |
| `warmReset` | what Warm Reset does: `controller-reset`, what Cold Reset does. Left out, the command is not served |
| `oem` | the rows of the OEM and group-extension commands, 1 to 128, of which tyto has none of its own. See [below](#oem-commands). Left out, each such command is answered with the code for `unserved` |

##### The firmware revision over IPMI

Get Device ID gives the active version of the firmware that the `ipmi.firmware` of the
[set](#controller-sets-controllerscontrollerlevelyaml) names. Where the set names none it is that of the one firmware that the
controller flashes and its own reset realises, so after an update it is the old version until the controller has restarted.
Where there is no such firmware, or the machine holds no version of it, the manager's `FirmwareVersion` stands in. The status
says which firmware it is.

The revision holds less than a version does: a major of 0 to 127 and a minor of 0 to 99. A major of 2000 or more gives its
last two digits, as a year, any other over 127 its low seven bits, and a minor over 99 gives 99. The pattern need not match
the whole version, unless it is anchored. A version that it finds no numbers in gives 0.00.

##### A user table of its own

With `users: {value: split, from: manual}` the table starts with the accounts that the node is started with, under the same
ids, passwords and levels, and from then on neither surface changes what the other has. An account made over Redfish has no
login over IPMI, and a user made over IPMI none over Redfish. Each table counts its own failed logins and has its own locks.
One account policy, the one that the account service shows, says for both what a password may be and when a login locks.

A user made over IPMI has a level and no role, so `roles` has no say in it.

Whose the users are is one fact of a platform, as its bundles that serve IPMI have it. Nothing says how a controller turns
one form into the other, so a tree where two of them differ is refused, by `roost check` and by a start at any of its
bundles, each bundle named with its form: `platforms/<tree> has bundles that serve IPMI and differ in the ipmi.users of their
family: b1 joined, b2 split`. What the family says for a bundle without IPMI counts for nothing: a
controller there carries the users along in the platform's form. A restore of a snapshot taken with the other form is refused.

<!-- keys profile.IPMIDevice -->

The value is reported whole: what it leaves out, but `support`, is reported as 0, which for a number says that it is not told. It
changes nothing of what is served.

| Key | Holds |
|---|---|
| `id` | the device id |
| `revision` | the device revision, at most 15 |
| `sdrs` | whether the device gives the records of its sensors itself, by the commands of device SDRs. tyto does not serve them: where this is true the node reports that it has none, and says so at its start |
| `support` | what the device has: `sensors`, `sdrs`, `sel`, `fru`, `ipmb-receiver`, `ipmb-generator`, `bridge` and `chassis`; `[]` for nothing. Left out, what is served: `sensors` and `chassis`, `sdrs` where the set has [records](#sensor-data-records), `sel` where it has an [event log](#the-system-event-log), and `fru` where it has [FRU inventory devices](#fru-inventory-devices). `sel` is never claimed where the set has none, stated here or not |
| `manufacturer` | the maker's IANA enterprise number, of at most 20 bits |
| `product` | the product id, at most 65535 |
| `auxiliary` | four bytes that follow the rest, as the device orders them; none are sent where it is left out |

<!-- keys profile.IPMIInvalidSensor -->

The value is taken whole: what it leaves out is 0 or false. `code` has no other key beside it. Whatever the form, no threshold
is reported as crossed and no state as asserted.

| Key | Holds |
|---|---|
| `code` | the completion code that refuses the command, such as `0xcb` |
| `raw` | the raw value given |
| `unavailable` | true: the bit that says that the reading is unavailable is set |
| `scanning` | true: the bit that says that the sensor is scanned is set |

<!-- keys profile.IPMIAuthentication -->

The value is reported whole: what it leaves out is reported as not there. It changes nothing of who may log in.

| Key | Holds |
|---|---|
| `authTypes` | the IPMI 1.5 authentication types: `none`, `md2`, `md5`, `password` and `oem` |
| `login` | the login status: `anonymous`, `null-names` (users with no name), `other-names` (users with one), `user-level-auth-off` and `per-message-auth-off` |
| `legacySessions` | whether the controller opens IPMI 1.5 sessions as well as 2.0 ones. tyto does not serve them: where this is true the node reports 2.0 only, and says so at its start |

<!-- keys profile.CipherSuite -->

| Key | Holds |
|---|---|
| `id` | its id, 0 to 19, as IPMI defines them. Any other is refused, a vendor's too, whose id does not say its algorithms. tyto serves 0, 1, 2, 3, 6, 7, 8, 15, 16 and 17: a node leaves any other out of what it offers and says so at its start, and refuses to start where none is left. 0, 1, 6 and 15 have no integrity, so whoever knows a session's id can send in it |
| `limit` | the highest level it is said to be for, to which a login is held where `suiteLimits` is true. Left out, it is told as `administrator` and holds no login. A client of IPMI may [set][tyto: ipmi.md#the-levels-of-the-cipher-suites] the levels, which then are in place of it |

<!-- keys profile.IPMISessions -->

| Key | Holds |
|---|---|
| `cap` | the most sessions open at once, 1 to 63; by default `15` |
| `timeout` | how long a session may idle, over 0 and at most a day; by default `1m0s` |

A status and a code are a byte, and not 0, which says that all is well, unless the table says so.
The defaults are the IPMI specification's.

<!-- keys profile.IPMIStatuses -->

| Key | Holds |
|---|---|
| `noSuite` | no offered suite is proposed, or, where `suiteLimits` is true, none at the level asked for; by default `0x11` |
| `noResources` | every session is taken; by default `0x01` |
| `noSuchLevel` | an Open Session Request for a level there is not; by default `0x09` |
| `unknownUser` | a name of no user; by default `0x0d` |
| `disabled` | a user disabled or locked out; by default `0x0d` |
| `nameLength` | a user name too long, or padded; by default `0x0c` |
| `levelRefused` | a RAKP Message 1 for a level there is not, or of a user with no access; by default `0x0a` |
| `integrity` | the client does not hold the password; by default `0x0f` |

<!-- keys profile.IPMICodes -->

| Key | Holds |
|---|---|
| `unserved` | a command the controller does not serve; by default `0xc1` |
| `level` | a session at too low a level, or none; by default `0xd4` |
| `length` | a request of the wrong length; by default `0xc7` |
| `field` | a request with an invalid field; by default `0xcc` |
| `busy` | a write of the channel's access, a chassis control, an identify or a reset of the controller while an update locks such writes, which a write of an account does not wait for; by default `0xc0` |
| `state` | a write that the present state refuses: in lockdown one of an account or of the channel and a reset of the controller, a chassis control that the machine refuses, a power cycle of a system that is off, a Set of the LAN address, its mask or its gateway while DHCP gives the address, or a write that the account cannot take, as another role for one that the node was started with; by default `0xd5` |
| `range` | a user id of 0, or past the last; by default `0xc9` |
| `absent` | a password, or access, for a user id that has no user; by default `0xcb` |
| `samePassword` | a password set that the user has already; by default `0x00`, which says that it was set |
| `noDevice` | a FRU inventory device that is not there, or whose part is absent; by default `0xcb` |
| `full` | a record added to an event log that is full and stops; by default `0xc4` |

<!-- keys profile.CommandLevel -->

Each key is required.

| Key | Holds |
|---|---|
| `netFn` | the network function of the request: even, at most `0x3e`, and neither `0x2c` nor `0x2e`, whose commands are named by the body of the request too |
| `command` | the command's number. Those that a client may ask before it has a session, `0x37`, `0x38` and `0x54` of function `0x06`, are refused |
| `level` | the level a session needs for it |

Stating a level below administrator for `0x43`, `0x45` or `0x47` of function `0x06` hands the account table over to
every user of that level: Set User Access gives any of them the administrator's role, and Set User Password sets any
password, an administrator's included. A test of a password, which `0x47` makes too, counts towards no lockout and is not
slowed down, so a user of that level can also guess at the passwords of others.

##### OEM commands

A vendor's commands, and those of a standards body under function `0x2c`, are rows of the family. A row says which
requests it takes, what it answers, and what it does. tyto has no such command of its own.

```yaml
oem:
  from: manual
  value:
    # The same bytes always.
    - {netFn: 0x32, command: 0x10, level: user, length: 0, answer: [{value: "0a01"}]}
    # Whether a card is there, its temperature, its serial number and the major and minor of a version.
    - netFn: 0x2e
      group: 0x0a0b0c
      command: 0x01
      level: user
      answer:
        - {source: "c:card1", words: {present: 1, absent: 0}}
        - {source: "q:card1.temp0", integer: 2}
        - {source: "q:card1.serial", text: 16}
        - {source: "/redfish/v1/Managers/1#/FirmwareVersion", version: device}
    # A reset of the host, refused with 80h while it is off.
    - {netFn: 0x2e, group: 0x0a0b0c, command: 0x02, level: operator, startsWith: "01", act: host-reset,
      guard: {host: "on", code: 0x80}}
    # A text that is read by 00h, and set by 01h with 16 bytes after it.
    - {netFn: 0x32, command: 0x11, level: user, length: 1, startsWith: "00",
      answer: [{source: "/redfish/v1/Managers/1#/ServiceIdentification", text: 16}]}
    - {netFn: 0x32, command: 0x11, level: operator, startsWith: "01",
      write: {at: "/redfish/v1/Managers/1#/ServiceIdentification", text: 16}}
```

A row takes its requests at any logical unit. The first row that takes a request answers it, so a narrower row goes
before a wider one. A request that no row takes is answered with the family's code for `unserved`, whatever the
command's other rows take; a last row without `length` and `startsWith` gives such a request a code of its own. A row
that no request could get to, as one before it takes them all, is refused. A command that tyto serves cannot have a
row, nor one under any function below `0x2c`.

Every answer under `0x2c` and `0x2e` begins with the group that the request names, one that no row takes too. A
request too short to name one is answered with the family's code for `length`.

<!-- keys profile.OEMCommand -->

| Key | Holds |
|---|---|
| `netFn` | the network function of the request: `0x2c`, `0x2e`, or an even one from `0x30` to `0x3e`. Required |
| `group` | whose the command is: under `0x2c` the code of the defining body, one byte, and under `0x2e` the manufacturer's number, of three bytes, which a request has lowest byte first. Required there, and refused elsewhere. `0x52`, whose commands give out credentials for Redfish, is refused: they are never served over LAN |
| `command` | the command's number. Required |
| `level` | the level a session needs for it. Required. `commandLevels` cannot name a command that has rows |
| `length` | how many bytes the request has after its group, at most 255; left out, any number. Refused beside `write`, which has that of `startsWith` and the value |
| `startsWith` | what those bytes begin with, in hexadecimal; left out, anything |
| `code` | the completion code of the answer; left out, `0x00` |
| `answer` | the bytes of the answer, in order; left out, none. With the group at most 247 |
| `act` | what the system's computer does, in the words of a [chassis control](#ipmi-1): `on`, `off`, `shutdown`, `restart`, `nmi`, `button`, `host-reset`, `dc-cycle`, `ac-cycle`, `dc-cycle-forced` or `dc-cycle-or-skip`, which is a `dc-cycle` where the hardware has no guard on it. The answer, which can have no source then, is given once it is done |
| `guard` | the state the host must be in for `act`; left out, the machine alone judges |
| `write` | a setting that the request gives the value of. It has no `act` beside it, and no source in the answer |

<!-- keys profile.OEMField -->

A part of an answer is a `value`, or a `source` with one of the forms `text`, `integer`, `version` and `words`.

| Key | Holds |
|---|---|
| `value` | bytes that never change, in hexadecimal |
| `source` | a key of the machine or a part's presence, as the source of a sensor's [reading](#sensor-data-records) is, or a place, `<path>#<pointer>`, in the controller's tree that holds a text, a number or a boolean. The path has no slash at its end |
| `text` | a text in so many bytes, 1 to 247, cut to them after a whole character or filled with zeros. A key reads as Redfish has it: `host.power` as `On`, `Off`, `PoweringOn` or `PoweringOff` |
| `integer` | a number in so many bytes, 1, 2 or 4, the lowest first, rounded to a whole one, so a place captured as `0.2` or `1.5e-254` says 0 |
| `bigEndian` | true: the highest byte of an `integer` first |
| `version` | `device`: the major and the minor of a version, two bytes, as [Get Device ID](#the-firmware-revision-over-ipmi) has them |
| `words` | a byte by each text that the source may have: for a place what Redfish shows, as `On` or `true`, and for a key the machine's own words. A part is `present` or `absent` and `host.power` is `on`, `off`, `powering-on` or `powering-off`: where a key has such a closed list of states, `words` must name them all |

A field answers with zeros in all its bytes where its source has no value now, or one that the form cannot say: a
reading that the controller cannot obtain, a number below zero or too large, a text that `words` does not name or that
holds a zero byte, a version that the family's pattern does not find, or a place that a PATCH has emptied or whose
resource is gone. What the machine starts with at the level and what its capture holds must fit the form, and are
refused if they do not.

A place is refused where Redfish does not show the capture's value with what was set since: in an account, a session,
the entries of a log that the set models, a Task or a subscription, in the collection of any of these, and an entity
tag. One under a system's `Boot` is refused too.

<!-- keys profile.OEMWrite -->

| Key | Holds |
|---|---|
| `at` | the place, `<path>#<pointer>`, whose value a PATCH may write, as that of a settable [LAN parameter](#ipmi-1). It is refused where a source is: a row sets neither a boot option nor a password |
| `text`, `integer`, `bigEndian`, `words` | how the bytes after `startsWith` say the value, as in an answer. The value is of the kind that the capture holds there. No two `words` may share a byte |
| `version` | refused: two bytes do not give a version back |

<!-- keys profile.OEMGuard -->

| Key | Holds |
|---|---|
| `host` | `on` or `off`, as Get Chassis Status tells of the host |
| `code` | the completion code that refuses the act in the other state, not 0 |

An act there is not is refused by `roost check` and by a start. A key or a part that the hardware does not have, and a place
that the capture has nothing fitting at are refused by `tyto roost check` and by a start alike, at each level that
serves IPMI: `families/<family>.yaml: /ipmi/oem/value/<n>/...`, counted from 0. So a family's rows must hold for every
machine of it that serves IPMI; rows for some alone go in the `profile` of their images.

## Sanitizer rule files: `sanitizer/*.yaml`

`kind: SanitizerRules`. A rule file names properties the sanitizer must replace, and parts of a string it must collect,
beyond the built-in `base` file. A file from a roost may only replace and collect, so it can only make sanitizing
stricter. A family names the files its captures apply in
`sanitizerRules`; a capture applies `base` first, then those, in order.

A name holds lower-case letters, digits, `-` and `_`, 1 to 64 of them, and does not start with `-` or `_`. Dotfiles are
skipped and do not count toward the 64 files.

<!-- keys rules.RoostFile -->

| Key | Holds |
|---|---|
| `revision` | the file's revision, 1 or more |
| `properties` | its rules |
| `parts` | its parts: names found inside a string; at most 64 |
| `credentialHeaders` | header names that carry credentials; letters, digits, `-` and `_`, at most 64 |

<!-- keys rules.RoostRule -->

| Key | Holds |
|---|---|
| `property` | the property name, matched without regard to case; printable ASCII, at most 128 bytes |
| `type` | the resource type the rule is limited to; letters and digits, at most 64 |
| `suffix` | true: the rule matches every property whose name ends with `property`, without regard to case |
| `action` | `replace`, the one action a roost's file may take |
| `class` | the class of the values: `account`, `cert`, `ip`, `mac`, `name`, `secret`, `serial`, `session` or `uuid` |
| `domain` | true: a `name` value is a domain name whole |
| `image` | true: a `name` value is an image's name or path, drawn in its own shape with its file extension kept |

<!-- keys rules.RoostPart -->

| Key | Holds |
|---|---|
| `type` | the resource type the part is limited to, exactly as the body names it; letters and digits, at most 64 |
| `property` | the member the part is limited to, matched without regard to case; none: every member of the type |
| `pattern` | a regular expression of exactly one capture group, at most 512 bytes and compiling to at most 2000 instructions; Go's syntax, which has no backtracking |

A part finds, in each string of a resource of its `type` (and its `property`, where it names one), what the group
holds in every match of the pattern, and collects each as a `name` drawn in its own shape: letter for letter and digit
for digit. A group that holds no byte collects nothing. `base` holds two: a system model's configuration suffix, and
the build token in a firmware image's name.

Matches do not overlap. A pattern that consumes the byte before or after its token, as a boundary class does, can miss a
second token that shares that byte with the first: two tokens joined by one separator find the first only.
`type` is matched exactly, so `computersystem` is not `ComputerSystem`; `property` is matched without regard to case.

A part scans a whole string and collects every match of its pattern in it. The pattern's 2000-instruction bound at load
bounds the cost per byte; the run's own limits on collected values bound how many it keeps.

`roost check` reads every rule file with `base` alone, then each family's list together with `base`. It refuses:

- an action other than `replace`, a class outside the list, or an option its class does not take (`domain` and `image`
  take `name` only);
- a part with no type, or a type or property that is no name, or a pattern that is no expression of exactly one capture
  group or is over 512 bytes or 2000 instructions, or more than 64 parts;
- a rule an earlier file other than `base` makes dead: one for a property it already rules otherwise;
- two rules of one property, type and suffix in a file that differ;
- a family that names a file that the roost does not hold and is not built in, `base`, or one file twice.

A part that repeats one of `base` (the same type, property and pattern) is reported alike. A rule for a property
`base` already rules otherwise is no refusal: `base` applies and the rule never takes effect, so a `base` that comes
to cover a roost's rule breaks no roost. The check reports the file on standard output, as `sanitizer/<name>.yaml
holds a rule that base also gives`, and exits 0 if nothing else fails.

## Platform trees: `platforms/<tree>/`

A platform tree describes one machine as tyto models it: its controllers, their firmware levels, the hardware behind
them and the controller sets that say how each controller answers at each level. A tree holds only authored files, and the PCI
layouts that `roost pci` makes; a capture lives in a roost machine or in the roost's sanitized captures, which a set names.

### `topology.yaml`

`kind: Topology`.

<!-- keys platform.Topology -->

| Key | Holds |
|---|---|
| `controllers` | each controller, by its id |
| `joins` | how one controller reaches another |

<!-- keys platform.Controller -->

| Key | Holds |
|---|---|
| `family` | its family, which names a family file; given for a controller exposed on a network, refused for one seen only through a join |
| `exposed` | the networks it is exposed on: the word `oob`; none for a controller seen only through a join |
| `levels` | its firmware levels, oldest first, none twice |

<!-- keys platform.Join -->

| Key | Holds |
|---|---|
| `from` | the exposed controller that relays |
| `to` | the unexposed controller behind it |
| `mode` | `redirect`, the one mode: `from` redirects a path to `to` |
| `readiness` | when `to` answers: `host-boot-complete` (once the host has booted) or `always` |

A topology is refused for:

- a controller with no levels, or a level that is no id or is given twice;
- a controller exposed on a network with no family, or one seen only through a join that names a family;
- a controller exposed nowhere and joined by none;
- an unknown mode or readiness;
- a join between controllers that are not two of its own;
- a controller joined more than once;
- a join that is not from an exposed controller to an unexposed one;
- a join whose `readiness` is `host-boot-complete` from a controller whose [`power`](#hardwareyaml) wires no computer, or one
  with no `boot-progress` region.

### `bundles/*.yaml`

`kind: Bundle`. A bundle is one combination of firmware: a level for every controller of the topology, and a version
for each component firmware. A tree has at least one bundle; `roost check` loads the tree once for each, and reads every
set that none selects too.

<!-- keys platform.Bundle -->

| Key | Holds |
|---|---|
| `controllers` | a level for each controller, one the topology lists |
| `components` | a version for each firmware, keyed `<kind>[/<class>].<firmware>` |

A node follows its machine's firmware: when a firmware slot becomes active, the node moves itself to the one bundle of
its tree whose `components` are all the versions the machine's active slots hold. A bundle states only the firmware it
cares about, and one that states none matches nothing. Where no bundle or several match, the node stays and its status
lists an `unvalidated` row naming the versions. A tree whose bundles state no version is not matched against. The
operator's `level` act leaves the active slots holding the versions the bundle it moves to states.

### `firmware-steps.yaml`

`kind: FirmwareSteps`. Optional. Which bundle the `level` act may move a node to from which, and which firmware updates
a controller takes, so that a platform whose firmware only goes forward, or only by one step, says so. With no file every
bundle may follow every other and every update is taken. The file is read within the tree's limits. A tree with one
offers the need `firmware-steps`.

<!-- keys platform.Steps -->

| Key | Holds |
|---|---|
| `next` | for every bundle of the tree, once, the bundles a move from it may take the node to; `[]` for none |
| `refusal` | the name of a refusal the controller sets state in their `firmware-update` `refusals`: how a client sees an update the steps do not allow; given when any set of any bundle takes updates, and then every such set states it, and given only then |

Moving to the bundle the node is at is always allowed and is not written. A list names bundles of the tree, none twice
and never its own. The node's start is not judged, nor is `restore` or an act on the machine. `roost check` refuses a
bundle of the tree that is no key, a key or a listed name that is no bundle of the tree, a name repeated or listed in
its own list, a list or a name written null, and an unknown key. It does not judge a scenario's `level` steps against
the graph: one the graph does not allow answers 409 when the scenario runs, and the scenario's `expect` says whether
that was meant. A refusal written null or empty, one that is no name, one a set that takes updates does not state, none
where a set takes them, and one where no set of the tree does are refused too.

A controller judges a firmware update once its image has been read, before any slot is written, after an armed refusal and
after the refusals the image's own digest gives. It judges from the bundle whose versions the active slots hold, where one
bundle alone does, and from the bundle the node serves otherwise: a machine that has just taken another bundle's versions
is judged from there before the node has self-levelled to it. The update is taken when the versions the machine would hold
once everything staged is active, with the image's, are those of that bundle or of a bundle in its `next`. Otherwise it
judges only what would change, so that a firmware off every bundle that the update leaves alone blocks nothing, and
re-flashing what is running is always taken: each firmware that would change must take the version of that bundle or of
one bundle in its `next`, the same one for all, wherever either of the two states one. Otherwise it is refused in the form
`refusal` names, and the run `updates` lists says `"by": "steps"`. tyto never orders version text, so a downgrade is an
update that leaves a bundle the graph does not allow from here. A firmware neither bundle of the pair states is not held
to anything, and an image that sets no version is not judged. What is staged counts, an image being applied or pending:
a pending slot survives a `level` move, which writes only the active slots, and counts toward every later judgement until
a reset realises it.

### `hardware.yaml`

`kind: Hardware`. The machine behind the controllers. Its names (computers, components, kinds, classes, firmware,
regions, constraints) are plain names, and none is `node`.

<!-- keys platform.Hardware -->

| Key | Holds |
|---|---|
| `sku` | the machine's SKU |
| `computers` | each computer, by id |
| `components` | each part, by id; a computer and a component never share an id |
| `power` | the power graph |
| `signals` | the signal graph, by `<owner>.<signal>`, the owner a computer or component |
| `counters` | the counter reset table, by row name: which counters reset on which events; a counter no row holds never resets |
| `links` | each part with a link, by component id: the width it trains at seated well |
| `faults` | how the machine's faults end on this platform; each fault on its default where left out |
| `wiring` | what each controller of the topology can reach, by controller id; every controller is named |
| `firmwareRules` | which reset realises a pending image of each firmware, by `<kind>[/<class>].<firmware>` |
| `statechart` | the statechart of each computer or component, by id |
| `hosts` | how each computer's host boots and stops, by computer id |
| `enclosure` | what the machine is towards what it is plugged into, [below](#the-enclosure); not known where left out |
| `limits` | the limits of signals, by the rule's name, [below](#limits-1); at most 64 rules and 1024 signals |
| `thresholds` | what becomes of the numbers of `limits` that somebody changes while a node runs, [below](#limits-1) |
| `alarms` | what the machine tells of itself while something of it is so, by the alarm's name, [below](#alarms); at most 256 |
| `physics` | what the machine draws and how it warms, [below](#physics); not known where left out |

A computer has no keys of its own: write `host: {}`.

<!-- keys platform.Component -->

| Key | Holds |
|---|---|
| `kind` | its kind, as `cpu`, `psu` or `bmc`. A GPU's is `gpu`, by which other tools find and count the GPUs of a machine |
| `class` | sets it apart from others of its kind that carry their own firmware line |
| `board` | the component that carries it, whose seating its own follows |
| `firmware` | its firmware kinds; each needs a firmware rule. `staged`, `setting`, `media`, `cable` and `link-down`, words of the machine's own keys, are refused |
| `choices` | its choices, by name, at most 64: settings that take one of a list of values. A name of the part's firmware, or one of the words refused there, is refused |

A choice is a setting of a part that the machine takes at a reset, such as the mode a card starts in: `mode: {values:
[Smart, Plain], realisedBy: [host-reset, host-reset, dc-cycle]}`. The machine holds the value in effect at
`<part>.<choice>.active`. A client writes one where a set's [`choices`](capabilities.md#choices) says, and an operator
at any time. A value set waits at `<part>.<choice>.pending`. Each reset that reaches the part, as for firmware, is one
step at most, and counts where it is at least as strong as the next class of `realisedBy`; how many have passed is held
at `<part>.<choice>.passed` once any has. At the last step the value is the active one, before the computer starts.
Setting a value starts the count anew, and setting the active one drops what waits. What follows from a value is only
what the file says of it, by a guard or a host's `startsWhile`, and what the rows show; a row of the `pending` value shows
the active one while none waits. A choice belongs to the part, so a replace puts it back at its first value.

A reset counts for a choice as it ends, when the part's power is back, so one that a power-off cuts short counts as the
power-on after it alone. A power-off and a power-on count as a `dc-cycle`, and a restart that the computer's OS carries
out as a `host-reset`, though the computer goes off and on for it. Where AC returns, or the part is put back, and its
computer stays off, only a step that the power-on would not take is taken, an `ac-cycle` or a `controller-reset`: the
power-on takes the others.

<!-- keys platform.Choice -->

| Key | Holds |
|---|---|
| `values` | the values it takes, 2 to 64, each at most 512 bytes and given once; it starts at the first. One that `startsWhile` or a guard is to name must be a word that a guard can spell, of letters, digits, `_`, `.` and `-` alone, so `Plain` and not `Plain mode` |
| `realisedBy` | the resets that make a staged value active: `none`, for one that is active as it is set, `host-reset`, `dc-cycle`, `ac-cycle` or `controller-reset`, or a list of 2 to 4 of them, gone through in order; `none` only alone, and `controller-reset` only of a part that a controller flashes |

<!-- keys platform.Power -->

| Key | Holds |
|---|---|
| `sources` | the feeds, by id |
| `graph` | which components each feed powers |
| `constraints` | rules on requests to the hardware, by id |

<!-- keys platform.PowerSource -->

| Key | Holds |
|---|---|
| `external` | true: a feed from outside, which the node does not control. A machine has AC while one of them is left |

A source that is not external may be a component, such as a supply that feeds the fans: it feeds while it is fed itself. No
component feeds itself, through others either.

<!-- keys platform.Constraint -->

| Key | Holds |
|---|---|
| `when` | `has(<component>)`, of a component the file has; always where left out. An empty string is refused |
| `require` | `count(<kind>, healthy) >= <n>`, of a kind a component is of, `n` a whole number of at most 9 digits |
| `for` | the request it gates: `power-on`, `power-off`, `host-reset`, `dc-cycle` or `ac-cycle` |

A signal's `from` is an expression: a number, another signal's id, `sum(a, b, ...)`, `max(a, b, ...)`, `min(a, b, ...)`, `noise(x, a)` (x plus a draw in
`[-a, a]`), `on(<region>, a, b)` (a while the region, the `power` of a computer or of a part whose chart has it, is
on, else b), `past(<signal>.<limit>, a, b)` (a while the signal is past [the limit](#limits-1), else b), or
`table(x, 30: 0.30, 60: 0.60, 80: 1)`, [a curve](#curves). A whole `from` may instead be `hysteresis(x, h)`, of which
[the same section](#curves) tells, or `counter(rate)`: a count that adds its rate, where above zero, at each tick while its part can be read, from what it
last read, and stops at the most it can be written as: 2^63-1 for a whole rate counting from a whole number, else the
range and decimals of any other value. A whole rate is rounded as any value is written. A count read from a capture it
cannot count from, such as one past 2^63-1 or written with an exponent, reads as it was captured and counts no further.
A counter is never noised, a sum over one is refused, and a signal reading a count past that range, or one it does not
count, reads nothing.

A machine starts with its signals sampled, so that a guard that names one is judged by it from the first instant on. A signal
that the capture shows starts at the value captured, which those that read it take, and a count that it does not show at zero.
From then on each is sampled at every whole second.

A whole `from` may also be a number in exponent form, such as `1.5e-254`, for a reading past what any other signal
holds, such as a very small error rate. The signal always reads that text as it is written, and a place captured in
exponent form is served in the form it has, so one whose capture holds the same text gives it back byte for byte, but
for trailing zeros that `shortest` drops. A place captured as a plain number shows it rounded to its own decimals, as it
does any signal: `1.5e-254` at one captured `24.5` is `0.0`, and `7.5e+300` there has 301 digits before the point. One
that gives no decimals, as a null, a report entry that held no number, or a plain number written `shortest`, shows the
signal's own text, and one written `int-string` shows it rounded to a whole number. The number has one digit before the
point, not 0, and at most 16 after it, then `e` or `E`, a sign or none, and an exponent of 1 to 3 digits from -400 to
400, with no minus on one of 0. No other signal may read it, it is no term of an expression, and it takes no offset; it
can be held, at a number or at one in this form, which no other signal can, and frozen. No sensor of IPMI, and no
`integer` of an OEM answer, may have it as its source, as its raw value would be 0 or the last one. `roost check`
refuses a file that breaks these rules, and the operator's act is refused 400.

A signal may take its value from outside the machine, as what a power shelf puts out is decided by every load on its bus:
`shelf.output: {from: 2500, input: true}`. It reads its `from`, a plain number of at most 9 digits before the point and 6
after it, until the operator gives it a value with [`machine-input`][tyto: operator.md#give-a-signal-a-value-from-outside],
and then that value, written in the finer of the decimals of the two, so that nothing given is rounded away. Other signals
read it by its id, as in `sum(shelf.output, 50)`, each written in its own decimals. The machine holds the value at
`i:<signal>` once one is given. `roost check` refuses an `input` whose `from` is any other expression.

A signal is written with as many decimals as the finest number in its expression, or in a signal it reads, at most 6; a table,
with those of its second numbers alone; a counter, with its rate's, or those of the value it last read where they are finer. The value is rounded half away
from zero to them, and one whose digits written are all zero has no sign: never `-0`.

<!-- keys platform.Signal -->

| Key | Holds |
|---|---|
| `from` | the expression |
| `input` | true: the signal's value comes from outside the machine. `from` is then a plain number, not one in exponent form, which the signal reads until it is given a value; by default `false` |
| `kind` | what the signal is, one of the words below; left out where that is not known |

A `kind` says what a signal is, with one unit for each, so that a program which has only the hardware file can find the
temperature of a GPU: `gpu1.temp0: {from: "noise(41.0, 1.5)", kind: temperature}`. It changes nothing of how the machine runs or
what a controller shows, and nothing takes a kind from a signal's name. How far something is from a limit, or a difference, has no
kind, though Redfish gives it in degrees: `roost scaffold` writes none for a sensor whose `ReadingBasis` says so.

| Kind | What | Unit |
|---|---|---|
| `temperature` | a temperature | degrees Celsius |
| `power` | the power that a part draws or puts out | watts |
| `energy` | the energy that a part has drawn or put out, as a count | joules |
| `voltage` | a voltage | volts |
| `current` | an electric current | amperes |
| `rotation` | how fast a part turns, such as a fan or a pump | revolutions per minute |
| `module` | the number of a module on the board that carries it, such as a GPU's | none |
| `slot` | the number of the rack's slot that the tray is in | none |
| `tray-index` | the index of the tray among the trays of its sort in the rack | none |

The first six are the reading as it is now. The least, the most or the mean over a time has no kind, nor has a limit, a reading in
another unit, such as a fan's in percent or an energy in kWh, or the slot of a card in its computer: leave the key out. An older
roost, up to v0.7.0, does not know the key and refuses the file.

A `slot` or a `tray-index` belongs to the part that the tray is, as `chassis.slot: {from: 7, kind: slot}`, and is a number that
the machine itself holds. What its controllers show of its place, and a start can set, is
[`placement.yaml`](#placementyaml)'s; neither follows the other.

`roost check` prints a notice where a signal's kind has another unit than a place that shows it: a stated row at a property whose
name says its unit, such as `ReadingCelsius`; the `units` of a sensor of IPMI; a `sensor` or a reading of a `pmbus` in an
emulation file; and the enclosure's `load` and `share`. It prints one for a count of any kind but `energy` too. It says nothing of
a signal without a kind, nor of one that a Redfish `Sensor` shows, whose unit is in the capture's body and not in the tree.

A row of the counter table resets its counters when a counter's part goes through an event it names: an event as the
part's chart takes it (`power-off`, or `perst` where a chart turns a reset into one), or, for a part with no chart, as
the chart of the nearest board carrying it takes it; a computer's own requests and resets, as `power-on`, `power-off`,
`host-reset`, `dc-cycle` or `ac-cycle`, a cycle that brings it back on also a `power-on`; a loss of AC, which every part goes
through whatever its chart, as `ac-loss`, `power-off` and, where its chart takes one, `perst`; an AC cycle, a loss of AC
and its return (`ac-restore`, `ac-cycle`); `reseat`, which the part reseated goes through; or `controller-reset`, which
the parts a controller flashes go through when it resets. A row naming an event a part it holds never goes through is
refused. A counter living in a controller also resets each time that controller boots: after its reset, or when AC
returns. A reset counter reads zero, and counts on from there; a held counter stays at its hold.

<!-- keys platform.CounterRow -->

| Key | Holds |
|---|---|
| `signals` | patterns of the counter signals the row holds, each matching one; a signal is held by one row at most |
| `lives` | `machine`, or the id of the controller of the topology it lives in; `machine` is refused where a controller has that id |
| `resetOn` | the events that reset its counters, each named once: one of `ac-loss`, `ac-restore`, `standby`, `power-on`, `power-off`, `perst`, `host-reset`, `dc-cycle`, `ac-cycle`, `controller-reset` or `reseat` |

A part's link is set to train at its width, held at `<part>.link-set`; the operator, or a layer driving the bus, may set
it narrower, `0` for a link down, and a reseat sets it to its width again. What the link shows, held at
`<part>.link-width`, is the width set, capped by the faults standing on the part: `0` while the part, or a board carrying
it at any depth, is out; at most its width seated badly while the part, or such a board, sits badly. A fault never widens
a link, a width set never hides a fault, and once the fault ends the width set shows again. A start may give either; one
it leaves out it takes from the other, or from the width. A reseat without power seats the part well; with power it
leaves it as `poweredReseat` says. A board taken out takes out every part it carries, and one put back or reseated
brings back those that went out with it, not one taken out on its own; a reseat or a replace of a board is a reseat of
each part it carries. A part put back, reseated or replaced on a board that is out goes back on it, without power, and
stays out until the board comes back with it. A part out takes no width and no misseat. A board's carrying may not loop.
What is behind a broken bridge is another matter, which a [layout of PCI functions](#pcicomputernameyaml) tells.

<!-- keys platform.Link -->

| Key | Holds |
|---|---|
| `width` | the lanes it trains at seated well, 1 to 64 |
| `misseated` | the most lanes it trains at sitting badly, below its width; half its width, rounded down, where left out, so a one-lane link goes down |

A part's condition is held at `<part>.health`, `ok`, `warning` or `critical`, and the worst health a condition gave it
since it last cleared at `<part>.health-kept`; a stated row shows either, as `OK`, `Warning` or `Critical`. A part whose
condition is critical is not healthy to a power constraint. A replace ends both, and with them every other fault on the
part: a misseat, a width set, and a hold, a freeze or an offset of its signals.

A part that is taken out reads nothing, so its signals are past no limit, and what a limit worsened is over. Some firmware does not
notice: it goes on showing the last reading, and the health that this gave, until the part is there again. State that with
`keptReadings`. A signal that it names keeps its reading while its part is out, itself or with its board, and with it the limits
that the reading is past, the health that they give and all that is told of them. The way back is told once the part is back and
its sensor reads less. A reset of the controller does not end it, the loss of AC does, and no computer is turned off by the limit
of a part that is out.

An event reaches a part as the counter table's events do, and a part with no chart of its own goes through those its
nearest board's chart takes, so a card on a riser is power cycled with the riser. A part with no chart on no charted
board goes through only the node's events, `reseat` and `controller-reset`. An event named in `conditionClearedOn` or
`keptClearedOn` must reach some part, and every part the machine's start gives a health; one that cannot is refused.

<!-- keys platform.Faults -->

| Key | Holds |
|---|---|
| `poweredReseat` | what a reseat of a part with power leaves: `clear` (seated well, the default), `misseat` (sitting badly, where a misseat shows: the part or one it carries has a link) or `unchanged` (seated as it was); a replace seats the new part well whatever this says. A part has power where its power region is on, else where that of the nearest board carrying it that has one is, else where a computer is on |
| `conditionClearedOn` | the events that end a part's condition as they reach the part, each named once, from the events `resetOn` takes; none where left out |
| `keptClearedOn` | the events that return a part's kept health to its health as they reach the part, after any condition they end; none where left out |
| `keptReadings` | patterns `<part>.<signal>` of the signals that keep their last reading while their part is out, each fitting one of a part, as `gpu*.temp0`; none where left out, so that a part that is out reads nothing |

<!-- keys platform.Wiring -->

| Key | Holds |
|---|---|
| `sensors` | patterns `<component>.<signal>` of the sensors it reads, each matching a component |
| `power` | the computer it powers |
| `flash` | component patterns it flashes and reports the slots of; one component is flashed by one controller |
| `boot` | how long it boots after its reset or the return of AC, over zero and at most a day; 30s where left out |

<!-- keys platform.FirmwareRule -->

| Key | Holds |
|---|---|
| `realisedBy` | `none`, `host-reset`, `dc-cycle`, `ac-cycle` or `controller-reset`: the weakest event that does it. A power-off and a power-on after it count as a `dc-cycle` |
| `applyFor` | how long a flash of this firmware takes where the update runs in phases, at most an hour; the update's own apply time where left out |
| `interrupted` | what a cut or reset that ends a flash leaves: `fallback` (the other image, the default), `recovery` (the part reads `recovery` as its version) or `dark` (the part answers nothing until it is replaced, so its serial must be bound) |
| `recovery` | the version a part reads in recovery; stated exactly when `interrupted` is `recovery` |

A chart's parents run from the node to a computer to a component, with no cycle. A parent event it does not list, it
ignores.

<!-- keys platform.Chart -->

| Key | Holds |
|---|---|
| `parent` | the computer or component above it; the node where left out, and always the node for a computer. An empty string is refused |
| `regions` | its regions, each named once: `power`, `boot-progress`, `firmware-activation` |
| `parentEvents` | what it does with each parent event: `propagate` it, or turn it into the event named; a part holding a controller's own image is on standby power, so no event of a computer may reach it, through the parts above it, as `ac-loss`, `ac-cycle`, `power-off`, `standby` or `dc-cycle` |
| `guards` | a guard on each event: `mirror(<key>) == <value>` or `!=`, of [a key](keys.md) that the machine of this file may hold, and a value of the key's own words where it has a list of them. It is looked at as the event is asked for or comes from the parent, and not again while a reset that it let by takes its time. What a client is told of a reset that it does not let by is the [act's](capabilities.md#reset) to say |

<!-- keys platform.Host -->

| Key | Holds |
|---|---|
| `post` | its POST states in order, each held for its time |
| `complete` | the state that completes the boot; `SystemHardwareInitializationComplete` where left out. An empty string, `none` and `None` are refused |
| `noBoot` | the state a POST that finds nothing to boot ends at, in place of `complete`; none where left out |
| `consolePort` | the host's serial port that its console is on, the one wired to the controller, `ttyS0` or `ttyS1`; `ttyS0` where left out. An empty string is refused. It changes nothing of a simulated host; a host in a virtual machine has its console on that port |
| `settings` | the firmware of a part that holds the host's settings, below; none where left out |
| `shutdownTime` | how long its OS takes to honour a graceful request, over zero and at most a day; 1s where left out |
| `powerTime` | how long the computer takes to power on or off, over zero and at most a day; 2s where left out |
| `startsWhile` | what must hold for the computer to run what it holds as it starts, in the form of a chart's guards, such as `mirror(card.mode.active) != Plain`; always where left out. An empty string is refused, and so is the `pending` or `passed` of a choice, or the computer's own `halted` |
| `resetWhenOff` | `start`: a `host-reset` or a `dc-cycle` of the computer turns it on where it is off, if its guards and the power constraints let both the reset and a power-on by; nothing happens to one that is off where left out. A `dc-cycle-forced` passes both guards, and not the constraints. A `dc-cycle-or-skip` is skipped for the guard of the reset alone. The exception is the power cycle of IPMI's Chassis Control, which is refused of a computer that is off whatever this says, as IPMI has it |
| `install` | what an image that installs an OS on the computer does, below; none can be installed where left out |

A computer is judged by `startsWhile` as it starts: at a power-on, at the end of a reset, and as AC returns to one that
comes on with it. Where it does not hold the computer has power and runs nothing: its boot progress stays `none`, no
virtual machine or program is started for it, a graceful request comes to nothing, and `<computer>.halted` holds the key
that keeps it from running, the one that `startsWhile` reads, or `install` while an image is being installed. Other words
may come there, for other causes. It takes a
power-off and every reset as any computer does, and is judged again at each. What changes in the meantime neither stops
a computer that runs nor starts one that does not.

<!-- keys platform.HostInstall -->

| Key | Holds |
|---|---|
| `part` | the component with firmware that the image is for, one that the controller which powers the computer flashes. An image that sets no firmware of it installs nothing |
| `state` | the boot progress state shown while the image is installed, apart from every other of the host's; `none` and `None` are refused. Where `post` or `complete` is left out, it must also be none of the states that the host then has, which are refused as a node starts and not here: `SystemHardwareInitializationComplete`, or for `post`, `PrimaryProcessorInitializationStarted` and `MemoryInitializationStarted` |
| `for` | how long the install takes from the reset that begins it, over zero and at most an hour, whatever `applyFor` its firmware's rules give |

An image that has arrived for a computer goes one way, whoever sent it. The computer is reset, or powered on where it is
off, and in place of what it holds it runs the install: it shows `state`, and `<computer>.halted` holds `install`. After
`for` the versions that the image sets are written: one that no reset need realise is active, and one that waits for a
reset is staged. The computer then resets, which counts as any reset of it does, and boots. An image may set firmware of
other parts too, such as the boot firmware, and all of it is written at that one time.

An install does not ask `startsWhile`: an image is installed on a computer that is halted by it, or that would be, as on any
other. The condition is judged at the reset that ends the install, or that cuts it, and a computer that it does not hold for is
halted by its key then.

What takes the computer's power, or resets it, before the end cuts the install, and leaves each firmware of the image as its
rule's `interrupted` says. A computer whose `part` is then in recovery ends each POST at `noBoot` until an image is
installed, and one whose `part` is dark, which takes no image, until the part is replaced; a hardware file whose rules may
leave the part so must give the host a `noBoot`. A reset of a controller cuts nothing of it.

<!-- keys platform.HostSettings -->

| Key | Holds |
|---|---|
| `part` | a component with firmware |
| `firmware` | one of the part's firmware: a change of the image active in it, and no other of the part's, empties the settings staged for the host |
| `kept` | `true` where the staged settings outlive that change; they are emptied where left out |

An emptying is listed in run validity as a `settings-emptied` divergence, naming the host and the part. The record is
machine state: a restore carries the one its snapshot holds and drops one it does not.

<!-- keys platform.PostStep -->

| Key | Holds |
|---|---|
| `state` | a boot progress state, named once and apart from `complete`; `none` and `None`, a boot not begun, are refused |
| `for` | how long it is held, as `1s` |

With no `post`, a host steps through two default states a second each. Every timing is at most a day and none is below
zero, and a `shutdownTime`, `powerTime` or `boot` that is written is over zero: a zero is refused, since leaving the key
out is how the default is asked for. A POST has at most 64 states.

#### The enclosure

What feeds a machine, cools it or takes power from it lies outside the machine. `enclosure` says by which of the file's names a
program that joins several machines finds what they share. It changes nothing of the machine, and tyto does nothing with it.
A power shelf, for one:

```yaml
components:
  shelf: {kind: shelf}
  output: {kind: output}
  leak1: {kind: leak-detector}
  flow1: {kind: flow-sensor}
signals:
  output.load: {from: 0, input: true}
  shelf.draw: {from: "sum(output.load, 50)"}
statechart:
  shelf: {regions: [power]}
  output: {regions: [power]}
enclosure:
  powered: {shelf.power: "on"}
  load: shelf.draw
  delivers: {output.power: "on"}
  share: output.load
  leaks: [leak1]
  flows: [flow1]
```

<!-- keys platform.Enclosure -->

| Key | Holds |
|---|---|
| `powered` | the machine keys, and the text of each, that together say that the machine has power at its ports |
| `load` | the signal of all that the machine draws, in watts; no counter, and none in exponent form |
| `delivers` | of a power shelf: the machine keys, and the text of each, that together say that it delivers to a bus |
| `share` | of a power shelf: the signal that takes its part of the load of a bus, in watts, one with `input: true` |
| `leaks` | the components that detect a leak |
| `flows` | the components that are ok only while coolant flows, as a flow sensor |

Each key is optional, and what is left out is not known: no program should take a machine with no `leaks` for one without
detectors. So a key with nothing in it, a null and an empty block are refused. What a site chooses, such as a machine's
name, its place or its networks, is no part of the block.

`powered` and `delivers` hold [machine keys](keys.md) as a guard's `mirror` writes them, and say so only while every one of them has its
text. A key is taken where the texts it can have are
listed: a `power` region, that of the node, `node.power`, among them, a `health`, a computer's `boot-enabled`, and the
`active` value of a choice, whose text may be any of its `values`. The text is one of those, in the machine's words: `on`, not
`On`. A reading, a version and a boot progress are refused, as is a key of what the machine does not have. `load` and `share`
name a signal as `signals` does, without the `q:` of its machine key. `leaks` and `flows` name each component whole, not by a
pattern, and none is named twice in the two.

#### Limits

`limits` says at which readings something is wrong. Each rule is for every signal that `of` fits:

```yaml
signals:
  gpu1.temp0: {from: "noise(sum(ambient.temp, 30), 0.5)", kind: temperature}
  gpu1.power: {from: "past(gpu1.temp0.upper-critical, 300, 700)", kind: power}
limits:
  gpu-hot: {of: "gpu{i}.temp0", from: invented, upper-critical: 90, upper-fatal: 105, hysteresis: 3,
    turnsOff: {upper-fatal: host}}
```

<!-- keys platform.LimitRule -->

| Key | Holds |
|---|---|
| `of` | the signals, by an id that may have [holes](#holes-in-a-key); a signal is in one rule at most, and one in exponent form in none |
| `from` | where the numbers come from: `captured`, `data-sheet`, `published` or `invented`. A run's validity lists the rules that are `invented` |
| `lower-fatal` | the number of that limit, in the unit of the signal |
| `lower-critical` | as `lower-fatal` |
| `lower-caution` | as `lower-fatal` |
| `upper-caution` | as `lower-fatal` |
| `upper-critical` | as `lower-fatal` |
| `upper-fatal` | as `lower-fatal` |
| `hysteresis` | how far the reading has to be back past a limit before that is over, zero or more; zero where left out |
| `turnsOff` | by limit of the rule, the computer that the machine turns off, as if its power failed, while the limit is passed |

A rule has at least one limit, and they rise in the order of the table. A number is a plain one, of up to 9 digits and 6
decimals. `captured` in place of a limit's number takes the one that the capture shows, at the place of a stated row whose
source is `q:<signal>.<limit>`, and the capture is refused where that is out of order with the others. `roost check` prints a
notice where no row shows it, since no node starts then.

A reading passes an upper limit at its number and above, and is back once it is below the number by more than the hysteresis. At
90 with a hysteresis of 3, a reading of 90 is past the limit, 87 still is, and 86.9 is not. A lower limit is the same downwards.
So the hysteresis is less than the lowest upper limit is above the highest lower one, or no reading would be back from both.
While it is past, the machine holds the key [`l:<signal>.<limit>`](keys.md#limits), whose text is since when, and the reading that passed it. An
[alarm](#alarms) can wait for it, and a
signal's `past(<signal>.<limit>, a, b)` is `a` while it is there and `b` while it is not. `past` sees the machine as the tick
before left it, so that a signal may ask for a limit of one that reads it: a hot part draws less, and cools.

What shows a limit is a [stated row](#controller-sets-controllerscontrollerlevelyaml): `q:<signal>.<limit>` for its number, and
`l:<signal>` for the health of the sensor itself, `OK`, `Warning` past a caution and `Critical` past any other limit. The
[sensor records](#sensor-data-records) of IPMI take their thresholds from the limits too.

A client of the controller, and an operator, may change the number of a limit and the hysteresis while a node runs. That changes
the threshold, which is what is told: the health and the state of the sensor, the alarms that wait for the limit, and the numbers
that are shown. `turnsOff` and `past(...)` go by the number of this file or of the capture always, so that nobody turns a
protection off, or the power, by a threshold. A changed one is kept over a reset of the controller and a loss of AC, and is gone
after a factory reset.

```yaml
thresholds: {volatile: true}
```

<!-- keys platform.Thresholds -->

| Key | Holds |
|---|---|
| `volatile` | whether the controller has the thresholds of this file again once it is reset or loses its power; `false` where the block is left out |

A sensor whose part is out or without power reads nothing, so it is past no limit and `l:<signal>` is `OK`. Have the family say in
[`bodies.invalid`](#profiles-defaults-and-imagesprofile) what the controller then shows, as
`sensor-reading: {value: {reading: "null", state: UnavailableOffline}, from: manual}`. Without it the sensor keeps its captured
reading, as if all were well.

#### Holes in a key

A key may have holes, so that one rule is for many parts:

| Hole | Stands for | Takes | Does not take |
|---|---|---|---|
| `{i}` | a number: digits, or digits, one dot and digits | `1`, `12`, `1.5` | `a`, `1-hbm`, `.5`, `1.`, `1.5.2` |
| `{port*}` | any text: one or more characters, none of them a dot or a colon | `1`, `Link0`, `1-hbm` | `a.b` |

So `gpu{i}.temp0` is of `gpu1.temp0` and `gpu12.temp0`, and of a sensor `gpu1.5.temp0`, and leaves `gpu1-hbm.temp0` to a rule
`gpu{i}-hbm.temp0`. `{part*}.temp0` is of all but the sensor with a dot. The star is a part of the hole and not of its name: a text
that takes what the hole stood for, as an `of`, a `source` or a `message`, writes `{port}`, whichever of the two the hole is.

A dot also parts a key, and is read as whichever makes the pattern fit: `gpu{i}` is of `gpu1.5` with 1.5, and `gpu{i}.5` with 1.
No part has a dot in its name, so a number with one is met only in the name of a sensor or a signal. **A pattern that some key
could fit in two ways is refused.** The rule is by its text alone: after each number but the last, and before any other hole,
there has to be a character that is neither a digit nor a dot. `gpu{i}.temp{n}` and `gpu{i}.{what*}` are taken; `gpu{i}.{n}`,
`gpu{i}.5{n}` and `gpu{i}.{what*}.t{n}` are refused, as nothing tells where the first number ends.

There is at most one hole between two dots, and one that a text has twice stands for the same characters and is of the same kind
both times. Its name is a lower-case letter and up to 15 more lower-case letters or digits, and none of `value`, `limit`,
`system` and `manager`.

#### Alarms

An alarm is what a machine tells of itself while something of it is so. It waits for a limit that a reading passes, or for any other
key of the machine, and has one effect or more: the health of a part, what the logs of its controllers say, and properties that show
another value.

```yaml
alarms:
  gpu-hot:
    when: {past: "gpu{i}.temp0.upper-critical"}
    for: 30s
    health: {of: "gpu{i}", is: critical}
    log: [{in: events, entry: hot, clear: cool}]
  psu-out:
    when: {key: "f:psu{n}.absent"}
    health: {of: host, is: critical}
    log: [{in: events}]
  powered-off: {when: {key: host.power, is: "off"}, log: [{in: events, entry: power-off}]}
  tray-hot:
    when: {past: chassis.inlet0.upper-caution}
    set: [{at: "/redfish/v1/Chassis/1#/Oem/Vendor/Alert", to: true}]
```

As JSON an alarm is 4096 bytes at most, its name aside. A name is of letters, digits, `_` and `-`, and not `set`, `clear` or `enable`, which a node's API has for acts on its alarms.

<!-- keys platform.Alarm -->

| Key | Holds |
|---|---|
| `when` | what it waits for |
| `for` | how long that has to last before the alarm stands, by the node's clock: `0s` to `24h`, none where left out. What the machine starts with has lasted long enough |
| `health` | a health that it gives |
| `log` | the logs that tell of it, at most 8. An empty list says on purpose that none does |
| `set` | the properties that show another value while it stands, at most 16 |
| `enabled` | `false` for an alarm that tells nothing until an operator turns it on; `true` where left out |

<!-- keys platform.AlarmCause -->

| Key | Holds |
|---|---|
| `past` | [a limit](#limits-1) of a signal, `<signal>.<limit>`, which may have [holes](#holes-in-a-key) |
| `key` | or [a key of the machine](keys.md), which may have holes too. A reading is none: a limit judges it |
| `is` | the text that the key has; left out, any. A key that is there at all times, as a power, needs one, or the alarm would never end; without one it can only have a log tell of each new text. A limit takes none |

Exactly one of `past` and `key` is given. With holes the alarm stands for each key that fits, each by itself, and it may fit 1024 at
most. One that can never stand, as the machine never holds its key, is refused. The port of a cable, a link or a medium is not known
to the file, so an alarm of one that no part has is not.

<!-- keys platform.AlarmHealth -->

| Key | Holds |
|---|---|
| `of` | the part or the computer whose health it is, which may have the holes of `when`, by their names |
| `is` | how bad it is at least: `warning` or `critical` |

What an alarm gives a health to has its operator's health at `<owner>.condition`, and `<owner>.health` is the worst of that and of
what its alarms give. A computer has a health only where an alarm gives it one. With any such alarm in this file there is an
`<owner>.health-rollup` too, for each part, computer and the node: the worst health of it and of all that it carries, but for parts
that are out. A stated row shows any of them, as `gpu1.health` or `host.health-rollup`. What a computer carries is what the
`statechart` puts below it, as `gpu1: {parent: host}`. A health is caused, and causes none: an alarm that waits for one gives none.

<!-- keys platform.AlarmLog -->

| Key | Holds |
|---|---|
| `in` | the name of a log of [`event-log`](capabilities.md#event-log), in the set of each controller that has one of the name |
| `entry` | the entry of the log that tells that the alarm stands |
| `clear` | the entry that tells that it is over |
| `standing` | `true` to have the log tell of it again as the controller comes up while it stands, as firmware does that looks at its sensors afresh. The node's own start appends nothing |

The words are the controller's own, so they are in its set, and the alarm only names them: a set, or a level of firmware, that has
no such log or entry says nothing. A log or an entry that no set of the tree has is refused by `roost check`. An entry may take
from the alarm what [its placeholders](#what-an-entry-is-written-from) name.

With neither `entry` nor `clear` a message of DMTF stands in for the words of a firmware that nobody recorded, and
a node's status lists the alarm as `provisional`. It is that of the limit, `SensorEvent`, where the signal's `kind` has a unit, and
else that of the health that the alarm gives, `ResourceEvent`. One that has neither is refused.

A limit is not over where its signal has no reading any more: the health goes back, and no log says so.

<!-- keys platform.AlarmSet -->

| Key | Holds |
|---|---|
| `at` | the place, `<path>#<pointer>`, the path with a slash at its end or without, as in a stated row, with the holes of `when` by their names and no selector |
| `to` | the value: a text, a number, `true` or `false`, of the type of the captured one; of any type where that is `null` |

The capture has a value of the type at the place, and no stated row binds it. `roost check` does not hold an alarm to that, as it
models no node: `tyto roost check` does, and refuses another. A place that the
capture has not is no error, as another capture of the platform may have it; one that none has is probably misspelt, and both
checks have a notice of it, `roost check` only of a tree with no sanitized capture, as it reads none. Of several alarms that stand and set one place, the one
that has stood for the shortest time does, and of those the last by name. As the alarm ends the place shows what was captured.

**A limit is the alarm that a sensor declares.** It is always on, also at a node that runs with all alarms off, and has no entry
under `alarms`: `alarms` is what is told beyond it. The health of the sensor, `l:<signal>` in a stated row, and the state of its
IPMI record come of the limit alone, and so do `turnsOff` and `past()`, which are what the hardware does, whoever is told. A sensor
with no limit shows no health of its own.

#### What an entry is written from

An entry of an event log that an alarm names may have placeholders in its `message`, `messageArgs` and `origin`: `{i}` or `{port}` for
what a hole of `when` stood for, `{value}` for what the key held, which for a limit is the reading, and `{limit}` for the number of
the limit. `{value:6}` writes six decimals. An entry with a placeholder is for alarms alone: no event of the controller's and no
operator's act appends it.

#### Curves

A `table` is a curve through points, such as the one by which a controller drives its fans. At the first number of
a point it is the second, between two points it is on the line from one to the other, and before the first and after the last it is
flat. It has from 2 to 20 points of plain numbers, whose first numbers rise and whose second never fall. It is written, and read by
others, in the decimals of its second numbers: `0.30` gives steps of a hundredth. What it goes by, `x`, may be any expression, such
as the hottest of several sensors, `max(gpu1.temp0, gpu2.temp0)`.

- **Without a reading a table is at its last point, its most**, so that a fan whose sensor is lost turns faster and never slower.
  A part that is out or has no power has no readings, and a `max`, a `sum` or any other signal that reads one has none either: of
  eight sensors, one that is lost is enough. A table is the only thing that makes up for it, so let a fan's speed go by a
  temperature through a table alone. A speed that has no reading stays as it was. `past` does not do by itself, since a signal
  with no reading is past no limit: `max(table(...), past(...))` does.
- **A `min` is the least of those of its arguments that have a reading**, and has none only where they all have none. That suits a
  cap: of two, the one that is left still holds. A part that slows down when it is hot, and also obeys whoever caps the server, has
  `min(chassis.gpu-cap, past(gpu1.temp0.upper-critical, 400, 700))`, where `chassis.gpu-cap` is an `input`. A sensor that is lost
  is past no limit, so it slows no part down.
- **`hysteresis(x, h)` waits before it falls.** It is `x` once that is above what the signal itself last read, or below it by more
  than `h`, and else stays as it is. A table that goes by it speeds the fans up at once, and slows them down when it is cooler by
  more than `h`. Without it, a table may come and go by its last decimal for ever. It is a whole
  `from`, so give it a signal of its own, which the table then reads. As a count, it takes no offset.
- **A step** is two points close together: `table(x, 59.9: 0.40, 60: 0.70)` for a sensor of one decimal. A step that waits is a
  [limit](#limits-1) with a hysteresis and `past`, or a step that goes by a `hysteresis`.

What this can and cannot say of a real controller, by what OpenBMC's two programs for fans say of themselves:

| | [phosphor-pid-control][pid] | [phosphor-fan-presence][fans] | here |
|---|---|---|---|
| the hottest of a group of sensors | yes | yes | `max` |
| the highest that several curves ask for | yes | yes | `max` of tables |
| a table of temperature and speed | up to 20 points, in steps | a map of values and targets | `table`, on lines, or a step as above |
| waits before it goes down | `negativeHysteresis` | `neg_hysteresis` | `hysteresis` |
| waits before it goes up | `positiveHysteresis` | `pos_hysteresis` | no: it goes up at once |
| a least speed | `minThermalOutput` | a floor | the first point, or `max(..., 0.30)` |
| a highest speed | a `stepwise` with `isCeiling` | `default_ceiling` | `min(..., 0.80)` |
| a sensor that is lost | a speed of its own, `failsafePercent` | a speed that an event sets | the last point, and no other |
| a lost sensor that does not matter | `missingIsAcceptable` | where no event acts on it | no |
| a loop that holds a temperature (PID) | yes | no | no |
| so much faster or slower every few seconds | by the PID's slew | yes, with a delay for each | no |
| speeds by altitude, by a mode or by the cards that are in | no | yes | `on` a power, no more |

[pid]: https://github.com/openbmc/phosphor-pid-control/blob/master/configure.md
[fans]: https://github.com/openbmc/phosphor-fan-presence/blob/master/docs/control/events.md

#### Physics

`physics` has the numbers by which a program works out what the machine draws, how that is shared by its supplies and feeds, what
air and coolant pass, and how warm its parts get. It says which signals go into that and which are told what comes out. roost works
out nothing: it checks names, units and ranges, and hands the numbers on. A tool that knows no physics leaves every signal as its
`from` says, and a machine without the block is as it ever was.

```yaml
power:
  sources: {feed-a: {external: true}, feed-b: {external: true}}
  graph: {feed-a: [psu1], feed-b: [psu2]}
signals:
  board.inlet: {from: 25, kind: temperature, input: true}
  board.warmth: {from: "hysteresis(gpu1.temp0, 2)", kind: temperature}
  board.fans: {from: "table(board.warmth, 30: 0.30, 60: 0.60, 75: 1.00)"}
  gpu1.load: {from: 0, input: true}
  gpu1.foul: {from: 1, input: true}
  gpu1.heat: {from: 40.0, kind: temperature}
  gpu1.temp0: {from: "noise(gpu1.heat, 0.5)", kind: temperature}
  gpu1.cap: {from: "past(gpu1.temp0.upper-critical, 400, 700)", kind: power}
limits:
  gpu-hot: {of: gpu1.temp0, from: invented, upper-critical: 90, hysteresis: 20}
physics:
  from: invented
  air:
    inlet: board.inlet
    streams:
      main: {full: 8, past: ["fan{1..4}", gpu1, "psu{1..2}"]}
  movers:
    "fan{1..4}": {turning: 40, speed: board.fans}
  parts:
    gpu1: {idle: 70, busy: 700, load: load, cap: cap, foul: foul, stores: 900, within: 0.02, passes: 40,
      tells: {temperature: heat}}
  supplies:
    "psu{1..2}": {rated: 1200, loss: [0.01, 0.01, 0.03], stores: 1000, passes: 20}
```

- **A block that names no signal** is allowed: the machine cannot tell what it draws or how warm it is. A program that
  simulates the machine alone, as tyto does, passes it over, and one that simulates what the machine stands in works all of it
  out. Such a block names no signal at all, under `tells` either. It needs no `inlet`, no `flow` and no `load` beside a `busy`,
  and may leave out `air`. With one signal named, all that is required is required, and what is left out is refused at its
  place. What the block comes to says which of the two it is.
- **Names.** A key of `parts`, `movers` and `supplies` is a component, or a [range](#layoutyaml) of them, as `gpu{1..8}`. A
  component is in one of the three at most.
- **Signals.** Where a part, a mover or a supply names a signal without a dot, it is that component's own: `load` of `gpu{1..8}` is
  `gpu1.load`, `gpu2.load` and so on. A name with a dot is a signal as `signals` has it.
- **What is read** may be any signal but a count and one in exponent form. A program holds a load, a speed and an `open` to 0 to 1,
  so a curve in percent is one that is always at 1. `roost check` prints a notice where a definition can leave that, or have a `cap`
  below `idle`; what is given to an `input` from outside it cannot know.
- **What is told** stands under `tells`, by the words below. Such a signal has a plain number as its `from`, which it reads until it is
  told, and by whose decimals it is shown. It is no input, as the machine itself tells it, and it is told one thing. Noise, a sum and a
  hold go on a signal that reads it, as `gpu1.temp0` above.
- **Limits have one place**, [`limits`](#limits-1). There is no temperature here at which something happens: a part is slowed by a
  `cap` whose signal asks for a limit with `past`. A sensor with a `within` reads less as soon as its part draws less: by 6 K above, as
  the GPU goes from 700 to 400 W. Give the limit a `hysteresis` of at least twice that, or it is over before the part is cooler, and
  passed again seconds later. The wider it is, the longer a hot part stays throttled: with the 20 of the test roost's `gpu-node`, and a clean sink, until
  its air is cooler.
- **`from`** is one of the words of [a layout](#layoutyaml), for all numbers of the block, by the weakest of them. A stream, a part, a
  mover or a supply may have a `from` of its own. `roost check` prints a notice of what is `invented`.
- **Nothing is written empty.** An empty text, list or mapping is refused, but for `behind: []`, which is a place that no mover has to
  itself.
- **A number left out** is the default below, which is nobody's: a program gets it marked as filled in, whatever `from` says. So a `0`
  that is stated is a claim, and one that is left out is none.

<!-- keys physics.Block physics.deviceForm -->

| Key | Holds |
|---|---|
| `from` | where the numbers come from; required |
| `after` | a link to that; optional |
| `air` | the air; required, for its `inlet`, unless the block names no signal |
| `coolant` | the circuits of a coolant, by names of their own |
| `parts` | what draws power, by component; at least one |
| `movers` | the fans and pumps, by component |
| `supplies` | the power supplies, by component. With none the machine draws from one feed without loss |
| `feeds` | the feeds that the supplies hang on, by the id of `power.sources`; optional |
| `tells` | the signals that are told `draw`, W, all that the machine draws; `exhaust`, W, the heat that leaves with its air; `shed`, W, the heat that goes into the air around it by any other way; `speed`, its free flow of air as a part of the full one |

<!-- keys physics.airForm -->

| Key | Unit | Holds |
|---|---|---|
| `inlet` | C | the signal of the air that comes in; required where the block names a signal |
| `sensor` | C | the input that a room tells what a sensor at the inlet sees, which may be warmer than what the parts breathe |
| `flow` | m3/min | the input that a room tells the flow that passes. Until it is given one, and without it, the fans say |
| `streams` | | the streams, side by side, by name |
| `line` | 1 | how straight the flow falls with the pressure against it, 0 to 0.95: 0 is a square root. Left out it is 0.6 |
| `stops` | Pa | the pressure against the machine that stops its air at full speed, for a room. Left out, a room can only take the free flow |
| `inletLimit` | C | the inlet above which a run says so, and nothing else follows from it; of a [device](#devices-devicesyaml) or a machine that names no signal |
| `intake` | | the passage from the cold side alone, where some of the air comes in by the lid; left out, all of it comes from there |
| `misreads` | 1 | how far the sensor at the inlet is wrong once the pressure stops the intake, as a part of the way to the temperature of the hot side; 0 |

<!-- keys physics.intakeForm -->

| Key | Unit | Holds |
|---|---|---|
| `full` | m3/min | the flow at full speed with no pressure; required |
| `stops` | Pa | the pressure that stops it; required |

A stream has the name of one in `layout.yaml`, and then need not say what it is past.

<!-- keys physics.streamForm -->

| Key | Unit | Holds |
|---|---|---|
| `from` | | as that of the block |
| `full` | m3/min; l/min of a coolant | what passes with all its movers at full speed and no pressure from outside; required, from 0.05 to 6e7 m3/min, or at least 1 W/K |
| `past` | | the stages from the inlet to the outlet, each a name, a range or a list of parts, supplies and movers side by side. Left out it is that of the layout's stream, with its fans or pumps before all else |
| `exponent` | 1 | that of the flow in what a body passes to the stream, 0 to 1, which is not that of its whole resistance. Left out it is 0.33 for air and 0 for a coolant |
| `walls` | 1 | how far a place lives by the movers it is `behind`: 0, not more than any other, to 1, by them alone; 0 |
| `chassis` | 1 | the part of its movers' pressure that the rest of the stream takes, 0 to 1; 0 |
| `hole` | 1 | what flows back through the place of a mover that is out, as a part of what one gives; 0 |
| `mixes` | 1 | how far what passes the bodies and what passes beside them mix before the next stage, 0 for a duct to 1; 0 |
| `tells` | | the signals that are told `flow`, in the unit of `full`, and `outlet`, C |

<!-- keys physics.coolantForm -->

| Key | Unit | Holds |
|---|---|---|
| `full`, `from`, `past`, `exponent`, `walls`, `chassis`, `hole`, `mixes` | | as those of a stream of air |
| `capacity` | J/(m3 K) | what a volume takes to warm by a degree: 4.17e6 for water, 4.05e6 with a quarter of propylene glycol; required |
| `inlet` | C | the signal of the coolant that comes in; required where the block names a signal |
| `flow` | l/min | the input of the flow that passes. Until it is given one, the pumps of the circuit say. Where the block names a signal, a circuit with no pump has to have it, and starts at its `from` |
| `passes` | l/min | what passes at a drop of 1 kPa while it is open, by which a loop shares its flow; 0 |
| `open` | 1 | the signal of how far it is open, 0 to 1; left out it is all open |
| `tells` | | as for air, and `heat`, W, into the coolant, and `passes`, in the unit of that key |

<!-- keys physics.partForm -->

| Key | Unit | Holds |
|---|---|---|
| `from` | | as that of the block |
| `idle` | W | the draw without a load; 0 |
| `busy` | W | the draw at a load of 1; left out it is `idle`. It goes with `load` |
| `load` | 1 | the signal of the load, 0 to 1; with a `busy`, in a block that names a signal |
| `ready` | W | the draw without a load while `job` holds, from `idle` to `busy` |
| `job` | | the signal that is not 0 while work is set up on the part. It goes with `ready` |
| `draw` | W | the signal of all that the part draws, in place of the five above, `lowest` and `clockExponent` |
| `cap` | W | the signal of the most that the part may draw |
| `lowest` | W | what no cap takes a part below while it works; 0 |
| `clockExponent` | 1 | that of the clock in what a load draws, 1 to 3, for the clock that is told; 2 |
| `leaks` | W/K | what the part draws more for each degree; 0 |
| `leaksFrom` | C | the temperature at which it leaks nothing. It goes with `leaks` |
| `limit` | C | the reading of its sensor above which a run says so, and nothing else follows from it; of a [device](#devices-devicesyaml) or a machine that names no signal |
| `while` | | the `power` region that has to be on for the part to draw, as `host.power`; left out, the part has power as the machine says |
| `stores` | J/K | the heat that the part and its sink take to warm by a degree; required beside any of the next three. With none of the four the heat goes into the air at once |
| `within` | K/W | from the sensor to the body of the part, at any flow; 0 |
| `passes` | W/K | what the body passes to its stream at the full flow of its place; required in a stream, and refused in none |
| `foul` | 1 | the signal of how fouled the part's sink or plate is, as by dust, or how badly it sits: it multiplies `within` and divides `passes`, one of which it stands beside. 1 is clean, and what is below 1 is taken for that; left out it is always clean. `toAir` stays as it is |
| `toAir` | W/K | what the body gives to the air around the machine at any flow, the second path of a part on a cold plate; 0. A part with neither this nor a flow warms for ever |
| `share` | 1 | the part of its stream that comes to the place; left out, a stage shares all of the stream evenly. All places of a stage have one, or none |
| `die` | J/K | the heat that the die and its package take to warm by a degree, 0.01 to 1e6: they stand `within` of the body away from it, and the sensor reads them. It goes with `stores` and a `within` above 0. Left out, the sensor is warmer than the body at once by what the draw does over `within` |
| `behind` | | the movers whose flow comes to the place first. Left out, where the stream has `walls`, they are those that the boxes of the layout put before or after it |
| `tells` | | the signals that are told `temperature`, C, where the part's sensor is; `inlet`, C, of what comes to it; `power`, W; `clock`, 0 to 1 |

<!-- keys physics.moverForm -->

| Key | Unit | Holds |
|---|---|---|
| `from` | | as that of the block |
| `turning` | W | what it draws at full speed beyond `still`, by the cube of the speed; required |
| `still` | W | what it draws at any speed; 0 |
| `speed` | 1 | the signal of its speed, 0 to 1, which is no duty; left out, its `curve` sets it |
| `curve` | | the speed by temperatures, [below](#the-curve-of-a-mover); not beside `speed` |
| `rotation` | 1/min | its full speed; required where that is told |
| `while` | | as that of a part |
| `in` | | the supply that it is in: it stands while that has failed or has no feed, and turns on if a limit took that off. One supply for all that the key stands for, or a range with one for each, in their order |
| `tells` | | the signals that are told `rotation`, 1/min, and `power`, W |

#### The curve of a mover

A mover with no `speed` turns as fast as the temperatures ask. Each line of its curve wants a speed, straight from point to
point and flat outside them, and the fan takes the most of them.

```yaml
movers:
  "fan{1..4}":
    turning: 24
    curve:
      inlet: [[23, 0.2], [41, 0.7]]
      parts: [[50, 0.2], [85, 1]]
      of: ["gpu{1..4}"]
      rises: 0.02
      falls: 0.005
```

<!-- keys physics.curveForm -->

| Key | Unit | Holds |
|---|---|---|
| `inlet` | C, 1 | points of a temperature and a speed, by what the sensor at the inlet shows. 1 to 16, temperatures from -40 to 150 and rising, speeds from 0.05 to 1 and not falling |
| `parts` | C, 1 | the same, by the sensor of each part of `of`. A curve has `inlet`, `parts` or both. Not of a device none of whose parts has a body |
| `of` | | 1 to 64 parts of the block that have `stores`, each once, by name or range; with `parts`. Left out it is all with a body |
| `rises` | 1/s | how much of full speed it may speed up in a second, 1e-4 to 10; 0.02 |
| `falls` | 1/s | how much it may slow down in a second, 1e-4 to 10; 0.005 |

The curves of a block that follow parts have to be one and the same.

A mover that states neither `speed` nor `curve` has a default curve, and is marked as filled in: 0.2 of full speed up to
23 C at the inlet, straight to 0.7 at 41 C. A fan in the air of the machine, but not one `in` a supply, also follows each
part with a body, by a line that who simulates it draws from the part's `limit`. A pump, a mover in a coolant, has no default
curve and turns at full speed. The default line, 0.2 of full speed at 23 C to 0.7 at 41, and the default `rises` and `falls`
are invented.

<!-- keys physics.supplyForm -->

| Key | Unit | Holds |
|---|---|---|
| `from` | | as that of the block |
| `rated` | W | what it can give; required |
| `loss` | 1 | what it loses as a part of its rating: a list of three numbers, for `a + b x + c x^2` at the part `x` of the rating; this or `efficiency` |
| `efficiency` | 1 | in place of `loss`, three or more points of a load, as a part of the rating, and the efficiency there, rising: `[[0.2, 0.94], [0.5, 0.96], [1, 0.94]]` |
| `stores`, `within`, `passes`, `toAir`, `share`, `behind` | | as those of a part, for the heat of what is lost |
| `limits` | | pairs of a load, as a part of `rated`, and seconds from 0.01 to 86400: it goes off once its mean load over so many seconds is above that. Left out, it never does |
| `retries` | | how often it comes on again by itself, -1 for always; 0, and so it stays off. It goes with `limits`, as do the next two |
| `retryAfter` | s | how long it is off before that, 0.1 or more; required with a `retries` that is not 0 |
| `forgets` | s | the time on without a break after which its retries are counted anew; 0, never |
| `holdUp` | s | how long it goes on without its feed at all that it can give, and longer with less, 0 to 60; 0 |
| `cord` | | the cord that it is on, from 1; 1. Of a [device](#devices-devicesyaml) alone, as `power.graph` says it of a machine |
| `tells` | | the signals that are told `temperature` and `inlet`, C; `draw` and `given`, W; `load`, what it gives as a part of `rated` |

<!-- keys physics.feedForm -->

| Key | Unit | Holds |
|---|---|---|
| `share` | 1 | the part of the draw that hangs on the feed while all supplies work. All feeds have one, 1 together, or none, and then they share by the ratings |
| `tells` | | the signal that is told `draw`, W |

Which feed a supply hangs on is said by `power.graph`, and has to be one that is `external`, reached through other parts or not.

Of `forgets`, `holdUp` and `retries`, one that is left out is marked as filled in where the supply has `limits`.

A part that a coolant passes stands in that alone, also where the air of the layout passes it: what it gives to the air is its `toAir`.
Where the layout has streams of a fluid, what `past` says is held to them: a part, a supply or a mover in one stream here and in
another or none there is refused. A stream of the layout with a `cooledBy` goes round within the machine and is not looked at, nor is
the order of the stages. `roost check` prints a notice of what the layout's streams pass and the block has no numbers for.

The block is refused, too, for a number out of range, `busy` below `idle`, a loss that gives power back, a part that leaks so much
more as it warms that nothing can hold it, more of a stream shared out than there is, and air or a coolant that nothing moves in a block that names a signal. It is
also refused for an `in` that names no supply, or a range of another count than that of its key, for what only a
[device](#devices-devicesyaml) has (`cord`, and in a machine that names a signal `limit` and `inletLimit`: it has its limits in
[`limits`](#limits-1) and its cords in `power.graph`), and for a number of a supply's protection beside no `limits`. A program that works by
the numbers may refuse more: a curve that does not fit the points of an `efficiency`, and a leak that only the flow it works out
cannot hold.

#### What a hardware file is refused for

A hardware file is refused for a firmware with no rule, a board that is not a component, a controller the wiring does not
name, wiring for a controller the topology does not list, a wiring pattern that is not one or matches nothing, power wired
to something that is not a computer, a flash two controllers write, a power graph from an undeclared source, to a
non-component or from a component back to itself, a link of a part that is not a component or of a width out of range, a
fault key naming an outcome or event that is none, a signal of nothing the model holds, a statechart parent out of order, in
a cycle or with no chart of its own, a choice of a value given twice or of a reset that is none or never reaches its part, a
computer that runs while a choice has a value it does not take, or by what waits of a choice or its own halt, a computer
whose chart has no `power` region, an install of a computer that shows no boot progress, of a part that no controller of its
own writes, or in a state that its boot has, an enclosure that names what the file does not have, and a bundle version for
no component's firmware.

Each expression, a signal's `from`, a constraint's `when` and `require` and a chart's guards, is read as the file loads. One
that does not parse, or names what the file does not have, is refused at its own place, as in
`line 25: /signals/accel1.temp0/from: an unknown function`, by `roost check` and by every program that loads the tree.

### `states.yaml`

`kind: States`. Optional. The named states a capture of the tree may show, which an operator at the chassis knows and a
capture cannot: a fan failed, a supply pulled. `entries` is a map keyed by the state's id, at most 64 of lower-case words
joined by hyphens, at most 64 characters. A tree that declares a state no capture names is refused, and so is a capture
that names one the tree does not declare.

<!-- keys platform.States -->

| Key | Holds |
|---|---|
| `entries` | the states |

<!-- keys platform.State -->

| Key | Holds |
|---|---|
| `what` | what the state is |

### `images.yaml`

`kind: Images`. Optional. What the firmware images pushed to a controller with the `firmware-update` capability are, by
the SHA-256 digest of their bytes: at most 64 images. An image sets the versions of the firmware it holds, or is refused.
A digest is 64 lower-case hex digits, given once, with a `size` or without. No image is stored; the digest alone names it.

Some images are configured by a text of the site's own, joined to their end (`cat image config > new`), so that the digest of
the whole differs from site to site. An entry with a `size` is of the image before that: its digest is of the first `size`
bytes, and nothing at all or anything may follow them, up to the set's `maxImage`, or that of its `fetch` for an image
that is fetched. An image shorter than `size` is not the entry's. Where several entries name one image, the entry with
no `size` that has the digest of the whole wins, then the one of the largest `size`.

<!-- keys platform.Images -->

| Key | Holds |
|---|---|
| `images` | the images |

<!-- keys platform.ImageEntry -->

| Key | Holds |
|---|---|
| `sha256` | the digest of the image, as `sha256sum` prints it, before anything is joined to it |
| `size` | the bytes of the image that the digest is of, 1 to 4294967296 (4 GiB), where anything may follow them; where not given, the digest is of all of them |
| `sets` | the version each firmware key the image sets, as `<kind>[/<class>].<firmware>`, each naming firmware some component has |
| `refuse` | instead of `sets`, the name of a refusal the controller sets state in their `firmware-update` `refusals`; exactly one of the two |

An operator can state an image too, with the `update-expect` act, and what it states wins over this file. Its
digest is always of the whole image as sent, with what is joined to it. The `update-refuse` act arms one of the set's
`refusals` for the next updates, whatever their image is.

A set's `firmware-update` may state a `lock`, the vendor's refusals while an update verifies or applies:
`manager-reset` refuses the controller's own Manager reset action and `writes` every other write but the update's own,
each in the `busy` form, which must answer `now`. `writes` locks only the controller's own writes, not those it relays to
another, and sessions and accounts are never locked. Without `lock` nothing is refused, as the standard has it; an empty
or null list, an item twice, an unknown item or a `lock` without `phases` is refused. `requires`, `targetFirmware` and
`phases.activate.resets` are refused empty or null too: leave out what has nothing in it.

It may also state, with `phases`, when the task of an update is `Completed`, as `task.completes`: `activated`, which is so
where nothing is stated, once the reset that realises the image has come, or `applied`, as soon as the image is applied.
`applied` is there for the update clients that wait for the task before they reset anything; it says what they expect, and
not what every BMC does.

With `phases.activate.resets` the controller makes the reset by itself, as many BMCs restart after an update of their own:
`controller-reset` for an image that its own reset realises, `host-reset` or `dc-cycle` for one of the computer it powers.
Without it an applied image waits for a client or the operator. `phases.activate.state` is the `TaskState` that the task
shows while it waits, `Running` where nothing is stated.

What a message of a task says, its `Message` and `MessageArgs`, comes from the message registry the capture holds, for a
`Base` message else from the DMTF's own, and from `task.messages`, which gives by the message's id a `message`, a
`messageArgs`, or both: a text of its own, or the arguments that the registry's text has places for. An id that no phase or
refusal of the set shows is refused, and so is a text with a place that no argument fills. A task leaves out what is not
known. [capabilities.md](capabilities.md#firmware-update) gives the keys.

### `placement.yaml`

`kind: Placement`. Optional. What the machine shows of where it stands and not of what it is: its slot, its tray's index,
its rack. A capture shows where one unit stood, so a start gives the node a value for each of these that it is to show
instead. `entries` is a map keyed by the place's id, a name; at most 16.

<!-- keys platform.Placement -->

| Key | Holds |
|---|---|
| `entries` | the places |

<!-- keys platform.Place -->

| Key | Holds |
|---|---|
| `type` | `integer` or `string`, as JSON holds it at each of `at` |
| `min`, `max` | the least and the greatest integer, or the fewest and the most characters of a string, from 1 to 256; both are required |
| `at` | every place that shows it, each `<path>#<pointer>`, 1 to 64; none is an `@odata` annotation, or given twice in the file |

```yaml
apiVersion: roost/v1
kind: Placement
entries:
  slot:
    type: integer
    min: 1
    max: 27
    at:
      - /redfish/v1/Chassis/Tray#/Location/PartLocation/LocationOrdinalValue
      - /redfish/v1/Systems/Tray/Processors/GPU_0#/Oem/Vendor/Slot
```

Every place named must be there in each capture of the tree, with a value of the type, and all those of one id must hold
one value, which is what a start that gives none shows. A start gives an integer in the range, or a string of printable
ASCII of a length in it and with no comma, since a comma parts one place from the next. The captured value is held to the
type alone, so a rack captured as `Row 3, rack 2` is shown as it is, and no start can give it. A place under a controller
that did not answer in a capture is let go in that one. A slot and an index are two ids, even where one is the other less
one. A text over IPMI, as a FRU field, follows by naming one of a string's places as its source; an integer is no text and
cannot be one.

### `layout.yaml`

`kind: Layout`. Optional. Where the parts of the machine are, and what its air and its coolant pass in which order. A rack names
the platform and so has the machine once for all of them; [racks](#racks-racksyaml) and [halls](#halls-hallsyaml) are files of
their own. [The guide](../guides/layouts.md) writes one of each. No key holds watts or a flow, and none says how a thing looks.

```yaml
apiVersion: roost/v1
kind: Layout
from: invented
size: [440, 43, 760]
parts:
  "fan{1..4}": {at: [20, 2, 60], size: [40, 40, 30], step: [110, 0, 0]}
  "cpu{1..2}": {at: [60, 5, 200], size: [90, 30, 90], step: [220, 0, 0]}
  "gpu{1..4}": {at: [60, 5, 340], size: [90, 30, 100], step: [220, 0, 120], grid: [2, 1, 2]}
  "nic{1..2}": {at: [60, 5, 590], size: [90, 30, 160], step: [220, 0, 0]}
air:
  main: {fans: ["fan{1..4}"], past: ["cpu{1..2}", "gpu{1..4}", "nic{1..2}"]}
liquid:
  left: {past: [cpu1, gpu1, gpu3]}
  right: {past: [cpu2, gpu2, gpu4]}
```

These hold for a layout, a rack and a hall alike:

- **Lengths** are millimetres, with a fraction where needed, at most 1 km.
- **One frame at every level.** Stand in front of the thing and look at it: x goes right, y up, and z away from you to the rear. All
  begin at its lower left front corner. `at` is that corner of what is placed too, and `size` its width, height and depth. A hall is
  seen from its south side, so there x is east and z north; `south` is a word of the plan, not of the compass.
- **A range** names many at once: `gpu{1..8}`, `row-{1,3}`, `n{1..3,7}`. One text has one range at most, of whole numbers that are not
  padded and never run backwards. `step` is the way from one to the next, and the one number that may be below zero.
- **`from`** says where the numbers come from, by the weakest of them: `measured`, `data-sheet`, `published`, `fitted`,
  `read-off-a-figure` or `invented`. `fitted` is a number that was worked out so that a model agrees with what was published or
  seen. It is required.

<!-- keys layoutfile.layoutForm -->

| Key | Holds |
|---|---|
| `from` | where the numbers come from |
| `after` | a link to that; optional |
| `size` | the width, the height and the depth of the machine; required |
| `parts` | the boxes of the parts, by the name of a component of `hardware.yaml`; without it no part has a place |
| `airflow` | the way of all its air: `front-to-rear`, which it is by default, or `rear-to-front` |
| `air` | the streams of air, by names of their own; without it their order is not known |
| `liquid` | the streams of a coolant, likewise; without it nothing is known of one, which is not to say that there is none |

<!-- keys layoutfile.partForm -->

| Key | Holds |
|---|---|
| `at` | the corner of the first; required |
| `size` | the size of each; required |
| `step` | for a range alone, and required there: the way from one to the next, along each axis |
| `grid` | how many stand along x, y and z, where `step` has more than one axis: names go along x first, then y, then z |

Streams run side by side, and each begins at the inlet of the machine.

<!-- keys layoutfile.airForm -->

| Key | Holds |
|---|---|
| `past` | the stages in the order of the stream, each a part, a range or a list of them; the parts of a stage share one inlet, and what leaves them mixes before the next |
| `fans` | the parts that move it, where these are known; a power supply with a fan of its own is in `past` too |
| `cooledBy` | the exchanger that takes its heat, so that the stream goes round in the machine; it is in `past` of the one that carries the heat away |

<!-- keys layoutfile.liquidForm -->

| Key | Holds |
|---|---|
| `past` | as for air |
| `pumps` | the parts that move it, where these are known; with none it is moved from outside |
| `cooledBy` | as for air; a unit that sends a coolant round a rack has it on that stream, and its exchanger in `past` of the other |

A part with no place of its own is where the part is that carries it, its `board`, and a component of the kind `chassis` is the whole
machine. That is no place for what only such a component carries, unless the file gives it a box. `roost check` prints a notice of the
parts of a layout that then have none.

A layout is refused for:

- a name that `hardware.yaml` does not have, in `parts` or in a stream, or one that is placed twice;
- a part that is not inside of the machine, or two that overlap, unless one carries the other;
- a range with no `step`, a `step` along more than one axis with no `grid`, or a `grid` that holds another number than the names;
- a part that two streams of one fluid pass, or one passes twice;
- a stream that is past nothing and cooled by nothing, or past what cools it;
- stages of air against the places of their parts: the mean depth of each has to be further along than that of the one before. The
  way of a coolant is held to no place, as pipes go where they like.

### `divergences.yaml`

`kind: Divergences`. Optional. The register of the platform's stated differences from the hardware. A tree whose
register lists one offers the need `divergences`. `entries` is a map keyed by the difference's id, a name.

<!-- keys platform.Divergences -->

| Key | Holds |
|---|---|
| `entries` | the differences |

<!-- keys platform.Divergence -->

| Key | Holds |
|---|---|
| `path` | the path it is at |
| `what` | what differs |
| `from` | where the statement came from: `capture`, `manual`, `emulated` or `provisional`, as for a profile value |

### Controller sets: `controllers/<controller>/<level>.yaml`

`kind: ControllerSet`. A set is one controller's data at one firmware level, in one file. Its id is
`<controller>/<level>` and its file is `controllers/<controller>/<level>.yaml`. For each bundle, the tree selects each
controller's set at the bundle's level. A directory of a controller the topology does not list is refused.

A set takes its templates from exactly one source:

- `captures`: its own captures, 1 to 16, each by reference to a roost machine or to a sanitized capture of the roost, the
  first the primary. Only an exposed controller's set holds them.
- `capturedIn`: the set of the exposed controller that joins it, whose capture it was seen in. Only a joined
  controller's set uses it, and its level must agree with the level the capture records for it.
- `templatesFrom`: a stand-in, another set of the same controller that has templates of its own.

<!-- keys platform.ControllerSet -->

| Key | Holds |
|---|---|
| `key` | the set's key: given on a set of an exposed controller whose family has an `image` key rule, and only there |
| `captures` | the captures this set's own are, 1 to 16: each a roost machine's, or a sanitized capture of the roost; the first is the primary |
| `capturedIn` | a set id |
| `templatesFrom` | a set id |
| `capabilities` | the capabilities the set switches on, each by name with its parameters; none when left out. [capabilities.md](capabilities.md) lists each with its parameters |
| `ipmi` | says that the controller serves IPMI over LAN, and how it is set up; `{}` takes the defaults, and none when left out. Only a set of an exposed controller may state it |
| `stated` | hand-written binding rows, below; none when left out |

The key names the BMC image a capture of the set was taken from, by the parts the family's image pattern cuts: the
`line` and the `channel` where the pattern names them, and always the `version`. Only a set of an exposed controller
whose family has an `image` key rule has one, and there it is required: a set of that controller with no key is
refused, and so is a key on a set whose controller is seen only through a join or whose family has no image rule, since
nothing reads it. A start is refused unless the image its capture shows has exactly the parts the key gives.

<!-- keys platform.Key -->

| Key | Holds |
|---|---|
| `image` | the image's name, in parts |

<!-- keys platform.Image -->

| Key | Holds |
|---|---|
| `line` | the image's line, where the family's pattern names one |
| `channel` | its build channel, where the pattern names one |
| `version` | its version |

<!-- keys platform.Capture -->

| Key | Holds |
|---|---|
| `machine` | a machine of the roost whose `platform` is this tree |
| `sanitized` | the name of a sanitized capture of the roost, `captures/sanitized/<name>`; one of `machine` and this |
| `on` | the machine's switches turned on when it was captured, with `machine` alone; at most 64, none twice |
| `levels` | the level of each controller it joins, as the capture shows it; at most 64 |
| `hostPower` | `off` where a sanitized capture shows the host off; left out, the host is on. Not on a `machine` |
| `states` | the named states the capture shows, each declared in the tree's `states.yaml`; at most 8, none twice |
| `unit` | an opaque label of the unit the capture was taken from: lower-case letters, digits and hyphens, at most 32; a `capture.json` that records a unit must agree |
| `defects` | the answers the capture holds that strict JSON refuses, each a defect; at most 64, no path twice |

<!-- keys platform.Defect -->

| Key | Holds |
|---|---|
| `path` | a path a machine may hold, with one query at most, which names one answer there; no fragment |
| `breaks` | how its answers break: `duplicate-name` or `invalid-text`, as below |

`duplicate-name` is a name given twice in an object; `invalid-text` is a string with bytes that are not UTF-8, or an
escaped lone surrogate. The service root is never a defect: its links are read, so a capture whose root strict JSON
refuses is refused, declared or not.

The first capture is the primary, which a start that names no capture serves, and which the run's validity and a
scenario start use. The others are listed for a start that names one of them: it is served as that entry, at its levels
and with its defects. No two captures of a set are the same capture (the same machine with the same switches, or the
same sanitized capture), and none shows the conditions of another: its levels, host power, states as a set, and unit are
not all equal. A machine and a sanitized capture are not held to that: a machine made of a capture is listed beside it,
so that compare holds the tree to the capture and scenarios start the machine. A capture a set does not list is held to
the primary's levels. A `capture.json` that records states must record exactly the entry's `states`; one that records a
unit and an entry that names one must agree on it.

A sanitized capture shows the host off where every stated row of the platform whose source is `host.power` reads `Off`
in it, or the row's own word for `off` where its `words` give one. A row with a hole, such as `{sys*}`, is read at every
place that it binds in the capture. Tags hold both ways: one that shows the host off, the primary included, carries
`hostPower: off`, and one that does not, carries no `hostPower`; serve and `tyto roost check` refuse either kind of
mismatch. A tree that binds no `host.power` shows nothing of its host's power, so none of its captures may be tagged
off. A machine's power is what its file says: `hostPower` is refused on a `machine`, and a machine's capture is not held
to its power.

A sanitized capture's name is an id: at most 128 of letters, digits, dot, underscore and hyphen, so a capture named by
its label and time needs no colon. It is opened through the roost a directory at a time, and a symlink at any step, a
name that is no directory and a capture that carries the marker are refused.

A declaration covers every answer the capture holds at its path, bare or with a query, such as each page of a paged
collection: each is strict, or breaks the way declared. An answer that breaks is kept as captured and answered as it
was; no member of it is read as JSON, so nothing binds from it, a query on it answers as one on a body that is not JSON,
and a replica serves its identities as captured. An answer at another path that breaks, such as a parent's expand that
inlines a broken member, needs a declaration of its own, whose path carries that answer's query. Each declaration is
listed in the run's validity as `captured defect`, under the controller that answers its path.

A declaration that does not hold refuses the capture: a path the capture holds no answer at, answers that are all strict,
or one broken another way. So does an answer that is broken and undeclared. A stated row at a declared path refuses the
capture, since nothing binds there. A replayed directory and a capture named another way take no declarations.

`roost check` holds every listed capture to the roost, the primary and the others alike, where `serve` imports only the
one it serves: the machine exists, is of this tree and has the switches; every machine of the tree is named by some
set's capture; every state the tree declares is named by a capture; and each capture shows levels some bundle of the tree
that takes its templates from the set is at. In a tree of several exposed controllers the exposing one is the first by
id: the captures the other exposed controllers' sets list are held to the roost, but are neither held to a bundle's
levels nor admitted, since no start serves them. A `capture/` or `import/` directory among the sets is refused, as
is any other entry outside the layout: a capture lives in a roost machine or in the roost's sanitized captures.

The capabilities a set names are the ones its controller runs; each takes the parameters
[capabilities.md](capabilities.md) gives it, and one named with a null value is refused.

Some systems take a boot order at a settings resource of theirs too, as a change that waits for the next POST, beside
the write of the system itself that acts at once. The `boot-order` capability's `settings` names that resource,
and the system's own write stays, unless `livePatch: refuse` has the settings resource alone take the order. The boot
override may be written at such a resource too, by the same two keys of `boot-override`; it waits for no POST there, as
the next boot takes it in any case.

A `machine-acts` form acts on the computer of the system that its path is at or under. A path outside every system names its
`computer`, which is the one the controller's wiring gives as its `power`: so a shelf that shows no system, and whose
hardware states a computer for what it switches, takes the resets of its chassis, and a tray's chassis a reset of its
auxiliary power, as an `ac-cycle`. No reset acts on a part alone, so a form names no part, and hardware with no computer has
nothing that a form switches. A form with neither `pointer` nor `value` is a POST that holds nothing.

The stated rows are binding rows written by hand: each binds a captured value to the machine's state. A stated row wins
over a generated row at the same place. A start whose capture holds no answer of the set's controller (a dark relayed
controller) skips the rows, and its run's validity lists them as `stated rows skipped`, under that controller, so one
tree serves captures where the controller answered and ones where it was dark. Where the capture holds a resource the
rows name, answered as another controller's, the rows are not skipped and the start is refused.

<!-- keys platform.StatedRow -->

| Key | Holds |
|---|---|
| `at` | the place: `<path>#<pointer>`; each row at a place no other row takes |
| `source` | what it shows: [a key of the machine](keys.md), such as `host.power`, `q:<signal>` or [the identity of a part](#the-identity-of-a-part), `q:<part>.serial`; a part's presence, `c:<part>`, or the health that [the limits](#limits-1) of a signal give its sensor, `l:<signal>`, which are no keys |
| `transform` | `floor`, or nothing |
| `form` | how it writes the value: `as-captured`, `shortest` or `int-string`; none follows the surface's number form |
| `shared` | true: its name may stand at the places of several quantities, which then share it |
| `words` | what it shows for words of the machine, by the word, as `{off: Paused}` of a computer's power; a word left out is shown as in any row. Only a source with a list of words has any: a power, a health, whether a boot request is enabled, or a choice's `active` or `pending`, whose words are its values, as `{"true": Enabled, "false": Disabled}`. Two words that would show one text are refused |
| `while` | a guard, in the form of a chart's, as `mirror(card.key.active) == true`: while it does not hold, the row shows `else`, whatever its source holds. So a row can show that a choice is in effect only beside another |
| `else` | what it shows then: one of the texts it shows for a word of its source. A capture that shows it is read as that word |

A place may stand for several. `{i}` in a segment of its path or its pointer is a hole for a number, and `{name*}` one for
whatever text is there, [as in a key](#holes-in-a-key) but with any character, and `{i:Name="CPU1 Temp"}` as a whole segment of
the pointer is the index of the array member whose `Name` is that text. A hole's name is a lower-case letter and up to 15 more
lower-case letters or digits, a segment has at most one hole and a place at most eight. The source may use the holes of its
place by their names, as `q:cpu{i}.temp`. A place or a source out of this form, one longer than 1 KiB, and a source without
holes that is no key, are refused as the tree is read, since no node could start from them.

#### The identity of a part

What a part is known by has [names that are kept for it](keys.md#the-numbers-of-a-part): `q:<part>.serial`, `.part-number`,
`.uuid`, `.guid`, `.mac.<port>` and `.guid.<port>`. `<part>` is a component of `hardware.yaml`, and none of them is a signal
there.

```yaml
stated:
  - {at: "/redfish/v1/Chassis/1/NetworkAdapters/Nic1#/SerialNumber", source: "q:nic1.serial"}
  - {at: "/redfish/v1/Systems/1/EthernetInterfaces/P1#/MACAddress", source: "q:nic1.mac.P1"}
```

They are bound to a place and never given as a value, since the captured bodies hold them, and each node of a fleet has its own
there. Rows at several places that show the same one have the same source. A place with no row shows what was captured.
Blanks at the ends of a serial number or a part number are no part of it, as where one place pads it to a fixed width.
A MAC address, a GUID or a UUID is the one number of its 12, 16 or 32 hex digits that stands apart in the text, in any notation
and whatever is around it, as in `ACC-2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b` or `eth0 02:00:5E:00:20:01`. A text that has two of
them, or a longer run, has none.

A port is named by the `Id` of the system's `EthernetInterface` that shows its address, in the same case, and by that name also
where the part has one port. A port that no such interface shows, as one of InfiniBand alone, is named by the `Id` of the card's
`NetworkDeviceFunction` that shows its GUID, or of the card's `Port` where no function shows it. Give a port one name, the same
for its address and its GUID. A `<port>` holds only letters, digits, `_`, `.` and `-`. With another character in it a source is
no identity, and nor is `q:nic1.mac`, which has no port.

`q:<part>.mac.<port>` is the address in use, as the system's interface shows it: the one that a VM's card takes. A permanent
address that differs from it has no name yet. Give its place no row, since one with the same source would give the name two
values. The same goes for a permanent GUID that differs. A system image GUID has no name: it is not `q:<part>.guid`, though a card
may show one value for both.

A part number is of the model and not of the unit. So it has no identity class and the sanitizer leaves it as it is, two parts
may show the same one, and the replacement of a part by another of its model does not change it.

`roost check` holds no value to the kind that its name says, as it holds no serial number to one.

#### IPMI

A set's `ipmi` holds what the controller is set up with. How it answers is its family's [`ipmi`](#ipmi). A null in it is
refused.

Each level's set states its own `ipmi`, so a controller serves IPMI at the levels whose sets say so. `templatesFrom` does
not carry it: a stand-in that serves IPMI says so itself. At a level that serves none, the port refuses what comes.

`enabledAt` names the place whose value turns IPMI over LAN off and on, such as
`/redfish/v1/Managers/1/NetworkProtocol#/IPMI/ProtocolEnabled`. The capture must hold a boolean there. A client writes it
where the set keeps it, by `stored-settings`. While it is false the controller answers no datagram, and its sessions are
over.

`limit` and the family's `authentication` are the channel's access until a client sets it. The
[IPMI guide][tyto: ipmi.md#the-channel] tells what a client changes.

The set's keys carry no `from`, as its other keys do not. Their whole numbers are written [as those of the family
are](#ipmi). Where the set states `ipmi`, the status lists the channel's number and the limit in force, each `manual` where
the set states it and `provisional` where it is the default. A limit that a client set over IPMI is listed as from `client`.

The status lists the act of each control of `control` and the firmware of `firmware` too, `manual` or `provisional` likewise,
the place that `restorePolicyAt` names, and that of `identify` with its two values.

<!-- keys platform.IPMI -->

| Key | Holds |
|---|---|
| `channel` | the LAN channel |
| `enabledAt` | the place, a path and a pointer joined by `#`, whose boolean turns IPMI over LAN on; on for good when left out |
| `firmware` | the firmware whose version Get Device ID gives, as `<kind>[/<class>].<firmware>`: one of one part that the controller flashes. Left out, it is the one that the controller's own reset realises, and where there are several the set is refused |
| `restorePolicyAt` | the place whose text Get Chassis Status gives as the power restore policy: `AlwaysOff`, `LastState` or `AlwaysOn`. Any other text, and the key left out, give it as unknown |
| `identify` | the place that Chassis Identify shows at. Left out, Get Chassis Status alone shows it, and the status lists an `ipmi-only` divergence |
| `control` | what each control of Chassis Control does to the computer that the controller powers |
| `boot` | whose the boot flags are. Left out, they are the boot override that Redfish shows |
| `sdr` | the sensor data records, in the order that they are served in; at most 1024. See [below](#sensor-data-records) |
| `fru` | the FRU inventory devices. See [below](#fru-inventory-devices) |
| `lan` | the parameters of the LAN configuration, each by its key |
| `sel` | the system event log. Left out, none is served: its commands answer as ones not served, and Get Device ID claims none. See [below](#the-system-event-log) |
| `sol` | serial over LAN, the serial console of a computer. Left out, the controller serves none. See [below](#serial-over-lan) |

The capture must hold a value at each place. A client changes one over Redfish where the set keeps it, by
`stored-settings`, and Get Chassis Status has it at once. A pin is of Redfish alone, and no IPMI command shows it.

<!-- keys platform.IPMIBoot -->

`boot` is refused in a set without the [`boot-override`](capabilities.md#boot-override) capability. A split store is refused
too where the capture leaves the controller no override that it can write. Without `boot`, such a controller answers each boot
option as one that it does not support. The status lists the store.

| Key | Holds |
|---|---|
| `store` | `joined`, the boot override of Redfish, or `split`, a store for each surface |
| `consumes` | the surface whose store a boot takes, `ipmi` or `redfish`. Required where the store is split, and refused elsewhere |

<!-- keys platform.IPMIIdentify -->

Each key is required. `lit` and `off` are two booleans or two texts of 1 to 64 bytes, and not the same. Any other value at the
place, as `Blinking` where `lit` is `Lit`, reads as off.

The place is one that nothing else writes: not one that a stated row or a capability but `stored-settings` shows, nor an
account's, nor a resource's `Id`, `Name` or `Description`, nor that of `enabledAt` or `restorePolicyAt`. The capture must hold
a value there of the kind of `lit` and `off`, and where it lists the allowable values, both must be among them. Redfish shows
the state at the place even where the set does not keep it there by `stored-settings`, and a client then changes it over IPMI
alone. An `IndicatorLED` that no stated row binds may be the place.

| Key | Holds |
|---|---|
| `at` | the place, such as `/redfish/v1/Systems/1#/LocationIndicatorActive` |
| `lit` | its value while the chassis shows itself |
| `off` | its value otherwise |

<!-- keys platform.IPMILAN -->

Each is a place or a constant, stated as the next table has it. One left out has the default here and is not settable. The
interface of a default is the first `EthernetInterface` that the controller's manager lists. Where the capture holds no value
at a default place, the parameter is zeros; but such a mask is 255.255.255.255 where there is no address either.

| Key | Holds |
|---|---|
| `address` | the address, as `192.0.2.10`; by default `/IPv4Addresses/0/Address` of the interface |
| `source` | where it comes from: `Static`, `DHCP`, `BOOTP` or `IPv4LinkLocal`; by default `/IPv4Addresses/0/AddressOrigin` of the interface |
| `mac` | the MAC, as `02:00:5E:00:00:01`; by default `/MACAddress` of the interface |
| `mask` | the subnet mask; by default `/IPv4Addresses/0/SubnetMask` of the interface |
| `header` | the time to live, the flags and the precedence of the IPv4 header, as six hexadecimal digits; by default `"404010"` |
| `arpControl` | 1 for gratuitous ARPs, 2 for ARP responses, 3 for both; by default `2` |
| `arpInterval` | the interval of gratuitous ARPs, in steps of half a second from one; by default `3` |
| `gateway` | the default gateway; by default `/IPv4Addresses/0/Gateway` of the interface |
| `gatewayMAC` | its MAC; by default zeros |
| `backupGateway` | the backup gateway; by default `0.0.0.0` |
| `backupGatewayMAC` | its MAC; by default zeros |
| `community` | the community string, of at most 18 characters of ASCII; by default `public`. A capture's is a secret: state a made-up one |
| `vlan` | the VLAN's id, 0 to 4094, where a constant is of a VLAN that is on, and 0 is none; by default `/VLAN/VLANId` of the interface, on as `/VLAN/VLANEnable` says |
| `vlanPriority` | the VLAN's priority, 0 to 7; by default `0` |

<!-- keys platform.IPMILANParameter -->

Each has `at` or `value`, and no place is that of two. The value at a place is what `value` would state: a text, or a number for
the ARP keys and the VLAN's. A null or an empty text there reads as zeros, but for the mask
of no address. A mask that `value` states always reads as that.

The capture must hold a value there that the parameter may have, or a null. A settable one needs a place whose value a PATCH
may write: on a resource that allows it, kept by `stored-settings`, which names the two places of a VLAN as `pointers`, and
with no stated row over it. The array that holds one, which a Set writes whole, has at most 4 KiB without its white space and
nests no deeper than a PATCH may. A resource that a relayed controller answers holds no place. `tyto roost check` refuses
any other, and so do a start and a move to the set's level, by the set's file and the key, as `controllers/bmc/L1.yaml:
/ipmi/lan/address`.

| Key | Holds |
|---|---|
| `at` | the place, such as `/redfish/v1/Managers/1/EthernetInterfaces/1#/IPv4Addresses/0/Address` |
| `enabledAt` | the place, in the same resource, whose boolean turns a VLAN on; required with the `at` of `vlan`, and refused elsewhere |
| `settable` | whether Set LAN Configuration Parameters writes the place; by default `false` |
| `value` | the constant, a text or a whole number |

<!-- keys platform.IPMIControl -->

Each is an act, as the acts of [`reset`](capabilities.md#reset). A power cycle of a system that is off does nothing, whatever its
act.

| Key | Holds |
|---|---|
| `down` | power down; by default `off` |
| `up` | power up; by default `on` |
| `cycle` | power cycle; by default `dc-cycle` |
| `hardReset` | hard reset; by default `host-reset` |
| `diagnostic` | the diagnostic interrupt; by default `nmi` |
| `soft` | soft shutdown; by default `shutdown` |

<!-- keys platform.IPMIChannel -->

| Key | Holds |
|---|---|
| `number` | its number, 1 to 11; by default `1` |
| `limit` | the highest level a session on it may have, as a family names levels; by default `administrator` |

##### The system event log

IPMI serves a log that the set's [`event-log`](capabilities.md#event-log) models, the same one that Redfish has:

```yaml
capabilities:
  event-log:
    logs:
      events:
        service: /redfish/v1/Managers/1/LogServices/Events
        capacity: 512
        full: wrap
        entries:
          card-out:
            on: [{key: "f:card1.absent"}]
            entryType: SEL
            severity: Critical
            message: Card removed
            event: {generator: "0x0020", sensorType: Entity Presence, sensorNumber: 0x40, eventType: 0x6f,
              direction: deassert, data: "00"}
ipmi:
  sel: {log: events, clockAt: "/redfish/v1/Managers/1#/DateTime"}
```

<!-- keys platform.IPMISEL -->

| Key | Holds |
|---|---|
| `log` | the name of the log in `event-log`. Required |
| `clockAt` | the place of the controller's date and time, which shows its clock from then on. The capture must hold one there, in no array and in a resource that the BMC answers itself, and nothing but `stored-settings` may show a value at it. Left out, no client sets the clock over Redfish |
| `ntpAt` | the place of the boolean that says whether the controller's NTP is on, as `/redfish/v1/Managers/1/NetworkProtocol#/NTP/ProtocolEnabled`. The capture must hold one there, it is of no other key, and nothing but `stored-settings` may show a value at it. While it is true the controller's clock is the node's and neither surface sets it; a client turns it off there only where `stored-settings` keeps it, by name among its `pointers`. Left out, NTP is off, and how far the clock is from the node's is the client's to set |

An entry of the model is a record by its `event`. With `fromSensor: true` that is worked out as the entry is appended, from the
sensor record whose reading is the signal that passed a limit: its generator, its type and number, event type 1, the offset of
the threshold with whether the reading rises or falls, and as data 2 and 3 the raw reading and the raw limit. Otherwise each field must fit a record, or the set is refused: `generator` is two
bytes in hexadecimal, the low one first in the record, so `0x0020` is the controller; `sensorType` is a word of DMTF's or
a byte, as `0xc1`; `eventType` is at most 127. Data left out are `ff`. An entry without an `event` is in Redfish alone.

A captured entry is a record where it has all of one in the members that DMTF gives them: an `EntryType` of `SEL`, a number as
its id, `Created`, `GeneratorId`, `SensorType`, `SensorNumber`, and a `MessageId` of the form `0xNNaabbcc`, the direction and
event type and the three data bytes. Any other is in Redfish alone. The captured entries are taken in the order of their ids, as
the oldest first, whichever way round the capture lists them. The status lists the log, the entries that no record could
hold, and the places of the clock and of NTP.

Every time that the controller shows is of its clock, whether or not the set names a place for it. The
[operator guide][tyto: operator.md#the-controllers-clock] lists them.

##### Serial over LAN

<!-- keys platform.IPMISOL -->

`sol: {}` serves it with the defaults. A client sets each of `enabled` to `retryInterval` over IPMI, and the controller keeps
what it sets. The status lists each key, `manual` where the set states it, `provisional` where it is the default, and `client`
where a client set another. The [IPMI guide][tyto: ipmi.md#serial-over-lan] tells how it behaves.

| Key | Holds |
|---|---|
| `computer` | the computer whose console it is; by default the one that the controller powers. A set is refused where the hardware has no such computer |
| `enabled` | whether it may be activated; by default `true` |
| `level` | the lowest level of a session that may activate it, from `user` on; by default `user` |
| `accumulate` | how long output waits for more before it is sent, a multiple of `5ms` up to `1275ms`; by default `100ms` |
| `sendThreshold` | how many characters are sent at once, without that wait, 1 to 255; by default 1 |
| `retries` | how often output that the console does not acknowledge is sent again, 0 to 7; by default 7 |
| `retryInterval` | how long each of those waits, a multiple of `10ms` from `0s`, which sends them back to back, to `2550ms`; by default `100ms` |
| `bitRate` | the bit rate that the controller tells of: 9600, 19200, 38400, 57600 or 115200. It slows nothing. Left out, the parameters for it are not supported |

##### Sensor data records

A record is stated by its fields or given as bytes, and its sensors may read something of the machine:

```yaml
ipmi:
  sdr:
    - id: 0x0010
      full:
        {owner: 0x20, number: 0x30, type: 1, eventType: 1, units: {base: 1}, m: 5, resultExponent: -1, deassertionMask: 0x1000,
        readingMask: 0x08, capabilities: {thresholdAccess: 1, hysteresisSupport: 1}, positiveHysteresis: 4,
        thresholds: {upperNonCritical: 90}, idString: Card Temp}
      reading: {source: "q:card1.temp0"}
    - id: 0x0021
      compact: {owner: 0x20, number: 0x40, type: 0x25, eventType: 0x6f, readingMask: 3, idString: Card}
      reading: {source: "c:card1", states: {present: 1, absent: 2}}
    - raw: 000351c0040102a5a5
```

A key has the name and the value that the IPMI specification gives its field, and one left out is 0, false or empty. A field
that cannot hold its value, or that the specification reserves it in, is refused, as are a record id or a sensor that two
records have, a raw record that is broken or a header alone, at which a client may take the records to end, and a reading that
cannot work. So is a full record by its fields whose masks have a reading compared with a threshold that `thresholds` leaves out;
one of 0 is stated as 0. The refusal names the record by its place in the set and the key, as `/ipmi/sdr/1/reading/source`. A part
that a reading names and the hardware does not have is refused as the tree loads. A key of the machine that the hardware can
never have is refused by `tyto roost check` for each machine that the tree models, and as a node starts; the refusal
names the file of the level too.

A source is what a [stated row](#controller-sets-controllerscontrollerlevelyaml) has, and the sensor reads the value that the
machine has there, with its noise, a hold, a freeze and what the controller believes in it, as a Redfish place of that source
does. IPMI only turns it into a raw value, the nearest that the record's factors have, and past their range the last. The two
differ where Redfish shows something else than the source has now:

- A place whose captured value is not the one that the machine starts with shows the captured one until the source moves.
- A metric report entry shows the value of its last refresh.
- A pin holds its place in Redfish alone.

Where the signal that a full record reads has [`limits`](#limits-1), the record leaves its thresholds and its hysteresis out:
it has those of the limits, the nearest raw value of each. `upper-caution` is `upperNonCritical`, `upper-critical` is
`upperCritical` and `upper-fatal` is `upperNonRecoverable`, and the lower ones alike. What the record gives itself, in its fields
or as raw bytes, must be the same, or it is refused, as is one whose masks compare the reading with a threshold that no limit
is of, and one whose raw values fall as the reading rises. The hysteresis is given to a linear record alone. `roost check`
prints a notice where no raw value is exactly the limit, where the limit is past the last of them, where the record compares its
reading with other limits and not with that one, and where the hysteresis is 0 as a raw value, or more than a byte holds.

Nothing is converted between units. Where the signal has a [`kind`](#hardwareyaml), `roost check` prints a notice if the record's
`units` say another than the kind's: another `base`, where one is stated, a `percentage`, a `rate`, or a `modifier` with its
`relation`. Nothing holds them to the unit of the Redfish place.

The comparison status of a sensor with thresholds has hysteresis: a threshold that was reached stays so until the reading is
back past it by more than the record's hysteresis, where `hysteresisSupport` is not 0. The controller keeps the status and
judges it at each second of the machine, so it does not depend on who reads the sensor, or when. It starts afresh, from the
present reading alone, with a reading that is valid again, once the controller has booted, and after a crash. A snapshot holds
it, and a move to another level carries it to the sensor of the same owner, LUN and number there, where that has the same
source, factors and thresholds.

The status lists, by their ids, the records whose sensors read a `value`, those whose sensors have no reading, and those
served as bytes alone. None of them follows the machine, whatever Redfish shows.

<!-- keys platform.IPMIRecord -->

One form of a record, and for all but a raw one its `id`.

| Key | Holds |
|---|---|
| `id` | the record id, not 0 or `0xffff`, which ask for the first and the last record |
| `full` | a full sensor record |
| `compact` | a compact sensor record |
| `eventOnly` | an event-only record |
| `fruLocator` | a FRU device locator record |
| `controllerLocator` | a management controller device locator record |
| `raw` | a whole record with its header, in hexadecimal, at most 260 bytes; for a type that has no key here, or bytes that the fields do not give |
| `reading` | what the sensors of a full or a compact record read, a raw one included, where the controller owns them: `owner` is `0x20` and `channel` 0. Left out, they never have a valid reading |

<!-- keys platform.IPMIReading -->

Either a `source` or a `value`.

| Key | Holds |
|---|---|
| `source` | a signal, `q:<signal>`, for a full record whose factors can be inverted; a part's presence, `c:<part>`; or another key of the machine, such as `host.power`. A key of a computer that has no value yet, as `host.boot-enabled` before an override is set, gives no valid reading |
| `states` | for a source that is not a signal: by each text of it, the states asserted, as bits from the least significant on, 15 at most. A part is `present` or `absent`, and a power region `off`, `powering-on`, `on` or `powering-off`. A text not named asserts none, and one that the source can never have is refused |
| `value` | a raw value, or for a sensor without thresholds the states asserted, that never changes |

<!-- keys records.Full -->

| Key | Holds |
|---|---|
| `owner` | the slave address of the controller that owns the sensor, or an odd software id |
| `channel`, `lun` | the channel and the logical unit of the owner |
| `number` | the sensor's number, at most 254 |
| `entity` | what the sensor watches |
| `initialization`, `capabilities` | as below |
| `type` | the sensor type |
| `eventType` | the event or reading type; 1 is a sensor with thresholds |
| `assertionMask`, `deassertionMask` | the events that can be generated. For a sensor with thresholds, bits 12 to 14 of the first are the lower and of the second the upper thresholds that a reading is compared with |
| `readingMask` | the states that can be read, or the thresholds: those that can be read in bits 0 to 5, and those that can be set in bits 8 to 13 |
| `units` | the unit of the reading |
| `format` | the format of the raw value: 0 for unsigned, 1 for ones' complement, 2 for two's complement and 3 for no analog reading |
| `linearization` | the function applied to the reading, 0 for none |
| `m`, `b` | the factor and the offset, -512 to 511 |
| `bExponent`, `resultExponent` | the powers of ten of `b` and of the result, -8 to 7 |
| `tolerance`, `accuracy`, `accuracyExponent` | how exact the reading is |
| `direction` | the sensor's direction: 0 for not specified, 1 for input, 2 for output |
| `nominalSpecified`, `nominal` | whether there is a nominal reading, and its raw value |
| `normalMaximumSpecified`, `normalMaximum` | the same of the normal maximum |
| `normalMinimumSpecified`, `normalMinimum` | the same of the normal minimum |
| `maximum`, `minimum` | the sensor's range, as raw values |
| `thresholds` | the thresholds |
| `positiveHysteresis`, `negativeHysteresis` | the hysteresis of the upper and of the lower thresholds, as raw values |
| `oem` | a byte for the maker's use |
| `idString` | the sensor's name, empty or of 2 to 16 characters |

<!-- keys records.Compact -->

The keys that a full record has too are the same.

| Key | Holds |
|---|---|
| `owner`, `channel`, `lun`, `number`, `entity`, `initialization`, `capabilities` | as in a full record |
| `type`, `eventType`, `assertionMask`, `deassertionMask`, `readingMask` | as in a full record |
| `units`, `direction`, `positiveHysteresis`, `negativeHysteresis`, `oem`, `idString` | as in a full record |
| `fruLUN` | the logical unit of the FRU device |
| `shareCount` | how many sensors of consecutive numbers share the record |
| `modifierType`, `modifierOffset` | what is added to the name of each, 0 for a number and 1 for letters, and what it starts from |
| `entityIncrements` | true: the entity instance counts up with them |

<!-- keys records.EventOnly -->

| Key | Holds |
|---|---|
| `owner`, `channel`, `lun`, `number`, `entity`, `type`, `eventType`, `direction`, `oem`, `idString` | as in a full record |
| `fruLUN`, `shareCount`, `modifierType`, `modifierOffset`, `entityIncrements` | as in a compact record |

<!-- keys records.FRULocator -->

| Key | Holds |
|---|---|
| `accessAddress` | the slave address of the controller that gives access to the device |
| `logical` | true: the device is one of the controller's FRU devices |
| `device` | its FRU device id where `logical`, and else its slave address |
| `lun`, `bus`, `channel` | how it is reached |
| `deviceType`, `deviceTypeModifier` | the kind of device |
| `entity` | what it belongs to |
| `oem`, `idString` | as in a full record |

<!-- keys records.ControllerLocator -->

| Key | Holds |
|---|---|
| `address`, `channel` | where the controller is |
| `systemPowerNotification`, `devicePowerNotification` | true: it needs to be told of the ACPI power state of the system, or of the device |
| `static` | true: it is expected to be there at all times |
| `logsAgentErrors`, `logAccessErrors` | true: it logs the errors of the initialization agent, or of access to it |
| `eventMessages` | how the initialization agent sets up its event messages: 0 enables them, 1 disables them and 2 leaves it alone |
| `chassisDevice`, `bridge`, `eventGenerator`, `eventReceiver` | true: what it is |
| `inventoryDevice`, `logDevice`, `repositoryDevice`, `sensorDevice` | true: it has FRU, event log, SDR repository or sensor commands |
| `entity` | what it belongs to |
| `oem`, `idString` | as in a full record |

<!-- keys records.Entity -->

| Key | Holds |
|---|---|
| `id` | the kind of entity |
| `instance` | which of its kind it is, at most 127 |
| `container` | true: a logical group |

<!-- keys records.Initialization -->

| Key | Holds |
|---|---|
| `settable` | true: software can set the sensor up |
| `scanning`, `events`, `thresholds`, `hysteresis`, `sensorType` | true: the initialization agent sets it. `thresholds` is of a full record alone |
| `eventsEnabled`, `scanningEnabled` | true: so it is before the agent runs |

<!-- keys records.Capabilities -->

| Key | Holds |
|---|---|
| `ignoreIfAbsent` | true: the sensor is to be ignored where its entity is absent |
| `autoRearm` | true: its events rearm by themselves |
| `hysteresisSupport`, `thresholdAccess` | 0 for none, 1 for one that can be read, 2 for one that can be read and set and 3 for one that is fixed. Get Sensor Hysteresis and Get Sensor Thresholds give one that cannot be read as 0. One that can be set changes the limits of the signal, and a signal without `limits` takes none |
| `eventControl` | how far its events can be turned off: 0 for each state, 1 for the sensor whole, 2 for the controller whole and 3 for not at all |

<!-- keys records.Units -->

| Key | Holds |
|---|---|
| `percentage` | true: the reading is a percentage |
| `base`, `modifier` | the units |
| `relation` | 0 for no modifier, 1 for base over modifier and 2 for base times modifier |
| `rate` | the time that it is per, 0 for none |

<!-- keys records.Thresholds -->

Each is a raw value. What the record's masks do not name is neither given nor compared with.

| Key | Holds |
|---|---|
| `lowerNonCritical`, `lowerCritical`, `lowerNonRecoverable` | the lower thresholds |
| `upperNonCritical`, `upperCritical`, `upperNonRecoverable` | the upper thresholds |

##### FRU inventory devices

A device is stated by its areas or given as bytes, and a text of an area may be one that Redfish shows too:

```yaml
ipmi:
  fru:
    - id: 0
      product:
        {manufacturer: {value: Synthetic}, name: {value: Node}, serialNumber: {source: "/redfish/v1/Chassis/1#/SerialNumber"}}
    - id: 1
      part: card1
      board: {manufactured: 2026-01-03, productName: {value: Card}, serialNumber: {source: "q:card1.serial"}}
    - {id: 2, raw: 01000000000100fec08201ffbe01}
```

Device 0 is the controller's own. A text that a source gives is read at each read of the device. Like what Redfish shows of the
same source, it follows a part that is replaced, a write over Redfish and what the controller believes, in the words that
Redfish has: `On` for a `host.power` of `on`. Give the identity of a part a source, and not a value, or the device keeps the old
one when the part is replaced. The two differ where Redfish shows something else than the source has:

- A pin holds its place in Redfish alone.
- A Redfish property whose captured value is not the one that the machine starts with shows the captured one until the source
  moves, and a key of the machine gives what the machine has.
- A key of the machine that has no valid value, as a `pending` firmware version once the image is the active one, gives an empty
  field. A Redfish property keeps the text that was captured at it, which the key does not tell. A place gives that text too.
- A signal's number is as the machine has it, and not in the form of a Redfish property.

A place gives an empty field while the controller cannot read its resource's own reading and the family drops such a resource, as
the sensor of a part that is gone.

A device that cannot be served as it is stated is refused, by its place in the set and the key, as
`/ipmi/fru/1/board/serialNumber`. So is one whose areas could pass their bounds once each text that has a source is as long as
a text can be. A part that the hardware does not have is refused as the tree loads. A key of
the machine or a place that it names and that is not there is refused by `tyto roost check` for each machine that the
tree models, and as a node starts, and so is a source with a text that no area can hold as the machine starts; the
refusal names the file of the level too.

An area holds a text of 2 to 63 characters of Latin-1, or an empty one. A source may come to have another, as the serial number
of a part that replaced the first. The field is then empty, which says that nothing is told. Redfish shows the text as it is.

The status lists, by their ids, the devices without a text that has a source and those given as bytes, and of each other device
the keys of the texts with a `value`. The rest of such a device never changes either and is not listed: its types, its
language codes, the date of its board and its `multiRecords`. It lists too where the devices and the
[records](#sensor-data-records) do not agree: the devices but 0 that no `fruLocator` of the controller's own names, and the
records of such locators that name no device. A locator is the controller's own with `logical`, the `accessAddress` `0x20`, and
a `lun` and a `channel` of 0.

<!-- keys platform.IPMIFRU -->

The `id`, and either one area or more, or `raw`.

| Key | Holds |
|---|---|
| `id` | the device id, 0 to 254, which no other device has |
| `part` | the component that the device is on: while it is absent, or dark after a flash, the device is not there. Left out, the device is always there |
| `chassis` | the chassis info area |
| `board` | the board info area |
| `product` | the product info area |
| `multiRecords` | the records of the multi-record area, in order |
| `raw` | the whole contents, in hexadecimal, at most 65535 bytes, with or without a `part`. It is refused only where it is broken, so it may hold what the keys do not give, as an internal use area or a text in another form |

<!-- keys platform.IPMIChassisArea -->

| Key | Holds |
|---|---|
| `type` | the chassis type, as a number |
| `partNumber`, `serialNumber` | texts |
| `custom` | further texts, in order |

<!-- keys platform.IPMIBoardArea -->

| Key | Holds |
|---|---|
| `language` | the language code: 0, the default, or 25, which are English, whose texts are in Latin-1 |
| `manufactured` | when the board was made, as a date or with a time in UTC, cut to its minute: after 1996-01-01 and up to 2027-11-24T20:15:00Z. Left out, it is not told |
| `manufacturer`, `productName`, `serialNumber`, `partNumber`, `fileID` | texts |
| `custom` | further texts, in order |

<!-- keys platform.IPMIProductArea -->

| Key | Holds |
|---|---|
| `language` | as in a board area |
| `manufacturer`, `name`, `partNumber`, `version`, `serialNumber`, `assetTag`, `fileID` | texts |
| `custom` | further texts, in order |

<!-- keys platform.IPMIInventoryRow -->

| Key | Holds |
|---|---|
| `type` | the record's type, as a number |
| `data` | its bytes, in hexadecimal, at most 255 |

<!-- keys platform.IPMIText -->

Either a `source` or a `value`. A text left out is empty.

| Key | Holds |
|---|---|
| `source` | a key of the machine, as a [stated row](#controller-sets-controllerscontrollerlevelyaml) has, such as a part's serial number `q:<part>.serial` or a firmware's version `<part>.<firmware>.active`, but not a presence; or a place, a path and a pointer joined by `#`, whose text the capture holds and Redfish shows |
| `value` | a text that never changes |

### `emulation/<controller>.yaml`

[The emulation guide][tyto: emulate.md] walks through writing one.

`kind: Emulation`. Optional, one for each controller the topology lists; a file for another is refused as stray. It says
how a controller's own firmware image is run on an emulated board: one board, described here in full. Nothing is
inherited from another platform, from a family or from the tree's other files, so a controller that a different board
runs is a different file. It is the one place that names the emulator's board, its drives, its devices and its pins.

`roost check` reads this file as it reads every file of the tree, without an emulator. It says whether the file is well
formed and consistent with the tree. Whether tyto plays the chips, drives the pins and writes the layouts that it names is for
`tyto roost check` to say, and [the emulation guide][tyto: emulate.md#what-tyto-plays] lists them. Only a run can tell
whether an image boots by it.

The file holds `recipes`, at least one. Each recipe is for the firmware levels it lists, which are levels of the
controller in `topology.yaml`. A level is in at most one recipe. A recipe that lists no level is for every level, and
is then the file's only recipe.

<!-- keys platform.Emulation -->

| Key | Holds |
|---|---|
| `recipes` | the recipes, one for each set of levels |

<!-- keys platform.Recipe -->

| Key | Holds |
|---|---|
| `levels` | the controller's firmware levels it holds for; left out, all of them |
| `images` | the images it was tried with, each by its SHA-256 (64 lowercase hexadecimal characters, none twice); an image outside the list runs with a warning; may be empty |
| `machine` | the board: its type, options and memory |
| `globals` | settings for a device by `<driver>.<property>`, each a value |
| `devices` | devices added to the board, each on a bus, with an address where it has one |
| `storage` | the drives, in order; at least one `flash`, and the first entry is a `flash`, the boot flash |
| `environment` | the boot environment kept in the boot flash |
| `network` | the board's network ports, given to its network cards in the order listed |
| `links` | a device that joins this controller to another controller of the topology, and the network behind it |
| `lines` | the signal lines the controller drives or reads, by pin |
| `kcs` | the KCS channel the host interface uses, 1 to 4 |
| `ssif` | the SMBus interface the host uses in place of a KCS channel, with the keys below. Not with `kcs` |
| `post-codes` | `true` where the firmware watches the host's I/O port 0x80, so that it is given the codes of the host's POST; left out, it is given none |
| `espi` | that the controller is wired to the host's chipset by an eSPI bus, with the keys below; `{}` where there is nothing more to say. Left out, the bus has nothing on it |
| `console` | the controller's serial port that the host's console arrives on, `ttyS0` to `ttyS15`; not the controller's own console, which its boot arguments name |
| `i2c` | parts that tyto plays on the board's buses: a temperature sensor, an EEPROM, a register file, a clock or a power part, each at an address of a bus |
| `adc` | the engines of the controller's analog-to-digital converter, and the rails of the board on their inputs, with the keys below. An input that is not here is not driven, and an emulator gives other values at each read of one |
| `ready` | how long a start may take to answer |
| `clock` | where the controller keeps its date; left out, and with no `clock` part in `i2c`, the firmware is given no date |
| `usb` | the firmware's virtual USB hub, whose ports a host's virtual machine joins; left out, the controller has no USB toward the host |

<!-- keys platform.RecipeUSB -->

The firmware makes its virtual media and its host interface as USB devices on its board's virtual hub. tyto exports the
hub's ports, each on a socket in the controller's directory that the emulator listens at, and the `--vm` virtual machine of
the computer's host joins them, on a USB controller of their own, each port at a fixed place, where the host's boot entries
find a drive the firmware put there as any USB drive: a boot to a CD or a USB disk takes it when the VM has no image of that
kind. The host's first launch, which only proves its settings, joins none. A controller that restarts or
loses AC takes its devices from the host, and they come back with it. With a simulated host nothing joins the ports, and the
firmware sees no host. tyto reads none of the traffic and adds no media of its own: media is inserted by the firmware's own
interfaces. The emulator must have the devices that export a hub.

| Key | Holds |
|---|---|
| `hub` | the hub's path in the emulator's object tree, below `/machine` (as `/machine/soc/vhub`): parts of letters, digits, `.`, `_`, `:`, `+` and `-`, none starting with a `.`, at most 128 bytes |
| `driver` | the emulator's device type that joins the hub to the controller its ports are exported on, the hub's own; a name, as a device's `driver` is, and refused as one is |
| `ports` | how many ports are exported, 1 to 7 |

<!-- keys platform.RecipeImage -->

| Key | Holds |
|---|---|
| `sha256` | the digest of the image's bytes |

<!-- keys platform.RecipeMachine -->

| Key | Holds |
|---|---|
| `type` | the board's type; required |
| `options` | options of the board, by name |
| `memory` | its memory, a whole number of MiB, at most 8 GiB; left out, the board's own |

<!-- keys platform.RecipeDevice -->

| Key | Holds |
|---|---|
| `driver` | the device's driver |
| `bus` | the bus it is on |
| `address` | its address on the bus, 0x08 to 0x77; left out where the device has none |
| `options` | its options, by name |

<!-- keys platform.RecipeStorage -->

| Key | Holds |
|---|---|
| `as` | `flash` or `emmc` |
| `index` | the emulator's index of the drive on its interface, 0 to 15, none twice for an interface; left out, the next after the drives before it of that interface |
| `size` | its size, above 0: a flash at most 4 GiB, an eMMC at most 64 GiB; the flashes together at most 16 GiB |
| `pieces` | parts of the image copied into it; the rest is blank |
| `holds` | that the drive is a part's own flash, with the keys below, such as the host's BIOS flash; left out, it is the controller's |

<!-- keys platform.RecipeHolds -->

| Key | Holds |
|---|---|
| `component` | a part of `hardware.yaml` that the controller's wiring flashes |
| `firmware` | one of the part's firmware kinds; no two flashes hold the same one |
| `format` | the layout of the image on it, by name: tyto writes `ffs`, which takes a flash of at least 12 KiB in whole blocks of 4 KiB |

A drive with `holds` is a `flash`, not the boot flash, states its `index` and has no `pieces`. It is built to hold the version that the machine has active in that firmware of the part, which a capture or
bundle must give as 1 to 128 printable characters, or the node does not start. It is the part's from then on: a reset to
factory settings leaves it as it is.

A computer takes its image from such a flash as it starts. tyto reads the version there and makes it the active one before the
POST begins: at every power on and reset, whoever caused it, where the recipe gives the host an interface to the firmware by
`kcs` or `ssif`, and at any rate when the firmware asserts its power line for a computer that is off, and the machine would start
it. A flash whose bytes are not those it had when last read empties the settings staged for the host, as erasing
the chip would, even where the version on it is the same; a digest of them is kept beside the flash, so that a write made
while tyto was not running counts. A flash that holds no image the part would run (erased, or written in part) leaves
the version as it was, marked as failed. A flash with check bytes has a single wrong bit of a group put right. The firmware's
own tasks and inventory change nothing of the machine.

<!-- keys platform.RecipePiece -->

| Key | Holds |
|---|---|
| `at` | where in the drive the piece goes, within its size |
| `from` | where in the image the piece's bytes start; left out, at its start |
| `length` | how many bytes from `from` it holds; left out or 0, all the image holds from there |

<!-- keys platform.RecipeEnv -->

| Key | Holds |
|---|---|
| `at` | where in the boot flash the environment lies |
| `size` | its size, 8 bytes to 1 MiB; `at` and `size` lie within the boot flash |
| `set` | the variables, in order, at least one: a name of 1 to 64 printable characters without `=` or a space, and a value of printable ASCII or `{mac: <port>}`, which is the address of a port of `network` |
| `replace` | `true` has a region that holds no readable environment written over; by default it is left as it is |
| `defaults` | where the image holds its boot loader's built-in variables, taken under the file's where a region is written from nothing; within one piece of the boot flash |

The variables are stored as `name=value` and a NUL each, a final NUL, and must fit in `size` less the 4 bytes of the
checksum. A value never carries a control character.

At each start the region is read. Where it is blank (all `0xFF`, as a flash never written reads, or all `0x00`), the
file's variables are written alone. Where it holds an environment, the file's variables are put back in it, and the
firmware's others are kept; one that already holds them as they should be is not written at all. Where it holds anything
else, such as an environment torn by a write cut short or one of a layout tyto does not read, it is the firmware's own and
is left as it is, and the node's log says so; the start goes on. With `replace: true` such a region is written as a blank
one is.

At each reset of the board the region is looked at again: where it no longer holds the file's variables, as after an update
that wrote the whole flash, the emulator is ended and started again on the same flash with them put back. That is done once a
start: a firmware that loses them again boots as it is, and the node's log says so.

A region written from nothing takes `set` alone, and so drops the variables that are built into the boot loader, unless
`defaults` names where the image holds them. They are read from the boot flash, where the piece that holds them puts them,
so that after an update the boot loader now in the flash gives them; a list that cannot be read there leaves the region as
it is.

<!-- keys platform.RecipeDefaults -->

| Key | Holds |
|---|---|
| `at` | where in the image the list starts |
| `size` | how many bytes it lies within, 1 byte to 1 MiB |

The list is each variable as `name=value` and a NUL, ended by an empty one, with no checksum. A list that does not end
within `size`, or has an entry with no name or no `=`, refuses the start.

<!-- keys platform.RecipePort -->

| Key | Holds |
|---|---|
| `port` | the port's name, none twice |
| `serves` | the port the controller's Redfish service is reached on; exactly one port has it |

<!-- keys platform.RecipeSSIF -->

| Key | Holds |
|---|---|
| `bus` | the board's bus that the firmware is a target on |
| `address` | the address it answers at, 0x08 to 0x77, not one of a device or part of that bus |

<!-- keys platform.RecipeESPI -->

| Key | Holds |
|---|---|
| `temperature` | the signal of `hardware.yaml` that the chipset answers with when the firmware asks it for its temperature; left out, the chipset answers that it has no reading |
| `flash` | the chipset's own flash, with the keys below, which the firmware reads, writes and erases over the bus; left out, the bus has no flash for it |

<!-- keys platform.RecipeESPIFlash -->

| Key | Holds |
|---|---|
| `size` | its size, above 0 and at most 4 GiB; it counts among the flashes, which together have at most 16 GiB |
| `holds` | the part whose own it is, with the keys of a drive's [`holds`](#emulationcontrolleryaml), and by the same rules |

Of the controllers that QEMU has, the AST2600's has the bus. A board has the host's BIOS on one of two flashes. Where it is on
the chipset's, `flash` says so. Where it is on a drive of the controller's, which the host reads over this bus or by wires of its
own, that drive in `storage` says so by its `holds`. No two flashes hold the same firmware of a part. The processors'
temperatures have no key: the chipset passes a firmware's requests for them on in a form that is not published.

<!-- keys platform.RecipeLink -->

| Key | Holds |
|---|---|
| `to` | the controller of the topology it joins |
| `as` | the device's driver |
| `bus` | the bus it is on |
| `options` | its options, by name |
| `net` | the IPv4 network behind it, a prefix of 8 to 30 bits |
| `peer` | the other end's address, within `net` |
| `port` | the port of `peer` that the link reaches, 1 to 65535; left out, 80 |

The firmware reaches `port` of `peer` and nothing else behind the link. A linked controller that is simulated answers there
in plain HTTP as its own tree: one the BMC relays to with no login, as it answers the BMC, and the BMC as it answers any
client, so that the firmware logs in to it as to a BMC; one that is emulated gets the bytes untouched at that port of its own
firmware, which its emulator forwards too, and only while that firmware answers: otherwise the stream is closed. An
answer that the firmware does not take within 10 seconds closes the stream. The emulator carries every connection of the
firmware to that port over one stream, with nothing to tell them apart: a link serves one connection at a time, and
connections open at once mix their bytes.

Only the BMC is wired to the host, so only `bmc.yaml` has `lines`, `kcs`, `ssif`, `post-codes`, `espi`, `console` and `usb`: the
file of another controller that names one of them is refused there. Another controller may have `i2c`, whose parts tyto does not
play yet:
`tyto roost check` and a start that emulates it refuse them.

<!-- keys platform.Line -->

| Key | Holds |
|---|---|
| `pin` | the pin, by the emulator's name for it, 1 to 64 letters, digits, `.`, `_`, `:`, `+` and `-`; tyto drives those of `gpio`, a bank (`A` to `Z`, `AA` to `AC`) and a digit 0 to 7 |
| `active` | the level that means asserted, `low` or `high`; required |
| `name` | a note, up to 64 printable characters |
| `delay` | how long the line waits to change, by its edge; none for an output or a button |
| `mode` | `level`, on `power-out` alone: the line is a level that the computer's power follows. Left out, its assertion is a press of a button |

<!-- keys platform.LineDelay -->

| Key | Holds |
|---|---|
| `assert` | the wait before it is asserted, a duration with its unit, `0s` to `1s` (`20ms`), not a bare number; none if left out |
| `deassert` | the wait before it is released, as `assert` |

The keys of `lines` are `power-out`, `reset-out`, `nmi-out`, `standby-good`, `power-good`, `host-ready`, `post-complete`,
`power-button`, `reset-button`, `nmi-button`, `id-button`, `sio-power-good`, `sio-s5` and `sio-on-control`. No two lines
share a pin.

<!-- keys platform.RecipeI2C -->

A part is played by tyto, over a socket that the emulator listens at, and is a device that the board's bus has at its address.
The kind says which of the other keys the part takes; it takes all of its own, but for a `shunt` and the `of` of a `cpld`, and
none of another's.

| Key | Holds |
|---|---|
| `bus` | the bus, by the emulator's name for it |
| `address` | the part's address, 0x08 to 0x77, not shared with another device or part of the bus; a part behind a multiplexer shares it only with the parts of other channels |
| `kind` | `sensor`, `eeprom`, `cpld`, `cpld-config`, `clock`, `pmbus` or `pldm`, which every part states |
| `signal` | of a `sensor`: a signal of `hardware.yaml`, whose reading in degrees Celsius is the part's |
| `size` | of an `eeprom`: its size in bytes: 128, 256, 4 KiB, 8 KiB, 16 KiB, 32 KiB or 64 KiB, which are the 24C parts that take one address of their bus; up to 256 bytes the part takes one byte of address, above it two |
| `fru` | of an `eeprom`: the id of the FRU device of the controller's IPMI that it holds, which the controller's set at every level that the recipe holds for must list |
| `registers` | of a `cpld`: its registers, at least one |
| `chip` | of a `clock`, a `pmbus` or a `cpld-config`: the chip it is, a name of lowercase letters, digits, `.`, `_` and `-`. [The emulation guide][tyto: emulate.md#what-tyto-plays] lists those that tyto plays |
| `of` | of a `pmbus`: the component of `hardware.yaml` the part is, which has power of its own; of a `pldm`: the component it updates, which the controller must flash; of a `cpld-config`: the component whose design it holds, which no other `cpld-config` names; of a `cpld`, optional: a component with a `cpld-config` |
| `signals` | of a `pmbus`: a signal of `hardware.yaml` for each reading of the chip, by the reading's name. Each chip that tyto plays has `vin` and `vout` (volts), `iout` (amperes), `pin` (watts) and `temp` (degrees Celsius), and takes all of them and no other |
| `shunt` | of a `pmbus` whose chip measures its current across a shunt of the board's: the shunt, 1 to 10000 micro-ohms, as the board's device tree states it. Of the chips that tyto plays, `ltc4287` needs it and the others do not take it |
| `mux` | the multiplexer of the board's the part is behind, where it is behind one |
| `controller` | of a `pldm`: the address of the controller's own endpoint, which the device writes to on the bus itself, behind a multiplexer or not, 0x08 to 0x77, held by no part of the bus or its channels |
| `firmware` | of a `pldm`: the firmware of `of` that it updates; of a `cpld-config`: the firmware kind of `of` that is the design |
| `iana` | of a `pldm`: the IANA enterprise number it tells of itself, not 0 |
| `uuid` | of a `pldm`: its UUID, 36 characters of lowercase hexadecimal in groups |
| `component` | of a `pldm`: the identifier of its one firmware component, not 0 |

A `sensor` is a part of the LM75 kind: a temperature register of nine bits in halves of a degree, rounded and kept to
-55 to 125 C, a configuration register and the two limits, which the firmware may write and which keep what it wrote until the
emulator ends. It does not answer where its signal cannot be read, as when the part that has the signal has no power. A
pointer past the last register is refused, and so is every byte written after it in that transfer.

An `eeprom` holds the FRU device as the controller's IPMI serves it, in the IPMI FRU form, and blank (0xff) after it. It
follows the device: when the device's contents change, the part holds the new ones, and what the firmware wrote is lost then, and
not before. A device longer than the part is left out with a line in the log. A node at a level whose set lists no device
of the id has no part there, with a line in the log; a node with an emulated controller cannot be moved to another level.
A write takes effect at once, round its page, and a read goes on round the whole part.

A `cpld` is a file of 256 registers read through a pointer that moves on at each byte; the firmware cannot write one. A
read answers from the file as it was at the read's start, so that one read never mixes two states of the machine. A
register the file does not name reads as 0.

A `cpld-config` is the configuration port of a MachXO2 or MachXO3 class CPLD, which a programmer writes over I2C. It also
answers three addresses above its own, where any write resets the port, so its address is at most 0x74. The design is opaque:
only its 32-bit usercode and whether it is whole are known. At the start the usercode is the machine's active version of `of`,
read as 1 to 8 hexadecimal digits (0 where it is none, with a line in the log). What is written to flash takes force when the
part configures itself again: when its own supply returns (AC restored or cycled, `of` reseated or put back), when told to
refresh, or on leaving offline programming. A power cycle of a computer alone is none of these. The machine then has
that usercode, as 8 hexadecimal digits, as the active version of `firmware`, or, where the flash was erased and not finished
(DONE not programmed, or no page written), the firmware marked failed and the version as it was. An update cut by a loss of AC
leaves it so. A blank part's port still answers, so that another attempt recovers it, and a `cpld` with the same `of` does not
answer meanwhile. Nothing else follows that the model does not say.

The port takes the sysCONFIG commands to identify, enable, erase, program, read back and finish. Busy is counted in polls of
the busy flag or of the status, not in time: an erase answers busy twice, DONE once, a page not at all. Bytes past what a
command takes are ignored. A read takes one page of 16 bytes. The user
flash, the feature row and the security commands are accepted and kept without effect. Not modelled: the SRAM, the design
stopping during offline programming and multi-page reads. The port does not answer where `of` is absent or dark.

A `clock` is a real-time clock chip, `nct3018y`, for a board whose firmware keeps its date in one. It tells the controller's
clock, the node's time and the controller's offset from it, in the years 2000 to 2099, with a weekday counted from 0 on Sunday.
A write that stops with the time registers holding a valid time makes it the controller's offset, kept through a reset and a
loss of power; a write that leaves no valid time, or is cut off, changes nothing, and the registers read the controller's clock
again. The registers hold what is written for one write only: a firmware that writes the day and the month in two writes has
each taken with the rest of the controller's date, or refused where that is no date, so a date is set as one block, as drivers
write it. The bits of the time registers that the chip ignores are ignored. Its status register always says that the battery
holds the time, its alarms, control and clock-out keep what is written and do nothing, and its part register reads 0. A recipe
with a `clock` part has no `clock` key: the two are refused together.

<!-- keys platform.RecipeMux -->

`mux` puts a part of any kind on a channel of a multiplexer of its bus, such as a PCA9548. The emulator names the channel
only where the board gives the multiplexer no name of its own. The multiplexer's address is taken on the bus and on every
channel of it; a part behind it may not take the address of a device or part on the bus itself, which answers on every channel;
and two channels may each have a part at one address.

| Key | Holds |
|---|---|
| `address` | the multiplexer's address on the bus, 0x70 to 0x77 |
| `channel` | the channel, 0 to 7 |

A `pmbus` is a power part, an efuse or a hot-swap controller, answering PMBus as its Linux driver reads it: its identity, its
readings in the chip's own format (each rounded half away from zero and held to the register's range), limits and
OPERATION, which the firmware writes and which last until the emulator ends and do nothing else, and status registers. It has
the limit registers its chip's data sheet lists. A reading past a warning or fault limit sets its status bit, which stays
until the firmware clears it and is set again while the reading stands past it. A reading that only reaches a limit is past it
for the input-voltage limits and the output under-voltage warning of an `xdp710` and the temperature limits of an `ltc4287`,
and not for any other; a limit nothing has set is crossed by no reading. The temperature warning and fault limits of an
`mp5990` start at 110 and 125 C, and those of the others where no temperature of a board reaches them. An `xdp710` keeps its
output over-voltage and input power warning limits and sets no status bit for them. A command the part has
not is refused and said in `STATUS_CML`; a reading whose signal cannot be read is refused. The part refuses its address while
`of` is absent or dark, and its status word says it is off while `of` has no power. A signal of `of` itself cannot then be
read, so what the part measures with its load off, such as its input voltage, names a signal of a component that keeps its
power. Each offers packet error checking: a write with a wrong code takes nothing and is said in `STATUS_CML`, a write without
one is taken, and a read gives the code after its data.

A `pldm` is a PLDM firmware device over MCTP on I2C, with one component. It takes the controller's writes at `address`
and writes its own frames to `controller`. It pulls an image of at most 64 MiB, counts and hashes it, and keeps none of
it; the version it was told is written into the machine by the part's firmware rule, as a flash of the controller's.
A restart of the BMC leaves the device its endpoint ID and its update, an apply under way included, and makes an image that
waits for a `controller-reset` active; a loss of AC makes it a new one.
The firmware must have an MCTP node on that bus and must be told of the endpoint; neither is done by this file alone.
For the public image with a PLDM daemon, the live test does both at the BMC's shell over SSH and updates the device
through that daemon's own path (a package in `/tmp/images`, activated over D-Bus), not through the firmware's Redfish.

<!-- keys platform.RecipeRegister -->

| Key | Holds |
|---|---|
| `at` | the register's place, 0 to 255, which no other register of the part has |
| `reads` | `presence`: 1 where the component `of` is there and 0 where it is absent or dark; `power`: 1 where the component or computer `of` is on or turning off, with a power region in the hardware's statechart; `version`: the number of the version of the active firmware that `field` names |
| `of` | the component, or for `power` the component or computer |
| `firmware` | of `version` alone: a firmware kind that the component lists |
| `field` | of `version` alone: which of the version's dotted numbers, from 0 to 3, which is 0 where it is left out; the register is 0 where the version has none such or it is over 255 |

<!-- keys platform.RecipeReady -->

| Key | Holds |
|---|---|
| `within` | how long a start may take before it is told as not ready, above 0 and at most 30m; by default `3m` |

<!-- keys platform.RecipeADC -->

| Key | Holds |
|---|---|
| `engine` | the engine, 0 or 1, none twice; required; the converters of older controllers have engine 0 alone |
| `reference` | the volts that the board has at the engine's pin for an external reference, above 0 and at most 5, as the board's device tree names a supply for it; left out where the engine measures against a reference of its own |
| `channels` | the inputs that a rail is on, at least one |

<!-- keys platform.RecipeADCChannel -->

| Key | Holds |
|---|---|
| `channel` | the input, 0 to 15, none twice in an engine; required. A converter of two engines has 0 to 7 in each, and one with an engine 1 here is of two |
| `signal` | a signal of `hardware.yaml`, whose reading in volts is the rail's |
| `ratio` | the part of the rail's volts that the board's divider leaves at the pin, above 0 and at most 1; left out, 1, for a rail with no divider |

The firmware reads each input as what the converter makes of the volts at the pin, and multiplies them back by a scale of its
own configuration. A signal that cannot be read, as when its part has no power, is 0 V at the pin. An input shows the volts of
its signal and nothing else of the board: no noise, no settling and no error of the converter.

<!-- keys platform.RecipeClock -->

| Key | Holds |
|---|---|
| `rtc` | the layout of the real-time clock's registers, by name: tyto writes `two-counter`, a time and a date counter, which takes 20 bytes from `at` |
| `at` | the physical address they start at, a whole word of the 32-bit space |

With a `clock` the firmware is given the node's time on the computer's RTC, with the controller's own offset from it, before
it runs and at each reset, written through the emulator's debug port, a socket in the controller's directory. The registers
are read every 5 seconds; a difference of 2 seconds or more that a second read confirms is a set by the firmware, and is kept
as the controller's offset across resets and AC loss. A set made less than 5 seconds before an AC loss can be lost. Where the
debug port does not answer, the log says so and the run goes on without a date. A file without `clock` gives no date: a board
whose clock is a chip on I2C keeps whatever that says.

`kcs`, `ssif` and `console` say how the host's channels are wired, and a run joins the board to them. The host has one
interface to the firmware for IPMI, and its kind follows the firmware: a `kcs` channel gives the host's VM an ISA KCS port, an
`ssif` gives it an SMBus device at that address, and a recipe with neither gives it none. Over it the host's requests reach the
firmware one at a time, and the firmware's answers go back. The node uses the same interface for the BIOS's ask (see [the
serve guide][tyto: serve.md#the-host-of-an-emulated-bmc]). The board's UART for `console` is joined to the host's console in
both directions: what the host writes to its serial console is typed at that port, and what the firmware writes to it is typed
at the host. tyto refuses a recipe whose `console` is the UART that the firmware's own console is on.

With `post-codes` the firmware gets a byte for each state of the host's POST, as a BMC that snoops the host's port 0x80 does.
The codes are those that the [`post-code`](capabilities.md#post-code) capability of the BMC's set states: `init` through the
states of POST in turn, and the captured code at the end of the boot. Each is a byte in hexadecimal, with or without `0x`; a
code that is not is left out. `off` is no code of a boot, and a set without that capability gives the firmware none.
The key says how the board is wired and what its firmware watches, which [the emulation guide][tyto: emulate.md] tells how to
find out; the emulator must have the port too.

The `lines` join the firmware's pins to the node's machine, for the computer the BMC powers. A line the file does not name is
never touched. Every line named is set before the firmware runs and again at each reset of the board, whoever made it: the
outputs to their inactive level, the inputs to what the machine holds then, the buttons released. A line is set again only
where its level changes.

The inputs that change together, as they do when the computer turns on or off, are set one at a time in the order the file
lists them, each once the emulator has answered the set before it. An input with a `delay` for its edge waits that long on
the node's clock first, from the input set before it or from the change where it is the first, and the inputs after it wait
with it; a change that comes meanwhile waits too, but an operator's press of a button is shown at once. Where a line before
it is set when its wait ends, as one of a change that came meanwhile, it waits its delay again from that line. An input with
no delay is set right behind the one before it, and an input whose level has gone back by the end of its wait is not set. A
reset of the firmware ends a wait, as every line is put at rest. A board's lines follow its power good by some milliseconds,
and a firmware may miss an edge that comes close behind another of its bank: the delays say how far apart they come. The
bound is a second, past which a firmware's watchdog for its power good would already have given up on the board.

| Line | What it does |
|---|---|
| `power-out` | the firmware's power line. With `mode: level`, asserted it orders the computer on and released it orders it off at once, however long it is held; the line also orders as it stands when it is first read after the controller is powered, at the node's start and as AC is restored, so a line that is released then orders a computer that is on off. After a reset of the firmware, a factory default or a start over, only a change of the line orders, and a computer that runs is left running. A change while the computer is in a power transition is followed as the transition ends, unless the firmware is reset or stopped first. Left out, it is the power button. A press acts where it begins: on a computer that is off it turns it on, and on one that is on it asks its OS to stop. Held 4 seconds, with the computer on or powering on and the press not the one that turned it on, it turns the computer off at once. Releasing it earlier does nothing more |
| `reset-out` | asserted, resets the computer |
| `nmi-out` | asserted, sends the computer an NMI |
| `standby-good` | asserted while the firmware runs |
| `power-good`, `sio-power-good`, `sio-on-control`, `host-ready` | asserted while the computer is on or turning off |
| `sio-s5` | asserted while the computer is off |
| `post-complete` | asserted while the computer is on and its boot has reached its last state, or on where it has no boot progress |
| `power-button`, `reset-button`, `nmi-button` | asserted while an operator's press of the button is shown: a quarter of a second for a press, five seconds for a hold of the power button. The machine does what the press asks as it would without the firmware; the firmware only sees it. A press while the firmware does not run is shown to no one, and a reset of the board ends one shown |
| `id-button` | never asserted |

The outputs are read every 20 milliseconds. The machine may refuse what an output asks, as it refuses a controller's request
for its own reasons, and the order is not given again. A pin the emulator refuses is named once in the log, by its line, and
the run goes on.

A size is a whole number of bytes, written in decimal or as `0x` and hexadecimal digits, or a whole number of `KiB`,
`MiB` or `GiB` (`64MiB`). A piece with no `length` is judged by its `at` alone when the file is checked, and against
the image's size when the storage is built. A build writes at most 16 GiB: each flash's size, and of each eMMC's pieces
the blocks that are not all zeros. Pieces of one drive may not overlap.

#### What is refused, and why

tyto builds the emulator's command line, and owns its sandbox, its sockets, its drives and its networks. The names in
the file that reach the emulator's own syntax are the board's type, the options and globals, a device's or link's driver
and bus, `i2c` buses, and the path and driver of `usb`'s hub. A name is lowercase letters, digits, `.`, `_` and `-` and
starts with a
letter or digit. A value is a bool (given as `on` or `off`), a whole number or a text of letters, digits and `.`, `:`,
`+`, `_` and `-`, at most 64 bytes. So a comma, an equals sign, a space or a control character never reaches the command
line, and a slash only in the hub's path, whose form is its own.

Anything that opens a file, socket or program of the host is refused: an option or a global's property that names a
character device, a network device, a drive, a sound backend, a file or path, a script, a descriptor, a socket, a
forwarding, a kernel, a firmware, a memory backing, an accelerator, a packet dump or a log; a driver that loads a file,
passes a host device through (VFIO, vhost, USB host or redirection, host input, Xen, TPM, smart card), keeps variables in
a file, shares a directory, or takes a character device or a list of network devices. A property is also refused by its
shape, whatever device has it: a numbered `chardev` (`chardev3`), and any that ends in `file` or starts with `pcap`.

The names follow QEMU 11.1.3. A new QEMU is first listed again: `-device help`, then `-device <driver>,help` for each
driver and each other type a global can reach, and `-machine <type>,help` for each board, each property that takes a
text, a backend's name or a link read for whether it opens anything of the host, and what does is added to the list.

A file is also refused for:

- an unknown key, at the mapping that holds it;
- a `usb` hub path outside its form, a hub driver that is missing or refused as a device's driver is, or ports outside 1
  to 7;
- a level that is no level of the controller, or is in two recipes;
- a size that is no whole number of bytes, KiB, MiB or GiB, or is out of its bound;
- a piece outside its drive or over another;
- an environment outside the boot flash, whose variables do not fit, or that sets a variable to the address of a port
  that `network` does not list;
- no serving port, or more than one;
- a line outside the list above, a pin the board has not, a pin of two lines, or a line with no `active`;
- a delay outside 0 to 1 second, or a delay on an output or a button;
- a signal, component, firmware or computer that `hardware.yaml` lacks, or a link to a controller that the topology lacks;
- an analog input of an engine or a channel left out, outside its range or in use, an engine with no channel, or a reference or a ratio
  outside its bounds;
- a part of no kind or a kind outside the list, a key that the part's kind does not take or lacks, an EEPROM of a size outside
  the list or of a FRU device that the controller's set at a level that the recipe holds for does not list, a register
  outside 0 to 255 or in use,
  and a read outside the list.

What is not in the file: no path, no image and no emulator program. Those are given when serving, so the same file serves
on any machine and the image's bytes never enter the roost.

A recipe, whose example is the file of a public image: `ast2600-default-image`, which the
[v11.01 release of AspeedTech-BMC/openbmc](https://github.com/AspeedTech-BMC/openbmc/releases/tag/v11.01) publishes, an
OpenBMC build for the AST2600 evaluation board. Its boot arguments put the controller's own console on `ttyS4`, while
`console: ttyS2` is the port the host's console would arrive on: two ports, not one named twice.

```yaml
apiVersion: roost/v1
kind: Emulation
recipes:
  - levels: ["v11.01"]
    images: [{sha256: "78edb5c2b18c3fc253a035d324594f0b4df13c9f292867e8f7bbdde9ad3fc72f"}]
    machine: {type: ast2600-evb}
    storage:
      - {as: flash, size: 64MiB, pieces: [{at: 0}]}          # the image fills the boot flash
    environment:
      at: 0x140000
      size: 128KiB
      set:
        bootargs: console=ttyS4,115200n8 root=/dev/ram rw
        loadaddr: "0x83000000"
        bootcmd: "bootm start && bootm loados && bootm ramdisk && bootm fdt && bootm prep && bootm go"
        ethaddr: {mac: eth0}
        eth1addr: {mac: eth1}
    network: [{port: eth0, serves: true}, {port: eth1}]
    lines:
      power-out: {pin: gpioG0, active: low}
      reset-out: {pin: gpioG1, active: low}
      power-good: {pin: gpioG4, active: high}
      sio-power-good: {pin: gpioG5, active: high, delay: {assert: 20ms, deassert: 20ms}}   # 20 ms behind the line before it
    kcs: 3
    console: ttyS2
    i2c:
      - {bus: aspeed.i2c.bus.4, address: 0x4a, kind: sensor, signal: gpu1.temp}
    ready: {within: 3m}
```

### `pci/<computer>/<name>.yaml`

`kind: PCILayout`. Optional. The PCI functions that the operating system of a computer of `hardware.yaml` sees, and how they
hang together, at one level of the firmware they depend on. [`roost pci`](cli.md#roost-pci) makes it from listings taken on
the machine; it is made again rather than edited. The same command compares listings with one that is there.
tyto shows it to a guest that it runs as the computer's host, where the run's settings ask for it.

```yaml
apiVersion: roost/v1
kind: PCILayout
source:
  from: an invented server
  listings: [{form: functions, sha256: 5f0c...e1}]
firmware: {bios.fw: "1.2"}
functions:
  - {address: "0000:00:01.0", root: "0000:00", bus: "01", id: "aaaa:0001", class: "060400", numa: 0, unsaid: [subsystem, revision, link, maxLink]}
  - {address: "0000:01:00.0", parent: "0000:00:01.0", id: "bbbb:0002", class: "020000", numa: 0, part: nic1, unsaid: [subsystem, revision, link, maxLink]}
```

<!-- keys platform.PCILayout -->

| Key | Holds |
|---|---|
| `source` | what it was made of |
| `firmware` | the version of each firmware it is for, keyed as a bundle's `components`; each names firmware some component has |
| `functions` | the functions, at least one |

A bundle has the layout whose every version is one that the bundle states. A layout with no `firmware` is for every bundle.
Two layouts of a computer must give one firmware different versions, so that no bundle can have both: a layout with no
`firmware` is therefore the computer's only one. A layout no bundle has yet is kept.

<!-- keys platform.PCISource -->

| Key | Holds |
|---|---|
| `from` | where the listings were taken, in at most 512 bytes; it names no site and no host |
| `listings` | the listings, 1 to 16 |

<!-- keys platform.PCIListing -->

| Key | Holds |
|---|---|
| `form` | `functions`, `paths` or `lspci`, as the command's help describes them |
| `sha256` | the SHA-256 of the listing's bytes, 64 lower-case hex digits |

<!-- keys platform.PCIFunction -->

| Key | Holds |
|---|---|
| `address` | the function's address, `<domain>:<bus>:<device>.<function>`, in lower-case hexadecimal as every number here but `numa` and a link's |
| `parent` | the address of the bridge it is behind |
| `root` | the root bus it is below, `<domain>:<bus>`, for a function with no `parent`: on that bus itself, or, where its own bus is another, behind a bridge that is not known or, as a virtual function of an endpoint of the root complex may be, on a bus that no bridge leads to |
| `bus` | on a bridge, the bus on its far side; `"00"` where none is configured |
| `id` | the vendor and the device, `<vendor>:<device>`; required |
| `class` | the base class, subclass and programming interface, six digits; required |
| `subsystem` | the subsystem's vendor and device; `"0000:0000"` where it has none |
| `revision` | the revision |
| `numa` | the NUMA node; `none` where the kernel knows none |
| `link` | the PCI Express link as trained |
| `maxLink` | the link the function is capable of |
| `part` | the component of `hardware.yaml` that it is a function of, where that is known; it is given to `roost pci`, as no listing has it |
| `unsaid` | the keys that no listing gave a value for |

<!-- keys pci.Link -->

| Key | Holds |
|---|---|
| `width` | the lanes, 0 to 63; 0 where the link is down |
| `speed` | the transfer rate, as `2.5GT/s` or `32GT/s`; left out where the link is down, or the listing calls it unknown |

**What is not known is written down.** `unsaid` lists exactly the keys among `root`, `parent`, `bus`, `subsystem`, `revision`,
`numa`, `link` and `maxLink` that the function lacks, in that order. `root` is not lacking beside a `parent`, `parent` is not
lacking on a root's own bus, and `bus` is lacking on a bridge alone. So a missing key is never read as a zero, and nothing is
filled in unnoticed. A parent is written only on proof: a path in sysfs, or a bridge that says which bus is on its far side.
So is that `bus`: the bridge says it, or it is the lowest of what the paths show behind the bridge. There may be more than one,
as virtual functions can go past the bus of their card. `roost pci` refuses listings that show a function behind a bridge on a
bus below the one that the bridge says.
The order of bus numbers proves nothing, nor does it that only one bridge is left, since a listing may leave functions out.

**A bridge that names a `part` can break.** While that part is broken, it takes from the host every function that is behind it,
at any depth, in a simulator that goes by the layout. A component's `board` says what carries it and whose seating it follows,
which is another matter: a part behind a bridge need not be on its board.

**What is one unit's has no key** in a layout: serial numbers, vital product data and network addresses. A controller's set binds
[those of a part](#the-identity-of-a-part) where the BMC shows them. Nor has what the running system
chose, as drivers and memory ranges.

A layout is refused for:

- a computer that `hardware.yaml` does not have, or a `part` or firmware that it has no component for;
- a second layout of the computer that a bundle could have together with the first;
- a function with no `id` or `class`, or whose `unsaid` is not what it lacks;
- a function given twice;
- a parent that is not among the functions, or that is no bridge (class `0604` or `0609`);
- a function with both a `parent` and a `root`, or a `bus` on one that is no bridge;
- a bus under two bridges: two functions of one bus with different parents, two bridges with one `bus`, or a function on
  a bridge's `bus` whose parent is another;
- a parent of another domain, or on a bus that is not lower than the function's own, a root above its function's bus, or a
  `bus` not above the bridge's own: bus numbers rise on the way down, so this refuses every cycle;
- a link of more than 63 lanes, or a speed with no lanes.

## Machines: `machines/*.yaml`

`kind: Machine`. A machine is plain data: the resources a BMC serves and the way it answers, from which a test builds
its fixture. A set's primary capture may name one, so it is also the capture a platform tree models. A resource,
failure or edit with a condition (`when`) is there only in the variants whose switches meet it.

<!-- keys machinefile.Machine -->

| Key | Holds |
|---|---|
| `family` | its family, the roost's or the built-in one |
| `platform` | the platform tree that models it; optional |
| `platformId` | the platform id a capture of it records |
| `switches` | the names of its variants, at most 16; each a lower-case letter, then up to 31 letters, digits or `-` |
| `identity` | the identifying values its bodies hold |
| `styles` | how each style writes its answers, by a name the machine picks and its resources name in `style` |
| `errors` | the error forms its answers name, by name |
| `errorCodes` | the error object's codes |
| `answers` | its answers to what is not a resource |
| `hostOff` | the machine with its host off |
| `resources` | its resources |
| `failures` | paths it answers with an error |

<!-- keys machinefile.Identity -->

| Key | Holds |
|---|---|
| `class` | `account`, `cert`, `freetext`, `ip`, `mac`, `name`, `secret`, `serial`, `session`, `timestamp` or `uuid` |
| `value` | a value of that class |

A header is `[name, value]`, or `[name, value, mark]` for one written only on a resource whose `marks` hold the mark.
A value that is exactly a fill is filled in as the answer is written. A style's headers take `${type}`, `${length}`,
`${allow}`, `${link}`, `${date}` and `${skewed}`, and `${etag}` where the style has an `etag`. An error form's take
`${type}`, `${length}` and `${date}`. A header put first (`first`) takes none. A value holding `${` anywhere that is not
exactly a fill its place takes is refused, so that a fill added later never changes what a header written now means.
Each part is at most 256 bytes.

<!-- keys machinefile.AnswerStyle -->

| Key | Holds |
|---|---|
| `encoding` | `compact` (the default), `sorted` (every object by member name) or `indented` |
| `indent` | the spaces of `indented`, 1 to 8; two where left out. A zero is refused: leave the key out for the default |
| `etag` | its ETag; none where not given |
| `contentType` | its content type |
| `headers` | its 200's head, in order |
| `skew` | how far behind its true time its `Date` runs, where a header is `${skewed}`; none where not given |

<!-- keys machinefile.Skew -->

| Key | Holds |
|---|---|
| `behind` | at least this far behind, a duration in whole seconds such as `3s`; none where not given |
| `spread` | and up to this much more, in whole seconds; none where not given |

<!-- keys machinefile.ETag -->

| Key | Holds |
|---|---|
| `digits` | the hex digits, 1 to 64, of a hash of the body |
| `withPath` | true: the hash covers the path and the body |
| `seeded` | true: drawn from the seed, not hashed |
| `upper` | true: upper-case digits |
| `quoted` | true: in quotes |
| `weak` | true: weak, `W/"..."`; needs `quoted` |
| `inBody` | true: the body carries it as `@odata.etag`; ignored when `seeded` |

<!-- keys machinefile.ErrorForm -->

| Key | Holds |
|---|---|
| `contentType` | its content type |
| `headers` | its head, in order |
| `body` | its body where an answer gives none; at most 4 KiB |

<!-- keys machinefile.ErrorCodes -->

| Key | Holds |
|---|---|
| `code` | the prefix of the error object's code |
| `messageId` | the prefix of each message's id |
| `message` | the error object's message |

<!-- keys machinefile.Answers -->

| Key | Holds |
|---|---|
| `unauthorized` | the answer to a request with no good credentials |
| `missing` | the answer to a path it does not have, by the prefix it falls under; the first that matches |
| `select` | the members a `$select` answers with |
| `top` | the answer to a `$top` |
| `only` | true: `only` is answered |
| `expand` | true: `$expand` is answered |
| `notModified` | the paths a matching `If-None-Match` answers 304, and its form |

<!-- keys machinefile.Answers.missing -->

| Key | Holds |
|---|---|
| `under` | a path prefix; `""` for every path |
| `form` | an error form of `errors` |

<!-- keys machinefile.Answers.notModified -->

| Key | Holds |
|---|---|
| `form` | an error form of `errors` |
| `paths` | the paths |

An answer's error object names a code and a message of the Base registry, both required, with the message's
arguments; `${path}` in an argument is the path asked for, and any other `${name}` in one is refused.

<!-- keys machinefile.ErrorObject -->

| Key | Holds |
|---|---|
| `code` | the code's own part, after the prefix the machine's `errorCodes.code` gives |
| `messageId` | the message, by its own name in the DMTF Base registry, such as `GeneralError`; the prefix the machine's `errorCodes.messageId` gives goes before it |
| `args` | the message's arguments, in order, each as written |

<!-- keys machinefile.Answer -->

| Key | Holds |
|---|---|
| `status` | the HTTP status; for `unauthorized` and `top`, 100 to 599 and needed |
| `form` | an error form of `errors` |
| `body` | a body as given |
| `error` | an error object, as above |
| `first` | headers `[name, value]` put first, with no fills |

<!-- keys machinefile.HostOff -->

| Key | Holds |
|---|---|
| `dark` | the styles that go dark, each one of `styles` |
| `status` | the status their resources answer while dark, 400 to 599; needed |
| `form` | the error form they answer in |
| `edits` | changes to what still answers |

<!-- keys machinefile.HostOff.edits -->

| Key | Holds |
|---|---|
| `when` | its condition |
| `path` | the resource: one with a `body` or a `collection`, of a style that is not in `dark` |
| `pointer` | the JSON Pointer within it; where left out, `value` is the whole body, an object |
| `value` | the value written there, as YAML |

A resource has exactly one of `body`, `text` and `collection`; `build` needs a `body`.

<!-- keys machinefile.Resource -->

| Key | Holds |
|---|---|
| `when` | its condition: switches, each on, or off after a `!` |
| `path` | its path under `/redfish`, with no empty, dot or escaped segment, query or fragment |
| `style` | the style that writes it, one of `styles` |
| `allow` | its `Allow` header |
| `marks` | marks that turn on marked headers; at most 8 |
| `build` | the DMTF schema whose builder writes the body's head, as `ComputerSystem` |
| `version` | the schema version, as `v1_20_0`; read with `build` alone |
| `body` | the body, a JSON object as YAML |
| `text` | a body that is not JSON |
| `contentType` | its content type, over the style's where given; an empty string is refused |
| `collection` | a resource collection |

<!-- keys machinefile.Collection -->

| Key | Holds |
|---|---|
| `type` | the collection's DMTF type, as `SessionCollection` |
| `name` | its `Name` |
| `members` | its members' paths, in order |
| `undescribed` | true: it has no `Description`; otherwise its `Description` is its name |

<!-- keys machinefile.Failure -->

| Key | Holds |
|---|---|
| `when` | its condition |
| `path` | the path |
| `status` | the HTTP status, 400 to 599; needed |
| `form` | an error form of `errors` |
| `body` | a body as given |
| `error` | an error object, as for an answer |

A machine is refused when it names a family that the roost does not have and is not built in, or a platform tree the
roost does not have,
and when a name it uses is not declared, two resources or failures take one path in one variant, or a short field or
body is over its bound.

### What a machine offers a scenario

`roost check` and the scenario runner derive what each machine offers, so that a scenario runs only where it can:

- every capability that a set of its platform tree switches on, in any bundle;
- `divergences`, where the tree's register lists one;
- `firmware-steps`, where the tree has a `firmware-steps.yaml`;
- `relay` when its family relays one controller, `relays` when it relays two or more;
- `host-off`, when it has `hostOff`;
- `ipmi`, where a set of its platform tree has an `ipmi` block, in any bundle;
- `ports`, `sensors` and `metric-report`, when a resource it has with every switch off is built as `Port`, `Sensor`
  or `MetricReport`.

A case written for one relay never runs on a machine with several.

A scenario that takes the act `desync-arm` or `desync-clear` must have `desync` in its `needs`, and one that takes
`update-expect`, `update-expect-clear`, `update-refuse`, `update-refuse-clear`, `update-stall` or `update-stall-clear` must
have `firmware-update`; `roost check`
refuses it otherwise.

## Racks: `racks/*.yaml`

`kind: Rack`. Optional. What stands in a rack of one build, however many of it there are. [The rules](#layoutyaml) of lengths, ranges
and `from` are those of a layout.

```yaml
apiVersion: roost/v1
kind: Rack
from: invented
size: [600, 2300, 1200]
units: 48
foot: 90
inset: 100
door: {depth: 130}
slots:
  cdu: {platform: cdu, unit: 1}
  "tray-{1..18}": {platform: tray, unit: 8}
  "leaf-{1..2}": {platform: leaf, unit: 40, faces: rear}
manifolds:
  main: {fedBy: cdu, serves: ["tray-{1..18}"]}
```

<!-- keys layoutfile.rackForm -->

| Key | Holds |
|---|---|
| `from`, `after` | as in a layout |
| `size` | the width, the height and the depth of the rack without its door; required |
| `units` | how many units it has; required |
| `pitch` | the height of a unit, by default 44.45, which is 1.75 in |
| `foot` | from the floor to unit 1, by default 0 |
| `inset` | from the front of the rack to those of its machines, by default 0; for one that faces the rear, from the rear |
| `door` | that it has a cooled rear door, `{}` where nothing else is known of it; without the key it has none |
| `physics` | how the rack lets air by, for a program that works out its heat; see [below](#the-physics-of-racks-and-halls) |
| `slots` | what stands in it, by name; required, and `{}` for an empty rack |
| `manifolds` | what brings a coolant to its machines, by name |

<!-- keys layoutfile.doorForm -->

| Key | Holds |
|---|---|
| `depth` | how much deeper the door makes the rack, where that is known |
| `from` | where the numbers below come from, one of the words of `from`; required with any of them |
| `coil` | its exchanger; required with `from` |
| `stores` | the J/K of its metal and the water in it, above 0; required with `from` |
| `drag` | what it costs the air, two numbers of 0 or more, not both 0: Pa at a flow V in m3/s, the first times V and the second times V squared; required with `from` |
| `bypass` | the part of the air that passes beside the coil, 0 or more and below 1, by default 0 |
| `push` | the Pa that its fans add at full speed, by default 0, which is a passive door |
| `fans` | the W that they draw at full speed, by default 0 |
| `passes` | the l/min of water that it lets pass at 1 kPa, by default 0 |

<!-- keys take.CoilForm -->

| Key | Holds |
|---|---|
| `ua` | W/K at the two flows, above 0; or `watts` and `difference` in its place |
| `watts` | the W that it passes at the two flows, above 0 |
| `difference` | the K between what comes in on the two sides, for those watts, above 0 |
| `flow` | the m3/min of air at which that holds; required, above 0 |
| `water` | the l/min of water at which that holds; required, above 0 |
| `exponent` | that of the flow on the side of the air, 0 to 1, by default 0.7 |
| `waterExponent` | the same of the water, by default 0.7 |
| `waterPart` | the part of its resistance that is on the side of the water, 0 or more and below 1, by default 0.5 |

The name of a slot or a manifold begins with a letter, and is not `door`: by that name a file that says what feeds what, as a site's,
can mean the door of a rack where it would name one of its manifolds. No slot has the name of a manifold either. A rack may have a door and a manifold. What feeds a door is not
said here.

<!-- keys layoutfile.slotForm -->

| Key | Holds |
|---|---|
| `platform` | the platform tree of the machine; without it and `device` the slot holds a thing that is none, as a patch panel |
| `device` | the [device](#devices-devicesyaml) that the slot holds, in place of a machine |
| `unit` | the lowest unit, of the first of a range, from 1 at the bottom; required |
| `units` | its height, only and always where no layout of a platform tells it, as for a device |
| `step` | for a range alone: the units from one to the next, by default the height |
| `faces` | the side of the rack that its own front looks to, `front` by default, or `rear` |

A machine fills as many units as the height of its layout needs at the rack's `pitch`, with 2 mm forgiven. It stands midway between
the sides. A unit holds one thing: two machines side by side in it, or one behind the other, cannot be said. What has no layout is taken to fill all that its units give, and a machine or a device with none to breathe at its front, the
side that `faces` says.

<!-- keys layoutfile.manifoldForm -->

| Key | Holds |
|---|---|
| `serves` | the slots on it, each beside the others; required |
| `fedBy` | the slot whose machine sends the coolant round; without it that comes from outside of the rack |
| `drop` | what its pipes cost the coolant, only in a rack with `physics`; without it nothing |

<!-- keys take.DropForm -->

| Key | Holds |
|---|---|
| `flow` | l/min, above 0; required |
| `drop` | the kPa that are lost at that flow, above 0; required |

The streams of a machine that a manifold feeds are those of its `liquid` with no `cooledBy`, and those that the feeding machine sends
round are the ones with it, so no file names a stream of another. A device is fed where it has a circuit of `coolant`, and feeds
no manifold.

A rack is refused for a platform that the roost does not have; a unit that two slots use, or one past the units of the rack; a machine
that is wider or deeper than the rack has room for; more units than its height holds; a slot on two manifolds, or on one though its
layout has no `liquid` from outside, or whose device has no `coolant`; a slot with both a `platform` and a `device`, or a
device that the roost does not have; a `fedBy` whose machine has no stream that is `cooledBy` something; and
units that feed each other. `roost check` prints a
notice of machines that take a coolant, send none and are on no manifold.

## Halls: `halls/*.yaml`

`kind: Hall`. Optional. Where the rows of a hall stand, which way they face, which aisles are contained and which rows or racks make a pod.

```yaml
apiVersion: roost/v1
kind: Hall
from: invented
size: [9000, 3500, 12000]
rows:
  "row-{1,3}": {at: [1500, 1800], step: [0, 4800], faces: south, racks: {"{1..8}": gpu-rack}}
  "row-{2,4}": {at: [1500, 4200], step: [0, 4800], faces: north, racks: {"{1..8}": gpu-rack}}
aisles:
  "hot-{1..2}": {contains: hot, rows: ["row-{1,3}", "row-{2,4}"]}
```

<!-- keys layoutfile.hallForm -->

| Key | Holds |
|---|---|
| `from`, `after` | as in a layout |
| `size` | the width, the height and the depth of the hall; required |
| `rows` | the rows of racks, by name; required, and `{}` for an empty hall |
| `aisles` | the aisles that are contained, by name; all else is one open room |
| `pods` | the pods, by name; what is in none of them is the hall's |
| `physics` | the air of the hall, for a program that works out its heat; see [below](#the-physics-of-racks-and-halls) |

<!-- keys layoutfile.rowForm -->

| Key | Holds |
|---|---|
| `at` | the south-west corner of the row on the floor, east and north; required |
| `step` | for a range alone, and required there: the way to the next row |
| `faces` | the side that the fronts of its racks look to: `north`, `south`, `east` or `west`; required |
| `racks` | which rack has which numbers in the row, as `{"{1..3,5}": gpu-rack, "4": net-rack}`: from 1 on, with no gap; required |
| `gap` | between two racks, by default 0 |

Racks stand side by side by their width, number 1 at the west or the south end whichever way they face, and with their fronts in one
line.

<!-- keys layoutfile.aisleForm -->

| Key | Holds |
|---|---|
| `contains` | `hot`, between two rows that turn their rears to each other, or `cold`, between two that turn their fronts |
| `rows` | the two rows that it lies between; for a range of aisles, a range of as many rows each |

<!-- keys layoutfile.podForm -->

| Key | Holds |
|---|---|
| `rows` | the rows of the pod, as `["row-{1,2}"]`; at least one |
| `aisle` | the contained aisle that they stand at, each row one of its two; left out for rows that stand at none |
| `racks` | in place of `rows` and `aisle`: places where racks stand, as `["row-7/1"]`, ranges as elsewhere |

A pod is what a program that simulates a large hall may split it by; in a fat tree network it is a set of leaves. Usually it is two
rows that face one contained cold aisle, so that its machines draw from the aisle and blow into the hall:

```yaml
pods:
  p1: {rows: [row-1, row-2], aisle: cold-1}
```

A pod may be one of the two rows, and its aisle a hot one, which its machines blow into while they draw from the hall. A pod has
every rack of its rows, also one that stands past the end of its aisle, which breathes the open room. A row is in one pod at
most, and so is an aisle. What is in no pod is the hall's. A hall without `pods` has none.

The levels of a site are device, rack, row, pod, hall. A pod may also be rows on the open floor, which stand at no contained
aisle, or racks by themselves, such as one rack that is cooled by a liquid:

```yaml
pods:
  open: {rows: [row-5, row-6]}
  nvl: {racks: [row-7/1]}
```

A rack by itself is in one pod at most, is in no row that a pod has, and stands at no contained aisle that a pod has.

A hot aisle, a cold one and none, each with racks with a door and without, may all be in one hall. Which aisle a machine breathes and
which it blows into follows from `faces`, `airflow` and `aisles`, and is not written.

An aisle is as long as both of its rows stand along it. A rack is at the aisle that it stands along, the one that it has more of where
there are two, and one beyond the end of the aisle is in the open room. So a long row may have an aisle for each of two short ones across
from it.

A hall is refused for a rack that the roost does not have; racks that overlap or leave the hall; an aisle whose rows do not both turn
that side to each other, do not stand across from each other or have a rack between them; two aisles that meet at one side of a row; a pod
with no row or rack, with a row or an aisle that the hall does not have, with a row that does not stand at its aisle or, without an
aisle, stands at a contained one, with `racks` beside `rows` or an `aisle`, with a place where no rack stands or one that
another pod has a claim on; and a row or an aisle in
two pods. Where aisles are in pods, `roost check` prints a notice of the contained aisles that none has. `roost
check` also prints a notice of a machine that takes its air from a contained hot aisle or blows it into a contained cold one, as a switch
does that was not turned round.

## The physics of racks and halls

Optional, and read by programs that work out the heat of a hall; no command of roost works anything out from it. The numbers of a
machine are in the [physics](#physics) of its hardware file, and those of a device in its file. Here are those of what they stand
in. Air is in m3/min, at 1 Pa where it finds a way of its own, coolant and water in l/min, and the rest in W, W/K, J/K, Pa, kPa,
m3 and mm. Each block has a `from`, and a `door`'s is its own. What a file leaves out is listed in `filled` of `roost layout
--json`, with its place and the value that it is taken to be; `roost check` prints a notice of a block whose `from` is
`invented`. A rack or a hall without these keys reads as it did.

```yaml
# racks/*.yaml
physics: {from: invented, leak: 0.9, gap: 0.15, hotShare: 0.1}
door: {depth: 130, from: invented, coil: {ua: 1500, flow: 60, water: 40}, stores: 40000, drag: [2.5, 6], passes: 6}
manifolds:
  main: {serves: ["tray-{1..4}"], drop: {flow: 24, drop: 15}}
# halls/*.yaml
physics:
  from: invented
  volume: 110
  structure: {stores: 4000000, passes: 1500}
  ceiling: {volume: 20, leak: 60}
  aisles:
    hot-1: {leak: 1.8, opening: 120}
    "row-{1,2}/front": {opening: 120}
```

<!-- keys layoutfile.rackPhysicsForm -->

| Key | Holds |
|---|---|
| `from` | required |
| `leak` | the air that gets past the machines at 1 Pa, by default 0.96 |
| `gap` | the air through the place of a machine that is out, at 1 Pa, by default 0 |
| `hotShare` | the part of what the machines breathe that comes round the row from the hot side while no aisle beside the rack is contained, 0 to 1, by default 0.2 |
| `byMix` | that part grows as less air is supplied; else it stays |

<!-- keys layoutfile.hallPhysicsForm -->

| Key | Holds |
|---|---|
| `from` | required |
| `volume` | the m3 of the open room; required, above 0 |
| `layers` | into how many layers by height the air of the aisles and of the open room is taken apart, a whole number from 1 to 8, by default 3: a choice and no measurement, so it is not listed as filled in. With 1 an aisle and the room have one temperature each |
| `stack` | the part of the heat that a device sheds past its stream which goes into the air that the device right above it in the rack takes in, 0 to 1, by default 0.5: invented. With 0 all of it goes to the room |
| `structure` | what warms and cools with the air: racks, floor, coils |
| `floor` | the space that the air handlers blow into; without it the room |
| `ceiling` | the space that they draw from; without it the room |
| `aisles` | what an aisle has beyond its place, by the name of a contained aisle, or by a side of a row, as `row-1/front` or `row-1/rear` |

<!-- keys layoutfile.structureForm -->

| Key | Holds |
|---|---|
| `stores` | J/K, by default 0 |
| `passes` | W/K from the air, by default 0 |

<!-- keys layoutfile.plenumForm -->

| Key | Holds |
|---|---|
| `volume` | m3; required, above 0 |
| `leak` | the air that leaks to the room at 1 Pa, by default 0 |

<!-- keys layoutfile.aisleAirForm -->

| Key | Holds |
|---|---|
| `leak` | of a contained aisle alone: the air through its gaps to the room at 1 Pa, by default 0 |
| `opening` | the air through its tiles from the floor, or its grilles to the ceiling, at 1 Pa, by default 0 |
| `holds` | of a contained aisle alone: the pressure against the room, Pa, above 0, either way, up to which its containment stays closed; left out, it never gives way |
| `depth` | of a side of a row alone: how far from the row its air reaches, in mm, by default 1200 |

Every aisle is there, whether the file names it or not: each contained one, and each side of a row that has a rack in the open
room. What follows from the layout is not written, and `roost layout --json` tells it for each: whether it is contained; whether it
is `cold`, which machines breathe from, or `hot`; and its volume. That of a contained aisle is its box, and that of a side is the
width times the height of each rack that stands open there, times its depth. The front of a row is its cold side, unless more of
its machines breathe from the rear of their racks than from the front.

A block is refused for a number that is left out where no other can stand for it, or out of range; a coil with both `ua` and
`watts` and `difference`, or neither; a `drop` in a rack with no `physics`; and in `aisles` for an aisle or a row that the hall
does not have, a side of a row with no rack in the open room, a `depth` of a contained aisle, a `leak` or `holds` of a side, and a `holds` of 0 or below. What only an
equation shows, as an exchanger that cannot pass what is said of it, is for the program that has the equations to refuse.

## SNMP tables: `snmp/*.yaml`

`kind: SNMPTable`, one file for each table. A table says which objects a thing of a simulation shows by SNMP: which
member of the thing's JSON document each shows, and what setting it does. It knows no kind of thing. The one that reads it
gives it the document and does the acts, so what an operator can do, a table can offer. `roost check` reads every table.

The [test roost](../../testing/roost)'s `snmp/strip.yaml` is a strip with switched outlets. It is invented, objects and
all: it is no maker's MIB, and its numbers are those that RFC 5612 keeps for examples.

<!-- keys snmpfile.Table -->

| Key | Holds |
|---|---|
| `from` | required |
| `objects` | by OID, what is there once: the whole OID of the instance, as `1.3.6.1.2.1.1.5.0` |
| `tables` | by OID, what has rows |

An OID is 2 to 128 numbers of 32 bits with dots between them, the first 0 to 2, and no dot in front; that of a table has at
most 120. None of a file is another's or lies within it. A file has an object or a table at least.

The OID of what is there once ends in `.0`. `roost check` prints a notice of one of `objects` that does not, but for cells of
a table that are written out: two or more columns of one row, right below an entry `.1`.

<!-- keys snmpfile.Rows -->

| Key | Holds |
|---|---|
| `name` | a name, which nothing else of the file has |
| `each` | a JSON pointer to a list, whose rows count from 1, or to an object, whose rows go by their keys |
| `columns` | by column number from 1, each an object. The instance of column c and row i is at the table's OID, then .1.c.i |

<!-- keys snmpfile.Object -->

| Key | Holds |
|---|---|
| `name` | required: a name, which nothing else of the file has |
| `type` | `integer`, `gauge`, `counter`, `counter64`, `ticks`, `text` or `oid` |
| `value` | what is shown as it is written. In it `{name}` is the thing's name, and in a column `{index}` is the row. Of ticks it may be `{uptime}` |
| `read` | a JSON pointer into the thing's document; in a column, from the row, with no `/` in front. What is not there, or null, has no instance |
| `count` | a pointer to a list or an object whose members are counted, for an `integer` or a `gauge` |
| `times` | a factor above 0 from what is read to the integer that is shown, by default 1 |
| `words` | what is read, as text, to the integer that shows it, for an `integer` without `times`: `{true: 1, false: 2}`. A boolean is read as `true` or `false`, and `True`, `TRUE`, `False` and `FALSE` are refused. A value in no word has no instance |
| `write` | by the number that an `integer` is set to, 1 to 8 acts. Without it the object is read only, and a number that it does not name is refused |

An object has one of `value`, `read` and `count`. Texts and pointers are at most 255 bytes.

<!-- keys snmpfile.Act -->

| Key | Holds |
|---|---|
| `do` | the word of an act of the operator, as `feed-off` |
| `body` | its body. In its texts `{name}` is the thing's name, `{index}` the row of a column and `{value}` the number that was set |
| `after` | how long after the request it is done, as `5s`, at most `1h`, or `"{cycle}"`, the thing's power cycle time, which the program that shows the thing gives; left out, at once |

The acts of one request are done all or none.

### What an agent sees

`platform/snmpview` shows a thing through its table; the program that does so gives it the document and does the acts.

- A row of a list has its place, from 1, as its index. A row of an object has its key, as SNMP writes a text as an index:
  its length and then its bytes. A key that would make an OID of more than 128 parts has no row. `{index}` is the place or
  the key, and of an `integer` or a `gauge` a key that is no number has no instance.
- What is missing, is null, or is of another shape than the type takes has no instance: a number is taken from a number, a
  `text` from a text, an `oid` from a text that is an OID, and a count from a list or an object.
- A number is multiplied by `times` and then rounded to the nearest, halves away from 0. One out of the type's range shows
  the end of the range, counters too. `{uptime}` starts over from 0 after 2^32 hundredths of a second, as TimeTicks do.
- A word is looked for as the text `true` or `false`, as the text itself, or as the number written out.
- A SET is refused as a whole at its first binding that cannot be done: `notWritable` without `write`, then `wrongType`
  for what is no integer, `wrongValue` for a number that `write` does not name, and `noCreation` where there is no
  instance. If the operator will not have the acts, it is `inconsistentValue`, or `notWritable` where the operator says
  that what they are for cannot be written.

## Devices: `devices/*.yaml`

`kind: Device`, a file for each thing that has physics and is no emulated machine, such as a server that only takes its place in
a rack. Its keys, beside `apiVersion` and `kind`, are those of [physics](#physics), with their units and defaults, and it is a
block that names no signal. What it comes to says so, and gives its feeds by the numbers of its cords.

```yaml
apiVersion: roost/v1
kind: Device
from: invented
parts:
  "cpu{1..2}": {idle: 60, busy: 180, stores: 400, within: 0.05, passes: 10, toAir: 0.3, limit: 95}
movers: {"fan{1..4}": {still: 1, turning: 15}}
supplies:
  psu1: {rated: 2000, loss: [0.01, 0.02, 0.03], stores: 500, passes: 5}
  psu2: {cord: 2, rated: 2000, loss: [0.01, 0.02, 0.03], stores: 500, passes: 5}
air:
  inletLimit: 25
  streams:
    main: {full: 6, past: ["fan{1..4}", "cpu{1..2}", "psu{1..2}"]}
```

It differs from the block of a hardware file in this:

- Any name may be a part, a mover or a supply, as there is no hardware to hold it to: it has the form of a name in the layout.
- There is no layout, so each stream states its `past`.
- `limit` of a part, `inletLimit` of the air and `cord` of a supply are stated here. Cords are 1 to their number, and `feeds`
  names them as `"1"`, `"2"`.
- A signal anywhere, and `while`, are refused.

`devices/node.yaml` and `devices/tray.yaml` of the [test roost](../../testing/roost) are two, with invented numbers.

## Plants: `plants/*.yaml`

`kind: Plant`. What carries power, cools and caps: feeds and PDUs, loops of coolant, the air handlers of halls, programs that
cap, jobs and probes, with the kinds that give their numbers, and which racks and devices stand there. It is read by programs
that simulate a site, as a file or [resolved](#a-plant-resolved). The [guide](../guides/plants.md) builds one in steps.

Units are those of [the physics of racks and halls](#the-physics-of-racks-and-halls): m3/min of air, l/min of coolant and water,
C, K, W, W/K, J/K, V, Pa, kPa, l, mm and s. Every number is finite, and an amount is at most 1e9, a flow of air 6e7.

- A name may hold a range, as [in a layout](#layoutyaml). In an entry whose name has one, a reference with a range of
  as many pairs with it in order: `"whip-{1..4}": {on: "row-{1..4}"}`. A reference without a range is the same for all. A list, as
  `of` and `feeds`, takes each name that its ranges stand for.
- A file may be 64 KiB, and its names stand for at most 65536 in all.
- `from` is required where a block states numbers of its own: in every kind, in a feed that has a breaker, loss, switch or
  generator, in a job, and in a program that caps whose `limit`, `floor` or `most` is written. What a switch, a set point or a
  speed is set to is a choice, and has none. `roost` lists each number that the file leaves out, with its place and value, and
  notes each block whose `from` is `invented`.
- A feed is named by its name, and `""` or no key is the mains. A PDU makes feeds of its own: an outlet is `a1/5`, numbered from 1
  bank by bank, and a bank `a1/bank1`. One outlet has one thing on it. The cord of a pump or a chiller may name the PDU, which
  gives it an outlet that is free; every other user of an outlet names it. The outlets that are named are taken first. Each
  cord that names only the PDU then gets the lowest free outlet of the bank that has the most free ones, the first such bank on
  a tie, so that the banks fill by turns; without banks it is the lowest free outlet of all.

<!-- keys plantfile.plantForm -->

| Key | Holds |
|---|---|
| `kinds` | the numbers of what the others name, [below](#kinds-of-a-plant) |
| `feeds` | by name, what carries power |
| `pdus` | by name, the PDUs |
| `loops` | by name, the loops of coolant |
| `halls` | by name, what cools the air of each hall |
| `capping` | by name, the programs that hold devices under a limit |
| `jobs` | by name, the jobs whose load goes up and down |
| `probes` | by name, what reads a temperature, a pressure or a flow somewhere |
| `stands` | which racks and devices are there, [below](#what-stands-there); a program that says so itself replaces it whole |

### Kinds of a plant

A kind's name takes no range. Every kind has `from`, and is held to its ranges whether anything names it or not.

<!-- keys plantfile.kindsForm -->

| Key | Holds |
|---|---|
| `breakers` | trip curves |
| `pdus` | strips of outlets |
| `airHandlers` | fans with a coil |
| `loops` | pumps, coolant and exchanger |
| `ups` | batteries that go on once a feed is lost |
| `capping` | how a program holds a limit |

<!-- keys plantfile.breakerForm -->

| Key | Holds |
|---|---|
| `from` | required |
| `points` | pairs of a load, as a part of the rating, and the seconds after which it opens: 2 to 64, the first load from 1.01, loads rising to at most 1000 and seconds falling, above 0 |
| `testedFrom` | the least and the most steady load before the maker's tests, as parts of the rating, 0 to 1; by default `[0, 1]` |
| `runsOn` | which reading of the curve opens it, `early` (the default) or `late` |

<!-- keys plantfile.pduKindForm -->

| Key | Holds |
|---|---|
| `from` | required |
| `breaker` | the kind of breaker that all of it is behind |
| `rating` | W of that breaker, above 0; required with `breaker` and refused without |
| `volts` | V between a line and neutral, 0 to 1e6; without it no amperes are told |
| `outlets` | 1 to 1000; or `banks`, never both |
| `banks` | the banks, 1000 outlets at most in all |
| `manage` | what the PDU says of itself to those who manage it; without it nothing |

<!-- keys plantfile.manageForm -->

| Key | Holds |
|---|---|
| `maker` | its maker |
| `model` | its model |
| `partNumber` | its part number |
| `firmware` | the version of its firmware |
| `outletType` | the type of its outlets, as `IEC_60320_C13` |
| `switched` | whether its outlets switch, by default not. Neither Redfish nor SNMP switches an outlet of one that does not |
| `cycleSeconds` | s that a power-cycled outlet stays off, 0 to 3600, by default 5: invented. Only with `switched`. A table's cycle waits this long with `after: "{cycle}"` |
| `snmp` | the [SNMP table](#snmp-tables-snmpyaml) by which it is shown, the name of a file of `snmp/` |

The texts of `manage`, and a PDU's `serial` and `label`, are at most 64 bytes of printable characters. The block is under the
kind's `from`.

<!-- keys plantfile.bankForm -->

| Key | Holds |
|---|---|
| `breaker` | the kind of its breaker |
| `rating` | W, as of the PDU |
| `outlets` | 1 to 1000; required |
| `line` | `L1`, `L2`, `L3`, `L1-L2`, `L2-L3` or `L3-L1`: that of the PDU |

<!-- keys plantfile.airHandlerKindForm -->

| Key | Holds |
|---|---|
| `from` | required |
| `flow` | m3/min at full speed; required, above 0 |
| `standing` | m3/min that pass it at 1 Pa while it stands; by default 0, as with a damper |
| `fan` | W that its fan draws at full speed, by default 0 |
| `coil` | its coil, as [of a door](#the-physics-of-racks-and-halls), with m3/min of air; required |
| `passes` | l/min of water at 1 kPa, by default 0; required to hang it on a loop |
| `stores` | J/K of the coil's metal and the water in it, above 0 to 1e9. Left out it is 60 s times the UA of the coil at its own flows, to a whole number. A coil that has `watts` and `difference` has the UA of an exchanger in counterflow that passes them, of air of 1206 J/m3/K and water of 4.17e6; watts that no such exchanger passes are refused, and so is a default that is not above 0 and at most 1e9. The default is invented |
| `ramp` | s that its fan takes from standing to full speed, and back, 0 to 1e6, by default 30; 0 is at once |
| `draws` | mm above the floor that the racks stand on at which it draws air in, 0 to 20000, by default 2000. It counts only in a hall without a ceiling. The default is invented: a unit that draws in at its top |
| `blows` | mm at which it blows air out, 0 to 20000, by default 300. It counts only in a hall without a floor. The default is invented: a unit that blows out near the ground. `roost check` prints a notice of a height of `draws` or `blows` above 0 and below 10 |

<!-- keys plantfile.loopKindForm -->

| Key | Holds |
|---|---|
| `from` | required |
| `coolant` | `water`, or `pg25` for a quarter of propylene glycol; required |
| `volume` | l; required, above 0 |
| `exponent` | that of the flow in the drop of every way, 1 to 2, by default 1.7 |
| `pumps` | 1 to 1024; required |
| `inSeries` | the pumps are in a row, and not side by side |
| `pump` | one pump at full speed; required |
| `unit` | the way through exchanger and filter, before the place where a pressure is held |
| `common` | the way beyond it that all branches share |
| `exchanger` | what passes the heat to the water or the loop that cools it, as a `coil`, with l/min of coolant; or `chillers`, never both |
| `passes` | l/min of coolant at 1 kPa through the far side of the exchanger, by default 0; required where another loop cools it |
| `chillers` | what cools it in place of an exchanger |

One of `unit`, `common` and `pump.falls` has to hold back the flow. `unit` and `common` are each a `flow` and a `drop`, as of a manifold.

<!-- keys plantfile.pumpForm -->

| Key | Holds |
|---|---|
| `head` | kPa without a flow; required, above 0 |
| `falls` | kPa less at the flow `at`, 0 to `head`, by default 0 |
| `at` | l/min; required, above 0 |
| `watts` | W at full speed, by default 0 |

<!-- keys plantfile.chillersForm -->

| Key | Holds |
|---|---|
| `number` | 1 to 1024; required |
| `watts` | W of heat that each takes out at most; required |
| `cop` | W of heat for each W that it draws, above 0 and at most 100; required |
| `restart` | s from the return of its power until it cools again, 0 to 1e6; required |
| `ramp` | s that it then takes from cooling nothing to all that it can, in a straight line, 0 to 1e6, by default 180; 0 is at once |

<!-- keys plantfile.upsForm -->

| Key | Holds |
|---|---|
| `from` | required |
| `rated` | W that it can give; required, above 0 |
| `efficiency` | 3 or more pairs of a load, rising, above 0 and at most 10, and an efficiency above 0 and at most 1; without it no loss |
| `runtimes` | pairs of a load and the seconds that a full battery lasts at it, 1 s or more; required |
| `exponent` | with one runtime alone: by which power of the load it lasts shorter, 1 to 2, by default 1.24 |
| `transfer` | s that it gives nothing when it goes to its battery and back, 0 to 60, by default 0 |
| `charge` | how its battery is filled; required |
| `limits` | pairs of a load and the seconds that its mean is taken over, 0.01 to 86400, above which it goes off while its feed has power |
| `batteryLimits` | the same while it is on its battery |

<!-- keys plantfile.chargeForm -->

| Key | Holds |
|---|---|
| `watts` | W that it draws for that at first; required, above 0 |
| `seconds` | s that an empty battery would take at those watts, above 0, by default 1533 |
| `knee` | the part that is still missing when it begins to draw less, above 0 and at most 1, by default 0.217 |

<!-- keys plantfile.cappingKindForm -->

| Key | Holds |
|---|---|
| `from` | required |
| `cut` | it caps once the mean draw is above this part of the limit, by default 0.97 |
| `target` | to this part, by default 0.95 |
| `release` | and lets go while below this one, by default 0.9; above 0, below `target`, below `cut` |
| `window` | s that the mean is taken over, 0.1 to 3600, by default 7 |
| `delay` | s from a decision until the devices draw less, 0 to 1e6; required |
| `hold` | s below `release` before a step up, by default 30 |
| `raise` | that step, as a part of the limit, above 0 and below `cut` less `release`, by default 0.05 |

### What a plant says there is

<!-- keys plantfile.feedForm -->

| Key | Holds |
|---|---|
| `from` | required where it has a breaker, loss, transfer or generator |
| `on` | the feed or outlet that it hangs on; no feed hangs on itself by way of others |
| `breaker` | the kind of its breaker |
| `rating` | W, above 0; required with `breaker` and refused without |
| `line` | the line of the feed that it hangs on that it is on, as of a bank |
| `loss` | what a transformer in it loses |
| `ups` | the kind of UPS that it is; it has no breaker and no loss |
| `transfer` | a switch that turns it to another feed once the one it is `on` is dark; it has to be `on` one and is no UPS |
| `generator` | it is a generator, which hangs `on` nothing and is neither of the two |

<!-- keys plantfile.lossForm -->

| Key | Holds |
|---|---|
| `rated` | W that it can give; required, above 0 |
| `efficiency` | as of a UPS; required |

<!-- keys plantfile.transferForm -->

| Key | Holds |
|---|---|
| `other` | the feed that it turns to; required |
| `waits` | s that the first has to be dark until it calls for the generator, 0 to 1e6; required |
| `gap` | s that it gives nothing when it turns, 0 to 1e6; required |
| `returns` | s that the first has to have power until it turns back, 0 to 1e6; required |

<!-- keys plantfile.generatorForm -->

| Key | Holds |
|---|---|
| `starts` | s from the call until it gives power, 1 to 1e6; required |

<!-- keys plantfile.pduForm -->

| Key | Holds |
|---|---|
| `kind` | its kind; required. A PDU is a feed, whose name no feed has |
| `on` | the feed or outlet that it hangs on |
| `line` | the line of that feed that it is on |
| `serial` | its serial number; without it none is shown. A range pairs with that of the name |
| `label` | what its user calls it; a range pairs with that of the name |

<!-- keys plantfile.loopForm -->

| Key | Holds |
|---|---|
| `kind` | its kind; required |
| `water` | the water of the facility: exactly one of it, `loop` and chillers in the kind |
| `loop` | the loop that cools it, whose kind it needs `passes` for; no loop cools itself |
| `set` | C that it gives its coolant, -100 to 1000, by default 0 |
| `hold` | what the pumps hold: `speed` (the default) as a part of the full one, `pressure` in kPa or `flow` in l/min |
| `held` | how much of that; required with `pressure` and `flow`, else the full speed, at most 1 |
| `running` | how many pumps are to run, by default all |
| `feeds` | the feed of each pump; none for the mains |
| `chillerFeeds` | the feed of each chiller; none for the mains |

<!-- keys plantfile.waterForm -->

| Key | Holds |
|---|---|
| `temperature` | C, -100 to 1000; required |
| `flow` | l/min, 0 or more; required |

<!-- keys plantfile.hallForm -->

| Key | Holds |
|---|---|
| `layout` | the [hall](#halls-hallsyaml) that it is laid out as, which has to say its `physics`; by default its own name |
| `push` | the most Pa that its air handlers hold between a plenum and the room, by default 0; above 0 and required where the hall has a `floor` or a `ceiling` |
| `dewPoint` | C below which water forms on what is cold, -100 to 100, by default 10 |
| `airHandlers` | by name |

<!-- keys plantfile.airHandlerForm -->

| Key | Holds |
|---|---|
| `kind` | its kind; required |
| `set` | C that it gives its air, -100 to 1000, by default 0 |
| `speed` | of its fan, 0 to 1, by default 1 |
| `feed` | the feed or outlet of its fan |
| `loop` | the loop whose coolant comes to its coil, whose kind of air handler needs `passes`; or `water`, never both |
| `water` | the water that comes to its coil |

<!-- keys plantfile.cappingForm -->

| Key | Holds |
|---|---|
| `from` | required where `limit`, `floor` or `most` is written |
| `kind` | its kind; required |
| `feed` | the feed, PDU, outlet or bank whose draw it holds |
| `limit` | W, above 0; by default the rating of the breaker of that feed, and required where there is none |
| `of` | the racks and devices that it caps, as `r1` or `r1/n1`; required without `feed` |
| `floor` | W below which no device is capped, below `most` |
| `most` | W that a device draws at most; required where one that it caps is told from outside |

<!-- keys plantfile.jobForm -->

| Key | Holds |
|---|---|
| `from` | required |
| `of` | the devices that it runs on, or parts of them, as `r1/n1/gpu1`; required |
| `high` | the load while high; required, above 0, and at most 1 on a part whose load is a share |
| `low` | the load while low, 0 or more and below `high`; required |
| `period` | s from one high to the next, 0.001 to 86400; required |
| `share` | the part of the period that is high, 0.01 to 0.99, by default 0.5 |

<!-- keys plantfile.probeForm -->

| Key | Holds |
|---|---|
| `reads` | `temperature`, the default, `pressure` or `flow`: where each is read is below |
| `rack` | the rack that it hangs at |
| `unit` | the unit at whose middle: 1 to 100 at a rack, and not above the rack's. At an aisle, or a hall with no `side`, 1 to the units of the tallest rack that stands in the hall, or 42 where none does |
| `offset` | mm from there: right as one looks at the front, away from the rack, and up; only from a `unit`, at a rack |
| `hall` | the hall of the plant whose open room it is in |
| `aisle` | an aisle of one, as `hall/hot-1` or `hall/row-1/front` |
| `airHandler` | as `hall/unit-1` |
| `loop` | the loop |
| `device` | a device that stands, by its name in the plant, as `rack/slot` |
| `side` | of a rack `front`, `rear` or `door`; of a hall nothing, `floor` or `ceiling` where it has that space; of an air handler `supply` or `return`; of a loop `supply`, `return` or `cooled`, which is what leaves its chillers or its exchanger; of a device `inlet` or `outlet`, not `outlet` of one that is told from outside; of an aisle none. That is for a temperature: see below for the others |
| `feed` | the feed or PDU without which it reads nothing |
| `lag` | s after which it has gone 63 % of the way, by default 0 |
| `error` | what it reads too much, or too little below 0, -100 to 100: K, Pa or m3/s, as `reads` |

A probe is at exactly one of `rack`, `hall`, `aisle`, `airHandler`, `loop` and `device`.

| `reads` | Is | Where |
|---|---|---|
| `temperature` | C | at any of the six, with the sides above |
| `pressure` | Pa against the open room | a `hall` with `side` `floor` or `ceiling`, an `aisle`, or a `rack` with no `side`, where it is what the push of its cold side has over that of its hot side |
| `flow` | m3/s | an `airHandler` or a `device` with no `side`, or an `aisle`, where it is what is supplied to it, below 0 where the air leaves, as from a hot aisle. No `device` that no air passes |

A pressure and a flow are of a whole place: they take no `unit` and no `offset`.

### What stands there

The halls and their racks say what can stand in each slot. `stands` says which racks are there, by what name, which slots are
filled and what feeds and cools them. A plant without it is checked as far as it goes, and runs only where a program says what
stands.

<!-- keys plantfile.standsForm -->

| Key | Holds |
|---|---|
| `racks` | by name, the racks that are there |
| `devices` | by name, what stands in no rack |
| `loops` | by the name of a loop of the plant, what it is to what stands |

<!-- keys plantfile.standRackForm -->

| Key | Holds |
|---|---|
| `at` | `hall/row/number`, a stand of a hall of the plant, which says the file of the rack; required |
| `feeds` | by cord, the feeds of all that stands in it: a thing of more cords takes them in turn, and none is the mains |
| `doorFeed` | that of the fans of a cooled door, by default the first of `feeds`; only for a door with fans |
| `slots` | by name, the slots that are filled; without the key all that the rack has |

<!-- keys plantfile.standSlotForm -->

| Key | Holds |
|---|---|
| `feeds` | in place of those of the rack, no more than it has cords or pumps in it, unless it is told from outside |
| `load` | how busy it is until something says otherwise, 0 to 1, by default 1 |
| `loads` | the watts of each part whose draw only a signal would tell, by the name of the part; required for those |

<!-- keys plantfile.standDeviceForm -->

| Key | Holds |
|---|---|
| `device` | a file of `devices/`; or `platform`, never both |
| `platform` | a platform, for a machine in no rack |
| `in` | the hall of the plant whose open room it stands in |
| `air` | C that it breathes where it is in no hall, by default 22 |
| `feeds` | by cord, no more than it has cords or pumps in it, unless it is told from outside |
| `load` | as of a slot |
| `loads` | as of a slot |

<!-- keys plantfile.standLoopForm -->

| Key | Holds |
|---|---|
| `from` | the units that its pumps are in, which hang on what feeds those, so that the loop states no `feeds`; by default the units that feed the manifolds it serves |
| `serves` | what it cools: `rack/manifold`, `rack/door`, `rack/slot` or a device |

A unit is what is in a filled slot, named `rack/slot`, or a device. A range in the name of a rack pairs with one in `at`, and the
lists take each name of theirs. A unit with several circuits of coolant takes the one loop that serves it for all of them, or else
as many loops as it has circuits, in the order of their names. A cooled door needs a loop, and each machine's platform needs
`physics`.

### A plant resolved

`roost plant NAME --json` prints a plant with what stands in it as one JSON object, with the numbers of all that it names:
halls with the racks that are there, the air of the open aisles beside those, the pods with their rows or racks, each file
of a rack and each kind of device once, each unit with its feeds and loops, and under `snmp` the tables that kinds of PDUs
name, by name. Each cord on a PDU has its outlet by number. The names of keys are those above. An aisle of the air says
under `side` whether it is `cold` or `hot`, and its `holds` is the pressure, as in a hall's file. Under `platforms` and
`devices` the physics are in SI units, under the keys of a hardware file's `physics` where it has one: a stream's stages
are `past`, and a part, mover or supply is named in its `name`. What the file does not have is said under a key of its
own, as `filled`, `silent`, and the `body` of what stores heat. It is at most 16 MiB and 65536 units. A program that takes
one from another is refused what it does not know, a member in another case or twice, and what no plant of a roost comes
to. Each refusal names its place as a JSON pointer.

A plant is refused for a name that is not there, a circle of feeds or loops, two things on one outlet or more cords than a PDU has
outlets, a number left out where no other can stand for it or out of range, and a hall that the roost does not have or that says
nothing of its air. Where something stands, it is also refused for a rack, device or part that is not there, a job on a thing
twice, and a loop or a door that does not fit. So is what no program could run: two jobs on one unit, or one on a part of a
unit that is told from outside or on a unit with no part; a program that caps no unit, or names one that does not hang on its
`feed`; a rack between two contained aisles, one whose machines breathe from a side that holds hot air or from the side of its
door, and one that shares by the mix where no floor supplies its cold aisle; a feed or PDU named `always_on` while something
hangs on the mains, as that name may stand for them; and a feed or PDU that hangs on more than 64 others in all. What only an
equation shows is for the program that has the equations to refuse.

The `capacity` of a circuit holds for a machine alone: on a loop of a plant it is the loop's `coolant` that counts, with
4.17e6 J/(m3 K) for `water` and 4.053e6 for `pg25`. [`roost check`](#roost-check) has a notice for a circuit that is more than
1 % from that of its loop, and one for a loop that serves what has no circuit of coolant, from which it takes no heat.

[`plants/`](../../testing/roost/plants) of the test roost has three, with invented numbers.

## Scenarios: `scenarios/*.yaml`

`kind: Scenario`. A scenario is plain data: a list of steps run against each machine that has what it needs. It has no
branch, no expression and no loop but `each` and a wait's `retry`. A placeholder is a whole name in braces: `{root}`,
`{item}`, `{<role>}`
for each of `roles`, `{<name>}` for each of `with`, and `{$<name>}` for what a step saved earlier. Nothing is evaluated.

<!-- keys scenariofile.Scenario -->

| Key | Holds |
|---|---|
| `needs` | the features and capabilities a machine must offer, none twice |
| `roles` | the family roles whose placeholders it uses; at most 32, never `root` or `item` |
| `with` | its parameters: a JSON scalar, or a list of strings |
| `start` | the bundle the node starts on |
| `machines` | by machine name, a start and parameters of its own |
| `checks` | named expects, each used by its name where an `expect` goes; see below |
| `schedule` | operator acts the node holds ahead of time, at most 256; see below |
| `require` | read-only checks run first; a machine that fails them is not run |
| `steps` | the steps, at least one unless there is a `schedule`, and never an empty list; with `require`, at most 1024 |

`needs` takes the capability names of [capabilities.md](capabilities.md) and the features above: `relay`, `relays`,
`ports`, `sensors`, `metric-report`, `host-off`, `ipmi`, `divergences` and `firmware-steps`. A need the format does not have is
refused; a scenario that no machine of the roost can run is not.

<!-- keys scenariofile.Start scenariofile.BundleStep -->

| Key | Holds |
|---|---|
| `bundle` | a bundle of the machine's platform tree |

A machine starts, and moves, on the switches its capture at that bundle turns on: those of the primary capture of the set the
bundle exposes, when it names the machine, and none otherwise. A scenario cannot name switches.

<!-- keys scenariofile.Override -->

| Key | Holds |
|---|---|
| `start` | the machine's own start |
| `with` | its own values of parameters the scenario declares, each of its kind |

<!-- keys scenariofile.ScheduleEntry -->

| Key | Holds |
|---|---|
| `after` | how long after the node is loaded with the entry the act is due, on the node's clock: `0s` to `720h`; needed |
| `act` | the operation id of the act |
| `body` | the act's request body, an object |

A `schedule` is what the node does to itself: the entries are loaded into the node before anything is sent to it, by the
harness after `require` (which reads the capture, not the node) and before the first step, and by `tyto serve --scenario`
when it starts, and fall due on the node's clock, so one that is advanced
or rescaled moves them. An entry with `after: 0s` is made at once, in file order, before the first step or request. The
body fills its placeholders as a step's does, from `{root}`, the roles and `with`, with the machine's own values over the
scenario's; `{$<name>}` and `{item}` are refused, since nothing has been saved. The schedule belongs to the scenario, not
to a machine: a machine's `machines` entry changes the `start` and the parameters, not the entries. It may not name
`clock-advance`, `schedule-add`, `schedule-clear` or `restore`, and holds the bounds of the operator's
[schedule][tyto: operator.md#schedule-an-act]: the act and body must be ones the API takes, and the `schedule-add` that
holds the entry, its body filled, at most 4 KiB, all of which `tyto roost check` judges as it judges an operator step (a
wait past the bound is refused in the words of a body
the API refuses). An act that needs a capability (`desync-arm`,
`desync-clear`, `update-expect`, `update-expect-clear`, `update-refuse`, `update-refuse-clear`, `update-stall`,
`update-stall-clear`) needs it in `needs`,
whether a step names it, an entry, or the
`schedule-add` step that holds it. A scenario with a `schedule` and no steps is a mock for `serve`: a run reports it as not
applicable.

A step has a `name`, which documents it and is never printed, and exactly one of the seven kinds. A step name is a plain
name, as a file name is, not a sentence. A machine whose platform tree has more than one bundle needs a `start`, in the
scenario or its `machines` entry: none is guessed, and the scenario fails on that machine without one, of which `roost check` prints a notice.

<!-- keys scenariofile.Step -->

| Key | Holds |
|---|---|
| `name` | its name |
| `session` | log in, send requests, log out on every way out |
| `request` | a session of one request, written short: a `login` and the members of a request, see below |
| `client` | run a client tool |
| `ipmi` | send one command over IPMI over LAN |
| `operator` | act on the machine |
| `wait` | poll until a check holds |
| `bundle` | move the machine to another bundle of its tree |

<!-- keys scenariofile.OneRequest -->

| Key | Holds |
|---|---|
| `login` | `admin`, or `{user, password}`, as in a `session` |
| `method` | as of a request below |
| `path` | as of a request below |
| `body` | as of a request below |
| `match` | as of a request below |
| `expect` | as of a request below; a check's name may stand in its place |
| `save` | as of a request below |
| `each` | as of a request below |

A `request` step is read as the `session` of that login that holds that one request, and no other: `{request: {login:
admin, method: GET, path: "{system}"}}` is `{session: {login: admin, requests: [{method: GET, path: "{system}"}]}}`. The
step keeps its `name`, and a step has `request` or `session`, never both. A `require` is a `wait`, so it has no `request`.

<!-- keys scenariofile.Session -->

| Key | Holds |
|---|---|
| `login` | `admin`, or `{user, password}` |
| `requests` | the requests, in order |

<!-- keys scenariofile.Request -->

| Key | Holds |
|---|---|
| `method` | `GET`, `POST`, `PATCH`, `PUT` or `DELETE` |
| `path` | the path, placeholders allowed, with one query after it if the request needs one, as `/redfish/v1/Systems?$top=2` |
| `body` | a JSON body; written as `null`, `~` or nothing after the colon, it sends a JSON `null`, and left out, no body |
| `match` | send `If-Match` with the ETag last read: `true` for its own path, or a path |
| `expect` | what the answer must be |
| `save` | what it keeps of the answer |
| `each` | repeat it for each element of a saved list, as `{item}` |

A scenario's `checks` name expects once, for the steps that would write the same one again. Where an `expect` goes (a
request's, a client's, a `wait`'s), write a check's name in its place: `expect: up` is the check `up`, put there as it is
written, so `{system}`, `{item}` and `{$name}` in it resolve where it is used, and it is judged as an expect of the answer
it is put on. An operator's `expect` is a status, not a check, and takes no name. A name is the whole expect, and a check
is never a name. Nothing is evaluated. Reading refuses a name no check has, a check that no expect uses, an empty
`checks`, a check not named as a parameter is, and more than 64 checks or more than 16 KiB of their text.

<!-- keys scenariofile.Each -->

| Key | Holds |
|---|---|
| `in` | the saved list |
| `pick` | the pointer to the string of each element that is the item; the element itself where none |

<!-- keys scenariofile.Save -->

| Key | Holds |
|---|---|
| `name` | the name it is saved as |
| `at` | a JSON Pointer to keep the value at |
| `header` | a header to keep: `ETag`, `Location` or `X-Auth-Token` |
| `answer` | true: keep the answer whole |
| `length` | for an `ipmi` command, how many bytes to keep from the offset `at`; all from there without it |

<!-- keys scenariofile.Expect -->

| Key | Holds |
|---|---|
| `outcome` | for a Redfish answer: `ok` (a 2xx), `refused` (a 4xx but 404) or `not-found` (404) |
| `status` | the HTTP status, 100 to 599, never written as 0; not with `outcome` |
| `exit` | for a client or a tool: `0`, `nonzero`, or any whole number from 1 to 255, written in decimal; the run's exit status must be it |
| `headers` | for a Redfish answer: the value each named header must have, text with placeholders, or `null` for a header it must not have |
| `at` | a test of the value at each pointer |
| `captured` | the body, and with `head`, the status and headers, must be the capture's |
| `excludes` | texts the body must not hold |
| `contains` | for a client or a tool: 1 to 64 texts of 1 to 256 bytes that its output must hold |
| `golden` | for a client or a tool: the name of a file under `goldens/` that its standard output must equal, apart from the white space around either |
| `code` | for an `ipmi` command: its completion code, `0x00` without it |
| `length` | for an `ipmi` command: how many bytes of data its answer has |
| `login` | for an `ipmi` step: `refused`, alone and with no command; its login must be refused |

A test in `at` is a scalar, `{equal: v}`, `{not: v}`, `{oneOf: [v, ...]}`, `{has: v}` or `{same: <saved name>}`. A scalar
stands for `{equal: scalar}`, and `{source: <row>}` for `{equal: {source: <row>}}`: a mapping with a `source` member is
always a source, and one with other members besides it is refused. A mapping that is none of these, an
object or a list written bare, and a mapping of two members are refused: an object or a list to compare with is written
`{equal: {...}}` or `{equal: [...]}`. Test words are a closed list, so that a word added later never changes what a
mapping written now means; inside a test a value is literal JSON, so a key that is a test word there is only a key. A
value is JSON, or `{source: <row>}`: a row of the operator status, whose value is JSON: text, or a list where the row is
one.
`{oneOf: {source: <row>}}` is a value that is one of the elements of a list row, and no other row is taken for a list.
`null` is the JSON null: a pointer the body lacks does not meet it.

A header name is a letter, then letters, digits and hyphens, at most 64, and names a header without regard to case; no
two names of one `headers` are one header. A value is a YAML string of printable ASCII, at most 256 bytes, with no space
at either end, which must be the header's whole value: the lines of a header sent more than once count as one, joined
with `, `. An empty string is a header sent with no value, and `null` a header not sent. A check of a request's path with
a query, such as `?$top=2`, is a check of that answer and no other: the query is sent as written, and the capture is
asked for that exact query.

`head` holds the status and head to the capture's but for `Date`, framing, and an ETag the node re-tags with a rewritten
body. The framing is `Content-Length`, `Transfer-Encoding` and the `close` of `Connection`, which the node writes for its
own answer. The ETag is left out of both sides where the answer's body is not the capture's, byte for byte but for
surrounding white space, since the node tags a body it rewrote afresh, or not at all. Names that differ only in case are
one header, their lines joined in the byte order of the names.

<!-- keys scenariofile.Captured -->

| Key | Holds |
|---|---|
| `bytes` | equal to the capture at a path but for surrounding white space: `true` for its own path, or a path |
| `json` | equal as JSON, but for the pointers of `except` |
| `head` | `true`: the status and headers are the capture's too, as below; alone, of the request's own path |
| `except` | pointers to leave out |

<!-- keys scenariofile.Client -->

| Key | Holds |
|---|---|
| `name` | a client the harness carries, as `gofish`, `bmclib` or `redfishtool`; exactly one of `name` and `tool` |
| `tool` | a tool of the roost, a file under `tools/`; exactly one of `name` and `tool` |
| `auth` | `basic`, `session` or `token` |
| `login` | the login, for `basic` or `session` |
| `token` | the token, for `token`; a session token a request saved is given here, never in `args` |
| `args` | its arguments, 1 to 32, each at most 256 bytes with no control byte, no `://` and no session token saved by `save`; for a `name` client, options only from `-1 -E -F -I -L -M -P -a -i -l -m` (those are `redfishtool`'s), and for a `tool` client any dash-led argument, since the roost wrote the tool's template too |
| `data` | a JSON body the client is given as `-d`; a null is refused, as it would read as left out |
| `expect` | what the run must come to |
| `save` | what it keeps |

<!-- keys scenariofile.IPMI -->

| Key | Holds |
|---|---|
| `login` | `admin`, or `{user, password}`, of at most 16 and 20 bytes |
| `level` | the privilege level of the session: `callback`, `user`, `operator` or `administrator`, the default |
| `suite` | the id of the session's cipher suite, 0 to 19 as the IPMI specification defines them; by default 17. `tyto roost check` refuses [one that tyto does not serve][tyto: ipmi.md#what-it-does-not-do] |
| `netFn` | the command's network function, an even number from 0x00 to 0x3e |
| `command` | the command's number, 0x00 to 0xff |
| `data` | its data, up to 512 bytes |
| `expect` | what the answer must be: `code`, `length` and `at`, or `login` alone; a check's name may stand in its place |
| `save` | what it keeps of the answer's data |

An `ipmi` step sends one command in a session of its login, level and suite, and needs `ipmi` in the scenario's `needs`.
`netFn`, `command`, `suite`, `code` and `length` are numbers in decimal digits with no leading zero, or `0x` and
hexadecimal digits; no other form is taken. Bytes are a quoted string of hexadecimal digits, two for each, with
placeholders: `"05{$flags}00"`. The value of a placeholder there is a string of whole bytes written so too. A number, a
truth value, a list, a role or other text is refused, a parameter's as the scenario is read, on any machine, and a saved
one's by the step, which fails as `substitution`. In `at` a key is an
offset into the data of the answer, in decimal, and 0 is the first byte after the completion code. A test is of as many
bytes as it writes: the bytes alone, `{equal: bytes}`, `{not: bytes}`, `{oneOf: [bytes, ...]}` or `{same: <saved name>}`. A
`mask` beside one, of as many bytes, says which bits of each byte count: `{mask: "e0", equal: "a0"}`. Bytes that the answer
does not have meet no test, `not` included. A `save` keeps the bytes from the offset `at`, as a string of lower-case
digits; one past the `length` that the step expects is refused.

The session is opened by the first step that uses it, and kept for the `ipmi` steps that follow each other and name the
same login, level and suite; one that itself ends the session or sets its level does so for those after it. A step of any
other kind closes it, as does the end of the run, and each poll of a `wait` opens its own. An `ipmi` step with
`expect: {login: refused}` always logs in afresh. A login refused is one whose user, password, level or suite the node does
not take, by the status codes that IPMI gives those refusals. A node that answers with any other refusal, as one whose
session table is full does, fails the step as `session`, and one that does not answer as `transport`.

An act is any write of the operator API but the restore, named by its operation id: the path below `/admin/v1/` with
`/` as `-`, as `machine-button`, `machine-os`, `clock-advance`, `controller-reset`, `protocol-faults-add` or `pins-set`.
The operator API's reference document lists them with the members each body takes. The body is an object of the members
the act takes, and its strings may hold placeholders, a string that is exactly one taking the value's own JSON type. A
scenario reads whatever act it names; `tyto roost check` then holds each operator step, for each machine that runs the
scenario, or once for a scenario no machine runs, to the API as a node serves it. The step is refused, with the file and
the step's index (from 0), when the act is none, when the body is one the act refuses, when the body as the machine's
values encode it is over 64 KiB, or when `expect` names a status the API does not document for the act. A body is judged
by its values when every value is known, and by the names of its members alone when one is not: a value saved by an
earlier step, or a role in a scenario no machine runs, which is checked with its own parameters and no roles.

An operator step with no `expect` must be carried out: the act answers its success status, any 2xx. With `expect`, it
must answer exactly that status, so a refusal is expected as `expect: {status: 400}` or `{status: 409}`.

<!-- keys scenariofile.Operator -->

| Key | Holds |
|---|---|
| `act` | the operation id of the act |
| `body` | the act's request body, an object |
| `expect` | the status the act must answer |

<!-- keys scenariofile.OperatorExpect -->

| Key | Holds |
|---|---|
| `status` | the HTTP status, 100 to 599, from those the API documents for the act |

<!-- keys scenariofile.Wait -->

| Key | Holds |
|---|---|
| `request` | a plain GET to poll |
| `operatorStatus` | true: poll the operator status instead |
| `ipmi` | a command over IPMI to poll instead, with no `expect` and no `save` of its own |
| `expect` | what must hold |
| `polls` | at most this many polls, 1 to 1024 |
| `every` | how far the clock moves after a failed poll; on a node whose host is a virtual machine, whose clock is real, the longest the poll waits for the machine to come to rest; needed for more than one poll, all of them within a day |
| `retry` | how many times, 0 to 16, the step before the wait is made again where the polls run out, the polls then begun again; 0 without it. Not in a `require`, and not after a wait or a `clock-advance`, which made again would take the rounds past a day; all the rounds within a day |

`retry` is a client's answer to a controller that takes a request and drops it, as one may drop a power change while a
forced off is still under way: the step is made again and judged again as it was the first time, a failure of it
reported at its own place, and the wait fails with `wait bound` only once the last round's polls have run out.

A scenario is refused when it is not valid on its own, and by the whole-roost check when it names a role no family has,
a machine the roost does not have, a bundle or switch a machine that would run it lacks, or a tool the roost does not
have, or uses a tool in a way its file does not allow.

## Tools: `tools/*.yaml`

`kind: Tool`. A tool is a program the roost brings to be tested against the machines it models: a file `tools/<name>.yaml`
says how it is built or found, how one run is made, and what it writes. A client step of a scenario names it with `tool:`
where a built-in client has `name:`. `tools/<name>/` is an optional source directory the build copies, unless its `src`
names another, of any name; it may hold any
files (dotfiles are files like the rest there), but no link and no special file. A directory under `tools/` that no
`build` copies is refused, one of a `prebuilt` tool's name included. A tool file's name is at most 64 bytes, as a client
step's `tool` is.

`roost check` reads every tool file and walks the source directories within the limits above. It never runs a build.

```yaml
apiVersion: roost/v1
kind: Tool
build:
  src: probe                  # optional: the directory under tools/ copied as {src}
  steps:                      # each an argv, run in order in {src}
    - [go, build, -trimpath, -o, "{install}/probe", .]
  exe: probe                  # the executable under {install}
  timeout: 5m
run:
  argv: ["{auth}", -k, --url, "{url}", "{args}"]
  auth:
    basic: [--login-file, "{login-file}", --auth, basic]
    session: [--login-file, "{login-file}", --auth, session]
    token: [--token-file, "{token-file}"]
  env: {LC_ALL: C}
  timeout: 1m
output: json
```

<!-- keys toolfile.Tool -->

| Key | Holds |
|---|---|
| `build` | how the tool is built from sources, into tyto's cache; exactly one of `build` and `prebuilt` |
| `prebuilt` | a tool already installed on the machine that runs the roost |
| `run` | how one run is made |
| `output` | `json`: standard output is one JSON document; `text`: bytes |

<!-- keys toolfile.Build -->

| Key | Holds |
|---|---|
| `src` | a directory under `tools/`, copied fresh for each build; by default the tool's own directory if it has one, else none; a directory it names must be there |
| `steps` | the commands, 1 to 16, each an argv whose first element is looked up on the build's `PATH` |
| `exe` | the executable: a clean relative path under `{install}` |
| `timeout` | the whole build's bound, up to 1 hour; 15 minutes if absent |

<!-- keys toolfile.Prebuilt -->

| Key | Holds |
|---|---|
| `path` | the executable: an absolute, clean path |
| `sha256` | its SHA-256, 64 lower-case hex digits, checked before the runner uses it |

<!-- keys toolfile.Run -->

| Key | Holds |
|---|---|
| `argv` | the arguments after the executable, with placeholders |
| `auth` | by `basic`, `session` or `token`, the arguments `{auth}` stands for; at least one |
| `env` | variables set beside the fixed ones: names of `[A-Z_][A-Z0-9_]{0,63}`, values with placeholders |
| `timeout` | one run's bound, up to 15 minutes; 2 minutes if absent |

A tool step may use only an `auth` the tool's `run.auth` has, and only gives `data` where `run.argv` has `{data}`.

A run builds a `build` tool into the user's cache, once for each hash of its file and its sources, or into a temp
directory where the cache cannot be written, within the build's own `timeout`. A tool whose file is not a valid tool, one
that fails to build, and a `prebuilt` one whose file does not match its hash fail the scenarios that run it; a tool the
roost does not define is unavailable.

### Placeholders

The set is closed. A placeholder outside it or outside its place, and a brace that is no placeholder, is refused.

| Placeholder | Where | Value |
|---|---|---|
| `{args}` | `run.argv`, a whole argument, exactly once | the step's `args`, spliced as separate arguments |
| `{auth}` | `run.argv`, a whole argument, exactly once | the `run.auth` fragment for the step's `auth` |
| `{data}` | `run.argv`, a whole argument, at most once | the step's `data`, encoded as JSON; a step with `data` needs it |
| `{addr}` | `run.argv` and `run.env` | the node's Redfish `host:port` |
| `{url}` | the same | `https://` and the address |
| `{install}` | `build.steps`; `run.argv` and `run.env` of a `build` tool | the installed directory |
| `{src}` | `build.steps` | the copied source directory |
| `{login-file}` | `run.auth.basic` and `run.auth.session` | a file of mode 0600 holding `{"user": ..., "password": ...}` |
| `{token-file}` | `run.auth.token` | a file of mode 0600 holding the token's bytes |

A credential reaches a tool only through those files, never its arguments or environment: there is no `{user}`,
`{password}` or `{token}`. A text of a tool holds no control byte.

### What a tool step may check

A `tool` step is refused by `roost check` when it names a tool the roost does not have, or checks or keeps what the tool's
`output` cannot give:

| Check | `json` | `text` |
|---|---|---|
| `exit`, `contains`, `excludes`, `golden` | yes | yes |
| `at` | yes, on standard output as JSON | no |
| `captured` | `json` or `bytes` | `bytes` only |
| `status`, `outcome`, `headers` | no: a tool reports no Redfish status | no |
| `save` | `at` or `answer` | no |

### Goldens: `goldens/<name>`

A golden is a file of the expected standard output of a client or tool step, named by the step's `golden` check. Its name
is an id of the layout: a letter or digit, then letters, digits, `.`, `_` and `-`, at most 128 bytes, with no extension
implied. The step passes when its output equals the file byte for byte once the white space around each is trimmed;
nothing inside is normalised, and the file is parsed as nothing. A mismatch fails the step with the check's index and the
golden's name, and never quotes either side. Output the harness cut short fails as `bound exceeded` and is never compared.

`roost check` refuses a scenario that names a golden the directory lacks, a golden over 4 MiB, more than 256 goldens,
more than 64 MiB of them in all, and an entry that is no regular file of one link and such a name (a dotfile is
skipped). It reads no golden's bytes. A golden no scenario names is taken. The count and the total are held by
`roost check` alone: a run reads each golden again, under the 4 MiB cap of one, and a golden over it fails the step as
`bound exceeded`, as a golden that has gone or is no regular file fails it as a mismatch.

## A series: `series.yaml`

`kind: Series`. The file is no part of a roost. It lies in a directory of its own, beside the captures that it lists: captures of
one BMC, in the order they were taken, with what was done to the machine before each. A driver writes it, or a person at a
real machine. [`roost gaps --series`](../guides/author.md#a-series-what-a-bmc-says-of-a-fault) reads it.

```yaml
apiVersion: roost/v1
kind: Series
captures:
  - {dir: 000-rest}                 # at rest: nothing done
  - {dir: 001-rest}
  - {dir: "002", trouble: fan-hot, fault: part-hot, of: fan1, round: 1, step: 1, act: machine-hold, signal: fan1.temp, value: "95"}
  - {dir: "003", trouble: fan-hot, fault: part-hot, of: fan1, round: 1, step: 2, act: machine-release, signal: fan1.temp, value: "40"}
```

<!-- keys seriesfile.Series -->

| Key | Holds |
|---|---|
| `captures` | the captures, in the order they were taken, at most 1024; the first two at rest |

<!-- keys seriesfile.Capture -->

| Key | Holds |
|---|---|
| `dir` | the capture's directory, beside the file, with its report `<dir>.sanitize-report.json`; none is given twice |
| `trouble` | the name of what is tried, the same in each round: lower-case letters, digits and hyphens. One at rest has none, and no other key but `dir` |
| `fault` | the kind of fault, a label |
| `of` | the part that has it, by its name in the hardware file where the series is to be held to a roost |
| `round` | which time the trouble is made, from 1 |
| `step` | which step of the round, from 1. The last ends the trouble |
| `act` | what was done, a label. `machine-remove` with no `signal` is read as the part `of` pulled, until the last step |
| `signal` | the reading that was set, where one was, by its name in the hardware file where the series is to be held to a roost |
| `value` | what it was set to, a number, or at the step that ends the trouble what it is at rest |

Every round of a trouble has the steps, `fault`, `of` and `signal` of its first, with nothing between its steps. Only the last round of a
file may be short, as one that was broken off is; it does not count.

## `roost check`

`roost check [DIR]` checks the data of the roost at DIR, which `--roost` or `ROOST_ROOST` may name instead, the working
directory by default. It reads nothing outside the layout, and nothing of `captures/`. In order, it:

1. opens the roost: the marker and the layout;
2. loads every family over its baseline;
3. reads every sanitizer rule file with `base`, then each family's list together;
4. loads every platform tree for each of its bundles;
5. reads every machine: its family and its platform tree must be there;
6. reads every rack against the layouts of the platforms it names, and every hall against its racks;
7. reads every device, and every plant, which it resolves where the plant says what stands;
8. reads every tool, and walks the sources it names, running nothing;
9. lists the goldens, holding each to its limits;
10. reads every scenario against the families, the machines, the tools and the goldens;
11. holds each set of the exposed controller to carry a key where its family reads one, and every capture every set lists
    to the machines, switches, states and bundles of its tree.

It starts no node, since roost has none. So it does not say whether a node can be modelled from each start (each platform
tree at each bundle on its primary capture, each bundle a scenario starts a machine on, and each capture a set lists
beside its primary), nor whether the operator's API takes each operator step of the scenarios, nor whether tyto serves the
cipher suite of each IPMI command of the scenarios and can play each recipe of the emulation files. `tyto roost check` makes
this check and then those; [its page][tyto: roost-check.md] lists what they refuse. Where this page says that a start
refuses something, that check finds it, and this one does not.

### Output and exit codes

A roost that passes is named first on standard output, by its content digest. The line after it says how much was not
checked, IPMI commands and emulation recipes only where the roost has any, and a line follows for each notice:

```
$ roost check site
roost data sha256:5f0c...e1
not checked: whether a node can be modelled from each start (2), and each operator step against the operator's API (5): tyto roost check does
sanitizer/site.yaml holds a rule that base also gives
```

The check stops at the first refusal and prints one line naming the place and the reason, on standard error:

```
$ roost check site
roost check: machines/unit2.yaml is a machine of a platform tree that no set of the tree names
$ echo $?
4
```

| Exit | Meaning |
|---|---|
| 0 | the roost's data passed |
| 2 | usage: a bad flag or argument, or a directory that is not there or cannot be used |
| 4 | the roost is refused |
| 5 | an internal error |

### Digests

The digest is the SHA-256, in hex, of the roost's tracked content: `roost.yaml`, and every file and link under
`devices`, `families`, `goldens`, `halls`, `machines`, `plants`, `platforms`, `racks`, `sanitizer`, `scenarios`, `snmp` and `tools`.
Names that start with `.` are left out, as the layout skips them, but within a tool's source directory, whose build copies them. Each file counts by its
name below the roost and its bytes, and each link by its name and the name it holds, never what it reaches. So a change to
a file that is not tracked content, and that a link among it leads to, changes no digest: `roost check` prints a notice of
such a link. Names are taken as the bytes they are, in any encoding. They are taken in a fixed order: `roost.yaml`, then the kinds' directories
in the order above, each directory's entries in the byte order of their names. A file's mode counts for nothing, but for
the owner's exec bit of a file under `tools/<tool>/`, which the tool's build keeps; a directory with nothing in it and
the roost's own place count for nothing either. `captures/`, the `.gitignore`, the `networks/` and `sites/` of other
programs and anything else beside the layout are not tracked content, so a capture changes no digest, and neither does a
change to what those programs read. The same digest is computed
by tyto, whose status and reports name the roost by it; [bounds.md](../bounds.md#the-roosts-digest) gives its bounds.

A sanitized capture a node serves is named by a digest of its own: `sha256:` and the SHA-256, in hex, of the sorted
lines `<path> NUL <SHA-256 of the file, hex> LF`, one for each file of the capture. That is the form of its sanitize
report's `outputSha256`, which covers the capture alone for a sanitize that wrote no trace and no metrics beside it: so a
capture as such a sanitize wrote it has its report's digest, and one sanitized with a trace or metrics output does not.
It is taken from the capture as it stands, not read from the report, so it also names a capture `roost capture tag`
changed since. `tyto serve` takes each capture's digest once in a node's life, and reports each capture the node has
served, the one it started on and each a move of bundle took it to, in its status's `captures`, by `name` and
`digest`. `roost check` takes no capture digest.
[bounds.md](../bounds.md#a-captures-digest) gives its bounds.

[tyto: emulate.md]: https://github.com/sineferro/tyto/blob/main/docs/guides/emulate.md
[tyto: emulate.md#what-tyto-plays]: https://github.com/sineferro/tyto/blob/main/docs/guides/emulate.md#what-tyto-plays
[tyto: ipmi.md]: https://github.com/sineferro/tyto/blob/main/docs/guides/ipmi.md
[tyto: ipmi.md#serial-over-lan]: https://github.com/sineferro/tyto/blob/main/docs/guides/ipmi.md#serial-over-lan
[tyto: ipmi.md#the-channel]: https://github.com/sineferro/tyto/blob/main/docs/guides/ipmi.md#the-channel
[tyto: ipmi.md#the-levels-of-the-cipher-suites]: https://github.com/sineferro/tyto/blob/main/docs/guides/ipmi.md#the-levels-of-the-cipher-suites
[tyto: ipmi.md#what-a-node-does-without]: https://github.com/sineferro/tyto/blob/main/docs/guides/ipmi.md#what-a-node-does-without
[tyto: ipmi.md#what-it-does-not-do]: https://github.com/sineferro/tyto/blob/main/docs/guides/ipmi.md#what-it-does-not-do
[tyto: ipmi.md#where-boot-flags-expire]: https://github.com/sineferro/tyto/blob/main/docs/guides/ipmi.md#where-boot-flags-expire
[tyto: operator.md#give-a-signal-a-value-from-outside]: https://github.com/sineferro/tyto/blob/main/docs/guides/operator.md#give-a-signal-a-value-from-outside
[tyto: operator.md#schedule-an-act]: https://github.com/sineferro/tyto/blob/main/docs/guides/operator.md#schedule-an-act
[tyto: operator.md#the-controllers-clock]: https://github.com/sineferro/tyto/blob/main/docs/guides/operator.md#the-controllers-clock
[tyto: roost-check.md]: https://github.com/sineferro/tyto/blob/main/docs/reference/roost-check.md
[tyto: serve.md#the-host-of-an-emulated-bmc]: https://github.com/sineferro/tyto/blob/main/docs/guides/serve.md#the-host-of-an-emulated-bmc
