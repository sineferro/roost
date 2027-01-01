// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/platform/physics"
)

// altered is the lookup of the test plant with its hall changed, and with platforms that are silent but for those named.
func altered(t *testing.T, hall func(*layoutfile.Hall), outsideOnly ...string) plantfile.Lookup {
	t.Helper()
	lookup := withFans(t)
	of := lookup.Hall
	lookup.Hall = func(name string) (*layoutfile.Hall, error) {
		h, err := of(name)
		if err == nil && hall != nil {
			hall(h)
		}
		return h, err
	}
	platform := lookup.Platform
	lookup.Platform = func(name string) (*physics.Device, error) {
		d, err := platform(name)
		if err == nil && !slices.Contains(outsideOnly, name) {
			d.Silent = true
		}
		return d, err
	}
	return lookup
}

// turned has every slot of a rack file breathe from the rear.
func turned(rack string) func(*layoutfile.Hall) {
	return func(h *layoutfile.Hall) {
		for i := range h.Racks[rack].Spots {
			h.Racks[rack].Spots[i].Breathes = layoutfile.Rear
		}
	}
}

// Each is what is refused of the sealed plant because whoever simulates it could not have it, and it is no matter of equations.
func TestWithRefusesWhatCannotRun(t *testing.T) {
	const job = `training: {from: invented, of: ["t1/tray-{1..4}", "t2/tray-{1..4}"], high: 1, low: 0.1, period: 2}`
	jobs := func(text string) []string { return []string{job, text} }
	one := func(of string, high int) string {
		return "a: {from: invented, of: [" + of + "], high: " + trimmed(float64(high)) + ", low: 0, period: 2}"
	}
	two := jobs("a: {from: invented, of: [t1/tray-1/gpu1], high: 1, low: 0, period: 2}\n" +
		"  b: {from: invented, of: [t1/tray-1/cpu1], high: 1, low: 0, period: 2}")
	capped := func(c string) []string {
		return []string{"kinds:\n", "kinds:\n  capping: {c: {from: invented, delay: 1}}\n",
			"jobs:\n", "capping: {c: {from: invented, " + c[1:] + "}\njobs:\n"}
	}
	named := func(feed, pdu string) []string {
		return []string{"kinds:\n", "kinds:\n  pdus: {s: {from: invented, outlets: 2}}\n", "feeds:\n", pdu + "feeds:\n" + feed}
	}
	mains := []string{"pumps: {at: sealed/row-2/3, feeds: [power]}", "pumps: {at: sealed/row-2/3}"}
	twice := func(feeds string) []string {
		return []string{"pumps: {at: sealed/row-2/3, feeds: [power]}",
			"pumps: {at: sealed/row-2/3, slots: {cdu: {feeds: " + feeds + "}}}"}
	}
	loose := func(s string) []string { return []string{"stands:\n", "stands:\n  devices: {x: " + s + "}\n"} }
	for name, c := range map[string]struct {
		hall  func(*layoutfile.Hall)
		pairs []string
		says  string // "" for a plant that is taken
	}{
		"a plenum and no push":     {nil, []string{"    push: 200\n", ""}, "/halls/sealed/push: "},
		"a plenum and a push of 0": {nil, []string{"push: 200", "push: 0"}, "/halls/sealed/push: "},

		"two jobs on parts of one device": {nil, two, "/jobs/b/of: a device has one job"},
		"a job over 1 on a load":          {nil, jobs(strings.Replace(job, "high: 1", "high: 2", 1)), "/jobs/training/high: "},
		"and on a part of one":            {nil, jobs(one("t1/tray-1/gpu1", 2)), "/jobs/a/high: "},
		"a job in watts":                  {nil, jobs(one("t1/leaf/asic", 200)), ""},
		"a job on what has no parts": {nil, jobs(one("pumps/cdu", 1)),
			"/jobs/a/of: no part"},

		"capping of a feed without devices":  {nil, capped("{kind: c, limit: 5, feed: cooling}"), "/capping/c/feed: "},
		"capping of what is not on the feed": {nil, capped("{kind: c, limit: 5, feed: cooling, of: [n1]}"), "/capping/c/of: "},
		"capping of a feed above":            {nil, append(capped("{kind: c, limit: 5, feed: wall, of: [n1]}"), strips...), ""},
		"capping of all on a feed":           {nil, capped("{kind: c, feed: power}"), ""},
		"capping of an empty rack": {nil, append(capped("{kind: c, limit: 5, of: [e]}"),
			`"n{1..3}": {at: "sealed/row-1/{1..3}"`, `e: {at: sealed/row-1/1, slots: {}}
    "n{2..3}": {at: "sealed/row-1/{2..3}"`), "/capping/c/of: "},

		"a rack turned to a contained hot aisle": {turned("sealed-rack"), nil, "/stands/racks/n1: "},
		"a rack turned against its open row":     {turned("sealed-own-rack"), nil, "/stands/racks/own: "},
		"a rack between two contained aisles": {func(h *layoutfile.Hall) { h.Stands[0].FrontAisle = "hot-1" }, nil,
			"/stands/racks/n1: "},
		"shares by the mix with no floor": {func(h *layoutfile.Hall) { h.Racks["sealed-rack"].Physics.ByMix = true }, nil,
			"/stands/racks/n1: "},

		"a feed of the name of the mains": {nil, append(named("  always_on: {}\n", ""), mains...), "/feeds/always_on: "},
		"a PDU of that name": {nil, append(named("", "pdus: {always_on: {kind: s}}\n"), mains...),
			"/pdus/always_on: "},
		"the name with nothing on the mains": {nil, named("  always_on: {}\n", ""), ""},

		"more feeds than cords": {nil, []string{`"node-{1..2}": {}`, `"node-{1..2}": {feeds: [power, cooling]}`},
			"/stands/racks/n1/slots/node-1/feeds: "},
		"a feed for each pump":    {nil, twice("[power, cooling]"), ""},
		"more than for each pump": {nil, twice("[power, cooling, power]"), "/stands/racks/pumps/slots/cdu/feeds: "},
		"of a loose device": {nil, loose("{platform: sealed-leaf, feeds: [power, cooling], loads: {asic: 1}}"),
			"/stands/devices/x/feeds: "},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := resolveBy(t, altered(t, c.hall), nil, c.pairs...)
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

// A rack's feeds are for the cords that a thing has, and a thing told from outside has as many as it is given.
func TestWithCords(t *testing.T) {
	both := []string{`at: "sealed/row-1/{1..3}", feeds: [power]`, `at: "sealed/row-1/{1..3}", feeds: [power, cooling]`}
	p, err := resolveBy(t, altered(t, nil), nil, both...)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "one cord of a rack of two feeds", p.Units["n1/node-1"].Feeds, []string{"power"})
	outside := &plantfile.Stands{Outside: true, Devices: map[string]plantfile.StandDevice{"x": {Platform: "sealed-leaf",
		StandSlot: plantfile.StandSlot{Feeds: []string{"power", "cooling"}}}}}
	lookup := altered(t, nil, "sealed-leaf")
	if p, err = resolveBy(t, lookup, outside, noJobs...); err != nil {
		t.Fatal(err)
	}
	eq(t, "told from outside", p.Units["x"].Feeds, []string{"power", "cooling"})
}

// A thing that is told from outside says nothing of its parts, and a program that caps it has to say its most.
func TestWithRefusesOfOutside(t *testing.T) {
	stands := &plantfile.Stands{Outside: true, Devices: map[string]plantfile.StandDevice{
		"x": {Platform: "sealed-leaf", StandSlot: plantfile.StandSlot{Feeds: []string{"power"}}}}}
	for name, c := range map[string]struct{ extra, says string }{
		"a job on a part":    {"jobs: {a: {from: invented, of: [x/asic], high: 1, low: 0, period: 2}}", "/jobs/a/of: "},
		"a job on all of it": {"jobs: {a: {from: invented, of: [x], high: 2, low: 0, period: 2}}", ""},
		"a cap of it":        {"capping: {c: {kind: c, limit: 5, from: invented, of: [x]}}", "/capping/c/most: "},
		"a cap of its feed":  {"capping: {c: {kind: c, feed: power}}", "/capping/c/most: "},
		"with its most":      {"capping: {c: {kind: c, feed: power, from: invented, most: 9}}", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := resolveBy(t, altered(t, nil, "sealed-leaf"), stands, append(slices.Clone(noJobs),
				"kinds:\n", "kinds:\n  capping: {c: {from: invented, delay: 1}}\n", "# What stands there", c.extra+"\n# ")...)
			if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
				t.Fatalf("%v, not %q", err, c.says)
			}
		})
	}
}

// What hangs on more than 64 feeds and PDUs is refused, and on as many is not.
func TestReadBoundsAbove(t *testing.T) {
	chain := func(n int) []string {
		feeds := "feeds:\n  c0: {}\n"
		for i := 1; i <= n; i++ {
			feeds += "  c" + trimmed(float64(i)) + ": {on: c" + trimmed(float64(i-1)) + "}\n"
		}
		return []string{"feeds:\n", feeds}
	}
	if _, err := resolve(t, nil, chain(64)...); err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(t, nil, chain(65)...); err == nil || !strings.Contains(err.Error(), "/feeds/c65: ") {
		t.Fatal(err)
	}
}
