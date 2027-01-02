// SPDX-License-Identifier: BSD-3-Clause

package layoutfile_test

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/testkit"
)

// An invented rack with every number of physics: a manifold with a drop, a door with a coil, and a device in a slot.
const airRack = `apiVersion: roost/v1
kind: Rack
from: invented
size: [600, 2300, 1200]
units: 48
foot: 90
inset: 100
physics: {from: published, leak: 1.5, gap: 0.25, hotShare: 0.1, byMix: true}
door:
  depth: 130
  from: data-sheet
  coil: {ua: 1925, flow: 66.5, water: 40, exponent: 0.45, waterExponent: 0.8, waterPart: 0.22}
  stores: 50000
  drag: [2.5, 6.5]
  bypass: 0.125
  push: 20
  fans: 100
  passes: 6
slots:
  "tray-{1..2}": {platform: tray, unit: 8}
  plate: {device: plate, unit: 20, units: 2}
  box: {device: box, unit: 24, units: 1, faces: rear}
manifolds:
  main: {serves: ["tray-{1..2}", plate], drop: {flow: 24, drop: 15}}
`

// Every kind of aisle: a contained one with its numbers, one without, and sides that are open, one with a depth of its own.
const airHall = `apiVersion: roost/v1
kind: Hall
from: invented
size: [9000, 3500, 12000]
rows:
  row-1: {at: [1500, 1800], faces: south, racks: {"{1..2}": node-rack}}
  row-2: {at: [1500, 4200], faces: north, racks: {"{1..2}": node-rack}}
  row-3: {at: [1500, 6600], faces: south, racks: {"{1..3}": node-rack}}
  row-4: {at: [1500, 9000], faces: north, racks: {"{1..2}": node-rack}}
aisles:
  hot-1: {contains: hot, rows: [row-1, row-2]}
  hot-2: {contains: hot, rows: [row-3, row-4]}
physics:
  from: invented
  volume: 110
  structure: {stores: 4000000, passes: 1500}
  floor: {volume: 30}
  ceiling: {volume: 20, leak: 60}
  aisles:
    hot-1: {leak: 1.8, opening: 120}
    "row-{1,2}/front": {opening: 60}
    row-3/front: {depth: 600}
`

func filled(place string, is float64) layoutfile.Filled {
	return layoutfile.Filled{Place: place, Is: is}
}

func TestRackPhysics(t *testing.T) {
	k, err := files{"r": airRack}.rack("r")
	testkit.Must(t, err)
	want := &layoutfile.RackPhysics{Source: layoutfile.Source{From: "published"}, Leak: 1.5, Gap: 0.25, HotShare: 0.1,
		ByMix: true}
	if !reflect.DeepEqual(k.Physics, want) {
		t.Errorf("the rack is %+v", k.Physics)
	}
	door := &layoutfile.DoorPhysics{Source: layoutfile.Source{From: "data-sheet"}, Stores: 50000, Drag: [2]float64{2.5, 6.5},
		Coil:   layoutfile.Exchanger{UA: 1925, Flow: 66.5, Water: 40, Exponent: 0.45, WaterExponent: 0.8, WaterPart: 0.22},
		Bypass: 0.125, Push: 20, Fans: 100, Passes: 6}
	if !reflect.DeepEqual(k.Door.Physics, door) || k.Door.Size[2] != 130 {
		t.Errorf("the door is %+v", k.Door.Physics)
	}
	if m := k.Manifolds[0]; !reflect.DeepEqual(m.Drop, &layoutfile.Drop{Flow: 24, Drop: 15}) {
		t.Errorf("the drop is %+v", m.Drop)
	}
	if k.Notices != nil {
		t.Errorf("it says %q", k.Notices)
	}
}

// What is left out is told with what it is taken to be, and invented numbers are told of.
func TestRackPhysicsFilled(t *testing.T) {
	head, _, _ := strings.Cut(nodeRack, "slots:")
	const door = "door: {from: invented, coil: {watts: 30000, difference: 25, flow: 60, water: 80}, stores: 1, drag: [0, 1]}\n"
	k, err := files{"r": head + "physics: {from: invented}\n" + door + "slots: {}\n"}.rack("r")
	testkit.Must(t, err)
	want := []layoutfile.Filled{filled("gap", 0), filled("hotShare", 0.2), filled("leak", 0.96)}
	if p := k.Physics; !slices.Equal(p.Filled, want) || p.Leak != 0.96 || p.HotShare != 0.2 || p.Gap != 0 || p.ByMix {
		t.Errorf("the rack is %+v", p)
	}
	want = []layoutfile.Filled{filled("bypass", 0), filled("coil/exponent", 0.7), filled("coil/waterExponent", 0.7),
		filled("coil/waterPart", 0.5), filled("fans", 0), filled("passes", 0), filled("push", 0)}
	coil := layoutfile.Exchanger{Watts: 30000, Difference: 25, Flow: 60, Water: 80, Exponent: 0.7, WaterExponent: 0.7,
		WaterPart: 0.5}
	if d := k.Door.Physics; !slices.Equal(d.Filled, want) || d.Coil != coil || k.Door.Size[2] != 0 {
		t.Errorf("the door is %+v", d)
	}
	if says := []string{"/physics: every number is invented", "/door: every number is invented"}; !slices.Equal(k.Notices, says) {
		t.Errorf("it says %q", k.Notices)
	}
}

// A slot may hold a device, which takes the units that the slot says and breathes as its front looks.
func TestRackDevice(t *testing.T) {
	k, err := files{"r": airRack}.rack("r")
	testkit.Must(t, err)
	want := []layoutfile.Spot{
		{Name: "plate", Device: "plate", Unit: 20, Units: 2, Faces: "front", Breathes: "front", Manifold: "main",
			Box: layoutfile.Box{At: [3]float64{0, 934.55, 100}, Size: [3]float64{600, 88.9, 1100}}},
		{Name: "box", Device: "box", Unit: 24, Units: 1, Faces: "rear", Breathes: "rear",
			Box: layoutfile.Box{At: [3]float64{0, 1112.35, 0}, Size: [3]float64{600, 44.45, 1100}}}}
	if got := k.Spots[2:]; !reflect.DeepEqual(got, want) {
		t.Errorf("the spots are %+v", got)
	}
	k, err = files{"r": with(t, airRack, `serves: ["tray-{1..2}", plate]`, `serves: ["tray-{1..2}"]`)}.rack("r")
	testkit.Must(t, err)
	if says := []string{"no manifold brings a coolant to plate"}; !slices.Equal(k.Notices, says) {
		t.Errorf("it says %q", k.Notices)
	}
}

func TestHallPhysics(t *testing.T) {
	h, err := files{"pod": airHall}.hall("pod")
	testkit.Must(t, err)
	// An aisle is as large as its box, and a side as wide as the racks that stand open there, as high as they are and as deep
	// as it says: row-3 has one rack past the end of its aisle.
	const contained, rack = 1200 * 2300 * 1200 / 1e9, 0.6 * 2.3 * 1.2
	want := []layoutfile.AisleAir{
		{Name: "hot-1", Side: "hot", Contained: true, Volume: contained, Leak: 1.8, Opening: 120},
		{Name: "hot-2", Side: "hot", Contained: true, Volume: contained},
		{Name: "row-1/front", Side: "cold", Volume: 2 * rack, Opening: 60, Depth: 1200},
		{Name: "row-2/front", Side: "cold", Volume: 2 * rack, Opening: 60, Depth: 1200},
		{Name: "row-3/front", Side: "cold", Volume: 3 * rack / 2, Depth: 600},
		{Name: "row-3/rear", Side: "hot", Volume: rack, Depth: 1200},
		{Name: "row-4/front", Side: "cold", Volume: 2 * rack, Depth: 1200},
	}
	for i := range h.Physics.Aisles {
		h.Physics.Aisles[i].Volume = float64(int(h.Physics.Aisles[i].Volume*1e6+0.5)) / 1e6
	}
	for i := range want {
		want[i].Volume = float64(int(want[i].Volume*1e6+0.5)) / 1e6
	}
	if !reflect.DeepEqual(h.Physics.Aisles, want) {
		t.Errorf("the aisles are %+v", h.Physics.Aisles)
	}
	p := *h.Physics
	p.Aisles, p.Filled = nil, nil
	if !reflect.DeepEqual(p, layoutfile.HallPhysics{Source: layoutfile.Source{From: "invented"}, Volume: 110, Layers: 3,
		Stack:     0.5,
		Structure: layoutfile.Structure{Stores: 4000000, Passes: 1500}, Floor: &layoutfile.Plenum{Volume: 30},
		Ceiling: &layoutfile.Plenum{Volume: 20, Leak: 60}}) {
		t.Errorf("the air is %+v", p)
	}
	all := []layoutfile.Filled{filled("aisles/hot-2/leak", 0), filled("aisles/hot-2/opening", 0),
		filled("aisles/row-1/front/depth", 1200), filled("aisles/row-2/front/depth", 1200),
		filled("aisles/row-3/front/opening", 0), filled("aisles/row-3/rear/depth", 1200),
		filled("aisles/row-3/rear/opening", 0), filled("aisles/row-4/front/depth", 1200),
		filled("aisles/row-4/front/opening", 0), filled("floor/leak", 0), filled("stack", 0.5)}
	if !slices.Equal(h.Physics.Filled, all) {
		t.Errorf("filled in: %+v", h.Physics.Filled)
	}
	if says := "/physics: every number is invented"; !slices.Contains(h.Notices, says) {
		t.Errorf("it says %q", h.Notices)
	}
	head, _, _ := strings.Cut(airHall, "physics:")
	h, err = files{"pod": head + "physics: {from: measured, volume: 5}\n"}.hall("pod")
	testkit.Must(t, err)
	if got := h.Physics; got.Floor != nil || got.Ceiling != nil || got.Structure != (layoutfile.Structure{}) ||
		!slices.Contains(got.Filled, filled("structure/passes", 0)) || len(got.Aisles) != 7 || h.Notices != nil {
		t.Errorf("the least there is: %+v, and it says %q", got, h.Notices)
	}
}

// A row whose machines breathe from the rear of the rack has its cold side there.
func TestHallBackwards(t *testing.T) {
	const hall = `apiVersion: roost/v1
kind: Hall
from: invented
size: [9000, 3500, 12000]
rows:
  a: {at: [1500, 1800], faces: south, racks: {"1": r}}
physics: {from: invented, volume: 5}
`
	rear := with(t, nodeRack, ", faces: rear", "")
	rear = with(t, rear, `platform: node, unit: 2`, `platform: node, unit: 2, faces: rear`)
	for name, c := range map[string]struct{ rack, front, rear string }{
		"as the rack": {nodeRack, "cold", "hot"},
		"turned":      {rear, "hot", "cold"},
	} {
		h, err := files{"pod": hall, "r": c.rack}.hall("pod")
		testkit.Must(t, err)
		if a := h.Physics.Aisles; a[0].Side != c.front || a[1].Side != c.rear {
			t.Errorf("%s: %+v", name, a)
		}
	}
}

// A rack and a hall that say nothing of physics read and print as they did.
func TestNoPhysics(t *testing.T) {
	for name, read := range map[string]func() (any, error){
		"rack": func() (any, error) { return files{}.rack("node-rack") },
		"door": func() (any, error) {
			return files{"r": with(t, trayRack, "slots:", "door: {depth: 130}\nslots:")}.rack("r")
		},
		"hall": func() (any, error) { return files{}.hall("pod") },
	} {
		v, err := read()
		testkit.Must(t, err)
		out, err := json.Marshal(v)
		testkit.Must(t, err)
		for _, key := range []string{`"physics"`, `"device"`, `"drop"`} {
			if strings.Contains(string(out), key) {
				t.Errorf("%s has %s", name, key)
			}
		}
	}
}

const need = "left out, and no other number can stand for it"

var rackAirChanges = []change{
	{"no from", "from: published, ", "", "/physics/from: " + layoutfile.NoFrom},
	{"a leak below 0", "leak: 1.5", "leak: -1", "/physics/leak: not from 0 to 6e+07"},
	{"a gap below 0", "gap: 0.25", "gap: -1", "/physics/gap: not from 0 to 6e+07"},
	{"a share above 1", "hotShare: 0.1", "hotShare: 1.5", "/physics/hotShare: not from 0 to 1"},
	{"a drop with no physics", "physics: {from: published, leak: 1.5, gap: 0.25, hotShare: 0.1, byMix: true}\n", "",
		"/manifolds/main/drop: in a rack with no physics, which would say where it is from"},
	{"a drop with no flow", "flow: 24, ", "", "/manifolds/main/drop/flow: " + need},
	{"a drop of nothing", "drop: 15", "drop: 0", "/manifolds/main/drop/drop: not above 0"},
	{"a door with no from", "  from: data-sheet\n", "", "/door/from: " + layoutfile.NoFrom},
	{"a door with no coil", "  coil: {ua: 1925, flow: 66.5, water: 40, exponent: 0.45, waterExponent: 0.8, waterPart: 0.22}\n",
		"", "/door/coil: " + need},
	{"a coil of both forms", "ua: 1925, ", "ua: 1925, watts: 1, difference: 1, ", "/door/coil/ua: it has either ua, or watts " +
		"and difference"},
	{"a coil of neither form", "ua: 1925, ", "", "/door/coil/ua: it has either ua, or watts and difference"},
	{"watts without a difference", "ua: 1925, ", "watts: 100, ", "/door/coil/difference: " + need},
	{"a coil of no conductance", "ua: 1925", "ua: 0", "/door/coil/ua: not above 0"},
	{"a coil of no air", "flow: 66.5, ", "", "/door/coil/flow: " + need},
	{"a coil of no water", "water: 40", "water: -1", "/door/coil/water: not from 0 to 1e+09"},
	{"an exponent above 1", "exponent: 0.45", "exponent: 2", "/door/coil/exponent: not from 0 to 1"},
	{"an exponent of water above 1", "waterExponent: 0.8", "waterExponent: 2", "/door/coil/waterExponent: not from 0 to 1"},
	{"a part all of water", "waterPart: 0.22", "waterPart: 1", "/door/coil/waterPart: not below 1"},
	{"a door that stores nothing", "  stores: 50000\n", "", "/door/stores: " + need},
	{"one number of drag", "drag: [2.5, 6.5]", "drag: [2.5]", "/door/drag: not a list of 2 numbers"},
	{"a drag below 0", "drag: [2.5, 6.5]", "drag: [2.5, -1]", "/door/drag/1: not from 0 to 1e+09"},
	{"no drag", "drag: [2.5, 6.5]", "drag: [0, 0]", "/door/drag: a door costs the air some pressure"},
	{"all of the air by", "bypass: 0.125", "bypass: 1", "/door/bypass: not below 1"},
	{"fans that hold back", "push: 20", "push: -1", "/door/push: not from 0 to 1e+09"},
	{"fans that give power", "fans: 100", "fans: -1", "/door/fans: not from 0 to 1e+09"},
	{"water that goes back", "passes: 6", "passes: -1", "/door/passes: not from 0 to 1e+09"},
	{"both in a slot", "{device: box,", "{platform: leaf, device: box,", "/slots/box/device: beside a platform: a slot holds " +
		"one thing"},
	{"a device that is not there", "device: box", "device: bin", "/slots/box/device: a device that the roost does not have"},
	{"a device that is no name", "device: box", "device: ../box", "/slots/box/device: no name of a device"},
	{"a device of no height", "units: 1, faces", "faces", "/slots/box: no units, and no layout of a platform to tell them"},
	{"a dry device on a manifold", `plate], drop`, `box], drop`, "/manifolds/main/serves: box is a device with no circuit of " +
		"coolant"},
}

var hallAirChanges = []change{
	{"no from", "  from: invented\n  volume", "  volume", "/physics/from: " + layoutfile.NoFrom},
	{"no volume", "  volume: 110\n", "", "/physics/volume: " + need},
	{"a room of nothing", "volume: 110", "volume: 0", "/physics/volume: not above 0"},
	{"no layer", "volume: 110\n", "volume: 110\n  layers: 0\n", "/physics/layers: not a whole number from 1 to 8"},
	{"layers past all", "volume: 110\n", "volume: 110\n  layers: 9\n", "/physics/layers: not a whole number from 1 to 8"},
	{"a stack below none", "volume: 110\n", "volume: 110\n  stack: -0.1\n", "/physics/stack: not from 0 to 1"},
	{"a stack past all", "volume: 110\n", "volume: 110\n  stack: 1.5\n", "/physics/stack: not from 0 to 1"},
	{"a part of a layer", "volume: 110\n", "volume: 110\n  layers: 2.5\n", "/physics/layers: not a whole number from 1 to 8"},
	{"a structure below 0", "stores: 4000000", "stores: -1", "/physics/structure/stores: not from 0 to 1e+09"},
	{"a structure that takes none", "passes: 1500", "passes: -1", "/physics/structure/passes: not from 0 to 1e+09"},
	{"a floor of no volume", "{volume: 30}", "{leak: 1}", "/physics/floor/volume: " + need},
	{"a ceiling that leaks inwards", "leak: 60", "leak: -1", "/physics/ceiling/leak: not from 0 to 6e+07"},
	{"an aisle that is not there", "hot-1: {leak", "hot-3: {leak", "/physics/aisles/hot-3: no contained aisle of the hall"},
	{"a depth of a contained aisle", "leak: 1.8, ", "depth: 900, ",
		"/physics/aisles/hot-1/depth: the rows say how deep a contained aisle is"},
	{"a side of no row", "row-3/front", "row-5/front", "/physics/aisles/row-5~1front: no row of the hall"},
	{"a side that is none", "row-3/front", "row-3/left", "/physics/aisles/row-3~1left: " + noName},
	{"a side that is all in an aisle", "row-3/front", "row-1/rear",
		"/physics/aisles/row-1~1rear: no rack of the row has its rear in the open room"},
	{"a side with gaps", "depth: 600", "leak: 1", "/physics/aisles/row-3~1front/leak: a side of a row that is open has no gaps " +
		"to the room"},
	{"gaps that hold nothing", "leak: 1.8, ", "holds: 0, ", "/physics/aisles/hot-1/holds: not above 0"},
	{"a hold below 0", "leak: 1.8, ", "holds: -1, ", "/physics/aisles/hot-1/holds: not from 0 to 1e+09"},
	{"a side that holds a pressure", "depth: 600", "holds: 20", "/physics/aisles/row-3~1front/holds: a side of a row that " +
		"is open has no containment to give way"},
	{"a side twice", "row-3/front", "row-2/front", "/physics/aisles/row-{1,2}~1front: a name that is there already"},
	{"gaps below 0", "leak: 1.8", "leak: -1", "/physics/aisles/hot-1/leak: not from 0 to 6e+07"},
	{"an opening below 0", "opening: 60", "opening: -1", "/physics/aisles/row-{1,2}~1front/opening: not from 0 to 6e+07"},
	{"a side of no depth", "depth: 600", "depth: 0", "/physics/aisles/row-3~1front/depth: not from 0.001 to 1e+06"},
}

func TestPhysicsRefusals(t *testing.T) {
	refusals(t, airRack, func(text string) error { _, err := files{"r": text}.rack("r"); return err }, rackAirChanges)
	refusals(t, airHall, func(text string) error { _, err := files{"pod": text}.hall("pod"); return err }, hallAirChanges)
}

func TestHallLayers(t *testing.T) {
	for now, want := range map[string]int{"": 3, "  layers: 1\n": 1, "  layers: 8\n": 8} {
		h, err := files{"pod": strings.Replace(airHall, "volume: 110\n", "volume: 110\n"+now, 1)}.hall("pod")
		testkit.Must(t, err)
		of := func(f layoutfile.Filled) bool { return f.Place == "layers" }
		if h.Physics.Layers != want || slices.ContainsFunc(h.Physics.Filled, of) {
			t.Errorf("%s: %d layers, filled %v", now, h.Physics.Layers, h.Physics.Filled)
		}
	}
}

// What a containment holds is not filled in: one that says nothing of it never gives way.
func TestWhatAContainmentHolds(t *testing.T) {
	text := strings.Replace(airHall, "leak: 1.8, ", "leak: 1.8, holds: 20, ", 1)
	h, err := files{"pod": text}.hall("pod")
	testkit.Must(t, err)
	holds := map[string]float64{}
	for _, a := range h.Physics.Aisles {
		if a.Holds != 0 {
			holds[a.Name] = a.Holds
		}
	}
	if !maps.Equal(holds, map[string]float64{"hot-1": 20}) {
		t.Errorf("the aisles hold %v", holds)
	}
	if slices.ContainsFunc(h.Physics.Filled, func(f layoutfile.Filled) bool { return strings.HasSuffix(f.Place, "/holds") }) {
		t.Errorf("filled in: %+v", h.Physics.Filled)
	}
}

// The side of an aisle and the pressure that it holds have in JSON the words of the resolved plant.
func TestAisleAirInJSON(t *testing.T) {
	text := strings.Replace(airHall, "leak: 1.8, ", "leak: 1.8, holds: 20, ", 1)
	h, err := files{"pod": text}.hall("pod")
	testkit.Must(t, err)
	b, err := json.Marshal(h.Physics.Aisles[0])
	testkit.Must(t, err)
	for _, want := range []string{`"side":"hot"`, `"holds":20`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in %s", want, b)
		}
	}
}

// Which of several faults is told does not go by the order of a map.
func TestTheFirstFaultOfAnAisleIsTheSame(t *testing.T) {
	text := strings.Replace(airHall, `"row-{1,2}/front": {opening: 60}`, `row-1/front: {opening: -1}
    row-2/front: {opening: -1}`, 1)
	for range 40 {
		if _, err := (files{"pod": text}).hall("pod"); err == nil || !strings.Contains(err.Error(), "row-1~1front/opening") {
			t.Fatalf("%v", err)
		}
	}
}
