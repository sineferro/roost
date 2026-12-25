// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

// loadUpdate loads a tree whose BMC's set takes updates as params say, and gives the capability as read. It fails unless the
// tree loads exactly where loads says, a refusal being of a file malformed.
func loadUpdate(t *testing.T, params string, loads bool) *platform.FirmwareUpdate {
	t.Helper()
	p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{firmware-update: " + params + "}")}), b1)
	if loads != (err == nil) {
		t.Fatalf("Load = %v; want it to load: %v", err, loads)
	}
	if err != nil {
		if !errors.Is(err, platform.ErrMalformed) {
			t.Errorf("refused as %v, want malformed", err)
		}
		return nil
	}
	return p.Sets["bmc"].Capabilities.FirmwareUpdate
}

func TestFirmwareUpdateTaskCompletes(t *testing.T) {
	const phases = ", phases: {apply: {for: 1m}}}"
	for _, c := range []struct {
		name, params, want string
		loads              bool
	}{
		{"once the image is applied", "{task: {completes: applied}" + phases, "applied", true},
		{"once it is activated, as where nothing is stated", "{task: {completes: activated}" + phases, "activated", true},
		{"at another time", "{task: {completes: verified}" + phases, "", false},
		{"stated with no phases, where every update is done at once", "{task: {completes: applied}}", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if u := loadUpdate(t, c.params, c.loads); u != nil && u.Task.Completes != c.want {
				t.Errorf("read %q, want %q", u.Task.Completes, c.want)
			}
		})
	}
}

func TestFirmwareUpdateTaskMessages(t *testing.T) {
	const rest = ", phases: {verify: {messages: [V.1.0.Checked]}}, " +
		"refusals: {late: {task: {phase: verify, messages: [V.1.0.Bad]}}}}"
	with := func(messages string) string { return "{task: {messages: {" + messages + "}}" + rest }
	for _, c := range []struct {
		name, params string
		loads        bool
	}{
		{"a text with its arguments, of a phase's message", with("V.1.0.Checked: {message: 'Checked %1.', messageArgs: [a]}"),
			true},
		{"a text alone, of a refusal's message", with("V.1.0.Bad: {message: Bad.}"), true},
		{"arguments alone, of a text the capture's registry has", with("V.1.0.Bad: {messageArgs: [a, b]}"), true},
		{"the message a failed fetch ends in by itself", "{task: {messages: {Update.1.0.TransferFailed: {message: Lost.}}}, " +
			"fetch: {protocols: [HTTP]}}", true},
		{"a place that no argument fills", with("V.1.0.Bad: {message: 'Bad %2.', messageArgs: [a]}"), false},
		{"a message that no update shows", with("V.1.0.Other: {message: Other.}"), false},
		{"the message of a failed fetch, with none made", with("Update.1.0.TransferFailed: {message: Lost.}"), false},
		{"nothing of the message", with("V.1.0.Bad: {}"), false},
		{"an empty argument", with("V.1.0.Bad: {messageArgs: ['']}"), false},
		{"nine arguments", with("V.1.0.Bad: {messageArgs: [a, b, c, d, e, f, g, h, i]}"), false},
		{"a text past its bound", with("V.1.0.Bad: {message: " + strings.Repeat("x", 513) + "}"), false},
	} {
		t.Run(c.name, func(t *testing.T) { loadUpdate(t, c.params, c.loads) })
	}
	u := loadUpdate(t, with("V.1.0.Checked: {message: 'Checked %1.', messageArgs: [a]}"), true)
	if m := u.Task.Messages["V.1.0.Checked"]; m.Message != "Checked %1." || !slices.Equal(m.MessageArgs, []string{"a"}) {
		t.Errorf("read %+v, want the text and its argument as written", m)
	}
}

// What a task shows of its request, and its monitor, are stated only of a type whose version has the properties.
func TestFirmwareUpdateTaskProperties(t *testing.T) {
	const at = "monitors: /redfish/v1/TaskService/TaskMonitors"
	for _, c := range []struct {
		name, task string
		loads      bool
	}{
		{"the request shown, of the type where none is given", "payload: shown", true},
		{"the request hidden", "payload: hidden", true},
		{"the request in another word", "payload: omitted", false},
		{"the request, of the first version that has it", "payload: hidden, type: '#Task.v1_3_0.Task'", true},
		{"the request, of the version before", "payload: hidden, type: '#Task.v1_2_9.Task'", false},
		{"the request, of a version of two digits", "payload: shown, type: '#Task.v1_10_0.Task'", true},
		{"the request, of a later major version", "payload: shown, type: '#Task.v2_0_0.Task'", true},
		{"monitors, of the type where none is given", at, true},
		{"monitors, of the first version that has one", at + ", type: '#Task.v1_2_0.Task'", true},
		{"monitors, of the version before", at + ", type: '#Task.v1_1_9.Task'", false},
		{"monitors at no path", "monitors: TaskMonitors", false},
		{"monitors at a path of a slash too many", at + "/", false},
		{"monitors below the manager", "monitors: '{manager}/TaskMonitors'", false},
		{"monitors that are the tasks", "monitors: /redfish/v1/TaskService/Tasks", false},
		{"monitors below the tasks", "monitors: /redfish/v1/T/A, collection: /redfish/v1/T", false},
		{"monitors above the tasks", "monitors: /redfish/v1/T, collection: /redfish/v1/T/A", false},
		{"monitors beside tasks of a name that theirs begins with", "monitors: /redfish/v1/TA, collection: /redfish/v1/T", true},
		{"monitors each below its task", "monitors: '/redfish/v1/TaskService/Tasks/{id}/Monitor'", true},
		{"monitors each below its task, elsewhere", "monitors: '/redfish/v1/T/{id}/a/b', collection: /redfish/v1/T", true},
		{"monitors apart, with a name after the id", "monitors: '/redfish/v1/TaskService/TaskMonitors/{id}/Monitor'", true},
		{"monitors apart, with nothing after the id", "monitors: '/redfish/v1/TaskService/TaskMonitors/{id}'", true},
		{"monitors that are each the task", "monitors: '/redfish/v1/TaskService/Tasks/{id}'", false},
		{"monitors below what is no task", "monitors: '/redfish/v1/TaskService/Tasks/of/{id}'", false},
		{"monitors with an id above the tasks", "monitors: '/redfish/v1/TaskService/{id}/Monitor'", false},
		{"monitors with the id twice", "monitors: '/redfish/v1/M/{id}/{id}'", false},
		{"monitors with the id in a name", "monitors: '/redfish/v1/M/task{id}'", false},
		{"monitors with an id that is more than a name", "monitors: '/redfish/v1/M/{id}x'", false},
		{"monitors with a place for another thing", "monitors: '/redfish/v1/M/{task}'", false},
		{"monitors with an id and a slash too many", "monitors: '/redfish/v1/M/{id}/'", false},
		{"monitors with an id, of the version before", "monitors: '/redfish/v1/M/{id}', type: '#Task.v1_1_9.Task'", false},
	} {
		t.Run(c.name, func(t *testing.T) { loadUpdate(t, "{task: {"+c.task+"}}", c.loads) })
	}
}
