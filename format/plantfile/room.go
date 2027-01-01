// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/internal/take"
)

// fill gives each hall of the plant its room with what stands in it.
func (b *builder) fill() error {
	in := map[string]map[string]string{} // by hall, by row/number, the rack that stands there
	for name, p := range b.out.Stands {
		if in[p.Hall] == nil {
			in[p.Hall] = map[string]string{}
		}
		in[p.Hall][stand(p.Row, p.Number)] = name
	}
	turned := map[string]int{} // by rack, how many more of its machines breathe from the rear than from the front
	for rack, slots := range b.filled {
		spots := b.inFile(b.out.Stands[rack].Rack).spots
		for _, slot := range slots {
			switch spots[slot].Breathes {
			case layoutfile.Rear:
				turned[rack]++
			case layoutfile.Front:
				turned[rack]--
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(b.p.Halls)) {
		h := b.p.Halls[name]
		room := *h.Room
		room.Stands, room.Pods, room.Racks, room.Notices = []layoutfile.Stand{}, nil, nil, nil
		backwards := map[string]int{} // by row, how many more breathe from the rear than from the front
		for _, s := range h.Room.Stands {
			rack := in[name][stand(s.Row, s.Number)]
			if rack == "" {
				continue
			}
			room.Stands = append(room.Stands, s)
			backwards[s.Row] += turned[rack]
		}
		air, err := b.air(name, h.Room.Physics, room.Stands, backwards)
		if err != nil {
			return err
		}
		room.Physics = air
		if err := b.breathing(&room, in[name], turned); err != nil {
			return err
		}
		out := PlantHall{Layout: h.Layout, Push: h.Push, DewPoint: h.DewPoint, AirHandlers: maps.Clone(h.AirHandlers),
			Room: &room}
		out.Pods = pods(h.Room.Pods)
		b.out.Halls[name] = out
	}
	return nil
}

// breathing refuses a rack of a room whose air cannot go the way that its machines move it.
func (b *builder) breathing(room *layoutfile.Hall, in map[string]string, turned map[string]int) error {
	aisles := map[string]layoutfile.AisleAir{}
	for _, a := range room.Physics.Aisles {
		aisles[a.Name] = a
	}
	for _, s := range room.Stands {
		name := in[stand(s.Row, s.Number)]
		cold, hot := s.FrontAisle, s.RearAisle
		if cold == "" {
			cold = s.Row + "/" + layoutfile.Front
		}
		if hot == "" {
			hot = s.Row + "/" + layoutfile.Rear
		}
		back := turned[name] > 0
		if back {
			cold, hot = hot, cold
		}
		file := b.out.Racks[s.Rack]
		why := ""
		switch {
		case s.FrontAisle != "" && s.RearAisle != "":
			why = "it stands between two contained aisles, and one of its sides has to be open"
		case aisles[cold].Holds != layoutfile.Cold || aisles[hot].Holds != layoutfile.Hot:
			why = "its machines breathe from a side that holds hot air"
		case back && file.Door != nil && file.Door.Physics != nil:
			why = "its door is on the side that its machines breathe from"
		case file.Physics != nil && file.Physics.ByMix && file.Physics.HotShare > 0 &&
			(room.Physics.Floor == nil || aisles[cold].Opening == 0):
			why = "it takes its share of hot air by the mix, and nothing supplies its cold aisle from a floor"
		}
		if why != "" {
			return b.Refuse(take.Under("/stands/racks", name), why)
		}
	}
	return nil
}

func stand(row string, number int) string { return row + "/" + strconv.Itoa(number) }

// air is that of a hall with the stands that are there: an open aisle is beside those alone.
func (b *builder) air(hall string, of *layoutfile.HallPhysics, stands []layoutfile.Stand,
	backwards map[string]int) (*layoutfile.HallPhysics, error) {
	open := map[string]float64{} // by row/side, the width and height of the racks there, in m2
	for _, s := range stands {
		along := s.Size[0]
		if s.Faces == layoutfile.East || s.Faces == layoutfile.West {
			along = s.Size[2]
		}
		area := along / 1000 * s.Size[1] / 1000
		if s.FrontAisle == "" {
			open[s.Row+"/"+layoutfile.Front] += area
		}
		if s.RearAisle == "" {
			open[s.Row+"/"+layoutfile.Rear] += area
		}
	}
	out := *of
	out.Aisles = nil
	for _, a := range of.Aisles {
		if !a.Contained {
			row, side, _ := strings.Cut(a.Name, "/")
			area, there := open[a.Name]
			if !there {
				continue
			}
			delete(open, a.Name)
			a.Volume, a.Holds = area*(a.Depth/1000), layoutfile.Cold
			if (side == layoutfile.Rear) != (backwards[row] > 0) {
				a.Holds = layoutfile.Hot
			}
		}
		out.Aisles = append(out.Aisles, a)
	}
	if len(open) > 0 {
		return nil, b.Refuse(take.Under("/halls", hall), "a side of a row that stands in the open room has no aisle")
	}
	return &out, nil
}

// pods are those of a hall.
func pods(of []layoutfile.Pod) (out []PlantPod) {
	for _, p := range of {
		out = append(out, PlantPod{Name: p.Name, Rows: p.Rows, Aisle: p.Aisle.Name, Racks: p.Racks})
	}
	return out
}
