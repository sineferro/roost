// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/sineferro/roost/testing/authortest"
)

// A tree has more bundles and levels than most ever need before the format refuses it, and proposals are made up to there.
func TestProposesForLargeTrees(t *testing.T) {
	t.Parallel()
	for name, file := range map[string]string{
		"bundles": "platforms/scaf/bundles/b1.yaml", "levels": "platforms/scaf/controllers/satellite/L1.yaml",
	} {
		t.Run(name, func(t *testing.T) {
			dir := authortest.Roost(t, "relay", "cap")
			if _, err := Scaffold(t.Context(), Request{Roost: dir, Capture: "cap", Platform: "scaf"}); err != nil {
				t.Fatal(err)
			}
			few, err := Propose(Request{Roost: dir, Capture: "cap"})
			if err != nil || len(few[0].Fragments) == 0 {
				t.Fatalf("Propose = %v, %v; want proposals", few, err)
			}
			body := string(authortest.ReadFile(t, dir, file))
			for i := range 70 {
				authortest.WriteFile(t, dir, filepath.Join(filepath.Dir(file), fmt.Sprintf("x%d.yaml", i)), body)
			}
			many, err := Propose(Request{Roost: dir, Capture: "cap"})
			if err != nil || len(many[0].Fragments) != len(few[0].Fragments) {
				t.Errorf("with 70 more: %d proposals (%v), want %d", len(many), err, len(few[0].Fragments))
			}
		})
	}
}
