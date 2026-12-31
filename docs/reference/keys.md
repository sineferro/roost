# The keys of a machine

A key names one piece of a machine's state, such as `host.power`. A roost writes them as the source of a stated row, in a
guard and in an [enclosure](roost.md#the-enclosure). [tyto](https://github.com/sineferro/tyto) tells the state of a node by
them: to an operator, in a snapshot, and to a program in a guest over its state port.

**What holds.** Within the format `roost/v1` a key that this page documents keeps its form and its meaning, all but the
[inner ones](#inner-keys). More keys may come, and more words that a key's value may be, so a reader passes over those that it
does not know. This is an aim, as [everything of the format](roost.md#compatibility) is. A roost's file is no such reader: a
key that a release does not know is refused there.

A test, `TestKeysPage` in package `platform/statekey`, holds the tables of keys to the code.

## The classes

A key is at most 4096 bytes. In a form, what stands in `<` and `>` is to be filled in:

- `<owner>`, `<computer>` and `<part>` are ids of the platform tree's `hardware.yaml`: a computer, a component, or for an owner
  also `node`, which is the whole machine. So are `<firmware>` and `<choice>`, names that a component gives its own. Each is
  letters, digits, `_` and `-`, and starts with a letter or a digit.
- `<signal>`, `<setting>`, `<slot>` and `<port>` may hold dots and other characters too, so a reader takes all that follows.

<!-- table: classes -->

| Form | What it is | Example |
|---|---|---|
| `q:<signal>` | a quantity: the reading of a signal, or [a number of a part](#the-numbers-of-a-part) | `q:card1.temp0` |
| `i:<signal>` | the value that a signal was given from outside the machine; there once one was | `i:shelf.output` |
| `f:<part>.<fault>` | [a fault](#faults); there while it stands | `f:card1.absent` |
| `l:<signal>.<limit>` | [a limit](#limits) that the signal's reading passed; there while it is past it | `l:card1.temp0.upper-critical` |
| `m:<signal>.<limit>` | the metal's own number of [a limit](#limits) whose threshold was changed; there while the two differ | `m:card1.temp0.upper-critical` |
| `a:<alarm>` | [an alarm](#alarms) that an operator set, changed or turned off; there while it differs from the machine's own | `a:gpu-hot` |
| `a:<alarm>:<key>` | an alarm that stands, by the key that it waits for; there while it does | `a:gpu-hot:l:card1.temp0.upper-critical` |
| `<owner>.<region>` | [a region](#regions) of the machine, a computer or a part, or an item of a computer's boot request | `host.power` |
| `<part>.<firmware>.active` | [a slot](#firmware-and-choices) of a part's firmware, or of a choice of it | `card1.fw.active` |
| `<computer>.staged.<setting>` | the value of a setting that waits for the computer's next POST | `host.staged.BootMode` |
| `<computer>.setting.<setting>` | the value of a setting that the computer's firmware has applied | `host.setting.BootMode` |
| `<computer>.media.<slot>` | the address of the image in a virtual media slot; there while one is in it | `host.media.Cd` |
| `<computer>.cable.<port>` | a network cable that is out of its port; there while it is, with no text | `host.cable.P1` |
| `<computer>.link-down.<port>` | a network port whose other end keeps the link down; there while it does, with no text | `host.link-down.P1` |

The value of a key is text, a number too: `40.7`. The words below are the machine's own, and Redfish may spell them otherwise:
`on` is its `On`.

## The numbers of a part

What tells a part from others. [The roost reference](roost.md#the-identity-of-a-part) says how they are bound to a capture, and
how a port is named.

<!-- table: numbers -->

| Key | Holds |
|---|---|
| `q:<part>.serial` | its serial number |
| `q:<part>.part-number` | its part number, which is its model's |
| `q:<part>.uuid` | its UUID |
| `q:<part>.guid` | the GUID of the part itself: the node GUID of a network card, or the one by which a fabric knows a GPU |
| `q:<part>.mac.<port>` | the MAC address in use of one of its network ports |
| `q:<part>.guid.<port>` | the GUID of one of its network ports, as InfiniBand has it |

## Regions

<!-- table: regions -->

| Key | Holds |
|---|---|
| `node.power` | the power of the whole machine: `ac-off`, `standby`, with AC and no computer on, or `main` |
| `<owner>.power` | the power of a computer or a part: `off`, `powering-on`, `on` or `powering-off` |
| `<part>.health` | the health that it shows, and a computer's where an alarm gives it one: `ok`, `warning` or `critical` |
| `<part>.health-kept` | the worst health since it was last cleared, in the same words: `ok`, `warning` or `critical` |
| `<owner>.condition` | the health that an operator gave a part or a computer: `ok`, `warning` or `critical`. Only what an [alarm](roost.md#alarms) may worsen has one, and its `health` is then the worst of this and of what the alarms give |
| `<owner>.health-rollup` | the worst health of an owner and of all that it carries, but for parts that are out: `ok`, `warning` or `critical`. There where an alarm of the hardware file gives a health |
| `<part>.link-width` | the lanes that its link has now, `0` for a link that is down |
| `<part>.link-set` | the lanes that its link is set to train at, whatever fault narrows it |
| `<computer>.boot-progress` | `none` before the POST, then the state of the boot, one that `hosts` states or Redfish has |
| `<computer>.halted` | why a computer that has power runs nothing: the key that keeps it from running, or `install` while an image is being installed on it. Other words may come |
| `<computer>.boot-enabled` | how long the boot request stands: `once`, `continuous` or `disabled` |
| `<computer>.boot-target` | what the boot request asks for, in the words of Redfish, such as `Pxe` |
| `<computer>.boot-mode` | the boot mode that is asked for, in the words of Redfish, such as `UEFI` |
| `<computer>.boot-next` | the boot entry that a request for one names |
| `<computer>.boot-order` | the order of the boot entries, a JSON array of their names |

## Limits

A signal has the limits that a [rule of limits](roost.md#limits-1) states. The text of the key is the time since when
the reading is past the limit, by the node's clock in RFC 3339, and after a space the reading that passed it, and stays as it was while the reading moves on. As the key goes, a simulator's event has the reading that is back, or none
where the signal has no reading any more. The number of the limit is a quantity of the same name:
`q:card1.temp0.upper-critical`. It is the threshold that the controller tells by, which a client of it or an operator may change
while a machine runs, and has no text while it is taken out. The hysteresis has a key of its own
once it was changed, one for the limits of each side.

<!-- table: hysteresis -->

| Key | Holds |
|---|---|
| `q:<signal>.upper-hysteresis` | how far below an upper limit the reading has to be before that is over |
| `q:<signal>.lower-hysteresis` | how far above a lower limit the reading has to be before that is over |

While a threshold or its hysteresis is another than the hardware file or the capture has it, `m:<signal>.<limit>` has the number
that it had, by which the metal goes on: what a limit does to the machine, by `turnsOff` and `past(...)`, is by that one alone.
Its text ends in ` past` while the reading is past it, as in `90 past`.

<!-- table: limits -->

| Key | The reading is |
|---|---|
| `l:<signal>.upper-caution` | at or above the one that warns |
| `l:<signal>.upper-critical` | at or above the critical one |
| `l:<signal>.upper-fatal` | at or above the fatal one |
| `l:<signal>.lower-caution` | at or below the one that warns |
| `l:<signal>.lower-critical` | at or below the critical one |
| `l:<signal>.lower-fatal` | at or below the fatal one |

## Alarms

An [alarm](roost.md#alarms) stands for each key that it fits. The text of `a:<alarm>:<key>` is as that of a limit, the time
since when and what the key held then, which for a limit is the reading that passed it. The text of
`a:<alarm>` is the whole alarm in JSON, by the names that the hardware file has.

## Faults

A fault has no text unless its row says so.

<!-- table: faults -->

| Key | The fault |
|---|---|
| `f:<part>.absent` | the part is out. Its text is the part that it went out with, and empty where it was taken out itself |
| `f:<part>.misseat` | the part sits badly |
| `f:<part>.dark` | a flash left the part dead, until it is replaced |
| `f:<part>.fallback` | a flash was interrupted and left the part on its other image. Its text is `fallback` |
| `f:<signal>.hold` | the signal is held, at the reading that is its text |
| `f:<signal>.offset` | the signal reads by so much more, which is its text |
| `f:<computer>.post-hang` | the POST hangs, at the state that is its text |
| `f:<computer>.settings-unconsumed` | the POST leaves the staged settings as they are |
| `f:<computer>.settings-apply-fails` | the next POST that has staged settings fails to apply them, with the message whose id is its text |
| `f:<computer>.override-ignored-once` | the next boot that has a boot request boots the default device |
| `f:<computer>.no-bootable-device` | the POST finds nothing to boot |

## Firmware and choices

<!-- table: slots -->

| Key | Holds |
|---|---|
| `<part>.<firmware>.active` | the version that runs |
| `<part>.<firmware>.pending` | a version that is written and waits for a reset |
| `<part>.<choice>.active` | the value in effect |
| `<part>.<choice>.pending` | a value that waits for its resets |
| `<part>.<choice>.passed` | how many of those resets have passed; there once one has |

## Inner keys

A simulator keeps these for itself and may tell them beside the others. Build nothing on one: what it holds, and when, may change
with any release. A roost's file that names one is still read.

<!-- table: inner -->

| Key | Holds |
|---|---|
| `<part>.<firmware>.applying` | the version that a flash is writing |
| `<part>.firmware-activation` | the activation of a part's firmware |
| `<part>.supplies` | a count that moves as the part gets its own power back |
| `<part>.renewed` | the mark of a part that was replaced; there once it was, with no text |
| `<computer>.resets` | a count that moves with each reset and each loss of power |
| `<computer>.boot-progress-since` | when the boot progress last changed |
| `<computer>.clock-offset` | how far the computer's clock is ahead |
| `<computer>.os-response` | how its operating system answers a graceful request |
| `<computer>.boot-consumed` | the target that the last boot took |
| `<computer>.boot-consumed-next` | the boot entry that it took with it |
| `<computer>.boot-ignored` | the target that the last boot ignored |
| `<computer>.settings-emptied` | the part whose new image last emptied the staged settings |
| `<computer>.apply-failed` | the message that the last apply of settings failed with |

A quantity whose name starts with `/`, as `q:/redfish/v1/...`, is an inner one too: a simulator named it by its place in a
Redfish body.

## Facts

A fact is stated of the machine that the roost describes, and is no state of the simulated one. tyto's state port tells facts
beside the keys, so what holds of them is tyto's to say. A roost's file cannot name one as a key.

| Name | Holds |
|---|---|
| `<part>.pci-address` | the address of the part's PCI function in the platform's [PCI layout](roost.md#pcicomputernameyaml), as `0000:41:00.0`: domain, bus, device and function, in lower-case hexadecimal. Of several functions it is the lowest |
