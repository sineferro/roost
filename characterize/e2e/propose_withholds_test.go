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

// unserved is the judgement of a measure whose row a check would refuse.
const unserved = "a capture the set's bundles start shows no such place, and a stated row must match one in each: bind " +
	"the places with a pattern each capture matches, or by hand"

// placedBeside is a roost whose tree scaf is scaffolded from the capture first of the plain machine of model S1, which
// firsts makes of it, and cap, which changes make of it, of the same model with its host off, which the tree takes beside
// first.
func placedBeside(t *testing.T, firsts []machines.Change, changes ...machines.Change) string {
	t.Helper()
	model := machines.Replace("machines/plain.yaml", "      Name: System\n", "      Name: System\n      Model: S1\n")
	dir := authortest.Empty(t)
	authortest.Probed(t, dir, machines.Crafted(t, append(firsts, model)...), "plain", "first")
	if _, err := characterize.Scaffold(t.Context(),
		characterize.Request{Roost: dir, Capture: "first", Platform: "scaf"}); err != nil {
		t.Fatalf("Scaffold = %v", err)
	}
	authortest.CaptureOf(t, dir, machines.Crafted(t, append(changes, authortest.PowerOf("Off"), model)...), "plain", "cap")
	return dir
}

// A measure whose row a check would refuse is judged, counted at its set, and not proposed: past the stated rows a bundle
// holds, or at a place a capture its bundles start does not show. A measure every such capture shows is proposed, and so
// is one of a relay a capture shows dark, whose set's rows its start skips.
func TestProposeWithholds(t *testing.T) {
	t.Run("T-ROOST-104", func(t *testing.T) {
		const (
			set      = "platforms/scaf/controllers/bmc/L1.yaml"
			relaySet = "platforms/scaf/controllers/satellite/L1.yaml"
		)
		t.Run("a measure a capture its tree starts does not show is judged, not proposed", func(t *testing.T) {
			dir := placedBeside(t, nil, authortest.Sensors(5)...)
			authortest.ApplyPrinted(t, dir, printed(t, dir, "cap"))
			if count, rows := authortest.Judged(t, fragments(t, printed(t, dir, "cap")), set, unserved); count != 5 || rows != 0 {
				t.Errorf("%d judged and %d proposed, want the 5 judged", count, rows)
			}
		})
		t.Run("a measure of the primary a capture listed beside it does not show is judged too", func(t *testing.T) {
			// The scaffold binds the first n measures of first, which cap shows, and cap shows none of the rest.
			n := bindable(t)
			dir := placedBeside(t, authortest.Sensors(n+6), authortest.Sensors(n)...)
			authortest.ApplyPrinted(t, dir, printed(t, dir, "cap"))
			if !strings.Contains(string(authortest.ReadFile(t, dir, set)), "sanitized: cap") {
				t.Fatal("cap is not listed beside first")
			}
			count, rows := authortest.Judged(t, fragments(t, printed(t, dir, "first")), set, unserved)
			if count != 6 || rows != 0 {
				t.Errorf("%d judged and %d proposed, want the 6 judged", count, rows)
			}
		})
		t.Run("a measure each capture its tree starts shows is proposed", func(t *testing.T) {
			// The scaffold binds the first n measures of first, so both show the rest unbound, and cap, listed by
			// the run, proposes their rows.
			n := bindable(t)
			dir := placedBeside(t, authortest.Sensors(n+6), authortest.Sensors(n+6)...)
			if count, rows := authortest.Judged(t, fragments(t, printed(t, dir, "cap")), set, unserved); count != 0 || rows == 0 {
				t.Errorf("%d judged and %d proposed, want rows and no judgement", count, rows)
			}
		})
		t.Run("a relay's measure is proposed beside a capture that shows the relay dark", func(t *testing.T) {
			dir := authortest.Empty(t)
			authortest.Probed(t, dir, "", "relay", "first")
			if _, err := characterize.Scaffold(t.Context(),
				characterize.Request{Roost: dir, Capture: "first", Platform: "scaf"}); err != nil {
				t.Fatalf("Scaffold = %v", err)
			}
			authortest.CaptureOff(t, dir, machines.Own(t), "relay", "cap")
			authortest.ApplyPrinted(t, dir, printed(t, dir, "cap"))
			fs := of(fragments(t, printed(t, dir, "first")), characterize.Quantity)
			if !slices.ContainsFunc(fs, func(f fragment) bool { return f.File == relaySet && f.YAML != "" }) {
				t.Errorf("proposals %+v, want the relay's measures proposed in its set", fs)
			}
		})
	})
}
