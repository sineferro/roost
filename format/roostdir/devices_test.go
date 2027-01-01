// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/testing/testkit"
)

const (
	devFile  = "devices/d1.yaml"
	devBox   = placeHead + "Device\nparts: {board: {idle: 25}}\n"
	devWrong = placeHead + "Device\nparts: {board: {idle: 25, load: board.load}}\n"
)

func TestDevice(t *testing.T) {
	r, err := roostdir.Open(made(t, map[string]string{devFile: devBox, "devices/d2.yaml": devWrong}))
	testkit.Must(t, err)
	defer r.Close()
	if d, err := r.Device("d1"); err != nil || !d.Silent || d.Parts[0].Idle != 25 {
		t.Errorf("Device = %+v, %v", d, err)
	}
	const want = "roost: devices/d2.yaml is not valid physics: line 4: /parts/board/load: a signal, which a device has none of"
	if _, err := r.Device("d2"); err == nil || err.Error() != want {
		t.Errorf("Device = %v, want %q", err, want)
	}
	for _, name := range []string{"d3", "../devices/d1", ""} {
		if d, err := r.Device(name); d != nil || err == nil || !strings.Contains(err.Error(), "is missing") {
			t.Errorf("Device(%q) = %v, %v", name, d, err)
		}
	}
}

func TestCheckDevices(t *testing.T) {
	ch, err := checked(t, made(t, map[string]string{devFile: devBox, "devices/d2.yaml": strings.Replace(devBox, "from: invented",
		"from: published", 1) + "movers: {fan: {from: invented, turning: 1}}\n"}))
	testkit.Must(t, err)
	want := []string{"devices/d1.yaml: every number is invented", "devices/d2.yaml: has invented numbers: movers/fan"}
	if got := ch.Notices(); !slices.Equal(got, want) {
		t.Errorf("Notices = %q, want %q", got, want)
	}
	for name, files := range map[string]map[string]string{
		"a device that is refused": {devFile: devWrong},
		"an entry that is no file": {"devices/d1/d1.yaml": devBox},
		"a file of another name":   {"devices/d1.yml": devBox},
	} {
		if _, err := checked(t, made(t, files)); err == nil || !strings.Contains(err.Error(), "devices") {
			t.Errorf("%s: %v", name, err)
		}
	}
	t.Cleanup(roostdir.SetMaxDevices(1))
	if _, err := checked(t, made(t, map[string]string{devFile: devBox, "devices/d2.yaml": devBox})); err == nil ||
		!strings.Contains(err.Error(), "devices holds more entries than allowed") {
		t.Errorf("two devices where one is allowed: %v", err)
	}
}
