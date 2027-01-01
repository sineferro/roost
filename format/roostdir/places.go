// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"cmp"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/yamlfile"
)

// racks and halls are the layout's directories of what machines stand in: a rack names platforms, and a hall names racks.
const (
	racks = "racks"
	halls = "halls"
)

// The most racks and halls of a roost.
var maxRacks, maxHalls = 256, 64

// Layout is where the parts of the machines of the platform tree are, nil for a tree that does not say.
func (r *Roost) Layout(tree string) (*layoutfile.Machine, error) {
	label := platforms + "/" + tree
	if ok, err := kind(r.root, label, label); err != nil {
		return nil, err
	} else if !ok {
		return nil, refused(label, yamlfile.ErrMissing)
	}
	l, err := r.tree(tree)
	if err != nil {
		return nil, err
	}
	return layoutOf(l.platforms), nil
}

// layoutOf is the layout of a tree, which is the same at each of its bundles.
func layoutOf(pls []*platform.Platform) *layoutfile.Machine { return pls[0].Layout }

// Rack is the rack named name, read from its file, from the layouts of the platforms that it names and from its devices.
func (r *Roost) Rack(name string) (*layoutfile.Rack, error) {
	return place(r, racks, name, func(data []byte, theirs *error) (*layoutfile.Rack, error) {
		return layoutfile.ReadRack(data, nil, below(theirs, func(tree string) (*layoutfile.Machine, error) {
			label := platforms + "/" + tree
			if ok, err := kind(r.root, label, label); err != nil {
				return nil, err
			} else if !ok {
				return nil, layoutfile.ErrAbsent
			}
			return r.Layout(tree)
		}), below(theirs, func(device string) (bool, error) {
			if _, err := r.root.Lstat(devices + "/" + device + ".yaml"); err != nil {
				return false, layoutfile.ErrAbsent
			}
			d, err := r.Device(device)
			if err != nil {
				return false, err
			}
			return len(d.Coolant) > 0, nil
		}))
	})
}

// Hall is the hall named name, read from its file and from the racks that it names.
func (r *Roost) Hall(name string) (*layoutfile.Hall, error) {
	return place(r, halls, name, func(data []byte, theirs *error) (*layoutfile.Hall, error) {
		return layoutfile.ReadHall(data, nil, below(theirs, func(rack string) (*layoutfile.Rack, error) {
			if _, err := r.root.Lstat(racks + "/" + rack + ".yaml"); err != nil {
				return nil, layoutfile.ErrAbsent
			}
			return r.Rack(rack)
		}))
	})
}

// place is the file name of the directory dir, read with read. What below refuses of a file that this one names is that
// file's refusal, and not one of this.
func place[T any](r *Roost, dir, name string, read func(data []byte, theirs *error) (*T, error)) (*T, error) {
	if !naming.Valid(name) {
		return nil, refused(dir, yamlfile.ErrMissing)
	}
	if _, err := kind(r.root, dir, dir); err != nil {
		return nil, err
	}
	var theirs error
	v, err := one(r, dir, name, layoutfile.MaxBytes, func(data []byte) (*T, error) { return read(data, &theirs) })
	return v, cmp.Or(theirs, err)
}

// below is f, which keeps in theirs the first that it refuses of what it reads.
func below[B any](theirs *error, f func(string) (B, error)) func(string) (B, error) {
	return func(name string) (B, error) {
		b, err := f(name)
		if err != layoutfile.ErrAbsent { //nolint:errorlint // the very one
			*theirs = cmp.Or(*theirs, err)
		}
		return b, err
	}
}

// checkPlaces reads every rack and every hall, each held to what it names, wet saying of the devices which have coolant, and
// returns what they and the layouts of the trees have that is probably a mistake.
func (r *Roost) checkPlaces(trees []string, loads map[string]*loaded, wet map[string]bool) (notices []string, err error) {
	tell := func(file string, says []string) {
		for _, s := range says {
			notices = append(notices, file+": "+s)
		}
	}
	for _, name := range trees {
		if m := layoutOf(loads[name].platforms); m != nil {
			tell(platforms+"/"+name+"/layout.yaml", m.Notices)
		}
	}
	held := map[string]*layoutfile.Rack{}
	nodes := nodeReader(maxRoostNodes)
	err = each(r, racks, maxRacks, layoutfile.MaxBytes, maxRacks*layoutfile.MaxBytes, nodes,
		func(data []byte, shared *yamlfile.Reader) (*layoutfile.Rack, error) {
			return layoutfile.ReadRack(data, shared, func(tree string) (*layoutfile.Machine, error) {
				if loads[tree] == nil {
					return nil, layoutfile.ErrAbsent
				}
				return layoutOf(loads[tree].platforms), nil
			}, func(device string) (bool, error) {
				coolant, ok := wet[device]
				if !ok {
					return false, layoutfile.ErrAbsent
				}
				return coolant, nil
			})
		}, func(name string, k *layoutfile.Rack) error {
			held[name] = k
			tell(racks+"/"+name+".yaml", k.Notices)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = each(r, halls, maxHalls, layoutfile.MaxBytes, maxHalls*layoutfile.MaxBytes, nodes,
		func(data []byte, shared *yamlfile.Reader) (*layoutfile.Hall, error) {
			return layoutfile.ReadHall(data, shared, func(rack string) (*layoutfile.Rack, error) {
				if held[rack] == nil {
					return nil, layoutfile.ErrAbsent
				}
				return held[rack], nil
			})
		}, func(name string, h *layoutfile.Hall) error {
			tell(halls+"/"+name+".yaml", h.Notices)
			return nil
		})
	return notices, err
}
