// SPDX-License-Identifier: BSD-3-Clause

package admission

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/answerer"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/statekey"
	"github.com/sineferro/roost/start/importer"
	"github.com/sineferro/roost/start/quantity"
)

// admit holds the capture to the tree it is modelled on: it is the capture the set of the exposing controller is keyed by,
// in the family the tree's topology gives that controller, at the levels the capture's entry records for the controllers
// behind it, and it holds an answer of every controller the tree exposes. listed is the index of the entry among the
// set's captures that the capture is, which the holder of the captures keys, not the set the bundle selects; it is -1
// for a capture that is none, which is held to the primary's levels. A tree with no set for the exposing controller has
// no key to hold it to. A listed capture shows the tags of its entry.
func (r *Resolved) admit(rt *roostdir.Roost, tree, exposing string, set *platform.Set, listed int) error {
	pl, s := r.pl, r.store
	bad := func(k Kind) error { return refuse(k, "", nil) }
	answered := map[string]bool{}
	for res := range s.Lent() {
		answered[string(cmp.Or(res.Controller, answerer.BMC))] = true
	}
	if set == nil {
		return r.answered(answered)
	}
	if s.Family() != pl.Topology.Controllers[exposing].Family {
		return bad(KindKey)
	}
	if connectionsPastCap(set.Capabilities, r.sel.Profile.Listener.Conns.V) ||
		sessionsPastCap(set.Capabilities, r.sel.Profile.IPMI.Sessions.Cap.V) {
		return refuse(KindLimits, treePath(tree), nil)
	}
	rules := r.table.Rules[s.Family()]
	want, entry := set.Key, set.Primary()
	if listed >= 0 {
		want, entry = set.ReferenceKey, set.Captures[listed]
	}
	if rules.Key.Image.Source != (profile.Source{}) {
		img, ok := s.Image()
		if !ok || want == nil || (platform.Image{Line: img.Line, Channel: img.Channel, Version: img.Version}) != want.Image {
			return bad(KindKey)
		}
	} else if owns, err := rt.Owns(tree, exposing); err != nil || len(owns) > 1 {
		return bad(KindKey)
	}
	levels := entry.Levels
	for _, id := range slices.Sorted(maps.Keys(answered)) {
		if _, ok := levels[id]; !ok && id != string(answerer.BMC) && len(pl.Topology.Controllers[id].Exposed) == 0 {
			return bad(KindKey)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(levels)) {
		if _, ok := rules.Key.Relays[id]; !ok {
			return bad(KindKey)
		}
		if !answered[id] {
			continue
		}
		if img, ok := s.RelayImage(id); !ok || img.Version != levels[id] {
			return bad(KindKey)
		}
	}
	if err := r.answered(answered); err != nil || listed < 0 {
		return err
	}
	if !r.shows(entry, listed > 0) {
		return bad(KindTags)
	}
	return nil
}

// connectionsPastCap says whether a connections trigger of the surface life, or a step of the load ladder, waits for
// more connections than the listener holds open, which it could never see, given the profile's cap, or none.
func connectionsPastCap(c platform.Capabilities, conns int) bool {
	conns = min(platform.MaxConns, cmp.Or(conns, platform.DefaultConns))
	past := func(w *platform.SurfaceWhen) bool { return w != nil && w.Connections != nil && *w.Connections >= conns }
	if sl := c.SurfaceLife; sl != nil && sl.Redfish != nil &&
		slices.ContainsFunc(sl.Redfish.Triggers, func(t platform.SurfaceTrigger) bool { return past(t.When) }) {
		return true
	}
	if c.Ladder == nil {
		return false
	}
	steps, _ := c.Ladder.Steps()
	return slices.ContainsFunc(steps, func(s *platform.LadderStep) bool { return past(s.When) })
}

// sessionsPastCap says whether a trigger of the IPMI surface waits for more sessions than the family lets open at once.
func sessionsPastCap(c platform.Capabilities, most int) bool {
	sl := c.SurfaceLife
	return sl != nil && sl.IPMI != nil && slices.ContainsFunc(sl.IPMI.Triggers, func(t platform.SurfaceTrigger) bool {
		return t.When.Sessions != nil && *t.When.Sessions >= cmp.Or(most, platform.DefaultSessions)
	})
}

// hostPowerSource is the source of a stated row that binds the host's power.
const hostPowerSource = "host.power"

// shows says whether the capture shows the tags of its entry: the host off if the entry says so and not off if it does
// not, where the capture records the states it shows, those states, and, where both it and the entry name a unit, the
// same unit. A machine's power is what its file says, so it is not held to a tag. A capture that records the host's power
// as changed over its run is no capture of one power, so it is a primary's alone.
func (r *Resolved) shows(e platform.Capture, beside bool) bool {
	if e.Machine == "" && r.hostOff() != (e.HostPower == platform.PowerOff) || beside && r.report.Moved {
		return false
	}
	if u := r.report.Unit; u != "" && e.Unit != "" && u != e.Unit {
		return false
	}
	recorded := r.report.States
	return len(recorded) == 0 || slices.Equal(slices.Sorted(slices.Values(recorded)), slices.Sorted(slices.Values(e.States)))
}

func (r *Resolved) hostOff() bool { return HostOff(r.pl, r.store) }

// HostOff says whether the capture s shows the host off on the platform pl: every place pl binds the host's power to by a
// stated row is off in it, those of a row of a pattern as a binding writes it out over s. A platform that binds none, or a
// capture with none of those places, shows nothing, which is not off.
func HostOff(pl *platform.Platform, s *importer.Store) bool {
	state, off := s.HostState(), false
	for _, set := range pl.Sets {
		for _, row := range hostPower(set.Stated, s) {
			path, pointer, _ := strings.Cut(row.At, "#")
			// The capture keeps a path as the service linked it, so either side may close with a slash.
			path = strings.TrimSuffix(path, "/")
			held, ok := state[path]
			if !ok {
				held = state[path+"/"]
			}
			if row.Words != nil {
				// The row's own word need be none of the schema's, which are all that the host's state holds.
				held = textAt(s, path, pointer)
			}
			if off = held == row.Text(statekey.PowerOff); !off {
				return false
			}
		}
	}
	return off
}

// hostPower are the rows that bind the host's power, each of one place: a row of a pattern once for each place that it binds
// that power to in s.
func hostPower(rows []platform.StatedRow, s *importer.Store) []platform.StatedRow {
	var out, patterns []platform.StatedRow
	for _, row := range rows {
		row.Stated = true
		fixed, _, holed := strings.Cut(row.Source, "{")
		switch {
		case quantity.Literal(row):
			if row.Source == hostPowerSource {
				out = append(out, row)
			}
		case row.Source == hostPowerSource, holed && strings.HasPrefix(hostPowerSource, fixed):
			patterns = append(patterns, row)
		}
	}
	if len(patterns) == 0 {
		return out
	}
	for at, bound := range quantity.Bindings(quantity.Of(s.Lent()), patterns) {
		if string(bound.Source) == hostPowerSource {
			row := patterns[bound.Index]
			row.At, row.Source = at, hostPowerSource
			out = append(out, row)
		}
	}
	return out
}

// textAt is the text that the capture s shows at pointer of the resource at path, in either slash form; "" for none.
func textAt(s *importer.Store, path, pointer string) string {
	r, ok := s.Resource(path)
	if !ok {
		r, _ = s.Resource(path + "/")
	}
	var text string
	if jsondoc.Get(r.Body, pointer, &text) != nil {
		return ""
	}
	return text
}

// answered holds that every controller the tree exposes, whose set the tree selects, answered in the capture.
func (r *Resolved) answered(by map[string]bool) error {
	for _, c := range slices.Sorted(maps.Keys(r.pl.Sets)) {
		if len(r.pl.Topology.Controllers[c].Exposed) > 0 && !by[c] {
			return refuse(KindTemplates, "", nil)
		}
	}
	return nil
}
