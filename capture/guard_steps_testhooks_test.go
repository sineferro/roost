// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package capture_test

import (
	"strings"
	"testing"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/libhootl/redact/credential/credentialtest"
	"github.com/sineferro/roost/capture"
)

// TestRecordLinear holds that a long challenge is recorded redacted with work in step with its length.
func TestRecordLinear(t *testing.T) {
	cost := func(n int) int64 {
		in := []wire.Header{{Name: "WWW-Authenticate", Value: strings.Repeat("a=b,", n) + ">"}}
		want := strings.Repeat("a=<redacted:1>,", n) + "<redacted:1>"
		before := credentialtest.Steps()
		if got := capture.RecordHeaders(in); got[0][1] != want {
			t.Fatalf("a challenge of %d parameters was recorded wrong", n)
		}
		return credentialtest.Steps() - before
	}
	if s, l := cost(4<<10), cost(32<<10); s < 4*(4<<10) || l > 9*s {
		t.Errorf("eight times the length read %d bytes against %d, want at least one per byte and no more than in step",
			l, s)
	}
}
