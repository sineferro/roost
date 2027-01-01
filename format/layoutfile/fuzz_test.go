// SPDX-License-Identifier: BSD-3-Clause

package layoutfile_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/testkit"
)

// FuzzLayout reads whatever it is given as each of the three files: it is refused in the words for that, or what it comes to
// has every box inside of what it is in and nothing in two places.
func FuzzLayout(f *testing.F) {
	for _, text := range []string{node, leaf, tray, cdu, nodeRack, trayRack, pod, podded, airRack, airHall} {
		f.Add([]byte(text))
	}
	for text, changes := range map[string][]change{node: machineChanges, nodeRack: rackChanges, trayRack: manifoldChanges,
		pod: hallChanges, podded: podChanges,
		airRack: rackAirChanges, airHall: hallAirChanges} {
		for _, c := range changes {
			f.Add([]byte(strings.Replace(text, c.old, c.now, 1)))
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		refused := func(err error) bool {
			if err != nil && !strings.HasPrefix(err.Error(), invalid) && !testkit.YAMLRefused(err.Error()) {
				t.Fatalf("a refusal outside the vocabulary: %q", err)
			}
			return err != nil
		}
		inside := func(name string, b layoutfile.Box, size [3]float64) {
			for i := range size {
				if !(b.At[i] > -0.1 && b.Size[i] > 0 && b.At[i]+b.Size[i] < size[i]+0.1) {
					t.Fatalf("%s is at %v in %v", name, b, size)
				}
			}
		}
		for platform, parts := range hardware {
			m, err := layoutfile.ReadMachine(data, nil, parts)
			if refused(err) {
				continue
			}
			for _, p := range m.Parts {
				inside(p.Name, p.Box, m.Size)
			}
			if len(m.Parts)+len(m.Unplaced) != len(parts) {
				t.Fatalf("%d of the %d parts of %s are told of", len(m.Parts)+len(m.Unplaced), len(parts), platform)
			}
			passed := map[string]bool{}
			for _, s := range m.Air {
				for _, stage := range s.Past {
					for _, part := range stage {
						if _, ok := parts[part]; !ok || passed[part] {
							t.Fatalf("the air passes %s, which is no part or is passed twice", part)
						}
						passed[part] = true
					}
				}
			}
		}
		if k, err := layoutfile.ReadRack(data, nil, files{}.machine, files{}.device); !refused(err) {
			if p := k.Physics; p != nil && !(p.Leak >= 0 && p.HotShare >= 0 && p.HotShare <= 1) {
				t.Fatalf("a rack of %+v", p)
			}
			of := map[int]bool{}
			for _, s := range k.Spots {
				inside(s.Name, s.Box, k.Size)
				for u := s.Unit; u < s.Unit+s.Units; u++ {
					if of[u] || u < 1 || u > k.Units {
						t.Fatalf("the unit %d is used twice or is none", u)
					}
					of[u] = true
				}
			}
		}
		if h, err := layoutfile.ReadHall(data, nil, files{}.rack); !refused(err) {
			for _, s := range h.Stands {
				inside(s.Row, s.Box, h.Size)
			}
			for _, a := range h.Aisles {
				inside(a.Name, a.Box, h.Size)
			}
			if h.Physics != nil {
				for _, a := range h.Physics.Aisles {
					if !(a.Volume > 0) {
						t.Fatalf("the aisle %s has no volume: %+v", a.Name, a)
					}
				}
			}
			inPod := map[string]bool{}
			for _, p := range h.Pods {
				racks := 0
				for _, s := range h.Stands {
					if slices.Contains(p.Rows, s.Row) {
						racks++
					}
				}
				for _, row := range p.Rows {
					if inPod[row] || !slices.Contains(p.Aisle.Rows[:], row) {
						t.Fatalf("%s is in two pods, or not at the aisle of %s", row, p.Name)
					}
					inPod[row] = true
				}
				if racks == 0 || racks != len(p.Stands) {
					t.Fatalf("the pod %s has %d of its %d racks", p.Name, len(p.Stands), racks)
				}
			}
		}
	})
}
