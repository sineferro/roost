// SPDX-License-Identifier: BSD-3-Clause

package physics

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
)

// The bounds of a curve.
const (
	maxPoints, maxFollowed = 16, 64
	coldest, hottest       = -40.0, 150.0 // C
	slowest                = 0.05         // of full speed
	leastRate, mostRate    = 1e-4, 10.0   // of full speed in a second
)

// The curve of a mover for which a file states neither a speed nor one. Nobody measured its rates.
const (
	rises, falls           = 0.02, 0.005
	idleInlet, idleSpeed   = 23, 0.2
	loudInlet, loudestWith = 41, 0.7
)

type curveForm struct {
	Inlet [][]float64 `yaml:"inlet,omitempty"`
	Parts [][]float64 `yaml:"parts,omitempty"`
	Of    []string    `yaml:"of,omitempty"`
	Rises *float64    `yaml:"rises,omitempty"`
	Falls *float64    `yaml:"falls,omitempty"`
}

// curve reads the curve that a file states for a mover.
func (r *resolver) curve(n *numbers, f *curveForm) (*Curve, error) {
	if f.Inlet == nil && f.Parts == nil {
		n.refuse("curve", "neither inlet nor parts")
	}
	c := &Curve{Inlet: n.points("curve/inlet", f.Inlet), Parts: n.points("curve/parts", f.Parts),
		Rises: n.may("curve/rises", f.Rises, rises, leastRate, mostRate),
		Falls: n.may("curve/falls", f.Falls, falls, leastRate, mostRate)}
	var err error
	switch {
	case f.Parts == nil && f.Of != nil:
		n.refuse("curve/of", "parts of no curve, as parts is left out")
	case f.Of != nil:
		c.Of, err = r.followed(n.at+"/curve/of", f.Of)
	case f.Parts != nil:
		if c.Of = r.warmed(); c.Of == nil {
			n.refuse("curve/parts", "a device none of whose parts has a body")
		}
	}
	return c, cmp.Or(n.err, err)
}

// points are those of a curve under key, nil where the file has none.
func (n *numbers) points(key string, list [][]float64) (out []CurvePoint) {
	if list == nil {
		return nil
	}
	if len(list) == 0 || len(list) > maxPoints {
		n.refuse(key, fmt.Sprintf("not from 1 to %d points", maxPoints))
		return nil
	}
	for i, p := range list {
		at := fmt.Sprintf("%s/%d", key, i)
		switch {
		case len(p) != 2:
			n.refuse(at, "not a temperature and a speed")
		case !(p[0] >= coldest && p[0] <= hottest):
			n.refuse(at+"/0", fmt.Sprintf("not from %g to %g", coldest, hottest))
		case !(p[1] >= slowest && p[1] <= 1):
			n.refuse(at+"/1", fmt.Sprintf("not from %g to 1", slowest))
		case i > 0 && p[0] <= out[i-1].Temperature:
			n.refuse(at, "a temperature that is not above the one before")
		case i > 0 && p[1] < out[i-1].Speed:
			n.refuse(at, "a speed below the one before")
		}
		if n.err != nil {
			return nil
		}
		out = append(out, CurvePoint{p[0], p[1]})
	}
	return out
}

// followed are the parts that the of of a curve names.
func (r *resolver) followed(at string, texts []string) ([]string, error) {
	many := refuse(at, fmt.Sprintf("not from 1 to %d names", maxFollowed))
	if len(texts) == 0 || len(texts) > maxFollowed {
		return nil, many
	}
	var out []string
	for i, text := range texts {
		here := fmt.Sprintf("%s/%d", at, i)
		names, err := r.names(here, text)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			switch b := r.bodies[name]; {
			case b == nil || b.supply:
				return nil, unknown(here, "names no part of the block")
			case b.Stores == 0:
				return nil, refuse(here, "names a part that has no body")
			case slices.Contains(out, name):
				return nil, refuse(here, "a name twice")
			}
			out = append(out, name)
		}
	}
	if len(out) > maxFollowed {
		return nil, many
	}
	// In one order, so that the same parts named in another make no other curve.
	slices.Sort(out)
	return out, nil
}

// warmed are all parts with a body, by name.
func (r *resolver) warmed() (out []string) {
	for _, p := range r.d.Parts {
		if p.Body.Stores > 0 {
			out = append(out, p.Name)
		}
	}
	return out
}

// curves gives a curve to each mover that has no speed of its own and drives more than a coolant, and holds those that follow
// parts to be one, as a device has one hottest part to follow.
func (r *resolver) curves() error {
	var first *Mover
	for i := range r.d.Movers {
		m := &r.d.Movers[i]
		left := m.Curve == nil && m.Speed == "" && !r.stands[m.Name].coolant
		if left {
			m.Curve = &Curve{Inlet: []CurvePoint{{idleInlet, idleSpeed}, {loudInlet, loudestWith}}, Rises: rises, Falls: falls}
			// The fan of a supply goes by the inlet alone.
			if m.In == "" {
				m.Curve.Of = r.warmed()
				m.Curve.ByLimit = m.Curve.Of != nil
			}
			m.fill("curve")
		}
		switch c := m.Curve; {
		case c == nil || c.Parts == nil && !c.ByLimit:
		case first == nil:
			first = m
		case !reflect.DeepEqual(first.Curve, c):
			why := "follows parts by another curve than " + first.Name + " does"
			if left {
				why = "left out, so it has the default curve, and that follows parts by another than " + first.Name + " does"
			}
			return refuse(r.movers[m.Name].at+"/curve", why)
		}
	}
	return nil
}
