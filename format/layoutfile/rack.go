// SPDX-License-Identifier: BSD-3-Clause

package layoutfile

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/take"
	"github.com/sineferro/roost/yamlfile"
)

// The sides of a rack.
const (
	Front = "front"
	Rear  = "rear"
)

// unitHeight is the height of a unit where a rack states none: 1.75 in.
const unitHeight = 44.45

// spare is how much higher than its units a machine may be and be meant to fill them. It is invented.
const spare = 2

// Rack is what a Rack comes to.
type Rack struct {
	// From says where the numbers come from, by the weakest of them, and After is a link to that.
	From  string `json:"from"`
	After string `json:"after,omitempty"`
	// Size is what it takes in all, its door too.
	Size  [3]float64 `json:"size"`
	Units int        `json:"units"`
	// Pitch is the height of a unit, and Foot the height of the first above the floor.
	Pitch float64 `json:"pitch"`
	Foot  float64 `json:"foot"`
	// Spots are what stands in it, from the lowest unit up.
	Spots []Spot `json:"spots"`
	// Door is its cooled rear door, nil for a rack without.
	Door *Door `json:"door,omitempty"`
	// Manifolds are by name.
	Manifolds []Manifold `json:"manifolds,omitempty"`
	// Physics is how it lets air by, nil where the file says nothing of it.
	Physics *RackPhysics `json:"physics,omitempty"`
	// Notices are what is allowed and is probably a mistake.
	Notices []string `json:"-"`
}

// Spot is a slot of a rack.
type Spot struct {
	Name string `json:"name"`
	// Platform is that of the machine, "" for a thing that is none.
	Platform string `json:"platform,omitempty"`
	// Device is that of a thing with physics that is no emulated machine, "" for all else.
	Device string `json:"device,omitempty"`
	// Unit is the lowest of its Units.
	Unit  int `json:"unit"`
	Units int `json:"units"`
	// Box is in the rack: midway between its sides, and with its front as far behind that side of the rack to which it looks as
	// the rack has its machines. Of what has no size known it is all that the units give.
	Box
	// Faces is the side of the rack that the front of the machine looks to, and Breathes the one that it takes air from, "" for
	// what has neither a platform nor a device. One whose layout is not known breathes at its front.
	Faces    string `json:"faces"`
	Breathes string `json:"breathes,omitempty"`
	// Manifold is the one that it hangs on, "" for none.
	Manifold string `json:"manifold,omitempty"`
}

// Manifold brings coolant to machines of a rack, each beside the others.
type Manifold struct {
	Name string `json:"name"`
	// FedBy is the slot whose machine sends the coolant round, "" where that comes from outside of the rack. What it sends are
	// the streams of its layout that are CooledBy something.
	FedBy string `json:"fedBy,omitempty"`
	// Serves are the slots on it. What passes in them are the streams of their layouts that nothing there cools.
	Serves []string `json:"serves"`
	// Drop is what its pipes cost the coolant, nil where that is nothing.
	Drop *Drop `json:"drop,omitempty"`
}

// Door is an exchanger behind the machines of a rack, which what they blow to the rear has to pass. Its coolant comes from
// outside of the rack. Box is in the rack, and as deep as 0 where the depth is not known.
type Door struct {
	Box
	// Physics is what it does, nil where the file says nothing of it.
	Physics *DoorPhysics `json:"physics,omitempty"`
}

// DoorName is what a site calls the door of a rack by, where it would name one of its manifolds. No slot and no manifold has it.
const DoorName = "door"

type doorForm struct {
	Depth  *float64       `yaml:"depth"`
	From   *string        `yaml:"from"`
	Coil   *take.CoilForm `yaml:"coil"`
	Stores *float64       `yaml:"stores"`
	Drag   []float64      `yaml:"drag"`
	Bypass *float64       `yaml:"bypass"`
	Push   *float64       `yaml:"push"`
	Fans   *float64       `yaml:"fans"`
	Passes *float64       `yaml:"passes"`
}

type rackForm struct {
	Head      head                    `yaml:",inline"`
	Units     int                     `yaml:"units"`
	Pitch     *float64                `yaml:"pitch"`
	Foot      float64                 `yaml:"foot"`
	Inset     float64                 `yaml:"inset"`
	Door      *doorForm               `yaml:"door"`
	Slots     map[string]slotForm     `yaml:"slots"`
	Manifolds map[string]manifoldForm `yaml:"manifolds"`
	Physics   *rackPhysicsForm        `yaml:"physics"`
}

type slotForm struct {
	Platform string `yaml:"platform"`
	Device   string `yaml:"device"`
	Unit     int    `yaml:"unit"`
	Units    *int   `yaml:"units"`
	Step     *int32 `yaml:"step"`
	Faces    string `yaml:"faces"`
}

type manifoldForm struct {
	Serves []string       `yaml:"serves"`
	FedBy  string         `yaml:"fedBy"`
	Drop   *take.DropForm `yaml:"drop"`
}

// ReadRack reads a Rack. machine gives the layout of a platform, nil for one that has none, or ErrAbsent, and device whether a
// device has a circuit of coolant, or ErrAbsent.
func ReadRack(data []byte, shared *yamlfile.Reader, machine func(platform string) (*Machine, error),
	device func(name string) (coolant bool, err error)) (*Rack, error) {
	var f rackForm
	r := rackReader{k: &Rack{Spots: []Spot{}}, machine: machine, layouts: map[string]*Machine{}, device: device,
		wet: map[string]bool{}}
	if err := read(data, shared, "Rack", &f, func(n *take.Names) error { r.Names = n; return r.resolve(&f) }); err != nil {
		return nil, err
	}
	return r.k, nil
}

type rackReader struct {
	*take.Names
	k *Rack
	// deep is the depth of the rack without its door.
	deep    float64
	machine func(platform string) (*Machine, error)
	// layouts are of the platforms that the rack names.
	layouts map[string]*Machine
	device  func(name string) (bool, error)
	// wet says of the devices that the rack names whether they have a circuit of coolant.
	wet map[string]bool
	// form is what the file says of the physics of the rack.
	form *rackPhysicsForm
}

func (r *rackReader) resolve(f *rackForm) error {
	k := r.k
	var err error
	if k.Size, err = f.Head.check(); err != nil {
		return err
	}
	r.deep = k.Size[2]
	if f.Door != nil {
		k.Door = &Door{Box: Box{At: [3]float64{0, 0, r.deep}, Size: [3]float64{k.Size[0], k.Size[1], 0}}}
		if d := f.Door.Depth; d != nil {
			if !(*d >= least && *d <= maxLength) {
				return refuse("/door/depth", "a length out of range")
			}
			k.Door.Size[2] = *d
			k.Size[2] = thousandth(r.deep + *d)
		}
	}
	k.From, k.After, k.Units, k.Pitch, k.Foot = f.Head.From, f.Head.After, f.Units, unitHeight, f.Foot
	if f.Pitch != nil {
		k.Pitch = *f.Pitch
	}
	for _, v := range []struct {
		at string
		is float64
		ok bool
	}{{"/units", float64(k.Units), k.Units >= 1}, {"/pitch", k.Pitch, k.Pitch >= 1}, {"/foot", k.Foot, k.Foot >= 0},
		{"/inset", f.Inset, f.Inset >= 0}} {
		if !v.ok || !(v.is <= maxLength) {
			return refuse(v.at, "left out or out of range")
		}
	}
	switch {
	case k.Foot+float64(k.Units)*k.Pitch > k.Size[1]+slack:
		return refuse("/units", "higher than the rack in all")
	case f.Slots == nil:
		return refuse("/slots", "left out: a rack with nothing in it says {}")
	}
	of := map[int]string{}
	err = take.Each(r.Names, "/slots", f.Slots, isInRack, func(at string, names []string, s slotForm) error {
		return r.slots(at, names, &s, f.Inset, of)
	})
	if err != nil {
		return err
	}
	slices.SortFunc(k.Spots, func(a, b Spot) int { return cmp.Compare(a.Unit, b.Unit) })
	r.form = f.Physics
	if err := r.manifolds(f.Manifolds); err != nil {
		return err
	}
	r.dry()
	return r.physics(f)
}

// physics reads how the rack lets air by and what its door does.
func (r *rackReader) physics(f *rackForm) error {
	k := r.k
	var err error
	if f.Physics != nil {
		if k.Physics, err = f.Physics.resolve(); err != nil {
			return err
		}
		invented("/physics", k.Physics.Source, &k.Notices)
	}
	if f.Door != nil && f.Door.states() {
		if k.Door.Physics, err = f.Door.resolve(); err != nil {
			return err
		}
		invented("/door", k.Door.Physics.Source, &k.Notices)
	}
	return nil
}

// isInRack says whether s names a slot or a manifold.
func isInRack(s string) bool { return isSlot(s) && s != DoorName }

// layout is that of a platform, nil for one with none.
func (r *rackReader) layout(at, platform string) (*Machine, error) {
	if m, ok := r.layouts[platform]; ok || platform == "" {
		return m, nil
	}
	if !naming.Valid(platform) {
		return nil, refuse(at, "no name of a platform")
	}
	m, err := r.machine(platform)
	if errors.Is(err, ErrAbsent) {
		return nil, refuse(at, "a platform that the roost does not have")
	}
	if err != nil {
		return nil, err
	}
	r.layouts[platform] = m
	return m, nil
}

// circuits learns whether the device has a circuit of coolant.
func (r *rackReader) circuits(at, device string) error {
	if _, ok := r.wet[device]; ok {
		return nil
	}
	if !naming.Valid(device) {
		return refuse(at, "no name of a device")
	}
	wet, err := r.device(device)
	if errors.Is(err, ErrAbsent) {
		return refuse(at, "a device that the roost does not have")
	}
	r.wet[device] = wet
	return err
}

// takes says whether a coolant from outside passes what is in a slot.
func (r *rackReader) takes(s *Spot) bool {
	takes, _ := r.coolant(s.Platform)
	return takes || r.wet[s.Device]
}

// slots puts the slots names of the row at at into the rack, whose units hold what of says.
func (r *rackReader) slots(at string, names []string, s *slotForm, inset float64, of map[int]string) error {
	k := r.k
	if s.Device != "" {
		if s.Platform != "" {
			return refuse(at+"/device", "beside a platform: a slot holds one thing")
		}
		if err := r.circuits(at+"/device", s.Device); err != nil {
			return err
		}
	}
	m, err := r.layout(at+"/platform", s.Platform)
	if err != nil {
		return err
	}
	high, size := 0, [3]float64{k.Size[0], 0, r.deep - inset}
	switch {
	case m != nil && s.Units != nil:
		return refuse(at+"/units", "a height that the layout of the platform tells")
	case m != nil:
		high, size = max(1, int(math.Ceil((m.Size[1]-spare)/k.Pitch))), m.Size
	case s.Units == nil:
		return refuse(at, "no units, and no layout of a platform to tell them")
	default:
		if high = *s.Units; high < 1 || high > k.Units {
			return refuse(at+"/units", "out of range")
		}
		size[1] = thousandth(float64(high) * k.Pitch)
	}
	if size[0] > k.Size[0]+slack || inset+size[2] > r.deep+slack || size[2] <= 0 {
		return refuse(at, "wider or deeper than the rack has room for")
	}
	step := high
	if s.Step != nil {
		if step = int(*s.Step); len(names) == 1 || step < -k.Units || step > k.Units {
			return refuse(at+"/step", "for one slot, or out of range")
		}
	}
	faces := cmp.Or(s.Faces, Front)
	if faces != Front && faces != Rear {
		return refuse(at+"/faces", "neither front nor rear")
	}
	if s.Unit < 1 || s.Unit > k.Units {
		return refuse(at+"/unit", "left out, or no unit of the rack")
	}
	for i, name := range names {
		p := Spot{Name: name, Platform: s.Platform, Device: s.Device, Unit: s.Unit + i*step, Units: high, Faces: faces}
		if p.Unit < 1 || p.Unit+high-1 > k.Units {
			return refuse(at, name+" is past the units of the rack")
		}
		for u := p.Unit; u < p.Unit+high; u++ {
			if of[u] != "" {
				return refuse(at, fmt.Sprintf("%s and %s are both in unit %d", name, of[u], u))
			}
			of[u] = name
		}
		p.Box = Box{Size: size, At: [3]float64{thousandth((k.Size[0] - size[0]) / 2),
			thousandth(k.Foot + float64(p.Unit-1)*k.Pitch), inset}}
		if faces == Rear {
			p.At[2] = thousandth(r.deep - inset - size[2])
		}
		switch {
		case s.Platform == "" && s.Device == "":
		case m != nil && m.Airflow == RearToFront:
			p.Breathes = across(faces)
		default:
			p.Breathes = faces
		}
		k.Spots = append(k.Spots, p)
	}
	return nil
}

// across is the other side of a rack.
func across(side string) string {
	if side == Front {
		return Rear
	}
	return Front
}

// coolant says whether the machine of the platform is passed by a coolant from outside, and whether it sends one round.
func (r *rackReader) coolant(platform string) (takes, sends bool) {
	m := r.layouts[platform]
	if m == nil {
		return false, false
	}
	return slices.ContainsFunc(m.Liquid, func(s Stream) bool { return s.CooledBy == "" }),
		slices.ContainsFunc(m.Liquid, func(s Stream) bool { return s.CooledBy != "" })
}

func (r *rackReader) spot(name string) *Spot {
	i := slices.IndexFunc(r.k.Spots, func(s Spot) bool { return s.Name == name })
	if i < 0 {
		return nil
	}
	return &r.k.Spots[i]
}

func (r *rackReader) manifolds(rows map[string]manifoldForm) error {
	err := take.Each(r.Names, "/manifolds", rows, isInRack, func(at string, names []string, f manifoldForm) error {
		if len(names) != 1 {
			return refuse(at, "a range: each manifold serves slots of its own")
		}
		m := Manifold{Name: names[0], FedBy: f.FedBy}
		if r.spot(m.Name) != nil {
			return refuse(at, "the name of a slot, and a site calls either by its name")
		}
		var err error
		if m.Serves, err = r.List(at+"/serves", f.Serves); err != nil {
			return err
		}
		if len(m.Serves) == 0 {
			return refuse(at+"/serves", "left out, or none")
		}
		for _, name := range m.Serves {
			s := r.spot(name)
			switch {
			case s == nil:
				return refuse(at+"/serves", name+" is no slot of the rack")
			case s.Manifold != "":
				return refuse(at+"/serves", name+" is on the manifold "+s.Manifold+" already")
			case name == m.FedBy:
				return refuse(at+"/serves", name+" feeds the manifold")
			}
			switch {
			case r.takes(s):
			case s.Device != "":
				return refuse(at+"/serves", name+" is a device with no circuit of coolant")
			default:
				return refuse(at+"/serves", name+" has no stream of liquid from outside in its layout")
			}
			s.Manifold = m.Name
		}
		if m.FedBy != "" {
			s := r.spot(m.FedBy)
			if s == nil {
				return refuse(at+"/fedBy", "no slot of the rack")
			}
			if _, sends := r.coolant(s.Platform); !sends {
				return refuse(at+"/fedBy", "a machine with no stream of liquid that it cools")
			}
		}
		if f.Drop != nil {
			if r.form == nil {
				return refuse(at+"/drop", "in a rack with no physics, which would say where it is from")
			}
			if m.Drop, err = dropAt(at+"/drop", f.Drop); err != nil {
				return err
			}
		}
		r.k.Manifolds = append(r.k.Manifolds, m)
		return nil
	})
	if err != nil {
		return err
	}
	return r.round()
}

// round refuses units that feed each other, in a ring of any length, where no coolant comes from outside.
func (r *rackReader) round() error {
	fedBy := map[string]string{}
	for _, m := range r.k.Manifolds {
		fedBy[m.Name] = m.FedBy
	}
	for _, m := range r.k.Manifolds {
		at := m.FedBy
		for range r.k.Manifolds {
			if at == "" {
				break
			}
			if at = fedBy[r.spot(at).Manifold]; at == m.FedBy {
				return refuse(take.Under("/manifolds", m.Name)+"/fedBy", at+" is fed by what it feeds")
			}
		}
	}
	return nil
}

// dry tells of the machines that take a coolant, send none and are on no manifold.
func (r *rackReader) dry() {
	var names []string
	for _, s := range r.k.Spots {
		if _, sends := r.coolant(s.Platform); r.takes(&s) && !sends && s.Manifold == "" {
			names = append(names, s.Name)
		}
	}
	if len(names) > 0 {
		r.k.Notices = append(r.k.Notices, "no manifold brings a coolant to "+sentence(names))
	}
}
