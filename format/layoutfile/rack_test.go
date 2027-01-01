// SPDX-License-Identifier: BSD-3-Clause

package layoutfile_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/testkit"
)

func TestRackSpots(t *testing.T) {
	k, err := files{}.rack("node-rack")
	testkit.Must(t, err)
	server := func(name string, unit int, y float64) layoutfile.Spot {
		return layoutfile.Spot{Name: name, Platform: "node", Unit: unit, Units: 8, Faces: "front", Breathes: "front",
			Box: layoutfile.Box{At: [3]float64{80, y, 100}, Size: [3]float64{440, 352, 850}}}
	}
	// A switch that is turned round and blows out at its ports breathes with the servers.
	leaf := func(name string, unit int, y float64) layoutfile.Spot {
		return layoutfile.Spot{Name: name, Platform: "leaf", Unit: unit, Units: 1, Faces: "rear", Breathes: "front",
			Box: layoutfile.Box{At: [3]float64{80, y, 600}, Size: [3]float64{440, 43, 500}}}
	}
	want := []layoutfile.Spot{server("node-1", 2, 134.45), server("node-2", 10, 490.05), server("node-3", 18, 845.65),
		server("node-4", 26, 1201.25), leaf("leaf-1", 40, 1823.55), leaf("leaf-2", 41, 1868)}
	if !reflect.DeepEqual(k.Spots, want) {
		t.Errorf("the spots are %+v", k.Spots)
	}
	if k.Units != 48 || k.Pitch != 44.45 || k.Foot != 90 || k.Size != [3]float64{600, 2300, 1200} || k.Notices != nil {
		t.Errorf("the rack is %+v", k)
	}
}

func TestRackUnits(t *testing.T) {
	for name, c := range map[string]struct {
		file  files
		units []int // of node-1, then the lowest unit of node-2 and its height
	}{
		"a height of 8 units and a bit":  {files{"node": with(t, node, "440, 352", "440, 357")}, []int{8, 10}},
		"a height of more than the bit":  {files{"node": with(t, node, "440, 352", "440, 358")}, []int{9, 11}},
		"units of an open rack":          {files{"node-rack": with(t, nodeRack, "foot: 90", "pitch: 45.7")}, []int{8, 10}},
		"units that are lower":           {files{"node-rack": with(t, nodeRack, "foot: 90", "pitch: 40")}, []int{9, 11}},
		"a step of more than the height": {files{"node-rack": with(t, nodeRack, "unit: 2", "unit: 2, step: 9")}, []int{8, 11}},
		"a step down":                    {files{"node-rack": with(t, nodeRack, "unit: 2", "unit: 30, step: -9")}, []int{8, 21}},
	} {
		k, err := c.file.rack("node-rack")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		at := func(name string) layoutfile.Spot {
			return k.Spots[slices.IndexFunc(k.Spots, func(s layoutfile.Spot) bool { return s.Name == name })]
		}
		if got := []int{at("node-1").Units, at("node-2").Unit}; !slices.Equal(got, c.units) {
			t.Errorf("%s: %v, want %v", name, got, c.units)
		}
	}
}

// What has no size known takes all that its units give, and only what has a platform breathes.
func TestRackUnknown(t *testing.T) {
	k, err := files{"node-rack": with(t, nodeRack, "slots:", "slots:\n  panel: {unit: 48, units: 1}\n"+
		"  box: {platform: bare, unit: 45, units: 2, faces: rear}")}.rack("node-rack")
	testkit.Must(t, err)
	want := []layoutfile.Spot{
		{Name: "box", Platform: "bare", Unit: 45, Units: 2, Faces: "rear", Breathes: "rear",
			Box: layoutfile.Box{At: [3]float64{0, 2045.8, 0}, Size: [3]float64{600, 88.9, 1100}}},
		{Name: "panel", Unit: 48, Units: 1, Faces: "front",
			Box: layoutfile.Box{At: [3]float64{0, 2179.15, 100}, Size: [3]float64{600, 44.45, 1100}}}}
	if got := k.Spots[len(k.Spots)-2:]; !reflect.DeepEqual(got, want) {
		t.Errorf("the spots are %+v", got)
	}
}

// A door is behind the machines: it makes the rack deeper, and moves nothing that stands in it.
func TestRackDoor(t *testing.T) {
	without, err := files{}.rack("tray-rack")
	testkit.Must(t, err)
	for name, c := range map[string]struct {
		door  string
		depth float64
	}{"a door 130 deep": {"door: {depth: 130}", 130}, "a door of no known depth": {"door: {}", 0}} {
		k, err := files{"tray-rack": with(t, trayRack, "slots:", c.door+"\nslots:")}.rack("tray-rack")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		want := layoutfile.Door{Box: layoutfile.Box{At: [3]float64{0, 0, 1200}, Size: [3]float64{600, 2300, c.depth}}}
		if k.Door == nil || *k.Door != want || k.Size != [3]float64{600, 2300, 1200 + c.depth} {
			t.Errorf("%s: %+v, of a rack %v large", name, k.Door, k.Size)
		}
		if !reflect.DeepEqual(k.Spots, without.Spots) || len(k.Manifolds) != 1 {
			t.Errorf("%s: the spots are %+v", name, k.Spots)
		}
	}
	if without.Door != nil {
		t.Errorf("a rack that states none has the door %+v", without.Door)
	}
}

func TestRackManifolds(t *testing.T) {
	on := func(k *layoutfile.Rack) (n int) {
		for _, s := range k.Spots {
			if s.Manifold == "main" {
				n++
			}
		}
		return n
	}
	k, err := files{}.rack("tray-rack")
	testkit.Must(t, err)
	if len(k.Manifolds) != 1 || k.Manifolds[0].Name != "main" || k.Manifolds[0].FedBy != "cdu" ||
		len(k.Manifolds[0].Serves) != 18 || on(k) != 18 || k.Notices != nil {
		t.Errorf("the manifolds are %+v, %d are on it, and it says %q", k.Manifolds, on(k), k.Notices)
	}
	k, err = files{"tray-rack": with(t, trayRack, "fedBy: cdu, ", "")}.rack("tray-rack")
	testkit.Must(t, err)
	if k.Manifolds[0].FedBy != "" || k.Notices != nil {
		t.Errorf("fed from outside: %+v, and it says %q", k.Manifolds, k.Notices)
	}
	k, err = files{"tray-rack": with(t, trayRack, `serves: ["tray-{1..18}"]`, `serves: ["tray-{1..8}"]`)}.rack("tray-rack")
	testkit.Must(t, err)
	if want := []string{"no manifold brings a coolant to tray-9, tray-10, tray-11, tray-12, tray-13, tray-14, tray-15, " +
		"tray-16 and 2 more"}; !slices.Equal(k.Notices, want) {
		t.Errorf("it says %q", k.Notices)
	}
}

var rackChanges = []change{
	{"a unit used twice", "unit: 40", "unit: 33", "/slots/node-{1..4}: node-4 and leaf-1 are both in unit 33"},
	{"over the top", "unit: 40", "unit: 48", "/slots/leaf-{1..2}: leaf-2 is past the units of the rack"},
	{"up to the top", "unit: 40", "unit: 47", ""},
	{"a unit 0", "unit: 40", "unit: 0", "/slots/leaf-{1..2}/unit: left out, or no unit of the rack"},
	{"below the bottom", "unit: 40", "unit: 1, step: -1", "/slots/leaf-{1..2}: leaf-2 is past the units of the rack"},
	{"a step for one", "slots:", "slots:\n  box: {unit: 1, units: 1, step: 2}", "/slots/box/step: for one slot, or out of range"},
	{"a platform that is not there", "platform: leaf", "platform: loaf",
		"/slots/leaf-{1..2}/platform: a platform that the roost does not have"},
	{"a platform that is no name", "platform: leaf", "platform: ../leaf", "/slots/leaf-{1..2}/platform: no name of a platform"},
	{"units beside a layout", "unit: 40", "unit: 40, units: 1",
		"/slots/leaf-{1..2}/units: a height that the layout of the platform tells"},
	{"units nothing tells", "platform: leaf", "platform: bare",
		"/slots/leaf-{1..2}: no units, and no layout of a platform to tell them"},
	{"no units at all", "slots:", "slots:\n  box: {unit: 1, units: 0}", "/slots/box/units: out of range"},
	{"a side of a hall", "faces: rear", "faces: south", "/slots/leaf-{1..2}/faces: neither front nor rear"},
	{"a machine wider than the rack", "[600, 2300, 1200]", "[430, 2300, 1200]",
		"/slots/leaf-{1..2}: wider or deeper than the rack has room for"},
	{"a machine deeper than the rack", "inset: 100", "inset: 351",
		"/slots/node-{1..4}: wider or deeper than the rack has room for"},
	{"a machine as deep as the rack", "inset: 100", "inset: 350", ""},
	{"more units than its height", "foot: 90", "foot: 200", "/units: higher than the rack in all"},
	{"no units of the rack", "units: 48\n", "", "/units: left out or out of range"},
	{"a pitch of nothing", "foot: 90", "pitch: 0", "/pitch: left out or out of range"},
	{"a foot below the floor", "foot: 90", "foot: -1", "/foot: left out or out of range"},
	{"a door left empty", "slots:", "door:\nslots:", "/door: a null, which would read as left out"},
	{"a door of no depth", "slots:", "door: {depth: 0}\nslots:", "/door/depth: a length out of range"},
	{"a slot with the name of the door", "slots:", "slots:\n  door: {unit: 1, units: 1}", "/slots/door: " + noName},
	{"a machine that reaches into the door", "inset: 100", "inset: 351\ndoor: {depth: 130}",
		"/slots/node-{1..4}: wider or deeper than the rack has room for"},
	{"a slot that is a number", "slots:", "slots:\n  \"7\": {unit: 1, units: 1}", "/slots/7: " + noName},
	{"a range where none is served", "slots:", "manifolds: {\"m{1..2}\": {serves: [leaf-1]}}\nslots:",
		"/manifolds/m{1..2}: a range: each manifold serves slots of its own"},
}

var manifoldChanges = []change{
	{"a machine with no liquid", `serves: ["tray-{1..18}"]`, `serves: [leaf-1]`,
		"/manifolds/main/serves: leaf-1 has no stream of liquid from outside in its layout"},
	{"what is no slot", `serves: ["tray-{1..18}"]`, `serves: ["tray-{1..19}"]`,
		"/manifolds/main/serves: tray-19 is no slot of the rack"},
	{"nothing served", `, serves: ["tray-{1..18}"]`, "", "/manifolds/main/serves: left out, or none"},
	{"fed by what sends nothing", "fedBy: cdu", "fedBy: leaf-1",
		"/manifolds/main/fedBy: a machine with no stream of liquid that it cools"},
	{"fed by what is no slot", "fedBy: cdu", "fedBy: cdu-1", "/manifolds/main/fedBy: no slot of the rack"},
	{"fed by what it serves", "fedBy: cdu", "fedBy: tray-1", "/manifolds/main/serves: tray-1 feeds the manifold"},
	{"a manifold with the name of the door", "  main:", "  door:", "/manifolds/door: " + noName},
	{"a manifold with the name of a slot", "  main:", "  tray-1:",
		"/manifolds/tray-1: the name of a slot, and a site calls either by its name"},
	{"a slot on two", "manifolds:", "manifolds:\n  more: {serves: [tray-2]}",
		"/manifolds/more/serves: tray-2 is on the manifold main already"},
}

// Units that feed each other have no coolant from anywhere, and one that feeds another does.
func TestRackFeeders(t *testing.T) {
	rack := with(t, trayRack, "  cdu: {platform: cdu, unit: 1}", "  cdu: {platform: cdu, unit: 45, units: 4}\n"+
		"  second: {platform: cdu, unit: 1}\n  third: {platform: cdu, unit: 26}")
	rack = strings.Replace(rack, ", units: 4", "", 1)
	for name, c := range map[string]struct{ rows, says string }{
		"one after the other": {"x: {fedBy: cdu, serves: [second]}\n  y: {fedBy: second, serves: [third]}", ""},
		"each other": {"x: {fedBy: cdu, serves: [second]}\n  y: {fedBy: second, serves: [cdu]}",
			invalid + "/manifolds/x/fedBy: cdu is fed by what it feeds"},
		"a ring of three beside the first": {"x: {fedBy: second, serves: [third]}\n  y: {fedBy: third, serves: [cdu]}\n" +
			"  z: {fedBy: cdu, serves: [second]}", invalid + "/manifolds/x/fedBy: second is fed by what it feeds"},
	} {
		_, err := files{"r": with(t, rack, `main: {fedBy: cdu, serves: ["tray-{1..18}"]}`, c.rows)}.rack("r")
		if (err == nil) != (c.says == "") || err != nil && testkit.Unlined(err.Error()) != c.says {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
}

func TestRackRefusals(t *testing.T) {
	refusals(t, nodeRack, func(text string) error { _, err := files{"node-rack": text}.rack("node-rack"); return err },
		rackChanges)
	refusals(t, trayRack, func(text string) error { _, err := files{"tray-rack": text}.rack("tray-rack"); return err },
		manifoldChanges)
	head, _, _ := strings.Cut(nodeRack, "slots:")
	deep := with(t, head, "inset: 100", "inset: 1200") + "slots: {box: {unit: 1, units: 1}}\n"
	if _, err := (files{"r": deep}).rack("r"); err == nil ||
		testkit.Unlined(err.Error()) != invalid+"/slots/box: wider or deeper than the rack has room for" {
		t.Errorf("a slot with no depth left: %v", err)
	}
	many := with(t, with(t, with(t, head, "units: 48", "units: 4096"), "foot: 90", "pitch: 1"), "2300", "5000") +
		`slots: {"s{1..4096}": {unit: 1, units: 1}, t: {unit: 1, units: 1}}` + "\n"
	if _, err := (files{"r": many}).rack("r"); err == nil ||
		testkit.Unlined(err.Error()) != invalid+"/slots/t: stands for more than are allowed" {
		t.Errorf("one name more than allowed: %v", err)
	}
	if _, err := (files{"r": head}).rack("r"); err == nil ||
		testkit.Unlined(err.Error()) != invalid+"/slots: left out: a rack with nothing in it says {}" {
		t.Errorf("no slots: %v", err)
	}
	if k, err := (files{"r": head + "slots: {}\n"}).rack("r"); err != nil || len(k.Spots) != 0 {
		t.Errorf("an empty rack: %+v, %v", k, err)
	}
	// What fails below a file is no refusal of the file.
	broken := errors.New("broken")
	fails := func(string) (*layoutfile.Machine, error) { return nil, broken }
	_, err := layoutfile.ReadRack([]byte(nodeRack), nil, fails, files{}.device)
	if !errors.Is(err, broken) || errors.Is(err, layoutfile.ErrInvalid) {
		t.Errorf("a platform that cannot be read: %v", err)
	}
}
