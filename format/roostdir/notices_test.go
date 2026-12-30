// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/testing/machines"
)

// What a roost may hold and is probably a mistake, as nothing takes it up or nothing has the name, is a notice, one line
// each, that says where it is and what is wrong with it.
func TestNotices(t *testing.T) {
	t.Parallel()
	const sets, set = "platforms/relay/controllers/bmc/", "apiVersion: roost/v1\nkind: ControllerSet\n"
	const counted, unnamed = "platforms/counted/controllers/bmc/L1.yaml", ": names nothing that the hardware has"
	const hardware = "platforms/counted/hardware.yaml"
	const kept = ": has a name kept for the part's identity, which is no signal's"
	const unread = ": no message of the Base registry, so no error is made of it"
	const boot, update = "scenarios/boot-override.yaml", "platforms/update/controllers/bmc/L1.yaml"
	const refusals = update + ": /capabilities/firmware-update/refusals/"
	guarded := machines.Replace(hardware, "regions: [power, boot-progress]\n",
		"regions: [power, boot-progress]\n    guards: {dc-cycle: \"mirror(card1.health) == ok\"}\n")
	awaited := machines.Replace(counted, `gone: true}`, `gone: true}, {event: dc-cycle-skipped}`)
	for name, c := range map[string]struct {
		changes []machines.Change
		want    []string
	}{
		"the module's own roost": {nil, nil},
		"a set of a level that no bundle selects": {
			[]machines.Change{machines.Replace("platforms/relay/topology.yaml", "exposed: [oob], levels: [L1]",
				"exposed: [oob], levels: [L1, L2]"), machines.Write(sets+"L2.yaml", set)},
			[]string{"platforms/relay/controllers/bmc/L2.yaml is selected by no bundle, so no node is ever at it"}},
		"a set that no bundle selects but a selected one takes its templates from": {
			[]machines.Change{machines.Replace("platforms/levels/topology.yaml", "[L1, L2]", "[L1, L2, L3]"),
				machines.Replace("platforms/levels/bundles/b2.yaml", "bmc: L2", "bmc: L3"),
				machines.Write("platforms/levels/controllers/bmc/L3.yaml", set+"templatesFrom: bmc/L2\n"+
					"key: {image: {line: ALPHA, channel: OEM, version: L1}}\n"+
					"capabilities: {reset: {acts: {\"On\": on, ForceOff: off, ForceRestart: restart}}}\n")}, nil},
		"what a scenario gives a machine that does not run it": {
			[]machines.Change{machines.Replace(boot, "  kept-target:", "  pair: {start: {bundle: b1}}\n  kept-target:")},
			[]string{boot + " gives /machines/pair, which does not run it, as it has not all of its needs and roles"}},
		"a set of a level that the topology does not list": {[]machines.Change{machines.Write(sets+"L7.yaml", set)}, []string{
			"platforms/relay/controllers/bmc/L7.yaml is of a level that the topology does not list, so no node is ever at it"}},
		"a scenario that no machine has the needs of": {
			[]machines.Change{machines.Replace(boot, "needs: [", "needs: [firmware-steps, desync, ")},
			[]string{boot + " is run by no machine of the roost, as none has all of its needs and roles"}},
		"a stated row and an event of a log for what the hardware does not have": {[]machines.Change{
			machines.Replace(counted, `gone: true}`, `gone: true}, {key: "f:card7.absent"}, {key: "card1.power"}`),
			machines.Replace(sets+"L1.yaml", "source: host.power", "source: nobody.power"),
			machines.Replace(sets+"L1.yaml", "q:chassis.inlet0", "q:chassis.inlet9")}, []string{
			counted + ": /capabilities/event-log/logs/events/entries/card-in/on/1/key" + unnamed,
			sets + "L1.yaml: /stated/0/source" + unnamed, sets + "L1.yaml: /stated/1/source" + unnamed}},
		"an entry for a skipped cycle, which no act of the set skips": {[]machines.Change{guarded,
			awaited}, []string{counted +
			": /capabilities/event-log/logs/events/entries/card-in/on/1/event: waits for a skipped cycle, and no act of the " +
			"set or its family skips one"}},
		"an entry for a skipped cycle, which a control over IPMI skips": {[]machines.Change{guarded,
			machines.Replace(counted, "  sel: {log: events", "  control: {cycle: dc-cycle-or-skip}\n  sel: {log: events"),
			awaited}, nil},
		"an entry for a skipped cycle, which an OEM command of the family skips": {[]machines.Change{guarded,
			machines.Replace("families/counted.yaml", "act: host-reset", "act: dc-cycle-or-skip"), awaited}, nil},
		"an entry for a skipped cycle, which a reset skips": {[]machines.Change{guarded,
			machines.Replace(counted, "ForceRestart: host-reset", "ForceRestart: host-reset, PowerCycle: dc-cycle-or-skip"),
			awaited}, nil},
		"an entry for a skipped cycle, which a machine act skips": {[]machines.Change{guarded,
			machines.Replace(counted, "  event-log:\n", "  machine-acts: {acts: [{path: \"{system}/Oem/V/Cycle\", method: "+
				"POST, act: dc-cycle-or-skip}]}\n  event-log:\n"),
			awaited}, nil},
		"a part's identity, by each name kept for it": {[]machines.Change{
			machines.Replace(counted, `Uptime", source: "q:chassis.uptime0"`, `Uptime", source: "q:chassis.part-number"`),
			machines.Replace(counted, `Errors", source: "q:card1.errors0"`, `Errors", source: "q:card1.uuid"`),
			machines.Replace(counted, `Retrains", source: "q:card1.retrains0"`, `Retrains", source: "q:card1.mac.NIC.1-1"`),
			machines.Replace(counted, `Lifetime", source: "q:card1.lifetime0"`, `Lifetime", source: "q:card1.guid.1"`),
			machines.Replace(counted, `Energy", source: "q:chassis.energy0"`, `Energy", source: "q:card1.guid"`)}, nil},
		"an identity of a part that the hardware lacks, or of a computer, and names close to those kept": {[]machines.Change{
			machines.Replace(counted, `Errors", source: "q:card1.errors0"`, `Errors", source: "q:card7.uuid"`),
			machines.Replace(counted, `Retrains", source: "q:card1.retrains0"`, `Retrains", source: "q:card1.mac"`),
			machines.Replace(counted, `Lifetime", source: "q:card1.lifetime0"`, `Lifetime", source: "q:card1.mac.P 1"`),
			machines.Replace(counted, `Uptime", source: "q:chassis.uptime0"`, `Uptime", source: "q:host.mac.1"`),
			machines.Replace(counted, `Energy", source: "q:chassis.energy0"`, `Energy", source: "q:chassis.guid."`)}, []string{
			counted + ": /stated/11/source" + unnamed, counted + ": /stated/12/source" + unnamed,
			counted + ": /stated/13/source" + unnamed, counted + ": /stated/14/source" + unnamed,
			counted + ": /stated/15/source" + unnamed}},
		"signals with a name kept for a part's identity": {[]machines.Change{machines.Replace(hardware,
			"  chassis.inlet0:", "  card1.serial: {from: 7}\n  card1.mac.1: {from: 8}\n  card1.mac: {from: 9}\n"+
				"  host.uuid: {from: 10}\n  chassis.inlet0:")}, []string{
			hardware + ": /signals/card1.mac.1" + kept, hardware + ": /signals/card1.serial" + kept}},
		"a part whose kind may be meant for a GPU": {[]machines.Change{
			machines.Replace("platforms/relay/hardware.yaml", "accel1: {kind: gpu,", "accel1: {kind: accelerator,"),
			machines.Replace("platforms/relay/hardware.yaml", "  gpu.fw:", "  accelerator.fw:"),
			machines.Replace("platforms/relay/bundles/b1.yaml", "gpu.fw:", "accelerator.fw:")}, []string{
			"platforms/relay/hardware.yaml: /components/accel1/kind: is accelerator, and no tool counts the part as a GPU, " +
				"whose kind is gpu"}},
		"a sensor of no signal, and one with its thresholds out of order": {[]machines.Change{
			machines.Replace(counted, "upperNonCritical: 90", "upperNonCritical: 110"),
			machines.Replace(counted, `reading: {source: "q:card1.temp0"`, `reading: {source: "q:card7.temp0"`)}, []string{
			counted + ": /ipmi/sdr/0/reading/source" + unnamed,
			counted + ": /ipmi/sdr/0/full/thresholds/upperNonCritical: is above upperCritical"}},
		"a set whose image its family has no row for": {
			[]machines.Change{machines.Replace(sets+"L1.yaml", "version: L1}", "version: L9}")},
			[]string{sets + "L1.yaml: /key/image: the family relayed has no row for it"}},
		"paths that no machine of the tree has": {[]machines.Change{
			machines.Replace("platforms/relay/divergences.yaml", "/redfish/v1/Systems/1", "/redfish/v1/System/1"),
			machines.Write("platforms/relay/placement.yaml", "apiVersion: roost/v1\nkind: Placement\nentries:\n"+
				"  slot: {type: integer, min: 1, max: 9, at: [\"/redfish/v1/Chassis/1#/Slot\", "+
				"\"/redfish/v1/Chasis/1#/Slot\"]}\n")},
			[]string{"platforms/relay/divergences.yaml: /entries/dv-1/path: a resource that no machine of the tree has",
				"platforms/relay/placement.yaml: /entries/slot/at/1: a resource that no machine of the tree has"}},
		"a version of no schema": {
			[]machines.Change{machines.Replace("machines/relay.yaml", "    build: ServiceRoot\n", "")},
			[]string{"machines/relay.yaml: /resources/0/version: a version with no build, which nothing writes"}},
		"messages that the registry does not have": {
			[]machines.Change{machines.Replace("machines/relay.yaml", "messageId: QueryNotSupported,",
				"messageId: QueryNotSuported,"),
				machines.Replace("machines/relay.yaml", "messageId: ResourceAtUriUnauthorized,", "messageId: Unauthorised,"),
				machines.Replace("machines/boot.yaml", "\nresources:\n", "\nfailures:\n  - {path: /redfish/v1/Gone, status: 404,"+
					" form: empty, error: {code: GeneralError, messageId: Gone}}\nresources:\n")}, []string{
				"machines/boot.yaml: /failures/0/error/messageId" + unread,
				"machines/relay.yaml: /answers/top/error/messageId" + unread,
				"machines/relay.yaml: /answers/unauthorized/error/messageId" + unread}},
		"an update's refusals with other arguments than their messages have places for": {
			[]machines.Change{machines.Replace(update, "messageId: PropertyValueNotInList}}\n",
				"messageId: PropertyValueNotInList, messageArgs: [a, b]}}\n"+
					"      bare: {now: {status: 409, form: redfish, messageId: ResourceInUse, messageArgs: [a]}}\n"+
					"      few: {now: {status: 404, form: redfish, messageId: ResourceNotFound, messageArgs: [a]}}\n"+
					"      many: {now: {status: 404, form: redfish, messageId: ResourceNotFound, messageArgs: [a, b, c]}}\n"+
					"      none: {now: {status: 404, form: redfish, messageId: ResourceNotFound}}\n"+
					"      unheard: {now: {status: 404, form: redfish, messageId: Unheard, messageArgs: [a]}}\n")}, []string{
				refusals + "bare/now/messageArgs: are 1, where the message has places for 0",
				refusals + "few/now/messageArgs: are 1, where the message has places for 2",
				refusals + "many/now/messageArgs: are 3, where the message has places for 2",
				refusals + "unheard/now/messageId" + unread}},
		"a machine's error with fewer arguments than its message has places for": {
			[]machines.Change{machines.Replace("machines/relay.yaml", `args: ["${path}", Unauthorized]`, `args: ["${path}"]`)},
			[]string{"machines/relay.yaml: /answers/unauthorized/error/args: are 1, where the message has places for 2"}},
		"messages of a family's answers that the registry does not have, each where it is written": {
			[]machines.Change{machines.Replace("families/levels.yaml", "defaults:\n", "defaults:\n  writes:\n    precondition: "+
				"{value: {status: 412, form: redfish, messageId: PreconditionFailled}, from: manual}\n"),
				machines.Replace("families/levels.yaml", "        notFound: {value: empty, from: manual}\n", "        notFound: "+
					"{value: empty, from: manual}\n        notAllowedMessageId: {value: NotAllowed, from: manual}\n")},
			[]string{"families/levels.yaml: /defaults/writes/precondition/value/messageId" + unread,
				"families/levels.yaml: /images/1/profile/errors/notAllowedMessageId/value" + unread}},
		"a sanitized capture that a set lists and the roost does not hold": {
			[]machines.Change{machines.Replace(sets+"L1.yaml", "captures: [{machine: relay, levels: {satellite: L1}}",
				"captures: [{machine: relay, levels: {satellite: L1}}, {sanitized: gone, unit: u1, levels: {satellite: L1}}, "+
					"{sanitized: too, unit: u2, levels: {satellite: L1}}")},
			[]string{sets + "L1.yaml lists what is not in captures/sanitized: /captures/1, /captures/2"}},
		"a collection's member that is no resource of the machine": {
			[]machines.Change{machines.Replace("machines/boot.yaml", "members: [/redfish/v1/Systems/1]",
				"members: [/redfish/v1/Systems/1, /redfish/v1/Gone]")},
			[]string{"machines/boot.yaml: /resources/4/collection/members/1: a member that the machine does not have"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ch, err := checked(t, machines.Crafted(t, c.changes...))
			if err != nil {
				t.Fatalf("Checked = %v, want the roost taken", err)
			}
			if got := ch.Notices(); !slices.Equal(got, c.want) {
				t.Errorf("Notices = %q, want %q", got, c.want)
			}
		})
	}
}
