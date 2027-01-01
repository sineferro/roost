// SPDX-License-Identifier: BSD-3-Clause

package layoutfile_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

const invalid = "is not a valid layout: "

// The files of an invented hall whose servers are cooled by air, and of a rack whose trays are cooled by a liquid.
const (
	node = `apiVersion: roost/v1
kind: Layout
from: invented
size: [440, 352, 850]
parts:
  "fan{1..5}": {at: [10, 190, 40], size: [80, 120, 50], step: [85, 0, 0]}
  "gpu{1..8}": {at: [30, 190, 150], size: [80, 130, 150], step: [100, 0, 200], grid: [4, 1, 2]}
  "psu{1..6}": {at: [10, 190, 600], size: [65, 85, 240], step: [70, 0, 0]}
  "fan{6..10}": {at: [10, 20, 180], size: [80, 120, 50], step: [85, 0, 0]}
  "cpu{1..2}": {at: [60, 20, 300], size: [100, 90, 120], step: [210, 0, 0]}
  "nic{1..8}": {at: [40, 20, 670], size: [20, 100, 170], step: [42, 0, 0]}
  bmc: {at: [390, 20, 670], size: [40, 50, 130]}
air:
  upper: {fans: ["fan{1..5}"], past: ["gpu{1..4}", "gpu{5..8}", "psu{1..6}"]}
  lower: {fans: ["fan{6..10}"], past: ["cpu{1..2}", ["nic{1..8}", bmc]]}
`
	leaf = `apiVersion: roost/v1
kind: Layout
from: invented
size: [440, 43, 500]
airflow: rear-to-front
parts:
  asic: {at: [180, 5, 200], size: [80, 30, 80]}
  "psu{1..2}": {at: [10, 3, 270], size: [70, 36, 220], step: [350, 0, 0]}
air:
  main: {past: ["psu{1..2}", asic]}
`
	tray = `apiVersion: roost/v1
kind: Layout
from: invented
size: [440, 43, 760]
parts:
  "gpu{1..4}": {at: [60, 5, 340], size: [90, 30, 100], step: [220, 0, 120], grid: [2, 1, 2]}
air:
  main: {past: ["cpu{1..2}", "gpu{1..4}"]}
liquid:
  left: {past: [cpu1, gpu3, gpu1]}
  right: {past: [cpu2, gpu2, gpu4]}
`
	cdu = `apiVersion: roost/v1
kind: Layout
from: invented
size: [440, 176, 800]
liquid:
  rack: {pumps: ["pump{1..2}"], cooledBy: exchanger}
  facility: {past: [exchanger]}
`
	nodeRack = `apiVersion: roost/v1
kind: Rack
from: invented
size: [600, 2300, 1200]
units: 48
foot: 90
inset: 100
slots:
  "node-{1..4}": {platform: node, unit: 2}
  "leaf-{1..2}": {platform: leaf, unit: 40, faces: rear}
`
	trayRack = `apiVersion: roost/v1
kind: Rack
from: invented
size: [600, 2300, 1200]
units: 48
foot: 90
inset: 100
slots:
  cdu: {platform: cdu, unit: 1}
  "tray-{1..18}": {platform: tray, unit: 8}
  "leaf-{1..2}": {platform: leaf, unit: 40, faces: rear}
manifolds:
  main: {fedBy: cdu, serves: ["tray-{1..18}"]}
`
	pod = `apiVersion: roost/v1
kind: Hall
from: invented
size: [9000, 3500, 12000]
rows:
  "row-{1,3}": {at: [1500, 1800], step: [0, 4800], faces: south, racks: {"{1..8}": node-rack}}
  "row-{2,4}": {at: [1500, 4200], step: [0, 4800], faces: north, racks: {"{1..8}": node-rack}}
aisles:
  "hot-{1..2}": {contains: hot, rows: ["row-{1,3}", "row-{2,4}"]}
`
	// Two pods at cold aisles, and a hot aisle between their backs.
	podded = `apiVersion: roost/v1
kind: Hall
from: invented
size: [9000, 3500, 12000]
rows:
  "row-{1,3}": {at: [1500, 1800], step: [0, 4800], faces: north, racks: {"{1..2}": node-rack}}
  "row-{2,4}": {at: [1500, 4200], step: [0, 4800], faces: south, racks: {"{1..2}": node-rack}}
aisles:
  "cold-{1..2}": {contains: cold, rows: ["row-{1,3}", "row-{2,4}"]}
  back: {contains: hot, rows: [row-2, row-3]}
pods:
  b2: {rows: ["row-{4,3}"], aisle: cold-2}
  "b{1}": {rows: [row-1, row-2], aisle: cold-1}
`
)

// components are those of a machine that has so many of each kind, a port on each GPU and a chassis.
func components(count map[string]int) map[string]layoutfile.Part {
	out := map[string]layoutfile.Part{"tray": {Kind: "chassis"}}
	for kind, n := range count {
		for i := range n {
			name := fmt.Sprint(kind, i+1)
			out[name] = layoutfile.Part{Kind: kind}
			if kind == "gpu" {
				out[name+"-port"] = layoutfile.Part{Kind: "port", Board: name}
			}
		}
	}
	return out
}

// hardware are the components of each platform.
var hardware = map[string]map[string]layoutfile.Part{
	"node": func() map[string]layoutfile.Part {
		out := components(map[string]int{"fan": 10, "gpu": 8, "psu": 6, "cpu": 2, "nic": 8})
		out["bmc"] = layoutfile.Part{Kind: "bmc"}
		return out
	}(),
	"leaf": {"asic": {Kind: "switch"}, "psu1": {Kind: "psu"}, "psu2": {Kind: "psu"}},
	"tray": components(map[string]int{"cpu": 2, "gpu": 4}),
	"cdu":  {"pump1": {Kind: "pump"}, "pump2": {Kind: "pump"}, "exchanger": {Kind: "exchanger"}},
}

// files are a roost's, by name, with some of them replaced.
type files map[string]string

func (f files) text(name string) (string, bool) {
	if text, ok := f[name]; ok {
		return text, true
	}
	text, ok := map[string]string{"node": node, "leaf": leaf, "tray": tray, "cdu": cdu, "bare": "", "node-rack": nodeRack,
		"tray-rack": trayRack, "pod": pod}[name]
	return text, ok
}

func (f files) machine(platform string) (*layoutfile.Machine, error) {
	text, ok := f.text(platform)
	switch {
	case !ok:
		return nil, layoutfile.ErrAbsent
	case text == "":
		return nil, nil
	}
	return layoutfile.ReadMachine([]byte(text), nil, hardware[platform])
}

// device has two devices, one of them with a circuit of coolant.
func (f files) device(name string) (bool, error) {
	wet, ok := map[string]bool{"box": false, "plate": true}[name]
	if !ok {
		return false, layoutfile.ErrAbsent
	}
	return wet, nil
}

func (f files) rack(name string) (*layoutfile.Rack, error) {
	text, ok := f.text(name)
	if !ok {
		return nil, layoutfile.ErrAbsent
	}
	return layoutfile.ReadRack([]byte(text), nil, f.machine, f.device)
}

func (f files) hall(name string) (*layoutfile.Hall, error) {
	text, _ := f.text(name)
	return layoutfile.ReadHall([]byte(text), nil, f.rack)
}

// with is text with the first old replaced by now; an old it lacks is a mistake in the test.
func with(t testing.TB, text, old, now string) string {
	t.Helper()
	if !strings.Contains(text, old) {
		t.Fatalf("the file has no %q", old)
	}
	return strings.Replace(text, old, now, 1)
}

// change is one edit of a file and what the file is refused for then, or "" where it is not.
type change struct{ name, old, now, want string }

// refusals tries each change of text with read.
func refusals(t *testing.T, text string, read func(text string) error, changes []change) {
	t.Helper()
	for _, c := range changes {
		t.Run(c.name, func(t *testing.T) {
			err := read(with(t, text, c.old, c.now))
			switch {
			case err == nil:
				if c.want != "" {
					t.Errorf("it is read, want %q", c.want)
				}
			case c.want == "" || !testkit.Says(err.Error(), c.want) && !testkit.Says(err.Error(), invalid+c.want):
				t.Errorf("refused with %q, want %q", err, c.want)
			}
		})
	}
}

// Each cause that the checks give a refusal is one that a test sees.
func TestCauses(t *testing.T) {
	var all []string
	for _, c := range slices.Concat(machineChanges, rackChanges, manifoldChanges, hallChanges, podChanges, rackPodChanges,
		rackAirChanges, hallAirChanges) {
		all = append(all, c.want)
	}
	seen := strings.Join(append(all, "no stream: left out, the way of the air is not known",
		"left out: a rack with nothing in it says {}", "left out: a hall with nothing in it says {}"), "\n")
	for _, cause := range testkit.Causes(t, "layoutfile.go", "machine.go", "rack.go", "hall.go", "physics.go") {
		if !strings.Contains(seen, cause) {
			t.Errorf("no test is refused with %q", cause)
		}
	}
}

// Many files are read within one budget of nodes, which each takes its own from.
func TestSharedNodes(t *testing.T) {
	shared := yamlfile.New(yamlfile.Limits{Nodes: 100})
	if _, err := layoutfile.ReadMachine([]byte(cdu), shared, hardware["cdu"]); err != nil || shared.NodesLeft() >= 100 {
		t.Errorf("the first file: %v, and %d nodes are left", err, shared.NodesLeft())
	}
	if _, err := layoutfile.ReadMachine([]byte(node), shared, hardware["node"]); !errors.Is(err, yamlfile.ErrNodes) {
		t.Errorf("a file past the budget: %v", err)
	}
}
