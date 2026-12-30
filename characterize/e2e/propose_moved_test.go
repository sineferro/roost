// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/characterize"
	"github.com/sineferro/roost/testing/authortest"
)

// The family proposed for a capture read as a baseline is proposed for each tree that names the capture too.
func TestProposedFamilyOfEachTree(t *testing.T) {
	t.Parallel()
	dir := authortest.Empty(t)
	authortest.CaptureAs(t, dir, "plain", "cap", "dmtf")
	for _, tree := range []string{"a", "b"} {
		req := characterize.Request{Roost: dir, Capture: "cap", Platform: tree}
		if _, err := characterize.Scaffold(t.Context(), req); err != nil {
			t.Fatalf("Scaffold = %v", err)
		}
	}
	all, err := characterize.Propose(characterize.Request{Roost: dir, Capture: "cap"})
	if err != nil {
		t.Fatalf("Propose = %v", err)
	}
	var moved []string
	for _, f := range all[0].Fragments {
		if f.At == "/controllers/bmc/family" {
			moved = append(moved, f.File)
		}
	}
	if want := []string{"platforms/a/topology.yaml", "platforms/b/topology.yaml"}; !slices.Equal(moved, want) {
		t.Errorf("the family is proposed in %v, want %v", moved, want)
	}
}
