// SPDX-License-Identifier: BSD-3-Clause

package roostdir_test

import (
	"errors"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
)

// A roost that lists more captures than a check starts is refused for them, and not for its machines.
func TestCheckedCapturesBound(t *testing.T) {
	const want = "roost: platforms hold more variants than a check takes: over 1 captures that sets list beside their primary"
	dir := relayed(t, "[{machine: m1}, {sanitized: cap, unit: u1}, {sanitized: more, unit: u2}]", nil)
	defer roostdir.SetMaxVariants(1)()
	if _, err := checked(t, dir); !errors.Is(err, roostdir.ErrVariants) || err.Error() != want {
		t.Errorf("Checked = %v, want %q", err, want)
	}
}
