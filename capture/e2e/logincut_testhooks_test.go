// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"testing"

	"github.com/sineferro/roost/testing/stubbmc"
)

// TestLoginCutShort pins that a login whose answer was cut short refused nothing: a resume goes on from it, and tells of a
// session only when the cut answer had not named one.
func TestLoginCutShort(t *testing.T) {
	named := loginHead(session1, "{}")
	unnamed := answer("POST", coll, 0, 201, nil, "")
	for name, c := range map[string]struct {
		login stubbmc.Rule
		code  int
	}{"after its token": {named, 0}, "before its token": {unnamed, 12}} {
		t.Run(name, inBubble(func(t *testing.T) {
			cut := c.login
			cut.Match.Ordinal, cut.Fault = 1, stubbmc.FaultCloseInHead
			b := serve(t, addRules(cut))
			r := killable(t, b)
			wantEnded(t, driven(t, r, b), r.Out.Path, 3, "unreachable")
			wantEnded(t, resumeIn(t, b, r.Out.Path, nil), r.Out.Path, c.code, "complete")
		}))
	}
}
