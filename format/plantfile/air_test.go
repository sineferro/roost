// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/platform/physics"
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
		"room":   {Hall: "sealed", Unit: 40, Reads: "temperature"},
		"aisle":  {Aisle: "sealed/hot-1", Unit: 3, Reads: "temperature"},
		"out":    {Device: "n1/node-1", Side: "outlet", Reads: "temperature"},
		"n2-out": {Device: "n2/node-2", Side: "outlet", Reads: "temperature"},
		"cooled": {Loop: "trays", Side: "cooled", Reads: "temperature"},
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

// A probe reads a temperature, a pressure or a flow, and only where there is one to read.
func TestProbeReads(t *testing.T) {
	p, err := probed(t, `  warm: {aisle: sealed/hot-1}
  said: {aisle: sealed/hot-1, reads: temperature}
  contained: {aisle: sealed/hot-1, reads: pressure, error: -2, lag: 1}
  drop: {rack: n1, reads: pressure}
  blown: {aisle: sealed/hot-1, reads: flow}
  through: {device: n1/node-1, reads: flow}
  handled: {airHandler: sealed/unit-1, reads: flow}`)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]plantfile.Probe{
		"warm":      {Aisle: "sealed/hot-1", Reads: "temperature"},
		"said":      {Aisle: "sealed/hot-1", Reads: "temperature"},
		"contained": {Aisle: "sealed/hot-1", Reads: "pressure", Error: -2, Lag: 1},
		"drop":      {Rack: "n1", Reads: "pressure"},
		"blown":     {Aisle: "sealed/hot-1", Reads: "flow"},
		"through":   {Device: "n1/node-1", Reads: "flow"},
		"handled":   {AirHandler: "sealed/unit-1", Reads: "flow"},
	} {
		eq(t, name, p.Probes[name], want)
	}
	again, err := plantfile.Decode(bytes.NewReader(asJSON(t, p)))
	if err != nil || again.Probes["drop"].Reads != "pressure" {
		t.Errorf("as JSON: %v", err)
	}
	for name, c := range map[string]struct{ text, says string }{
		"another thing":         {"{aisle: sealed/hot-1, reads: humidity}", "/reads: neither temperature, pressure nor flow"},
		"the open room's":       {"{hall: sealed, reads: pressure}", "/side: no place at its hall where a pressure is read"},
		"a floor that is not":   {"{hall: sealed, side: floor, reads: pressure}", "/side: the hall has no such space"},
		"a side of a rack":      {"{rack: n1, side: front, reads: pressure}", "/side: no place at its rack where a pressure"},
		"of a loop":             {"{loop: trays, reads: pressure}", "/reads: no pressure is read at a loop"},
		"of a handler":          {"{airHandler: sealed/unit-1, reads: pressure}", "/reads: no pressure is read at a airHandler"},
		"of a device":           {"{device: n1/node-1, reads: pressure}", "/reads: no pressure is read at a device"},
		"flow of a rack":        {"{rack: n1, reads: flow}", "/reads: no flow is read at a rack"},
		"flow of a hall":        {"{hall: sealed, reads: flow}", "/reads: no flow is read at a hall"},
		"flow of a loop":        {"{loop: trays, reads: flow}", "/reads: no flow is read at a loop"},
		"a side of a flow":      {"{device: n1/node-1, side: inlet, reads: flow}", "/side: no place at its device where a flow"},
		"a pressure by height":  {"{aisle: sealed/hot-1, unit: 3, reads: pressure}", "/unit: "},
		"a flow by height":      {"{aisle: sealed/hot-1, unit: 3, reads: flow}", "/unit: "},
		"an offset of a rack's": {"{rack: n1, offset: [1, 2, 3], reads: pressure}", "/unit: "},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := probed(t, "  a: "+c.text)
			if !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), "/probes/a"+c.says) {
				t.Errorf("%v, not %q", err, c.says)
			}
		})
	}
}

// A device that no air passes has no flow of it to read.
func TestFlowOfDevices(t *testing.T) {
	for device, says := range map[string]string{"n1/node-1": "", "t1/tray-1": "/probes/a/reads: no flow is read of a device"} {
		_, err := probed(t, "  a: {device: "+device+", reads: flow}")
		if says == "" && err != nil || says != "" && (err == nil || !strings.Contains(err.Error(), says)) {
			t.Errorf("of %s: %v", device, err)
		}
	}
}

// One that is told from outside is moved air through by its face alone.
func TestFlowOfOutside(t *testing.T) {
	stands := &plantfile.Stands{Outside: true, Devices: map[string]plantfile.StandDevice{
		"x": {Platform: "sealed-leaf", StandSlot: plantfile.StandSlot{Feeds: []string{"power"}}}}}
	for _, faced := range []bool{true, false} {
		lookup := altered(t, nil, "sealed-leaf")
		platform := lookup.Platform
		lookup.Platform = func(name string) (*physics.Device, error) {
			d, err := platform(name)
			if err == nil {
				if d.Air.Face = nil; faced {
					d.Air.Face = &physics.Face{Total: physics.Passage{Full: 1, Stops: 100}}
				}
			}
			return d, err
		}
		_, err := resolveBy(t, lookup, stands, append(slices.Clone(noJobs),
			"# What stands there", "probes: {a: {device: x, reads: flow}}\n# ")...)
		if faced != (err == nil) || err != nil && !strings.Contains(err.Error(), "/probes/a/reads: no flow is read") {
			t.Errorf("with a face %t: %v", faced, err)
		}
	}
}

// The default of what a coil's metal stores is held to the range of one that is written.
func TestStoresOutOfRange(t *testing.T) {
	for _, ua := range []string{"0.001", "2e7"} {
		_, err := readPlant(head + "kinds: {airHandlers: {crah: {from: invented, flow: 120, coil: {ua: " + ua +
			", flow: 100, water: 20}}}}\n")
		if !errors.Is(err, plantfile.ErrInvalid) || !strings.Contains(err.Error(), "/coil: the metal that it stores by default") {
			t.Errorf("a UA of %s: %v", ua, err)
		}
	}
}

// A height below 10 mm is most likely one in metres.
func TestHeightsInMetres(t *testing.T) {
	for heights, want := range map[string]string{"draws: 2.4, blows: 0.3": "draws blows", "draws: 10, blows: 0": ""} {
		const kind = "kinds: {airHandlers: {crah: {from: published, flow: 120, coil: {ua: 900, flow: 100, water: 20}, "
		p, err := readPlant(head + kind + heights + "}}}\n")
		if err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, n := range p.Notices {
			if key, ok := strings.CutPrefix(n, "/kinds/airHandlers/crah/"); ok {
				key, _, _ = strings.Cut(key, ":")
				said = append(said, key)
			}
		}
		if got := strings.Join(said, " "); got != want {
			t.Errorf("%s: notices of %q, not %q: %q", heights, got, want, p.Notices)
		}
	}
}
