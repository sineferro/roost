// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/internal/take"
	"github.com/sineferro/roost/platform/physics"
)

// part says whether name is a unit, or a part of one as rack/slot/part or device/part.
func (b *builder) part(name string) (unit, part string, ok bool) {
	if _, ok := b.out.Units[name]; ok {
		return name, "", true
	}
	i := strings.LastIndexByte(name, '/')
	if i < 0 {
		return "", "", false
	}
	u, ok := b.out.Units[name[:i]]
	if !ok {
		return "", "", false
	}
	part = name[i+1:]
	_, ok = b.partsOf(b.out.Physics(u)).watts[part]
	return name[:i], part, ok
}

// named looks up what the plant names of what stands.
func (b *builder) named() error {
	for _, step := range []func() error{b.mains, b.capped, b.jobs, b.probed} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// mains refuses a feed or a PDU by the name of the mains where something hangs on those.
func (b *builder) mains() error {
	section := ""
	if _, ok := b.out.Feeds[mains]; ok {
		section = "/feeds/"
	}
	if _, ok := b.out.PDUs[mains]; ok {
		section = "/pdus/"
	}
	if section == "" {
		return nil
	}
	for _, u := range b.out.Units {
		if slices.Contains(u.Feeds, "") {
			return b.Refuse(section+mains, "the name stands for the mains, which something hangs on")
		}
	}
	return nil
}

// on is what a feed, a PDU, a bank or an outlet hangs on directly, by either side of a switch.
func (b *builder) on(name string) [2]string {
	base, part, sub := strings.Cut(name, "/")
	pdu, isPDU := b.out.PDUs[base]
	switch {
	case !isPDU:
		f := b.out.Feeds[name]
		if f.Transfer != nil {
			return [2]string{f.On, f.Transfer.Other}
		}
		return [2]string{f.On}
	case !sub:
		return [2]string{pdu.On}
	case strings.HasPrefix(part, "bank"):
		return [2]string{base}
	}
	outlet, _ := strconv.Atoi(part)
	for i, bank := range b.out.Kinds.PDUs[pdu.Kind].Banks {
		if outlet -= bank.Outlets; outlet <= 0 {
			return [2]string{base + "/bank" + strconv.Itoa(i+1)}
		}
	}
	return [2]string{base}
}

// group is what a program caps: whether it has a unit, and one that is told from outside.
type group struct{ any, outside bool }

// capped looks up the racks and units of the programs that cap, and holds them to the feeds that those limit.
func (b *builder) capped() error {
	above := ancestry{on: b.on, known: map[string]map[string]bool{}}
	// By feed, what of all units hangs on it; and by rack and feed, so that a rack that many programs name is gone through once.
	all, racks := map[string]group{}, map[[2]string]group{}
	seen := [2]map[string]bool{{}, {}}
	for _, u := range b.out.Units {
		outside := b.toldOutside(b.out.Physics(u))
		all[""] = group{true, all[""].outside || outside}
		for _, cord := range u.Feeds {
			if seen[0][cord] && (!outside || seen[1][cord]) {
				continue
			}
			seen[0][cord], seen[1][cord] = true, seen[1][cord] || outside
			for feed := range above.of(cord) {
				all[feed] = group{true, all[feed].outside || outside}
			}
		}
	}
	unit := func(name, feed string) (group, bool) {
		u := b.out.Units[name]
		hangs := feed == ""
		for _, cord := range u.Feeds {
			hangs = hangs || above.of(cord)[feed]
		}
		return group{true, b.toldOutside(b.out.Physics(u))}, hangs
	}
	for _, name := range slices.Sorted(maps.Keys(b.out.Capping)) {
		c, at := b.out.Capping[name], take.Under("/capping", name)
		var of group
		for _, member := range c.Of {
			got, known := racks[[2]string{member, c.Feed}]
			_, rack := b.out.Stands[member]
			_, single := b.out.Units[member]
			switch {
			case known:
			case single:
				var hangs bool
				if got, hangs = unit(member, c.Feed); !hangs {
					return b.Refuse(at+"/of", "what does not hang on that feed")
				}
			case rack:
				for _, slot := range b.filled[member] {
					one, hangs := unit(member+"/"+slot, c.Feed)
					if !hangs {
						return b.Refuse(at+"/of", "what does not hang on that feed")
					}
					got = group{true, got.outside || one.outside}
				}
				racks[[2]string{member, c.Feed}] = got
			default:
				return b.Refuse(at+"/of", "no rack or unit that stands")
			}
			of = group{of.any || got.any, of.outside || got.outside}
		}
		if len(c.Of) == 0 {
			of = all[c.Feed]
		}
		switch {
		case !of.any && len(c.Of) == 0:
			return b.Refuse(at+"/feed", "no unit hangs on it")
		case !of.any:
			return b.Refuse(at+"/of", "no unit")
		case of.outside && c.Most == nil:
			return b.Refuse(at+"/most", "left out, and a unit that it caps is told from outside")
		}
	}
	return nil
}

// jobs looks up the units and parts of the jobs: a unit has one job, and a load that is a share goes no higher than 1.
func (b *builder) jobs() error {
	whole, parts := map[string]bool{}, map[string]map[string]bool{} // what a job has, by unit
	has := map[string]string{}                                      // by unit, its job
	for _, name := range slices.Sorted(maps.Keys(b.out.Jobs)) {
		job, at := b.out.Jobs[name], take.Under("/jobs", name)
		for _, of := range job.Of {
			unit, part, ok := b.part(of)
			if !ok {
				return b.Refuse(at+"/of", "no unit or part that stands")
			}
			d := b.out.Physics(b.out.Units[unit])
			m, outside := b.partsOf(d), b.toldOutside(d)
			other, taken := has[unit]
			switch {
			case taken && other != name:
				return b.Refuse(at+"/of", "a device has one job, and this one has another")
			case whole[unit] || part == "" && parts[unit] != nil || parts[unit][part]:
				return b.Refuse(at+"/of", "a job on a device twice")
			case outside && part != "":
				return b.Refuse(at+"/of", "a part of a unit that is told from outside")
			case !outside && len(m.watts) == 0:
				return b.Refuse(at+"/of", "no part for a job to run on")
			case !outside && job.High > 1 && (part == "" && m.anyShare || part != "" && !m.watts[part]):
				return b.Refuse(at+"/high", "above 1, and a load is from 0 to 1")
			}
			has[unit] = name
			if part == "" {
				whole[unit] = true
				continue
			}
			if parts[unit] == nil {
				parts[unit] = map[string]bool{}
			}
			parts[unit][part] = true
		}
	}
	return nil
}

// emptyUnits are the units by which the air of a hall with no rack in it is probed.
const emptyUnits = 42

// aired says whether air passes a device: by its streams, and by its face where somebody else works it out.
func (b *builder) aired(d *physics.Device) bool {
	if b.toldOutside(d) {
		return d.Air.Face != nil
	}
	return len(d.Air.Streams) > 0
}

// probed looks up the racks, aisles and devices of the probes.
func (b *builder) probed() error {
	aisles := map[string]bool{}
	for hall, h := range b.out.Halls {
		for _, a := range h.Room.Physics.Aisles {
			aisles[hall+"/"+a.Name] = true
		}
	}
	tallest := map[string]int{} // by hall
	for _, placed := range b.out.Stands {
		tallest[placed.Hall] = max(tallest[placed.Hall], b.out.Racks[placed.Rack].Units)
	}
	for _, name := range slices.Sorted(maps.Keys(b.out.Probes)) {
		p, at := b.out.Probes[name], take.Under("/probes", name)
		if p.Aisle != "" && !aisles[p.Aisle] {
			return b.Refuse(at+"/aisle", "nothing stands beside that aisle")
		}
		if p.Device != "" {
			u, ok := b.out.Units[p.Device]
			switch {
			case !ok:
				return b.Refuse(at+"/device", "no device of the plant")
			case p.Side == "outlet" && b.toldOutside(b.out.Physics(u)):
				return b.Refuse(at+"/side", "a device that is told from outside does not say what it gives off")
			case p.Reads == "flow" && !b.aired(b.out.Physics(u)):
				return b.Refuse(at+"/reads", "no flow is read of a device without air")
			}
		}
		if hall, _, _ := strings.Cut(p.Aisle, "/"); p.Rack == "" {
			if p.Hall != "" {
				hall = p.Hall
			}
			if p.Unit > cmp.Or(tallest[hall], emptyUnits) {
				return b.Refuse(at+"/unit", "past the units of the hall's racks")
			}
			continue
		}
		placed, ok := b.out.Stands[p.Rack]
		if !ok {
			return b.Refuse(at+"/rack", "no rack that stands")
		}
		file := b.out.Racks[placed.Rack]
		switch {
		case p.Side == layoutfile.DoorName && file.Door == nil:
			return b.Refuse(at+"/side", "the rack has no door")
		case p.Unit > file.Units:
			return b.Refuse(at+"/unit", "past the units of the rack")
		}
	}
	return nil
}
