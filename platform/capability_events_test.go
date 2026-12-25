// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

// entry is a log entry of the model, appended on a key's change.
const entry = "{on: [{key: host.power}], entryType: Event, severity: OK, message: m}"

// logOf is an event log of one log holding entries, with over in its model.
func logOf(entries, over string) string {
	return "{event-log: {logs: {sel: {service: '{system}/Log', capacity: 8, full: wrap" + over + ", entries: " + entries +
		"}}}}"
}

// entryWith is entry with its fields edited from from to to.
func entryWith(from, to string) string { return "{e: " + strings.Replace(entry, from, to, 1) + "}" }

// entriesOf is n entries of the model.
func entriesOf(n int) string {
	vs := make([]string, n)
	for i := range vs {
		vs[i] = fmt.Sprintf("e%d: %s", i, entry)
	}
	return "{" + strings.Join(vs, ", ") + "}"
}

// logsOf is an event log of n logs.
func logsOf(n int) string {
	vs := make([]string, n)
	for i := range vs {
		vs[i] = fmt.Sprintf("l%d: {service: /redfish/v1/L%d, capacity: 1, full: stop, entries: {e: %s}}", i, i, entry)
	}
	return "{event-log: {logs: {" + strings.Join(vs, ", ") + "}}}"
}

// The parameters of the event logs and the event service load in their forms and at each bound, and are refused one
// past a bound, in a word the model does not take, or with a trigger that is neither a key nor an event.
func TestEventParameters(t *testing.T) {
	sel := "event: {generator: '0x20', sensorType: Fan, sensorNumber: 255, eventType: 111, direction: deassert, " +
		"data: 'A0FF00'}"
	for _, c := range []struct {
		name, caps string
		loads      bool
	}{
		{"a log of every field", logOf(entryWith("severity: OK", "severity: Warning, messageId: A.1.0.B, messageArgs: "+
			"[x], "+sel), ", firmwareClears: true, type: '#LogEntry.v1_9_0.LogEntry'"), true},
		{"an entry on an event, one on a key's value, one on its going, and one on none", logOf("{a: {on: [{event: "+
			"controller-reset}], entryType: SEL, severity: Critical, message: m}, b: {on: [{key: host.power, to: 'on'}], "+
			"entryType: Oem, severity: OK, message: m}, c: {on: [{key: 'f:board.absent', gone: true}], entryType: Event, "+
			"severity: OK, message: m}, d: {entryType: Event, severity: OK, message: m}}", ""), true},
		{"a log of capacity 4096", strings.Replace(logOf(entriesOf(1), ""), "capacity: 8", "capacity: 4096", 1), true},
		{"a log of capacity 4097", strings.Replace(logOf(entriesOf(1), ""), "capacity: 8", "capacity: 4097", 1), false},
		{"a log of capacity 0", strings.Replace(logOf(entriesOf(1), ""), "capacity: 8", "capacity: 0", 1), false},
		{"a log neither wrapping nor stopping", strings.Replace(logOf(entriesOf(1), ""), "full: wrap", "full: grow", 1),
			false},
		{"a log not at a path", strings.Replace(logOf(entriesOf(1), ""), "'{system}/Log'", "Log", 1), false},
		{"a log of an entry type not a type", logOf(entriesOf(1), ", type: LogEntry"), false},
		{"a log of whole members", logOf(entriesOf(1), ", members: whole"), true},
		{"a log of links", logOf(entriesOf(1), ", members: links"), true},
		{"a log of members of another form", logOf(entriesOf(1), ", members: names"), false},
		{"8 logs", logsOf(8), true},
		{"9 logs", logsOf(9), false},
		{"a log of a capacity in octal", strings.Replace(logOf(entriesOf(1), ""), "capacity: 8", "capacity: 010", 1), false},
		{"two logs at one service", strings.Replace(logsOf(2), "/redfish/v1/L1", "/redfish/v1/L0", 1), false},
		{"a log of no entries", logOf("{}", ""), false},
		{"a log of 64 entries", logOf(entriesOf(64), ""), true},
		{"a log of 65 entries", logOf(entriesOf(65), ""), false},
		{"an entry of 8 triggers", logOf(entryWith("[{key: host.power}]", "["+strings.Repeat("{key: k}, ", 7)+
			"{key: k}]"), ""), true},
		{"an entry of 9 triggers", logOf(entryWith("[{key: host.power}]", "["+strings.Repeat("{key: k}, ", 8)+
			"{key: k}]"), ""), false},
		{"an entry of 8 message args", logOf(entryWith("message: m", "message: m, messageArgs: "+listOf(8)), ""), true},
		{"an entry of 9 message args", logOf(entryWith("message: m", "message: m, messageArgs: "+listOf(9)), ""), false},
		{"an entry of another type", logOf(entryWith("Event", "Alert"), ""), false},
		{"an entry of another severity", logOf(entryWith("OK", "Fine"), ""), false},
		{"an entry of no message", logOf(entryWith("message: m", "message: ''"), ""), false},
		{"an entry of a message id not well formed", logOf(entryWith("message: m", "message: m, messageId: 'a b'"), ""),
			false},
		{"a trigger of a key and an event", logOf(entryWith("{key: host.power}", "{key: host.power, event: "+
			"controller-reset}"), ""), false},
		{"a trigger of an event no controller has", logOf(entryWith("{key: host.power}", "{event: power-on}"), ""), false},
		{"a trigger of neither", logOf(entryWith("{key: host.power}", "{}"), ""), false},
		{"a trigger of a value and its going", logOf(entryWith("{key: host.power}", "{key: host.power, to: 'on', "+
			"gone: true}"), ""), false},
		{"an event of a sensor number past a byte", logOf(entryWith("message: m", "message: m, "+
			strings.Replace(sel, "255", "256", 1)), ""), false},
		{"an event of another direction", logOf(entryWith("message: m", "message: m, "+
			strings.Replace(sel, "deassert", "sideways", 1)), ""), false},
		{"an event of data not one to three bytes in hex", logOf(entryWith("message: m", "message: m, "+
			strings.Replace(sel, "A0FF00", "A0FF0011", 1)), ""), false},
		{"an event service at its bounds", "{event-service: {subscriptions: 64, streams: 16, timeout: 5m}}", true},
		{"an event service of 65 subscriptions", "{event-service: {subscriptions: 65, streams: 1, timeout: 1s}}", false},
		{"an event service of no subscription", "{event-service: {subscriptions: 0, streams: 1, timeout: 1s}}", false},
		{"an event service of 17 streams", "{event-service: {subscriptions: 1, streams: 17, timeout: 1s}}", false},
		{"an event service of no stream", "{event-service: {subscriptions: 1, streams: 0, timeout: 1s}}", false},
		{"an event service of a timeout past 5m", "{event-service: {subscriptions: 1, streams: 1, timeout: 5m1s}}", false},
		{"an event service of no timeout", "{event-service: {subscriptions: 1, streams: 1}}", false},
		{"an event service at a path of its own", "{event-service: {service: '{manager}/Events', subscriptions: 1, " +
			"streams: 1, timeout: 1s}}", true},
		{"an event service not at a path", "{event-service: {service: Events, subscriptions: 1, streams: 1, timeout: 1s}}",
			false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith(c.caps)}), b1)
			if c.loads != (err == nil) {
				t.Fatalf("Load = %v; want it to load: %v", err, c.loads)
			}
			if err != nil && !errors.Is(err, platform.ErrMalformed) {
				t.Errorf("refused as %v, want malformed", err)
			}
			if c.loads && p.Sets["bmc"].Capabilities.On() == nil {
				t.Error("loaded with no capability named")
			}
		})
	}
}
