// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"cmp"
	"maps"
	"slices"

	"github.com/sineferro/roost/platform/signal"
)

// Why two series cannot be compared in a trouble.
const (
	whyUntried = "the other series does not have the trouble"
	whySteps   = "the other series has other steps"
	whyVoid    = "one of the two series does not tell"
)

// Compare lays what a BMC said beside what it is held to, each with its step and place, and gives a finding for each pair and for
// each that has none, by step. What is the same is paired before what only has the same step and place.
func Compare[A, B any](said []A, held []B, at func(A) (int, string), of func(B) (int, string), same func(A, B) bool) []Finding {
	paired, used := make([]Class, len(said)), make([]bool, len(held))
	for _, class := range []Class{Alike, Otherwise} {
		for i, a := range said {
			for k, b := range held {
				step, place := at(a)
				its, there := of(b)
				if paired[i] == "" && !used[k] && step == its && place == there && (class == Otherwise || same(a, b)) {
					paired[i], used[k] = class, true
				}
			}
		}
	}
	var out []Finding
	for i, a := range said {
		step, place := at(a)
		out = append(out, Finding{Class: cmp.Or(paired[i], Unstated), Step: step, At: place})
	}
	for k, b := range held {
		if !used[k] {
			step, place := of(b)
			out = append(out, Finding{Class: Unheard, Step: step, At: place})
		}
	}
	slices.SortStableFunc(out, func(a, b Finding) int { return cmp.Compare(a.Step, b.Step) })
	return out
}

// Against is r with each trouble held to the same one of another series, driven by the same steps: what followed, and not when or
// what each BMC does by itself.
func (r Result) Against(o Result) Result {
	r.To, r.Troubles = "another series", slices.Clone(r.Troubles)
	left := map[string]Trouble{}
	for _, t := range o.Troubles {
		left[t.ID] = t
	}
	for i, t := range r.Troubles {
		other, tried := left[t.ID]
		delete(left, t.ID)
		why := ""
		switch {
		case !tried:
			why = whyUntried
		case t.Verdict == Void || other.Verdict == Void:
			why = whyVoid
		case !sameSteps(t, other):
			why = whySteps
		}
		if why != "" {
			r.Troubles[i].Held = []Finding{{Class: Unheld, Why: why}}
			continue
		}
		r.Troubles[i].Held = t.against(other, append(r.Swinging(t), o.Swinging(other)...))
	}
	r.Untried = slices.Sorted(maps.Keys(left))
	return r
}

// Swinging are the sensors that r holds for noise in t.
func (r Result) Swinging(t Trouble) []string {
	out := slices.Clone(r.Rest.Restless)
	for _, at := range r.Irregular {
		if !t.follows(at) {
			out = append(out, at)
		}
	}
	return out
}

func (t Trouble) follows(at string) bool {
	return slices.ContainsFunc(t.Followed, func(f Reading) bool { return f.At == at })
}

// sameSteps says whether two troubles did the same to the same: in the rounds that both have, but for the value at rest.
func sameSteps(a, b Trouble) bool {
	if a.Signal != b.Signal || a.Of != b.Of || len(a.Steps) != len(b.Steps) {
		return false
	}
	for i := range a.Steps {
		x, y := a.Steps[i], b.Steps[i]
		if x.Act != y.Act {
			return false
		}
		for r := range min(len(x.Values), len(y.Values)) {
			v, _, _ := signal.Number(x.Values[r])
			w, _, _ := signal.Number(y.Values[r])
			if v != w && i < len(a.Steps)-1 {
				return false
			}
		}
	}
	return true
}

// against compares t to o, but for what tells of the sensors that are noisy in either series.
func (t Trouble) against(o Trouble, noisy []string) []Finding {
	entries := func(of []Heard) []Heard {
		return slices.DeleteFunc(slices.Clone(of), func(h Heard) bool {
			return slices.ContainsFunc(h.sensors, func(at string) bool { return slices.Contains(noisy, at) })
		})
	}
	changes := func(all []Changed) []Changed {
		return slices.DeleteFunc(slices.Clone(all), func(c Changed) bool {
			return slices.ContainsFunc(noisy, func(at string) bool { return Of(c.At, at) })
		})
	}
	out := Compare(t.Followed, o.Followed, func(f Reading) (int, string) { return 0, f.At },
		func(f Reading) (int, string) { return 0, f.At }, func(a, b Reading) bool { return maps.Equal(a.Limits, b.Limits) })
	step := func(h Heard) (int, string) { return h.Step, h.Log }
	out = append(out, Compare(entries(t.Entries), entries(o.Entries), step, step,
		func(a, b Heard) bool { return a.same(b.Entry) })...)
	place := func(c Changed) (int, string) { return c.Step, c.At }
	out = append(out, Compare(changes(t.Changes), changes(o.Changes), place, place,
		func(a, b Changed) bool { return a.Is == b.Is })...)
	if len(out) == 0 {
		return []Finding{{Class: Nothing}}
	}
	return out
}

func (e Entry) same(o Entry) bool {
	return e.Type == o.Type && e.Severity == o.Severity && e.MessageID == o.MessageID && e.Message == o.Message &&
		e.Origin == o.Origin && slices.Equal(e.Args, o.Args)
}
