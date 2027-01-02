// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package snmpview_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform/snmpview"
)

// An agent calls Next once for each binding of a bulk answer, so it reads what it returns and nothing before it.
func TestNextSearches(t *testing.T) {
	const rows = 1000
	list := strings.TrimSuffix(strings.Repeat(`{"x": 1},`, rows), ",")
	keys := make([]string, rows)
	for i := range keys {
		keys[i] = fmt.Sprintf(`"k%04d": {"x": 1}`, i)
	}
	for name, c := range map[string]struct{ of, after string }{
		"a list":    {"[" + list + "]", "1.3.9.1.2.500"},
		"an object": {"{" + strings.Join(keys, ",") + "}", "1.3.9.1.2.5.107.48.53.48.48"},
	} {
		view := compiled(t, `
apiVersion: roost/v1
kind: SNMPTable
from: invented
objects:
  1.3.1: {name: before, type: integer, read: /of}
tables:
  1.3.9:
    name: t
    each: /of
    columns:
      1: {name: a, type: integer, read: x}
      2: {name: b, type: integer, read: x}
`).View(snmpview.Thing{Document: decoded(t, `{"of": `+c.of+`}`)})
		after := oid(t, c.after)
		reads := snmpview.CountReads(func() {
			if _, ok := view.Next(after); !ok {
				t.Fatal(name, ": no next")
			}
		})
		if reads != 1 {
			t.Errorf("%s: %d reads for one Next", name, reads)
		}
	}
}
