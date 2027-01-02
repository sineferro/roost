// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"github.com/sineferro/roost/format/snmpfile"
	"io"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/internal/take"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/yamlfile"
)

// MaxPlantBytes is the most bytes a resolved plant may take as JSON.
const MaxPlantBytes = 16 << 20

// The most kinds of devices, of platforms and of files of racks, and of halls, that a resolved plant carries.
const maxHeld, maxPlantHalls = 256, 64

// maxItems is the most names that a file of a hall, of a rack or of physics stands for, and so the most of any one thing in
// one of those that a resolved plant carries.
const maxItems = 1 << 12

// Decode reads a resolved plant from its JSON, which came from anyone. It refuses members that it does not know, and all that
// With would not give: it makes the plant again from what it says, and the two have to be the same. What is taken as given is
// what the racks, halls, platforms and devices are, as a roost has them.
func Decode(from io.Reader) (*Plant, error) {
	data, err := io.ReadAll(io.LimitReader(from, MaxPlantBytes+1))
	switch {
	case err != nil:
		return nil, err
	case len(data) > MaxPlantBytes:
		return nil, invalid("", "over the bytes a plant may take")
	}
	var p Plant
	if err := jsonv2.Unmarshal(data, &p, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, unread(err)
	}
	if err := p.held(); err != nil {
		return nil, err
	}
	again, err := p.again()
	if err != nil {
		return nil, p.placed(err)
	}
	again.Filled = p.Filled
	a, errA := json.Marshal(&p)
	b, errB := json.Marshal(again)
	if errA != nil || errB != nil || !bytes.Equal(a, b) {
		var given, made any
		if errA != nil || errB != nil || json.Unmarshal(a, &given) != nil || json.Unmarshal(b, &made) != nil {
			return nil, invalid("", "numbers that are none of a plant")
		}
		return nil, invalid(differ("", given, made), "not what its own parts come to")
	}
	return &p, nil
}

// longestPlace bounds what of a member's name an error says.
const longestPlace = 256

// unread is the refusal of a JSON that is not that of a plant, at the place where reading it ended.
func unread(err error) error {
	why, at := "not the JSON of one plant", jsontext.Pointer("")
	var semantic *jsonv2.SemanticError
	var syntax *jsontext.SyntacticError
	switch {
	case errors.As(err, &semantic):
		at, why = semantic.JSONPointer, "a value of another type than a plant has there"
		if errors.Is(semantic.Err, jsonv2.ErrUnknownName) {
			why = "a member that a plant does not have"
		}
	case errors.As(err, &syntax):
		at = syntax.JSONPointer
	}
	place := ""
	for token := range at.Tokens() {
		next := take.Under(place, token)
		if len(next) > longestPlace {
			break
		}
		place = next
	}
	return invalid(place, why)
}

// differ is the place of the first member, by name, in which two values of JSON are not alike.
func differ(at string, a, b any) string {
	switch a := a.(type) {
	case map[string]any:
		if b, ok := b.(map[string]any); ok {
			names := slices.Sorted(maps.Keys(a))
			for name := range b {
				if _, ok := a[name]; !ok {
					names = append(names, name)
				}
			}
			slices.Sort(names)
			for _, name := range names {
				x, inA := a[name]
				y, inB := b[name]
				if !inA || !inB || !reflect.DeepEqual(x, y) {
					return differ(take.Under(at, name), x, y)
				}
			}
		}
	case []any:
		if b, ok := b.([]any); ok {
			for i := range min(len(a), len(b)) {
				if !reflect.DeepEqual(a[i], b[i]) {
					return differ(at+"/"+strconv.Itoa(i), a[i], b[i])
				}
			}
		}
	}
	return at
}

// placed puts a refusal of With, whose places are those of a file, at the place in the resolved plant.
func (p *Plant) placed(err error) error {
	var e *fault.Error
	if !errors.As(err, &e) {
		return err
	}
	at := e.At
	if rest, ok := strings.CutPrefix(at, "/stands/racks/"); ok {
		rack, rest, _ := strings.Cut(rest, "/")
		switch slot, below, _ := strings.Cut(strings.TrimPrefix(rest, "slots/"), "/"); {
		case strings.HasPrefix(rest, "slots/"):
			at = join("/units/"+rack+"~1"+slot, below)
		default:
			at = join("/stands/"+rack, rest)
		}
	} else if rest, ok := strings.CutPrefix(at, "/stands/devices/"); ok {
		at = "/units/" + rest
	} else if rest, ok := strings.CutPrefix(at, "/stands/loops"); ok {
		at = "/loops" + rest
	}
	return &fault.Error{Kind: e.Kind, At: at, Why: e.Why}
}

func join(at, below string) string {
	if below == "" {
		return at
	}
	return at + "/" + below
}

func invalid(at, why string) error { return &fault.Error{Kind: ErrInvalid, At: at, Why: why} }

// held refuses what cannot be made again without harm: another kind of value, too many things, a thing that is missing and a
// place outside of its list.
func (p *Plant) held() error {
	switch {
	case p.APIVersion != yamlfile.APIVersion || p.Kind != "Plant":
		return invalid("/apiVersion", "no "+yamlfile.APIVersion+" Plant")
	case len(p.Units) > maxUnits:
		return invalid("/units", "more units than a plant may have")
	case len(p.Stands) > maxUnits:
		return invalid("/stands", "more units than a plant may have")
	case len(p.Halls) > maxPlantHalls:
		return invalid("/halls", "more kinds of things than a plant may have")
	case len(p.Racks) > maxHeld:
		return invalid("/racks", "more kinds of things than a plant may have")
	case len(p.Platforms) > maxHeld:
		return invalid("/platforms", "more kinds of things than a plant may have")
	case len(p.Devices) > maxHeld:
		return invalid("/devices", "more kinds of things than a plant may have")
	case len(p.SNMP) > maxHeld:
		return invalid("/snmp", "more kinds of things than a plant may have")
	}
	for _, name := range slices.Sorted(maps.Keys(p.SNMP)) {
		t, at := p.SNMP[name], take.Under("/snmp", name)
		if t == nil {
			return invalid(at, "left out")
		}
		var e *fault.Error
		if err := t.Check(); errors.As(err, &e) {
			return invalid(at+e.At, e.Why)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(p.Halls)) {
		h, at := p.Halls[name], take.Under("/halls", name)+"/room"
		switch {
		case h.Room == nil:
			return invalid(at, "left out")
		case h.Room.Physics != nil && (h.Room.Physics.Layers < 1 || h.Room.Physics.Layers > layoutfile.MostLayers):
			return invalid(at+"/physics/layers", "not a whole number from 1 to 8")
		case h.Room.Physics != nil && !(h.Room.Physics.Stack >= 0 && h.Room.Physics.Stack <= 1):
			return invalid(at+"/physics/stack", "not from 0 to 1")
		case len(h.Room.Stands) > maxItems || len(h.Pods) > maxItems ||
			h.Room.Physics != nil && len(h.Room.Physics.Aisles) > 3*maxItems:
			return invalid(at, "more than a hall may have")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(p.Racks)) {
		if err := heldRack(take.Under("/racks", name), name, p.Racks[name]); err != nil {
			return err
		}
	}
	for _, of := range []struct {
		section string
		held    map[string]*physics.Device
	}{{"/platforms", p.Platforms}, {"/devices", p.Devices}} {
		for _, name := range slices.Sorted(maps.Keys(of.held)) {
			switch d, at := of.held[name], take.Under(of.section, name); {
			case d != nil && (max(len(d.Parts), len(d.Supplies), len(d.Movers)) > maxItems || len(d.Coolant) > maxCords ||
				slices.ContainsFunc(d.Movers, longCurve)):
				return invalid(at, "more than a device may have")
			case d == nil || !inList(d):
				return invalid(at, "no device, or a place outside of its lists")
			}
		}
	}
	return nil
}

// mostCurve is the most points that a line of a curve has.
const mostCurve = 16

func longCurve(m physics.Mover) bool {
	c := m.Curve
	return c != nil && (max(len(c.Inlet), len(c.Parts)) > mostCurve || len(c.Of) > maxItems)
}

func heldRack(at, name string, r *layoutfile.Rack) error {
	if r == nil || !naming.Valid(name) {
		return invalid(at, "no rack")
	}
	serves := 0
	for _, m := range r.Manifolds {
		serves += len(m.Serves)
	}
	if max(len(r.Spots), len(r.Manifolds), serves) > maxItems {
		return invalid(at, "more than a rack may have")
	}
	seen := map[string]bool{}
	for _, s := range r.Spots {
		if !naming.Valid(s.Name) || seen[s.Name] {
			return invalid(at+"/spots", "no name of a slot, or one twice")
		}
		seen[s.Name] = true
	}
	return nil
}

// inList says whether every place that a device names is one of its lists.
func inList(d *physics.Device) bool {
	within := func(i, n int) bool { return i >= 0 && i < n }
	movers := func(list []int) bool {
		return !slices.ContainsFunc(list, func(i int) bool { return !within(i, len(d.Movers)) })
	}
	places := func(list []physics.Place, n int) bool {
		return !slices.ContainsFunc(list, func(at physics.Place) bool { return !within(at.Index, n) || !movers(at.Behind) })
	}
	streams := slices.Clone(d.Air.Streams)
	for _, c := range d.Coolant {
		streams = append(streams, c.Stream)
	}
	for _, s := range streams {
		for _, stage := range s.Stages {
			if !movers(stage.Movers) || !places(stage.Parts, len(d.Parts)) || !places(stage.Supplies, len(d.Supplies)) {
				return false
			}
		}
	}
	return len(d.Feeds) > 0 && len(d.Feeds) <= maxCords &&
		!slices.ContainsFunc(d.Supplies, func(s physics.Supply) bool { return !within(s.Feed, len(d.Feeds)) })
}

// again reads the plant's own numbers as those of a file, and puts into it what it says stands.
func (p *Plant) again() (*Plant, error) {
	var f plantForm
	data, err := json.Marshal(p)
	if err == nil {
		err = json.Unmarshal(data, &f)
	}
	if err != nil {
		return nil, invalid("", "numbers that are none of a plant")
	}
	// A hall's own room stands for its layout while it is read, as two halls of one layout may be filled differently.
	for name, h := range f.Halls {
		h.Layout = name
		f.Halls[name] = h
	}
	for name, l := range p.Loops {
		if len(l.From) > 0 {
			form := f.Loops[name]
			form.Feeds = nil
			f.Loops[name] = form
		}
	}
	for name, c := range f.Capping {
		if c.From == "" {
			c.Limit = nil
			f.Capping[name] = c
		}
	}
	r := newReader(Lookup{
		Hall:     func(name string) (*layoutfile.Hall, error) { return p.room(name) },
		Device:   func(name string) (*physics.Device, error) { return found(p.Devices, name) },
		Platform: func(name string) (*physics.Device, error) { return found(p.Platforms, name) },
		SNMP: func(name string) (*snmpfile.Table, error) {
			if t := p.SNMP[name]; t != nil {
				return t, nil
			}
			return nil, layoutfile.ErrAbsent
		},
	})
	r.Names = take.NewNames(ErrInvalid, maxNames)
	if err := r.resolve(&f); err != nil {
		return nil, err
	}
	for name, h := range r.p.Halls {
		h.Layout = p.Halls[name].Layout
		r.p.Halls[name] = h
	}
	return r.p.With(p.standing())
}

func found(m map[string]*physics.Device, name string) (*physics.Device, error) {
	if d := m[name]; d != nil {
		return d, nil
	}
	return nil, layoutfile.ErrAbsent
}

// room is the layout of a hall of a resolved plant, with the racks and pods that it has.
func (p *Plant) room(name string) (*layoutfile.Hall, error) {
	h, ok := p.Halls[name]
	if !ok {
		return nil, layoutfile.ErrAbsent
	}
	room := *h.Room
	room.Racks = map[string]*layoutfile.Rack{}
	for _, s := range room.Stands {
		k := p.Racks[s.Rack]
		if k == nil {
			return nil, invalid(take.Under("/halls", name)+"/room/stands", "a rack that the plant does not carry")
		}
		room.Racks[s.Rack] = k
	}
	room.Pods = nil
	for _, pod := range h.Pods {
		room.Pods = append(room.Pods, layoutfile.Pod{Name: pod.Name, Rows: pod.Rows, Aisle: layoutfile.Aisle{Name: pod.Aisle},
			Racks: pod.Racks})
	}
	return &room, nil
}

// standing is what a resolved plant says stands, as a caller would give it.
func (p *Plant) standing() *Stands {
	s := &Stands{Outside: p.Outside, Racks: map[string]StandRack{}, Devices: map[string]StandDevice{},
		Loops: map[string]StandLoop{}}
	for name, r := range p.Stands {
		s.Racks[name] = StandRack{At: r.Hall + "/" + stand(r.Row, r.Number), DoorFeed: r.DoorFeed, Slots: map[string]StandSlot{}}
	}
	for _, name := range slices.Sorted(maps.Keys(p.Units)) {
		u := p.Units[name]
		slot := StandSlot{Feeds: u.Feeds, Load: &u.Load, Loads: u.Loads}
		if u.Rack == "" {
			s.Devices[name] = StandDevice{Device: u.Device, Platform: u.Platform, In: u.In, Air: u.Air, StandSlot: slot}
		} else if r, ok := s.Racks[u.Rack]; ok {
			r.Slots[u.Slot] = slot
		}
	}
	for name, l := range p.Loops {
		if len(l.From)+len(l.Serves) > 0 {
			s.Loops[name] = StandLoop{From: l.From, Serves: l.Serves}
		}
	}
	return s
}
