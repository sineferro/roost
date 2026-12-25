// SPDX-License-Identifier: BSD-3-Clause

package pci

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
)

// The refusals of a comparison.
var (
	ErrUnplaced = errors.New("a bridge of which no listing says where it is: list the paths too")
	ErrRoots    = errors.New("more root buses than are compared")
)

// maxRoots is the most root buses of either side of a comparison, whose cost is that of each with each.
const maxRoots = 1 << 10

// Comparison is how the functions listed of a computer differ from those of a layout.
type Comparison struct {
	// Found is how many functions of the layout are there. Unplaced is of how many of the layout's the place was not compared,
	// as one side does not say it.
	Found, Unplaced int
	// Differences are in the order of Classes, and of the layout's addresses in one class.
	Differences []Difference
	// Own are a guest's own devices, and Guest is how many numbers of its roots and bridges, and links, are not the layout's, by
	// their class: neither is a difference.
	Own   []Address
	Guest map[string]int
	// Unsaid is of how many functions that were found one side alone says a fact, by its class.
	Unsaid map[string]int
}

// Difference is one function that differs, or one fact of it.
type Difference struct {
	Class string
	// Layout is its address in the layout, and There as listed. A missing one has no There, an extra one no Layout, and a root
	// neither.
	Layout, There Address
	// Want and Got are the two values of a fact.
	Want, Got string
}

func (d Difference) String() string {
	switch d.Class {
	case classMissing:
		return d.Class + " " + d.Layout.String()
	case classExtra:
		return d.Class + " " + d.There.String()
	case classRoot:
		return d.Class + " " + d.Want + " is " + d.Got
	}
	s := d.Class + " " + d.Layout.String() + " at " + d.There.String()
	if d.Class != classMoved {
		s += ": " + d.Want + " is " + d.Got
	}
	return s
}

const (
	classMissing = "missing"
	classExtra   = "extra"
	classMoved   = "moved"
	classRoot    = "root"
	classID      = "id"
	classClass   = "class"
	classLink    = "link"
	classMaxLink = "maxLink"
)

// Classes are the classes of a difference.
var Classes = []string{classMissing, classExtra, classMoved, classRoot, classID, classClass, "subsystem", "revision", classLink,
	classMaxLink}

// fact is one number of a function as two sides give it, empty where one does not say it.
type fact struct{ class, want, got string }

// facts are the numbers that are compared. The NUMA node is not one: a guest has its own.
func facts(f, g *Function) []fact {
	return []fact{{classID, told(f.ID), told(g.ID)}, {classClass, told(f.Class), told(g.Class)},
		{"subsystem", told(f.Subsystem), told(g.Subsystem)}, {"revision", told(f.Revision), told(g.Revision)},
		linkFact(classLink, f.Link, g.Link), linkFact(classMaxLink, f.MaxLink, g.MaxLink)}
}

func told[T fmt.Stringer](v *T) string {
	if v == nil {
		return ""
	}
	return (*v).String()
}

// linkFact is a link's: one whose speed a side does not know is compared by its lanes.
func linkFact(class string, a, b *Link) fact {
	if a != nil && b != nil && a.Width == b.Width && (a.Speed == "") != (b.Speed == "") {
		b = nil
	}
	return fact{class, told(a), told(b)}
}

const linkDown = "down"

func (l Link) String() string {
	switch {
	case l.Width == 0:
		return linkDown
	case l.Speed == "":
		return "x" + strconv.Itoa(l.Width)
	}
	return string(l.Speed) + " x" + strconv.Itoa(l.Width)
}

// spot is where a function is, whatever numbers the buses have: its root bus, and two bytes for each of the bridges down to it
// and for itself. The second is the device and function number. The first is how far its bus is past the first behind the
// bridge, which is 0 but for virtual functions past the bus of their card.
type spot struct {
	root  Bus
	chain string
}

// side is one side of a comparison.
type side struct {
	fs []*Function // by address
	at map[spot]*Function
	// spots has no function whose place is not said.
	spots map[*Function]spot
	roots []Bus
	on    map[Bus][]*Function // the functions of each root
}

func sideOf(fs []Function) (*side, error) {
	s := &side{at: map[spot]*Function{}, spots: map[*Function]spot{}, on: map[Bus][]*Function{}}
	byAddress := make(map[Address]*Function, len(fs))
	for i := range fs {
		s.fs = append(s.fs, &fs[i])
		byAddress[fs[i].Address] = &fs[i]
	}
	// So a parent is before what is behind it, as its bus is lower, and what is on a bridge's first bus before the rest.
	slices.SortFunc(s.fs, func(a, b *Function) int { return a.Address.Compare(b.Address) })
	first := map[Address]uint8{} // the first bus behind each bridge
	for _, f := range s.fs {
		p, past := spot{root: f.Address.On()}, uint8(0)
		if f.Parent != nil {
			parent := byAddress[*f.Parent]
			if _, ok := first[*f.Parent]; !ok {
				far, said := parent.far()
				if !said {
					far = f.Address.On()
				}
				first[*f.Parent] = far.Number
			}
			var ok bool
			if p, ok = s.spots[parent]; !ok {
				continue
			}
			past = f.Address.Bus - first[*f.Parent]
		} else if !f.OnRoot() {
			continue
		}
		p.chain += string([]byte{past, f.Address.Device<<3 | f.Address.Function})
		s.spots[f], s.at[p] = p, f
		if s.on[p.root] == nil {
			s.roots = append(s.roots, p.root)
		}
		s.on[p.root] = append(s.on[p.root], f)
	}
	if len(s.roots) > maxRoots {
		return nil, ErrRoots
	}
	return s, nil
}

// Compare compares the functions listed of a computer with a layout's, each the functions of one tree by Check. It goes by where
// a function is and not by its address, as buses are numbered anew when another card is in. With guest they are of one that is
// shown the layout: its own devices, and what no hypervisor shows as the computer has it, are told apart from differences.
func Compare(layout, there []Function, guest bool) (*Comparison, error) {
	a, err := sideOf(layout)
	if err != nil {
		return nil, err
	}
	b, err := sideOf(there)
	if err != nil {
		return nil, err
	}
	m := &matching{a: a, b: b, guest: guest, c: &Comparison{}, of: map[*Function]*Function{}, taken: map[*Function]bool{},
		own: map[*Function]bool{}}
	m.places()
	if guest {
		m.apart()
	}
	m.others()
	if err := m.rest(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(m.c.Differences, func(x, y Difference) int {
		return slices.Index(Classes, x.Class) - slices.Index(Classes, y.Class)
	})
	return m.c, nil
}

// bridge says whether the function is known to be a bridge.
func (f *Function) bridge() bool { return f.Class != nil && f.Class.Bridge() }

// alike says whether the two can be one kind of thing: a bridge and what is none are not.
func alike(f, g *Function) bool { return f.Class == nil || g.Class == nil || f.bridge() == g.bridge() }

// matching is a comparison being made.
type matching struct {
	a, b  *side
	guest bool
	c     *Comparison
	of    map[*Function]*Function // which function there each of the layout's is
	taken map[*Function]bool      // the functions there that are one of the layout's, or a guest's own
	own   map[*Function]bool      // a guest's own
}

func (m *matching) differ(d Difference) { m.c.Differences = append(m.c.Differences, d) }

func (m *matching) pair(f, g *Function) {
	m.of[f], m.taken[g] = g, true
	m.c.Found++
	for _, x := range facts(f, g) {
		switch {
		case x.want == x.got:
		case x.want == "" || x.got == "":
			count(&m.c.Unsaid, x.class)
		case m.guest && x.guests(f.bridge() && g.bridge()):
			count(&m.c.Guest, x.class)
		default:
			m.differ(Difference{x.class, f.Address, g.Address, x.want, x.got})
		}
	}
}

func count(of *map[string]int, class string) {
	if *of == nil {
		*of = map[string]int{}
	}
	(*of)[class]++
}

// guests says whether a guest shows the fact otherwise whatever the layout has. Its bridges are its hypervisor's own, with the
// links of the layout only as far as what they can be. It has no link that is down, but shows none on bus 00.
func (x fact) guests(bridge bool) bool {
	return bridge && x.class != classClass && x.class != classMaxLink ||
		x.class == classLink && (x.want == linkDown || x.got == linkDown)
}

// places pairs the functions that are at one place below roots that are one.
func (m *matching) places() {
	roots := m.roots()
	for _, r := range m.a.roots {
		switch to, ok := roots[r]; {
		case !ok || to == r:
		case m.guest:
			count(&m.c.Guest, classRoot)
		default:
			m.differ(Difference{Class: classRoot, Want: r.String(), Got: to.String()})
		}
	}
	for _, f := range m.a.fs {
		at, ok := m.a.spots[f]
		if !ok {
			continue
		}
		if at.root, ok = roots[at.root]; !ok {
			continue
		}
		switch g := m.b.at[at]; {
		case g == nil:
		case m.instead(f, g):
			m.own[g] = true
		default:
			m.pair(f, g)
		}
	}
}

// instead says whether g is a device of the guest's own in the place of f. On a root bus a guest shows what is no bridge with the
// id of the layout or not at all, and an empty port stands for a function 0 that it cannot show.
func (m *matching) instead(f, g *Function) bool {
	return m.guest && g.OnRoot() && (!alike(f, g) || !g.bridge() && otherID(f, g))
}

// apart sets a guest's own devices apart: those on its bus 0000:00 that are none of the layout's, a port that is in the place of
// a function of the layout, and what is behind them.
func (m *matching) apart() {
	for _, g := range m.b.fs {
		at, placed := m.b.spots[g]
		if !placed || m.taken[g] {
			continue
		}
		bridge := m.b.at[spot{at.root, at.chain[:len(at.chain)-2]}]
		if m.own[g] || m.own[bridge] || bridge == nil && at.root == (Bus{}) {
			m.own[g], m.taken[g] = true, true
			m.c.Own = append(m.c.Own, g.Address)
		}
	}
}

// roots is which root of the listings each of the layout's is. Those of one number are taken to be one, and the others are
// matched in their order; or all are in their order, where more agrees so, as where every number has moved up.
func (m *matching) roots() map[Bus]Bus {
	same := map[Bus]Bus{}
	total := 0
	var as, bs []Bus
	for _, r := range m.a.roots {
		if n := m.agree(r, r); n > 0 {
			same[r] = r
			total += n
		} else {
			as = append(as, r)
		}
	}
	for _, r := range m.b.roots {
		if _, ok := same[r]; !ok {
			bs = append(bs, r)
		}
	}
	total += m.align(as, bs, same)
	ordered := map[Bus]Bus{}
	if m.align(m.a.roots, m.b.roots, ordered) > total {
		return ordered
	}
	return same
}

// agree is how much of the layout's root x is on y: a point for each place where both have a function and both or neither is a
// bridge, and one more where the ids are the same. Bus 0000:00 of a guest, which has a host bridge of its own at 00.0, is no
// root of another number, nor one with a port there.
func (m *matching) agree(x, y Bus) int {
	if m.guest && y == (Bus{}) {
		first, other := m.a.at[spot{x, "\x00\x00"}], m.b.at[spot{y, "\x00\x00"}]
		if x != y || first != nil && other != nil && !alike(first, other) {
			return 0
		}
	}
	n := 0
	for _, f := range m.a.on[x] {
		g := m.b.at[spot{y, m.a.spots[f].chain}]
		if g == nil || !alike(f, g) {
			continue
		}
		n++
		if f.ID != nil && g.ID != nil && *f.ID == *g.ID {
			n++
		}
	}
	return n
}

// align pairs roots of xs and ys in their order, so that as much as can be agrees, the first that can be where it is as much,
// and is how much agrees.
func (m *matching) align(xs, ys []Bus, into map[Bus]Bus) int {
	agree, best := make([][]int, len(xs)), make([][]int, len(xs)+1)
	best[len(xs)] = make([]int, len(ys)+1)
	for i := len(xs) - 1; i >= 0; i-- {
		agree[i], best[i] = make([]int, len(ys)), make([]int, len(ys)+1)
		for j := len(ys) - 1; j >= 0; j-- {
			agree[i][j] = m.agree(xs[i], ys[j])
			best[i][j] = max(best[i+1][j], best[i][j+1], best[i+1][j+1]+agree[i][j])
		}
	}
	for i, j := 0, 0; i < len(xs) && j < len(ys); {
		switch {
		case agree[i][j] > 0 && best[i][j] == best[i+1][j+1]+agree[i][j]:
			into[xs[i]] = ys[j]
			i, j = i+1, j+1
		case best[i][j] == best[i][j+1]:
			j++
		default:
			i++
		}
	}
	return best[0][0]
}

// others pairs what is left by what it is: first, where a side does not say the place, the function of one address, but for
// one of another id; then those of one id in their order, which are moved where both places are said. A bridge is not looked
// for so: many are of one id, and a guest's of none that a computer has.
func (m *matching) others() {
	there, byID := map[Address]*Function{}, map[ID][]*Function{}
	for _, g := range m.b.fs {
		if !m.taken[g] {
			there[g.Address] = g
		}
	}
	for _, f := range m.a.fs {
		g := there[f.Address]
		if m.of[f] == nil && g != nil && m.unplaced(f, g) && !otherID(f, g) {
			m.c.Unplaced++
			m.pair(f, g)
		}
	}
	for _, g := range m.b.fs {
		if !m.taken[g] && g.ID != nil {
			byID[*g.ID] = append(byID[*g.ID], g)
		}
	}
	for _, f := range m.a.fs {
		if m.of[f] != nil || f.ID == nil || f.bridge() || len(byID[*f.ID]) == 0 {
			continue
		}
		g := byID[*f.ID][0]
		byID[*f.ID] = byID[*f.ID][1:]
		if m.unplaced(f, g) {
			m.c.Unplaced++
		} else {
			m.differ(Difference{Class: classMoved, Layout: f.Address, There: g.Address})
		}
		m.pair(f, g)
	}
}

// otherID says whether both have an id, and not the same.
func otherID(f, g *Function) bool { return f.ID != nil && g.ID != nil && *f.ID != *g.ID }

// unplaced says whether a side does not say where the function is.
func (m *matching) unplaced(f, g *Function) bool {
	_, a := m.a.spots[f]
	_, b := m.b.spots[g]
	return !a || !b
}

// rest is what has no counterpart. A bridge whose place the layout does not say may be there, and is not judged. One listed
// with no place is refused, as it may be any that is missing.
func (m *matching) rest() error {
	for _, f := range m.a.fs {
		if m.of[f] != nil {
			continue
		}
		if _, placed := m.a.spots[f]; !placed && f.bridge() {
			m.c.Unplaced++
			continue
		}
		m.differ(Difference{Class: classMissing, Layout: f.Address})
	}
	for _, g := range m.b.fs {
		if m.taken[g] {
			continue
		}
		if _, placed := m.b.spots[g]; !placed && g.bridge() {
			return of(g, ErrUnplaced)
		}
		m.differ(Difference{Class: classExtra, There: g.Address})
	}
	return nil
}
