// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"github.com/sineferro/roost/format/snmpfile"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/yamlfile"
)

// plants is the layout's directory of what feeds and cools a site.
const plants = "plants"

// The most plants of a roost.
var maxPlants = 64

// Plant is the plant name resolved, with instead standing in it, or what its file says where instead is nil.
func (r *Roost) Plant(name string, instead *plantfile.Stands) (*plantfile.Plant, error) {
	if !naming.Valid(name) {
		return nil, refused(plants, yamlfile.ErrMissing)
	}
	if _, err := kind(r.root, plants, plants); err != nil {
		return nil, err
	}
	var theirs error
	file, err := one(r, plants, name, plantfile.MaxBytes, func(data []byte) (*plantfile.File, error) {
		return plantfile.Read(data, nil, r.plantLookup(&theirs))
	})
	if theirs != nil {
		return nil, theirs
	}
	if err != nil {
		return nil, err
	}
	p, err := file.With(instead)
	switch {
	case theirs != nil:
		return nil, theirs
	case err != nil:
		return nil, refused(plants+"/"+name+".yaml", err)
	}
	return p, nil
}

// plantLookup finds what a plant names in the roost, and keeps in theirs the first that another file refuses.
func (r *Roost) plantLookup(theirs *error) plantfile.Lookup {
	there := func(name string) error {
		if _, err := r.root.Lstat(name); err != nil {
			return layoutfile.ErrAbsent
		}
		return nil
	}
	return plantfile.Lookup{
		Hall: below(theirs, func(name string) (*layoutfile.Hall, error) {
			if err := there(halls + "/" + name + ".yaml"); err != nil {
				return nil, err
			}
			return r.Hall(name)
		}),
		Device: below(theirs, func(name string) (*physics.Device, error) {
			if err := there(devices + "/" + name + ".yaml"); err != nil {
				return nil, err
			}
			return r.Device(name)
		}),
		Platform: below(theirs, func(name string) (*physics.Device, error) {
			if err := there(platforms + "/" + name); err != nil {
				return nil, err
			}
			l, err := r.tree(name)
			if err != nil {
				return nil, err
			}
			return l.platforms[0].Physics, nil
		}),
		SNMP: below(theirs, func(name string) (*snmpfile.Table, error) {
			if err := there(snmpTables + "/" + name + ".yaml"); err != nil {
				return nil, err
			}
			return r.SNMPTable(name)
		}),
	}
}

// checkPlants reads every plant and resolves those that say what stands, and returns what they have that is probably a mistake.
func (r *Roost) checkPlants() (notices []string, err error) {
	var theirs error
	lookup := r.plantLookup(&theirs)
	// Each hall, device and platform is found once for all plants.
	lookup.Hall, lookup.Device = once(lookup.Hall), once(lookup.Device)
	lookup.Platform, lookup.SNMP = once(lookup.Platform), once(lookup.SNMP)
	err = each(r, plants, maxPlants, plantfile.MaxBytes, maxPlants*plantfile.MaxBytes, nodeReader(maxRoostNodes),
		func(data []byte, shared *yamlfile.Reader) (*plantfile.File, error) {
			return plantfile.Read(data, shared, lookup)
		}, func(name string, file *plantfile.File) error {
			label := plants + "/" + name + ".yaml"
			says := slices.Clone(file.Notices)
			if file.Stands == nil {
				says = append(says, "/stands: left out, so it runs only where a caller says what stands")
			} else {
				p, err := file.With(nil)
				if err != nil {
					return refused(label, err)
				}
				says = append(says, unnamed(file, p)...)
				says = append(append(says, p.Notices...), apart(p)...)
			}
			for _, s := range says {
				notices = append(notices, label+": "+s)
			}
			return nil
		})
	if theirs != nil {
		return nil, theirs
	}
	return notices, err
}

func once[T any](find func(string) (T, error)) func(string) (T, error) {
	type found struct {
		v   T
		err error
	}
	held := map[string]found{}
	return func(name string) (T, error) {
		f, ok := held[name]
		if !ok {
			f.v, f.err = find(name)
			held[name] = f
		}
		return f.v, f.err
	}
}

// The J/(m3 K) of the coolant of a loop, by which a simulator works out what hangs on it.
var coolantHolds = map[string]float64{"water": 4.17e6, "pg25": 4.053e6}

// apart tells of the circuits whose own capacity, which holds for a machine alone, is not that of the loop that they are on.
func apart(p *plantfile.Plant) (says []string) {
	for _, u := range p.Units {
		d, of := p.Physics(u), devices+"/"+u.Device
		if u.Platform != "" {
			of = platforms + "/" + u.Platform
		}
		for i, loop := range u.Loops {
			holds, c := coolantHolds[p.Kinds.Loops[p.Loops[loop].Kind].Coolant], d.Coolant[i]
			if math.Abs(c.Capacity-holds) > holds/100 {
				says = append(says, "/loops/"+loop+": its coolant holds "+strconv.FormatFloat(holds, 'f', -1, 64)+
					" J/(m3 K), over 1 % from the capacity of the circuit "+c.Name+" of "+of)
			}
		}
	}
	slices.Sort(says)
	return slices.Compact(says)
}

// unnamed tells of the racks of the halls of a plant that nothing of its stands is at.
func unnamed(file *plantfile.File, p *plantfile.Plant) (says []string) {
	for _, hall := range slices.Sorted(maps.Keys(file.Halls)) {
		var left []string
		for _, s := range file.Halls[hall].Room.Stands {
			if !slices.ContainsFunc(p.Halls[hall].Room.Stands, func(o layoutfile.Stand) bool {
				return o.Row == s.Row && o.Number == s.Number
			}) {
				left = append(left, stood(s))
			}
		}
		if len(left) > 0 {
			says = append(says, "/stands: nothing is said to stand at "+some(left)+" of the hall "+hall)
		}
	}
	return says
}

func stood(s layoutfile.Stand) string { return s.Row + "/" + strconv.Itoa(s.Number) }

// some joins the first few names, and says how many more there are.
func some(names []string) string {
	const shown = 8
	if len(names) <= shown {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:shown], ", ") + " and " + strconv.Itoa(len(names)-shown) + " more"
}
