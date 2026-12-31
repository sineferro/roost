// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/statekey"
)

func TestRules(t *testing.T) {
	hw := with("hardware.yaml", "  gpu1.temp: ", "  gpu1.errors: {from: counter(gpu1.rate)}\n  gpu1.rate: {from: "+
		"\"on(host.power, 2.5, 0)\"}\n  gpu1.temp: ")
	hw = strings.Replace(hw, `for: power-on}`, `for: power-on}
    always: {require: "count(gpu, healthy) >= 0", for: ac-cycle}`, 1)
	hw = strings.Replace(hw, `"mirror(node.power) == main"`,
		`"mirror(node.power) == main", ac-cycle: "mirror(q:gpu1.rate) != 0.0"`, 1)
	p := load(t, tree(map[string]string{"hardware.yaml": hw}), b1)
	r, err := p.Hardware.Rules()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]platform.Requirement{"psu-min": {When: "gpu1", Kind: "psu", Least: 1}, "always": {Kind: "gpu"}}; !maps.
		Equal(r.Constraints, want) {
		t.Errorf("the constraints ask %+v, want %+v", r.Constraints, want)
	}
	want := map[string]map[string]platform.Guard{"gpu1": {}, "host": {
		"power-on": {Key: statekey.UnitPower, Equal: true, Word: "main"}, "ac-cycle": {Key: "q:gpu1.rate", Word: "0.0"}}}
	if !reflect.DeepEqual(r.Guards, want) {
		t.Errorf("the guards are %+v, want %+v", r.Guards, want)
	}
	if got := r.Signals.Signals; len(got) != 3 || got[0].ID != "gpu1.rate" || got[1].ID != "gpu1.errors" || !got[1].Counter() {
		t.Errorf("the graph is %+v, want the rate before the count of it", got)
	}
}

// Every file that no machine can run is refused at the place, whatever start it would have.
func TestRulesRefuse(t *testing.T) {
	const from, when, require = `"noise(40, 2)"`, `"has(gpu1)"`, `"count(psu, healthy) >= 1"`
	const guard, regions = `"mirror(node.power) == main"`, "regions: [power, boot-progress]"
	const temp, min, host = "/signals/gpu1.temp/from: ", "/power/constraints/psu-min", "/statechart/host"
	const aCount = "a requirement of another form than a count of the healthy of a kind, at least a number of up to 9 digits"
	const aGuard = "a guard of another form than mirror, of a key, equal or not to a word"
	const noKey, noRegion = "a key at which the machine holds nothing", "none of power, boot-progress, firmware-activation"
	const noPower = "a region that is the power of nothing the model holds"
	reference := map[string]bool{"a name of no signal": true, noPower: true, "a part that the hardware does not have": true,
		"a kind that no component is of": true, noKey: true, "a part with no statechart of its own": true,
		"a computer with no power region in the statechart": true}
	for _, c := range []struct{ name, old, new, at, why string }{
		{"a function the graph lacks", from, `"thermal(1, 2)"`, temp, "an unknown function"},
		{"a signal that is none", from, `"sum(gpu1.load, 2)"`, temp, "a name of no signal"},
		{"a term after a counter", from, `"counter(1) + 1"`, temp, "text after the expression"},
		{"an exponent in a sum", from, `"sum(1.5e-9, 1)"`, temp,
			"a number in exponent form is a whole definition, within its bounds, that no signal reads"},
		{"on of a part with no chart", from, `"on(psu1.power, 1, 0)"`, temp, noPower},
		{"on of a region but power", from, `"on(host.boot-progress, 1, 0)"`, temp, noPower},
		{"on of a slot", from, `"on(bios.fw.active, 1, 0)"`, temp, noPower},
		{"a condition of another form", when, `"is(gpu1)"`, min + "/when: ",
			"a condition of another form than has, of a component"},
		{"a condition on no part", when, `"has(gpu9)"`, min + "/when: ", "a part that the hardware does not have"},
		{"no requirement", "require: " + require + ", ", "", min + "/require: ", aCount},
		{"a count of something but health", require, `"count(psu, warm) >= 1"`, min + "/require: ", aCount},
		{"a comparison but at least", require, `"count(psu, healthy) > 1"`, min + "/require: ", aCount},
		{"a count too large to read", require, `"count(psu, healthy) >= 9999999999"`, min + "/require: ", aCount},
		{"a count of no kind there is", require, `"count(tpm, healthy) >= 1"`, min + "/require: ",
			"a kind that no component is of"},
		{"a guard of another form", guard, `"node.power == main"`, host + "/guards/power-on: ", aGuard},
		{"a guard on no key", guard, `"mirror(host) == on"`, host + "/guards/power-on: ", noKey},
		{"a guard on an event that is none", `guards: {power-on`, `guards: {power-up`, host + "/guards/power-up: ",
			"none of " + strings.Join(platform.Events, ", ")},
		{"a guard on a word a surface shows", guard, `"mirror(host.power) == On"`, host + "/guards/power-on: ",
			"none of off, powering-on, on, powering-off"},
		{"a region that is none", regions, "regions: [power, boot]", host + "/regions/1: ", noRegion},
		{"a region given twice", regions, "regions: [power, boot-progress, power]", host + "/regions/2: ", "given twice"},
		{"a computer whose chart has no power", regions, "regions: [boot-progress]", "/computers/host: ",
			"a computer with no power region in the statechart"},
		{"a parent with no chart", "gpu1: {parent: host", "gpu1: {parent: bridge1", "/statechart/gpu1/parent: ",
			"a part with no statechart of its own"},
		{"a firmware named as a word of a key", "kind: gpu, board: baseboard, firmware: [fw]",
			"kind: gpu, board: baseboard, firmware: [staged]", "/components/gpu1/firmware/0: ",
			"a firmware kind that is a word of the machine's own keys"},
		{"a host that boots to no boot", "wiring:\n", "hosts: {host: {complete: none}}\nwiring:\n", "/hosts/host/complete: ",
			"the state of a boot that has not begun"},
		{"a POST state that a surface shows for no boot", "wiring:\n",
			"hosts: {host: {post: [{state: None, for: 1s}]}}\nwiring:\n", "/hosts/host/post/0/state: ",
			"the state of a boot that has not begun"},
		{"a condition cleared by what reaches no part", "wiring:\n", "faults: {conditionClearedOn: [reseat, standby]}\nwiring:\n",
			"/faults/conditionClearedOn/1: ", "an event that no part goes through"},
		{"a counter reset by what its part never goes through", "  gpu1.temp:", "  gpu1.errors: {from: counter(1)}\n  gpu1.temp:",
			"/counters/x/resetOn/1: ", "a reset event that the part of a counter never goes through"},
	} {
		t.Run(c.name, func(t *testing.T) {
			hw := with("hardware.yaml", c.old, c.new)
			if strings.HasPrefix(c.at, "/counters") {
				hw = strings.Replace(hw, "wiring:\n",
					"counters: {x: {signals: [gpu1.errors], lives: machine, resetOn: [perst, host-reset]}}\nwiring:\n", 1)
			}
			if strings.Contains(c.new, "staged") {
				hw = strings.Replace(hw, "  gpu.fw:", "  gpu.staged:", 1)
			}
			_, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1)
			kind := platform.ErrMalformed
			if reference[c.why] {
				kind = platform.ErrReference
			}
			if !errors.Is(err, kind) || !strings.HasSuffix(err.Error(), ": "+c.at+c.why) {
				t.Errorf("Load = %v\nwant %v at %s%s", err, kind, c.at, c.why)
			}
		})
	}
}

// A guard reads what a machine of the file holds, and nothing else.
func TestGuardKeys(t *testing.T) {
	hw := strings.Replace(base["hardware.yaml"], "wiring:\n",
		"links: {psu1: {width: 4}}\nhosts: {host: {noBoot: Stuck}}\nwiring:\n", 1)
	const guard = `"mirror(node.power) == main"`
	for key, word := range map[string]string{"q:gpu1.temp": "1", "host.power": "on", "gpu1.power": "on",
		"host.boot-progress": "x", "host.boot-progress-since": "x", "host.resets": "1", "host.clock-offset": "0",
		"host.boot-enabled":     "once",
		"host.settings-emptied": "bios", "host.os-response": "x", "psu1.health": "ok", "psu1.health-kept": "critical",
		"psu1.link-set": "4", "psu1.link-width": "4", "f:psu1.absent": "x", "f:psu1.dark": "x", "f:psu1.misseat": "x",
		"f:host.post-hang": "x", "f:host.no-bootable-device": "x", "bios.fw.active": "1", "bios.fw.pending": "1",
		"bios.fw.applying": "1"} {
		if _, err := platform.Load(tree(map[string]string{"hardware.yaml": strings.Replace(hw, guard,
			fmt.Sprintf("%q", "mirror("+key+") == "+word), 1)}), b1); err != nil {
			t.Errorf("a guard on %s: %v, want it taken", key, err)
		}
	}
	for _, key := range []string{"psu1.power", "gpu1.boot-progress", "gpu1.firmware-activation", "host.health", "gpu1.link-set",
		"gpu1.supplies", "gpu1.renewed", "host.renewed", "psu1.resets", "node.resets", "psu1.boot-enabled",
		"f:host.absent", "f:gpu1.post-hang", "f:gpu1.temp.hold", "i:gpu1.temp", "bios.other.active", "nic1.fw.active",
		"host.staged.x", "host.setting.x", "host.media.x", "host.cable.x", "host.link-down.x"} {
		if _, err := platform.Load(tree(map[string]string{"hardware.yaml": strings.Replace(hw, guard,
			fmt.Sprintf("%q", "mirror("+key+") == x"), 1)}), b1); !errors.Is(err, platform.ErrReference) {
			t.Errorf("a guard on %s: %v, want it refused as naming nothing", key, err)
		}
	}
}

// A server has a power feed for each half of its supplies.
func TestExternalFeeds(t *testing.T) {
	p, err := platform.Load(tree(map[string]string{"hardware.yaml": with("hardware.yaml",
		"{feed-a: {external: true}}", "{feed-a: {external: true}, feed-b: {external: true}}")}), b1)
	if err != nil {
		t.Fatal(err)
	}
	if s := p.Hardware.Power.Sources; !s["feed-a"].External || !s["feed-b"].External {
		t.Errorf("the feeds are %v, want both external", s)
	}
}

// feeds is the power graph of the base tree.
const feeds = "sources: {feed-a: {external: true}}\n  graph: {feed-a: [psu1]}\n"

// A part that is fed feeds others, by more than one way where it does, but never itself.
func TestFedParts(t *testing.T) {
	const sources = "sources: {feed-a: {external: true}, psu1: {}, bridge1: {}, bridge3: {}}\n"
	p, err := platform.Load(tree(edit("hardware.yaml", feeds,
		sources+"  graph: {feed-a: [psu1], psu1: [bridge1, bridge3], bridge1: [gpu1], bridge3: [gpu1]}\n")), b1)
	if err != nil || len(p.Hardware.Power.Graph["psu1"]) != 2 {
		t.Errorf("Load = %v, want the graph read", err)
	}
	_, err = platform.Load(tree(edit("hardware.yaml", feeds,
		sources+"  graph: {feed-a: [psu1], psu1: [bridge1], bridge1: [bridge3], bridge3: [bridge1]}\n")), b1)
	const want = ": /power/graph/bridge1: a part fed, at any depth, by itself"
	if !errors.Is(err, platform.ErrMalformed) || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("Load = %v\nwant it refused%s", err, want)
	}
}

// A part with a controller's own image is on standby power, so no event of a computer that takes power may reach it.
func TestStandbyPower(t *testing.T) {
	for _, c := range []struct {
		name, charts string
		ok           bool
	}{
		{"a power-off", "bmc0: {parent: host, parentEvents: {power-off: propagate}}", false},
		{"standby", "bmc0: {parent: host, parentEvents: {standby: propagate}}", false},
		{"a dc cycle", "bmc0: {parent: host, parentEvents: {dc-cycle: propagate}}", false},
		{"a host reset it takes as a power-off", "bmc0: {parent: host, parentEvents: {host-reset: power-off}}", false},
		{"a PERST it takes as standby", "bmc0: {parent: host, parentEvents: {perst: standby}}", false},
		{"a power-on it takes as an AC cycle", "bmc0: {parent: host, parentEvents: {power-on: ac-cycle}}", false},
		{"a power-off the part above takes as AC loss, passed down", "psu1: {parent: host, parentEvents: {power-off: ac-loss}}" +
			"\n  bmc0: {parent: psu1, parentEvents: {ac-loss: propagate}}", false},
		{"AC loss", "bmc0: {parent: host, parentEvents: {ac-loss: propagate}}", true},
		{"AC loss the part above passes down", "psu1: {parent: host, parentEvents: {ac-loss: propagate}}\n" +
			"  bmc0: {parent: psu1, parentEvents: {ac-loss: propagate}}", true},
		{"a host reset", "bmc0: {parent: host, parentEvents: {host-reset: propagate}}", true},
		{"a power-off it takes as a host reset", "bmc0: {parent: host, parentEvents: {power-off: host-reset}}", true},
		{"a power-off of a part with no such image", "psu1: {parent: host, parentEvents: {power-off: propagate}}", true},
		{"AC loss from the node", "bmc0: {parentEvents: {ac-loss: propagate}}", true},
	} {
		hw := with("hardware.yaml", "statechart:\n", "statechart:\n  "+c.charts+"\n")
		for old, new := range map[string]string{"components:\n": "components:\n  bmc0: {kind: bmc, firmware: [image]}\n",
			"firmwareRules:\n": "firmwareRules:\n  bmc.image: {realisedBy: controller-reset}\n",
			"flash: [bios":     "flash: [bios, bmc0"} {
			hw = strings.Replace(hw, old, new, 1)
		}
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1)
		const want = ": /statechart/bmc0/parentEvents: a chart that takes the host's power from a part holding a " +
			"controller's own image"
		if c.ok && err != nil || !c.ok && (err == nil || !strings.HasSuffix(err.Error(), want)) {
			t.Errorf("%s: Load = %v, want it taken: %v", c.name, err, c.ok)
		}
	}
}

// What a part goes through is what its chart, or that of the nearest board carrying it, takes, and what comes to it alone.
func TestThrough(t *testing.T) {
	hw := strings.Replace(base["hardware.yaml"], "psu1: {kind: psu,", "psu1: {kind: psu, board: gpu1,", 1)
	h := load(t, tree(map[string]string{"hardware.yaml": hw}), b1).Hardware
	all := []string{"ac-loss", "power-off", "ac-restore", "ac-cycle"}
	for part, want := range map[string][]string{
		"host":      append(slices.Clone(platform.Requests), "ac-loss", "ac-restore"),
		"gpu1":      {"reseat", "perst", "controller-reset"},
		"psu1":      {"reseat", "perst", "controller-reset"},
		"baseboard": {"reseat"},
	} {
		want = append(want, all...)
		slices.Sort(want)
		got := h.Through(part)
		slices.Sort(got)
		if !slices.Equal(slices.Compact(got), slices.Compact(want)) {
			t.Errorf("%s goes through %v, want %v", part, got, want)
		}
	}
}

func TestFirmwareRule(t *testing.T) {
	h := load(t, tree(edit("hardware.yaml", "  bridge.fw: {realisedBy: ac-cycle}",
		"  bridge.fw: {realisedBy: ac-cycle}\n  bridge/x3.fw: {realisedBy: dc-cycle, interrupted: dark}")), b1).Hardware
	for _, c := range []struct {
		component, firmware string
		want                platform.FirmwareRule
		ok                  bool
	}{
		{"bridge3", "fw", platform.FirmwareRule{RealisedBy: "dc-cycle", Interrupted: platform.Dark}, true},
		{"bridge1", "fw", platform.FirmwareRule{RealisedBy: "ac-cycle"}, true},
		{"bridge1", "image", platform.FirmwareRule{}, false},
		{"nic1", "fw", platform.FirmwareRule{}, false},
	} {
		if got, ok := h.FirmwareRule(c.component, c.firmware); got != c.want || ok != c.ok {
			t.Errorf("FirmwareRule(%s, %s) = %+v, %v, want %+v, %v", c.component, c.firmware, got, ok, c.want, c.ok)
		}
	}
}

// FuzzRules holds the expressions of a hardware file to fixed words: whatever they say, the tree loads, or it is refused in
// words that quote nothing of the file.
func FuzzRules(f *testing.F) {
	f.Add("noise(40, 2)", "has(gpu1)", "count(psu, healthy) >= 1", "mirror(node.power) == main")
	f.Add("on(host.power, 1, 0)", "has(gpu9)", "count(tpm, healthy) >= 1", "mirror(q:gpu1.temp) != 40")
	f.Add("counter(1) + 1", "is(gpu1)", "count(psu, healthy) > 1", "mirror(host.staged.x) == 1")
	f.Add("sum(gpu1.temp, 1)", "", "", "mirror(host.power) == On")
	f.Fuzz(func(t *testing.T, from, when, require, guard string) {
		hw := base["hardware.yaml"]
		for old, new := range map[string]string{`"noise(40, 2)"`: from, `"has(gpu1)"`: when,
			`"count(psu, healthy) >= 1"`: require, `"mirror(node.power) == main"`: guard} {
			hw = strings.Replace(hw, old, fmt.Sprintf("%q", new), 1)
		}
		loadedOrRefused(t, hw)
	})
}
