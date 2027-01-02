// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/platform/physics"
)

// sealed is the plant of that name of the test roost, with each pair of texts replaced.
func sealed(t *testing.T, pairs ...string) string {
	t.Helper()
	data, err := os.ReadFile("../../testing/roost/plants/sealed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(text, pairs[i]) {
			t.Fatalf("%q is not in the plant", pairs[i])
		}
		text = strings.Replace(text, pairs[i], pairs[i+1], 1)
	}
	return text
}

// strips are PDUs of 40 outlets, and the feed power made of one, so that every cord takes an outlet.
var strips = []string{"kinds:\n", "kinds:\n  pdus: {strip: {from: invented, outlets: 40}}\n",
	"feeds:\n  power: {breaker: main, rating: 90000, from: invented}\n",
	"pdus: {power: {kind: strip, on: wall}}\nfeeds:\n  wall: {}\n"}

// noJobs leaves out the job, which runs on trays that other stands do not have.
var noJobs = []string{`jobs:
  training: {from: invented, of: ["t1/tray-{1..4}", "t2/tray-{1..4}"], high: 1, low: 0.1, period: 2}`, ""}

func fromRoost(t *testing.T) plantfile.Lookup {
	t.Helper()
	r := testRoost(t)
	return plantfile.Lookup{Hall: r.Hall, Device: r.Device, Platform: func(name string) (*physics.Device, error) {
		d := &physics.Device{Feeds: []physics.Feed{{}}}
		switch name {
		case "liquid-tray":
			d.Coolant = make([]physics.Coolant, 2)
			d.Parts = []physics.Part{{Name: "gpu1", Busy: 700, Load: "load"}, {Name: "cpu1", Idle: 150}}
		case "gpu-node":
			d.Parts = []physics.Part{{Name: "gpu1", Busy: 700}}
			d.Air.Streams = []physics.Stream{{Name: "upper", Full: 0.5}}
		case "sealed-leaf":
			d.Parts = []physics.Part{{Name: "asic", Busy: 1, Load: "load"}}
		case "sealed-cdu":
		default:
			return nil, layoutfile.ErrAbsent
		}
		return d, nil
	}}
}

// leaves are the watts that the leaf of each tray rack needs, as its draw is a signal's to tell.
var leaves = []string{`"t{1..2}": {at: "sealed/row-2/{1..2}", feeds: [power]}`,
	`"t{1..2}": {at: "sealed/row-2/{1..2}", feeds: [power], slots: {"tray-{1..4}": {}, leaf: {loads: {asic: 200}}}}`}

// withFans gives the cooled doors fans, and the rack with its own manifold a second one that the same unit feeds.
func withFans(t *testing.T) plantfile.Lookup {
	t.Helper()
	lookup := fromRoost(t)
	hall := lookup.Hall
	lookup.Hall = func(name string) (*layoutfile.Hall, error) {
		h, err := hall(name)
		if err == nil {
			h.Racks["sealed-door-rack"].Door.Physics.Fans = 2
			own := h.Racks["sealed-own-rack"]
			own.Manifolds = append(own.Manifolds, layoutfile.Manifold{Name: "aux", FedBy: "cdu"})
		}
		return h, err
	}
	return lookup
}

func resolve(t *testing.T, s *plantfile.Stands, pairs ...string) (*plantfile.Plant, error) {
	t.Helper()
	return resolveBy(t, fromRoost(t), s, pairs...)
}

func resolveBy(t *testing.T, lookup plantfile.Lookup, s *plantfile.Stands, pairs ...string) (*plantfile.Plant, error) {
	t.Helper()
	f, err := plantfile.Read([]byte(sealed(t, append(slices.Clone(leaves), pairs...)...)), nil, lookup)
	if err != nil {
		return nil, err
	}
	return f.With(s)
}

func mustResolve(t *testing.T, pairs ...string) *plantfile.Plant {
	t.Helper()
	p, err := resolve(t, nil, pairs...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func asJSON(t testing.TB, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if g, w := fmt.Sprint(got), fmt.Sprint(want); g != w {
		t.Errorf("%s: %s, not %s", what, g, w)
	}
}

func TestWith(t *testing.T) {
	p := mustResolve(t)
	eq(t, "the units of a rack with slots", p.Units["n1/node-1"].Rack+" "+p.Units["n1/node-1"].Platform, "n1 gpu-node")
	if _, ok := p.Units["n1/leaf"]; ok {
		t.Error("a slot that is not filled has a unit")
	}
	eq(t, "a device in a slot", p.Units["own/spare"].Device, "tray")
	eq(t, "cords cycle through the feeds", p.Units["own/spare"].Feeds, []string{"power", "power"})
	eq(t, "one loop for two circuits", p.Units["t1/tray-1"].Loops, []string{"trays", "trays"})
	eq(t, "no circuit", p.Units["n1/node-1"].Loops, []string(nil))
	eq(t, "the door", p.Stands["d2"].DoorLoop, "doors")
	eq(t, "a unit that the manifold's rack says", p.Loops["own-loop"].From, []string{"own/cdu"})
	eq(t, "pumps on the unit's cords", p.Loops["trays"].Feeds, []string{"power", "power"})
	eq(t, "load", p.Units["n1/node-1"].Load, 1.0)
	eq(t, "loads", p.Units["t1/leaf"].Loads, map[string]float64{"asic": 200})
	eq(t, "files of racks, each once", len(p.Racks), 5)
	pod := p.Halls["sealed"].Pods[0]
	eq(t, "pod", []any{pod.Name, pod.Aisle, pod.Rows}, []any{"p1", "hot-1", []string{"row-1", "row-2"}})
	alone := p.Halls["sealed"].Pods[1]
	eq(t, "a pod of a rack", []any{alone.Name, alone.Racks, alone.Aisle}, []any{"p2", []string{"row-3/3"}, ""})
	if again := mustResolve(t); !bytes.Equal(asJSON(t, p), asJSON(t, again)) {
		t.Error("two resolutions differ")
	}
}

// What stands decides the volume of an open aisle, and which way its row is turned.
func TestOpenAisles(t *testing.T) {
	turned := false
	air := func(s *plantfile.Stands) map[string]layoutfile.AisleAir {
		lookup := fromRoost(t)
		hall := lookup.Hall
		lookup.Hall = func(name string) (*layoutfile.Hall, error) {
			h, err := hall(name)
			for i := range h.Racks["sealed-rack"].Spots {
				if turned {
					h.Racks["sealed-rack"].Spots[i].Breathes = layoutfile.Rear
				}
			}
			if turned {
				// The aisle behind the row is closed, and no machine may breathe from that.
				for i := range h.Stands {
					if h.Stands[i].Row == "row-1" {
						h.Stands[i].RearAisle = ""
					}
				}
				h.Physics.Aisles = append(h.Physics.Aisles, layoutfile.AisleAir{Name: "row-1/rear", Depth: 1200})
			}
			return h, err
		}
		f, err := plantfile.Read([]byte(sealed(t, noJobs...)), nil, lookup)
		if err != nil {
			t.Fatal(err)
		}
		p, err := f.With(s)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]layoutfile.AisleAir{}
		for _, a := range p.Halls["sealed"].Room.Physics.Aisles {
			out[a.Name] = a
		}
		return out
	}
	one := &plantfile.Stands{Racks: map[string]plantfile.StandRack{"n": {At: "sealed/row-1/1",
		Slots: map[string]plantfile.StandSlot{"node-1": {}}}}}
	got := air(one)
	if _, ok := got["row-3/front"]; ok {
		t.Error("an aisle beside a row where nothing stands")
	}
	eq(t, "one rack's width, height and the depth", got["row-1/front"].Volume, 0.6*2.3*1.2)
	eq(t, "what it holds", got["row-1/front"].Side, "cold")
	turned = true
	eq(t, "what it holds of a row that is turned round", air(one)["row-1/front"].Side, "hot")
}

func TestOutlets(t *testing.T) {
	p := mustResolve(t, append(slices.Clone(strips),
		"pdus: {power: {kind: strip, on: wall}}", `pdus: {power: {kind: strip, on: wall}, more: {kind: strip, on: "power/2"}}`,
		"  wall: {}\n",
		"  wall: {}\n  ats: {on: wall, from: invented, transfer: {other: power/1, waits: 1, gap: 1, returns: 1}}\n",
		`feed: cooling, water`, `feed: "power/{3..4}", water`, `feeds: [cooling]}`, `feeds: [power]}`)...)
	seen := map[string]int{}
	for _, u := range p.Units {
		for _, f := range u.Feeds {
			seen[f]++
		}
	}
	for f, n := range seen {
		if n != 1 || !strings.HasPrefix(f, "power/") || slices.Contains([]string{"power/1", "power/2", "power/3", "power/4"}, f) {
			t.Errorf("%d cords on %s", n, f)
		}
	}
	eq(t, "the pump of a loop takes the first free outlet", p.Loops["doors"].Feeds, []string{"power/5"})
	eq(t, "and the units the next", p.Units["d1/node-1"].Feeds, []string{"power/6"})
}

// Each is what the sealed plant comes to with some of its texts replaced, as a value of the plant.
func TestWithAssigns(t *testing.T) {
	const own, doors = "own-loop: {serves: [own/main]}", `doors: {serves: [n3/door, "d{1..2}/door"]}`
	const racksOfDoors = `"d{1..2}": {at: "sealed/row-3/{1..2}", feeds: [power]`
	const trays = `trays: {from: [pumps/cdu], serves: ["t{1..2}/main"]}`
	twoCords := []string{"pumps: {at: sealed/row-2/3, feeds: [power]}",
		"pumps: {at: sealed/row-2/3, slots: {cdu: {feeds: [power, cooling]}}}"}
	for name, c := range map[string]struct {
		pairs []string
		got   func(*plantfile.Plant) any
		want  any
	}{
		"pumps that are said": {[]string{own, "own-loop: {from: [pumps/cdu], serves: [own/main]}"},
			func(p *plantfile.Plant) any { return p.Loops["own-loop"].From }, []string{"pumps/cdu"}},
		"a unit that feeds two manifolds, once": {[]string{own, "own-loop: {serves: [own/main, own/aux]}"},
			func(p *plantfile.Plant) any { return p.Loops["own-loop"].From }, []string{"own/cdu"}},
		"what is served, in order": {[]string{doors, doors},
			func(p *plantfile.Plant) any { return p.Loops["doors"].Serves }, []string{"d1/door", "d2/door", "n3/door"}},
		"a circuit on each of two loops": {[]string{own, "own-loop: {serves: [own/main, t1/tray-1]}"},
			func(p *plantfile.Plant) any { return p.Units["t1/tray-1"].Loops }, []string{"own-loop", "trays"}},
		"the fans of a door on the first feed of the rack": {
			[]string{racksOfDoors, racksOfDoors[:len(racksOfDoors)-1] + ", cooling]"},
			func(p *plantfile.Plant) any { return p.Stands["d1"].DoorFeed }, "power"},
		"or on their own": {[]string{racksOfDoors, racksOfDoors + ", doorFeed: cooling"},
			func(p *plantfile.Plant) any { return p.Stands["d1"].DoorFeed }, "cooling"},
		"pumps by the cords of their unit": {twoCords,
			func(p *plantfile.Plant) any { return p.Loops["trays"].Feeds }, []string{"power", "cooling"}},
		"pumps by turns of their units": {[]string{trays, `trays: {from: [pumps/cdu, own/cdu], serves: ["t{1..2}/main"]}`,
			"own: {at: sealed/row-3/3, feeds: [power]}", "own: {at: sealed/row-3/3, feeds: [cooling]}"},
			func(p *plantfile.Plant) any { return p.Loops["trays"].Feeds }, []string{"power", "cooling"}},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := resolveBy(t, withFans(t), nil, c.pairs...)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, name, c.got(p), c.want)
		})
	}
	if _, err := resolve(t, &plantfile.Stands{}); err == nil || !strings.Contains(err.Error(), "nothing stands") {
		t.Error("empty stands of a caller:", err)
	}
}

func TestOutside(t *testing.T) {
	stands := &plantfile.Stands{Outside: true, Devices: map[string]plantfile.StandDevice{
		"a": {Platform: "sealed-leaf", In: "sealed"}, "b": {Device: "node"}}}
	if _, err := resolve(t, stands); err == nil {
		t.Fatal("a job on what does not stand")
	}
	p, err := resolve(t, stands, noJobs...)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Outside || len(p.Stands) != 0 {
		t.Errorf("the caller's stands do not replace the file's whole: %+v", p.Stands)
	}
	eq(t, "a loose unit with no hall", *p.Units["b"].Air, 22.0)
	eq(t, "and one in a hall", p.Units["a"].Air == nil, true)
	if !slices.ContainsFunc(p.Filled, func(f layoutfile.Filled) bool { return f.Place == "stands/devices/b/air" && f.Is == 22 }) {
		t.Error("the air is not listed as filled:", p.Filled)
	}
}

// Each is the sealed plant with one text replaced, and what is refused for it.
func TestWithRefuses(t *testing.T) {
	const job = `of: ["t1/tray-{1..4}", "t2/tray-{1..4}"]`
	probe := func(p string) []string { return []string{"jobs:\n", "probes: {p: " + p + "}\njobs:\n"} }
	capped := []string{"kinds:\n", "kinds:\n  capping: {c: {from: invented, delay: 1}}\n",
		"jobs:\n", "capping: {c: {kind: c, limit: 5, from: invented, of: [n9]}}\njobs:\n"}
	for name, c := range map[string]struct {
		pairs []string
		says  string
	}{
		"no stands":        {[]string{"stands:\n", "x-stands:\n"}, "x-stands"},
		"a hall":           {[]string{"at: sealed/row-2/3", "at: other/row-2/3"}, "no hall of the plant"},
		"a stand":          {[]string{"at: sealed/row-2/3", "at: sealed/row-2/4"}, "no stand of the hall"},
		"a short place":    {[]string{"at: sealed/row-2/3", "at: sealed/row-2"}, "not hall/row/number"},
		"two at one":       {[]string{"at: sealed/row-3/3", "at: sealed/row-2/3"}, "two racks at one stand"},
		"a slot":           {[]string{`"node-{1..2}": {}`, `node-7: {}`}, "a slot that the rack does not have"},
		"a load":           {[]string{`"node-{1..2}": {}`, `"node-{1..2}": {load: 2}`}, "not from 0 to 1"},
		"watts left out":   {[]string{"leaf: {loads: {asic: 200}}", "leaf: {}"}, "needs its watts here"},
		"watts of nothing": {[]string{"{asic: 200}", "{asic: 200, fan: 1}"}, "no part whose draw nobody tells"},
		"a door feed":      {[]string{"pumps: {at", "pumps: {doorFeed: power, at"}, "no door with fans"},
		"a feed":           {[]string{"row-2/3, feeds: [power]", "row-2/3, feeds: [nothing]"}, "no feed or PDU"},
		"a loop":           {[]string{"own-loop: {serves", "other: {serves"}, "no loop of the plant"},
		"served":           {[]string{"[own/main]", "[own/other]"}, "no manifold, door or unit"},
		"served twice":     {[]string{"[own/main]", "[own/main, own/main]"}, "a name twice"},
		"pumps in nothing": {[]string{"[pumps/cdu]", "[pumps/other]"}, "no unit that stands"},
		"pumps fed twice":  {[]string{"set: 36, hold", "set: 36, feeds: [power, power], hold"}, "what feeds the units"},
		"no unit to feed": {[]string{"own: {at: sealed/row-3/3, feeds: [power]}",
			`own: {at: sealed/row-3/3, feeds: [power], slots: {"tray-1": {}}}`}, "the unit that feeds the manifold"},
		"a door twice": {[]string{"[own/main]", "[own/main, d1/door]"}, "a door on two loops"},
		"a dry door":   {[]string{`n3/door, `, ""}, "no loop serves its cooled door"},
		"two loops":    {[]string{"[own/main]", "[own/main, t1/tray-1]"}, ""},
		"three loops": {[]string{"[own/main]", "[own/main, t1/tray-1]", `"d{1..2}/door"]`, `"d{1..2}/door", t1/tray-1]`},
			"3 loops serve it"},
		"a dry unit": {[]string{`trays: {from: [pumps/cdu], serves: ["t{1..2}/main"]}`, "trays: {}"}, "0 loops serve it"},
		"job unit":   {[]string{job, "of: [t1/tray-9]"}, "no unit or part that stands"},
		"job part":   {[]string{job, "of: [t1/tray-1/gpu9]"}, "no unit or part that stands"},
		"job twice":  {[]string{job, "of: [t1/tray-1, t1/tray-1/gpu1]"}, "a job on a device twice"},
		"part twice": {[]string{job, "of: [t1/tray-1/gpu1, t1/tray-1]"}, "a job on a device twice"},
		"capped":     {capped, "no rack or unit that stands"},
		"probe rack": {probe("{rack: n9, side: front}"), "no rack that stands"},
		"probe door": {probe("{rack: n1, side: door}"), "the rack has no door"},
		"probe unit": {probe("{rack: n1, side: front, unit: 49}"), "past the units"},
		"a rack and a device": {[]string{"stands:\n", "stands:\n  devices: {own: {device: node}}\n"},
			"there is a rack of that name"},
		"a loose nothing": {[]string{"stands:\n", "stands:\n  devices: {x: {in: sealed}}\n"}, "it is a device or a platform"},
		"a loose both": {[]string{"stands:\n", "stands:\n  devices: {x: {device: node, platform: sealed-cdu}}\n"},
			"it is a device or a platform"},
		"air in a hall": {[]string{"stands:\n", "stands:\n  devices: {x: {device: node, in: sealed, air: 20}}\n"},
			"the hall that it is in has the air"},
		"loose in no hall": {[]string{"stands:\n", "stands:\n  devices: {x: {device: node, in: other}}\n"},
			"no hall of the plant"},
		"no door":        {[]string{"[own/main]", "[own/main, n1/door]"}, "no manifold, door or unit"},
		"one loop twice": {[]string{"[own/main]", "[own/main, own/spare]"}, ""},
		"outlets spent":  {append(slices.Clone(strips), "outlets: 40", "outlets: 20"), "no outlet left"},
		"outlet shared": {append(slices.Clone(strips), "row-2/3, feeds: [power]", "row-2/3, feeds: [power/1]",
			"row-3/3, feeds: [power]", "row-3/3, feeds: [power/1]"), "two things on one outlet"},
	} {
		t.Run(name, func(t *testing.T) {
			pairs := c.pairs
			if name == "no stands" {
				f, err := plantfile.Read([]byte(head), nil, fromRoost(t))
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.With(nil)
				if !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), "nothing stands") {
					t.Fatal(err)
				}
				return
			}
			_, err := resolve(t, nil, pairs...)
			switch {
			case c.says == "":
				if err != nil {
					t.Fatal(err)
				}
			case !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), c.says):
				t.Fatalf("%v, not %q", err, c.says)
			}
		})
	}
}

// Each chiller and each unit of a loop gets an outlet of its own, and the file that was read keeps the names that it had.
func TestOutletsOfChillers(t *testing.T) {
	pairs := append(slices.Clone(strips), "exchanger: {watts: 60000, difference: 18, flow: 150, water: 200}",
		"chillers: {number: 2, watts: 60000, cop: 5, restart: 60}",
		"water: {temperature: 8, flow: 200}, set: 18, feeds: [cooling]", "set: 18, chillerFeeds: [power, power]")
	f, err := plantfile.Read([]byte(sealed(t, append(slices.Clone(leaves), pairs...)...)), nil, fromRoost(t))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		p, err := f.With(nil)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, "the chillers", p.Loops["doors"].ChillerFeeds, []string{"power/1", "power/2"})
	}
	eq(t, "the file's", f.Loops["doors"].ChillerFeeds, []string{"power", "power"})
}

// A cord that names a PDU takes the lowest free outlet of the bank with the most free ones, the first such bank on a tie, so
// that the banks fill by turns and no one breaker carries all.
func TestOutletsByBank(t *testing.T) {
	const pdus = "pdus: {power: {kind: strip, on: wall}}"
	const more = `pdus: {power: {kind: strip, on: wall}, more: {kind: strip, on: "power/%d"}}`
	for name, c := range map[string]struct {
		kind  string
		pairs []string
		want  string // of the cords of the doors' pump and then of the first three units
	}{
		"two banks in turn":     {"banks: [{outlets: 20}, {outlets: 20}]", nil, "1 21 2 22"},
		"banks of unequal size": {"banks: [{outlets: 10}, {outlets: 30}]", nil, "11 12 13 14"},
		"an outlet named outright": {"banks: [{outlets: 20}, {outlets: 20}]", []string{pdus, fmt.Sprintf(more, 3)},
			"21 1 22 2"},
		"no banks": {"outlets: 40", []string{pdus, fmt.Sprintf(more, 2)}, "1 3 4 5"},
	} {
		t.Run(name, func(t *testing.T) {
			pairs := append(slices.Clone(strips), "outlets: 40", c.kind, "feeds: [cooling]}", "feeds: [power]}")
			p := mustResolve(t, append(pairs, c.pairs...)...)
			var got []string
			for _, cords := range [][]string{p.Loops["doors"].Feeds, p.Units["d1/node-1"].Feeds, p.Units["d1/node-2"].Feeds,
				p.Units["d2/node-1"].Feeds} {
				got = append(got, strings.TrimPrefix(cords[0], "power/"))
			}
			eq(t, name, strings.Join(got, " "), c.want)
		})
	}
}

// A loop that serves what has no circuit of coolant takes no heat from it, which is said and not refused.
func TestLoopOfWhatNoCoolantPasses(t *testing.T) {
	p, err := resolve(t, nil, "serves: [own/main]", `serves: [own/main, "n{1..2}/node-1"]`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/stands/loops/own-loop: takes no heat from n1/node-1, n2/node-1, which have no circuit of coolant"}
	if !slices.Equal(p.Notices, want) || p.Units["n1/node-1"].Loops != nil {
		t.Errorf("notices %q, loops %v", p.Notices, p.Units["n1/node-1"].Loops)
	}
	if q, err := resolve(t, nil); err != nil || len(q.Notices) != 0 {
		t.Errorf("as it is: %q, %v", q.Notices, err)
	}
}

// Which of several faults is told does not go by the order of a map.
func TestTheFirstFaultIsTheSame(t *testing.T) {
	const text = head + `kinds: {pdus: {plain: {from: invented, outlets: 4}}}
feeds: {"p{1..3}": {}}
pdus: {"p{1..3}": {kind: plain}}
`
	for range 40 {
		if _, err := readPlant(text); err == nil || !strings.Contains(err.Error(), "/pdus/p1: there is a feed") {
			t.Fatalf("%v", err)
		}
	}
}
