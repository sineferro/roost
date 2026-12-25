// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// Rules are what the expressions of a hardware file say.
type Rules struct {
	Signals     *signal.Graph
	Constraints map[string]Requirement
	Guards      map[string]map[string]Guard // by computer or component, then by the event each gates
}

// Requirement is what a constraint asks: while the component When is there, or always where that is empty, at least Least
// components of Kind healthy.
type Requirement struct {
	When, Kind string
	Least      int
}

// Guard lets an event through while the machine holds Word at Key, or where Equal is false, while it holds another.
type Guard struct {
	Key   statekey.Key
	Equal bool
	Word  string
}

var (
	guardForm = regexp.MustCompile(`^mirror\(([^()\s]+)\) (==|!=) ([A-Za-z0-9_.-]+)$`)
	whenForm  = regexp.MustCompile(`^has\(([^()\s]+)\)$`)
	countForm = regexp.MustCompile(`^count\(([^()\s,]+), healthy\) >= ([0-9]{1,9})$`)
)

// graph is the signals of h, each of a part or a computer it holds, an input a plain number, and each region one names the
// power of the node or of what has a power region.
func (h *Hardware) graph() (*signal.Graph, error) {
	defs := make(map[string]string, len(h.Signals))
	for _, id := range slices.Sorted(maps.Keys(h.Signals)) {
		owner, _, _ := strings.Cut(id, ".")
		if _, computer := h.Computers[owner]; !computer && !h.has(owner) {
			return nil, reference("/signals/"+fault.Key(id), "a signal of nothing the model holds")
		}
		s := h.Signals[id]
		if _, _, number := signal.Number(s.From); s.Input && !number {
			return nil, malformed("/signals/"+fault.Key(id)+"/from", "an input whose from is no plain number")
		}
		defs[id] = s.From
	}
	g, err := signal.Parse(defs)
	if e, ok := errors.AsType[*fault.Error](err); ok {
		kind := ErrMalformed
		if errors.Is(e, signal.ErrUnknown) {
			kind = ErrReference
		}
		return nil, refusedBy(hardwareFile, &fault.Error{Kind: kind, At: "/signals" + e.At, Why: e.Why})
	}
	for _, s := range g.Signals {
		if slices.ContainsFunc(s.Regions, func(r string) bool { return !h.powered(statekey.Key(r)) }) {
			return nil, reference("/signals/"+fault.Key(s.ID)+"/from", "a region that is the power of nothing the model holds")
		}
	}
	return g, nil
}

// powered says whether k is the power region of the node or of one that the statechart gives it.
func (h *Hardware) powered(k statekey.Key) bool {
	p := k.Parts()
	return k == statekey.UnitPower || p.Class == statekey.RegionKey && p.Name == statekey.PowerRegion &&
		slices.Contains(h.Statechart[p.Owner].Regions, statekey.PowerRegion)
}

// requirements parses the constraints into r.
func (h *Hardware) requirements(r *Rules) error {
	return refusedBy(hardwareFile, fault.Values("power/constraints", h.Power.Constraints, func(id string, c Constraint) error {
		var q Requirement
		if c.When != "" {
			m := whenForm.FindStringSubmatch(c.When)
			if m == nil {
				return refuse(true, "/when", "a condition of another form than has, of a component")
			}
			if q.When = m[1]; !h.has(q.When) {
				return &fault.Error{Kind: ErrReference, At: "/when", Why: "a part that the hardware does not have"}
			}
		}
		m := countForm.FindStringSubmatch(c.Require)
		if m == nil {
			return refuse(true, "/require",
				"a requirement of another form than a count of the healthy of a kind, at least a number of up to 9 digits")
		}
		q.Kind = m[1]
		if !slices.ContainsFunc(slices.Collect(maps.Values(h.Components)), func(p Component) bool { return p.Kind == q.Kind }) {
			return &fault.Error{Kind: ErrReference, At: "/require", Why: "a kind that no component is of"}
		}
		var err error
		q.Least, err = strconv.Atoi(m[2])
		r.Constraints[id] = q
		return err
	}))
}

// guards parses the guards into r.
func (h *Hardware) guards(r *Rules) error {
	return refusedBy(hardwareFile, fault.Values("statechart", h.Statechart, func(id string, c Chart) error {
		r.Guards[id] = make(map[string]Guard, len(c.Guards))
		return fault.Values("guards", c.Guards, func(ev, text string) error {
			m := guardForm.FindStringSubmatch(text)
			if err := cmp.Or(word("", ev, Events), refuse(m == nil, "",
				"a guard of another form than mirror, of a key, equal or not to a word")); err != nil {
				return err
			}
			g := Guard{Key: statekey.Key(m[1]), Equal: m[2] == "==", Word: m[3]}
			if !h.mirrors(g.Key) {
				return &fault.Error{Kind: ErrReference, Why: "a key at which the machine holds nothing"}
			}
			if states := statekey.States(g.Key); states != nil {
				if err := word("", g.Word, states); err != nil {
					return err
				}
			}
			r.Guards[id][ev] = g
			return nil
		})
	}))
}

// mirrors says whether a guard can read k: a quantity, a slot of a part's firmware, a region a chart, a link or a computer
// has, the health of a part, an item of a computer's mailbox, or a fault that a part or a host takes.
func (h *Hardware) mirrors(k statekey.Key) bool {
	p := k.Parts()
	_, computer := h.Computers[p.Owner]
	boots := computer && slices.Contains(h.Statechart[p.Owner].Regions, statekey.BootProgress)
	switch p.Class {
	case statekey.QuantityKey:
		return true
	case statekey.SlotKey:
		return slices.Contains(h.Components[p.Owner].Firmware, p.Name)
	case statekey.FaultKey:
		switch p.Name {
		case statekey.FaultAbsent, statekey.FaultDark, statekey.FaultFallback, statekey.FaultMisseat:
			return h.has(p.Owner)
		case statekey.FaultNoBoot:
			return boots && h.Hosts[p.Owner].NoBoot != ""
		case statekey.FaultHold, statekey.FaultOffset:
			return false
		}
		return boots
	case statekey.RegionKey:
		switch p.Name {
		case statekey.PowerRegion:
			return h.powered(k)
		case statekey.BootProgress, statekey.BootProgressSince:
			return slices.Contains(h.Statechart[p.Owner].Regions, statekey.BootProgress)
		case statekey.HealthRegion, statekey.KeptHealth:
			return h.has(p.Owner)
		case statekey.LinkSet, statekey.LinkWidth:
			_, linked := h.Links[p.Owner]
			return linked
		case statekey.Activation, statekey.Supplies:
			return false
		case statekey.OSResponse:
			return boots
		}
		return computer
	}
	return false
}
