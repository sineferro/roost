// SPDX-License-Identifier: BSD-3-Clause

package physics_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/physics"
)

// FuzzBlock holds whatever a block says to a refusal at a place, or to a device whose places are there, none in two streams, with
// shares that a stream has.
func FuzzBlock(f *testing.F) {
	for _, text := range []string{node, tray, small, silent, cooled} {
		f.Add(text)
	}
	halved := strings.Replace(silent, "busy: 700, ", "", 1)
	for text, changes := range map[string][]change{node: nodeRefusals, tray: trayRefusals, silent: silentRefusals,
		halved: halfNamed} {
		for _, c := range changes {
			f.Add(strings.Replace(text, c.old, c.now, 1))
		}
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 4<<10 {
			return
		}
		var b physics.Block
		d := yaml.NewDecoder(strings.NewReader(text))
		d.KnownFields(true)
		if d.Decode(&b) != nil {
			return
		}
		for _, m := range []physics.Machine{machine(nil), machine(where())} {
			d, err := b.Resolve(m)
			if err != nil {
				if e, ok := errors.AsType[*fault.Error](err); !ok || !strings.HasPrefix(e.At, "/") || e.Why == "" {
					t.Fatalf("refused with no place: %v", err)
				}
				continue
			}
			parts, supplies, movers := map[int]bool{}, map[int]bool{}, map[int]bool{}
			for _, s := range slices.Concat(d.Air.Streams, streams(d.Coolant)) {
				if s.Full <= 0 {
					t.Fatalf("a stream of %v", s.Full)
				}
				for _, stage := range s.Stages {
					sum := 0.0
					for _, m := range stage.Movers {
						if movers[m] || m >= len(d.Movers) {
							t.Fatalf("the mover %d is in two places, or is none", m)
						}
						movers[m] = true
					}
					for in, places := range map[*map[int]bool][]physics.Place{&parts: stage.Parts, &supplies: stage.Supplies} {
						for _, p := range places {
							if (*in)[p.Index] || p.Share <= 0 {
								t.Fatalf("%+v is in two places, or has no share", p)
							}
							(*in)[p.Index] = true
							sum += p.Share
						}
					}
					if sum > 1+1e-6 {
						t.Fatalf("the shares of a stage are %v", sum)
					}
				}
			}
			heldSupplies(t, d)
		}
	})
}

// FuzzReadDevice holds whatever a file says to a refusal, or to a silent device with supplies on feeds that are there.
func FuzzReadDevice(f *testing.F) {
	f.Add(box)
	for _, c := range deviceRefusals {
		f.Add(strings.Replace(box, c.old, c.now, 1))
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 4<<10 {
			return
		}
		switch d, err := physics.ReadDevice([]byte(text), nil); {
		case err != nil:
			if d != nil || err.Error() == "" {
				t.Fatalf("refused as %v, with %+v", err, d)
			}
		case !d.Silent || len(d.Feeds) == 0:
			t.Fatalf("a device that is not silent, or draws from nothing: %+v", d)
		default:
			heldSupplies(t, d)
		}
	})
}

// heldSupplies holds the supplies of d to feeds that are there, and its movers to supplies that are.
func heldSupplies(t *testing.T, d *physics.Device) {
	t.Helper()
	for _, s := range d.Supplies {
		if s.Feed < 0 || s.Feed >= len(d.Feeds) {
			t.Fatalf("a supply hangs on the feed %d of %d", s.Feed, len(d.Feeds))
		}
	}
	for _, m := range d.Movers {
		if m.In != "" && !slices.ContainsFunc(d.Supplies, func(s physics.Supply) bool { return s.Name == m.In }) {
			t.Fatalf("a mover is in %q, which is no supply", m.In)
		}
	}
}

func streams(all []physics.Coolant) (out []physics.Stream) {
	for _, c := range all {
		out = append(out, c.Stream)
	}
	return out
}
