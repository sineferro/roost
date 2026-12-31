// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"testing"

	"github.com/sineferro/roost/internal/variables"
)

// What of a stand-in was not drawn is told by its kind and its form.
func TestDrawnFrom(t *testing.T) {
	for _, c := range []struct {
		kind         variables.Kind
		fixed, drawn string
	}{
		{variables.MAC, "0E-11-22-5A", "-66-B1"}, {variables.MAC, "0e11.225a", ".66b1"},
		{variables.Hex, "0x0e1122fffe5a", "66b1"},
		{variables.Hex, "0e:11:22:03:00:5a", ":66:b1"}, {variables.Hex, "", "0e11:2233:4455:6677"},
		{variables.UUID, "5a5a5a5a", "-1234-4abc-8def-0123456789ab"}, {variables.Hex, "5a:5a:5a:5a", ":01:02:03:04"},
		{variables.Serial, "naa.5a5a5a5a", "01234567"}, {variables.Serial, "", "RV5a5a5a5a"},
		{variables.Host, "", "host-01234567"},
		{variables.IP, "198.51.100.", "7"}, {variables.IP, "2001:db8:", "3858:c722::7"},
	} {
		if got := drawnFrom(variables.Variable{Kind: c.kind, Value: c.fixed + c.drawn}); got != len(c.fixed) {
			t.Errorf("of %s%s the first %d bytes are not drawn, want %d", c.fixed, c.drawn, got, len(c.fixed))
		}
	}
}
