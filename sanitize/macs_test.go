// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import "testing"

// A serial's pseudonym in the form of a MAC's is drawn again, as the scan would report it, and one that says it is drawn is not.
func TestSerialDrawnAsAMAC(t *testing.T) {
	reported := (&settings{}).draw(nil).Reported
	for text, want := range map[string]bool{"0e11225a445f": true, "0e:11:22:5a:44:5f": true, "5a5a5a5a445f": false,
		"QX11225A445F": false} {
		if got := reported(text); got != want {
			t.Errorf("%s: drawn again %v, want %v", text, got, want)
		}
	}
}
