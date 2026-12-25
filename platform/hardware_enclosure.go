// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// Enclosure is what the machine is towards what it is plugged into, by names that the file has already: what feeds it, what
// it feeds and what cools it. What is left out is not known.
type Enclosure struct {
	// Powered are the machine keys, each with its text, that together say that the machine has power at its ports.
	Powered map[string]string `yaml:"powered,omitempty"`
	// Load is the signal of all that the machine draws, in watts.
	Load string `yaml:"load,omitempty"`
	// Delivers are the machine keys, each with its text, that together say that the machine delivers to a bus.
	Delivers map[string]string `yaml:"delivers,omitempty"`
	// Share is the input that takes the machine's part of the load of a bus, in watts.
	Share string `yaml:"share,omitempty"`
	// Leaks are the components that detect a leak, and Flows those that are ok only while coolant flows.
	Leaks []string `yaml:"leaks,omitempty"`
	Flows []string `yaml:"flows,omitempty"`
}

// checkEnclosure holds what h says of its enclosure to its own names. A key is taken only where the texts it can have are
// listed, since no other text can be held to what the key may come to hold.
func (h *Hardware) checkEnclosure(g *signal.Graph) error {
	e := h.Enclosure
	if e == nil {
		return nil
	}
	const unsaid = "nothing given, which leaving it out says"
	says := func(at string, keys map[string]string) error {
		return cmp.Or(refuse(keys != nil && len(keys) == 0, "/"+at, unsaid),
			fault.Values(at, keys, func(key, text string) error {
				k := statekey.Key(key)
				return cmp.Or(h.holds(k, text), refuse(h.states(k) == nil || k.Slot() == statekey.Pending, "",
					"a key with no list of the texts it can have, or what waits of a choice"))
			}))
	}
	seen := map[string]bool{} // in either list: one part cannot show both a leak and a flow
	parts := func(at string, ids []string) error {
		return cmp.Or(refuse(ids != nil && len(ids) == 0, "/"+at, unsaid), fault.Each(at, ids, func(id string) error {
			if !h.has(id) {
				return &fault.Error{Kind: ErrReference, Why: "a part that the hardware does not have"}
			}
			twice := seen[id]
			seen[id] = true
			return refuse(twice, "", repeated)
		}))
	}
	draw := slices.IndexFunc(g.Signals, func(s *signal.Signal) bool { return s.ID == e.Load })
	share, known := h.Signals[e.Share]
	const noSignal = "a name of no signal"
	var err error
	switch {
	case e.Load != "" && draw < 0:
		err = &fault.Error{Kind: ErrReference, At: "/load", Why: noSignal}
	case e.Load != "" && (g.Signals[draw].Counter() || g.Signals[draw].Fixed != ""):
		err = refuse(true, "/load", "a count or a number in exponent form, which is no draw")
	case e.Share != "" && !known:
		err = &fault.Error{Kind: ErrReference, At: "/share", Why: noSignal}
	case e.Share != "" && !share.Input:
		err = refuse(true, "/share", "a signal that is no input")
	}
	return refusedBy(hardwareFile, fault.Under(cmp.Or(says("powered", e.Powered), says("delivers", e.Delivers), err,
		parts("leaks", e.Leaks), parts("flows", e.Flows), refuse(reflect.ValueOf(*e).IsZero(), "", unsaid)), "enclosure"))
}
