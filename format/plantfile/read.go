// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/encoding/numbered"
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/snmpfile"
	"github.com/sineferro/roost/internal/take"
	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/roost/yamlfile"
)

// ErrInvalid is a file that reads as YAML and describes no plant there can be.
var ErrInvalid = errors.New("is not a valid plant")

// MaxBytes is the most bytes a plant's file may hold.
const MaxBytes = 64 << 10

// maxNames is the most names that the texts of a file stand for in all, as many as a large site has things.
const maxNames = 1 << 16

type reader struct {
	*take.Names
	p    *File
	hall func(name string) (*layoutfile.Hall, error)
	// rooms are the layouts that were read, and ranges what the texts of references stand for, each counted once.
	rooms  map[string]*layoutfile.Hall
	ranges map[string][]string
	// aisles are those of the halls, as hall/aisle.
	aisles map[string]bool
	// pdus is what is known of the outlets of each PDU.
	pdus map[string]*outlets
}

// Lookup is how a plant finds what it names beside its own file, each by name, or layoutfile.ErrAbsent. Device gives a
// file of devices/, and Platform the physics of a platform, nil for one that has none.
type Lookup struct {
	Hall     func(name string) (*layoutfile.Hall, error)
	Device   func(name string) (*physics.Device, error)
	Platform func(name string) (*physics.Device, error)
	// SNMP gives a table of snmp/. It may be nil where there are none.
	SNMP func(name string) (*snmpfile.Table, error)
}

// Read reads a plant. Only Hall and SNMP of the lookup are asked now; With asks the rest.
func Read(data []byte, shared *yamlfile.Reader, lookup Lookup) (*File, error) {
	var f plantForm
	r := newReader(lookup)
	file := take.File{Bytes: MaxBytes, Names: maxNames, Invalid: ErrInvalid}
	err := file.Read(data, shared, "Plant", &f, func(n *take.Names) error { r.Names = n; return r.resolve(&f) })
	if err != nil {
		return nil, err
	}
	return r.p, nil
}

func newReader(lookup Lookup) reader {
	return reader{p: &File{lookup: lookup}, hall: lookup.Hall, pdus: map[string]*outlets{},
		rooms: map[string]*layoutfile.Hall{}, ranges: map[string][]string{}, aisles: map[string]bool{}}
}

func (r *reader) resolve(f *plantForm) error {
	for _, step := range []func(*plantForm) error{r.kinds, r.feeds, r.loops, r.halls, r.cappings, r.jobs, r.probes, r.stands} {
		if err := step(f); err != nil {
			return err
		}
	}
	slices.SortFunc(r.p.Filled, func(a, b layoutfile.Filled) int { return strings.Compare(a.Place, b.Place) })
	return nil
}

// taker opens the numbers of the block at at.
func (r *reader) taker(at string) *take.Taker { return &take.Taker{Invalid: ErrInvalid, At: at} }

// keep holds err as the failure of the block of t, unless it has one already.
func keep(t *take.Taker, err error) {
	if t.Err == nil {
		t.Err = err
	}
}

// done lists what t filled in, and gives its refusal.
func (r *reader) done(t *take.Taker) error {
	for _, f := range t.Filled {
		r.p.Filled = append(r.p.Filled, layoutfile.Filled{Place: t.At[1:] + "/" + f.Place, Is: f.Is})
	}
	return t.Err
}

// from is the word for where the numbers of the block at at come from, which a block with numbers of its own has to say.
func (r *reader) from(t *take.Taker, from string, numbers bool) string {
	switch {
	case from == "" && !numbers:
	case !slices.Contains(layoutfile.FromWords, from):
		t.Fail("from", layoutfile.NoFrom)
	case from == "invented":
		r.p.Notices = append(r.p.Notices, t.At+": every number is invented")
	}
	return from
}

// kinds reads the map of a section of kinds.
func kinds[F, T any](r *reader, section string, m map[string]F, read func(t *take.Taker, f F) T) (map[string]T, error) {
	out := map[string]T{}
	for _, name := range slices.Sorted(maps.Keys(m)) {
		at := take.Under("/kinds/"+section, name)
		if !naming.Valid(name) {
			return nil, r.Refuse(at, "no name that a thing may have here")
		}
		t := r.taker(at)
		out[name] = read(t, m[name])
		if err := r.done(t); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// pair is one of a range of entries that are written alike: the i-th of n.
type pair struct {
	r    *reader
	t    *take.Taker
	i, n int
}

// of is the name that the reference under key stands for in this entry: a range pairs with that of the entry's own name.
func (p pair) of(key, text string) string {
	if !numbered.Ranged(text) {
		return text
	}
	all, ok := p.r.ranges[text]
	var err error
	if !ok {
		all, err = p.r.Of(p.t.At+"/"+key, text)
		p.r.ranges[text] = all
	}
	switch {
	case err != nil:
		keep(p.t, err)
	case len(all) == 1:
		return all[0]
	case len(all) != p.n:
		p.t.Fail(key, "a range that does not pair with that of the name")
	default:
		return all[p.i]
	}
	return ""
}

// entries reads a section whose names may have a range.
func entries[F, T any](r *reader, section string, m map[string]F,
	read func(t *take.Taker, f F, p pair) T) (map[string]T, error) {
	out := map[string]T{}
	err := take.Each(r.Names, "/"+section, m, naming.Valid, func(at string, names []string, f F) error {
		for i, name := range names {
			if _, ok := out[name]; ok {
				return r.Refuse(at, "a name that is there already")
			}
			t := r.taker(at)
			notices := len(r.p.Notices)
			out[name] = read(t, f, pair{r, t, i, len(names)})
			if i > 0 {
				r.p.Notices = r.p.Notices[:notices]
			}
			t.At = take.Under("/"+section, name)
			if t.Err != nil {
				return t.Err
			}
			if err := r.done(t); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}
