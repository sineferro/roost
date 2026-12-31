// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"slices"
	"testing"
)

// The originals of a body are drawn in the order they are collected: what its rules class, then what its strings
// hold, then the sessions they name, whichever the strings stand first.
func TestCollectionOrder(t *testing.T) {
	t.Parallel()
	const mac, session = "02:00:00:a1:b2:c3", "RvSessionToken0001"
	body := `{"Link": "/redfish/v1/SessionService/Sessions/` + session + `", "Description": "nic ` + mac + `"}`
	_, _, lines := withDrawn(t, small(t, nil, jsonAt(sys, body)))
	var order []string
	for _, l := range lines {
		if l.original == mac || l.original == session {
			order = append(order, l.original)
		}
	}
	if !slices.Equal(order, []string{mac, session}) {
		t.Errorf("the run draws %q, want the MAC, then the session", order)
	}
}
