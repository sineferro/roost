// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"strings"
	"testing"
)

// A service label that is a plain word for a place in a machine stays, and so do the names that hold it; any other is
// replaced with the names that hold it. Verify finds nothing in either output, and finds a label of the second kind left.
func TestServiceLabels(t *testing.T) {
	t.Parallel()
	const sensor = "/redfish/v1/Chassis/1/Sensors/Temp"
	for label, stays := range map[string]bool{"SXM1": true, "SXM1, PSU2": true, "P1-DIMMA1": true,
		"RISER 1 slot 2 (12)": true, "SXM4711": false, "SXM1, rvlab": false, "R1-DIMMA1": false} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			unit := `{"Location": {"PartLocation": {"ServiceLabel": "` + label + `"}}}`
			out, report, r, v := checked(t, small(t, nil, jsonAt(sys, unit), jsonAt(sensor, `{"Name": "TEMP_GB_`+label+`"}`)))
			name := stringAt(t, decoded(t, bodyFor(t, out, sensor)), "/Name")
			if got := string(bodyFor(t, out, sys)); (got == unit) != stays || (name == "TEMP_GB_"+label) != stays ||
				!stays && !strings.HasPrefix(name, "TEMP_GB_host-") {
				t.Errorf("the label's body became %s and the sensor's name %q; want them kept: %v", got, name, stays)
			}
			if len(report.Findings) > 0 || r.code != 0 || v.code != 0 {
				t.Errorf("sanitize %d with %+v, verify %d (%s); want both clean", r.code, report.Findings, v.code, v.stderr)
			}
			if v := runVerify(t, "--in", small(t, nil, jsonAt(sys, unit))); (v.code == 0) != stays {
				t.Errorf("verify of the label as read exited %d (%s); want it clean: %v", v.code, v.stderr, stays)
			}
		})
	}
}
