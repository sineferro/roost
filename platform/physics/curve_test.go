// SPDX-License-Identifier: BSD-3-Clause

package physics_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform/physics"
)

// cooled has fans in its air, one in a supply, and a pump. Only cpu1 has a body and a limit.
const cooled = `
from: invented
air: {inlet: board.inlet, streams: {main: {full: 6, past: ["fan{1..2}", "cpu{1..2}"]}}}
coolant:
  loop: {full: 3, capacity: 4.0e6, inlet: board.inlet, past: [pump, gpu1]}
movers:
  "fan{1..2}": {turning: 15}
  fan3: {turning: 1, in: psu1}
  pump: {turning: 5}
parts:
  "cpu{1..2}": {idle: 60, stores: 400, passes: 10, within: 0.05, die: 25}
  board: {idle: 25}
  gpu1: {idle: 70, stores: 300, passes: 50}
supplies:
  psu1: {rated: 2000, loss: [0, 0, 0]}
`

var coolNames = []string{"cpu1", "cpu2", "board", "gpu1", "psu1", "fan1", "fan2", "fan3", "pump"}

func coolDevice(t *testing.T, text string) (*physics.Device, error) {
	t.Helper()
	m := machine(nil)
	m.Part = func(name string) bool { return slices.Contains(coolNames, name) }
	return resolve(t, text, m)
}

func movers(d *physics.Device) map[string]physics.Mover {
	out := map[string]physics.Mover{}
	for _, m := range d.Movers {
		out[m.Name] = m
	}
	return out
}

var leastInlet = []physics.CurvePoint{{Temperature: 23, Speed: 0.2}, {Temperature: 41, Speed: 0.7}}

func TestDie(t *testing.T) {
	d, err := coolDevice(t, cooled)
	if err != nil {
		t.Fatal(err)
	}
	dies := map[string]float64{}
	for _, p := range d.Parts {
		dies[p.Name] = p.Die
		if slices.Contains(p.Filled, "die") {
			t.Errorf("%s has a die filled in", p.Name)
		}
	}
	if dies["cpu1"] != 25 || dies["cpu2"] != 25 || dies["gpu1"] != 0 || dies["board"] != 0 {
		t.Errorf("the dies are %v", dies)
	}
}

func TestDefaultCurve(t *testing.T) {
	d, err := coolDevice(t, cooled)
	if err != nil {
		t.Fatal(err)
	}
	m := movers(d)
	air := &physics.Curve{Inlet: leastInlet, ByLimit: true, Of: []string{"cpu1", "cpu2", "gpu1"}, Rises: 0.02, Falls: 0.005}
	if !reflect.DeepEqual(m["fan1"].Curve, air) || !slices.Contains(m["fan1"].Filled, "curve") {
		t.Errorf("a fan of the air has %+v, filled %v", m["fan1"].Curve, m["fan1"].Filled)
	}
	supply := &physics.Curve{Inlet: leastInlet, Rises: 0.02, Falls: 0.005}
	if !reflect.DeepEqual(m["fan3"].Curve, supply) || !slices.Contains(m["fan3"].Filled, "curve") {
		t.Errorf("the fan of a supply has %+v", m["fan3"].Curve)
	}
	if m["pump"].Curve != nil || slices.Contains(m["pump"].Filled, "curve") {
		t.Errorf("a pump has %+v", m["pump"])
	}

	// Without a body there is no part to follow.
	d = device(t, "{from: invented, movers: {fan1: {turning: 1}}, parts: {board: {idle: 1}}}", nil)
	if !reflect.DeepEqual(d.Movers[0].Curve, supply) {
		t.Errorf("a device without bodies has %+v", d.Movers[0].Curve)
	}
	// A speed is all that the mover goes by.
	if s := device(t, node, where()).Movers[0]; s.Curve != nil || slices.Contains(s.Filled, "curve") {
		t.Errorf("one with a speed has %+v", s.Curve)
	}
}

const stateCurve = `"fan{1..2}": {turning: 15, curve: {inlet: [[23, 0.2], [41, 0.7]], parts: [[50, 0.2], [85, 1]],
    of: ["cpu{1..2}"], rises: 0.1, falls: 0.01}}
  `

func TestStatedCurve(t *testing.T) {
	text := change{old: `"fan{1..2}": {turning: 15}
  `, now: stateCurve}.in(t, cooled)
	d, err := coolDevice(t, strings.Replace(text, "fan3: {turning: 1, in: psu1}",
		"fan3: {turning: 1, in: psu1, curve: {inlet: [[30, 1]]}}", 1))
	if err != nil {
		t.Fatal(err)
	}
	m := movers(d)
	want := &physics.Curve{Inlet: leastInlet,
		Parts: []physics.CurvePoint{{Temperature: 50, Speed: 0.2}, {Temperature: 85, Speed: 1}},
		Of:    []string{"cpu1", "cpu2"}, Rises: 0.1, Falls: 0.01}
	if !reflect.DeepEqual(m["fan2"].Curve, want) || slices.Contains(m["fan2"].Filled, "curve") {
		t.Errorf("a stated curve is %+v, filled %v", m["fan2"].Curve, m["fan2"].Filled)
	}
	// What a curve leaves out is filled in, and it follows what it states and no more.
	c := m["fan3"]
	if !reflect.DeepEqual(c.Curve, &physics.Curve{Inlet: []physics.CurvePoint{{Temperature: 30, Speed: 1}}, Rises: 0.02,
		Falls: 0.005}) || !slices.Equal(c.Filled, []string{"curve/falls", "curve/rises", "still"}) {
		t.Errorf("a curve of an inlet alone is %+v, filled %v", c.Curve, c.Filled)
	}

}

func TestCurveParts(t *testing.T) {
	d := device(t, "{from: invented, movers: {fan1: {turning: 1, curve: {parts: [[85, 1]]}}}, "+
		"parts: {board: {idle: 1, stores: 1}, gpu1: {idle: 1}}}", nil)
	c := d.Movers[0].Curve
	if c.Inlet != nil || c.ByLimit || !slices.Equal(c.Of, []string{"board"}) {
		t.Errorf("a curve of parts alone is %+v", c)
	}
}

const (
	fan1  = "/movers/fan1/"
	curve = fan1 + "curve/"
)

func TestCurveRefuses(t *testing.T) {
	const base = "{from: invented, movers: {fan1: {turning: 1, curve: {inlet: [[20, 0.2], [40, 0.7]], " +
		"parts: [[50, 0.2], [85, 1]], of: [board]}}}, parts: {board: {idle: 1, stores: 1, within: 1}, gpu1: {idle: 1}}}"
	long := "[" + strings.Repeat("[1, 1], ", 16) + "[2, 1]]"
	many := "[" + strings.Repeat("board, ", 64) + "board]"
	for _, c := range []change{
		{"nothing to follow", "inlet: [[20, 0.2], [40, 0.7]], parts: [[50, 0.2], [85, 1]], of: [board]", "rises: 1",
			fan1 + "curve: neither inlet nor parts"},
		{"beside a speed", "turning: 1,", "turning: 1, speed: board.duty,", fan1 + "curve: beside speed"},
		{"no point", "[[20, 0.2], [40, 0.7]]", "[]", curve + "inlet: not from 1 to 16 points"},
		{"many points", "[[50, 0.2], [85, 1]]", long, curve + "parts: not from 1 to 16 points"},
		{"no pair", "[40, 0.7]", "[40]", curve + "inlet/1: not a temperature and a speed"},
		{"too cold", "[20, 0.2]", "[-41, 0.2]", curve + "inlet/0/0: not from -40 to 150"},
		{"too warm", "[85, 1]", "[151, 1]", curve + "parts/1/0: not from -40 to 150"},
		{"not rising", "[40, 0.7]", "[20, 0.7]", curve + "inlet/1: a temperature that is not above the one before"},
		{"a falling speed", "[40, 0.7]", "[40, 0.1]", curve + "inlet/1: a speed below the one before"},
		{"too slow", "[20, 0.2]", "[20, 0.04]", curve + "inlet/0/1: not from 0.05 to 1"},
		{"too fast", "[85, 1]", "[85, 1.1]", curve + "parts/1/1: not from 0.05 to 1"},
		{"of without parts", "parts: [[50, 0.2], [85, 1]], ", "", curve + "of: parts of no curve, as parts is left out"},
		{"of none", "of: [board]", "of: []", curve + "of: not from 1 to 64 names"},
		{"of many", "of: [board]", "of: " + many, curve + "of: not from 1 to 64 names"},
		{"of a name twice", "of: [board]", "of: [board, board]", curve + "of/1: a name twice"},
		{"of what is no part", "of: [board]", "of: [gpu2]", curve + "of/0: names no part of the block"},
		{"of a part with no body", "of: [board]", "of: [gpu1]", curve + "of/0: names a part that has no body"},
		{"no bodies", "of: [board]}}}, parts: {board: {idle: 1, stores: 1, within: 1}", "}}}, parts: {board: {idle: 1}",
			curve + "parts: a device none of whose parts has a body"},
		{"too quick", "of: [board]", "of: [board], rises: 11", curve + "rises: not from 0.0001 to 10"},
		{"never falling", "of: [board]", "of: [board], falls: 0", curve + "falls: not from 0.0001 to 10"},
		{"a die and no within", "idle: 1, stores: 1, within: 1", "idle: 1, stores: 1, die: 1",
			"/parts/board/die: with no within above 0"},
		{"a die and within 0", "stores: 1, within: 1", "stores: 1, within: 0, die: 1",
			"/parts/board/die: with no within above 0"},
		{"a die that stores nothing", "gpu1: {idle: 1}", "gpu1: {idle: 1, die: 1}", "/parts/gpu1/die: with no stores"},
		{"too small a die", "within: 1}", "within: 1, die: 0.001}", "/parts/board/die: not from 0.01 to 1e+06"},
		{"too large a die", "within: 1}", "within: 1, die: 2e6}", "/parts/board/die: not from 0.01 to 1e+06"},
		{"curves that differ", "}}}, parts", "}}, fan2: {turning: 1, curve: {parts: [[50, 0.3]], of: [board]}}}, parts",
			"/movers/fan2/curve: follows parts by another curve than fan1 does"},
		{"the default curve differs", "}}}, parts", "}}, fan2: {turning: 1}}, parts",
			"/movers/fan2/curve: left out, so it has the default curve, and that follows parts by another than fan1 does"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, err := resolve(t, c.in(t, base), machine(nil))
			if d != nil || !errors.Is(err, physics.ErrInvalid) && !errors.Is(err, physics.ErrReference) ||
				!strings.HasSuffix(err.Error(), ": "+c.says) {
				t.Errorf("refused as %v, want %q", err, c.says)
			}
		})
	}
	// The same curve twice is one, and curves of the inlet may differ.
	for name, now := range map[string]string{
		"the same": "}}, fan2: {turning: 1, curve: {inlet: [[20, 0.2], [40, 0.7]], parts: [[50, 0.2], [85, 1]], " +
			"of: [board]}}}, parts",
		"inlets": "}}, fan2: {turning: 1, curve: {inlet: [[30, 1]]}}}, parts",
	} {
		t.Run(name, func(t *testing.T) {
			device(t, change{old: "}}}, parts", now: now}.in(t, base), nil)
		})
	}
	t.Run("the same parts in another order", func(t *testing.T) {
		two := strings.Replace(base, "of: [board]", "of: [gpu1, board]", 1)
		two = strings.Replace(two, "gpu1: {idle: 1}", "gpu1: {idle: 1, stores: 1, within: 1}", 1)
		other := "}}, fan2: {turning: 1, curve: {inlet: [[20, 0.2], [40, 0.7]], parts: [[50, 0.2], [85, 1]], " +
			"of: [board, gpu1]}}}, parts"
		device(t, change{old: "}}}, parts", now: other}.in(t, two), nil)
	})
}
