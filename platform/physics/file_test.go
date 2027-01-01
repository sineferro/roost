// SPDX-License-Identifier: BSD-3-Clause

package physics_test

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

// box is a device that is no machine: two cords, of which the second has two supplies, and a fan in one.
const box = `apiVersion: roost/v1
kind: Device
from: invented
after: https://example.com/sheet
air:
  inletLimit: 25
  streams: {main: {full: 6, past: [fan1, board]}}
movers: {fan1: {turning: 15, in: psu2}}
parts:
  board: {idle: 25, busy: 50, stores: 200, passes: 7, limit: 85}
supplies:
  psu1: {rated: 1000, loss: [0, 0, 0]}
  psu2: {cord: 2, rated: 1000, loss: [0, 0, 0]}
  psu3: {cord: 2, rated: 2000, loss: [0, 0, 0]}
`

func readDevice(t *testing.T, text string) (*physics.Device, error) {
	t.Helper()
	return physics.ReadDevice([]byte(text), nil)
}

func TestReadDevice(t *testing.T) {
	d, err := readDevice(t, box)
	testkit.Must(t, err)
	if !d.Silent || d.From != "invented" || d.After != "https://example.com/sheet" || d.Movers[0].In != "psu2" {
		t.Errorf("it is %+v", d)
	}
	if l := d.Parts[0].Limit; l == nil || *l != 85 {
		t.Errorf("the limit of its part is %v", l)
	}
	if l := d.Air.InletLimit; l == nil || *l != 25 {
		t.Errorf("that of its inlet is %v", l)
	}
	// The cords are its feeds, and share by what their supplies can give.
	if len(d.Feeds) != 2 || d.Feeds[0].Name != "1" || d.Feeds[1].Name != "2" || d.Feeds[0].Share != 0.25 ||
		d.Feeds[1].Share != 0.75 || d.Supplies[0].Feed != 0 || d.Supplies[1].Feed != 1 || d.Supplies[2].Feed != 1 {
		t.Errorf("its feeds are %+v, its supplies %+v", d.Feeds, d.Supplies)
	}
	if !slices.Equal(d.Notices, []string{": every number is invented"}) {
		t.Errorf("it says %q", d.Notices)
	}

	without := strings.NewReplacer("  inletLimit: 25\n", "", ", limit: 85", "").Replace(box)
	d, err = readDevice(t, without)
	testkit.Must(t, err)
	if d.Air.InletLimit != nil || d.Parts[0].Limit != nil {
		t.Errorf("limits that it leaves out are %v and %v", d.Air.InletLimit, d.Parts[0].Limit)
	}

	stated := change{old: "after: https://example.com/sheet", now: `feeds: {"1": {share: 0.5}, "2": {share: 0.5}}`}.in(t, box)
	d, err = readDevice(t, stated)
	testkit.Must(t, err)
	if d.Feeds[0].Share != 0.5 {
		t.Errorf("stated shares are %+v", d.Feeds)
	}
	d, err = readDevice(t, "{apiVersion: roost/v1, kind: Device, from: invented, parts: {board: {idle: 1}}}")
	testkit.Must(t, err)
	if !reflect.DeepEqual(d.Feeds, []physics.Feed{{Source: physics.Source{From: "invented", Filled: []string{"share"}}, Share: 1,
		Tells: map[string]string{}}}) {
		t.Errorf("one without supplies draws from %+v", d.Feeds)
	}
}

const none = "a signal, which a device has none of"

var deviceRefusals = []change{
	{"another kind", "kind: Device", "kind: Rack", "line 2: /kind: not Device, which is read here"},
	{"no source", "from: invented\n", "", "/from: " + layoutfile.NoFrom},
	{"a key of none", "from: invented", "from: invented\nunits: 1", "units"},
	{"nothing", "limit: 85", "limit: null", "limit"},
	{"a load", "busy: 50,", "busy: 50, load: board.load,", "/parts/board/load: " + none},
	{"an inlet", "  inletLimit: 25", "  inlet: board.inlet", "/air/inlet: " + none},
	{"what is told", "turning: 15,", "turning: 15, tells: {power: fan.power},", "/movers/fan1/tells/power: " + none},
	{"a region", "idle: 25,", "idle: 25, while: host.power,", "/parts/board/while: a region"},
	{"a name that is none", "  board: {idle", "  \"a b\": {idle", "/parts/a b: not a name"},
	{"no way through", "past: [fan1, board]", "walls: 1", "/air/streams/main/past: left out, and a device has no layout"},
	{"a cord of none", "cord: 2, rated: 2000", "cord: 0, rated: 2000", "/supplies/psu3/cord: not from 1 to 3"},
	{"more cords than supplies", "cord: 2, rated: 2000", "cord: 4, rated: 2000", "/supplies/psu3/cord: not from 1 to 3"},
	{"a cord left over", "psu2: {cord: 2", "psu2: {cord: 3",
		"/supplies/psu2/cord: a cord above one that no supply is on"},
	{"a limit past all", "limit: 85", "limit: 1001", "/parts/board/limit: not from -1000 to 1000"},
	{"an inlet past all", "inletLimit: 25", "inletLimit: -1001", "/air/inletLimit: not from -1000 to 1000"},
}

func TestReadDeviceRefuses(t *testing.T) {
	for _, c := range deviceRefusals {
		t.Run(c.name, func(t *testing.T) {
			text := c.in(t, box)
			if c.name == "a cord left over" {
				text = strings.Replace(text, "cord: 2, rated: 2000", "rated: 2000", 1)
			}
			d, err := readDevice(t, text)
			if d != nil || err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("refused as %v, want %q", err, c.says)
			}
			if !slices.ContainsFunc([]error{physics.ErrInvalid, physics.ErrReference, yamlfile.ErrKind, yamlfile.ErrUnknownField},
				func(word error) bool { return errors.Is(err, word) }) {
				t.Errorf("refused with no word for it: %v", err)
			}
		})
	}
}

// The devices of the test roost are what they say.
func TestExampleDevices(t *testing.T) {
	for name, want := range map[string]struct{ parts, movers, feeds int }{"node": {6, 4, 2}, "tray": {5, 0, 2}} {
		data, err := os.ReadFile("../../testing/roost/devices/" + name + ".yaml")
		testkit.Must(t, err)
		d, err := physics.ReadDevice(data, nil)
		testkit.Must(t, err)
		if len(d.Parts) != want.parts || len(d.Movers) != want.movers || len(d.Feeds) != want.feeds {
			t.Errorf("%s has %d parts, %d movers and %d feeds", name, len(d.Parts), len(d.Movers), len(d.Feeds))
		}
	}
}
