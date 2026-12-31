// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"testing"

	"github.com/sineferro/libhootl/redfish/dmtf"
)

// A value from a URL that reads as a number is not swept beyond it.
func TestExponentFormIsWeak(t *testing.T) {
	for v, isStrong := range map[string]bool{"12345E67": false, "12345F67": true} {
		if strong(v, &dmtf.Names{}) != isStrong {
			t.Errorf("%s: strong %v, want %v", v, !isStrong, isStrong)
		}
	}
}
