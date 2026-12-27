# Characterize a machine

Characterizing a machine is a loop: capture its Redfish service, sanitize and verify the capture, write down what the
capture shows, check the roost, serve it, and compare what is served with what was captured. Then you fill in what the
capture could not say and go round again.

The first half of the loop is roost's, and this page walks through it. The second half needs a simulator:
[tyto's guide](https://github.com/sineferro/tyto/blob/main/docs/guides/characterize.md) walks the whole loop once, with a
simulated unit in place of a real one, so you can try it with no hardware.

An agent has the same work as steps in the [characterize-machine skill](../../.claude/skills/characterize-machine/SKILL.md).

## 1. Make a roost

```
mkdir -p ~/roosts && roost init ~/roosts/lab
```

One roost holds a site's machines, however many. Make a sanitizer key now if you will take more than one capture of the
same units: with the same key a unit has the same pseudonyms in each ([capture.md](capture.md#before-you-start)).

## 2. Capture each unit

Read [security.md](../security.md) first, then follow [capture.md](capture.md). For a capture that will describe a machine:

- Name the unit with `--unit`, by an opaque label that is no serial and no host name, so that captures of one chassis can
  be told as such.
- Say what state the unit was in with `--state`, where it was in one that only someone at the chassis knows, such as
  `psu2-pulled`.
- Take one capture for each firmware level you want to describe. A level can change the whole tree, not only its versions.
- Take it with the host on where you can: a controller behind the BMC may answer only once the host has booted.

Then read each report and run `roost capture verify`. A capture is ready when it exits 0 and a person has read the report.

## 3. Write the family

The family says how the controller answers whatever it is asked: its error bodies, its sessions, its headers, the refusals
of a write. Start from the built-in `dmtf` baseline and state only what differs.
[first-roost.md](first-roost.md#2-write-a-family) writes the smallest one, and
[the reference](../reference/roost.md#families-familiesyaml) lists what one may say.

Record the family in the captures that were taken without it:

```
roost capture tag --in ~/roosts/lab/captures/sanitized/<capture> --family <family>
```

## 4. Write the platform tree

The tree says what the machine is: its controllers and their levels, its hardware, and a controller set for each controller
at each level, whose `captures` name the sanitized captures it is served from. [first-roost.md](first-roost.md) writes one by
hand.

With a capture in hand you need not write it all. Two aids do this:

- `roost scaffold` writes the repetitive files of a tree from one sanitized capture.
- `roost gaps` lists what a capture shows that the roost does not yet say, and `--propose` prints the YAML that would
  say it.

Neither starts a node. Where `roost gaps --propose` puts a capture into a tree there is, it holds the capture to the tree and
binds each stated row over it, and says that nothing was started on it. `tyto roost gaps --propose` starts a node on each,
and judges what one would refuse. `tyto roost check` and `tyto roost compare` need tyto too.

The first tree of a machine, here `p1`, is written with:

```
roost scaffold --roost ~/roosts/lab --capture <capture> --platform p1
```

[Start a platform tree from a capture](author.md) says what each writes and which judgements they leave to you. Sort
what the captures show as you go:

- What every unit at every level agrees on belongs in the family.
- What differs by firmware level belongs in the set of that level.
- What differs by unit is unit data: give the set's entry for that capture its `unit`.
- What a signal is, as a GPU's temperature or the number of its module, goes in the signal's `kind`, by which other programs
  [find it](author.md#what-a-signal-is).

A value that no capture shows is written with where it came from: `manual`, `emulated` or `provisional`. A served node lists
the values that did not come from a capture, so write the word that is true.

### The PCI layout

What a server's operating system sees of its PCI functions goes into the platform tree too. On the server, list them:

```
cd /sys/bus/pci/devices
for d in *; do
  printf %s "$d"
  for f in vendor device class subsystem_vendor subsystem_device revision numa_node secondary_bus_number \
    current_link_speed current_link_width max_link_speed max_link_width; do
    printf ' %s=%s' "$f" "$(cat "$d/$f" 2>/dev/null)"
  done
  echo
done > ~/functions
readlink -f * > ~/paths
```

Copy the two files to the machine that holds the roost, and make the layout of the tree's computer, which a scaffold calls
`host`:

```
roost pci --roost ~/roosts/lab --platform p1 --computer host --name L1 --from "a server of the first batch" ~/functions ~/paths
```

This layout is for every bundle. Where the functions differ by a firmware level, make one for each, naming the firmware that the
server ran: `--firmware bios.fw=1.2`, more than one with commas between, and `--replace` for a layout that is there. The tree has
to hold that firmware first, and a scaffold writes the BMC's alone, as no capture says what else is flashed. For the BIOS, add to
the `components` of `platforms/p1/hardware.yaml`

```yaml
  bios:
    kind: bios
    firmware: [fw]
```

to its `firmwareRules`

```yaml
  bios.fw:
    realisedBy: host-reset
```

and to the `components` of the bundle, `platforms/p1/bundles/b1.yaml`, the version `bios.fw: "1.2"`.

A file that the kernel does not have for a function, as the links of one that is not PCI Express, leaves its value empty, which
`roost pci` reads as unsaid. `paths` proves every parent. What `sudo lspci -nn -vv` prints can stand in place of `functions` or
beside it, and says the same but for the odd fact that only one of the two has. List both at one time: a link that is idle
may be slower than when it is in use, and listings that disagree are refused. Listings may hold serial numbers, so they are raw
data; the layout holds none. [The reference](../reference/roost.md#pcicomputernameyaml) gives each key, and how what no
listing says is marked.

Once the layout is in the roost, `--against` compares other listings with it, in place of writing one, and exits 10 where
anything differs. It goes by where each function is below its root bus, not by addresses.
[The help](../reference/cli.md#roost-pci) says how root buses are matched, and what each class of difference is.

After a repair or an update of the server, take the same two listings there again:

```
roost pci --roost ~/roosts/lab --platform p1 --computer host --against L1 ~/functions ~/paths
```

A server that came back without its second network card, and with another revision of a switch, is told so:

```
platforms/p1/pci/host/L1.yaml
24 functions, 23 found: missing 1, revision 1
missing 0000:61:00.0
revision 0000:40:01.0 at 0000:40:01.0: 01 is 02
```

In a guest that tyto shows the layout, take them too, and add `--guest`:

```
roost pci --roost ~/roosts/lab --platform p1 --computer host --against L1 --guest ~/functions ~/paths
```

A guest has devices of its own on bus `0000:00`, its bridges are the hypervisor's, and root buses have other numbers. That is
told, and is no difference:

```
platforms/p1/pci/host/L1.yaml
24 functions, 22 found: missing 2
missing 0000:00:00.0
missing 0000:01:00.0
own 0000:00:00.0
own 0000:00:1f.0
otherwise in any guest: root 3, id 9, revision 9
```

What tyto cannot show, as storage, is `missing` like anything else, and so is the server's host bridge, whose place the guest's
own has. The `divergences` of the run say how many functions were left out, and why.

What `find /sys/devices` prints is a listing of paths too. So a machine's [sanitized in-band
output](capture.md#sanitize-what-tools-print-on-the-server-itself) makes a layout: give `roost pci` its `sys-devices` and its
`lspci-vvv`.

## 5. Check the roost

```
roost check ~/roosts/lab
```

Run it after every edit. It exits 4 and names the first file it refuses. When it passes, it says what it did not check: tyto
checks that by starting the nodes.

## 6. Go on in tyto

`tyto roost check` starts each node, `tyto serve` serves one to a tool, scenarios and gates hold it to the client flows you
care about, and `tyto roost compare` holds what is served to what was captured. Each round leaves the roost saying more.
