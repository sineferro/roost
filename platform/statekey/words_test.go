// SPDX-License-Identifier: BSD-3-Clause

package statekey_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform/statekey"
)

// surface is each word of the machine's own vocabulary as the Redfish surface spells it, written here apart from
// the table it checks.
var surface = map[string]map[string]string{
	statekey.PowerRegion:  {"off": "Off", "powering-on": "PoweringOn", "on": "On", "powering-off": "PoweringOff"},
	statekey.BootEnabled:  {"once": "Once", "continuous": "Continuous", "disabled": "Disabled"},
	statekey.BootProgress: {"none": "None"},
	statekey.HealthRegion: {"ok": "OK", "warning": "Warning", "critical": "Critical"},
	statekey.KeptHealth:   {"ok": "OK", "warning": "Warning", "critical": "Critical"},
}

func TestWordTable(t *testing.T) {
	t.Run("the table holds every word of the machine's lists, each spelt otherwise on the surface", func(t *testing.T) {
		for region, words := range map[string][]string{statekey.PowerRegion: statekey.PowerStates,
			statekey.BootEnabled: statekey.Enablements, statekey.BootProgress: {statekey.BootNone},
			statekey.HealthRegion: statekey.Healths, statekey.KeptHealth: statekey.Healths} {
			if len(surface[region]) != len(words) {
				t.Errorf("%s: %d words in the machine's list, %d spelt here", region, len(words), len(surface[region]))
			}
			for _, w := range words {
				k := statekey.Region("host", region)
				got := statekey.Rendered(k, w)
				if got != surface[region][w] || got == w {
					t.Errorf("Rendered(%s, %q) = %q, want %q", k, w, got, surface[region][w])
				}
				if back, err := statekey.MachineWord(k, got); err != nil || back != w {
					t.Errorf("MachineWord(%s, %q) = %q, %v; want %q", k, got, back, err, w)
				}
				if err := statekey.Own(k, w); err != nil {
					t.Errorf("Own(%s, %q) = %v, want the machine's word taken", k, w, err)
				}
			}
		}
	})
	t.Run("a component's power is mapped as a computer's is, and the node's is not", func(t *testing.T) {
		psu := statekey.Region("psu1", statekey.PowerRegion)
		if got := statekey.Rendered(psu, statekey.PowerOn); got != "On" {
			t.Errorf("a component's power renders %q, want On", got)
		}
		node := statekey.Region(statekey.Unit, statekey.PowerRegion)
		for _, w := range statekey.UnitStates {
			if got := statekey.Rendered(node, w); got != w {
				t.Errorf("the node's %q renders %q, want it unmapped", w, got)
			}
			if got, err := statekey.MachineWord(node, w); err != nil || got != w {
				t.Errorf("the node's %q is held %q, %v; want it unmapped", w, got, err)
			}
		}
	})
	t.Run("a word of a key the table does not map is unchanged both ways", func(t *testing.T) {
		for _, k := range []statekey.Key{statekey.Region("host", statekey.BootTarget), statekey.Region("host", statekey.BootMode),
			statekey.Setting("host", "Power"), statekey.Quantity("psu1.out"), "k"} {
			for _, w := range []string{"None", "none", "On", "on", "Paused", ""} {
				got, err := statekey.MachineWord(k, w)
				if statekey.Rendered(k, w) != w || got != w || err != nil || statekey.Own(k, w) != nil {
					t.Errorf("%s %q is changed or refused", k, w)
				}
			}
		}
	})
	t.Run("a boot progress that is neither none nor its form passes through", func(t *testing.T) {
		k := statekey.Region("host", statekey.BootProgress)
		const w = "SystemHardwareInitializationComplete"
		if got, err := statekey.MachineWord(k, w); err != nil || got != w || statekey.Rendered(k, w) != w {
			t.Errorf("%q is changed: held %q, %v", w, got, err)
		}
	})
}

func TestWordsRefused(t *testing.T) {
	const canary = "zq9canary"
	t.Run("a raw machine word arriving as a captured literal is refused", func(t *testing.T) {
		for region, words := range surface {
			for w := range words {
				k := statekey.Region("host", region)
				if got, err := statekey.MachineWord(k, w); !errors.Is(err, statekey.ErrWord) || got != "" {
					t.Errorf("MachineWord(%s, %q) = %q, %v; want ErrWord", k, w, got, err)
				}
			}
		}
	})
	t.Run("a captured word with no machine word is refused, quoting none of it", func(t *testing.T) {
		for _, k := range []statekey.Key{statekey.Region("host", statekey.PowerRegion),
			statekey.Region("psu1", statekey.PowerRegion), statekey.Region("host", statekey.BootEnabled)} {
			for _, w := range []string{"Paused", canary, "", "ON", "on "} {
				_, err := statekey.MachineWord(k, w)
				if !errors.Is(err, statekey.ErrWord) || strings.Contains(err.Error(), canary) {
					t.Errorf("MachineWord(%s, %q) = %v, want ErrWord quoting nothing", k, w, err)
				}
			}
		}
	})
	t.Run("the Redfish form of a machine word offered on the machine's side is refused", func(t *testing.T) {
		for region, words := range surface {
			for _, form := range words {
				k := statekey.Region("host", region)
				if err := statekey.Own(k, form); !errors.Is(err, statekey.ErrWord) {
					t.Errorf("Own(%s, %q) = %v, want ErrWord", k, form, err)
				}
			}
		}
	})
}

func FuzzWords(f *testing.F) {
	for _, w := range []string{"", "On", "on", "Once", "once", "None", "none", "PoweringOff", "powering-off", "x"} {
		f.Add(w)
	}
	keys := []statekey.Key{statekey.Region("host", statekey.PowerRegion), statekey.Region("host", statekey.BootEnabled),
		statekey.Region("host", statekey.BootProgress), statekey.UnitPower, statekey.Region("host", statekey.BootTarget)}
	f.Fuzz(func(t *testing.T, w string) {
		for _, k := range keys {
			held, err := statekey.MachineWord(k, w)
			if err != nil {
				if held != "" || !errors.Is(err, statekey.ErrWord) {
					t.Fatalf("%s %q: refused with %q, %v", k, w, held, err)
				}
				continue
			}
			if statekey.Rendered(k, held) != w && statekey.Own(k, held) == nil {
				t.Fatalf("%s %q held %q rendered %q", k, w, held, statekey.Rendered(k, held))
			}
		}
	})
}
