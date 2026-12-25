// SPDX-License-Identifier: BSD-3-Clause

package scan

import "testing"

func TestShape(t *testing.T) {
	for v, want := range map[string]string{"": "",
		"SN: Rv-07\t\u00e9~": "AA: Aa-99???~", "09azAZ": "99aaAA", " !/:@[`{": " !/:@[`{"} {
		if got := Shape(v); got != want {
			t.Errorf("Shape(%q) = %q, want %q", v, got, want)
		}
	}
}
