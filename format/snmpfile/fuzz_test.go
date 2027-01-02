// SPDX-License-Identifier: BSD-3-Clause

package snmpfile_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/sineferro/roost/format/snmpfile"
	"github.com/sineferro/roost/testing/testkit"
)

// FuzzRead reads whatever it is given: it is refused in the words for that, or it comes to a table that JSON can carry.
func FuzzRead(f *testing.F) {
	f.Add([]byte(small))
	f.Add([]byte(shipped(f)))
	f.Fuzz(func(t *testing.T, data []byte) {
		table, err := read(string(data))
		if err != nil {
			if !errors.Is(err, snmpfile.ErrInvalid) && !testkit.YAMLRefused(err.Error()) {
				t.Fatalf("a refusal outside the vocabulary: %q", err)
			}
			return
		}
		out, err := json.Marshal(table)
		if err != nil {
			t.Fatal(err)
		}
		var again snmpfile.Table
		if err := json.Unmarshal(out, &again); err != nil || again.Check() != nil {
			t.Fatalf("as JSON: %v, %v", err, again.Check())
		}
	})
}
