// SPDX-License-Identifier: BSD-3-Clause

package layoutfile

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/take"
	"github.com/sineferro/roost/yamlfile"
)

// The ways that air may go through a machine, all of its streams alike.
const (
	FrontToRear = "front-to-rear"
	RearToFront = "rear-to-front"
)

// Part is what a layout is told of a component of the machine: its kind, and the component that carries it, "" for none.
type Part struct{ Kind, Board string }

// moverKinds are the kinds of what moves air or a coolant.
var moverKinds = []string{"fan", "pump", "psu"}

// wholeKind is the kind of a component that is the machine itself.
const wholeKind = "chassis"

// Machine is what a Layout comes to.
type Machine struct {
	// From says where the numbers come from, by the weakest of them, and After is a link to that.
	From  string     `json:"from"`
	After string     `json:"after,omitempty"`
	Size  [3]float64 `json:"size"`
	// Airflow is FrontToRear or RearToFront, by the front of the machine itself.
	Airflow string `json:"airflow"`
	// Parts are the components with a place, by name.
	Parts []Placed `json:"parts"`
	// Unplaced are the components that nobody gave one, by name, those too that only the machine as a whole carries.
	Unplaced []string `json:"unplaced,omitempty"`
	// Air and Liquid are the streams of each, by name and side by side: each begins at the machine's inlet. With none the order
	// is not known, which for Liquid is not to say that air alone cools the machine.
	Air    []Stream `json:"air,omitempty"`
	Liquid []Stream `json:"liquid,omitempty"`
	// Notices are what is allowed and is probably a mistake.
	Notices []string `json:"-"`
}

// Placed is a component and its box in the machine.
type Placed struct {
	Name string `json:"name"`
	// On is the part whose box this is, where the component has none of its own and is carried by it.
	On string `json:"on,omitempty"`
	Box
}

// Stream is a way that air or coolant takes through a machine.
type Stream struct {
	Name string `json:"name"`
	// Past are its stages in order. The parts of one share an inlet, and what leaves them mixes before the next.
	Past [][]string `json:"past"`
	// Movers are the fans or pumps that move it. With none it is moved from outside, or by what is not known.
	Movers []string `json:"movers,omitempty"`
	// CooledBy is the exchanger that takes its heat, so that it goes round within the machine; "" for one that brings what it
	// carries out of the machine.
	CooledBy string `json:"cooledBy,omitempty"`
}

type layoutForm struct {
	Head    head                  `yaml:",inline"`
	Airflow string                `yaml:"airflow"`
	Parts   map[string]partForm   `yaml:"parts"`
	Air     map[string]airForm    `yaml:"air"`
	Liquid  map[string]liquidForm `yaml:"liquid"`
}

type partForm struct {
	At   []float64 `yaml:"at"`
	Size []float64 `yaml:"size"`
	Step []float64 `yaml:"step"`
	Grid []int     `yaml:"grid"`
}

type airForm struct {
	Fans []string `yaml:"fans"`
	Pass passForm `yaml:",inline"`
}

type liquidForm struct {
	Pumps []string `yaml:"pumps"`
	Pass  passForm `yaml:",inline"`
}

type passForm struct {
	Past     []Stage `yaml:"past"`
	CooledBy string  `yaml:"cooledBy"`
}

// Stage is the texts of one stage: one, or a list.
type Stage []string

var errStage = errors.New("neither a text nor a list of texts")

// UnmarshalYAML reads a Stage.
func (s *Stage) UnmarshalYAML(n *yaml.Node) error {
	if text, ok := yamlfile.Text(n); ok {
		*s = Stage{text}
		return nil
	}
	if n.Kind != yaml.SequenceNode || len(n.Content) == 0 {
		return errStage
	}
	*s = make(Stage, len(n.Content))
	for i, c := range n.Content {
		text, ok := yamlfile.Text(c)
		if !ok {
			return errStage
		}
		(*s)[i] = text
	}
	return nil
}

// ReadMachine reads the Layout of a machine that has parts, by the name of each, its nodes charged to shared where that is
// given.
func ReadMachine(data []byte, shared *yamlfile.Reader, parts map[string]Part) (*Machine, error) {
	var f layoutForm
	r := machineReader{parts: parts, m: &Machine{Parts: []Placed{}}, own: map[string]Box{}, passed: map[string]bool{}}
	if err := read(data, shared, "Layout", &f, func(n *take.Names) error { r.Names = n; return r.resolve(&f) }); err != nil {
		return nil, err
	}
	return r.m, nil
}

type machineReader struct {
	*take.Names
	parts map[string]Part
	m     *Machine
	own   map[string]Box
	// passed is what a stream of the fluid that is read goes past.
	passed map[string]bool
}

func (r *machineReader) resolve(f *layoutForm) error {
	m := r.m
	var err error
	if m.Size, err = f.Head.check(); err != nil {
		return err
	}
	m.From, m.After, m.Airflow = f.Head.From, f.Head.After, cmp.Or(f.Airflow, FrontToRear)
	if m.Airflow != FrontToRear && m.Airflow != RearToFront {
		return refuse("/airflow", "neither front-to-rear nor rear-to-front")
	}
	if err := r.place(f.Parts); err != nil {
		return err
	}
	if f.Air != nil && len(f.Air) == 0 {
		return refuse("/air", "no stream: left out, the way of the air is not known")
	}
	if f.Liquid != nil && len(f.Liquid) == 0 {
		return refuse("/liquid", "no stream: left out, the way of a coolant is not known")
	}
	for _, name := range slices.Sorted(maps.Keys(f.Air)) {
		s, err := r.stream(take.Under("/air", name), name, "fans", f.Air[name].Fans, f.Air[name].Pass)
		if err != nil {
			return err
		}
		if err := r.ordered(take.Under("/air", name), s); err != nil {
			return err
		}
		m.Air = append(m.Air, s)
	}
	clear(r.passed)
	for _, name := range slices.Sorted(maps.Keys(f.Liquid)) {
		s, err := r.stream(take.Under("/liquid", name), name, "pumps", f.Liquid[name].Pumps, f.Liquid[name].Pass)
		if err != nil {
			return err
		}
		m.Liquid = append(m.Liquid, s)
	}
	return nil
}

// place gives each part its box.
func (r *machineReader) place(parts map[string]partForm) error {
	isPart := func(name string) bool { _, ok := r.parts[name]; return ok }
	var placed []Placed
	err := take.Each(r.Names, "/parts", parts, isPart, func(at string, names []string, p partForm) error {
		boxes, err := p.boxes(at, len(names))
		if err != nil {
			return err
		}
		for i, name := range names {
			box := boxes[i]
			if !box.within(r.m.Size) {
				return refuse(at, name+" sticks out of the machine")
			}
			for _, other := range placed {
				if box.overlaps(other.Box) && !r.carries(name, other.Name) && !r.carries(other.Name, name) {
					return refuse(at, name+" and "+other.Name+" overlap")
				}
			}
			placed = append(placed, Placed{Name: name, Box: box})
			r.own[name] = box
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(r.parts)) {
		on, box, ok := r.boxOf(name)
		switch {
		case ok && on == name:
			r.m.Parts = append(r.m.Parts, Placed{Name: name, Box: box})
		case ok && (r.parts[on].Kind != wholeKind || r.isPlaced(on)):
			r.m.Parts = append(r.m.Parts, Placed{Name: name, On: on, Box: box})
		default:
			r.m.Unplaced = append(r.m.Unplaced, name)
		}
	}
	if len(placed) > 0 && len(r.m.Unplaced) > 0 {
		r.m.Notices = append(r.m.Notices, "no place is given for "+sentence(r.m.Unplaced))
	}
	return nil
}

// isPlaced says whether the file itself gives the part name a box.
func (r *machineReader) isPlaced(name string) bool { _, ok := r.own[name]; return ok }

// boxOf is the box of the part name and the part that it is given for: its own, else that of the nearest part that carries it,
// else the whole machine for what is that.
func (r *machineReader) boxOf(name string) (on string, box Box, ok bool) {
	at := name
	for range len(r.parts) {
		if box, ok := r.own[at]; ok {
			return at, box, true
		}
		if r.parts[at].Kind == wholeKind {
			return at, Box{Size: r.m.Size}, true
		}
		if at = r.parts[at].Board; at == "" {
			break
		}
	}
	return "", Box{}, false
}

// carries says whether the part a carries b, itself or by what it carries.
func (r *machineReader) carries(a, b string) bool {
	for range len(r.parts) {
		if b = r.parts[b].Board; b == a || b == "" {
			break
		}
	}
	return a == b
}

// boxes are those of n parts that the row at at places: along x first, then y, then z.
func (p *partForm) boxes(at string, n int) ([]Box, error) {
	if err := numbersAt(at+"/at", p.At, 3, 0); err != nil {
		return nil, err
	}
	size, err := sizeAt(at+"/size", p.Size)
	if err != nil {
		return nil, err
	}
	if n == 1 {
		if p.Step != nil || p.Grid != nil {
			return nil, refuse(at, "a step or a grid, and one part")
		}
		return []Box{{[3]float64(p.At), size}}, nil
	}
	if err := numbersAt(at+"/step", p.Step, 3, -maxLength); err != nil {
		return nil, err
	}
	grid, err := p.grid(at, n)
	if err != nil {
		return nil, err
	}
	out := make([]Box, 0, n)
	for z := range grid[2] {
		for y := range grid[1] {
			for x := range grid[0] {
				b := Box{Size: size}
				for i, k := range [3]int{x, y, z} {
					b.At[i] = thousandth(p.At[i] + float64(k)*p.Step[i])
				}
				out = append(out, b)
			}
		}
	}
	return out, nil
}

// grid is how many of n parts stand along each axis.
func (p *partForm) grid(at string, n int) (grid [3]int, err error) {
	if p.Grid == nil {
		grid = [3]int{1, 1, 1}
		axes := 0
		for i, v := range p.Step {
			if v != 0 {
				grid[i], axes = n, axes+1
			}
		}
		switch axes {
		case 0:
			return grid, refuse(at+"/step", "along no axis")
		case 1:
			return grid, nil
		}
		return grid, refuse(at+"/step", "along more than one axis, where a grid has to say how many along each")
	}
	if len(p.Grid) != 3 {
		return grid, refuse(at+"/grid", "not a list of 3 numbers")
	}
	held := 1
	for i, k := range p.Grid {
		if k < 1 || k > maxNames {
			return grid, refuse(fmt.Sprintf("%s/grid/%d", at, i), "out of range")
		}
		held *= k
		if held > maxNames {
			break
		}
	}
	if held != n {
		return grid, refuse(at+"/grid", fmt.Sprintf("holds another number than the %d parts", n))
	}
	return [3]int(p.Grid), nil
}

// stream is the stream name at at, whose movers stand under the key movers.
func (r *machineReader) stream(at, name, movers string, moved []string, p passForm) (Stream, error) {
	s := Stream{Name: name, Past: [][]string{}, CooledBy: p.CooledBy}
	if !isSlot(name) {
		return s, refuse(at, "no name that a thing may have here")
	}
	if len(p.Past) == 0 && p.CooledBy == "" {
		return s, refuse(at, "a stream that is past nothing and cooled by nothing")
	}
	known := func(at string, texts []string) ([]string, error) {
		all, err := r.List(at, texts)
		if err != nil {
			return nil, err
		}
		for _, part := range all {
			if _, ok := r.parts[part]; !ok {
				return nil, refuse(at, "names what is no component of the hardware")
			}
		}
		return all, nil
	}
	var err error
	if s.Movers, err = known(at+"/"+movers, moved); err != nil {
		return s, err
	}
	for _, mover := range s.Movers {
		if !slices.Contains(moverKinds, r.parts[mover].Kind) {
			r.m.Notices = append(r.m.Notices, "/"+movers+" of the stream "+name+" has "+mover+", which is no fan, pump or supply")
		}
	}
	for i, texts := range p.Past {
		at := fmt.Sprintf("%s/past/%d", at, i)
		parts, err := known(at, texts)
		if err != nil {
			return s, err
		}
		for _, part := range parts {
			switch {
			case r.passed[part]:
				return s, refuse(at, part+" is passed already")
			case part == p.CooledBy:
				return s, refuse(at, part+" is what cools the stream, and is past in the one that takes the heat away")
			}
			r.passed[part] = true
		}
		s.Past = append(s.Past, parts)
	}
	if _, ok := r.parts[p.CooledBy]; p.CooledBy != "" && !ok {
		return s, refuse(at+"/cooledBy", "names what is no component of the hardware")
	}
	return s, nil
}

// ordered holds the stages of a stream of air to the places of their parts, where these have any: the mean depth of each is
// further along than that of the one before.
func (r *machineReader) ordered(at string, s Stream) error {
	last, any := 0.0, false
	for i, parts := range s.Past {
		sum, n := 0.0, 0
		for _, part := range parts {
			if box, ok := r.own[part]; ok {
				sum += box.middle(2)
				n++
			}
		}
		if n == 0 {
			continue
		}
		mean := sum / float64(n)
		if r.m.Airflow == RearToFront {
			mean = -mean
		}
		if any && mean < last+slack {
			return refuse(fmt.Sprintf("%s/past/%d", at, i), "its parts stand no further along the air than those before")
		}
		last, any = mean, true
	}
	return nil
}
