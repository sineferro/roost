# Say where things are

A roost can say where the parts of a machine are, what stands in a rack and how the racks of a hall stand. Programs that ask what
stands in whose air, what hangs on which manifold, or how to draw it, read it from there. Each file is optional, and each names the
one below it, so a server is described once however many there are. [The reference](../reference/roost.md#layoutyaml) has every key.

The files here are those of the test roost, in [`testing/roost`](../../testing/roost), and everything in them is invented. Take
the numbers of a real machine from its data sheet or from a rule, and say in `from` which it was.

## A machine

Write `platforms/<tree>/layout.yaml` beside `hardware.yaml`, whose components it places. Begin with what costs least and tells most,
the way of the air:

```yaml
apiVersion: roost/v1
kind: Layout
from: invented
size: [440, 352, 850]
air:
  upper: {fans: ["fan{1..5}"], past: ["gpu{1..4}", "gpu{5..8}", "psu{1..6}"]}
  lower: {fans: ["fan{6..10}"], past: ["cpu{1..2}", ["nic{1..8}", bmc]]}
```

The rear four GPUs breathe what the front four gave off, and the supplies what both did. Two decks are two streams, as they share no
air. No part needs a place for this. With `parts` each gets one:

```yaml
parts:
  "gpu{1..8}": {at: [30, 190, 150], size: [80, 130, 150], step: [100, 0, 200], grid: [4, 1, 2]}
```

`gpu6` is the second of the rear four, at 130, 190, 350: 30 and one step of 100 across, and 150 and one of 200 to the rear.

A machine that is cooled by a liquid has `liquid`, a stream for each branch. It may have `air` too, for what the coolant does not
reach, and a part can be in one stream of each.

How much air and heat there is, a layout does not say. That is `physics` in `hardware.yaml`, by the same names: a stream there takes
its stages from the layout, and needs only its numbers. The platforms `gpu-node` and `liquid-tray` of the test roost have both, one cooled by
air and one with cold plates, all of it invented. [The reference](../reference/roost.md#physics) has the keys and their units.

A thing that has physics and is no emulated machine, which has no platform tree, has a file of its own in
[`devices/`](../reference/roost.md#devices-devicesyaml): the same numbers, and no signal.

## A rack

```yaml
slots:
  "node-{1..4}": {platform: gpu-node, unit: 2}
  "leaf-{1..2}": {platform: leaf, unit: 40, faces: rear}
```

The servers are 8 units high by their layout, so they begin at units 2, 10, 18 and 26. The switches blow out at their ports. With
`faces: rear` the ports are at the rear beside the servers' cards, and the switches breathe at the front as the servers do.

Two things may cool a rack besides the air of the room, one, both or neither: `manifolds` bring a coolant into its machines, and a
`door` cools what they blow to the rear.

## A hall

Stand rows back to back and front to front, and name an aisle between two of them where it is closed off. `contains: hot` is between
two rears, `contains: cold` between two fronts, and an aisle that is not closed off is not named. `halls/mixed.yaml` of the test
roost has all three, with doors on half of the racks.

A large hall may name pods, by which a program that simulates it can split it. A pod is most often two rows that face one contained
cold aisle, so that its machines draw from the aisle and blow into the hall. In a fat tree network it is a set of leaves.

```yaml
pods:
  p1: {rows: [row-1, row-2], aisle: cold-1}
```

[The reference](../reference/roost.md#halls-hallsyaml) says what else a pod may be: rows on the open floor, or racks by themselves.

## How the air goes

A program that works out the heat of a hall wants to know more than where things are: how much air gets past the machines of a
rack, what a cooled door can take, how large the room is and what opens into its aisles. That is `physics` in a rack and in a
hall, `door` with a coil, and `drop` of a manifold, each with its own `from`. Write what you know: the rest is filled in and
listed. Cold and hot, contained or not and the size of an aisle follow from the layout. `halls/sealed.yaml` of the test roost has
all of it, and a rack there holds a [device](../reference/roost.md#devices-devicesyaml) in place of a machine.
[The reference](../reference/roost.md#the-physics-of-racks-and-halls) has the keys.

## Look at it

```
$ roost layout halls/pod
$ roost layout racks/gpu-rack
$ roost layout platforms/gpu-node
```

Each prints every name written out, with its place. `--json` gives a program the same. `roost check` holds the files to one another:
it refuses two things in one place, and tells of what is probably a mistake, as a switch that takes in the air of a hot aisle.
