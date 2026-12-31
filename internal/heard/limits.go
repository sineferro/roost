// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"math"
	"slices"
	"strings"

	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// Passing is a limit of a trouble's signal that the BMC told of in every round, as the signal passed it and as it came back.
// Numbers are in millionths, as a signal has them.
type Passing struct {
	Limit string // its word, as upper-critical
	// Published says that the sensor gives the Number. Else it is the reading nearest to the limit that was said to be past it.
	Published bool
	Number    int64
	// Step is where it was passed, and Back where the BMC said that it is over, 0 where it never did.
	Step, Back int
	// Passed and Short are the readings nearest to the limit of those that passed it, and of those that did not.
	Passed, Short int64
	// Stood is the reading furthest back at which the BMC still held it for passed, and Over the nearest at which it said that it
	// is over; nil where there is none.
	Stood, Over *int64
	On, Off     []Heard // what the logs said at Step and at Back
}

// Hysteresis is what the steps say of how far back a reading has to be: at least least, and less than under. It is not ok where
// the BMC never said that the limit is over, or where its rounds contradict each other.
func (p Passing) Hysteresis() (least, under int64, ok bool) {
	if p.Over == nil {
		return 0, 0, false
	}
	of := side(p.Limit)
	if p.Stood != nil {
		least = max(0, of*(p.Number-*p.Stood))
	}
	under = of * (p.Number - *p.Over)
	return least, under, least < under
}

// side is 1 for a limit that a reading passes on its way up, and -1 for the others, so that times it the greater is the further
// past.
func side(limit string) int64 {
	if strings.HasPrefix(limit, "upper-") {
		return 1
	}
	return -1
}

var ranks = []string{"OK", "Warning", "Critical"}

// rank is how bad a limit is for its sensor, by the health that Redfish shows of it.
func rank(limit string) int {
	if statekey.LimitHealth(limit) == statekey.HealthWarning {
		return 1
	}
	return 2
}

// Passings are the limits that the BMC told of in t, the mildest of a side first, and the other entries that came of t.
func (t Trouble) Passings() (out []Passing, other []Heard) {
	l, ok := t.lay()
	if !ok {
		return nil, t.Entries
	}
	for _, sign := range []int64{1, -1} {
		out = append(out, l.published(sign)...)
		out = append(out, l.unpublished(sign)...)
	}
	for i, e := range t.Entries {
		if !l.taken[i] {
			other = append(other, e)
		}
	}
	return out, other
}

// Stray says whether e, an entry of t, tells of sensors and of none that followed: what chance may bring in every round, if
// seldom.
func (t Trouble) Stray(e Heard) bool {
	return len(e.sensors) > 0 && !slices.ContainsFunc(t.Followed, func(f Reading) bool {
		return slices.Contains(e.sensors,
			f.At)
	})
}

// laid is a trouble whose signal was set, laid out by step.
type laid struct {
	t      Trouble
	values [][]int64 // of each step, those of the rounds
	health []int     // the rank of the health that the sensor shows after each step
	fell   bool      // whether it was ever other than OK
	limits map[string]int64
	taken  []bool // of the entries, whether a limit has it
}

// Micro is a number as a signal has it, in millionths.
func Micro(v float64) int64 { return int64(math.Round(v * signal.Unit)) }

func (t Trouble) lay() (laid, bool) {
	l := laid{t: t, limits: map[string]int64{}, taken: make([]bool, len(t.Entries))}
	if t.Verdict != Said || len(t.Followed) == 0 {
		return l, false
	}
	for _, s := range t.Steps {
		if len(s.Values) == 0 || len(s.Values) != t.Rounds {
			return l, false
		}
		var of []int64
		for _, text := range s.Values {
			v, _, ok := signal.Number(text)
			if !ok {
				return l, false
			}
			of = append(of, v)
		}
		l.values = append(l.values, of)
	}
	for _, f := range slices.Backward(t.Followed) {
		for name, v := range f.Limits {
			l.limits[name] = Micro(v)
		}
	}
	l.health = make([]int, len(t.Steps))
	for _, c := range t.Changes {
		if !slices.ContainsFunc(t.Followed, func(f Reading) bool { return c.At == HealthOf(f.At) }) {
			continue
		}
		for i := c.Step - 1; i < len(l.health); i++ {
			l.health[i] = max(slices.Index(ranks, c.Is), 0)
		}
		l.fell = l.fell || slices.Index(ranks, c.Is) > 0
	}
	return l, true
}

// HealthOf is the place of the health of the resource, or of the object in one, at a place.
func HealthOf(at string) string {
	if !strings.Contains(at, "#") {
		at += "#"
	}
	return at + "/Status/Health"
}

// rest are the values before the first step, which the last gives back.
func (l *laid) rest() []int64 { return l.values[len(l.values)-1] }

// beyond says whether each of values, or where none is asked for none of them, is past a limit on the side of sign.
func beyond(values []int64, number, sign int64, all bool) bool {
	for _, v := range values {
		if (sign*(v-number) >= 0) != all {
			return false
		}
	}
	return true
}

// published are the limits that the sensor publishes on a side and that the BMC told of. Those that one step passes share what
// was said there.
func (l *laid) published(sign int64) []Passing {
	at := map[int][]string{}
	for _, word := range onSide(sign) {
		number, ok := l.limits[word]
		if !ok || !beyond(l.rest(), number, sign, false) {
			continue
		}
		step := slices.IndexFunc(l.values, func(of []int64) bool { return !beyond(of, number, sign, false) })
		if step >= 0 && beyond(l.values[step], number, sign, true) {
			at[step] = append(at[step], word)
		}
	}
	var out []Passing
	for step := range l.values {
		out = append(out, l.passed(step, at[step], func(word string) int64 { return l.limits[word] }, true)...)
	}
	return l.back(out)
}

// unpublished are limits of a side of which the sensor publishes none, made of what the BMC told: its word is by the health, or
// the severity, that it gave.
func (l *laid) unpublished(sign int64) []Passing {
	for _, word := range onSide(sign) {
		if _, ok := l.limits[word]; ok {
			return nil
		}
	}
	var out []Passing
	worst := 0
	for step, values := range l.values {
		nearest := slices.Min(values)
		if sign < 0 {
			nearest = slices.Max(values)
		}
		if !beyond(l.rest(), nearest, sign, false) {
			continue
		}
		is := l.health[step]
		for i, e := range l.t.Entries {
			if e.Step == step+1 && !l.taken[i] && !l.fell {
				is = max(is, slices.Index(ranks, e.Severity))
			}
		}
		if is <= worst {
			continue
		}
		worst = is
		word := onSide(sign)[is-1]
		out = append(out, l.passed(step, []string{word}, func(string) int64 { return nearest }, false)...)
	}
	return l.back(out)
}

// onSide are the limits of a side, the mildest first.
func onSide(sign int64) []string {
	if sign > 0 {
		return statekey.Limits[3:]
	}
	return []string{statekey.LowerCaution, statekey.LowerCritical, statekey.LowerFatal}
}

// names is the limit whose number an entry has, "" for none.
func (e Entry) names() string {
	text := strings.Join(append([]string{e.Message}, e.Args...), " ")
	for _, word := range statekey.Limits {
		if strings.Contains(text, "{"+word+"}") || strings.Contains(text, "{"+word+":") {
			return word
		}
	}
	return ""
}

// take gives the limits, the mildest first, the entries of a step that none has yet: each to the one that it names, or, where it
// names none, to the worst.
func (l *laid) take(step int, limits []string) map[string][]Heard {
	out := map[string][]Heard{}
	for i, e := range l.t.Entries {
		word := e.names()
		if word == "" && len(limits) > 0 {
			word = limits[len(limits)-1]
		}
		if e.Step == step+1 && !l.taken[i] && slices.Contains(limits, word) {
			l.taken[i] = true
			out[word] = append(out[word], e)
		}
	}
	return out
}

// passed are those of the limits that step passes that the BMC told of there, by an entry or by the health of the sensor.
func (l *laid) passed(step int, limits []string, number func(string) int64, published bool) []Passing {
	said := l.take(step, limits)
	before := 0
	if step > 0 {
		before = l.health[step-1]
	}
	worst := ""
	if l.health[step] > before {
		for _, word := range limits {
			if rank(word) <= l.health[step] {
				worst = word
			}
		}
	}
	var out []Passing
	for _, word := range limits {
		if len(said[word]) > 0 || word == worst {
			out = append(out, Passing{Limit: word, Published: published, Number: number(word),
				Step: step + 1, On: said[word]})
		}
	}
	return out
}

// back finds where the BMC said that each limit is over, the worst first, and the readings that bracket it.
func (l *laid) back(limits []Passing) []Passing {
	for i := range slices.Backward(limits) {
		p := &limits[i]
		sign := side(p.Limit)
		for step := p.Step; step < len(l.values) && p.Back == 0; step++ {
			if !beyond(l.values[step], p.Number, sign, false) {
				continue
			}
			if l.fell && l.health[step] >= rank(p.Limit) {
				continue
			}
			p.Off = l.take(step, []string{p.Limit})[p.Limit]
			if l.fell || len(p.Off) > 0 {
				p.Back = step + 1
			}
		}
		l.bracket(p)
	}
	return limits
}

// bracket gives p the readings that say where its limit is, and how far back it is over.
func (l *laid) bracket(p *Passing) {
	sign := side(p.Limit)
	past := func(a, b int64) int64 { return sign * max(sign*a, sign*b) } // the further past the limit
	short := func(a, b int64) int64 { return sign * min(sign*a, sign*b) }
	p.Short = l.rest()[0]
	p.Passed = l.values[p.Step-1][0]
	for i, values := range l.values {
		step := i + 1
		for _, v := range values {
			switch {
			case step < p.Step || p.Back > 0 && step >= p.Back || step == len(l.values) && p.Back == 0:
				p.Short = past(p.Short, v)
			case step == p.Step:
				p.Passed = short(p.Passed, v)
			case sign*(v-p.Number) < 0 && p.Back > 0:
				if p.Stood == nil {
					p.Stood = &v
				}
				p.Stood = new(short(*p.Stood, v))
			}
			if step == p.Back {
				if p.Over == nil {
					p.Over = &v
				}
				p.Over = new(past(*p.Over, v))
			}
		}
	}
}

// Fits says whether a limit at number passes at the readings that passed p, and not at those that did not, and is the one that
// the
// sensor publishes where it does.
func (p Passing) Fits(number int64) bool {
	of := side(p.Limit)
	return of*p.Short < of*number && of*number <= of*p.Passed && (!p.Published || number == p.Number)
}
