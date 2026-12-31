// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/start/admission"
	"github.com/sineferro/roost/testing/machines"
)

// The machine with limits starts at each bundle of its level, and not where its capture shows other numbers.
// A health that they do not give is no reason.
func TestStartWithLimits(t *testing.T) {
	t.Parallel()
	second := machines.Write("platforms/limits/bundles/b2.yaml",
		"apiVersion: roost/v1\nkind: Bundle\ncontrollers: {bmc: L1}\n")
	sets := func(to string) machines.Change {
		return machines.Replace("platforms/limits/hardware.yaml", `upper-fatal"}, log:`, `upper-fatal"}, set: [{at: "`+
			`/redfish/v1/Systems/1/Processors/GPU{i}#/ProcessorType", to: `+to+`}], log:`)
	}
	for name, c := range map[string]struct {
		changes []machines.Change
		says    string
	}{
		"as it is": {nil, ""},
		"another number": {[]machines.Change{
			machines.Replace("machines/limits.yaml", "Reading: 60.5\n      Thresholds: {UpperCritical: {Reading: 90,",
				"Reading: 60.5\n      Thresholds: {UpperCritical: {Reading: 85,")},
			"another number"},
		"an alarm that sets a property": {[]machines.Change{sets("GPU")}, ""},
		"an alarm that sets another type": {[]machines.Change{sets("7")},
			"the alarm gpu-fatal: /set/0/to: no value of the type that the capture has there"},
		"hot and OK": {[]machines.Change{machines.Replace("machines/limits.yaml", "Reading: 60.5", "Reading: 95.5")}, ""},
	} {
		r, err := roostdir.Open(machines.Crafted(t, append(c.changes, second)...))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		for _, b := range []string{"b1", "b2"} {
			err := Bound(r, admission.Request{Platform: "limits", Bundle: b})
			if (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s at %s: %v, want %q", name, b, err, c.says)
			}
		}
	}
}
