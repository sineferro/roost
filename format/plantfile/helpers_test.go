// SPDX-License-Identifier: BSD-3-Clause

package plantfile_test

import (
	"strconv"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
)

func trimmed(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

func testRoost(t *testing.T) *roostdir.Roost {
	t.Helper()
	r, err := roostdir.Open("../../testing/roost")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func roostdirOpen() (*roostdir.Roost, error) { return roostdir.Open("../../testing/roost") }
