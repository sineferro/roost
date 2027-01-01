// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"github.com/sineferro/libhootl/encoding/numbered"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/take"
)

// Stands says what stands where and how it is fed and cooled. A plant's file may have one, and a caller of With may give
// another in its place, whole. Its names are written out, and With holds it to the plant.
type Stands struct {
	// Outside says that machines are told from outside, by the signals of their physics. Else whoever simulates works out all.
	Outside bool                   `json:"outside,omitempty"`
	Racks   map[string]StandRack   `json:"racks,omitempty"`
	Devices map[string]StandDevice `json:"devices,omitempty"`
	Loops   map[string]StandLoop   `json:"loops,omitempty"`
}

// StandRack is a rack of a hall that is there.
type StandRack struct {
	At    string   `json:"at"` // hall/row/number
	Feeds []string `json:"feeds,omitempty"`
	// DoorFeed is that of the fans of a cooled door, by default the first of Feeds.
	DoorFeed string `json:"doorFeed,omitempty"`
	// Slots are those that are filled: nil for all that the rack has.
	Slots map[string]StandSlot `json:"slots,omitzero"`
}

// StandSlot is how a filled slot differs from its rack.
type StandSlot struct {
	// Feeds are by cord, in place of those of the rack.
	Feeds []string `json:"feeds,omitempty"`
	// Load is how busy it is from 0 to 1 until something says otherwise, 1 where left out.
	Load *float64 `json:"load,omitempty"`
	// Loads are the watts of the parts whose draw a signal would tell, where none tells it.
	Loads map[string]float64 `json:"loads,omitempty"`
}

// StandDevice is a thing that stands in no rack: a device, or a machine of a platform. It is in the open room of a hall, or
// else in air of Air C.
type StandDevice struct {
	Device   string   `json:"device,omitempty"`
	Platform string   `json:"platform,omitempty"`
	In       string   `json:"in,omitempty"`
	Air      *float64 `json:"air,omitempty"`
	StandSlot
}

// StandLoop is what a loop of the plant is to what stands.
type StandLoop struct {
	// From are the units that its pumps are in, as rack/slot or a device.
	From []string `json:"from,omitempty"`
	// Serves are what it cools, as rack/manifold, rack/door, rack/slot or a device.
	Serves []string `json:"serves,omitempty"`
}

type standsForm struct {
	Racks   map[string]standRackForm   `yaml:"racks"`
	Devices map[string]standDeviceForm `yaml:"devices"`
	Loops   map[string]standLoopForm   `yaml:"loops"`
}

type standRackForm struct {
	At       string                    `yaml:"at"`
	Feeds    []string                  `yaml:"feeds"`
	DoorFeed string                    `yaml:"doorFeed"`
	Slots    map[string]*standSlotForm `yaml:"slots"`
}

type standSlotForm struct {
	Feeds []string           `yaml:"feeds"`
	Load  *float64           `yaml:"load"`
	Loads map[string]float64 `yaml:"loads"`
}

type standDeviceForm struct {
	Device   string             `yaml:"device"`
	Platform string             `yaml:"platform"`
	In       string             `yaml:"in"`
	Air      *float64           `yaml:"air"`
	Feeds    []string           `yaml:"feeds"`
	Load     *float64           `yaml:"load"`
	Loads    map[string]float64 `yaml:"loads"`
}

type standLoopForm struct {
	From   []string `yaml:"from"`
	Serves []string `yaml:"serves"`
}

// all is the names that the texts of the list at at stand for.
func (r *reader) all(at string, texts []string) (out []string, err error) {
	for _, text := range texts {
		more, err := r.Of(at, text)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	return out, nil
}

// listed is the names that the list under key stands for, a failure kept by the block that t takes.
func (p pair) listed(key string, texts []string) (out []string) {
	out, err := p.r.all(p.t.At+"/"+key, texts)
	keep(p.t, err)
	return out
}

func (r *reader) standRack(t *take.Taker, f standRackForm, p pair) StandRack {
	out := StandRack{At: p.of("at", f.At), Feeds: p.listed("feeds", f.Feeds), DoorFeed: p.of("doorFeed", f.DoorFeed)}
	if f.Slots == nil {
		return out
	}
	out.Slots = map[string]StandSlot{}
	err := take.Each(r.Names, t.At+"/slots", f.Slots, naming.Valid, func(_ string, names []string, s *standSlotForm) error {
		slot := StandSlot{Feeds: p.listed("slots/feeds", s.Feeds), Load: s.Load, Loads: s.Loads}
		for _, name := range names {
			out.Slots[name] = slot
		}
		return nil
	})
	keep(t, err)
	return out
}

func (r *reader) standDevice(_ *take.Taker, f standDeviceForm, p pair) StandDevice {
	return StandDevice{Device: f.Device, Platform: f.Platform, In: p.of("in", f.In), Air: f.Air,
		StandSlot: StandSlot{Feeds: p.listed("feeds", f.Feeds), Load: f.Load, Loads: f.Loads}}
}

func (r *reader) stands(f *plantForm) (err error) {
	if f.Stands == nil {
		return nil
	}
	s := &Stands{Loops: map[string]StandLoop{}}
	if s.Racks, err = entries(r, "stands/racks", f.Stands.Racks, r.standRack); err != nil {
		return err
	}
	if s.Devices, err = entries(r, "stands/devices", f.Stands.Devices, r.standDevice); err != nil {
		return err
	}
	isName := func(name string) bool { return naming.Valid(name) && !numbered.Ranged(name) }
	err = take.Each(r.Names, "/stands/loops", f.Stands.Loops, isName, func(at string, names []string, l standLoopForm) error {
		for _, name := range names {
			from, err := r.all(at+"/from", l.From)
			if err != nil {
				return err
			}
			serves, err := r.all(at+"/serves", l.Serves)
			if err != nil {
				return err
			}
			s.Loops[name] = StandLoop{From: from, Serves: serves}
		}
		return nil
	})
	r.p.Stands = s
	return err
}
