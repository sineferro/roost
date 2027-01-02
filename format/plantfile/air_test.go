// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
)

// probed is the sealed plant with the probes of text, stood and resolved.
func probed(t *testing.T, text string) (*plantfile.Plant, error) {
	t.Helper()
	return resolve(t, nil, "jobs:\n", "probes:\n"+text+"\njobs:\n")
}

// The places that a probe may be at beside those of a rack, and a cooled loop.
func TestProbePlaces(t *testing.T) {
	p, err := probed(t, `  room: {hall: sealed, unit: 40}
  aisle: {aisle: sealed/hot-1, unit: 3}
  in: {device: n1/node-1, side: inlet}
  out: {device: n1/node-1, side: outlet}
  "n{1..2}-out": {device: "n{1..2}/node-2", side: outlet}
  cooled: {loop: trays, side: cooled}`)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]plantfile.Probe{
		"room":   {Hall: "sealed", Unit: 40},
		"aisle":  {Aisle: "sealed/hot-1", Unit: 3},
		"out":    {Device: "n1/node-1", Side: "outlet"},
		"n2-out": {Device: "n2/node-2", Side: "outlet"},
		"cooled": {Loop: "trays", Side: "cooled"},
	} {
		eq(t, name, p.Probes[name], want)
	}
	if _, err := plantfile.Decode(bytes.NewReader(asJSON(t, p))); err != nil {
		t.Errorf("as JSON: %v", err)
	}
}

// The tallest rack of a hall says how high its room and aisles are probed, and 42 units where none stands.
func TestProbeHeights(t *testing.T) {
	p, err := probed(t, "  room: {hall: sealed, unit: 1}")
	if err != nil {
		t.Fatal(err)
	}
	tallest := 0
	for _, r := range p.Racks {
		tallest = max(tallest, r.Units)
	}
	above := trimmed(float64(tallest + 1))
	for name, c := range map[string]struct{ text, says string }{
		"the room at the top":     {"  a: {hall: sealed, unit: " + trimmed(float64(tallest)) + "}", ""},
		"the room above it":       {"  a: {hall: sealed, unit: " + above + "}", "/probes/a/unit: past the units"},
		"an aisle above it":       {"  a: {aisle: sealed/hot-1, unit: " + above + "}", "/probes/a/unit: past"},
		"a device that is not":    {"  a: {device: n1/node-3, side: inlet}", "/probes/a/device: no device of the plant"},
		"a rack that is a device": {"  a: {device: n1, side: inlet}", "/probes/a/device: no device of the plant"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := probed(t, c.text)
			if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
				t.Errorf("%v, not %q", err, c.says)
			}
		})
	}

	// A hall with nothing but a loose device.
	empty := &plantfile.Stands{Devices: map[string]plantfile.StandDevice{"x": {Platform: "sealed-leaf",
		StandSlot: plantfile.StandSlot{Feeds: []string{"power"}, Loads: map[string]float64{"asic": 1}}}}}
	for unit, ok := range map[string]bool{"42": true, "43": false} {
		_, err := resolve(t, empty, append(slices.Clone(noJobs), "kinds:\n",
			"probes: {a: {hall: sealed, unit: "+unit+"}}\nkinds:\n")...)
		if (err == nil) != ok || !ok && !errors.Is(err, plantfile.ErrInvalid) {
			t.Errorf("unit %s of a hall with no racks: %v", unit, err)
		}
	}
}

// What a device that is told from outside gives off is nobody's to read.
func TestProbeOfOutside(t *testing.T) {
	stands := &plantfile.Stands{Outside: true, Devices: map[string]plantfile.StandDevice{
		"x": {Platform: "sealed-leaf", StandSlot: plantfile.StandSlot{Feeds: []string{"power"}}}}}
	for side, says := range map[string]string{"inlet": "", "outlet": "/probes/a/side: a device that is told from outside"} {
		_, err := resolveBy(t, altered(t, nil, "sealed-leaf"), stands, append(slices.Clone(noJobs),
			"# What stands there", "probes: {a: {device: x, side: "+side+"}}\n# ")...)
		if says == "" && err != nil || says != "" && (err == nil || !strings.Contains(err.Error(), says)) {
			t.Errorf("at the %s: %v", side, err)
		}
	}
}

// The metal of a coil that a file leaves out goes by its size: 60 s of its UA, whichever way a data sheet says that.
func TestStoresByTheCoil(t *testing.T) {
	kind := func(coil string) (plantfile.AirHandlerKind, []string, error) {
		p, err := readPlant(head + "kinds: {airHandlers: {crah: {from: invented, flow: 120, coil: " + coil + "}}}\n")
		if err != nil {
			return plantfile.AirHandlerKind{}, nil, err
		}
		var filled []string
		for _, f := range p.Filled {
			if f.Place == "kinds/airHandlers/crah/stores" {
				filled = append(filled, trimmed(f.Is))
			}
		}
		return p.Kinds.AirHandlers["crah"], filled, nil
	}
	// By the rating of a counterflow exchanger, of air of 1206 J/m3/K and water of 4.17e6, worked out apart.
	for name, c := range map[string]struct {
		coil   string
		stores float64
	}{
		"ua":            {"{ua: 900, flow: 100, water: 20}", 54000},
		"air is least":  {"{watts: 30000, difference: 25, flow: 120, water: 80}", 113759},
		"water is":      {"{watts: 30000, difference: 25, flow: 600, water: 20}", 177710},
		"both the same": {"{watts: 20000, difference: 20, flow: 100, water: 28.92086330935252}", 119406},
	} {
		k, filled, err := kind(c.coil)
		if err != nil || k.Stores != c.stores || !slices.Equal(filled, []string{trimmed(c.stores)}) {
			t.Errorf("%s: %v, filled %v, %v, not %v", name, k.Stores, filled, err, c.stores)
		}
	}
	if plantfile.CoilSeconds != 60 {
		t.Errorf("by %v s", plantfile.CoilSeconds)
	}
	_, _, err := kind("{watts: 300000, difference: 25, flow: 120, water: 80}")
	if !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), "/coil/watts: more than any exchanger passes") {
		t.Errorf("a coil that passes more than there is: %v", err)
	}
}
