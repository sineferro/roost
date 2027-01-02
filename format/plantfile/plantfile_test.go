// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/platform/physics"
)

const head = "apiVersion: roost/v1\nkind: Plant\n"

// full has one of each thing a plant may say, every number stated but for those that TestFilled leaves out.
const full = head + `kinds:
  breakers:
    main: {from: published, points: [[1.11, 1100], [2, 10]], testedFrom: [0.1, 0.9], runsOn: late}
  pdus:
    strip: {from: invented, breaker: main, rating: 9000, volts: 230, banks: [{outlets: 2, line: L1},
      {breaker: main, rating: 100, outlets: 2}]}
    plain: {from: invented, outlets: 4}
  airHandlers:
    crah: {from: invented, flow: 100, standing: 1, fan: 10, passes: 30, stores: 5000, ramp: 12,
      draws: 1000, blows: 100, coil: {ua: 900, flow: 100, water: 20, exponent: 0.5, 
      waterExponent: 0.5, waterPart: 0.5}}
  loops:
    cdu: {from: invented, coolant: pg25, volume: 60, exponent: 1.5, pumps: 2, inSeries: true, passes: 15,
      pump: {head: 150, falls: 50, at: 60, watts: 4},
      unit: {flow: 5, drop: 1}, common: {flow: 5, drop: 1}, exchanger: {watts: 60000, difference: 15, flow: 60, water: 100}}
    chilled: {from: invented, coolant: water, volume: 500, pumps: 1, pump: {head: 200, falls: 80, at: 400},
      chillers: {number: 2, watts: 900, cop: 4, restart: 300, ramp: 60}}
  ups:
    battery: {from: invented, rated: 6000, efficiency: [[0.1, 0.9], [0.5, 0.9], [1, 0.9]], runtimes: [[1, 300]], exponent: 1.3,
      transfer: 0.01, charge: {watts: 150, seconds: 900, knee: 0.2}, limits: [[1.1, 10]], batteryLimits: [[1.2, 5]]}
    pair: {from: invented, rated: 6000, runtimes: [[0.5, 900], [1, 300]], charge: {watts: 150}}
  capping:
    rack: {from: published, cut: 0.97, target: 0.95, release: 0.9, window: 7, delay: 16, hold: 30, raise: 0.05}
feeds:
  utility: {breaker: main, rating: 16000, from: invented, loss: {rated: 100, efficiency: [[0.1, 0.9], [0.5, 0.9], [1, 0.9]]}}
  generator: {generator: {starts: 12}, from: invented}
  board: {on: utility, transfer: {other: generator, waits: 3, gap: 0.1, returns: 600}, from: invented}
  ups: {on: board, ups: battery}
  "whip-{1..2}": {on: "a-{1..2}/1", line: L2}
pdus:
  "a-{1..2}": {kind: strip, on: board}
  b: {kind: plain, on: "a-1/2", line: L1}
loops:
  "plates-{1..2}": {kind: cdu, loop: "facility", set: 32, hold: pressure, held: 60, running: 1, feeds: ["whip-1", b]}
  facility: {kind: chilled, set: 12, hold: speed, held: 0.5, feeds: [ups], chillerFeeds: [board, "a-2/3"]}
  watered: {kind: cdu, water: {temperature: 30, flow: 80}, set: 36, feeds: [b, b]}
halls:
  sealed:
    push: 200
    dewPoint: 9
    airHandlers:
      "unit-{1..2}": {kind: crah, set: 22, speed: 0.5, feed: "a-{1..2}/4", loop: facility}
      unit-3: {kind: crah, set: 22, speed: 1, water: {temperature: 8, flow: 80}}
  second: {layout: sealed, push: 1, dewPoint: 10}
capping:
  "hold-{1..2}": {kind: rack, feed: "whip-{1..2}", limit: 5, floor: 1, most: 2, from: invented}
  whole: {kind: rack, feed: utility}
  bank: {kind: rack, feed: a-1/bank2}
  strip: {kind: rack, feed: a-2}
  group: {kind: rack, limit: 100, from: invented, of: ["r{1..2}", "r1/n{1..2}"]}
jobs:
  training: {from: invented, of: [r1/n1/gpu1], high: 1, low: 0.1, period: 2, share: 0.25}
probes:
  "r{1..2}-front": {rack: "r{1..2}", side: front, unit: 18, offset: [0, 50, -1], feed: a-1, lag: 60, error: -1}
  door: {rack: r1, side: door}
  under: {hall: sealed, side: ""}
  above: {hall: sealed, side: ceiling}
  hot: {aisle: sealed/hot-1}
  open: {aisle: sealed/row-3/front}
  out: {airHandler: sealed/unit-2, side: return}
  back: {loop: facility, side: supply}
`

// airy is a hall of the plant's tests: one row in the open room and two at a contained aisle.
const airy = `apiVersion: roost/v1
kind: Hall
from: invented
size: [5000, 3000, 9000]
rows:
  row-1: {at: [1200, 1200], faces: south, racks: {"1": k}}
  row-2: {at: [1200, 3600], faces: north, racks: {"1": k}}
  row-3: {at: [1200, 6000], faces: south, racks: {"1": k}}
aisles:
  hot-1: {contains: hot, rows: [row-1, row-2]}
physics: {from: invented, volume: 100, ceiling: {volume: 20}}
`

var halls = map[string]string{"sealed": airy, "dry": strings.Split(airy, "physics:")[0],
	"flat": strings.Replace(airy, ", ceiling: {volume: 20}", "", 1)}

func hallOf(name string) (*layoutfile.Hall, error) {
	text, ok := halls[name]
	if !ok {
		return nil, layoutfile.ErrAbsent
	}
	return layoutfile.ReadHall([]byte(text), nil, func(string) (*layoutfile.Rack, error) {
		return layoutfile.ReadRack([]byte("apiVersion: roost/v1\nkind: Rack\nfrom: invented\nsize: [600, 2300, 1200]\n"+
			"units: 4\nslots: {}\n"), nil, nil, nil)
	})
}

func noDevice(string) (*physics.Device, error) { return nil, layoutfile.ErrAbsent }

func readPlant(text string) (*plantfile.File, error) {
	return plantfile.Read([]byte(text), nil, plantfile.Lookup{Hall: hallOf})
}

func TestRead(t *testing.T) {
	p, err := readPlant(full)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Feeds["whip-2"]; got.On != "a-2/1" || got.Line != "L2" {
		t.Errorf("a range does not pair: %+v", got)
	}
	if got := p.Halls["sealed"].AirHandlers["unit-2"]; got.Feed != "a-2/4" || got.Loop != "facility" || got.Speed != 0.5 {
		t.Errorf("an air handler: %+v", got)
	}
	if got := p.Halls["second"]; got.Layout != "sealed" || got.Room == nil || got.Room.Racks["k"] == nil {
		t.Errorf("a hall laid out as another: %+v", got)
	}
	for name, limit := range map[string]float64{"hold-2": 5, "whole": 16000, "bank": 100, "strip": 9000, "group": 100} {
		if got := p.Capping[name].Limit; got != limit {
			t.Errorf("%s holds %g, want %g", name, got, limit)
		}
	}
	if want := []string{"r1", "r2", "r1/n1", "r1/n2"}; !slices.Equal(p.Capping["group"].Of, want) {
		t.Errorf("of is %q", p.Capping["group"].Of)
	}
	if got := p.Probes["r2-front"]; got.Rack != "r2" || got.Unit != 18 || got.Offset != [3]float64{0, 50, -1} || got.Error != -1 {
		t.Errorf("a probe: %+v", got)
	}
	if k := p.Kinds.AirHandlers["crah"]; k.Stores != 5000 || k.Ramp != 12 || k.Draws != 1000 || k.Blows != 100 {
		t.Errorf("a kind of air handler: %+v", k)
	}
	if c := p.Kinds.Loops["chilled"].Chillers; c.Ramp != 60 {
		t.Errorf("chillers: %+v", c)
	}
	// A coil's store goes by its films, which only whoever has the equations can say.
	q, err := readPlant(strings.Replace(full, "stores: 5000, ", "", 1))
	if err != nil {
		t.Fatal(err)
	}
	if got := q.Kinds.AirHandlers["crah"].Stores; got != 0 || plantfile.CoilSeconds != 15 {
		t.Errorf("a store that is left out is %v, by %v s", got, plantfile.CoilSeconds)
	}
	l := p.Loops["plates-2"]
	if l.Running != 1 || l.Held != 60 || !slices.Equal(l.Feeds, []string{"whip-1", "b"}) || p.Loops["watered"].Running != 2 {
		t.Errorf("a loop: %+v", l)
	}
	if u := p.Kinds.UPS; u["battery"].Exponent != 1.3 || u["pair"].Exponent != 0 {
		t.Errorf("the exponents of the batteries: %+v", u)
	}
	// Invented blocks are said once for a key, however many its range stands for.
	if n := slices.Index(p.Notices, "/feeds/board: every number is invented"); n < 0 {
		t.Errorf("no notice of an invented feed: %q", p.Notices)
	}
	if got := strings.Count(strings.Join(p.Notices, "\n"), "/capping/hold-{1..2}:"); got != 1 {
		t.Errorf("%d notices for one key: %q", got, p.Notices)
	}
}

func TestFilled(t *testing.T) {
	p, err := readPlant(head + `kinds:
  breakers: {main: {from: invented, points: [[1.11, 1100], [2, 10]]}}
  airHandlers: {crah: {from: invented, flow: 100, coil: {ua: 900, flow: 100, water: 20}}}
  loops:
    chilled: {from: invented, coolant: water, volume: 500, pumps: 1, pump: {head: 200, falls: 80, at: 400},
      chillers: {number: 2, watts: 900, cop: 4, restart: 300}}
  ups: {battery: {from: invented, rated: 6000, runtimes: [[1, 300]], charge: {watts: 150}}}
  capping: {rack: {from: invented, delay: 16}}
loops: {facility: {kind: chilled}}
halls: {sealed: {layout: flat, airHandlers: {unit: {kind: crah, water: {temperature: 8, flow: 80}}}}}
jobs: {training: {from: invented, of: [r1], high: 1, low: 0, period: 2}}
`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range p.Filled {
		got = append(got, f.Place+" "+trimmed(f.Is))
	}
	want := strings.Split(`halls/sealed/airHandlers/unit/set 0
halls/sealed/airHandlers/unit/speed 1
halls/sealed/dewPoint 10
halls/sealed/push 0
jobs/training/share 0.5
kinds/airHandlers/crah/blows 300
kinds/airHandlers/crah/coil/exponent 0.7
kinds/airHandlers/crah/coil/waterExponent 0.7
kinds/airHandlers/crah/coil/waterPart 0.5
kinds/airHandlers/crah/draws 2000
kinds/airHandlers/crah/ramp 30
kinds/breakers/main/testedFrom/0 0
kinds/breakers/main/testedFrom/1 1
kinds/capping/rack/cut 0.97
kinds/capping/rack/hold 30
kinds/capping/rack/raise 0.05
kinds/capping/rack/release 0.9
kinds/capping/rack/target 0.95
kinds/capping/rack/window 7
kinds/loops/chilled/chillers/ramp 180
kinds/loops/chilled/exponent 1.7
kinds/ups/battery/charge/knee 0.217
kinds/ups/battery/charge/seconds 1533
kinds/ups/battery/exponent 1.24
loops/facility/held 1
loops/facility/set 0`, "\n")
	if !slices.Equal(got, want) {
		t.Errorf("filled:\n%s", strings.Join(got, "\n"))
	}
}

// Each is full with one place changed, and is refused there.
func TestRefused(t *testing.T) {
	for _, c := range []struct{ old, now, want string }{
		{"kind: Plant", "kind: Hall", "is of another kind"},
		{"jobs:\n", "step: 1\njobs:\n", "unknown field"},
		{"    main: {from: published", "    \"a b\": {from: published", "/kinds/breakers/a b: no name"},
		{"from: published, points", "points", "/kinds/breakers/main/from: none of"},
		{"[[1.11, 1100], [2, 10]]", "[[1.11, 1100]]", "/kinds/breakers/main/points: fewer than 2"},
		{"[[1.11, 1100], [2, 10]]", "[[1, 1100], [2, 10]]", "points/0: not a load from 1.01"},
		{"[[1.11, 1100], [2, 10]]", "[[1.11, 1100], [2, 1100]]", "points/1: not a load from 1.01"},
		{"testedFrom: [0.1, 0.9]", "testedFrom: [0.9, 0.1]", "/testedFrom: not two loads"},
		{"runsOn: late", "runsOn: never", "/runsOn: neither"},
		{"{from: invented, outlets: 4}", "{from: invented}", "/plain/outlets: it has either"},
		{"{from: invented, outlets: 4}", "{from: invented, outlets: 1001}", "/plain/outlets: not from 1"},
		{"{outlets: 2, line: L1}", "{outlets: 999, line: L1}", "/strip/banks: more than 1000"},
		{"line: L1},", "line: L4},", "/banks/0/line: none of L1"},
		{"breaker: main, rating: 100,", "breaker: gone, rating: 100,", "/banks/1/breaker: no kind of breaker"},
		{"breaker: main, rating: 100,", "rating: 100,", "/banks/1/rating: it is that of a breaker"},
		{"standing: 1", "standing: -1", "/standing: not from 0"},
		{"coil: {ua: 900, ", "coil: {", "/coil/ua: it has either"},
		{"coolant: pg25", "coolant: oil", "/coolant: neither"},
		{"exponent: 1.5, pumps: 2", "exponent: 3, pumps: 2", "/cdu/exponent: not from 1 to 2"},
		{"falls: 50", "falls: 500", "/pump/falls: not from 0 to 150"},
		{"falls: 80, at: 400}", "falls: 0, at: 400}", "/chilled/unit: one of unit, common"},
		{"      chillers: {number: 2, watts: 900, cop: 4, restart: 300, ramp: 60}", "      inSeries: false",
			"/chilled/exchanger: it has either"},
		{"cop: 4, ", "cop: 400, ", "/chillers/cop: not from 0 to 100"},
		{", restart: 300", "", "/chillers/restart: left out"},
		{"ramp: 60}", "ramp: -1}", "/chillers/ramp: not from 0 to 1e+06"},
		{"stores: 5000", "stores: 0", "/crah/stores: not above 0"},
		{"stores: 5000", "stores: 2e9", "/crah/stores: not from 0 to 1e+09"},
		{"ramp: 12", "ramp: -1", "/crah/ramp: not from 0 to 1e+06"},
		{"draws: 1000", "draws: -1", "/crah/draws: not from 0 to 20000"},
		{"draws: 1000", "draws: 20001", "/crah/draws: not from 0 to 20000"},
		{"blows: 100", "blows: -1", "/crah/blows: not from 0 to 20000"},
		{"blows: 100", "blows: 20001", "/crah/blows: not from 0 to 20000"},
		{"side: ceiling}", "side: ceiling, unit: 1}", "/probes/above/unit: unit is for a probe at a rack, or at"},
		{"side: return}", "side: return, unit: 1}", "/probes/out/unit: unit is for"},
		{"side: supply}", "side: supply, unit: 1}", "/probes/back/unit: unit is for"},
		{`side: ""}`, "unit: 1, offset: [0, 0, 0]}", "/probes/under/offset: offset is for a probe at a rack"},
		{"side: supply}", "side: inlet}", "/probes/back/side: no side of a probe at its loop"},
		{"{loop: facility, side: supply}", "{device: r1/n1}", "/probes/back/side: no side of a probe at its device"},
		{"{loop: facility, side: supply}", "{device: r1/n1, side: front}", "/probes/back/side: no side"},
		{"{loop: facility, side: supply}", "{device: r1/n1, side: inlet, unit: 1}", "/probes/back/unit: unit is for"},
		{"{loop: facility, side: supply}", "{device: r1/n1, side: inlet, offset: [0, 0, 0]}",
			"/probes/back/offset: offset is for"},
		{"{loop: facility, side: supply}", "{device: a/b/c, side: inlet}", "/probes/back/device: not there"},
		{"{loop: facility, side: supply}", "{device: r1/n1, loop: facility, side: supply}", "/probes/back/rack: it is at one of"},
		{"runtimes: [[0.5, 900], [1, 300]]", "runtimes: [[0.5, 900], [1, 0.5]]", "/runtimes/1: not a load above 0"},
		{"runtimes: [[0.5, 900], [1, 300]]", "runtimes: [[0.5, 900], [1, 300]], exponent: 1.2", "/pair/exponent: it is for"},
		{"charge: {watts: 150}", "charge: {}", "/charge/watts: left out"},
		{"knee: 0.2}", "knee: 0}", "/charge/knee: not above 0"},
		{"limits: [[1.1, 10]], battery", "limits: [[1.1, 0]], battery", "/limits/0: not a load above 0"},
		{"delay: 16, ", "", "/rack/delay: left out"},
		{"target: 0.95", "target: 0.99", "/rack/target: release is above 0"},
		{"raise: 0.05}", "raise: 0.08}", "/rack/raise: not above 0 and below"},
		{"rating: 16000, from: invented, loss", "rating: 16000, loss", "/feeds/utility/from: none of"},
		{"breaker: main, rating: 16000,", "rating: 16000,", "/feeds/utility/rating: it is that of a breaker"},
		{"ups: {on: board, ups: battery}", "ups: {on: board, ups: none}", "/feeds/ups/ups: no kind of UPS"},
		{"ups: {on: board, ups: battery}", "ups: {on: board, ups: battery, breaker: main, rating: 1, from: invented}",
			"/feeds/ups/ups: it has neither"},
		{"board: {on: utility, ", "board: {", "/feeds/board/transfer: the feed has to be on another"},
		{"other: generator, ", "", "/transfer/other: it has to name"},
		{"waits: 3, ", "", "/transfer/waits: left out"},
		{"starts: 12", "starts: 0.5", "/generator/starts: not from 1"},
		{"generator: {generator:", "generator: {on: utility, generator:", "/feeds/generator/generator: it hangs on nothing"},
		{"other: generator, ", "other: gone, ", "/feeds/board/transfer/other: no feed or PDU"},
		{`line: L2}`, `line: N}`, "/line: none of L1"},
		{`on: "a-{1..2}/1"`, `on: "a-{1..3}/1"`, "/on: a range that does not pair"},
		{`on: "a-{1..2}/1"`, `on: "a-{1..2}"`, "/feeds/whip-1/on: a PDU is no outlet"},
		{`on: "a-{1..2}/1"`, `on: "a-1/1"`, "/feeds/whip-2/on: two things on one outlet"},
		{`on: "a-{1..2}/1"`, `on: "a-{1..2}/5"`, "/on: no outlet that may be named"},
		{`on: "a-{1..2}/1"`, `on: "a-{1..2}/01"`, "/on: no outlet that may be named"},
		{`on: "a-{1..2}/1"`, `on: "a-{1..2}/bank1"`, "/on: no bank that may be named"},
		{"feed: a-1/bank2", "feed: a-1/bank3", "/capping/bank/feed: no bank"},
		{"feeds: [b, b]", `feeds: [b, b]}
  more: {kind: cdu, water: {temperature: 30, flow: 80}, feeds: [b, b]`, "the PDU has no outlet left"},
		{"kind: plain,", "kind: gone,", "/pdus/b/kind: no kind of PDU"},
		{`  b: {kind: plain`, `  utility: {kind: plain`, "/pdus/utility: there is a feed"},
		{"utility: {breaker", "utility: {on: ups, breaker", "ends up hanging on itself"},
		{`"a-{1..2}": {kind: strip, on: board}`, `"a-{1..2}": {kind: strip, on: "b/{1..2}"}`, "ends up hanging on itself"},
		{"kind: chilled, set: 12", "kind: gone, set: 12", "/loops/facility/kind: no kind of loop"},
		{"kind: chilled, set: 12", "kind: chilled, water: {temperature: 8, flow: 1}", "/facility/loop: its chillers"},
		{"water: {temperature: 30, flow: 80}, set: 36", "set: 36", "/watered/water: nothing cools it"},
		{"water: {temperature: 30, flow: 80}, set: 36", "water: {temperature: 30, flow: 80}, loop: facility",
			"/watered/loop: it has either"},
		{"water: {temperature: 30, flow: 80}, set: 36", "water: {temperature: 30}", "/water/flow: left out"},
		{`loop: "facility"`, `loop: gone`, "loop: no loop"},
		{"water: {temperature: 30, flow: 80}, set: 36", "loop: watered", "/loops/watered: it ends up cooling itself"},
		{"hold: pressure, held: 60", "hold: pressure", "/held: how much"},
		{"hold: speed, held: 0.5", "hold: speed, held: 2", "/held: not from 0 to 1"},
		{"hold: pressure", "hold: head", "/hold: none of"},
		{"running: 1", "running: 3", "/running: no more pumps"},
		{"feeds: [ups]", "feeds: [ups, ups]", "/facility/feeds: one for each of 1"},
		{`chillerFeeds: [board, "a-2/3"]`, `chillerFeeds: [board]`, "/chillerFeeds: one for each of 2"},
		{"  sealed:\n    push", "  gone:\n    push", "/halls/gone: a hall that the roost does not have"},
		{"layout: sealed", "layout: dry", "/halls/second: the hall says nothing of its air"},
		{"dewPoint: 9", "dewPoint: 101", "/dewPoint: not from -100"},
		{"kind: crah, set: 22, speed: 0.5", "kind: gone, set: 22", "/kind: no kind of air handler"},
		{"speed: 0.5", "speed: 2", "/speed: not from 0 to 1"},
		{`feed: "a-{1..2}/4", loop: facility`, `loop: facility, water: {temperature: 8, flow: 80}`, "/loop: it has either"},
		{`feed: "a-{1..2}/4", loop: facility`, `loop: gone`, "/loop: no loop"},
		{"standing: 1, fan: 10, passes: 30", "standing: 1", "/loop: its kind has to say what it passes"},
		{"passes: 15,", "passes: 0,", "its kind has to say what it passes, as another loop"},
		{`"a-{1..2}/4"`, `"a-{1..2}"`, "/feed: a PDU is no outlet"},
		{"kind: rack, feed: utility", "kind: gone, feed: utility", "/whole/kind: no kind of capping"},
		{"kind: rack, feed: utility", "kind: rack, feed: ups", "/whole/limit: only that of a feed with a breaker"},
		{"kind: rack, feed: utility", "kind: rack, limit: 5, from: invented", "/whole/of: it has no device"},
		{"floor: 1, most: 2", "floor: 2, most: 2", "/floor: not below most"},
		{"limit: 5, floor: 1, most: 2, from: invented", "limit: 5", "/from: none of"},
		{`"r1/n{1..2}"`, `"r1/n1/gpu1/x"`, "/group/of: no name"},
		{`"r1/n{1..2}"`, `r1`, "/of/1: a name twice"},
		{"low: 0.1", "low: 1", "/training/low: not below high"},
		{"period: 2, ", "", "/training/period: left out"},
		{"of: [r1/n1/gpu1]", "of: []", "/training/of: it runs on no device"},
		{"door: {rack: r1, side: door}", "door: {rack: r1, loop: facility, side: door}", "/door/rack: it is at one of"},
		{"door: {rack: r1, side: door}", "door: {rack: r1, side: supply}", "/door/side: no side"},
		{"under: {hall: sealed", "under: {hall: gone", "/under/hall: not there"},
		{"side: ceiling}", "side: floor}", "/above/side: the hall has no such space"},
		{"aisle: sealed/hot-1", "aisle: sealed/cold-1", "/hot/aisle: not there"},
		{"airHandler: sealed/unit-2", "airHandler: second/unit-2", "/out/airHandler: not there"},
		{"loop: facility, side: supply", "loop: gone, side: supply", "/back/loop: not there"},
		{"unit: 18, ", "", "/offset: not 3 numbers from a unit"},
		{"unit: 18", "unit: 101", "/unit: not from 1 to 100"},
		{"feed: a-1, lag", "feed: a-1/1, lag", "/feed: no outlet"},
		{"lag: 60", "lag: -1", "/lag: not from 0"},
		{"error: -1", "error: 101", "/error: not from -100"},
	} {
		text := strings.Replace(full, c.old, c.now, 1)
		if text == full {
			t.Errorf("%q is not in the file", c.old)
			continue
		}
		_, err := readPlant(text)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q for %q: %v, want %q", c.now, c.old, err, c.want)
			continue
		}
		if !strings.HasPrefix(err.Error(), "is ") && !strings.HasPrefix(err.Error(), "has ") {
			t.Errorf("a refusal outside the vocabulary: %q", err)
		}
	}
	_, err := readPlant(strings.Replace(full, "runsOn: late", "runsOn: never", 1))
	if !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), "line 5") {
		t.Errorf("no line, or not of its kind: %v", err)
	}
}

// A layout is read once, however many halls are laid out by it.
func TestLayoutReadOnce(t *testing.T) {
	reads := 0
	_, err := plantfile.Read([]byte(head+"halls: {\"h{1..9}\": {layout: sealed, push: 1}}\n"), nil,
		plantfile.Lookup{Hall: func(name string) (*layoutfile.Hall, error) { reads++; return hallOf(name) }})
	if err != nil || reads != 1 {
		t.Errorf("%d reads, %v", reads, err)
	}
}

// A range that pairs is counted once, however many entries it is paired with.
func TestManyPaired(t *testing.T) {
	p, err := readPlant(head + "feeds: {\"w-{1..2000}\": {}, \"r-{1..2000}\": {on: \"w-{1..2000}\"}}\n")
	if err != nil {
		t.Fatal(err)
	}
	if on := p.Feeds["r-1999"].On; on != "w-1999" {
		t.Errorf("r-1999 is on %q", on)
	}
}

// The plants of the test roost read against its halls.
func TestExamples(t *testing.T) {
	files, err := filepath.Glob("../../testing/roost/plants/*.yaml")
	if err != nil || len(files) < 3 {
		t.Fatalf("%d plants, %v", len(files), err)
	}
	r := testRoost(t)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := plantfile.Read(data, nil, plantfile.Lookup{Hall: r.Hall}); err != nil {
			t.Errorf("%s: %v", file, err)
		}
	}
}
