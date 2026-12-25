// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/characterize/quantity"
	"github.com/sineferro/roost/platform"
)

// The row of an identity is proposed unless another capture of the run proposes it, another bundle that selects the set binds
// its place, or the place does not print as it is.
func TestIdentityWithheld(t *testing.T) {
	const tree, place = "platforms/scaf", "/r/a#/UUID"
	const l1, set = tree + "/controllers/bmc/L1.yaml", tree + "/controllers/satellite/L1.yaml"
	for name, c := range map[string]struct {
		at, beside string
		proposed   bool
		why        string
	}{
		"a place that nothing else binds": {place, "/r/b#/UUID", false, ""},
		"a row that the run proposes": {place, "/r/b#/UUID", true,
			"another capture of the run proposes its row: apply that, and the gap closes"},
		"a place that another bundle binds": {place, place, false,
			"a set of another bundle that selects the set binds the place: bind it by hand"},
		"a place that does not print": {"/r/a!#/UUID", "/r/b#/UUID", false, unprinted},
	} {
		t.Run(name, func(t *testing.T) {
			docs := map[string]*yaml.Node{}
			for file, text := range map[string]string{set: "kind: ControllerSet\n", tree + "/hardware.yaml": "sku: scaf\n",
				l1: "kind: ControllerSet\nstated:\n  - {at: \"" + c.beside + "\", source: \"q:a\"}\n"} {
				var doc yaml.Node
				if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
					t.Fatal(err)
				}
				docs[file] = &doc
			}
			p := &proposer{o: &opened{name: "cap", identified: map[string]map[string]platform.StatedRow{
				tree: {shown(c.at): {At: c.at, Source: "q:card1.uuid"}}}}, docs: docs,
				rs: []quantity.Resource{{Path: "/r/a", Body: []byte(`{"UUID": "u"}`), Controller: "satellite"}}}
			p.r().trees[tree] = []bundleOf{{file: "b1", sets: map[string]string{"bmc": l1, "satellite": set}}}
			p.r().used.roost, p.r().used.trees[tree] = 1, [2]int{1, 1}
			if c.proposed {
				p.run().rows[set+"\x00"+c.at] = true
			}
			p.identity(Gap{Identity, set, shown(c.at), 1})
			if len(p.out) != 1 {
				t.Fatalf("made %+v, want one fragment", p.out)
			}
			f, why := p.out[0], ""
			if len(f.Judgements) == 1 {
				why = f.Judgements[0]
			}
			if why != c.why || (f.Value != nil) != (why == "") || p.run().rows[set+"\x00"+c.at] != (why == "" || c.proposed) {
				t.Errorf("made %+v, want the judgement %q", f, c.why)
			}
		})
	}
}
