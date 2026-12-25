// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

func TestMachineActs(t *testing.T) {
	t.Run("a set states forms bounded, each once, of a reset act", func(t *testing.T) {
		const (
			action   = "{path: '{system}/Actions/Oem/V.Reset', pointer: /ResetType, value: Cycle, act: ac-cycle}"
			property = "{path: '{system}', pointer: /Oem/V/Mains, value: Cycle, act: ac-cycle}"
		)
		with := func(acts ...string) string { return "{machine-acts: {acts: [" + strings.Join(acts, ", ") + "]}}" }
		by := func(form, method string) string { return strings.TrimSuffix(form, "}") + ", method: " + method + "}" }
		many := func(n int) []string {
			var out []string
			for i := range n {
				out = append(out, strings.Replace(action, "Cycle", fmt.Sprint("C", i), 1))
			}
			return out
		}
		for _, c := range []struct {
			name, caps string
			loads      bool
		}{
			{"an action and a property write", with(action, property), true},
			{"two values of one action, each its act", with(action, strings.Replace(action, "Cycle, act: ac-cycle",
				"Off, act: off", 1)), true},
			{"a reset type doing an AC cycle", "{reset: {acts: {FullPowerCycle: ac-cycle}}}", true},
			{"an action taken by PATCH, and a resource by POST", with(by(action, "PATCH"),
				by(property, "POST")), true},
			{"one form by each method", with(action, by(action, "PATCH")), true},
			{"a method neither POST nor PATCH", with(by(action, "GET")), false},
			{"one form with its method stated and implied", with(action, by(action, "POST")),
				false},
			{"forms of no body, an action's and one taken by POST", with(
				"{path: '{system}/Actions/Oem/V.Force', act: dc-cycle-forced}",
				"{path: '{system}/Oem/V/Force', method: POST, act: dc-cycle-forced}"), true},
			{"a form of no body that a PATCH takes", with("{path: '{system}/Oem/V/Force', act: dc-cycle-forced}"), false},
			{"a pointer with no value", with("{path: '{system}/Actions/Oem/V.Force', pointer: /P, act: off}"), false},
			{"a value with no pointer", with("{path: '{system}/Actions/Oem/V.Force', value: C, act: off}"), false},
			{"no form", with(), false},
			{"one form given twice", with(action, strings.Replace(action, "ac-cycle", "dc-cycle", 1)), false},
			{"an act no reset does", with(strings.Replace(action, "ac-cycle", "reseat", 1)), false},
			{"a path that is no resource's", with(strings.Replace(action, "'{system}", "'/elsewhere", 1)), false},
			{"a pointer that is none", with(strings.Replace(action, "/ResetType", "ResetType", 1)), false},
			{"a pointer at an annotation", with(strings.Replace(action, "/ResetType", "/ResetType@Redfish.X", 1)), false},
			{"no value", with(strings.Replace(action, "value: Cycle", "value: ''", 1)), false},
			{"no act", with(strings.Replace(action, ", act: ac-cycle", "", 1)), false},
			{"past the bound of forms", with(many(65)...), false},
			{"at the bound of forms", with(many(64)...), true},
		} {
			t.Run(c.name, func(t *testing.T) {
				p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith(c.caps)}), b1)
				if c.loads != (err == nil) {
					t.Fatalf("Load = %v; want it to load: %v", err, c.loads)
				}
				if err != nil && !errors.Is(err, platform.ErrMalformed) {
					t.Errorf("refused as %v, want malformed", err)
				}
				if err == nil && strings.Contains(c.caps, "machine-acts") &&
					len(p.Sets["bmc"].Capabilities.MachineActs.Acts) != strings.Count(c.caps, "path:") {
					t.Errorf("read %+v, want every form", p.Sets["bmc"].Capabilities.MachineActs)
				}
			})
		}
	})
}

// A form that names its computer names the one its controller powers.
func TestMachineActComputer(t *testing.T) {
	for _, c := range []struct {
		name, computer string
		want           error
	}{
		{"the computer the controller powers", "host", nil},
		{"a computer the hardware lacks", "elsewhere", platform.ErrReference},
		{"a component", "bmc", platform.ErrReference},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := platform.Load(tree(map[string]string{bmcSet: bmcWith("{machine-acts: {acts: [{path: " +
				"/redfish/v1/Chassis/1/Actions/Chassis.Reset, pointer: /ResetType, value: ForceOff, act: off, computer: " +
				c.computer + "}]}}")}), b1)
			if !errors.Is(err, c.want) {
				t.Fatalf("Load = %v, want %v", err, c.want)
			}
			if err == nil && p.Sets["bmc"].Capabilities.MachineActs.Acts[0].Computer != c.computer {
				t.Errorf("read %+v, want the computer named", p.Sets["bmc"].Capabilities.MachineActs.Acts[0])
			}
		})
	}
}
