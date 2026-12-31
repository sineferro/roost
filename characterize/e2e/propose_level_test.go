// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/machines"
)

// The order of a tree's levels says which is older, which a capture does not show.
func TestProposedLevelJudged(t *testing.T) {
	t.Parallel()
	dir := authortest.Empty(t)
	authortest.Probed(t, dir, machines.Crafted(t, machines.Replace("machines/levels.yaml", "Version: IMG-ALPHA-STD-L1.bin",
		"Version: IMG-ALPHA-STD-L2.bin")), "levels", "newer")
	if _, err := characterize.Scaffold(t.Context(),
		characterize.Request{Roost: dir, Capture: "newer", Platform: "scaf"}); err != nil {
		t.Fatalf("Scaffold = %v", err)
	}
	authortest.Probed(t, dir, "", "levels", "older")
	fs := named(t, dir, "older", characterize.Untagged)
	i := slices.IndexFunc(fs, func(f fragment) bool { return f.At == "/controllers/bmc/levels" })
	if i < 0 || fs[i].YAML != "[L1]\n" || len(fs[i].Judgements) != 1 ||
		!strings.Contains(fs[i].Judgements[0], "oldest first") {
		t.Errorf("proposed %+v, want L1 added to the levels, its place judged", fs)
	}
}
