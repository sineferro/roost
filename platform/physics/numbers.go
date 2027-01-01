// SPDX-License-Identifier: BSD-3-Clause

package physics

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/roost/format/layoutfile"
)

// numbers takes the numbers of one thing, and keeps the first that is refused.
type numbers struct {
	Source
	at  string
	err error
}

// numbersOf opens the numbers of what is at at, which come from where the block says unless from does.
func (r *resolver) numbersOf(at, from string) *numbers {
	n := &numbers{at: at, Source: Source{From: cmp.Or(from, r.b.From)}}
	if !slices.Contains(layoutfile.FromWords, n.From) {
		n.refuse("from", layoutfile.NoFrom)
	}
	return n
}

func (n *numbers) refuse(key, why string) {
	if n.err == nil {
		n.err = refuse(n.at+"/"+key, why)
	}
}

func (n *numbers) fill(key string) {
	i, _ := slices.BinarySearch(n.Filled, key)
	n.Filled = slices.Insert(n.Filled, i, key)
}

// must is a number that the file has to state, from lo to hi.
func (n *numbers) must(key string, v *float64, lo, hi float64) float64 {
	if v == nil {
		n.refuse(key, "left out, and no other number can stand for it")
		return lo
	}
	if !(*v >= lo && *v <= hi) {
		n.refuse(key, fmt.Sprintf("not from %g to %g", lo, hi))
		return lo
	}
	return *v
}

// may is a number that is otherwise where the file leaves it out.
func (n *numbers) may(key string, v *float64, otherwise, lo, hi float64) float64 {
	if v == nil {
		n.fill(key)
		return otherwise
	}
	return n.must(key, v, lo, hi)
}

// body reads the body of what n is of. One with no number of its own stores nothing.
func (n *numbers) body(f *bodyForm) (b Body) {
	if f.Stores == nil && f.Within == nil && f.Passes == nil && f.ToAir == nil {
		n.fill("stores")
		return b
	}
	b.Stores = n.must("stores", f.Stores, leastStores, most)
	b.Within = n.may("within", f.Within, 0, 0, mostWithin)
	b.ToAir = n.may("toAir", f.ToAir, 0, 0, most)
	if f.Passes != nil {
		b.Passes = n.must("passes", f.Passes, leastPasses, most)
	}
	return b
}

// loss is the three numbers of a loss, by which a supply never gives back power.
func (n *numbers) loss(list []float64) (loss [3]float64) {
	if len(list) != len(loss) {
		n.refuse("loss", "not a list of 3 numbers")
		return loss
	}
	for i, v := range list {
		if !(math.Abs(v) <= maxLoss) || i != 1 && v < 0 {
			n.refuse(fmt.Sprintf("loss/%d", i), "out of range")
			return loss
		}
	}
	loss = [3]float64(list)
	if loss[1] < 0 && loss[1]*loss[1] > 4*loss[0]*loss[2] {
		n.refuse("loss", "below 0 at some load")
	}
	return loss
}

func (n *numbers) efficiency(points [][]float64) (out []Point) {
	if len(points) < 3 {
		n.refuse("efficiency", "fewer than 3 points")
	}
	for i, p := range points {
		switch {
		case len(p) != 2:
			n.refuse(fmt.Sprintf("efficiency/%d", i), "not a load and an efficiency")
			return nil
		case !(p[0] > 0 && p[0] <= maxLoad) || i > 0 && p[0] <= out[i-1].Load:
			n.refuse(fmt.Sprintf("efficiency/%d/0", i), "a load that is not above 0, above the one before and at most 10")
			return nil
		case !(p[1] > 0 && p[1] <= 1):
			n.refuse(fmt.Sprintf("efficiency/%d/1", i), "an efficiency that is not above 0 and at most 1")
			return nil
		}
		out = append(out, Point{p[0], p[1]})
	}
	return out
}

// protection reads into s when a supply goes off, comes back and goes on without its feed. A 0 that it leaves out of these is
// listed only where it has limits, as a supply that states none of them has nothing of the kind.
func (n *numbers) protection(s *Supply, f *supplyForm) {
	if f.Limits == nil {
		if key := stated(keyed{"retries", f.Retries != nil}, keyed{"retryAfter", f.RetryAfter != nil},
			keyed{"forgets", f.Forgets != nil}); key != "" {
			n.refuse(key, "with no limits")
		}
		if f.HoldUp != nil {
			s.HoldUp = n.must("holdUp", f.HoldUp, 0, mostHoldUp)
		}
		return
	}
	if len(f.Limits) == 0 {
		n.refuse("limits", "no pair of a load and seconds")
	}
	for i, p := range f.Limits {
		switch {
		case len(p) != 2:
			n.refuse(fmt.Sprintf("limits/%d", i), "not a load and seconds")
			return
		case !(p[0] > 0 && p[0] <= most):
			n.refuse(fmt.Sprintf("limits/%d/0", i), fmt.Sprintf("a load that is not above 0 and at most %g", float64(most)))
		case !(p[1] >= leastMean && p[1] <= mostMean):
			n.refuse(fmt.Sprintf("limits/%d/1", i), fmt.Sprintf("not from %g to %g", leastMean, float64(mostMean)))
		}
		s.Limits = append(s.Limits, Trip{p[0], p[1]})
	}
	if f.Retries == nil {
		n.fill("retries")
	} else {
		s.Retries = int(n.must("retries", new(float64(*f.Retries)), always, most))
	}
	if s.Retries != 0 || f.RetryAfter != nil {
		s.RetryAfter = n.must("retryAfter", f.RetryAfter, leastRetry, most)
	}
	s.Forgets = n.may("forgets", f.Forgets, 0, 0, most)
	s.HoldUp = n.may("holdUp", f.HoldUp, 0, 0, mostHoldUp)
}
