// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"testing"

	"github.com/sineferro/roost/format/capdir"
)

// The most the operator may raise the ceiling to is the capture tool's largest body; capture's own tests hold its
// defaults to the default ceilings.
func TestCaptureDefaultsFit(t *testing.T) {
	if _, err := ceilings(0, capdir.MaxBody); err != nil {
		t.Errorf("a ceiling at the capture tool's largest --max-body: %v", err)
	}
	if _, err := ceilings(0, capdir.MaxBody+1); err == nil {
		t.Error("a ceiling past the capture tool's largest --max-body")
	}
}
