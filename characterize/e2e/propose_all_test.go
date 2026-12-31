// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/start/importer"
	"github.com/sineferro/roost/testing/authortest"
)

func TestProposeAll(t *testing.T) {
	t.Parallel()
	t.Run("T-ROOST-059", func(t *testing.T) {
		t.Run("with no capture named, every capture's proposals are made, in name order", func(t *testing.T) {
			dir := authortest.Empty(t)
			authortest.Probed(t, dir, "", "plain", "beta")
			authortest.Probed(t, dir, "", "plain", "alpha")
			all, err := characterize.Propose(characterize.Request{Roost: dir})
			if err != nil || len(all) != 2 || all[0].Capture != "alpha" || all[1].Capture != "beta" ||
				len(all[0].Fragments) == 0 {
				t.Fatalf("Propose = %+v, %v, want alpha's and beta's proposals in order", all, err)
			}
		})
		t.Run("a capture refused refuses the run, naming it", func(t *testing.T) {
			dir := authortest.Empty(t)
			authortest.Probed(t, dir, "", "plain", "cap")
			if err := os.WriteFile(filepath.Join(dir, "captures/sanitized/cap/UNSANITIZED"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := characterize.Propose(characterize.Request{Roost: dir})
			if !errors.Is(err, importer.ErrUnsanitized) || !strings.HasSuffix(err.Error(), ": capture cap") {
				t.Errorf("Propose = %v, want the capture refused as unsanitized, by name", err)
			}
			for _, args := range [][]string{{"gaps", "--roost", dir}, {"gaps", "--propose", "--roost", dir}} {
				var stdout, stderr bytes.Buffer
				code := program(args, &stdout, &stderr)
				want := "roost gaps: the input carries the UNSANITIZED marker: capture cap\n"
				if code != int(exit.Policy) || stderr.String() != want {
					t.Errorf("%q exited %d, saying %q, want %q", args, code, stderr.String(), want)
				}
			}
		})
	})
}

// said fails where a gap of the capture cap of the roost at dir is passed over: no fragment of its class is at its place
// or names it, and those that hold no value count fewer than the gaps so left.
func said(t *testing.T, dir string) {
	t.Helper()
	fs := fragments(t, printed(t, dir, "cap"))
	gaps, err := characterize.Find(characterize.Request{Roost: dir, Capture: "cap"})
	if err != nil {
		t.Fatalf("Find = %v", err)
	}
	// A fragment with a command to run first holds every other back, as a capture to be tagged before it is read anew.
	waiting := slices.ContainsFunc(fs, func(f fragment) bool { return f.Then != "" && f.YAML == "" })
	if waiting {
		return
	}
	counted := map[string]int{}
	for _, f := range fs {
		if f.YAML == "" {
			counted[f.Class] += f.Count
		}
	}
	for _, g := range gaps[0].Gaps {
		if slices.ContainsFunc(of(fs, g.Class), func(f fragment) bool {
			return f.YAML != "" && (strings.HasPrefix(f.At, g.Pointer) || strings.Contains(f.YAML, g.Pointer))
		}) {
			continue
		}
		if counted[g.Class] -= g.Count; counted[g.Class] < 0 {
			t.Errorf("the gap %+v is passed over with no word: proposed %+v", g, fs)
		}
	}
}

// scaffoldProbed is a roost holding the capture cap, with its probes, of the machine, scaffolded as platform tree scaf.
func scaffoldProbed(t *testing.T, machine string) string {
	t.Helper()
	dir := authortest.ProbedRoost(t, machine)
	if _, err := characterize.Scaffold(t.Context(),
		characterize.Request{Roost: dir, Capture: "cap", Platform: "scaf"}); err != nil {
		t.Fatalf("Scaffold = %v", err)
	}
	return dir
}

// Every gap a proposal passes over is judged, saying why: an untagged capture no set fits, or whose image the family's key
// does not read; the measures of a capture no set names, in one fragment; and a set unlinked.
func TestPassedOver(t *testing.T) {
	t.Parallel()
	t.Run("T-ROOST-089", func(t *testing.T) {
		for _, c := range []struct {
			name, class string
			make        func(t *testing.T) string
			count       int
			why         string
		}{
			{"an untagged capture no set fits", characterize.Untagged, func(t *testing.T) string {
				dir := authortest.Roost(t, "plain", "cap")
				authortest.WriteFile(t, dir, "families/plain.yaml", authortest.CoveredFamily)
				return dir
			}, 1, "no set that lists captures fits the capture's family and image: scaffold a tree from it, or list it in " +
				"a set by hand"},
			{"an untagged capture whose image the key does not read", characterize.Untagged, func(t *testing.T) string {
				dir := authortest.ProbedRoost(t, "relay")
				authortest.Edit(t, dir, "families/relayed.yaml", "pattern: '^RLY-(?P<line>", "pattern: '^XLY-(?P<line>")
				return dir
			}, 1, "the family's key does not read the capture's image, which a set is keyed by: close its unkeyed gap, " +
				"then propose again"},
			{"the measures of a capture no set names", characterize.Quantity, func(t *testing.T) string {
				return authortest.ProbedRoost(t, "relay")
			},
				8, "no set names the capture, so no tree binds its measures: list it in a set, as its untagged proposal " +
					"says, then propose again"},
		} {
			t.Run(c.name, func(t *testing.T) {
				dir := c.make(t)
				said(t, dir)
				fs := of(fragments(t, printed(t, dir, "cap")), c.class)
				if len(fs) != 1 || fs[0].YAML != "" || fs[0].Count != c.count || !slices.Equal(fs[0].Judgements,
					[]string{c.why}) {
					t.Errorf("proposed %+v, want one fragment of %d gaps, no value and the judgement %q", fs, c.count, c.why)
				}
			})
		}
		t.Run("every gap of a roost is proposed for or judged", func(t *testing.T) {
			for name, make := range map[string]func(t *testing.T) string{
				"a capture alone":              func(t *testing.T) string { return authortest.ProbedRoost(t, "plain") },
				"a relayed capture alone":      func(t *testing.T) string { return authortest.ProbedRoost(t, "relay") },
				"a relayed capture scaffolded": func(t *testing.T) string { return scaffoldProbed(t, "relay") },
				"a capture beside a set of a machine alone": func(t *testing.T) string {
					dir := authortest.Roost(t, "relay", "cap")
					_, err := characterize.Scaffold(t.Context(),
						characterize.Request{Roost: dir, Capture: "cap", Platform: "scaf", Machine: "mach"})
					if err != nil {
						t.Fatalf("Scaffold = %v", err)
					}
					authortest.MachineOnly(t, dir, "platforms/scaf/controllers/bmc/L1.yaml")
					return dir
				},
				"a relay whose name the key does not cut": func(t *testing.T) string {
					dir := authortest.ProbedRoost(t, "relay")
					authortest.Edit(t, dir, "families/relayed.yaml", "^SAT-(?P<version>L[0-9]", "^SAT-(?P<version>X[0-9]")
					return dir
				},
			} {
				t.Run(name, func(t *testing.T) { said(t, make(t)) })
			}
		})
	})
}
