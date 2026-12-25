// SPDX-License-Identifier: BSD-3-Clause

package pci

import (
	"errors"
	"fmt"
	"slices"
)

// The refusals of functions that make no tree.
var (
	ErrTwice   = errors.New("a function given twice")
	ErrParent  = errors.New("a parent that is not among the functions")
	ErrBridge  = errors.New("a parent, or a function with a bus on its far side, that is no bridge")
	ErrOrder   = errors.New("a parent, a root or a far bus out of the order of a tree, as in a cycle")
	ErrBuses   = errors.New("a bus under two bridges")
	ErrRooted  = errors.New("a function with both a parent and a root")
	ErrLink    = errors.New("a link of more lanes than there are, or a speed with none")
	ErrDiffer  = errors.New("the listings disagree")
	ErrNothing = errors.New("no listing")
	ErrMany    = errors.New("more functions together than are taken of one computer")
)

// Check holds functions to the rules of a tree, as far as they say where they are, and is the index of the first that breaks
// one, and which. A bus number rises on every step down from a root, so that no cycle passes.
func Check(fs []Function) (int, error) {
	byAddress := make(map[Address]*Function, len(fs))
	for i := range fs {
		if byAddress[fs[i].Address] != nil {
			return i, ErrTwice
		}
		byAddress[fs[i].Address] = &fs[i]
	}
	bridges, places := map[Bus]Address{}, map[Bus]place{}
	for i := range fs {
		if err := fs[i].check(); err != nil {
			return i, err
		}
		if far, ok := fs[i].far(); ok {
			if _, taken := bridges[far]; taken {
				return i, ErrBuses
			}
			bridges[far] = fs[i].Address
		}
	}
	for i := range fs {
		f := &fs[i]
		at, said := f.place()
		if !said {
			continue
		}
		if !at.root {
			p := byAddress[at.parent]
			switch {
			case p == nil:
				return i, ErrParent
			case p.Class != nil && !p.Class.Bridge():
				return i, ErrBridge
			case p.Address.Domain != f.Address.Domain || p.Address.Bus >= f.Address.Bus:
				return i, ErrOrder
			}
		}
		bridge, claimed := bridges[f.Address.On()]
		if before, seen := places[f.Address.On()]; seen && before != at || claimed && at != (place{parent: bridge}) {
			return i, ErrBuses
		}
		places[f.Address.On()] = at
	}
	return 0, nil
}

// place is what a function is on: a bus of a root itself, or the far side of a bridge.
type place struct {
	root   bool
	parent Address
}

// place is what the function is on, where that is known.
func (f *Function) place() (place, bool) {
	switch {
	case f.Parent != nil:
		return place{parent: *f.Parent}, true
	case f.OnRoot():
		return place{root: true}, true
	}
	return place{}, false
}

// OnRoot says whether the function is known to be on a root bus, behind no bridge.
func (f *Function) OnRoot() bool { return f.Root != nil && *f.Root == f.Address.On() }

// far is the bus on the far side of a bridge that has one configured.
func (f *Function) far() (Bus, bool) {
	if f.Secondary == nil || *f.Secondary == 0 {
		return Bus{}, false
	}
	return Bus{f.Address.Domain, uint8(*f.Secondary)}, true
}

// check holds a function to the rules that it can break alone.
func (f *Function) check() error {
	far, configured := f.far()
	switch {
	case f.Parent != nil && f.Root != nil:
		return ErrRooted
	case f.Root != nil && (f.Root.Domain != f.Address.Domain || f.Root.Number > f.Address.Bus),
		configured && far.Number <= f.Address.Bus:
		return ErrOrder
	case f.Secondary != nil && f.Class != nil && !f.Class.Bridge():
		return ErrBridge
	}
	for _, l := range []*Link{f.Link, f.MaxLink} {
		if l != nil && (l.Width < 0 || l.Width > maxWidth || l.Width == 0 && l.Speed != "") {
			return ErrLink
		}
	}
	return nil
}

// Join is what the listings of one machine say together: each function once, by address, with every fact that any of them
// gives. Two that differ in a fact are refused, and a refusal names the function. A function's parent is what a listing
// says it is, or the bridge that has the function's bus on its far side, or that of another function of its bus, and is
// never concluded from the order of bus numbers or from what else is listed. A bridge that no listing gives a far bus has the
// lowest bus of what it is the parent of.
func Join(listings ...*Listing) ([]Function, error) {
	if len(listings) == 0 {
		return nil, ErrNothing
	}
	at := map[Address]int{}
	var fs []Function
	for _, l := range listings {
		for i := range l.Functions {
			f := &l.Functions[i]
			j, ok := at[f.Address]
			if !ok {
				if len(fs) == maxFunctions {
					return nil, ErrMany
				}
				at[f.Address] = len(fs)
				fs = append(fs, *f)
			} else if err := fs[j].take(f); err != nil {
				return nil, of(f, err)
			}
		}
	}
	slices.SortFunc(fs, func(a, b Function) int { return a.Address.Compare(b.Address) })
	if err := hang(fs); err != nil {
		return nil, err
	}
	if i, err := Check(fs); err != nil {
		return nil, of(&fs[i], err)
	}
	return fs, nil
}

// of is err with the function that it is of.
func of(f *Function, err error) error { return fmt.Errorf("function %s: %w", f.Address, err) }

// take adds to f what g says of the same function, and refuses a fact in which the two differ.
func (f *Function) take(g *Function) error {
	for _, fact := range []struct {
		what string
		same bool
	}{
		{"root", same(&f.Root, g.Root)}, {"parent", same(&f.Parent, g.Parent)}, {"far bus", same(&f.Secondary, g.Secondary)},
		{"id", same(&f.ID, g.ID)}, {"class", same(&f.Class, g.Class)}, {"subsystem", same(&f.Subsystem, g.Subsystem)},
		{"revision", same(&f.Revision, g.Revision)}, {"NUMA node", same(&f.NUMA, g.NUMA)}, {"link", same(&f.Link, g.Link)},
		{"link's capability", same(&f.MaxLink, g.MaxLink)},
	} {
		if !fact.same {
			return fmt.Errorf("%w on its %s", ErrDiffer, fact.what)
		}
	}
	return nil
}

// same gives a fact to one that has none, and is false where both have it and differ.
func same[T comparable](have **T, more *T) bool {
	if *have == nil {
		*have = more
	}
	return more == nil || **have == *more
}

// hang gives every function of a bus what one of them, or the bridge to it, says of its place, and leaves a root only to a
// function with no parent. Two that say different things are left so, for Check to refuse.
func hang(fs []Function) error {
	parents, onRoot := map[Bus]*Address{}, map[Bus]bool{}
	at := make(map[Address]int, len(fs))
	for i := range fs {
		f := &fs[i]
		at[f.Address] = i
		if far, ok := f.far(); ok {
			parents[far] = &f.Address
		}
		onRoot[f.Address.On()] = onRoot[f.Address.On()] || f.OnRoot()
	}
	for i := range fs {
		if f := &fs[i]; f.Parent != nil {
			parents[f.Address.On()] = f.Parent
		}
	}
	for i := range fs {
		f, on := &fs[i], fs[i].Address.On()
		if p := parents[on]; f.Parent == nil && p != nil {
			parent := *p
			f.Parent = &parent
		}
		if onRoot[on] && !same(&f.Root, &on) {
			return of(f, fmt.Errorf("%w on its root", ErrDiffer))
		}
	}
	if err := lift(fs, at); err != nil {
		return err
	}
	return reach(fs, at)
}

// reach gives a bridge with no far bus the lowest bus of what is behind it, as virtual functions can be past the bus of their
// card. A parent that breaks the order of a tree is left for Check to refuse.
func reach(fs []Function, at map[Address]int) error {
	for i := range fs {
		f := &fs[i]
		if f.Parent == nil || f.Parent.Domain != f.Address.Domain || f.Parent.Bus >= f.Address.Bus {
			continue
		}
		j, ok := at[*f.Parent]
		if !ok {
			continue
		}
		p, on := &fs[j], Byte(f.Address.Bus)
		if p.Secondary == nil {
			p.Secondary = &on // the lowest, as the functions are in order
		} else if *p.Secondary == 0 || *p.Secondary > on {
			return of(p, fmt.Errorf("%w on its far bus", ErrDiffer))
		}
	}
	return nil
}

// lift moves the root that a function with a parent names to the function that its parents lead up to.
func lift(fs []Function, at map[Address]int) error {
	for i := range fs {
		f := &fs[i]
		if f.Parent == nil || f.Root == nil {
			continue
		}
		top := f
		for top.Parent != nil {
			j, ok := at[*top.Parent]
			switch {
			case !ok:
				return of(top, ErrParent)
			case fs[j].Address.Domain != top.Address.Domain || fs[j].Address.Bus >= top.Address.Bus:
				return of(top, ErrOrder)
			}
			top = &fs[j]
		}
		if !same(&top.Root, f.Root) {
			return of(f, fmt.Errorf("%w on its root", ErrDiffer))
		}
		f.Root = nil
	}
	return nil
}
