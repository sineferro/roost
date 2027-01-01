// SPDX-License-Identifier: BSD-3-Clause

package physics_test

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform/physics"
)

// silent is a tray that names no signal: the machine cannot tell, and who simulates it works it all out.
const silent = `
from: invented
coolant:
  main: {full: 6, passes: 0.6, capacity: 4.0e6, past: ["gpu{1..2}"]}
movers: {"fan{1..2}": {turning: 15, in: "psu{1..2}"}}
parts:
  "gpu{1..2}": {idle: 70, busy: 700, stores: 300, passes: 50}
  board: {idle: 25, stores: 200, toAir: 7}
supplies:
  psu1: {rated: 2000, loss: [0, 0, 0], limits: [[1.15, 10], [1.2, 0.1]], retries: -1, retryAfter: 5, forgets: 1800, holdUp: 0.02}
  psu2: {rated: 2000, loss: [0, 0, 0], limits: [[1.15, 10]]}
`

func TestSilent(t *testing.T) {
	d := device(t, silent, nil)
	c := d.Coolant[0]
	if !d.Silent || c.Inlet != "" || c.Flow != "" || d.Parts[2].Busy != 700 || d.Parts[2].Load != "" {
		t.Errorf("it comes to %+v, its circuit to %+v", d, c)
	}
	// Air that a block leaves out is there with roost's numbers.
	if a := d.Air; !reflect.DeepEqual(a, physics.Air{Line: 0.6,
		Source: physics.Source{From: "invented", Filled: []string{"line"}}}) {
		t.Errorf("the air is %+v", a)
	}
	if device(t, small, nil).Silent {
		t.Error("a block with signals is silent")
	}
}

// What a supply may do beyond what it loses, and the supply that a mover is in.
func TestProtection(t *testing.T) {
	d := device(t, silent, nil)
	s := d.Supplies[0]
	if !slices.Equal(s.Limits, []physics.Trip{{Load: 1.15, Seconds: 10}, {Load: 1.2, Seconds: 0.1}}) || s.Retries != -1 ||
		s.RetryAfter != 5 || s.Forgets != 1800 || s.HoldUp != 0.02 || slices.Contains(s.Filled, "retries") {
		t.Errorf("the first supply is %+v", s)
	}
	if s := d.Supplies[1]; s.Retries != 0 || s.RetryAfter != 0 || s.Forgets != 0 || s.HoldUp != 0 ||
		!slices.Equal(s.Filled, []string{"forgets", "holdUp", "retries", "stores"}) {
		t.Errorf("one with limits alone is %+v", s)
	}
	if d.Movers[0].In != "psu1" || d.Movers[1].In != "psu2" {
		t.Errorf("the movers are %+v", d.Movers)
	}
	// One name holds for all of a range, and a supply without limits has nothing filled of them.
	d = device(t, change{old: `in: "psu{1..2}"`, now: "in: psu2"}.in(t, silent), nil)
	if d.Movers[0].In != "psu2" || d.Movers[1].In != "psu2" {
		t.Errorf("the movers are %+v", d.Movers)
	}
	if s := device(t, node, where()).Supplies[0]; s.Limits != nil || !slices.Equal(s.Filled, []string{"stores"}) {
		t.Errorf("a supply without limits is %+v", s)
	}
}

const psu1 = "/supplies/psu1/"

// halfNamed are refusals of the block without its busy, which with a signal has to have a load first.
var halfNamed = []change{
	{"an input and no inlet", "past: [\"gpu{1..2}\"]}", "past: [\"gpu{1..2}\"], flow: board.flow}",
		"/coolant/main/inlet: left out, so that nothing says how warm the coolant comes"},
	{"an inlet and no flow", "past: [\"gpu{1..2}\"]}", "past: [\"gpu{1..2}\"], inlet: board.supply}",
		"/coolant/main/flow: left out of a circuit with no mover, so that nothing ever passes"},
	{"a signal and no air", "board: {idle: 25,", "board: {draw: watts,",
		"/coolant/main/inlet: left out, so that nothing says how warm the coolant comes"},
}

var silentRefusals = []change{
	{"a busy part and a signal", "idle: 25,", "draw: board.watts,",
		"/parts/gpu{1..2}/load: a load without busy, or busy without a load to reach it"},
	{"a mover that is in nothing", `in: "psu{1..2}"`, "in: psu3", "/movers/fan{1..2}/in: names no supply of the block"},
	{"a mover that is in a part", `in: "psu{1..2}"`, "in: board", "/movers/fan{1..2}/in: names no supply of the block"},
	{"ranges that do not pair", `in: "psu{1..2}"`, `in: "psu{1..3}"`,
		"/movers/fan{1..2}/in: a range of another count than that of the key"},
	{"no pair", "limits: [[1.15, 10]]}", "limits: []}", "/supplies/psu2/limits: no pair of a load and seconds"},
	{"not a pair", "[1.2, 0.1]", "[1.2]", psu1 + "limits/1: not a load and seconds"},
	{"a limit at no load", "[1.2, 0.1]", "[0, 0.1]", psu1 + "limits/1/0: a load that is not above 0 and at most 1e+09"},
	{"a mean over no time", "[1.2, 0.1]", "[1.2, 0.001]", psu1 + "limits/1/1: not from 0.01 to 86400"},
	{"fewer times than always", "retries: -1", "retries: -2", psu1 + "retries: not from -1 to 1e+09"},
	{"back at no time", "retryAfter: 5, ", "", psu1 + "retryAfter: " + leftOut},
	{"back at once", "retryAfter: 5", "retryAfter: 0", psu1 + "retryAfter: not from 0.1 to 1e+09"},
	{"forgotten before", "forgets: 1800", "forgets: -1", psu1 + "forgets: not from 0 to 1e+09"},
	{"on for too long", "holdUp: 0.02", "holdUp: 61", psu1 + "holdUp: not from 0 to 60"},
	{"retries of no limit", "limits: [[1.15, 10]]}", "retries: 1}", "/supplies/psu2/retries: with no limits"},
	{"a wait for no limit", "limits: [[1.15, 10]]}", "retryAfter: 1}", "/supplies/psu2/retryAfter: with no limits"},
	{"a forgetting of no limit", "limits: [[1.15, 10]]}", "forgets: 1}", "/supplies/psu2/forgets: with no limits"},
	// What a hardware file has elsewhere.
	{"a cord", "psu1: {rated", "psu1: {cord: 1, rated", psu1 + "cord: a cord, which power.graph says"},
}

func TestSilentRefuses(t *testing.T) {
	refused := func(t *testing.T, text string, c change) {
		t.Helper()
		t.Run(c.name, func(t *testing.T) {
			d, err := resolve(t, c.in(t, text), machine(nil))
			kind := physics.ErrInvalid
			if errors.Is(err, physics.ErrReference) {
				kind = physics.ErrReference
			}
			if d != nil || err == nil || err.Error() != kind.Error()+": "+c.says {
				t.Errorf("refused as %v, want %q", err, c.says)
			}
		})
	}
	for _, c := range silentRefusals {
		refused(t, silent, c)
	}
	for _, c := range halfNamed {
		refused(t, strings.Replace(silent, "busy: 700, ", "", 1), c)
	}
}

// A machine that names no signal has no limits elsewhere to say these in.
func TestSilentLimits(t *testing.T) {
	text := strings.Replace(silent, "idle: 25,", "idle: 25, limit: 80,", 1)
	d := device(t, strings.Replace(text, "from: invented", "from: invented\nair: {inletLimit: 30}", 1), nil)
	limits := map[string]float64{}
	for _, p := range d.Parts {
		if p.Limit != nil {
			limits[p.Name] = *p.Limit
		}
	}
	if d.Air.InletLimit == nil || *d.Air.InletLimit != 30 || !maps.Equal(limits, map[string]float64{"board": 80}) {
		t.Errorf("limits %v and %v", d.Air.InletLimit, limits)
	}
}

// Each signal alone makes a block one that has to have all it needs.
func TestOneSignal(t *testing.T) {
	const bare = "{from: invented, parts: {board: {idle: 25}}, supplies: {psu1: {rated: 1, loss: [0, 0, 0]}}}"
	if !device(t, bare, nil).Silent {
		t.Fatal("a block with no signal is not silent")
	}
	for name, c := range map[string]change{
		"tells of the device": {old: "from: invented", now: "from: invented, tells: {draw: board.draw}"},
		"tells of a part":     {old: "idle: 25", now: "idle: 25, tells: {power: gpu1.power}"},
		"tells of a supply":   {old: "rated: 1", now: "rated: 1, tells: {load: board.draw}"},
		"tells of a feed":     {old: "from: invented", now: "from: invented, feeds: {feed-a: {tells: {draw: board.draw}}}"},
		"a load":              {old: "idle: 25", now: "busy: 25, load: gpu1.load"},
		"a draw":              {old: "idle: 25", now: "draw: board.watts"},
		"a cap":               {old: "idle: 25", now: "cap: gpu1.cap"},
		"a job":               {old: "idle: 25", now: "idle: 25, ready: 25, job: gpu1.job"},
		"a foul":              {old: "idle: 25", now: "foul: gpu1.foul, stores: 1, within: 1"},
		"a speed":             {old: "from: invented", now: "from: invented, movers: {fan1: {turning: 1, speed: board.duty}}"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := resolve(t, c.in(t, bare), machine(nil))
			const says = "/air: left out, so that nothing says how warm the air is"
			if err == nil || err.Error() != physics.ErrInvalid.Error()+": "+says {
				t.Errorf("refused as %v", err)
			}
		})
	}
}
