// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
)

const degree = 1_000_000

// passed is p without its entries, which it gives by their steps.
func passed(p Passing) (Passing, []int, []int) {
	steps := func(of []Heard) (out []int) {
		for _, h := range of {
			out = append(out, h.Step)
		}
		return out
	}
	on, off := steps(p.On), steps(p.Off)
	p.On, p.Off = nil, nil
	return p, on, off
}

func at(v int64) *int64 { return new(v * degree) }

func TestPassings(t *testing.T) {
	const word = "upper-critical"
	up := [][]float64{{109, 111, 109, 107, 45}, {109, 114, 109, 107, 45}, {109, 117, 109, 107, 45}}
	for name, c := range map[string]struct {
		change  func(b *bmc)
		rounds  [][]float64
		want    *Passing
		on, off []int
		least   int64
		under   int64
	}{
		"with a hysteresis that the steps bracket": {func(b *bmc) { b.back = 2 }, up,
			&Passing{Limit: word, Published: true, Number: 110 * degree, Step: 2, Back: 4, Passed: 111 * degree,
				Short: 109 * degree, Stood: at(109), Over: at(107)}, []int{2}, []int{4}, 1, 3},
		"with none tried": {nil, heated, &Passing{Limit: word, Published: true, Number: 110 * degree, Step: 2,
			Back: 3, Passed: 111 * degree, Short: 109 * degree, Over: at(45)}, []int{2}, []int{3}, 0, 65},
		"by the health alone": {func(b *bmc) { b.back, b.quiet = 2, true }, up,
			&Passing{Limit: word, Published: true, Number: 110 * degree, Step: 2, Back: 4, Passed: 111 * degree,
				Short: 109 * degree, Stood: at(109), Over: at(107)}, nil, nil, 1, 3},
		"by the log alone": {func(b *bmc) { b.back, b.well = 2, true }, up,
			&Passing{Limit: word, Published: true, Number: 110 * degree, Step: 2, Back: 4, Passed: 111 * degree,
				Short: 109 * degree, Stood: at(109), Over: at(107)}, []int{2}, []int{4}, 1, 3},
		"of a limit that no sensor publishes": {func(b *bmc) { b.back, b.limited = 2, false }, up,
			&Passing{Limit: word, Number: 111 * degree, Step: 2, Back: 4, Passed: 111 * degree,
				Short: 109 * degree, Stood: at(109), Over: at(107)}, []int{2}, []int{4}, 2, 4},
		"never said": {func(b *bmc) { b.quiet, b.well = true, true }, up, nil, nil, nil, 0, 0},
	} {
		b := newBMC()
		if c.change != nil {
			c.change(b)
		}
		got, other := one(t, Judge(drive(b, c.rounds, nil))).Passings()
		if len(other) > 0 || (c.want == nil) != (len(got) == 0) || len(got) > 1 {
			t.Errorf("%s: %+v, and %+v besides", name, got, other)
			continue
		}
		if c.want == nil {
			continue
		}
		p, on, off := passed(got[0])
		if !reflect.DeepEqual(p, *c.want) || !slices.Equal(on, c.on) || !slices.Equal(off, c.off) {
			t.Errorf("%s: %+v, said at %v and %v; want %+v at %v and %v", name, p, on, off, *c.want, c.on, c.off)
		}
		if least, under, ok := got[0].Hysteresis(); !ok || least != c.least*degree || under != c.under*degree {
			t.Errorf("%s: hysteresis from %d to under %d, %v; want %d and %d", name, least, under, ok, c.least, c.under)
		}
	}
}

// judged is a trouble whose sensor has limits, with what came of it given by hand.
func judged(limits map[string]float64, values []string, entries []Heard, healths ...Changed) Trouble {
	t := Trouble{ID: "t", Signal: "s", Rounds: 2, Verdict: Said, Followed: []Reading{{At: fuse, Limits: limits}},
		Entries: entries}
	for _, v := range values {
		t.Steps = append(t.Steps, Step{Act: "machine-hold", Values: []string{v, v}})
	}
	for _, c := range healths {
		c.At = fuse + "#/Status/Health"
		t.Changes = append(t.Changes, c)
	}
	return t
}

func said(step int, severity, text string) Heard {
	return Heard{Step: step, Log: events, Entry: Entry{Severity: severity, Message: text}, sensors: []string{fuse}}
}

// A limit fits a passing where all that passed it does and all that did not does not, and where it is the one that is published.
func TestPassingFits(t *testing.T) {
	up, down := Passing{Limit: "upper-critical", Passed: 95, Short: 88}, Passing{Limit: "lower-critical", Passed: 3, Short: 10}
	published := up
	published.Published, published.Number = true, 90
	for _, c := range []struct {
		p      Passing
		number int64
		want   bool
	}{{up, 88, false}, {up, 89, true}, {up, 95, true}, {up, 96, false}, {down, 10, false}, {down, 9, true}, {down, 3, true},
		{down, 2, false}, {published, 90, true}, {published, 91, false}} {
		if got := c.p.Fits(c.number); got != c.want {
			t.Errorf("%d fits %+v: %v, want %v", c.number, c.p, got, c.want)
		}
	}
}

func TestStray(t *testing.T) {
	of := Trouble{Followed: []Reading{{At: fuse}}}
	for want, sensors := range map[bool][][]string{true: {{rail}}, false: {nil, {fuse}, {rail, fuse}}} {
		for _, s := range sensors {
			if got := of.Stray(Heard{sensors: s}); got != want {
				t.Errorf("an entry of %q is stray: %v, want %v", s, got, want)
			}
		}
	}
}

// What a BMC says of a limit may be of the milder of two, may come back after it was further past, and may contradict itself.
func TestPassingsOdd(t *testing.T) {
	limits := map[string]float64{"upper-caution": 80, "upper-critical": 110}
	hot, cool := Changed{Step: 1, Is: "Critical"}, Changed{Step: 3, Is: "OK"}
	ps, _ := judged(limits, []string{"111", "115", "45"}, nil, hot, cool).Passings()
	if len(ps) != 1 || ps[0].Stood != nil || ps[0].Over == nil {
		t.Errorf("of a reading that only went up: %+v", ps)
	}
	ps, _ = judged(limits, []string{"111", "107", "108", "45"}, nil, hot, cool).Passings()
	if len(ps) != 1 {
		t.Fatalf("passed %+v, want one", ps)
	}
	if least, under, ok := ps[0].Hysteresis(); ok {
		t.Errorf("passed at 107 and over at 108, and the hysteresis is from %d to under %d", least, under)
	}
	ps, _ = judged(limits, []string{"111", "45"}, nil, Changed{Step: 1, Is: "Warning"}, Changed{Step: 2, Is: "OK"}).Passings()
	if len(ps) != 1 || ps[0].Limit != "upper-caution" {
		t.Errorf("of a warning past both limits: %+v, want the caution", ps)
	}
}

// Several limits may be passed in one round, and at one step. An entry is that of the limit it names, or else the worst one's.
func TestPassingsSeveral(t *testing.T) {
	limits := map[string]float64{"upper-caution": 80, "upper-critical": 90, "lower-critical": 5}
	show := func(ps []Passing, other []Heard) string {
		out := ""
		for _, p := range ps {
			p, on, off := passed(p)
			out += fmt.Sprintf("%s %d-%d %v %v; ", p.Limit, p.Step, p.Back, on, off)
		}
		return fmt.Sprintf("%s%d", out, len(other))
	}
	for name, c := range map[string]struct {
		t    Trouble
		want string
	}{
		"one after the other": {judged(limits, []string{"85", "95", "85", "40"}, []Heard{said(1, "Warning", "a"), said(2,
			"Critical", "b"),
			said(3, "Warning", "c"), said(4, "OK", "d")}, Changed{Step: 1, Is: "Warning"}, Changed{Step: 2, Is: "Critical"},
			Changed{Step: 3, Is: "Warning"}, Changed{Step: 4, Is: "OK"}),
			"upper-caution 1-4 [1] [4]; upper-critical 2-3 [2] [3]; 0"},
		"at one step, by name": {judged(limits, []string{"95", "40"}, []Heard{said(1, "Warning", "past {upper-caution}"),
			said(1, "Critical", "past {upper-critical:1}"), said(2, "OK", "under {upper-caution}"),
			said(2, "OK", "under {upper-critical:1}")}, Changed{Step: 1, Is: "Critical"}, Changed{Step: 2, Is: "OK"}),
			"upper-caution 1-2 [1] [2]; upper-critical 1-2 [1] [2]; 0"},
		"at one step, one said": {judged(limits, []string{"95", "40"}, []Heard{said(1, "Critical", "hot"), said(2, "OK",
			"cool")}),
			"upper-critical 1-2 [1] [2]; 0"},
		"on the lower side": {judged(limits, []string{"3", "40"}, []Heard{said(1, "Critical", "cold")}, Changed{Step: 1,
			Is: "Critical"},
			Changed{Step: 2, Is: "OK"}), "lower-critical 1-2 [1] []; 0"},
		"never said to be back": {judged(limits, []string{"95", "40"}, []Heard{said(1, "Critical", "hot")}),
			"upper-critical 1-0 [1] []; 0"},
		"at a reading that passes none": {judged(limits, []string{"60", "40"}, []Heard{said(1, "Critical", "hot")}), "1"},
		"of a name on the other side": {judged(limits, []string{"95", "40"}, []Heard{said(1, "Critical",
			"past {lower-critical}")}),
			"1"},
	} {
		if got := show(c.t.Passings()); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	void := judged(limits, []string{"95", "40"}, []Heard{said(1, "Critical", "hot")})
	void.Verdict = Void
	if got := show(void.Passings()); got != "1" {
		t.Errorf("of a void trouble: %s, want no limit", got)
	}
}
