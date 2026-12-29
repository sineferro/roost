// SPDX-License-Identifier: BSD-3-Clause

package platform

import "testing"

func TestStandingESPI(t *testing.T) {
	signals := func(temperature string) map[string]Signal {
		_, h := standing(&Emulation{Recipes: []Recipe{{ESPI: &RecipeESPI{Temperature: temperature}}}})
		return h.Signals
	}
	if got := signals(""); len(got) != 0 {
		t.Errorf("a bus that names no temperature gives the hardware the signals %v", got)
	}
	if _, ok := signals("chipset.temp")["chipset.temp"]; !ok {
		t.Error("the signal that a bus names is not the hardware's")
	}
}
