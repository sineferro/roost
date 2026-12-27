// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/machines"
)

// A signal of the scaffold, or of a proposal, has the kind that the capture proves, and none where it proves none.
func TestSignalKindsWritten(t *testing.T) {
	t.Parallel()
	const inlet, card, energy = "chassis.chassis-1-sensors-inlet-reading", "chassis.chassis-1-sensors-cardtemp-reading",
		"chassis.chassis-1-sensors-energy-reading"
	dir := authortest.ProbedRoost(t, "counted", machines.Replace("machines/counted.yaml",
		"Card Temp, ReadingType: Temperature, Reading: 40.0, ReadingUnits: Cel",
		"Card Temp, ReadingType: Temperature, Reading: 313.0, ReadingUnits: K"))
	kinds := func() map[string]platform.SignalKind {
		t.Helper()
		p, err := platform.Load(os.DirFS(filepath.Join(dir, "platforms/scaf")), platform.Selection{Bundle: "b1"})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]platform.SignalKind{}
		for id, s := range p.Hardware.Signals {
			out[id] = s.Kind
		}
		return out
	}
	if _, err := characterize.Scaffold(t.Context(), request(func(r *characterize.Request) { r.Roost = dir })); err != nil {
		t.Fatal(err)
	}
	got := kinds()
	if k, ok := got[card]; got[inlet] != platform.SignalTemperature || !ok || k != "" {
		t.Errorf("the scaffold has the kinds %v, want that of %s, and none of %s, which is in kelvins", got, inlet, card)
	}
	authortest.Edit(t, dir, "platforms/scaf/hardware.yaml", "  "+inlet+":\n    from: \"24.0\"\n    kind: temperature\n", "")
	authortest.Edit(t, dir, "platforms/scaf/controllers/bmc/L1.yaml",
		"  - at: \"/redfish/v1/Chassis/1/Sensors/Inlet#/Reading\"\n    source: \"q:"+inlet+"\"\n", "")
	authortest.ApplyPrinted(t, dir, printed(t, dir, "cap"))
	got = kinds()
	counts := slices.DeleteFunc(slices.Sorted(maps.Keys(got)), func(id string) bool { return !strings.Contains(id, "errors") })
	if got[inlet] != platform.SignalTemperature || got[energy] != platform.SignalEnergy || len(counts) == 0 ||
		got[counts[0]] != "" {
		t.Errorf("with what gaps proposed the kinds are %v, want those of %s and %s, and none of %v", got, inlet, energy, counts)
	}
}
