// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/ipmi/records"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/statekey"
)

// Doubts are what of the platform's sets and hardware a load allows and is probably a mistake, each by its file and its place
// in it: a name of nothing that the hardware has, thresholds that are out of order, a log entry for a skipped
// cycle where neither the set nor its family in table skips one, a part of the kind accelerator, which may be a GPU, a signal
// that has a name kept for a part's identity, and one that is shown in another unit than its kind has.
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
			named(fmt.Sprintf("/stated/%d/source", i), r.Source)
		}
		if l := s.Capabilities.EventLog; l != nil {
			for _, log := range slices.Sorted(maps.Keys(l.Logs)) {
				for _, id := range slices.Sorted(maps.Keys(l.Logs[log].Entries)) {
					for i, t := range l.Logs[log].Entries[id].On {
						at := fmt.Sprintf("/capabilities/event-log/logs/%s/entries/%s/on/%d", log, id, i)
						if t.Key != "" {
							named(at+"/key", t.Key)
						}
						if t.Event == LogCycleSkipped && !s.skips(p.served(table, c)) {
							tell(at+"/event", "waits for a skipped cycle, and no act of the set or its family skips one")
						}
					}
				}
			}
		}
		if s.IPMI == nil {
			continue
		}
		for i, r := range s.IPMI.SDR {
			at := fmt.Sprintf("/ipmi/sdr/%d", i)
			if g := r.Reading; g != nil && g.Source != "" {
				named(at+"/reading/source", g.Source)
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
	return append(doubts, p.kindDoubts()...)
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
// identity, a signal, or the owner of a region or a slot. What a key says further, and one with a hole in it, is for who
// serves it.
func (h *Hardware) names(key string) bool {
	if strings.Contains(key, "{") {
		return true
	}
	if part, ok := strings.CutPrefix(key, partPrefix); ok {
		return h.has(part)
	}
	if id, ok := strings.CutPrefix(key, quantityPrefix); ok {
		part, f, _ := statekey.Quantity(id).Identity()
		_, signal := h.Signals[id]
		return signal || f != statekey.NoNumber && h.has(part)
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
		if !r.thresholds[x.key] {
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
