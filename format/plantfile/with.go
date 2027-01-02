// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/take"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/yamlfile"
)

// The most units that stand in a plant, and the most cords of one.
const (
	maxUnits = 1 << 16
	maxCords = 64
	// looseAir is what a thing in no hall breathes, in C, where nothing says.
	looseAir = 22
	// mains is the name by which who simulates has what cords that name no feed hang on.
	mains = "always_on"
)

// builder puts what stands into a plant.
type builder struct {
	reader
	s   *Stands
	out *Plant
	// at is the rack that stands at each hall/row/number.
	at map[string]string
	// stands has, by hall, the index of each of its stands by row/number. rackFiles, by file of a rack, and machines have what is
	// looked up in them, and filled has by rack its slots that a unit is in. All are for a plant that is resolved in a time that
	// grows with it and no faster.
	stands    map[string]map[string]int
	rackFiles map[string]*rackFile
	machines  map[*physics.Device]*machine
	filled    map[string][]string
	// own is how many feeds a unit that is worked out names itself, and where.
	own map[string]ownFeeds
}

type ownFeeds struct {
	at string
	n  int
}

type rackFile struct {
	spots     map[string]layoutfile.Spot
	manifolds map[string]manifold
}

type manifold struct {
	fedBy  string
	serves []string
	has    map[string]bool
}

// machine has the parts of a physics: whether each is drawn in watts, and those whose watts a signal would tell.
type machine struct {
	watts    map[string]bool
	told     []string
	anyShare bool // a part whose load is a share from 0 to 1
}

func (b *builder) inFile(name string) *rackFile {
	if f := b.rackFiles[name]; f != nil {
		return f
	}
	file := b.out.Racks[name]
	f := &rackFile{spots: map[string]layoutfile.Spot{}, manifolds: map[string]manifold{}}
	for _, s := range file.Spots {
		f.spots[s.Name] = s
	}
	for _, m := range file.Manifolds {
		has := map[string]bool{}
		for _, slot := range m.Serves {
			has[slot] = true
		}
		if _, ok := f.manifolds[m.Name]; !ok {
			f.manifolds[m.Name] = manifold{m.FedBy, m.Serves, has}
		}
	}
	b.rackFiles[name] = f
	return f
}

func (b *builder) partsOf(d *physics.Device) *machine {
	if m := b.machines[d]; m != nil {
		return m
	}
	m := &machine{watts: map[string]bool{}}
	for i := range d.Parts {
		p := &d.Parts[i]
		m.watts[p.Name] = p.Idle == 0 && p.Busy == 1
		m.anyShare = m.anyShare || !m.watts[p.Name]
		if p.Load != "" && m.watts[p.Name] {
			m.told = append(m.told, p.Name)
		}
	}
	b.machines[d] = m
	return m
}

// toldOutside says whether u is told from outside, so that nothing in it is worked out.
func (b *builder) toldOutside(d *physics.Device) bool { return b.s.Outside && !d.Silent }

// With is the plant with s standing in it, or with what the file says where s is nil. What s says replaces the file's
// whole. It is refused where it does not fit the plant, and where there is nothing that stands.
func (p *File) With(s *Stands) (*Plant, error) {
	if s == nil {
		s = p.Stands
	}
	b := builder{reader: newReader(p.lookup), s: s, at: map[string]string{}, stands: map[string]map[string]int{},
		rackFiles: map[string]*rackFile{}, machines: map[*physics.Device]*machine{},
		filled: map[string][]string{}, own: map[string]ownFeeds{}}
	b.p = p
	b.Names = take.NewNames(ErrInvalid, maxNames)
	if s == nil || len(s.Racks)+len(s.Devices) == 0 {
		return nil, b.Refuse("/stands", "nothing stands: the file has no racks or devices, and the caller gives none")
	}
	b.out = &Plant{APIVersion: yamlfile.APIVersion, Kind: "Plant", Outside: s.Outside, Kinds: p.Kinds,
		Feeds: p.Feeds, PDUs: p.PDUs, Loops: map[string]PlantLoop{}, Halls: map[string]PlantHall{}, Capping: p.Capping,
		Jobs: p.Jobs, Probes: p.Probes, SNMP: p.SNMP, Stands: map[string]PlacedRack{}, Units: map[string]Unit{},
		Racks: map[string]*layoutfile.Rack{}, Platforms: map[string]*physics.Device{}, Devices: map[string]*physics.Device{},
		Filled: slices.Clone(p.Filled)}
	for name, l := range p.Loops {
		l.Feeds, l.ChillerFeeds = slices.Clone(l.Feeds), slices.Clone(l.ChillerFeeds)
		b.out.Loops[name] = PlantLoop{Loop: l}
	}
	for _, step := range []func() error{b.racks, b.loose, b.coolant, b.cords, b.outlets, b.pumps, b.fill, b.named} {
		if err := step(); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(b.out.Filled, func(a, c layoutfile.Filled) int { return strings.Compare(a.Place, c.Place) })
	return b.out, nil
}

// racks places the racks and fills their slots.
func (b *builder) racks() error {
	for _, name := range slices.Sorted(maps.Keys(b.s.Racks)) {
		stand, at := b.s.Racks[name], take.Under("/stands/racks", name)
		if !naming.Valid(name) {
			return b.Refuse(at, "no name that a thing may have here")
		}
		parts := strings.Split(stand.At, "/")
		if len(parts) != 3 {
			return b.Refuse(at+"/at", "not hall/row/number")
		}
		hall, known := b.p.Halls[parts[0]]
		if !known {
			return b.Refuse(at+"/at", "no hall of the plant")
		}
		stands := b.stands[parts[0]]
		if stands == nil {
			stands = map[string]int{}
			for i, s := range slices.Backward(hall.Room.Stands) {
				stands[s.Row+"/"+strconv.Itoa(s.Number)] = i
			}
			b.stands[parts[0]] = stands
		}
		i, there := stands[parts[1]+"/"+parts[2]]
		if !there {
			return b.Refuse(at+"/at", "no stand of the hall")
		}
		if b.at[stand.At] != "" {
			return b.Refuse(at+"/at", "two racks at one stand")
		}
		b.at[stand.At] = name
		s := hall.Room.Stands[i]
		file := hall.Room.Racks[s.Rack]
		b.out.Racks[s.Rack] = file
		b.out.Stands[name] = PlacedRack{Hall: parts[0], Row: s.Row, Number: s.Number, Rack: s.Rack}
		if err := b.slots(at, name, stand, file); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) slots(at, rack string, stand StandRack, file *layoutfile.Rack) error {
	// The slots that are said, or else all: a rack of a large site may have many more than are filled.
	names := slices.Sorted(maps.Keys(stand.Slots))
	if stand.Slots == nil {
		for _, s := range file.Spots {
			if s.Platform != "" || s.Device != "" {
				names = append(names, s.Name)
			}
		}
	}
	spots := b.inFile(b.out.Stands[rack].Rack).spots
	for _, name := range names {
		spot, ok := spots[name]
		switch {
		case !ok:
			return b.Refuse(at+"/slots", "a slot that the rack does not have")
		case spot.Platform == "" && spot.Device == "":
			return b.Refuse(at+"/slots", "a slot that nothing can stand in")
		}
		u := Unit{Rack: rack, Slot: name, Platform: spot.Platform, Device: spot.Device}
		if err := b.unit(take.Under(at+"/slots", name), rack+"/"+name, u, stand.Slots[name], stand.Feeds); err != nil {
			return err
		}
		b.filled[rack] = append(b.filled[rack], name)
	}
	door := b.out.Stands[rack]
	switch fans := file.Door != nil && file.Door.Physics != nil && file.Door.Physics.Fans > 0; {
	case fans:
		door.DoorFeed = stand.DoorFeed
		if door.DoorFeed == "" && len(stand.Feeds) > 0 {
			door.DoorFeed = stand.Feeds[0]
		}
		b.out.Stands[rack] = door
	case stand.DoorFeed != "":
		return b.Refuse(at+"/doorFeed", "no door with fans")
	}
	return nil
}

// loose adds what stands in no rack.
func (b *builder) loose() error {
	for _, name := range slices.Sorted(maps.Keys(b.s.Devices)) {
		d, at := b.s.Devices[name], take.Under("/stands/devices", name)
		switch {
		case !naming.Valid(name):
			return b.Refuse(at, "no name that a thing may have here")
		case b.s.Racks[name].At != "":
			return b.Refuse(at, "there is a rack of that name as well")
		case (d.Device == "") == (d.Platform == ""):
			return b.Refuse(at, "it is a device or a platform")
		case d.In != "" && d.Air != nil:
			return b.Refuse(at+"/air", "the hall that it is in has the air")
		}
		u := Unit{Platform: d.Platform, Device: d.Device, In: d.In}
		if d.In == "" {
			t := b.taker("/stands/devices/" + name)
			v := t.May("air", d.Air, looseAir, coldest, hottest)
			u.Air = &v
			for _, f := range t.Filled {
				b.out.Filled = append(b.out.Filled, layoutfile.Filled{Place: t.At[1:] + "/" + f.Place, Is: f.Is})
			}
			if t.Err != nil {
				return t.Err
			}
		} else if _, ok := b.p.Halls[d.In]; !ok {
			return b.Refuse(at+"/in", "no hall of the plant")
		}
		if err := b.unit(at, name, u, d.StandSlot, nil); err != nil {
			return err
		}
	}
	return nil
}

// physicsOf finds the physics of a unit, each kind once.
func (b *builder) physicsOf(at string, u Unit) (*physics.Device, error) {
	held, find, name := b.out.Devices, b.p.lookup.Device, u.Device
	if u.Platform != "" {
		held, find, name = b.out.Platforms, b.p.lookup.Platform, u.Platform
	}
	if d := held[name]; d != nil {
		return d, nil
	}
	if !naming.Valid(name) {
		return nil, b.Refuse(at, "no name of a platform or a device")
	}
	d, err := find(name)
	switch {
	case errors.Is(err, layoutfile.ErrAbsent):
		return nil, b.Refuse(at, "a platform or a device that the roost does not have")
	case err != nil:
		return nil, err
	case d == nil:
		return nil, b.Refuse(at, "a platform that says nothing of its physics")
	}
	held[name] = d
	return d, nil
}

// unit adds the unit name, which is fed as slot says, and where that names no feeds by those of its rack.
func (b *builder) unit(at, name string, u Unit, slot StandSlot, ofRack []string) error {
	if len(b.out.Units) >= maxUnits {
		return b.Refuse("/stands", "more units than a plant may have")
	}
	d, err := b.physicsOf(at, u)
	if err != nil {
		return err
	}
	if len(d.Coolant) > maxCords {
		return b.Refuse(at, "more circuits of coolant than a thing may have")
	}
	feeds := slot.Feeds
	if len(feeds) == 0 {
		feeds = ofRack
	}
	// cords takes away what of these nothing hangs on, once it is said which pumps are in what.
	cords := max(len(d.Feeds), len(feeds))
	if cords > maxCords {
		return b.Refuse(at+"/feeds", "more cords than a thing may have")
	}
	if !b.toldOutside(d) {
		b.own[name] = ownFeeds{at, len(slot.Feeds)}
	}
	u.Feeds = make([]string, cords)
	for i := range u.Feeds {
		if len(feeds) > 0 {
			u.Feeds[i] = feeds[i%len(feeds)]
		}
	}
	u.Load = 1
	if v := slot.Load; v != nil {
		if !(*v >= 0 && *v <= 1) {
			return b.Refuse(at+"/load", "not from 0 to 1")
		}
		u.Load = *v
	}
	if err := b.loads(at, &u, d, slot.Loads); err != nil {
		return err
	}
	b.out.Units[name] = u
	return nil
}

// loads gives u the watts of the parts that a signal would tell, which only a unit that nobody tells states.
func (b *builder) loads(at string, u *Unit, d *physics.Device, loads map[string]float64) error {
	var told []string
	if !b.s.Outside {
		told = b.partsOf(d).told
	}
	for _, name := range told {
		v, ok := loads[name]
		if !ok || !(v >= 0 && v <= mostAmount) {
			return b.Refuse(at+"/loads", "a part whose draw only a signal tells needs its watts here, from 0")
		}
	}
	if len(told) != len(loads) {
		return b.Refuse(at+"/loads", "watts of what is no part whose draw nobody tells")
	}
	if len(told) > 0 {
		u.Loads = maps.Clone(loads)
	}
	return nil
}

// cords leaves each unit that is worked out the feeds that something hangs on: its own cords, and the pumps that are in it.
// It refuses a unit that names more of its own.
func (b *builder) cords() error {
	pumps := map[string]int{} // by unit, the most of one loop
	for _, l := range b.out.Loops {
		n := b.out.Kinds.Loops[l.Kind].Pumps
		for i, from := range l.From {
			pumps[from] = max(pumps[from], (n-i+len(l.From)-1)/len(l.From))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(b.own)) {
		u, own := b.out.Units[name], b.own[name]
		keep := min(len(u.Feeds), max(len(b.out.Physics(u).Feeds), pumps[name]))
		if own.n > keep {
			return b.Refuse(own.at+"/feeds", "more feeds than it has cords or pumps")
		}
		u.Feeds = u.Feeds[:keep:keep]
		b.out.Units[name] = u
	}
	return nil
}

// served is what a loop may serve: a unit, or a manifold or the door of a rack that stands. It gives the units that it is.
func (b *builder) served(name string) (units []string, door string, ok bool) {
	if _, ok := b.out.Units[name]; ok {
		return []string{name}, "", true
	}
	rack, part, _ := strings.Cut(name, "/")
	placed, ok := b.out.Stands[rack]
	if !ok {
		return nil, "", false
	}
	if part == layoutfile.DoorName {
		return nil, rack, b.out.Racks[placed.Rack].Door != nil
	}
	m, ok := b.inFile(placed.Rack).manifolds[part]
	if !ok {
		return nil, "", false
	}
	// The shorter of the two lists is gone through.
	if filled := b.filled[rack]; len(filled) < len(m.serves) {
		for _, slot := range filled {
			if m.has[slot] {
				units = append(units, rack+"/"+slot)
			}
		}
		return units, "", true
	}
	for _, slot := range m.serves {
		if _, ok := b.out.Units[rack+"/"+slot]; ok {
			units = append(units, rack+"/"+slot)
		}
	}
	return units, "", true
}

// fedBy is the unit that feeds the manifold name, "" for one fed from outside, and false where its slot is empty.
func (b *builder) fedBy(name string) (string, bool) {
	rack, part, _ := strings.Cut(name, "/")
	placed, ok := b.out.Stands[rack]
	if !ok {
		return "", true
	}
	if m := b.inFile(placed.Rack).manifolds[part]; m.fedBy != "" {
		_, there := b.out.Units[rack+"/"+m.fedBy]
		return rack + "/" + m.fedBy, there
	}
	return "", true
}

// coolant puts the loops on what they serve.
func (b *builder) coolant() error {
	on := map[string][]string{} // by unit, the loops that serve it, in the order of their names
	for _, name := range slices.Sorted(maps.Keys(b.s.Loops)) {
		of, at := b.s.Loops[name], take.Under("/stands/loops", name)
		l, ok := b.out.Loops[name]
		if !ok {
			return b.Refuse(at, "no loop of the plant")
		}
		l.From, l.Serves = slices.Clone(of.From), slices.Clone(of.Serves)
		slices.Sort(l.Serves)
		if len(slices.Compact(slices.Clone(l.Serves))) != len(l.Serves) {
			return b.Refuse(at+"/serves", "a name twice")
		}
		from := map[string]bool{}
		for _, served := range l.Serves {
			units, door, ok := b.served(served)
			if !ok {
				return b.Refuse(at+"/serves", "no manifold, door or unit that stands")
			}
			for _, u := range units {
				if l := on[u]; len(l) == 0 || l[len(l)-1] != name {
					on[u] = append(on[u], name)
				}
			}
			if door != "" {
				placed := b.out.Stands[door]
				if placed.DoorLoop != "" {
					return b.Refuse(at+"/serves", "a door on two loops")
				}
				placed.DoorLoop = name
				b.out.Stands[door] = placed
			}
			if len(of.From) == 0 {
				unit, there := b.fedBy(served)
				if !there {
					return b.Refuse(at+"/serves", "the unit that feeds the manifold is not there")
				}
				if unit != "" && !from[unit] {
					from[unit] = true
					l.From = append(l.From, unit)
				}
			}
		}
		for _, from := range l.From {
			if _, ok := b.out.Units[from]; !ok {
				return b.Refuse(at+"/from", "no unit that stands")
			}
		}
		b.out.Loops[name] = l
	}
	for _, name := range slices.Sorted(maps.Keys(b.out.Stands)) {
		placed := b.out.Stands[name]
		door := b.out.Racks[placed.Rack].Door
		if door != nil && door.Physics != nil && placed.DoorLoop == "" {
			return b.Refuse(take.Under("/stands/racks", name), "no loop serves its cooled door")
		}
	}
	return b.circuits(on)
}

// circuits gives each circuit of a unit its loop: the only one that serves it, or else one each, in the order of their names.
func (b *builder) circuits(on map[string][]string) error {
	uncooled := map[string][]string{} // by loop
	for _, name := range slices.Sorted(maps.Keys(b.out.Units)) {
		u := b.out.Units[name]
		n, loops := len(b.out.Physics(u).Coolant), on[name]
		switch {
		case n == 0:
			for _, loop := range loops {
				uncooled[loop] = append(uncooled[loop], name)
			}
			continue
		case len(loops) == n:
			u.Loops = loops
		case len(loops) == 1:
			u.Loops = slices.Repeat(loops, n)
		default:
			return b.Refuse("/stands/loops", name+" has "+strconv.Itoa(n)+" circuits of coolant, and "+
				strconv.Itoa(len(loops))+" loops serve it")
		}
		b.out.Units[name] = u
	}
	for _, loop := range slices.Sorted(maps.Keys(uncooled)) {
		b.out.Notices = append(b.out.Notices, "/stands/loops/"+loop+": takes no heat from "+some(uncooled[loop])+
			", which have no circuit of coolant")
	}
	return nil
}

// cordRef is a place that a cord names a feed at.
type cordRef struct {
	at   string
	name *string
}

// outlets holds every reference to a feed to the outlets of the PDUs, and then gives each cord that names a PDU an outlet of
// it that is free.
func (b *builder) outlets() error {
	for name, p := range b.out.PDUs {
		b.pdus[name] = b.out.Kinds.PDUs[p.Kind].empty()
	}
	var cords []cordRef
	claim := func(at string, name *string, mode int) error {
		if b.pdus[*name] != nil && mode&anyCord != 0 {
			cords = append(cords, cordRef{at, name})
		}
		return b.ref(at, *name, mode)
	}
	for _, name := range slices.Sorted(maps.Keys(b.out.Feeds)) {
		f := b.out.Feeds[name]
		if err := claim("/feeds/"+name+"/on", &f.On, source); err != nil {
			return err
		}
		if f.Transfer != nil {
			if err := claim("/feeds/"+name+"/transfer/other", &f.Transfer.Other, source); err != nil {
				return err
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(b.out.PDUs)) {
		on := b.out.PDUs[name].On
		if err := claim("/pdus/"+name+"/on", &on, source); err != nil {
			return err
		}
	}
	for _, hall := range slices.Sorted(maps.Keys(b.p.Halls)) {
		units := b.p.Halls[hall].AirHandlers
		for _, name := range slices.Sorted(maps.Keys(units)) {
			feed := units[name].Feed
			if err := claim("/halls/"+hall+"/airHandlers/"+name+"/feed", &feed, source); err != nil {
				return err
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(b.out.Loops)) {
		l := b.out.Loops[name]
		if len(l.From) > 0 {
			if len(l.Feeds) > 0 {
				return b.Refuse("/loops/"+name+"/feeds", "its pumps hang on what feeds the units that they are in")
			}
		} else {
			for i := range l.Feeds {
				if err := claim(fmt.Sprintf("/loops/%s/feeds/%d", name, i), &l.Feeds[i], cord); err != nil {
					return err
				}
			}
		}
		for i := range l.ChillerFeeds {
			if err := claim(fmt.Sprintf("/loops/%s/chillerFeeds/%d", name, i), &l.ChillerFeeds[i], cord); err != nil {
				return err
			}
		}
		b.out.Loops[name] = l
	}
	for _, name := range slices.Sorted(maps.Keys(b.out.Units)) {
		feeds := b.out.Units[name].Feeds
		for i := range feeds {
			if err := claim("/units/"+name+"/feeds", &feeds[i], cord); err != nil {
				return err
			}
		}
	}
	doors := map[string]*string{}
	for _, name := range slices.Sorted(maps.Keys(b.out.Stands)) {
		feed := b.out.Stands[name].DoorFeed
		doors[name] = &feed
		if err := claim("/stands/racks/"+name+"/doorFeed", doors[name], cord); err != nil {
			return err
		}
	}
	// Only now, as the outlets that are named outright are all taken.
	for _, c := range cords {
		*c.name += "/" + strconv.Itoa(b.pdus[*c.name].plug())
	}
	for name, feed := range doors {
		placed := b.out.Stands[name]
		placed.DoorFeed = *feed
		b.out.Stands[name] = placed
	}
	return nil
}

// pumps gives the pumps that are in units the feeds of those: by turns the units, and then their cords.
func (b *builder) pumps() error {
	for name, l := range b.out.Loops {
		if len(l.From) == 0 {
			continue
		}
		pumps := b.out.Kinds.Loops[l.Kind].Pumps
		l.Feeds = make([]string, pumps)
		for i := range l.Feeds {
			from := b.out.Units[l.From[i%len(l.From)]].Feeds
			l.Feeds[i] = from[i/len(l.From)%len(from)]
		}
		b.out.Loops[name] = l
	}
	return nil
}

// some joins the first few names, and says how many more there are.
func some(names []string) string {
	const shown = 8
	if len(names) <= shown {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:shown], ", ") + " and " + strconv.Itoa(len(names)-shown) + " more"
}
