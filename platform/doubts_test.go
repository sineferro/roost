// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
)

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
	set := bmcWith(logOf(entryWith("{key: host.power}", "{key: host.power}, {event: dc-cycle-skipped}"), ""))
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
