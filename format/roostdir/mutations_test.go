// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"testing"

	"github.com/sineferro/roost/testing/machines"
)

// Every slip of a hand in a file of a roost is refused by the file, the line, the place in it and what is wrong there.
func TestRefusedByPlace(t *testing.T) {
	t.Parallel()
	const machine, tool, family = "machines/relay.yaml", "tools/probe.yaml", "families/relayed.yaml"
	const hardware, topology = "platforms/relay/hardware.yaml", "platforms/relay/topology.yaml"
	const set, scenario = "platforms/counted/controllers/bmc/L1.yaml", "scenarios/boot-override.yaml"
	const hw = "roost: platforms/relay: platform: hardware.yaml is not valid platform data: "
	const ctl = "roost: platforms/counted: platform: controllers/bmc/L1.yaml is not valid platform data: "
	const psu1 = "psu1: {regions: [power], parentEvents: "
	for name, c := range map[string]struct {
		change machines.Change
		want   string
	}{
		"a misspelt key of a machine": {machines.Replace(machine, "platformId:", "platfromId:"),
			"roost: machines/relay.yaml has an unknown field: line 11: /platfromId: the keys here are answers, apiVersion, " +
				"errorCodes, errors, failures, family, hostOff, identity, kind, platform, platformId, resources, styles, " +
				"switches; a later release may read more"},
		"a misspelt key of a tool": {machines.Replace(tool, "output:", "ouput:"),
			"roost: tools/probe.yaml has an unknown field: line 13: /ouput: the keys here are apiVersion, build, kind, " +
				"output, prebuilt, run; a later release may read more"},
		"a misspelt key of a family": {machines.Replace(family, "unreadNull:", "unraedNull:"),
			"profile: family relayed.yaml has an unknown field: line 24: /defaults/bodies/unraedNull: the keys here are " +
				"etag, invalid, numbers, report, unreadNull; a later release may read more"},
		"a misspelt key of a hardware": {machines.Replace(hardware, "computers:", "computer:"),
			hw + "line 6: /computer: has an unknown field: the keys here are alarms, apiVersion, components, computers, " +
				"counters, " +
				"enclosure, faults, firmwareRules, hosts, kind, limits, links, physics, power, signals, sku, " +
				"statechart, thresholds, wiring; a later release may read more"},
		"a misspelt key of a scenario's step": {machines.Replace(scenario, "BootOptions\", expect", "BootOptions\", expct"),
			"roost: scenarios/boot-override.yaml has an unknown field: line 15: /steps/0/session/requests/0/expct: the keys " +
				"here are body, each, expect, match, method, path, save; a later release may read more"},
		"bad indentation": {machines.Replace(topology, "  satellite:", "   satellite:"),
			"roost: platforms/relay: platform: topology.yaml is not valid platform data: line 5: is not YAML: did not find " +
				"expected key"},
		"a number for a list": {machines.Replace(machine, "switches: [early]", "switches: 7"),
			"roost: machines/relay.yaml has a value of the wrong type: line 13: /switches: a number, where a list is read"},
		"a huge number": {machines.Replace(machine, "status: 503", "status: 99999999999999999999"),
			"roost: machines/relay.yaml has a value of the wrong type: line 59: /hostOff/status: a number past what this " +
				"key takes"},
		"an event log of no capacity": {machines.Replace(set, "capacity: 6", "capacity: 0"),
			ctl + "line 11: /capabilities/event-log/logs/events/capacity: outside 1 to 4096"},
		"a sensor number past a byte": {machines.Replace(set, "sensorNumber: 0x41", "sensorNumber: 300"),
			ctl + "line 30: /capabilities/event-log/logs/events/entries/power-off/event/sensorNumber: outside 0 to 255"},
		"a null among a machine's switches": {machines.Replace(machine, "switches: [early]", "switches: [~, early]"),
			"roost: machines/relay.yaml is not a valid machine: line 13: /switches/0: a null, which would read as left out"},
		"a null among a machine's resources": {machines.Replace(machine, "\nresources:\n", "\nresources:\n  - ~\n"),
			"roost: machines/relay.yaml is not a valid machine: line 66: /resources/0: a null, which would read as left out"},
		"a null among a scenario's steps": {machines.Replace(scenario, "\nsteps:\n", "\nsteps:\n  - ~\n"),
			"roost: scenarios/boot-override.yaml is not a valid scenario: line 12: /steps/0: a null, which would read as " +
				"left out"},
		"a null among a topology's levels": {machines.Replace(topology, "[oob], levels: [L1]", "[oob], levels: [~, L1]"),
			"roost: platforms/relay: platform: topology.yaml is not valid platform data: line 4: /controllers/bmc/levels/0: " +
				"a null, which would read as left out"},
		"a null signal": {machines.Replace(hardware, `{from: "noise(41.0, 1.5)", kind: temperature}`, "~"),
			hw + "line 25: /signals/accel1.temp0: a null, which would read as left out"},
		"a parent event's action": {machines.Replace(hardware, psu1+"{ac-loss: propagate", psu1+"{ac-loss: propagte"),
			hw + "line 47: /statechart/psu1/parentEvents/ac-loss: none of propagate, ac-loss, ac-restore, standby, " +
				"power-on, power-off, perst, host-reset, dc-cycle, ac-cycle, controller-reset, reseat"},
		"a parent event": {machines.Replace(hardware, psu1+"{ac-loss", psu1+"{ac-los"),
			hw + "line 47: /statechart/psu1/parentEvents/ac-los: none of ac-loss, ac-restore, standby, power-on, power-off, " +
				"perst, host-reset, dc-cycle, ac-cycle, controller-reset, reseat"},
		"a reset that realises firmware": {machines.Replace(hardware, "bmc.image: {realisedBy: controller-reset}",
			"bmc.image: {realisedBy: controler-reset}"),
			hw + "line 37: /firmwareRules/bmc.image/realisedBy: none of none, host-reset, dc-cycle, ac-cycle, controller-reset"},
		"a function no signal has": {machines.Replace(hardware, `"noise(41.0, 1.5)"`, `"thermal(41.0, 1.5)"`),
			hw + "line 25: /signals/accel1.temp0/from: an unknown function"},
		"an exponent in a call": {machines.Replace(hardware, `"noise(41.0, 1.5)"`, `"noise(4.1e1, 1.5)"`),
			hw + "line 25: /signals/accel1.temp0/from: a number in exponent form is a whole definition, within its bounds, " +
				"that no signal reads"},
		"a term after a counter": {machines.Replace(hardware, `"counter(4096)"`, `"counter(4096) + 1"`),
			hw + "line 31: /signals/chassis.rxbytes0/from: text after the expression"},
		"a region of a chart": {machines.Replace(hardware, "[power, boot-progress]", "[power, boot]"),
			hw + "line 43: /statechart/host/regions/1: none of power, boot-progress, firmware-activation"},
		"a region given twice": {machines.Replace(hardware, "[power, boot-progress]", "[power, boot-progress, power]"),
			hw + "line 43: /statechart/host/regions/2: given twice"},
		"a constraint's condition": {machines.Replace(hardware, "has(accel1)", "has accel1"),
			hw + "line 23: /power/constraints/psu-min/when: a condition of another form than has, of a component"},
		"a constraint's requirement": {machines.Replace(hardware, "healthy) >= 1", "healthy) > 0"),
			hw + "line 23: /power/constraints/psu-min/require: a requirement of another form than a count of the healthy " +
				"of a kind, at least a number of up to 9 digits"},
		"a guard's word": {machines.Replace(hardware, "mirror(psu1.power) == on", "mirror(psu1.power) == On"),
			hw + "line 46: /statechart/host/guards/power-on: none of off, powering-on, on, powering-off"},
		"a wiring pattern of nothing": {machines.Replace(hardware, `"fan*.*"`, `"fam*.*"`),
			"roost: platforms/relay: platform: hardware.yaml names something that does not exist: line 33: " +
				"/wiring/bmc/sensors/3: a wiring pattern that matches no component"},
		"a sensor of a part that is not there": {machines.Replace(set, `"c:card1", states`, `"c:card7", states`),
			"roost: platforms/counted: platform: controllers/bmc/L1.yaml names something that does not exist: line 57: " +
				"/ipmi/sdr/2/reading/source: a part that the hardware does not have"},
		"a FRU device on such a part": {machines.Replace(set, "  fru:\n    - id: 0\n",
			"  fru:\n    - id: 0\n      part: card7\n"),
			"roost: platforms/counted: platform: controllers/bmc/L1.yaml names something that does not exist: line 79: " +
				"/ipmi/fru/0/part: a part that the hardware does not have"},
		"an OEM command's act": {machines.Replace("families/host.yaml", "    solNotices:",
			"    oem:\n      value: [{netFn: 0x2e, group: 0x0a0b0c, command: 2, level: operator, act: host-rest}]\n"+
				"      from: manual\n    solNotices:"),
			"roost: families/host.yaml has an OEM command of an act that no reset does: /defaults/ipmi/oem/value/0/act: none " +
				"of on, off, shutdown, restart, nmi, button, host-reset, dc-cycle, ac-cycle, dc-cycle-forced, dc-cycle-or-skip"},
		"an OEM command's act of an image": {machines.Replace("families/levels.yaml", "    version: L2\n    profile:\n",
			"    version: L2\n    profile:\n      ipmi: {oem: {value: [{netFn: 0x2e, group: 0x0a0b0c, command: 2, "+
				"level: operator, act: reseat}], from: manual}}\n"),
			"roost: families/levels.yaml has an OEM command of an act that no reset does: " +
				"/images/1/profile/ipmi/oem/value/0/act: none of on, off, shutdown, restart, nmi, button, host-reset, " +
				"dc-cycle, ac-cycle, dc-cycle-forced, dc-cycle-or-skip"},
		"an ETag of more digits than there are": {machines.Replace(machine, "digits: 16", "digits: 1600"),
			"roost: machines/relay.yaml is not a valid machine: line 18: /styles/bmc/etag/digits: a number of digits " +
				"outside 1 to 64"},
		"such an ETag of a family": {machines.Replace(family, "{digits: 16}", "{digits: 1600}"),
			"profile: family relayed.yaml is not a valid family: line 25: /defaults/bodies/etag/value/digits: a tag of over " +
				"64 digits, or of fewer than none"},
		"a set that no bundle selects": {machines.Write("platforms/relay/controllers/bmc/L7.yaml", "garbage\n"),
			"roost: platforms/relay: platform: controllers/bmc/L7.yaml is not valid platform data: line 1: has a value of " +
				"the wrong type: a text, where a mapping of keys to values is read"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := checks(machines.Crafted(t, c.change)); err == nil || err.Error() != c.want {
				t.Errorf("Checked = %v\nwant %s", err, c.want)
			}
		})
	}
}
