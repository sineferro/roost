// SPDX-License-Identifier: BSD-3-Clause

package signal

import (
	"container/heap"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/sineferro/roost/internal/fault"
)

var (
	// ErrDefinition is the error of definitions that make no graph.
	ErrDefinition = errors.New("a definition is not one the graph can evaluate")
	// ErrUnknown is the ErrDefinition of one that names no signal.
	ErrUnknown = fmt.Errorf("%w: it names no signal", ErrDefinition)
)

// Graph is the signals of one hardware file, each after the signals it reads; of those ready at once, the least id is first.
// Nothing changes it once it is parsed.
type Graph struct{ Signals []*Signal }

// Signal is one signal of a graph.
type Signal struct {
	ID      string
	Expr    *Expr
	Fixed   string   // the text of one fixed in exponent form, which has no value
	Inputs  []int    // the places of the signals it reads, by their ids
	Regions []string // the regions it names, sorted
	Limits  []string // the limits it names, each <signal>.<limit>, sorted; none of those signals is an input of it
	Bound   int64    // the most its value can be from zero, in millionths, as its definition gives it
	low, up int64    // what Range says of Expr
}

// Counter says whether s is a count.
func (s *Signal) Counter() bool { return s.Expr.Fn == Counter }

// Recalls says whether what s reads goes by what it last read.
func (s *Signal) Recalls() bool { return s.Counter() || s.Expr.Fn == Hysteresis }

// Noise is the amplitude of the one draw that the definition may have, in millionths, 0 for one without.
func (s *Signal) Noise() int64 { return s.Expr.noise() }

func (e *Expr) noise() int64 {
	if e.Fn == Noise {
		return e.Value
	}
	var most int64
	for _, a := range e.Args {
		most = max(most, a.noise())
	}
	return most
}

// Parse parses each signal's definition, keyed by signal id. It refuses an id that is not a plain dotted name, a definition
// that is not one, a name of no signal, a cycle, a signal reading one fixed in exponent form, and a value that could leave
// the range a number can be written in. An error is a *fault.Error of ErrDefinition with the place in the map.
func Parse(defs map[string]string) (*Graph, error) {
	ids := slices.Sorted(maps.Keys(defs))
	sigs, reads := make(map[string]*Signal, len(defs)), make(map[string][]string, len(defs))
	for _, id := range ids {
		if !name.MatchString(id) {
			return nil, fault.Under(refuse("an id that is not a plain dotted name"), fault.Key(id))
		}
		s, names, err := parse(defs[id])
		if err != nil {
			return nil, at(id, err)
		}
		s.ID, sigs[id], reads[id] = id, s, names
	}
	for _, id := range ids {
		for _, in := range reads[id] {
			switch s, ok := sigs[in]; {
			case !ok:
				return nil, at(id, &fault.Error{Kind: ErrUnknown, Why: "a name of no signal"})
			case s.Fixed != "":
				return nil, at(id, refuse(noExponent))
			}
		}
	}
	order, err := sorted(ids, reads)
	if err != nil {
		return nil, err
	}
	g := &Graph{Signals: make([]*Signal, len(order))}
	place := make(map[string]int, len(order))
	for i, id := range order {
		s := sigs[id]
		g.Signals[i], place[id] = s, i
		for _, in := range reads[id] {
			s.Inputs = append(s.Inputs, place[in])
		}
		if s.Bound = g.settle(s.Expr, place); s.Bound > Max {
			return nil, at(id, refuse("a value out of range"))
		}
		s.low, s.up = g.Range(s.Expr)
	}
	return g, nil
}

// at is err with its place put in the definition of the signal id.
func at(id string, err error) error { return fault.Below(err, "/"+fault.Key(id)+"/from") }

// Lacks says whether n, of a graph, has no value where missing says of the places of signals which have no reading, and names one
// that it wants. A table has one all the same, and a min has that of the arguments that do.
func (n *Expr) Lacks(missing func(at int) bool) (at int, lacks bool) {
	switch n.Fn {
	case Table:
		return 0, false
	case "":
		return n.At, n.Ref != "" && missing(n.At)
	}
	for _, a := range n.Args {
		if at, lacks = a.Lacks(missing); lacks != (n.Fn == Least) {
			return at, lacks
		}
	}
	return at, lacks
}

// settle gives n, and each term of it, the places of the signals it names and its decimals, and is the most its value can be
// from zero, each signal it reads being settled.
func (g *Graph) settle(n *Expr, place map[string]int) int64 {
	if n.Fn == "" {
		if n.Ref == "" {
			return max(n.Value, -n.Value)
		}
		n.At = place[n.Ref]
		n.Scale = g.Signals[n.At].Expr.Scale
		return g.Signals[n.At].Bound
	}
	if n.Fn == Table {
		g.settle(n.Args[0], place) // whose decimals are not the values'
		return max(n.Points[len(n.Points)-1].Is, -n.Points[0].Is)
	}
	var sum, most int64
	for _, a := range n.Args {
		b := g.settle(a, place)
		n.Scale = max(n.Scale, a.Scale)
		sum, most = min(sum+b, Max+1), max(most, b)
	}
	switch n.Fn {
	case Noise:
		return min(most+n.Value, Max+1)
	case Counter:
		return max(most, Max)
	case On, Past, Most, Least, Hysteresis:
		return most
	}
	return sum
}

// EachPast has each take the terms of n that go by a limit, with that and the two that it decides between.
func (n *Expr) EachPast(each func(limit string, past, not *Expr)) {
	if n.Fn == Past {
		each(n.Ref, n.Args[0], n.Args[1])
	}
	for _, a := range n.Args {
		a.EachPast(each)
	}
}

// Range is the least and the most, in millionths, that n, a term of a signal of g, can come to by the definitions, with a reading
// for all that it names. What is held, or given to an input, may drive it past them.
func (g *Graph) Range(n *Expr) (least, most int64) {
	switch n.Fn {
	case "":
		if n.Ref != "" {
			return g.Signals[n.At].low, g.Signals[n.At].up
		}
		return n.Value, n.Value
	case Table:
		return n.Points[0].Is, n.Points[len(n.Points)-1].Is
	case Counter:
		return 0, Max
	}
	least, most = g.Range(n.Args[0])
	for _, a := range n.Args[1:] {
		low, up := g.Range(a)
		switch n.Fn {
		case Sum:
			least, most = least+low, most+up
		case Most:
			least, most = max(least, low), max(most, up)
		case Least:
			least, most = min(least, low), min(most, up)
		default: // one of the two
			least, most = min(least, low), max(most, up)
		}
	}
	if n.Fn == Noise {
		least, most = least-n.Value, most+n.Value
	}
	return least, most
}

// sorted is ids, each after what it reads, taking the least that is ready at each step. Each reads only ids.
func sorted(ids []string, reads map[string][]string) ([]string, error) {
	waiting := make(map[string]int, len(ids))
	readers := map[string][]string{}
	ready := &queue{}
	for _, id := range ids {
		waiting[id] = len(reads[id])
		for _, in := range reads[id] {
			readers[in] = append(readers[in], id)
		}
		if len(reads[id]) == 0 {
			heap.Push(ready, id)
		}
	}
	order := make([]string, 0, len(ids))
	for ready.Len() > 0 {
		id := heap.Pop(ready).(string)
		order = append(order, id)
		for _, r := range readers[id] {
			if waiting[r]--; waiting[r] == 0 {
				heap.Push(ready, r)
			}
		}
	}
	if len(order) == len(ids) {
		return order, nil
	}
	// Each left waiting reads another that is, so a walk of as many steps as there are ends on the cycle.
	left := func(id string) bool { return waiting[id] > 0 }
	on := ids[slices.IndexFunc(ids, left)]
	for range ids {
		on = reads[on][slices.IndexFunc(reads[on], left)]
	}
	return nil, at(on, refuse("a signal that reads itself, at some depth"))
}

type queue []string

func (h queue) Len() int           { return len(h) }
func (h queue) Less(i, j int) bool { return h[i] < h[j] }
func (h queue) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *queue) Push(x any)        { *h = append(*h, x.(string)) }
func (h *queue) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}
