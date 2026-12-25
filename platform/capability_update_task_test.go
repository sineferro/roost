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
