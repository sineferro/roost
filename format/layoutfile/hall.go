// SPDX-License-Identifier: BSD-3-Clause

package layoutfile

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/sineferro/libhootl/encoding/numbered"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/yamlfile"
)

// The sides of a hall's plan, and no directions of the compass.
const (
	North = "north"
	South = "south"
	East  = "east"
	West  = "west"
)

// What an aisle may contain.
const (
	Hot  = "hot"
	Cold = "cold"
)

// Hall is what a Hall comes to.
type Hall struct {
	// From says where the numbers come from, by the weakest of them, and After is a link to that.
	From  string     `json:"from"`
	After string     `json:"after,omitempty"`
	Size  [3]float64 `json:"size"`
	// Stands are the racks, by row and number.
	Stands []Stand `json:"stands"`
	// Aisles are the contained ones, by name. All else is one open room.
	Aisles []Aisle `json:"aisles,omitempty"`
	// Notices are what is allowed and is probably a mistake.
	Notices []string `json:"-"`
}

// Stand is a rack in a hall.
type Stand struct {
	Row string `json:"row"`
	// Number is its place in the row, from 1 at the west or the south end.
	Number int    `json:"number"`
	Rack   string `json:"rack"`
	Box
	// Faces is the side of the hall that the front of the rack looks to.
	Faces string `json:"faces"`
	// FrontAisle and RearAisle are the contained aisles that the two sides of the rack stand at, "" for the open room.
	FrontAisle string `json:"frontAisle,omitempty"`
	RearAisle  string `json:"rearAisle,omitempty"`
}

// Air is where a machine in the rack takes its air from and where it blows it to: each the name of an aisle, "" for the open
// room.
func (s *Stand) Air(spot *Spot) (in, out string) {
	if spot.Breathes == Rear {
		return s.RearAisle, s.FrontAisle
	}
	return s.FrontAisle, s.RearAisle
}

// Aisle is a contained space between two rows.
type Aisle struct {
	Name string `json:"name"`
	// Contains is Hot between two rears, and Cold between two fronts.
	Contains string    `json:"contains"`
	Rows     [2]string `json:"rows"`
	// Box is the space between the rows where both stand along it, as high as the highest rack of the two.
	Box
}

type hallForm struct {
	Head   head                 `yaml:",inline"`
	Rows   map[string]rowForm   `yaml:"rows"`
	Aisles map[string]aisleForm `yaml:"aisles"`
}

type rowForm struct {
	At    []float64         `yaml:"at"`
	Step  []float64         `yaml:"step"`
	Faces string            `yaml:"faces"`
	Racks map[string]string `yaml:"racks"`
	Gap   float64           `yaml:"gap"`
}

type aisleForm struct {
	Contains string   `yaml:"contains"`
	Rows     []string `yaml:"rows"`
}

// ReadHall reads a Hall. rack gives a rack by its name, or ErrAbsent.
func ReadHall(data []byte, shared *yamlfile.Reader, rack func(name string) (*Rack, error)) (*Hall, error) {
	var f hallForm
	r := hallReader{h: &Hall{Stands: []Stand{}}, rack: rack, racks: map[string]*Rack{}, rows: map[string]*row{}}
	if err := read(data, shared, "Hall", &f, func(n *names) error { r.names = n; return r.resolve(&f) }); err != nil {
		return nil, err
	}
	return r.h, nil
}

type hallReader struct {
	*names
	h     *Hall
	rack  func(name string) (*Rack, error)
	racks map[string]*Rack
	rows  map[string]*row
}

// row is a row of racks: the box around all of it, the side that it faces, and the aisles in front of it and behind it, none of
// which meets another along it.
type row struct {
	Box
	faces       string
	front, rear []Aisle
}

// at is the one of aisles that a rack in box stands at, "" for none: of two, the one that it has more of.
func (w *row) at(aisles []Aisle, box Box) (name string) {
	along, _ := axes(w.faces)
	most := 0.0
	for _, a := range aisles {
		if shared := box.shared(a.Box, along); shared >= slack && shared > most {
			name, most = a.Name, shared
		}
	}
	return name
}

func (r *hallReader) resolve(f *hallForm) error {
	h := r.h
	var err error
	if h.Size, err = f.Head.check(); err != nil {
		return err
	}
	h.From, h.After = f.Head.From, f.Head.After
	if f.Rows == nil {
		return refuse("/rows", "left out: a hall with nothing in it says {}")
	}
	if err := each(r.names, "/rows", f.Rows, naming.Valid, r.row); err != nil {
		return err
	}
	slices.SortFunc(h.Stands, func(a, b Stand) int {
		return cmp.Or(cmp.Compare(a.Row, b.Row), cmp.Compare(a.Number, b.Number))
	})
	if err := each(r.names, "/aisles", f.Aisles, naming.Valid, r.aisles); err != nil {
		return err
	}
	for i := range h.Stands {
		s := &h.Stands[i]
		w := r.rows[s.Row]
		s.FrontAisle, s.RearAisle = w.at(w.front, s.Box), w.at(w.rear, s.Box)
	}
	r.astray()
	return nil
}

// row places the rows names of the entry at at, one a step from the other.
func (r *hallReader) row(at string, names []string, f rowForm) error {
	if err := numbersAt(at+"/at", f.At, 2, 0); err != nil {
		return err
	}
	step := f.Step
	switch {
	case len(names) == 1 && step != nil:
		return refuse(at+"/step", "a step, and one row")
	case len(names) == 1:
		step = []float64{0, 0}
	default:
		if err := numbersAt(at+"/step", step, 2, -maxLength); err != nil {
			return err
		}
	}
	if !slices.Contains([]string{North, South, East, West}, f.Faces) {
		return refuse(at+"/faces", "none of north, south, east and west")
	}
	if !(f.Gap >= 0 && f.Gap <= maxLength) {
		return refuse(at+"/gap", "a length out of range")
	}
	racks, err := r.numbers(at+"/racks", f.Racks)
	if err != nil {
		return err
	}
	for i, name := range names {
		w := &row{faces: f.Faces}
		w.At = [3]float64{thousandth(f.At[0] + float64(i)*step[0]), 0, thousandth(f.At[1] + float64(i)*step[1])}
		if err := r.stand(at, name, w, racks, f.Gap); err != nil {
			return err
		}
		r.rows[name] = w
	}
	return nil
}

// numbers are the names of the racks of a row, in the order of their numbers.
func (r *hallReader) numbers(at string, rows map[string]string) ([]string, error) {
	byNumber := map[int]string{}
	isNumber := func(s string) bool { n, ok := numbered.Number(s); return ok && n > 0 }
	err := each(r.names, at, rows, isNumber, func(at string, numbers []string, rack string) error {
		if r.racks[rack] == nil {
			if !naming.Valid(rack) {
				return refuse(at, "no name of a rack")
			}
			k, err := r.rack(rack)
			if errors.Is(err, ErrAbsent) {
				return refuse(at, "a rack that the roost does not have")
			}
			if err != nil {
				return err
			}
			r.racks[rack] = k
		}
		for _, text := range numbers {
			n, _ := numbered.Number(text)
			byNumber[n] = rack
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(byNumber) == 0 {
		return nil, refuse(at, "left out, or none")
	}
	out := make([]string, len(byNumber))
	for i := range out {
		if out[i] = byNumber[i+1]; out[i] == "" {
			return nil, refuse(at, fmt.Sprintf("no rack %d, where there are %d", i+1, len(out)))
		}
	}
	return out, nil
}

// axes are the one along a row that faces so and the one across it.
func axes(faces string) (along, across int) {
	if faces == East || faces == West {
		return 2, 0
	}
	return 0, 2
}

// stand puts the racks of the row name side by side, from its corner on and with their fronts in one line, and makes the box of
// w what they take in all.
func (r *hallReader) stand(at, name string, w *row, racks []string, gap float64) error {
	if len(r.h.Stands)+len(racks) > maxNames {
		return refuse(at, numbered.ErrMany.Error())
	}
	along, deep := axes(w.faces)
	for _, rack := range racks {
		w.Size[1], w.Size[deep] = max(w.Size[1], r.racks[rack].Size[1]), max(w.Size[deep], r.racks[rack].Size[2])
	}
	from := 0.0
	for i, rack := range racks {
		size := r.racks[rack].Size
		s := Stand{Row: name, Number: i + 1, Rack: rack, Faces: w.faces, Box: w.Box}
		s.At[along] = thousandth(w.At[along] + from)
		s.Size[along], s.Size[1], s.Size[deep] = size[0], size[1], size[2]
		if w.faces == North || w.faces == East {
			s.At[deep] = thousandth(w.end(deep) - size[2])
		}
		where := fmt.Sprintf("%s/%d", name, i+1)
		if !s.within(r.h.Size) {
			return refuse(at, where+" is not inside of the hall")
		}
		for _, o := range r.h.Stands {
			if s.overlaps(o.Box) {
				return refuse(at, fmt.Sprintf("%s and %s/%d overlap", where, o.Row, o.Number))
			}
		}
		r.h.Stands = append(r.h.Stands, s)
		w.Size[along] = thousandth(from + size[0])
		from += size[0] + gap
	}
	return nil
}

// aisles reads the entry at at, whose rows pair up with its names in their order.
func (r *hallReader) aisles(at string, names []string, f aisleForm) error {
	if f.Contains != Hot && f.Contains != Cold {
		return refuse(at+"/contains", "neither hot nor cold")
	}
	if len(f.Rows) != 2 {
		return refuse(at+"/rows", "not the two rows that the aisle is between")
	}
	var sides [2][]string
	for i, text := range f.Rows {
		at := fmt.Sprintf("%s/rows/%d", at, i)
		var err error
		if sides[i], err = r.of(at, text); err != nil {
			return err
		}
		if len(sides[i]) != len(names) {
			return refuse(at, fmt.Sprintf("%d rows for %d aisles", len(sides[i]), len(names)))
		}
	}
	for i, name := range names {
		a := Aisle{Name: name, Contains: f.Contains, Rows: [2]string{sides[0][i], sides[1][i]}}
		if err := r.aisle(at, &a); err != nil {
			return err
		}
		r.h.Aisles = append(r.h.Aisles, a)
	}
	return nil
}

// aisle gives a its box, and its name to the sides of its rows.
func (r *hallReader) aisle(at string, a *Aisle) error {
	for i, name := range a.Rows {
		if r.rows[name] == nil {
			return refuse(fmt.Sprintf("%s/rows/%d", at, i), "no row of the hall")
		}
	}
	lo, hi := r.rows[a.Rows[0]], r.rows[a.Rows[1]]
	along, deep := axes(lo.faces)
	if lo.At[deep] > hi.At[deep] {
		lo, hi = hi, lo
	}
	// The one that is further south or west turns its rear to the other where it faces that way.
	want := [2]string{South, North}
	if deep == 0 {
		want = [2]string{West, East}
	}
	side := Rear
	if a.Contains == Cold {
		side, want[0], want[1] = Front, want[1], want[0]
	}
	if [2]string{lo.faces, hi.faces} != want {
		return refuse(at, fmt.Sprintf("%s and %s do not both turn their %s sides to each other", a.Rows[0], a.Rows[1], side))
	}
	a.At[along], a.At[deep] = max(lo.At[along], hi.At[along]), lo.end(deep)
	a.Size[along] = thousandth(min(lo.end(along), hi.end(along)) - a.At[along])
	a.Size[1] = max(lo.Size[1], hi.Size[1])
	a.Size[deep] = thousandth(hi.At[deep] - a.At[deep])
	if a.Size[along] < slack || a.Size[deep] < slack {
		return refuse(at, fmt.Sprintf("%s and %s do not stand across from each other", a.Rows[0], a.Rows[1]))
	}
	for _, s := range r.h.Stands {
		if s.Row != a.Rows[0] && s.Row != a.Rows[1] && s.overlaps(a.Box) {
			return refuse(at, fmt.Sprintf("%s/%d stands between %s and %s", s.Row, s.Number, a.Rows[0], a.Rows[1]))
		}
	}
	for i, w := range []*row{r.rows[a.Rows[0]], r.rows[a.Rows[1]]} {
		aisles := &w.rear
		if side == Front {
			aisles = &w.front
		}
		for _, o := range *aisles {
			if a.shared(o.Box, along) >= slack {
				return refuse(fmt.Sprintf("%s/rows/%d", at, i), a.Rows[i]+" is at "+o.Name+" on that side already")
			}
		}
		*aisles = append(*aisles, *a)
	}
	return nil
}

// astray tells of the machines that take their air from a contained hot aisle or blow it into a contained cold one, once for
// all racks of a kind in a row that stand at the same aisles.
func (r *hallReader) astray() {
	contains := map[string]string{}
	for _, a := range r.h.Aisles {
		contains[a.Name] = a.Contains
	}
	said := map[[4]string]bool{}
	for i := range r.h.Stands {
		s := &r.h.Stands[i]
		alike := [4]string{s.Row, s.Rack, s.FrontAisle, s.RearAisle}
		if said[alike] {
			continue
		}
		said[alike] = true
		var from, into []string
		for _, spot := range r.racks[s.Rack].Spots {
			in, out := s.Air(&spot)
			if contains[in] == Hot {
				from = append(from, spot.Name)
			}
			if contains[out] == Cold {
				into = append(into, spot.Name)
			}
		}
		of := ", of each " + s.Rack + " in " + s.Row
		if len(from) > 0 {
			r.h.Notices = append(r.h.Notices,
				sentence(from)+of+", take their air from the hot aisle "+s.RearAisle)
		}
		if len(into) > 0 {
			r.h.Notices = append(r.h.Notices,
				sentence(into)+of+", blow into the cold aisle "+s.FrontAisle)
		}
	}
}
