// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

// A DC cycle that the controller takes and then skips needs a guard to skip it for, on the computer that the controller powers,
// on whichever surface it is asked for.
func TestSkippedCycle(t *testing.T) {
	const power, cycle = `{power-on: "mirror(node.power) == main"}`, `{dc-cycle: "mirror(psu1.health) == ok"}`
	const form = "{machine-acts: {acts: [{path: '{system}/Oem/V/Off', method: POST, act: off}, " +
		"{path: '{system}/Oem/V/Cycle', method: POST, act: dc-cycle-or-skip}]}}"
	const noGuard = "a cycle to skip, where no guard is on the dc-cycle of a computer that the controller powers"
	ipmi := bmcWith("{}") + "ipmi: {control: {hardReset: dc-cycle-or-skip}}\n"
	for _, c := range []struct{ name, set, at string }{
		{"a reset type", bmcWith("{reset: {acts: {ForceOff: off, PowerCycle: dc-cycle-or-skip}}}"),
			"/capabilities/reset/acts/PowerCycle"},
		{"a form of a machine act", bmcWith(form), "/capabilities/machine-acts/acts/1/act"},
		{"a control over IPMI", ipmi, "/ipmi/control/hardReset"},
	} {
		t.Run(c.name, func(t *testing.T) {
			guarded := with("hardware.yaml", power, cycle)
			p, err := platform.Load(tree(map[string]string{"hardware.yaml": guarded, bmcSet: c.set}), b1)
			if err != nil {
				t.Fatalf("with a guard on the cycle: %v", err)
			}
			acts := p.Sets["bmc"].Capabilities
			switch {
			case acts.Reset != nil:
				if got := acts.Reset.Acts["PowerCycle"]; got != platform.ActDCCycleOrSkip {
					t.Errorf("read %q", got)
				}
			case acts.MachineActs != nil:
				if got := acts.MachineActs.Acts[1].Act; got != platform.ActDCCycleOrSkip {
					t.Errorf("read %q", got)
				}
			default:
				if got := *p.Sets["bmc"].IPMI.Control.HardReset; got != platform.ActDCCycleOrSkip {
					t.Errorf("read %q", got)
				}
			}
			unwired := strings.Replace(guarded, "power: host, ", "", 1)
			for name, hw := range map[string]string{"a guard on a power-on alone": base["hardware.yaml"],
				"a controller that powers nothing": unwired} {
				_, err := platform.Load(tree(map[string]string{"hardware.yaml": hw, "topology.yaml": answering,
					bmcSet: c.set}), b1)
				if !errors.Is(err, platform.ErrReference) || !strings.HasSuffix(err.Error(), ": "+c.at+": "+noGuard) {
					t.Errorf("%s: Load = %v\nwant it refused at %s: %s", name, err, c.at, noGuard)
				}
			}
		})
	}
}

// An entry waits for a reset that the controller was asked for and carried out, or skipped, where one can come.
func TestResetTriggers(t *testing.T) {
	const noGuard = "a skipped cycle, where no guard is on the dc-cycle of a computer that the controller powers"
	const noPower = "a reset of a computer that the controller does not power"
	guarded := with("hardware.yaml", `{power-on: "mirror(node.power) == main"}`, `{dc-cycle: "mirror(psu1.health) == ok"}`)
	unwired := strings.Replace(base["hardware.yaml"], "power: host, ", "", 1)
	for _, c := range []struct {
		name, hw, event, why string
		kind                 error
	}{
		{"a host reset", base["hardware.yaml"], "host-reset", "", nil},
		{"a DC cycle", base["hardware.yaml"], "dc-cycle", "", nil},
		{"a skipped DC cycle", guarded, "dc-cycle-skipped", "", nil},
		{"the controller's own reset, of one that powers nothing", unwired, "controller-reset", "", nil},
		{"a skipped DC cycle that nothing guards", base["hardware.yaml"], "dc-cycle-skipped", noGuard, platform.ErrReference},
		{"a host reset of no computer", unwired, "host-reset", noPower, platform.ErrReference},
		{"a DC cycle of no computer", unwired, "dc-cycle", noPower, platform.ErrReference},
		{"an AC cycle, which the controller goes down with", base["hardware.yaml"], "ac-cycle",
			"none of controller-reset, log-cleared, host-reset, dc-cycle, dc-cycle-skipped", platform.ErrMalformed},
	} {
		t.Run(c.name, func(t *testing.T) {
			set := bmcWith(logOf(entryWith("{event: controller-reset}", "{event: log-cleared}, {event: "+c.event+"}"), ""))
			p, err := platform.Load(tree(map[string]string{"hardware.yaml": c.hw, "topology.yaml": answering, bmcSet: set}), b1)
			if c.kind == nil {
				if err != nil || p.Sets["bmc"].Capabilities.EventLog.Logs["sel"].Entries["e"].On[1].Event != c.event {
					t.Fatalf("Load = %v, want the event read", err)
				}
				return
			}
			at := ": /capabilities/event-log/logs/sel/entries/e/on/1/event: "
			if !errors.Is(err, c.kind) || !strings.HasSuffix(err.Error(), at+c.why) {
				t.Errorf("Load = %v\nwant %v%s%s", err, c.kind, at, c.why)
			}
		})
	}
}
