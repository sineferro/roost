// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/ipmi/records"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// Doubts are what of the platform's sets and hardware a load allows and is probably a mistake, each by its file and its place
// in it: a name of nothing that the hardware has, thresholds that are out of order, a log entry for a skipped cycle where
// neither the set nor its family in table skips one, a part of the kind accelerator, which may be a GPU, a signal that has a
// name kept for a part's identity, one that is shown in another unit than its kind has, a captured limit that no row shows, a
// limit that a sensor record rounds or leaves out, an event service with no log to send from, a rule of limits for signals of
// several kinds, a hysteresis within the noise of a signal, and what its physics tells of itself.
func (p *Platform) Doubts(table profile.Table) (doubts []string) {
	for _, c := range slices.Sorted(maps.Keys(p.Sets)) {
		s := p.Sets[c]
		tell := func(at, why string) { doubts = append(doubts, setPath(s.ID)+": "+at+": "+why) }
		named := func(at, key string) {
			if !p.Hardware.names(key) {
				tell(at, "names nothing that the hardware has")
			}
		}
		for i, r := range s.Stated {
			if !strings.Contains(r.Source, "{") { // who reads the capture holds one with a hole to it
				named(fmt.Sprintf("/stated/%d/source", i), r.Source)
			}
		}
		if l := s.Capabilities.EventLog; l != nil {
			for _, log := range slices.Sorted(maps.Keys(l.Logs)) {
				for _, id := range slices.Sorted(maps.Keys(l.Logs[log].Entries)) {
					for i, t := range l.Logs[log].Entries[id].On {
						at := fmt.Sprintf("/capabilities/event-log/logs/%s/entries/%s/on/%d", log, id, i)
						if t.Event == LogCycleSkipped && !s.skips(p.served(table, c)) {
							tell(at+"/event", "waits for a skipped cycle, and no act of the set or its family skips one")
						}
					}
				}
			}
		}
		if s.Capabilities.EventService != nil && s.Capabilities.EventLog == nil {
			tell("/capabilities/event-service", "sends what the logs of event-log append, and the set has none")
		}
		if s.IPMI == nil {
			continue
		}
		for i, f := range s.IPMI.FRU {
			for _, t := range f.texts() {
				if t.IPMIText != nil && t.Source != "" && t.Source[0] != '/' {
					named(fmt.Sprintf("/ipmi/fru/%d/%s/source", i, t.at), t.Source)
				}
			}
		}
		for i, r := range s.IPMI.SDR {
			at := fmt.Sprintf("/ipmi/sdr/%d", i)
			if g := r.Reading; g != nil && g.Source != "" {
				named(at+"/reading/source", g.Source)
			}
			for _, d := range p.Hardware.inexact(r) {
				tell(at+d.at, d.why)
			}
			if low, high, ok := r.disorder(); ok {
				tell(at+"/full/thresholds/"+low, "is above "+high)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.Hardware.Components)) {
		if p.Hardware.Components[id].Kind == "accelerator" {
			doubts = append(doubts, hardwareFile+": /components/"+fault.Key(id)+
				"/kind: is accelerator, and no tool counts the part as a GPU, whose kind is gpu")
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.Hardware.Signals)) {
		if part, f, _ := statekey.Quantity(id).Identity(); f != statekey.NoNumber && p.Hardware.has(part) {
			doubts = append(doubts, hardwareFile+": /signals/"+fault.Key(id)+
				": has a name kept for the part's identity, which is no signal's")
		}
	}
	if p.Physics != nil {
		for _, says := range p.Physics.Notices {
			doubts = append(doubts, hardwareFile+": /physics"+says)
		}
	}
	return slices.Concat(doubts, p.unshownLimits(), p.hysteresisDoubts(), p.kindDoubts())
}

// unshownLimits are the captured limits whose number no stated row of any set shows for one of their signals, without which no
// node starts.
func (p *Platform) unshownLimits() (doubts []string) {
	limited := p.Hardware.Limited()
	for _, name := range slices.Sorted(maps.Keys(p.Hardware.Limits)) {
		for _, l := range p.Hardware.Limits[name].Stated() {
			if !l.Number.Captured() {
				continue
			}
			var patterns []string
			for _, s := range p.Sets {
				for _, r := range s.Stated {
					if strings.HasSuffix(r.Source, "."+l.Limit) || strings.HasSuffix(r.Source, "}") {
						patterns = append(patterns, r.pattern())
					}
				}
			}
			for _, id := range slices.Sorted(maps.Keys(limited)) {
				source := statekey.LimitNumber(id, l.Limit).String()
				shown := slices.ContainsFunc(patterns, func(p string) bool { _, ok := binding.Match(p, source); return ok })
				if limited[id] == name && !shown {
					doubts = append(doubts, hardwareFile+": /limits/"+fault.Key(name)+"/"+l.Limit+
						": is captured, and no stated row shows the number of "+id+", so that no node starts")
					break
				}
			}
		}
	}
	return doubts
}

// hysteresisDoubts are what comes and goes again and again, each time a change of speed or an entry of a log: a limit that a
// signal passes and leaves by its noise alone, one that a sensor leaves as soon as the limit lowers the cap of its part, and a
// signal that waits for less than the noise of what it reads.
func (p *Platform) hysteresisDoubts() (doubts []string) {
	graph, err := p.Hardware.graph()
	if err != nil {
		return nil // no loaded platform has one
	}
	tell := func(at, why string) { doubts = append(doubts, hardwareFile+": "+at+": "+why) }
	loose := p.looseCaps(graph)
	for _, name := range slices.Sorted(maps.Keys(p.Hardware.Limits)) {
		r := p.Hardware.Limits[name]
		if slices.ContainsFunc(graph.Signals, func(s *signal.Signal) bool {
			_, fits := binding.Match(r.Of, s.ID)
			noise := s.Noise()
			return fits && noise > 0 && 2*noise > r.Hysteresis.Value()
		}) {
			tell("/limits/"+fault.Key(name)+"/hysteresis",
				"is less than a signal swings by its noise, by which it passes a limit again and again")
		}
		if kinds := p.Hardware.kindsOf(r); len(kinds) > 1 {
			tell("/limits/"+fault.Key(name)+"/of", "fits signals of the kinds "+strings.Join(kinds, " and ")+
				", for which one number is hardly meant")
		}
		if back := tooFarBack(r); back != "" {
			tell("/limits/"+fault.Key(name)+"/hysteresis", "is as much as "+back+" itself, which is over only below zero")
		}
		if part := loose[name]; part != "" {
			tell("/limits/"+fault.Key(name)+"/hysteresis", "is less than twice what the sensor of "+part+" drops by at once as "+
				"the limit lowers its cap, so that it is throttled again and again")
		}
	}
	for _, s := range graph.Signals {
		if s.Expr.Fn != signal.Hysteresis {
			continue
		}
		if noise := noiseBehind(graph, s); noise > 0 && 2*noise > s.Expr.Value {
			tell("/signals/"+fault.Key(s.ID)+"/from",
				"waits for less than the noise of what it reads swings by, so that it comes and goes")
		}
	}
	return doubts
}

// kindsOf are the kinds of the signals that r is of, each once, and of those alone that have one.
func (h *Hardware) kindsOf(r LimitRule) []string {
	kinds := map[string]bool{}
	for id, s := range h.Signals {
		if _, fits := binding.Match(r.Of, id); fits && s.Kind != "" {
			kinds[string(s.Kind)] = true
		}
	}
	return slices.Sorted(maps.Keys(kinds))
}

// tooFarBack is the first upper limit above zero whose number the hysteresis is no less than, "" for none. Somebody may have
// given the reading to be back at in place of how far that is.
func tooFarBack(r LimitRule) string {
	for _, l := range r.Stated() {
		if n := l.Number.Value(); isUpper(l.Limit) && n > 0 && r.Hysteresis.Value() >= n {
			return l.Limit
		}
	}
	return ""
}

// behind are the signals that s goes by, itself first and each once.
func behind(g *signal.Graph, s *signal.Signal) []*signal.Signal {
	all := []*signal.Signal{s}
	for i := 0; i < len(all); i++ {
		for _, in := range all[i].Inputs {
			if !slices.Contains(all, g.Signals[in]) {
				all = append(all, g.Signals[in])
			}
		}
	}
	return all
}

// noiseBehind is the widest noise of all that s goes by.
func noiseBehind(g *signal.Graph, s *signal.Signal) (widest int64) {
	for _, in := range behind(g, s) {
		widest = max(widest, in.Noise())
	}
	return widest
}

// looseCaps are, by the rule of limits, a part whose cap falls with a limit of its own temperature, and whose sensor then reads
// less at once by more than half of the hysteresis. With little more than that drop the limit is over again within seconds; twice
// is a rule of thumb, by which a clean part comes back half a minute later at the least.
func (p *Platform) looseCaps(g *signal.Graph) map[string]string {
	out := map[string]string{}
	if p.Physics == nil {
		return out
	}
	rules, byID := p.Hardware.Limited(), map[string]*signal.Signal{}
	for _, s := range g.Signals {
		byID[s.ID] = s
	}
	for i := range p.Physics.Parts {
		part := &p.Physics.Parts[i]
		sensor := byID[part.Tells[physics.Temperature]]
		if part.Cap == "" || sensor == nil {
			continue
		}
		for _, s := range behind(g, byID[part.Cap]) {
			s.Expr.EachPast(func(limit string, past, not *signal.Expr) {
				id, _, _ := statekey.CutLimit(limit)
				if !slices.Contains(behind(g, byID[id]), sensor) {
					return
				}
				low, _ := g.Range(past)
				_, high := g.Range(not)
				watts := min(float64(high)/signal.Unit, part.Busy) - max(float64(low)/signal.Unit, part.Idle, part.Lowest)
				if rule := rules[id]; out[rule] == "" &&
					int64(math.Round(2*part.Body.Within*watts*signal.Unit)) > p.Hardware.Limits[rule].Hysteresis.Value() {
					out[rule] = part.Name
				}
			})
		}
	}
	return out
}

// served is the profile that table has for controller as its set is.
func (p *Platform) served(table profile.Table, controller string) profile.Profile {
	key := profile.Key{Family: p.Topology.Controllers[controller].Family}
	if k := p.Sets[controller].Key; k != nil {
		key.Line, key.Channel, key.Version = k.Image.Line, k.Image.Channel, k.Image.Version
	}
	of, _ := table.Select(key)
	return of
}

// names says whether the hardware has what key begins with: the component of a part's presence, of its absence or of its
// identity, a signal, or the owner of a region or a slot. What a key says further is for who serves it. One with a hole has to
// fit a whole key of the hardware's.
func (h *Hardware) names(key string) bool {
	if strings.Contains(key, "{") {
		return len(h.fits(key)) > 0
	}
	if part, ok := strings.CutPrefix(key, partPrefix); ok {
		return h.has(part)
	}
	if id, ok := strings.CutPrefix(key, quantityPrefix); ok {
		return h.quantity(id)
	}
	if fault, ok := strings.CutPrefix(key, "f:"); ok {
		part, absent := strings.CutSuffix(fault, ".absent")
		return !absent || h.has(part)
	}
	if strings.Contains(key, ":") {
		return true
	}
	owner, _, _ := strings.Cut(key, ".")
	_, computer := h.Computers[owner]
	return owner == "node" || computer || h.has(owner)
}

// quantity says whether the hardware has the quantity id: a signal, the number of a limit or what a part is known by.
func (h *Hardware) quantity(id string) bool {
	part, f, _ := statekey.Quantity(id).Identity()
	_, signal := h.Signals[id]
	limited, limit, _ := statekey.CutLimit(id)
	return signal || f != statekey.NoNumber && h.has(part) || h.hasLimit(limited, limit)
}

// disorder is the first two of the stated thresholds, which stand from the lowest to the highest as they are listed here,
// where the lower one is above the next.
func (r IPMIRecord) disorder() (low, high string, found bool) {
	if r.Full == nil {
		return "", "", false
	}
	t := r.Full.Thresholds
	last := 0
	for _, x := range []struct {
		key string
		raw uint8
	}{{"lowerNonRecoverable", t.LowerNonRecoverable}, {"lowerCritical", t.LowerCritical},
		{"lowerNonCritical", t.LowerNonCritical}, {"upperNonCritical", t.UpperNonCritical},
		{"upperCritical", t.UpperCritical}, {"upperNonRecoverable", t.UpperNonRecoverable}} {
		if !r.stated[x.key] {
			continue
		}
		at := records.Signed(r.Full.Format, x.raw)
		if low != "" && last > at {
			return low, x.key, true
		}
		low, last = x.key, at
	}
	return "", "", false
}
