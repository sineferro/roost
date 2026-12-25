// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/testkit"
)

const statesHead = "apiVersion: roost/v1\nkind: States\nentries:\n"

// states is the tree with a states.yaml of body and the base BMC set's capture tagged as listed.
func statesTree(body, listed string) fstest.MapFS {
	return tree(map[string]string{"states.yaml": body,
		bmcSet: strings.Replace(base[bmcSet], captureLine, "captures: ["+listed+"]\n", 1)})
}

// A tree declares states as ids of lower-case words, and a capture names only states the tree declares.
func TestStates(t *testing.T) {
	const own = "{machine: bmc-1, on: [sw1], levels: {rly: REL-1.0}"
	for _, c := range []struct {
		name, body, listed string
		want               error
	}{
		{"a declared state, named", statesHead + "  psu2-pulled: {what: a supply pulled}\n", own + ", states: [psu2-pulled]}",
			nil},
		{"a declared state, named by no capture here", statesHead + "  psu2-pulled: {what: a supply pulled}\n", own + "}", nil},
		{"no states at all", "", own + "}", nil},
		{"a state named and not declared", "", own + ", states: [psu2-pulled]}", platform.ErrReference},
		{"a state named, others declared", statesHead + "  fan3-failed: {what: x}\n", own + ", states: [psu2-pulled]}",
			platform.ErrReference},
		{"a state of capitals", statesHead + "  Fan: {what: x}\n", own + "}", platform.ErrMalformed},
		{"a state of an underscore", statesHead + "  fan_3: {what: x}\n", own + "}", platform.ErrMalformed},
		{"a state with a member it has not", statesHead + "  fan3: {what: x, why: y}\n", own + "}", platform.ErrMalformed},
		{"a file of another kind", "apiVersion: roost/v1\nkind: Divergences\nentries: {}\n", own + "}", platform.ErrVersion},
		{"sixty-five states", statesHead + manyStates(65), own + "}", platform.ErrMalformed},
		{"sixty-four states", statesHead + manyStates(64), own + "}", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			fsys := statesTree(c.body, c.listed)
			if c.body == "" {
				delete(fsys, "states.yaml")
			}
			p, err := platform.Load(fsys, b1)
			if !errors.Is(err, c.want) || (c.want == nil) != (p != nil) {
				t.Fatalf("Load = %v, %v; want %v", p, err, c.want)
			}
			for _, quoted := range []string{"psu2", "Fan", "fan_3", "fan3", "why"} {
				if err != nil && strings.Contains(testkit.Unplaced(err.Error()), quoted) {
					t.Errorf("error %q quotes the input", err)
				}
			}
		})
	}
}

func manyStates(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "  s%s: {what: x}\n", strings.Repeat("a", i%20)+string(rune('a'+i/20)))
	}
	return b.String()
}

// Whatever a states file holds, a tree loads with at most 64 states, each an id of words, or is refused in words that quote
// nothing.
func FuzzStatesFile(f *testing.F) {
	for _, seed := range []string{statesHead, statesHead + "  psu2-pulled: {what: a supply pulled}\n",
		statesHead + "  Fan: {what: x}\n", statesHead + "  a: {what: x}\n  a: {what: y}\n", "kind: States\n",
		statesHead + "  fan--3: {}\n", statesHead + "  " + strings.Repeat("a", 65) + ": {}\n", statesHead + manyStates(65),
		"apiVersion: roost/v1\nkind: States\nentries: []\n", "", "\x00"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body string) {
		fsys := tree(map[string]string{"states.yaml": body})
		if body == "" {
			delete(fsys, "states.yaml")
		}
		p, err := platform.Load(fsys, b1)
		if err != nil {
			if !errors.Is(err, platform.ErrMalformed) && !errors.Is(err, platform.ErrVersion) &&
				!errors.Is(err, platform.ErrTooLarge) {
				t.Fatalf("refused as %v", err)
			}
			if said := strings.TrimPrefix(err.Error(), "platform: states.yaml "); !words.MatchString(testkit.Unplaced(said)) {
				t.Fatalf("refused as %v, want the file named and fixed words", err)
			}
			return
		}
		if len(p.States.Entries) > 64 {
			t.Fatalf("loaded %d states", len(p.States.Entries))
		}
		for name := range p.States.Entries {
			if !capdir.ValidState(name) {
				t.Fatalf("loaded the state %q", name)
			}
		}
	})
}
