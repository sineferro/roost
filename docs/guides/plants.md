# Say what feeds and cools a site

A plant says what carries power, what cools, and what caps: `plants/<name>.yaml`. It stands beside the
[halls, racks and devices](layouts.md) of a roost, and programs that work out the power and the heat of a site read it. roost
holds it to its names and ranges and works nothing out. [The reference](../reference/roost.md#plants-plantsyaml) has every key.

The examples here are parts of [`plants/chain.yaml`](../../testing/roost/plants/chain.yaml) of the test roost. Every number in it
is invented but the trip curve, which is read off a figure.

## Power

Begin with what carries power. A feed hangs `on` another, or on the mains. A breaker needs a kind, which is its trip curve, and a
`rating` in watts.

```yaml
apiVersion: roost/v1
kind: Plant
kinds:
  breakers:
    main: {from: read-off-a-figure, points: [[1.11, 1100], [1.2, 310], [1.395, 100], [1.55, 60], [1.8, 33]]}
feeds:
  board: {breaker: main, rating: 200000, from: invented}
  pdu: {on: board, breaker: main, rating: 90000, from: invented}
  pumps: {}
```

This is already a plant. Many feeds alike take one entry: `"row-{1..4}": {on: board}`.

## Cooling

A hall of a plant is laid out as a file of `halls/`, which has to say its air under `physics`. The plant adds what moves and cools
that air:

```yaml
kinds:
  airHandlers:
    crah: {from: invented, flow: 180, fan: 2000, passes: 30, coil: {ua: 9000, flow: 180, water: 200}}
halls:
  small:
    push: 200
    airHandlers:
      "crah{1..2}": {kind: crah, set: 20, speed: 0.6, loop: facility, feed: pumps}
```

The air handlers hang on a loop, so the plant needs it, with its kind. Chillers cool this one:

```yaml
kinds:
  loops:
    chilled:
      from: invented
      coolant: water
      volume: 500
      pumps: 2
      pump: {head: 200, falls: 80, at: 400, watts: 2500}
      unit: {flow: 500, drop: 50}
      chillers: {number: 2, watts: 90000, cop: 4, restart: 300}
loops:
  facility: {kind: chilled, set: 12, feeds: [pumps, pumps]}
```

A loop that cools cold plates has an `exchanger` instead, and names the loop that cools it with `loop`, or the facility's `water`.

## What reads it

Probes read a temperature, at a rack, a hall, an aisle, an air handler or a loop. A range in a name pairs with one in what it
names:

```yaml
probes:
  "r{1..4}-front": {rack: "r{1..4}", side: front, unit: 18, feed: pdu, lag: 60}
  under-floor: {hall: small, side: floor, feed: pdu, lag: 60}
```

The racks `r1` to `r4` are not named anywhere else: which racks are there, under what names, is not said by a plant.

## More

`ups`, `transfer` and `generator` on a feed keep a site alive without its utility:
[`plants/generator.yaml`](../../testing/roost/plants/generator.yaml). `pdus` make outlets, `capping` holds a limit, and `jobs`
make a load go up and down. A number that you leave out is refused where none can stand for it, and else is taken to be what the
reference says, which `roost` lists with its place.
