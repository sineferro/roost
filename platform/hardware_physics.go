// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"errors"
	"maps"
	"slices"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// device is what the block physics of h comes to beside where the parts are, nil where h has none.
func (h *Hardware) device(where *layoutfile.Machine) (*physics.Device, error) {
	if h.Physics == nil {
		return nil, nil //nolint:nilnil // a machine without physics is the usual one
	}
	graph, err := h.graph()
	if err != nil {
		return nil, err
	}
	signals := make(map[string]physics.Signal, len(graph.Signals))
	for _, s := range graph.Signals {
		stated := h.Signals[s.ID]
		_, _, number := signal.Number(stated.From)
		least, most := graph.Range(s.Expr)
		signals[s.ID] = physics.Signal{Kind: string(stated.Kind), Input: stated.Input, Number: number,
			Value: !s.Counter() && s.Fixed == "", Least: float64(least) / signal.Unit, Most: float64(most) / signal.Unit}
	}
	d, err := h.Physics.Resolve(physics.Machine{
		Part:    h.has,
		Signal:  func(id string) (physics.Signal, bool) { s, ok := signals[id]; return s, ok },
		Region:  func(id string) bool { return h.powered(statekey.Key(id)) },
		Sources: h.outside(),
		Feeds:   h.feedsOf,
		Layout:  where,
	})
	if e, ok := errors.AsType[*fault.Error](err); ok {
		kind := ErrMalformed
		if errors.Is(e, physics.ErrReference) {
			kind = ErrReference
		}
		return nil, refusedBy(hardwareFile, &fault.Error{Kind: kind, At: "/physics" + e.At, Why: e.Why})
	}
	return d, err
}

// outside are the feeds that the node does not control, sorted.
func (h *Hardware) outside() []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(h.Power.Sources)),
		func(s string) bool { return !h.Power.Sources[s].External })
}

// feedsOf are the feeds from outside that part hangs on, itself or by what feeds it.
func (h *Hardware) feedsOf(part string) []string {
	return slices.DeleteFunc(h.outside(), func(source string) bool { return !h.reaches(source, part) })
}
