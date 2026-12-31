// SPDX-License-Identifier: BSD-3-Clause

package facts

import (
	"testing"

	"github.com/sineferro/roost/identity"
)

func TestFacts(t *testing.T) {
	t.Run("a class not in the table is refused everywhere", func(t *testing.T) {
		for _, c := range []identity.Class{"", "bogus", "keep", "Serial", "serial ", "mac\x00"} {
			for what, ask := range map[string]func(){
				"Floor": func() { Floor(c) }, "ListsShort": func() { ListsShort(c) }, "Carried": func() { Carried(c) },
				"Named": func() { Named(c) }, "Twinned": func() { Twinned(c) }, "Shadows": func() { Shadows(c, "hex") },
			} {
				func() {
					defer func() {
						if recover() == nil {
							t.Errorf("%s of the class %q gave an answer", what, c)
						}
					}()
					ask()
				}()
			}
		}
	})
	t.Run("the table holds every class, and no other", func(t *testing.T) {
		for _, c := range identity.Classes() {
			if table[c] == nil {
				t.Errorf("%s has no entry", c)
			}
		}
		if n := len(identity.Classes()); len(table) != n {
			t.Errorf("%d entries of %d classes", len(table), n)
		}
	})
	t.Run("a kept value covers what is found by a shape that nothing else has", func(t *testing.T) {
		covers := map[string]identity.Class{ShapeUUID: identity.UUID, ShapeMAC: identity.MAC, ShapeIPv4: identity.IP,
			ShapeIPv6: identity.IP}
		for _, shape := range []string{ShapeMAC, ShapeIPv4, ShapeIPv6, ShapeUUID, ShapeHex, ShapeHost} {
			for _, c := range identity.Classes() {
				if got := Shadows(c, shape); got != (covers[shape] == c) {
					t.Errorf("Shadows(%s, %s) = %v", c, shape, got)
				}
			}
		}
	})
	t.Run("a base64 run is of no class", func(t *testing.T) {
		if c, ok := OfShape("base64"); ok {
			t.Errorf("OfShape = %q", c)
		}
	})
}
