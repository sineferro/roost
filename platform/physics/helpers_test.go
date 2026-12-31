// SPDX-License-Identifier: BSD-3-Clause

package physics_test

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/testing/testkit"
)

// node is a server whose two GPUs stand side by side behind two fans, with a board behind them, and which has two supplies. The
// layout says what the air passes.
const node = `
from: published
after: https://example.com/sheet
tells: {draw: board.draw, exhaust: board.exhaust}
air:
  inlet: board.inlet
  sensor: board.sensor
  flow: board.flow
  stops: 175
  streams:
    main: {full: 30, walls: 0.7, tells: {outlet: board.outlet}}
movers:
  "fan{1..2}": {still: 5, turning: 150, rotation: 12000, speed: board.duty, tells: {rotation: speed}}
parts:
  "gpu{1..2}": {idle: 70, busy: 700, ready: 120, load: load, cap: cap, job: job, while: host.power, stores: 900, within: 0.02,
    passes: 40, foul: foul, leaks: 1.5, leaksFrom: 60, tells: {temperature: temp, power: power}}
  board: {from: invented, draw: watts, stores: 200, passes: 7}
supplies:
  psu1: {rated: 2000, loss: [0.01, 0.02, 0.03]}
  psu2: {rated: 1000, efficiency: [[0.2, 0.94], [0.5, 0.96], [1, 0.94]], stores: 2000, toAir: 3}
feeds:
  feed-b: {tells: {draw: board.draw-b}}
`

// tray has a plate on each GPU, on a circuit of its own, and a card in the air. It states what each stream passes.
const tray = `
from: invented
air: {inlet: board.inlet, streams: {main: {full: 6, past: ["fan{1..2}", board]}}}
coolant:
  left: {full: 3, capacity: 4.0e6, passes: 6, inlet: board.supply, flow: board.flow, past: [gpu1]}
  right: {full: 3, capacity: 4.0e6, inlet: board.supply, flow: board.flow, open: board.valve, past: [gpu2]}
movers: {"fan{1..2}": {turning: 15}}
parts:
  "gpu{1..2}": {idle: 70, stores: 300, passes: 50, toAir: 0.7}
  board: {idle: 25, stores: 200, passes: 7}
`

// small is all that has to be stated.
const small = "{from: invented, air: {inlet: board.inlet}, parts: {board: {draw: watts, stores: 7000, toAir: 50}}}"

var names = []string{"gpu1", "gpu2", "fan1", "fan2", "psu1", "psu2", "psu3", "board", "nic"}

var signals = map[string]physics.Signal{
	"board.inlet": {Kind: "temperature", Input: true, Number: true, Least: 70}, "board.sensor": {Input: true, Number: true},
	"board.supply": {Input: true, Number: true}, "board.flow": {Input: true, Number: true}, "board.valve": {Number: true},
	"board.duty": {}, "board.watts": {Kind: "power"}, "board.draw": {Number: true}, "board.draw-b": {Kind: "power", Number: true},
	"board.pull":    {Kind: "power", Input: true, Number: true},
	"board.exhaust": {Number: true}, "board.outlet": {Number: true}, "board.tiny": {}, "board.sum": {},
	"gpu1.load": {Input: true, Number: true}, "gpu2.load": {Input: true, Number: true},
	"gpu1.cap": {Least: 400}, "gpu2.cap": {Least: 400},
	"gpu1.foul": {Input: true, Number: true}, "gpu2.foul": {Input: true, Number: true},
	"gpu1.job": {Number: true}, "gpu2.job": {Number: true}, "gpu1.temp": {Kind: "temperature", Number: true},
	"gpu2.temp": {Number: true}, "gpu1.power": {Number: true}, "gpu2.power": {Number: true},
	"fan1.speed": {Kind: "rotation", Number: true}, "fan2.speed": {Number: true},
}

// where is the layout of node: gpu1 is behind fan1 alone, gpu2 behind both and
// board behind fan2 alone. Two of them only touch the other fan.
func where() *layoutfile.Machine {
	box := func(name string, x, wide, z float64) layoutfile.Placed {
		return layoutfile.Placed{Name: name, Box: layoutfile.Box{At: [3]float64{x, 0, z}, Size: [3]float64{wide, 80, 50}}}
	}
	return &layoutfile.Machine{
		Parts: []layoutfile.Placed{box("fan1", 0, 120, 0), box("fan2", 120, 100, 0), box("gpu1", 0, 120, 100),
			box("gpu2", 100, 80, 100), box("board", 120, 100, 200)},
		Air: []layoutfile.Stream{{Name: "main", Past: [][]string{{"gpu1", "gpu2"}, {"board"}}, Movers: []string{"fan1", "fan2"}}},
	}
}

// machine is one with all of the names and signals above.
func machine(layout *layoutfile.Machine) physics.Machine {
	return physics.Machine{
		Part: func(name string) bool { return slices.Contains(names, name) },
		Signal: func(id string) (physics.Signal, bool) {
			s, ok := signals[id]
			s.Value = id != "board.tiny"
			return s, ok
		},
		Region:  func(id string) bool { return id == "host.power" },
		Sources: []string{"feed-a", "feed-b"},
		Feeds: func(part string) []string {
			return map[string][]string{"psu1": {"feed-a"}, "psu2": {"feed-b"}, "psu3": {"feed-a", "feed-b"}}[part]
		},
		Layout: layout,
	}
}

func resolve(t *testing.T, text string, m physics.Machine) (*physics.Device, error) {
	t.Helper()
	var b physics.Block
	d := yaml.NewDecoder(strings.NewReader(text))
	d.KnownFields(true)
	testkit.Must(t, d.Decode(&b))
	return b.Resolve(m)
}

func device(t *testing.T, text string, layout *layoutfile.Machine) *physics.Device {
	t.Helper()
	d, err := resolve(t, text, machine(layout))
	testkit.Must(t, err)
	return d
}

// a change is one edit of a text, and what is said of the result.
type change struct{ name, old, now, says string }

func (c change) in(t *testing.T, text string) string {
	t.Helper()
	if strings.Count(text, c.old) != 1 {
		t.Fatalf("%q is in the text %d times", c.old, strings.Count(text, c.old))
	}
	return strings.Replace(text, c.old, c.now, 1)
}
