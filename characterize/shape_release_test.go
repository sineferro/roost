// SPDX-License-Identifier: BSD-3-Clause

//go:build !testhooks

package characterize

import (
	"fmt"
	"testing"

	"github.com/sineferro/roost/characterize/quantity"
	"github.com/sineferro/roost/platform/profile"
)

// The tests of the scaffold's bound on signals lower it, so the bound a release holds is pinned here.
func TestSignalsBoundReleased(t *testing.T) {
	const bound = 1024
	var rs []quantity.Resource
	for i := range bound + 1 {
		path := fmt.Sprintf("/redfish/v1/Chassis/1/Sensors/S%d", i)
		rs = append(rs, quantity.Resource{Path: path, Controller: "bmc", Body: fmt.Appendf(nil,
			`{"@odata.id": %q, "@odata.type": "#Sensor.v1_14_0.Sensor", "ReadingType": "Temperature", "Reading": 20.5}`, path)})
	}
	if within, past := len(signalsOf(rs[:bound], profile.Aliases{})), len(signalsOf(rs, profile.Aliases{})); within != bound ||
		past != bound {
		t.Errorf("%d measures bind %d signals and %d bind %d, want %d each", bound, within, bound+1, past, bound)
	}
}
