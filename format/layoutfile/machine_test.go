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

func placed(m *layoutfile.Machine, name string) *layoutfile.Placed {
	i := slices.IndexFunc(m.Parts, func(p layoutfile.Placed) bool { return p.Name == name })
	if i < 0 {
		return nil
	}
	return &m.Parts[i]
}

func TestMachineBoxes(t *testing.T) {
	m, err := files{}.machine("node")
	testkit.Must(t, err)
	gpu := [3]float64{80, 130, 150}
	for name, want := range map[string]layoutfile.Placed{
		"gpu1":      {Box: layoutfile.Box{At: [3]float64{30, 190, 150}, Size: gpu}},
		"gpu4":      {Box: layoutfile.Box{At: [3]float64{330, 190, 150}, Size: gpu}},
		"gpu6":      {Box: layoutfile.Box{At: [3]float64{130, 190, 350}, Size: gpu}},
		"gpu6-port": {On: "gpu6", Box: layoutfile.Box{At: [3]float64{130, 190, 350}, Size: gpu}},
		"fan10":     {Box: layoutfile.Box{At: [3]float64{350, 20, 180}, Size: [3]float64{80, 120, 50}}},
		"tray":      {Box: layoutfile.Box{Size: [3]float64{440, 352, 850}}},
	} {
		if want.Name = name; placed(m, name) == nil || *placed(m, name) != want {
			t.Errorf("%s is %v, want %v", name, placed(m, name), want)
		}
	}
	if len(m.Parts) != len(hardware["node"]) || m.Unplaced != nil || m.Notices != nil {
		t.Errorf("%d parts have a place, and %v none; notices %q", len(m.Parts), m.Unplaced, m.Notices)
	}
}

// A part that only the chassis carries has no place, and one of a sled inside that the file places has the sled's.
func TestMachineForgotten(t *testing.T) {
	parts := map[string]layoutfile.Part{"tray": {Kind: "chassis"}, "sled": {Kind: "chassis", Board: "tray"},
		"card": {Kind: "board", Board: "tray"}, "gpu1": {Kind: "gpu", Board: "card"}, "gpu2": {Kind: "gpu", Board: "sled"}}
	read := func(rows string) *layoutfile.Machine {
		m, err := layoutfile.ReadMachine([]byte("apiVersion: roost/v1\nkind: Layout\nfrom: invented\nsize: [440, 43, 760]\n"+
			"parts: "+rows+"\n"), nil, parts)
		testkit.Must(t, err)
		return m
	}
	m := read("{sled: {at: [0, 0, 0], size: [200, 40, 300]}}")
	if want := []string{"no place is given for card, gpu1"}; !slices.Equal(m.Unplaced, []string{"card", "gpu1"}) ||
		!slices.Equal(m.Notices, want) || placed(m, "gpu1") != nil {
		t.Errorf("%q have no place, and it says %q", m.Unplaced, m.Notices)
	}
	if p := placed(m, "gpu2"); p == nil || p.On != "sled" || p.Size != [3]float64{200, 40, 300} {
		t.Errorf("a part of a sled is %+v", p)
	}
	if m := read("{card: {at: [0, 0, 0], size: [200, 40, 300]}}"); !slices.Equal(m.Unplaced, []string{"gpu2"}) {
		t.Errorf("%q have no place", m.Unplaced)
	}
}

func TestMachineGrid(t *testing.T) {
	const row = "step: [220, 0, 120], grid: [2, 1, 2]"
	for name, c := range map[string]struct {
		step string
		want [][3]float64
	}{
		"along one axis": {"step: [90, 0, 0]", [][3]float64{{60, 5, 340}, {150, 5, 340}, {240, 5, 340}, {330, 5, 340}}},
		"towards the front": {"step: [0, 0, -100.5]",
			[][3]float64{{60, 5, 340}, {60, 5, 239.5}, {60, 5, 139}, {60, 5, 38.5}}},
		"x before z": {row, [][3]float64{{60, 5, 340}, {280, 5, 340}, {60, 5, 460}, {280, 5, 460}}},
	} {
		text := with(t, tray, row, c.step)
		text, _, _ = strings.Cut(text, "air:")
		m, err := files{"tray": text}.machine("tray")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for i, want := range c.want {
			gpu := []string{"gpu1", "gpu2", "gpu3", "gpu4"}[i]
			if got := placed(m, gpu).At; got != want {
				t.Errorf("%s: %s is at %v, want %v", name, gpu, got, want)
			}
		}
	}
}

func TestMachineStreams(t *testing.T) {
	m, err := files{}.machine("node")
	testkit.Must(t, err)
	want := []layoutfile.Stream{
		{Name: "lower", Movers: strings.Fields("fan6 fan7 fan8 fan9 fan10"), Past: [][]string{{"cpu1", "cpu2"},
			strings.Fields("nic1 nic2 nic3 nic4 nic5 nic6 nic7 nic8 bmc")}},
		{Name: "upper", Movers: strings.Fields("fan1 fan2 fan3 fan4 fan5"), Past: [][]string{
			strings.Fields("gpu1 gpu2 gpu3 gpu4"), strings.Fields("gpu5 gpu6 gpu7 gpu8"),
			strings.Fields("psu1 psu2 psu3 psu4 psu5 psu6")}},
	}
	if !reflect.DeepEqual(m.Air, want) || m.Liquid != nil || m.Airflow != layoutfile.FrontToRear {
		t.Errorf("air %v and liquid %v, %s", m.Air, m.Liquid, m.Airflow)
	}
	// Coolant goes where its pipes do, so its stages are held to no place, and a part may be in a stream of each.
	m, err = files{}.machine("tray")
	testkit.Must(t, err)
	want = []layoutfile.Stream{{Name: "left", Past: [][]string{{"cpu1"}, {"gpu3"}, {"gpu1"}}},
		{Name: "right", Past: [][]string{{"cpu2"}, {"gpu2"}, {"gpu4"}}}}
	if !reflect.DeepEqual(m.Liquid, want) || len(m.Air) != 1 {
		t.Errorf("liquid %v and air %v", m.Liquid, m.Air)
	}
	if want := []string{"no place is given for cpu1, cpu2"}; !slices.Equal(m.Unplaced, []string{"cpu1", "cpu2"}) ||
		!slices.Equal(m.Notices, want) {
		t.Errorf("%q have no place, and it says %q", m.Unplaced, m.Notices)
	}
	m, err = files{}.machine("cdu")
	testkit.Must(t, err)
	want = []layoutfile.Stream{{Name: "facility", Past: [][]string{{"exchanger"}}},
		{Name: "rack", Past: [][]string{}, Movers: []string{"pump1", "pump2"}, CooledBy: "exchanger"}}
	if !reflect.DeepEqual(m.Liquid, want) || m.Notices != nil {
		t.Errorf("liquid %v, and it says %q of a file that places nothing", m.Liquid, m.Notices)
	}
}

func TestMachineMovers(t *testing.T) {
	for text, says := range map[string][]string{
		"pumps: [psu1]": nil, "pumps: [pump1, gpu1]": {"/pumps of the stream rack has gpu1, which is no fan, pump or supply"}} {
		m, err := layoutfile.ReadMachine([]byte(with(t, cdu, `pumps: ["pump{1..2}"]`, text)), nil, map[string]layoutfile.Part{
			"psu1": {Kind: "psu"}, "pump1": {Kind: "pump"}, "gpu1": {Kind: "gpu"}, "exchanger": {Kind: "exchanger"}})
		testkit.Must(t, err)
		if !slices.Equal(m.Notices, says) {
			t.Errorf("%s: it says %q", text, m.Notices)
		}
	}
}

const (
	noPart    = "names what is no component of the hardware"
	noName    = "no name that a thing may have here"
	outOfSpan = "a length out of range"
)

var machineChanges = []change{
	{"a part that is none", "bmc: {at", "bmb: {at", "/parts/bmb: " + noName},
	{"a part placed twice", "bmc: {at: [390", "\"nic{8..8}\": {at: [390", "/parts/nic{8..8}: a name that is there already"},
	{"8 names in a grid of 4", "grid: [4, 1, 2]", "grid: [4, 1, 1]",
		"/parts/gpu{1..8}/grid: holds another number than the 8 parts"},
	{"8 names in a grid of 9", "grid: [4, 1, 2]", "grid: [3, 1, 3]",
		"/parts/gpu{1..8}/grid: holds another number than the 8 parts"},
	{"a grid of nothing", "grid: [4, 1, 2]", "grid: [4, 0, 2]", "/parts/gpu{1..8}/grid/1: out of range"},
	{"a grid of a plane", "grid: [4, 1, 2]", "grid: [4, 2]", "/parts/gpu{1..8}/grid: not a list of 3 numbers"},
	{"two axes and no grid", ", grid: [4, 1, 2]", "",
		"/parts/gpu{1..8}/step: along more than one axis, where a grid has to say how many along each"},
	{"a step along no axis", "step: [70, 0, 0]", "step: [0, 0, 0]", "/parts/psu{1..6}/step: along no axis"},
	{"no step", ", step: [70, 0, 0]", "", "/parts/psu{1..6}/step: not a list of 3 numbers"},
	{"a step for one", "size: [40, 50, 130]", "size: [40, 50, 130], step: [1, 0, 0]",
		"/parts/bmc: a step or a grid, and one part"},
	{"no place", "at: [390, 20, 670], ", "", "/parts/bmc/at: not a list of 3 numbers"},
	{"no size of a part", ", size: [40, 50, 130]", "", "/parts/bmc/size: not a list of 3 numbers"},
	{"a flat part", "size: [40, 50, 130]", "size: [40, 0, 130]", "/parts/bmc/size/1: " + outOfSpan},
	{"a part before the front", "at: [390, 20, 670]", "at: [390, 20, -1]", "/parts/bmc/at/2: " + outOfSpan},
	{"a part no number has", "at: [390, 20, 670]", "at: [390, 20, .nan]", "/parts/bmc/at/2: a number that is neither " +
		"decimal digits nor 0x and hexadecimal digits"},
	{"boxes that overlap", "[100, 0, 200], grid", "[70, 0, 200], grid", "/parts/gpu{1..8}: gpu2 and gpu1 overlap"},
	{"boxes that touch, the first to the right", "at: [30, 190, 150], size: [80, 130, 150], step: [100, 0, 200]",
		"at: [350, 190, 150], size: [80, 130, 150], step: [-80, 0, 200]", ""},
	{"boxes that touch", "[100, 0, 200], grid", "[80, 0, 200], grid", ""},
	{"a part that sticks out", "step: [70, 0, 0]", "step: [80, 0, 0]", "/parts/psu{1..6}: psu6 sticks out of the machine"},
	{"a part up to the side", "at: [390, 20, 670]", "at: [400, 20, 670]", ""},
	{"a port in the box of its board", "  bmc:", "  gpu2-port: {at: [140, 200, 160], size: [10, 10, 10]}\n  bmc:", ""},
	{"a port in the box of another", "  bmc:", "  gpu2-port: {at: [240, 200, 160], size: [10, 10, 10]}\n  bmc:",
		"/parts/gpu{1..8}: gpu3 and gpu2-port overlap"},
	{"stages against their places", `["gpu{1..4}", "gpu{5..8}"`, `["gpu{5..8}", "gpu{1..4}"`,
		"/air/upper/past/1: its parts stand no further along the air than those before"},
	{"air the other way", "parts:", "airflow: rear-to-front\nparts:",
		"/air/lower/past/1: its parts stand no further along the air than those before"},
	{"air of no way", "parts:", "airflow: up\nparts:", "/airflow: neither front-to-rear nor rear-to-front"},
	{"a part in two streams", `["cpu{1..2}",`, `[gpu1, "cpu{1..2}",`, "/air/upper/past/0: gpu1 is passed already"},
	{"a part twice in a stage", `["nic{1..8}", bmc]`, `["nic{1..8}", nic3]`, "/air/lower/past/1/1: a name twice"},
	{"a stage of nothing", `["nic{1..8}", bmc]`, `[]`, "has a value of the wrong type"},
	{"a stage of a number", `["nic{1..8}", bmc]`, `[7]`, "has a value of the wrong type"},
	{"a stage of what is no part", `["nic{1..8}", bmc]`, `[bmb]`, "/air/lower/past/1: " + noPart},
	{"a fan that is no part", `["fan{6..10}"]`, `["fan{6..11}"]`, "/air/lower/fans: " + noPart},
	{"pumps in air", `lower: {fans:`, `lower: {pumps:`, "has an unknown field"},
	{"a stream of nothing", `, past: ["cpu{1..2}", ["nic{1..8}", bmc]]`, "",
		"/air/lower: a stream that is past nothing and cooled by nothing"},
	{"a stream cooled by what is no part", `lower: {fans:`, `lower: {cooledBy: coil, fans:`, "/air/lower/cooledBy: " + noPart},
	{"a stream cooled by what it is past", `lower: {fans:`, `lower: {cooledBy: cpu1, fans:`,
		"/air/lower/past/0: cpu1 is what cools the stream, and is past in the one that takes the heat away"},
	{"a stream with a range", "lower:", "\"lower{1..2}\":", "/air/lower{1..2}: " + noName},
	{"liquid with no stream", "air:", "liquid: {}\nair:", "/liquid: no stream: left out, the way of a coolant is not known"},
	{"fans in liquid", "air:", "liquid: {a: {fans: [fan1], past: [gpu1]}}\nair:", "has an unknown field"},
	{"a part in two branches", "air:", "liquid: {a: {past: [gpu1]}, b: {past: [gpu2, gpu1]}}\nair:",
		"/liquid/b/past/1: gpu1 is passed already"},
	{"no from", "from: invented\n", "", "/from: none of measured, data-sheet, published, fitted, read-off-a-figure and invented"},
	{"a long after", "size: [440", "after: \"" + strings.Repeat("x", 1025) + "\"\nsize: [440", "/after: over 1024 bytes"},
	{"no size", "size: [440, 352, 850]\n", "", "/size: not a list of 3 numbers"},
	{"two ranges in a name", `"fan{1..5}"`, `"fan{1..5}{1..2}"`, "/parts/fan{1..5}{1..2}: does not hold one range in braces"},
	{"more names than allowed", `"fan{1..5}"`, `"fan{1..4096}"`, "/parts/fan{1..4096}: stands for more than are allowed"},
	{"another kind", "kind: Layout", "kind: Rack", "is of another kind"},
}

// A part may be in the box of the one that carries it, whichever of the two the file places first.
func TestMachineCarried(t *testing.T) {
	const text = "apiVersion: roost/v1\nkind: Layout\nfrom: invented\nsize: [100, 100, 100]\nparts:\n" +
		"  a: {at: [0, 0, 0], size: [50, 50, 50]}\n  b: {at: [10, 10, 10], size: [5, 5, 5]}\n"
	for board, part := range map[string]string{"a": "b", "b": "a"} {
		parts := map[string]layoutfile.Part{board: {Kind: "gpu"}, part: {Kind: "port", Board: board}}
		if _, err := layoutfile.ReadMachine([]byte(text), nil, parts); err != nil {
			t.Errorf("%s on %s: %v", part, board, err)
		}
	}
}

func TestMachineRefusals(t *testing.T) {
	refusals(t, node, func(text string) error { _, err := files{"node": text}.machine("node"); return err }, machineChanges)
	const empty = "apiVersion: roost/v1\nkind: Layout\nfrom: invented\nsize: [1, 1, 1]\nair: {}\n"
	if _, err := layoutfile.ReadMachine([]byte(empty), nil, nil); err == nil ||
		testkit.Unlined(err.Error()) != invalid+"/air: no stream: left out, the way of the air is not known" {
		t.Errorf("air with no stream: %v", err)
	}
}
