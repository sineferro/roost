// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/capdir"
)

func TestCatalogueIsCapdirs(t *testing.T) {
	var sent []capdir.ProbeID
	for _, e := range probeCatalogue {
		sent = append(sent, e.id)
	}
	if want := capdir.ProbeIDs(); !slices.Equal(sent, want) {
		t.Errorf("the run sends %q, want the probes capdir lists, in its order: %q", sent, want)
	}
}

// The wire refuses most control bytes in a header, so a DEL cannot reach a capture run from a BMC in a test.
func TestUsableETag(t *testing.T) {
	for v, want := range map[string]bool{
		`W/"r1"`: true, `"` + strings.Repeat("e", 1022) + `"`: true,
		"": false, `"` + strings.Repeat("e", 1023) + `"`: false, "\"a\x7fb\"": false, "\"a\x1fb\"": false,
		"\"a\tb\"": false, "\"\xff\"": false,
	} {
		if got := usableETag(v); got != want {
			t.Errorf("usableETag(%.40q) = %v, want %v", v, got, want)
		}
	}
}
