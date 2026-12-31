// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
)

// An event service sends what a log appends, so one of a set that has no log is a doubt.
func TestEventServiceWithNoLog(t *testing.T) {
	const service = "event-service: {subscriptions: 1, streams: 1, timeout: 1s}"
	for _, c := range []struct {
		name, capabilities string
		want               []string
	}{
		{"no log", "{" + service + "}", []string{"controllers/bmc/STD-1.0.1.yaml: /capabilities/event-service: " +
			"sends what the logs of event-log append, and the set has none"}},
		{"a log", strings.Replace(logOf(entryWith("{key: host.power}", "{key: host.power}"), ""), "{", "{"+service+", ", 1), nil},
	} {
		p := load(t, tree(map[string]string{bmcSet: bmcWith(c.capabilities)}), b1)
		got := slices.DeleteFunc(p.Doubts(profile.Table{}), func(d string) bool { return !strings.Contains(d, "event-service") })
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: the doubts are %q, want %q", c.name, got, c.want)
		}
	}
}

// An OEM command of a family skips a cycle for the sets that serve IPMI as the family has it for their image.
func TestSkippingCommand(t *testing.T) {
	commands := func(act platform.ResetAct) profile.Profile {
		var p profile.Profile
		p.IPMI.OEM.V = []profile.OEMCommand{{Act: "on"}, {Act: string(act)}}
		return p
	}
	skips, cycles := commands(platform.ActDCCycleOrSkip), commands(platform.ActDCCycle)
	image := profile.Key{Family: "alpha", Line: "ALPHA", Channel: "STD", Version: "1.0.1"}
	hardware := with("hardware.yaml", `{power-on: "mirror(node.power) == main"}`, `{dc-cycle: "mirror(psu1.health) == ok"}`)
	set := bmcWith(logOf(entryWith("{event: controller-reset}", "{event: controller-reset}, {event: dc-cycle-skipped}"), ""))
	for _, c := range []struct {
		name, ipmi   string
		family, held profile.Profile
		doubts       int
	}{
		{"one of the image", "ipmi: {}\n", cycles, skips, 0},
		{"one that the image has not", "ipmi: {}\n", skips, cycles, 1},
		{"one of a set with no IPMI", "", skips, skips, 1},
	} {
		p := load(t, tree(map[string]string{"hardware.yaml": hardware, bmcSet: set + c.ipmi}), b1)
		table := profile.Table{Defaults: map[string]profile.Profile{"alpha": c.family},
			Images: map[profile.Key]profile.Profile{image: c.held}}
		got := slices.DeleteFunc(p.Doubts(table), func(d string) bool { return !strings.Contains(d, "a skipped cycle") })
		if len(got) != c.doubts {
			t.Errorf("%s: the doubts are %q, want %d", c.name, got, c.doubts)
		}
	}
}

// A captured limit that no row shows is told of, as no node starts then.
func TestUnshownLimit(t *testing.T) {
	const at = `{at: "/redfish/v1/Chassis/1/Sensors/`
	captured := strings.Replace(hotRule, "upper-critical: 90", "upper-critical: captured", 1)
	for name, c := range map[string]struct{ rows, says string }{
		"no row": {"", "gpu1.temp0"}, "a row of the reading": {sensorRow, "gpu1.temp0"},
		"a row of one":  {at + `G1#/Critical", source: q:gpu1.temp0.upper-critical}`, "gpu2.temp0"},
		"a row of both": {at + `G{i}#/Critical", source: "q:gpu{i}.temp0.upper-critical"}`, ""},
		"any limit":     {at + `{part*}#/{limit*}", source: "q:{part}.temp0.{limit}"}`, ""},
	} {
		p := load(t, tree(alarmSet(captured, "", "{}", c.rows, "")), b1)
		got := slices.DeleteFunc(p.Doubts(profile.Table{}), func(d string) bool { return !strings.Contains(d, "is captured") })
		if c.says == "" && len(got) != 0 || c.says != "" && (len(got) != 1 ||
			!strings.Contains(got[0], "/gpu-hot/upper-critical: is captured, and no stated row shows the number of "+c.says)) {
			t.Errorf("%s: %q, want %q", name, got, c.says)
		}
	}
}

func TestLimitsOfTwoKinds(t *testing.T) {
	for of, says := range map[string]bool{"gpu{i}.{what*}": true, "gpu{i}.temp0": false} {
		hw := limitsWith(strings.Replace(hotRule, "gpu{i}.temp0", of, 1), "")
		p := load(t, tree(map[string]string{"hardware.yaml": strings.Replace(hw, `"noise(40, 2)"`, `40, kind: voltage`, 1)}), b1)
		if got := slices.ContainsFunc(p.Doubts(profile.Table{}), func(d string) bool {
			return strings.HasPrefix(d, "hardware.yaml: /limits/gpu-hot/of: fits signals of the kinds ")
		}); got != says {
			t.Errorf("%s: told %v, want %v", of, got, says)
		}
	}
}
