// SPDX-License-Identifier: BSD-3-Clause

package layoutfile_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/testkit"
)

func stand(h *layoutfile.Hall, row string, number int) layoutfile.Stand {
	return h.Stands[slices.IndexFunc(h.Stands, func(s layoutfile.Stand) bool { return s.Row == row && s.Number == number })]
}

func TestHallStands(t *testing.T) {
	h, err := files{}.hall("pod")
	testkit.Must(t, err)
	size := [3]float64{600, 2300, 1200}
	for _, want := range []layoutfile.Stand{
		{Row: "row-1", Number: 1, Rack: "node-rack", Faces: "south", RearAisle: "hot-1",
			Box: layoutfile.Box{At: [3]float64{1500, 0, 1800}, Size: size}},
		{Row: "row-3", Number: 8, Rack: "node-rack", Faces: "south", RearAisle: "hot-2",
			Box: layoutfile.Box{At: [3]float64{5700, 0, 6600}, Size: size}},
		{Row: "row-4", Number: 2, Rack: "node-rack", Faces: "north", RearAisle: "hot-2",
			Box: layoutfile.Box{At: [3]float64{2100, 0, 9000}, Size: size}},
	} {
		if got := stand(h, want.Row, want.Number); got != want {
			t.Errorf("%s/%d is %+v, want %+v", want.Row, want.Number, got, want)
		}
	}
	if len(h.Stands) != 32 || h.Notices != nil {
		t.Errorf("%d racks, and it says %q", len(h.Stands), h.Notices)
	}
	want := []layoutfile.Aisle{
		{Name: "hot-1", Contains: "hot", Rows: [2]string{"row-1", "row-2"},
			Box: layoutfile.Box{At: [3]float64{1500, 0, 3000}, Size: [3]float64{4800, 2300, 1200}}},
		{Name: "hot-2", Contains: "hot", Rows: [2]string{"row-3", "row-4"},
			Box: layoutfile.Box{At: [3]float64{1500, 0, 7800}, Size: [3]float64{4800, 2300, 1200}}}}
	if !reflect.DeepEqual(h.Aisles, want) {
		t.Errorf("the aisles are %+v", h.Aisles)
	}
}

// Racks of a row stand side by side from its west or south end, whichever way they face, with their fronts in one line.
func TestHallRows(t *testing.T) {
	short := with(t, with(t, nodeRack, "[600, 2300, 1200]", "[800, 2250, 1000]"), "inset: 100", "inset: 10")
	for faces, want := range map[string][2][3]float64{
		"south": {{1500, 0, 1800}, {2150, 0, 1800}},
		"north": {{1500, 0, 1800}, {2150, 0, 2000}},
		"west":  {{1500, 0, 1800}, {1500, 0, 2450}},
		"east":  {{1500, 0, 1800}, {1700, 0, 2450}},
	} {
		h, err := files{"short": short, "pod": `apiVersion: roost/v1
kind: Hall
from: invented
size: [9000, 3500, 12000]
rows:
  a: {at: [1500, 1800], faces: ` + faces + `, gap: 50, racks: {"2": short, "1": node-rack}}
`}.hall("pod")
		testkit.Must(t, err)
		if got := [2][3]float64{h.Stands[0].At, h.Stands[1].At}; got != want {
			t.Errorf("%s: the racks are at %v, want %v", faces, got, want)
		}
		size := [3]float64{800, 2250, 1000}
		if faces == "east" || faces == "west" {
			size = [3]float64{1000, 2250, 800}
		}
		if h.Stands[1].Size != size {
			t.Errorf("%s: the second is %v large, want %v", faces, h.Stands[1].Size, size)
		}
	}
}

func TestHallAir(t *testing.T) {
	const cold = `apiVersion: roost/v1
kind: Hall
from: invented
size: [9000, 3500, 12000]
rows:
  a: {at: [1500, 1800], faces: east, racks: {"{1..2}": node-rack}}
  b: {at: [4000, 1200], faces: west, racks: {"{1..2}": node-rack}}
aisles:
  c: {contains: cold, rows: [b, a]}
`
	turned := with(t, nodeRack, ", faces: rear", "")
	for name, c := range map[string]struct {
		file    files
		row     string
		in, out string // of leaf-1
		notices []string
	}{
		"as the servers": {files{}, "row-1", "", "hot-1", nil},
		"not turned": {files{"node-rack": turned}, "row-1", "hot-1", "", []string{
			"leaf-1, leaf-2, of each node-rack in row-1, take their air from the hot aisle hot-1",
			"leaf-1, leaf-2, of each node-rack in row-2, take their air from the hot aisle hot-1",
			"leaf-1, leaf-2, of each node-rack in row-3, take their air from the hot aisle hot-2",
			"leaf-1, leaf-2, of each node-rack in row-4, take their air from the hot aisle hot-2"}},
		"a cold aisle": {files{"pod": cold}, "a", "c", "", nil},
		"not turned at a cold aisle": {files{"pod": cold, "node-rack": turned}, "a", "", "c", []string{
			"leaf-1, leaf-2, of each node-rack in a, blow into the cold aisle c",
			"leaf-1, leaf-2, of each node-rack in b, blow into the cold aisle c"}},
	} {
		h, err := c.file.hall("pod")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		k, err := c.file.rack("node-rack")
		testkit.Must(t, err)
		s := stand(h, c.row, 1)
		if in, out := s.Air(&k.Spots[4]); in != c.in || out != c.out || k.Spots[4].Name != "leaf-1" {
			t.Errorf("%s: %s breathes %q and blows into %q, want %q and %q", name, k.Spots[4].Name, in, out, c.in, c.out)
		}
		if !slices.Equal(h.Notices, c.notices) {
			t.Errorf("%s: it says %q", name, h.Notices)
		}
	}
	h, err := files{"pod": cold}.hall("pod")
	testkit.Must(t, err)
	if want := (layoutfile.Box{At: [3]float64{2700, 0, 1800}, Size: [3]float64{1300, 2300, 600}}); h.Aisles[0].Box != want {
		t.Errorf("the aisle is %v, want %v: where both rows stand along it", h.Aisles[0].Box, want)
	}
}

// A rack is at an aisle that it stands along, whatever the rest of its row is at, and a row may have an aisle for each of two
// rows that stand across from it.
func TestHallPartOfARow(t *testing.T) {
	const hall = `apiVersion: roost/v1
kind: Hall
from: invented
size: [9000, 3500, 12000]
rows:
  long: {at: [1000, 1800], faces: south, racks: {"{1..6}": node-rack}}
  left: {at: [1000, 4200], faces: north, racks: {"{1..2}": node-rack}}
  right: {at: [WEST, 4200], faces: north, racks: {"{1..2}": node-rack}}
aisles:
`
	const one, two = "  a: {contains: hot, rows: [long, left]}\n", "  b: {contains: hot, rows: [right, long]}\n"
	turned := with(t, nodeRack, ", faces: rear", "")
	for name, c := range map[string]struct {
		west, aisles string
		at           []string
	}{
		"one aisle":              {"3400", one, []string{"a", "a", "", "", "", ""}},
		"two with a cross aisle": {"3400", one + two, []string{"a", "a", "", "", "b", "b"}},
		"two that touch":         {"2200", one + two, []string{"a", "a", "b", "b", "", ""}},
		"a rack partly at each":  {"2500", one + two, []string{"a", "a", "b", "b", "b", ""}},
	} {
		h, err := files{"pod": with(t, hall, "WEST", c.west) + c.aisles, "node-rack": turned}.hall("pod")
		testkit.Must(t, err)
		for i, want := range c.at {
			if s := stand(h, "long", i+1); s.RearAisle != want || s.FrontAisle != "" {
				t.Errorf("%s: rack %d is at %q and %q, want %q behind it", name, i+1, s.RearAisle, s.FrontAisle, want)
			}
		}
		told := 0
		for _, n := range h.Notices {
			if strings.Contains(n, " in long, ") {
				told++
			}
		}
		if want := strings.Count(c.aisles, "\n"); told != want {
			t.Errorf("%s: %d notices of the long row, want %d: %q", name, told, want, h.Notices)
		}
	}
	// A rack that stands across from the ends of two rows is at the one that it has more of.
	for west, want := range map[string]string{"at: [1150, 1800]": "a", "at: [1400, 1800]": "b"} {
		text := with(t, with(t, hall, "WEST", "2300"), "at: [1000, 1800]", west)
		h, err := files{"pod": text + one + two}.hall("pod")
		testkit.Must(t, err)
		if s := stand(h, "long", 2); s.RearAisle != want {
			t.Errorf("%s: the second rack is at %q, want %q", west, s.RearAisle, want)
		}
	}
}

// What an aisle contains and whether a rack has a cooled door are two choices, and each hall may have made all of them.
func TestHallMixed(t *testing.T) {
	const mixed = `apiVersion: roost/v1
kind: Hall
from: invented
size: [3000, 3500, 16000]
rows:
  "open-{1,2}": {at: [600, 0], step: [0, 2600], faces: south, racks: {"1": node-rack, "2": door-rack}}
  cold-1: {at: [600, 5200], faces: north, racks: {"1": node-rack, "2": door-rack}}
  cold-2: {at: [600, 7800], faces: south, racks: {"1": node-rack, "2": door-rack}}
  hot-1: {at: [600, 10400], faces: south, racks: {"1": node-rack, "2": door-rack}}
  hot-2: {at: [600, 13000], faces: north, racks: {"1": node-rack, "2": door-rack}}
aisles:
  cold: {contains: cold, rows: [cold-1, cold-2]}
  hot: {contains: hot, rows: [hot-1, hot-2]}
`
	f := files{"pod": mixed, "door-rack": with(t, nodeRack, "slots:", "door: {depth: 130}\nslots:")}
	h, err := f.hall("pod")
	testkit.Must(t, err)
	if len(h.Stands) != 12 || h.Notices != nil {
		t.Errorf("%d racks, and it says %q", len(h.Stands), h.Notices)
	}
	for _, c := range []struct {
		row     string
		z       [2]float64 // of the rack without a door and of the one with it, whose fronts are in one line
		in, out string
	}{
		{"open-1", [2]float64{0, 0}, "", ""}, {"open-2", [2]float64{2600, 2600}, "", ""},
		{"cold-1", [2]float64{5330, 5200}, "cold", ""}, {"cold-2", [2]float64{7800, 7800}, "cold", ""},
		{"hot-1", [2]float64{10400, 10400}, "", "hot"}, {"hot-2", [2]float64{13130, 13000}, "", "hot"},
	} {
		for i, name := range []string{"node-rack", "door-rack"} {
			k, err := f.rack(name)
			testkit.Must(t, err)
			s := stand(h, c.row, i+1)
			if in, out := s.Air(&k.Spots[0]); in != c.in || out != c.out {
				t.Errorf("%s/%d breathes %q and blows into %q, want %q and %q", c.row, i+1, in, out, c.in, c.out)
			}
			if s.At[2] != c.z[i] || s.Size != k.Size || (k.Door != nil) != (i == 1) {
				t.Errorf("%s/%d is at %v and %v large, want it at %v", c.row, i+1, s.At, s.Size, c.z[i])
			}
		}
	}
	want := [][2]float64{{6530, 1270}, {11730, 1270}} // where each contained aisle begins and how wide it is
	for i, a := range h.Aisles {
		if got := [2]float64{a.At[2], a.Size[2]}; got != want[i] {
			t.Errorf("the aisle %s is at %v, want %v", a.Name, got, want[i])
		}
	}
}

var hallChanges = []change{
	{"rows that overlap", "[1500, 4200]", "[1500, 2900]", "/rows/row-{2,4}: row-2/1 and row-1/1 overlap"},
	{"a row that leaves the hall", "size: [9000", "size: [6299", "/rows/row-{1,3}: row-1/8 is not inside of the hall"},
	{"a rack higher than the hall", "3500", "2299", "/rows/row-{1,3}: row-1/1 is not inside of the hall"},
	{"a gap in the numbers", `"{1..8}"`, `"{1..3,5..8}"`, "/rows/row-{1,3}/racks: no rack 4, where there are 7"},
	{"numbers from 0", `"{1..8}"`, `"{0..7}"`, "/rows/row-{1,3}/racks/{0..7}: " + noName},
	{"a number twice", `{"{1..8}": node-rack}`, `{"{1..8}": node-rack, "8": tray-rack}`,
		"/rows/row-{1,3}/racks/{1..8}: a name that is there already"},
	{"no racks", `, racks: {"{1..8}": node-rack}`, "", "/rows/row-{1,3}/racks: left out, or none"},
	{"a rack that is not there", "node-rack", "nod-rack", "/rows/row-{1,3}/racks/{1..8}: a rack that the roost does not have"},
	{"a rack that is no name", "node-rack", "../pod", "/rows/row-{1,3}/racks/{1..8}: no name of a rack"},
	{"a row that faces nowhere", "faces: south", "faces: front", "/rows/row-{1,3}/faces: none of north, south, east and west"},
	{"no corner", "at: [1500, 1800], ", "", "/rows/row-{1,3}/at: not a list of 2 numbers"},
	{"no step", "step: [0, 4800], ", "", "/rows/row-{1,3}/step: not a list of 2 numbers"},
	{"a step for one", "rows:", `rows:` + "\n" + `  a: {at: [0, 0], step: [1, 1], faces: south, racks: {"1": node-rack}}`,
		"/rows/a/step: a step, and one row"},
	{"racks that come closer", "faces: south", "faces: south, gap: -1", "/rows/row-{1,3}/gap: " + outOfSpan},
	{"an aisle of the wrong side", "contains: hot", "contains: cold",
		"/aisles/hot-{1..2}: row-1 and row-2 do not both turn their front sides to each other"},
	{"rows that face alike", "faces: north", "faces: south",
		"/aisles/hot-{1..2}: row-1 and row-2 do not both turn their rear sides to each other"},
	{"an aisle of warm air", "contains: hot", "contains: warm", "/aisles/hot-{1..2}/contains: neither hot nor cold"},
	{"an aisle of one row", `, "row-{2,4}"]`, "]", "/aisles/hot-{1..2}/rows: not the two rows that the aisle is between"},
	{"rows that do not pair up", `"row-{2,4}"]`, `"row-{2..4}"]`, "/aisles/hot-{1..2}/rows/1: 3 rows for 2 aisles"},
	{"an aisle of no row", `"row-{2,4}"]`, `"row-{2,5}"]`, "/aisles/hot-{1..2}/rows/1: no row of the hall"},
	{"a row between", `["row-{1,3}", "row-{2,4}"]`, `["row-{1,3}", "row-{4,2}"]`,
		"/aisles/hot-{1..2}: row-2/1 stands between row-1 and row-4"},
	{"rows past each other", "[1500, 4200], step", "[6300, 4200], step", "/rows/row-{2,4}: row-2/5 is not inside of the hall"},
	{"two aisles behind a row", "aisles:", "aisles:\n  a: {contains: hot, rows: [row-1, row-2]}",
		"/aisles/hot-{1..2}/rows/0: row-1 is at a on that side already"},
	{"more racks than allowed", "size: [9000, 3500, 12000]\nrows:", "size: [40000, 3500, 400000]\nrows:\n" +
		`  "a{1..100}": {at: [0, 20000], step: [0, 2000], faces: south, racks: {"{1..50}": node-rack}}`,
		"/rows/a{1..100}: stands for more than are allowed"},
	{"no rows", "rows:", "row:", "has an unknown field"},
}

func TestHallRefusals(t *testing.T) {
	refusals(t, pod, func(text string) error { _, err := files{"pod": text}.hall("pod"); return err }, hallChanges)
	apart := with(t, with(t, pod, "[9000", "[19000"), "[1500, 4200]", "[6300, 4200]")
	if _, err := (files{"pod": apart}).hall("pod"); err == nil || testkit.Unlined(err.Error()) !=
		invalid+"/aisles/hot-{1..2}: row-1 and row-2 do not stand across from each other" {
		t.Errorf("rows past each other: %v", err)
	}
}

// An aisle is as high as the highest rack of its two rows, whichever of them that is in.
func TestHallAisleHeight(t *testing.T) {
	low := with(t, nodeRack, "2300", "2250")
	for _, row := range []string{"south", "north"} {
		text := with(t, pod, "faces: "+row+`, racks: {"{1..8}": node-rack}`, "faces: "+row+`, racks: {"{1..8}": low}`)
		h, err := files{"pod": text, "low": low}.hall("pod")
		testkit.Must(t, err)
		if h.Aisles[0].Size[1] != 2300 {
			t.Errorf("with the row that faces %s lower, the aisle is %v high", row, h.Aisles[0].Size[1])
		}
	}
}
