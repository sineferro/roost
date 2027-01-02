// SPDX-License-Identifier: BSD-3-Clause

package layoutfile

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/take"
)

// The units of these numbers are those of data sheets: m3/min of air, at 1 Pa where a way takes it, l/min of coolant and of
// water, W, W/K, J/K, Pa, kPa, m3 and mm.

// Source says where the numbers of a thing's physics come from, and which of them the file leaves out.
type Source struct {
	// From is one of FromWords, the weakest of those of the numbers.
	From string `json:"from"`
	// Filled are the numbers that the file leaves out, in the order of their places. They are nobody's, so they are invented.
	Filled []Filled `json:"filled,omitempty"`
}

// Filled is a number that a file leaves out: its place below the block of the physics, and what it is taken to be.
type Filled = take.Filled

// RackPhysics is how a rack lets air by.
type RackPhysics struct {
	Source
	// Leak is the air that gets past the machines at 1 Pa, and Gap what goes through the place of one that is out.
	Leak float64 `json:"leak"`
	Gap  float64 `json:"gap"`
	// HotShare is the part of what the machines breathe that comes round the row from the hot side while no aisle beside the
	// rack is contained, 0 to 1. With ByMix that part grows as less air is supplied.
	HotShare float64 `json:"hotShare"`
	ByMix    bool    `json:"byMix,omitempty"`
}

// Drop is what coolant loses on a way, by one point of it: so many kPa at a flow in l/min.
type Drop struct {
	Flow float64 `json:"flow"`
	Drop float64 `json:"drop"`
}

// Exchanger passes heat from what is cooled to water, by a line of a data sheet: by UA, or by Watts at a Difference in K.
type Exchanger struct {
	UA         float64 `json:"ua,omitempty"`
	Watts      float64 `json:"watts,omitempty"`
	Difference float64 `json:"difference,omitempty"`
	// Flow is of what is cooled, and Water of the water.
	Flow  float64 `json:"flow"`
	Water float64 `json:"water"`
	// Exponent is that of the flow on the side of what is cooled, and WaterExponent that of the water, each 0 to 1. WaterPart is
	// the part of the resistance that is on the side of the water.
	Exponent      float64 `json:"exponent"`
	WaterExponent float64 `json:"waterExponent"`
	WaterPart     float64 `json:"waterPart"`
}

// DoorPhysics is what a cooled rear door does.
type DoorPhysics struct {
	Source
	Coil Exchanger `json:"coil"`
	// Stores is of its metal and the water in it.
	Stores float64 `json:"stores"`
	// Drag is what it costs the air, in Pa at a flow V in m3/s: the first times V and the second times V squared.
	Drag [2]float64 `json:"drag"`
	// Bypass is the part of the air that passes beside the coil.
	Bypass float64 `json:"bypass"`
	// Push is what its fans add at full speed, 0 for a passive door, and Fans the watts that they draw then.
	Push float64 `json:"push"`
	Fans float64 `json:"fans"`
	// Passes is the water that it lets pass at 1 kPa.
	Passes float64 `json:"passes"`
}

// HallPhysics is the air of a hall.
type HallPhysics struct {
	Source
	// Volume is that of the open room.
	Volume float64 `json:"volume"`
	// Layers is into how many by height the air of the aisles and of the open room is taken apart, 1 to MostLayers.
	Layers int `json:"layers"`
	// Stack is the part of the heat that a device sheds past its stream which goes into the air that the device right above
	// it takes in, 0 to 1.
	Stack float64 `json:"stack"`
	// Structure warms and cools with the air of the room.
	Structure Structure `json:"structure"`
	// Floor is the space that the air handlers blow into, and Ceiling that which they draw from: nil for the room itself.
	Floor   *Plenum `json:"floor,omitempty"`
	Ceiling *Plenum `json:"ceiling,omitempty"`
	// Aisles are all of them, by name: each contained one, and beside each row the sides that stand in the open room, as
	// row-1/front.
	Aisles []AisleAir `json:"aisles,omitempty"`
}

// Structure is what stores heat in J/K and takes it from the air in W/K.
type Structure struct {
	Stores float64 `json:"stores"`
	Passes float64 `json:"passes"`
}

// Plenum is a closed space that air passes on its way: its volume and what leaks from it to the room at 1 Pa.
type Plenum struct {
	Volume float64 `json:"volume"`
	Leak   float64 `json:"leak"`
}

// AisleAir is the air between two rows, or beside one.
type AisleAir struct {
	Name string `json:"name"`
	// Side is Cold where machines breathe from it, and Hot where they blow into it.
	Side      string  `json:"side"`
	Contained bool    `json:"contained,omitempty"`
	Volume    float64 `json:"volume"`
	// Leak is what goes through its gaps to the room at 1 Pa while it is contained, and Opening what comes through its tiles or
	// grilles.
	Leak    float64 `json:"leak"`
	Opening float64 `json:"opening"`
	// Holds is the pressure against the room, either way, Pa, up to which the containment stays closed, 0 where it never gives
	// way.
	Holds float64 `json:"holds,omitempty"`
	// Depth is how far from the row one that is not contained reaches, 0 for a contained one.
	Depth float64 `json:"depth,omitempty"`
}

// MostLayers is the most layers that the air of a hall may be taken apart into.
const MostLayers = 8

const defaultLayers, defaultStack = 3, 0.5

// The largest flow of air, and what is taken where a file leaves a number out.
const (
	mostAmount = take.MostAmount
	mostAir    = 6e7

	rackLeak, hotShare = 0.96, 0.2
	openDepth          = 1200
)

type rackPhysicsForm struct {
	From     string   `yaml:"from"`
	Leak     *float64 `yaml:"leak"`
	Gap      *float64 `yaml:"gap"`
	HotShare *float64 `yaml:"hotShare"`
	ByMix    bool     `yaml:"byMix"`
}

type hallPhysicsForm struct {
	From      string                  `yaml:"from"`
	Volume    *float64                `yaml:"volume"`
	Layers    *float64                `yaml:"layers"`
	Stack     *float64                `yaml:"stack"`
	Structure *structureForm          `yaml:"structure"`
	Floor     *plenumForm             `yaml:"floor"`
	Ceiling   *plenumForm             `yaml:"ceiling"`
	Aisles    map[string]aisleAirForm `yaml:"aisles"`
}

type structureForm struct {
	Stores *float64 `yaml:"stores"`
	Passes *float64 `yaml:"passes"`
}

type plenumForm struct {
	Volume *float64 `yaml:"volume"`
	Leak   *float64 `yaml:"leak"`
}

type aisleAirForm struct {
	Leak    *float64 `yaml:"leak"`
	Opening *float64 `yaml:"opening"`
	Depth   *float64 `yaml:"depth"`
	Holds   *float64 `yaml:"holds"`
}

// taker takes the numbers of one block, and says where they come from.
type taker struct {
	take.Taker
	from string
}

// takerOf opens the numbers of the block at at, which come from where from says.
func takerOf(at, from string) *taker {
	t := &taker{Taker: take.Taker{Invalid: ErrInvalid, At: at}, from: from}
	if !slices.Contains(FromWords, from) {
		t.Fail("from", NoFrom)
	}
	return t
}

// source is where the numbers of the block come from, what was filled in told in the order of the places.
func (t *taker) source() Source {
	slices.SortFunc(t.Filled, func(a, b Filled) int { return strings.Compare(a.Place, b.Place) })
	return Source{From: t.from, Filled: t.Filled}
}

// invented is the notice of a block whose numbers are nobody's.
func invented(at string, s Source, notices *[]string) {
	if s.From == "invented" {
		*notices = append(*notices, at+": every number is invented")
	}
}

func (f *rackPhysicsForm) resolve() (*RackPhysics, error) {
	t := takerOf("/physics", f.From)
	p := &RackPhysics{
		Leak:     t.May("leak", f.Leak, rackLeak, 0, mostAir),
		Gap:      t.May("gap", f.Gap, 0, 0, mostAir),
		HotShare: t.May("hotShare", f.HotShare, hotShare, 0, 1),
		ByMix:    f.ByMix,
	}
	p.Source = t.source()
	return p, t.Err
}

// dropAt reads the point of the manifold at at.
func dropAt(at string, f *take.DropForm) (*Drop, error) {
	t := &take.Taker{Invalid: ErrInvalid, At: at}
	d := Drop(t.Drop("", f))
	return &d, t.Err
}

// states says whether the file has any of the numbers of a door, or where they are from.
func (f *doorForm) states() bool {
	return f.From != nil || f.Coil != nil || f.Stores != nil || f.Drag != nil || f.Bypass != nil || f.Push != nil ||
		f.Fans != nil || f.Passes != nil
}

func (f *doorForm) resolve() (*DoorPhysics, error) {
	var from string
	if f.From != nil {
		from = *f.From
	}
	t := takerOf("/door", from)
	p := &DoorPhysics{
		Coil:   Exchanger(t.Coil("coil", f.Coil, mostAir)),
		Stores: t.Above("stores", f.Stores, mostAmount),
	}
	if len(f.Drag) != len(p.Drag) {
		t.Fail("drag", "not a list of 2 numbers")
	} else {
		for i, v := range f.Drag {
			p.Drag[i] = t.Must(fmt.Sprintf("drag/%d", i), &v, 0, mostAmount)
		}
		if p.Drag == [2]float64{} {
			t.Fail("drag", "a door costs the air some pressure")
		}
	}
	p.Bypass = t.May("bypass", f.Bypass, 0, 0, 1)
	if p.Bypass == 1 {
		t.Fail("bypass", "not below 1")
	}
	p.Push = t.May("push", f.Push, 0, 0, mostAmount)
	p.Fans = t.May("fans", f.Fans, 0, 0, mostAmount)
	p.Passes = t.May("passes", f.Passes, 0, 0, mostAmount)
	p.Source = t.source()
	return p, t.Err
}

func (t *taker) plenum(key string, f *plenumForm) *Plenum {
	if f == nil {
		return nil
	}
	return &Plenum{Volume: t.Above(key+"/volume", f.Volume, mostAmount), Leak: t.May(key+"/leak", f.Leak, 0, 0, mostAir)}
}

// isAisle says whether s names a contained aisle, or the side of a row.
func isAisle(s string) bool {
	row, side, ok := strings.Cut(s, "/")
	return naming.Valid(row) && (!ok || side == Front || side == Rear)
}

// physics reads the air of the hall, whose stands and contained aisles are read.
func (r *hallReader) physics(f *hallPhysicsForm) error {
	h := r.h
	t := takerOf("/physics", f.From)
	p := &HallPhysics{Volume: t.Above("volume", f.Volume, mostAmount), Layers: defaultLayers}
	// A choice of how finely to look and no number of the hall, so it is not filled in.
	if l := f.Layers; l != nil {
		if p.Layers = int(*l); !(*l >= 1 && *l <= MostLayers && *l == float64(p.Layers)) {
			t.Fail("layers", "not a whole number from 1 to 8")
		}
	}
	p.Stack = t.May("stack", f.Stack, defaultStack, 0, 1)
	s := f.Structure
	if s == nil {
		s = &structureForm{}
	}
	p.Structure = Structure{Stores: t.May("structure/stores", s.Stores, 0, 0, mostAmount),
		Passes: t.May("structure/passes", s.Passes, 0, 0, mostAmount)}
	p.Floor, p.Ceiling = t.plenum("floor", f.Floor), t.plenum("ceiling", f.Ceiling)
	if t.Err != nil {
		return t.Err
	}
	written := map[string]aisleAirForm{}
	places := map[string]string{}
	open := r.open()
	err := take.Each(r.Names, "/physics/aisles", f.Aisles, isAisle, func(at string, names []string, a aisleAirForm) error {
		for _, name := range names {
			row, side, beside := strings.Cut(name, "/")
			switch {
			case !beside:
				if !slices.ContainsFunc(h.Aisles, func(o Aisle) bool { return o.Name == name }) {
					return refuse(at, "no contained aisle of the hall")
				}
				if a.Depth != nil {
					return refuse(at+"/depth", "the rows say how deep a contained aisle is")
				}
			case r.rows[row] == nil:
				return refuse(at, "no row of the hall")
			case open[name] == nil:
				return refuse(at, "no rack of the row has its "+side+" in the open room")
			case a.Leak != nil:
				return refuse(at+"/leak", "a side of a row that is open has no gaps to the room")
			case a.Holds != nil:
				return refuse(at+"/holds", "a side of a row that is open has no containment to give way")
			}
			written[name], places[name] = a, at
		}
		return nil
	})
	if err != nil {
		return err
	}
	number := func(name, key string, v *float64, otherwise, lo, hi float64) float64 {
		if v == nil {
			t.Fill("aisles/"+name+"/"+key, otherwise)
			return otherwise
		}
		n := &take.Taker{Invalid: ErrInvalid, At: places[name]}
		is := n.Must(key, v, lo, hi)
		if t.Err == nil {
			t.Err = n.Err
		}
		return is
	}
	// One that is left out never gives way, which is no number to fill in.
	holds := func(name string, v *float64) float64 {
		if v == nil {
			return 0
		}
		n := &take.Taker{Invalid: ErrInvalid, At: places[name]}
		is := n.Above("holds", v, mostAmount)
		if t.Err == nil {
			t.Err = n.Err
		}
		return is
	}
	for _, a := range h.Aisles {
		w := written[a.Name]
		p.Aisles = append(p.Aisles, AisleAir{Name: a.Name, Side: a.Contains, Contained: true,
			Volume:  a.Size[0] * a.Size[1] * a.Size[2] / 1e9,
			Leak:    number(a.Name, "leak", w.Leak, 0, 0, mostAir),
			Opening: number(a.Name, "opening", w.Opening, 0, 0, mostAir), Holds: holds(a.Name, w.Holds)})
	}
	backwards := r.backwards()
	for _, name := range slices.Sorted(maps.Keys(open)) {
		stands := open[name]
		row, side, _ := strings.Cut(name, "/")
		w := written[name]
		a := AisleAir{Name: name, Side: Cold, Opening: number(name, "opening", w.Opening, 0, 0, mostAir),
			Depth: number(name, "depth", w.Depth, openDepth, least, maxLength)}
		if (side == Rear) != backwards[row] {
			a.Side = Hot
		}
		for _, s := range stands {
			along, _ := axes(s.Faces)
			a.Volume += s.Size[along] / 1000 * s.Size[1] / 1000 * (a.Depth / 1000)
		}
		p.Aisles = append(p.Aisles, a)
	}
	slices.SortFunc(p.Aisles, func(a, b AisleAir) int { return strings.Compare(a.Name, b.Name) })
	p.Source = t.source()
	h.Physics = p
	invented("/physics", p.Source, &h.Notices)
	return t.Err
}

// open are the racks that have a side in the open room, by the row and that side, as row-1/front.
func (r *hallReader) open() map[string][]Stand {
	out := map[string][]Stand{}
	for _, s := range r.h.Stands {
		if s.FrontAisle == "" {
			out[s.Row+"/"+Front] = append(out[s.Row+"/"+Front], s)
		}
		if s.RearAisle == "" {
			out[s.Row+"/"+Rear] = append(out[s.Row+"/"+Rear], s)
		}
	}
	return out
}

// backwards are the rows in which more machines breathe from the rear of their rack than from its front.
func (r *hallReader) backwards() map[string]bool {
	more := map[string]int{}
	for _, s := range r.h.Stands {
		for _, spot := range r.h.Racks[s.Rack].Spots {
			switch spot.Breathes {
			case Rear:
				more[s.Row]++
			case Front:
				more[s.Row]--
			}
		}
	}
	out := map[string]bool{}
	for row, n := range more {
		out[row] = n > 0
	}
	return out
}
