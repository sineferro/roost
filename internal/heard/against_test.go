// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/seriesfile"
)

// found are the findings of the one trouble of r, each as its class, its step and the end of its place.
func found(t *testing.T, r Result) string {
	t.Helper()
	var out []string
	for _, f := range one(t, r).Held {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %d %s%s", f.Class, f.Step, f.At[strings.LastIndexByte(f.At, '/')+1:],
			f.Why)))
	}
	return strings.Join(out, ", ")
}

// Two BMCs driven by the same steps are compared in what followed, whatever each does by itself and when.
func TestAgainst(t *testing.T) {
	const alike = "alike 0 temperature_FUSE_P12V_TEMP_C, alike 2 Entries, alike 3 Entries, alike 2 Health, alike 3 Health"
	warm := [][]float64{{109, 111, 109, 45}, {109, 114, 109, 45}, {109, 117, 109, 45}}
	for name, c := range map[string]struct {
		rounds      [][]float64
		one, other  func(b *bmc)
		noise       func(b *bmc) func(int)
		want        string
		differences int
	}{
		"the same, and one swings by itself": {heated, nil, nil, swings, alike, 0},
		"the other is silent": {heated, nil, func(b *bmc) { b.quiet = true }, nil,
			"alike 0 temperature_FUSE_P12V_TEMP_C, unstated 2 Entries, unstated 3 Entries, alike 2 Health, alike 3 Health", 2},
		"it is silent": {heated, func(b *bmc) { b.quiet = true }, nil, nil,
			"alike 0 temperature_FUSE_P12V_TEMP_C, unheard 2 Entries, unheard 3 Entries, alike 2 Health, alike 3 Health", 2},
		"in other words": {heated, nil, func(b *bmc) { b.word = "over" }, nil, "alike 0 temperature_FUSE_P12V_TEMP_C, " +
			"otherwise 2 Entries, otherwise 3 Entries, alike 2 Health, alike 3 Health", 2},
		"with another health": {heated, nil, func(b *bmc) { b.bad = "Warning" }, nil, "alike 0 temperature_FUSE_P12V_TEMP_C, " +
			"alike 2 Entries, alike 3 Entries, otherwise 2 Health, alike 3 Health", 1},
		"with another hysteresis": {warm, nil, func(b *bmc) { b.back = 2 }, nil, "alike 0 temperature_FUSE_P12V_TEMP_C, " +
			"alike 2 Entries, unstated 3 Entries, unheard 4 Entries, alike 2 Health, unstated 3 Health, unheard 4 Health", 4},
		"with no limits": {heated, nil, func(b *bmc) { b.limited = false }, nil,
			"otherwise 0 temperature_FUSE_P12V_TEMP_C, otherwise 2 Entries, otherwise 3 Entries, alike 2 Health, alike 3 Health",
			3},
	} {
		results := make([]Result, 2)
		for i, change := range []func(*bmc){c.one, c.other} {
			b := newBMC()
			if change != nil {
				change(b)
			}
			var noise func(int)
			if i == 1 && c.noise != nil {
				noise = c.noise(b)
			}
			results[i] = Judge(drive(b, c.rounds, noise))
		}
		r := results[0].Against(results[1])
		if got := found(t, r); got != c.want || r.Differences() != c.differences {
			t.Errorf("%s: %s, %d differences; want %s, %d", name, got, r.Differences(), c.want, c.differences)
		}
	}
}

// What one of the two holds for a sensor that swings by itself cannot be told from an answer, so it is in neither.
func TestAgainstNoise(t *testing.T) {
	rails := func(b *bmc) func(int) {
		return func(at int) {
			if at > 1 && at%3 == 0 {
				b.say("Critical", swing, "high", "assert", 5.3, 5.25)
				b.health[rail+"#/Status/Health"] = "Critical"
			} else {
				b.health[rail+"#/Status/Health"] = "OK"
			}
		}
	}
	calm, noisy := newBMC(), newBMC()
	answers := Judge(drive(calm, heated, rails(calm)))
	swung := Judge(drive(noisy, heated, swings(noisy)))
	if got := len(one(t, answers).Entries); got != 3 {
		t.Fatalf("%d entries came, want that of the rail too", got)
	}
	for name, r := range map[string]Result{"one": answers.Against(swung), "the other": swung.Against(answers)} {
		if r.Differences() != 0 {
			t.Errorf("where %s has the calm rail: %s", name, found(t, r))
		}
	}
}

func TestAgainstUnlike(t *testing.T) {
	judge := func(rounds [][]float64, change func(c *seriesfile.Capture)) Result {
		series, shots := drive(newBMC(), rounds, nil)
		for i := range series[2:] {
			change(&series[2+i])
		}
		return Judge(series, shots)
	}
	same := func(*seriesfile.Capture) {}
	r := judge(heated, same)
	for name, c := range map[string]struct {
		other Result
		want  string
	}{
		"no such trouble": {judge(heated, func(c *seriesfile.Capture) { c.Trouble = "another" }), "unheld 0 " + whyUntried},
		"other steps":     {judge([][]float64{{111, 45}, {114, 45}}, same), "unheld 0 " + whySteps},
		"other values":    {judge([][]float64{{100, 111, 45}, {100, 114, 45}}, same), "unheld 0 " + whySteps},
		"another part":    {judge(heated, func(c *seriesfile.Capture) { c.Of = "rail" }), "unheld 0 " + whySteps},
		"another act":     {judge(heated, func(c *seriesfile.Capture) { c.Act = "set" }), "unheld 0 " + whySteps},
		"a void one":      {judge(heated[:1], same), "unheld 0 " + whyVoid},
	} {
		if got := found(t, r.Against(c.other)); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	if r := r.Against(judge(heated, func(c *seriesfile.Capture) { c.Trouble = "another" })); !slices.Equal(r.Untried,
		[]string{"another"}) || r.Differences() != 0 {
		t.Errorf("untried %q, %d differences", r.Untried, r.Differences())
	}
	if r := r.Against(judge(heated[:2], same)); r.Differences() != 0 {
		t.Errorf("of fewer rounds: %s", found(t, r))
	}
	other := newBMC()
	other.temp = 50
	if r := r.Against(Judge(drive(other, [][]float64{{109, 111, 50}, {109, 114, 50}, {109, 117, 50}},
		nil))); r.Differences() != 0 ||
		one(t, r).Held[0].Class != Alike {
		t.Errorf("of a part that is warmer at rest: %s", found(t, r))
	}
	fixed := func() Result {
		b := newBMC()
		return Judge(drive(b, [][]float64{{60, 45}, {60, 45}}, func(int) { b.temp = 45 }))
	}
	if got := found(t, fixed().Against(fixed())); got != "nothing 0" {
		t.Errorf("of a trouble that reached neither: %s", got)
	}
}
