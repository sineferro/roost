// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/platform"
)

// installing is the base hardware with keys of its host and the rule of its BIOS, the part an image installs there.
func installing(host, rule string) string {
	return strings.Replace(choosing("{}", host), "bios.fw: {realisedBy: host-reset}", "bios.fw: "+rule, 1)
}

func TestHostInstall(t *testing.T) {
	const kept, lost = "{realisedBy: none}", "{realisedBy: none, interrupted: recovery, recovery: none}"
	const whole = "install: {part: bios, state: Installing, for: 5m}"
	const time = "not over zero and at most an hour"
	const state = "/state: the state of a boot that has not begun, or one that the computer's boot has"
	for _, c := range []struct {
		name, host, rule, at string
		kind                 error
	}{
		{"one that leaves what was there", whole, kept, "", nil},
		{"one that leaves nothing to boot", "noBoot: NoOS, " + whole, lost, "", nil},
		{"the longest", "install: {part: bios, state: Installing, for: 1h}", kept, "", nil},
		{"one that leaves nothing to boot, of a host that shows no such state", whole, lost,
			"/part: a part that an install cut short leaves unable to boot, of a host with no noBoot", platform.ErrMalformed},
		{"one that leaves the part dark, of a host that shows no such state", whole, "{realisedBy: none, interrupted: dark}",
			"/part: a part that an install cut short leaves unable to boot, of a host with no noBoot", platform.ErrMalformed},
		{"no part", "install: {state: Installing, for: 5m}", kept, "/part: no part with firmware", platform.ErrReference},
		{"a part with no firmware", "install: {part: baseboard, state: Installing, for: 5m}", kept,
			"/part: no part with firmware", platform.ErrReference},
		{"a part that is none", "install: {part: other, state: Installing, for: 5m}", kept, "/part: no part with firmware",
			platform.ErrReference},
		{"a part that the computer's controller does not flash", "install: {part: gpu1, state: Installing, for: 5m}", kept,
			"/part: a part that no controller which powers the computer flashes", platform.ErrReference},
		{"no state", "complete: Up, noBoot: NoOS, install: {part: bios, for: 5m}", kept, state, platform.ErrMalformed},
		{"the state of a boot not begun", "install: {part: bios, state: none, for: 5m}", kept, state, platform.ErrMalformed},
		{"Redfish's word for a boot not begun", "install: {part: bios, state: None, for: 5m}", kept, state,
			platform.ErrMalformed},
		{"a state of its POST", "post: [{state: Installing, for: 1s}], " + whole, kept, state, platform.ErrMalformed},
		{"the state that completes its boot", "complete: Installing, " + whole, kept, state, platform.ErrMalformed},
		{"the state of nothing to boot", "noBoot: Installing, " + whole, kept, state, platform.ErrMalformed},
		{"no time", "install: {part: bios, state: Installing}", kept, "/for: " + time, platform.ErrMalformed},
		{"a time below zero", "install: {part: bios, state: Installing, for: -1s}", kept, "/for: " + time,
			platform.ErrMalformed},
		{"a time past the longest", "install: {part: bios, state: Installing, for: 60m1s}", kept, "/for: " + time,
			platform.ErrMalformed},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := platform.Load(tree(map[string]string{"hardware.yaml": installing("{"+c.host+"}", c.rule)}), b1)
			if !errors.Is(err, c.kind) || err != nil && !strings.HasSuffix(err.Error(), ": /hosts/host/install"+c.at) {
				t.Errorf("Load = %v, want %v at %q", err, c.kind, c.at)
			}
		})
	}
	t.Run("it is read as written", func(t *testing.T) {
		p := load(t, tree(map[string]string{"hardware.yaml": installing("{"+whole+"}", kept)}), b1)
		want := platform.HostInstall{Part: "bios", State: "Installing", For: 5 * 60e9}
		if got := p.Hardware.Hosts["host"].Install; got == nil || *got != want {
			t.Errorf("read %+v, want %+v", got, want)
		}
	})
	t.Run("a computer that shows no boot progress has none", func(t *testing.T) {
		hw := strings.Replace(installing("{"+whole+"}", kept), "regions: [power, boot-progress]", "regions: [power]", 1)
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": hw, "topology.yaml": answering}), b1)
		if !errors.Is(err, platform.ErrReference) || !strings.HasSuffix(err.Error(),
			"/hosts/host/install: an install of a computer whose chart has no boot-progress region") {
			t.Errorf("Load = %v, want it refused", err)
		}
	})
	t.Run("a chart's guard reads that a computer is being installed", func(t *testing.T) {
		for host, want := range map[string]error{"{" + whole + "}": nil, "{}": platform.ErrReference} {
			hw := strings.Replace(installing(host, kept), "mirror(node.power) == main", "mirror(host.halted) != install", 1)
			if _, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1); !errors.Is(err, want) {
				t.Errorf("of a host %s: Load = %v, want %v", host, err, want)
			}
		}
	})
}

// FuzzHostInstall holds what a hardware file says of an install to fixed words: whatever it says, the tree loads with the
// install in bounds, or is refused.
func FuzzHostInstall(f *testing.F) {
	f.Add("bios", "Installing", int64(5*time.Minute), "recovery", "NoOS")
	f.Add("gpu1", "none", int64(0), "dark", "")
	f.Add("a/b~", "NoOS", int64(-1), "fallback", "NoOS")
	f.Fuzz(func(t *testing.T, part, state string, long int64, interrupted, noBoot string) {
		text := func(v any) string {
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		rule := "{realisedBy: none, interrupted: " + text(interrupted) + "}"
		if interrupted == platform.Recovery {
			rule = "{realisedBy: none, interrupted: recovery, recovery: gone}"
		}
		loadedOrRefused(t, installing("{complete: Up, noBoot: "+text(noBoot)+", install: {part: "+text(part)+", state: "+
			text(state)+", for: "+time.Duration(long).String()+"}}", rule))
	})
}
