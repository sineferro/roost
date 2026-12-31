// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/statekey"
)

// limitedSignals are the signals of two GPUs, of which the power falls with the temperature.
const limitedSignals = `  gpu1.temp0: {from: "noise(62.0, 1.0)", kind: temperature}
  gpu2.temp0: {from: "noise(62.0, 1.0)", kind: temperature}
  gpu1.power: {from: "past(gpu1.temp0.upper-critical, 400, 700)", kind: power}
  psu1.leak: {from: 1.5e-9}
`

// hotRule is a rule of limits for both.
const hotRule = `gpu-hot: {of: "gpu{i}.temp0", from: invented, upper-critical: 90, upper-fatal: 105, hysteresis: 3, ` +
	`turnsOff: {upper-fatal: host}}`

const outAlarm = `psu-out: {when: {key: "f:psu{n}.absent"}, health: {of: host, is: critical}}`

// limitsWith is the base hardware file with two GPUs and these rules of limits and these alarms, each a flow mapping's inside.
func limitsWith(limits, alarms string) string {
	s := with("hardware.yaml", "signals:\n", "signals:\n"+limitedSignals)
	s = strings.Replace(s, "  bridge1:", "  gpu2: {kind: gpu, board: baseboard, firmware: [fw]}\n  bridge1:", 1)
	return s + "limits: {" + limits + "}\nalarms: {" + alarms + "}\n"
}

func TestLimitRules(t *testing.T) {
	edit := func(from, to string) string {
		if !strings.Contains(hotRule, from) {
			panic("no " + from)
		}
		return strings.Replace(hotRule, from, to, 1)
	}
	for _, c := range []struct {
		name, limits string
		is           error
		says         string
	}{
		{"a rule of two signals", hotRule, nil, ""},
		{"a captured number between two", edit("upper-critical: 90", "upper-caution: 90, upper-critical: captured"), nil, ""},
		{"one number for two limits of a side", edit("upper-fatal: 105", "upper-fatal: 90"), nil, ""},
		{"no limit", `cold: {of: gpu1.temp0, from: invented}, ` + hotRule, platform.ErrMalformed, "/limits/cold: no limit"},
		{"limits out of order", edit("upper-fatal: 105", "upper-fatal: 89"), platform.ErrMalformed,
			"/limits/gpu-hot/upper-fatal: not above upper-critical"},
		{"one number for a lower and an upper limit", edit("upper-critical", "lower-caution: 90, upper-critical"),
			platform.ErrMalformed, "/upper-critical: not above lower-caution"},
		{"a hysteresis as wide as the limits are apart", edit("upper-critical: 90, upper-fatal: 105, hysteresis: 3",
			"lower-critical: 40, upper-critical: 90, upper-fatal: 105, hysteresis: 50"), platform.ErrMalformed,
			"/limits/gpu-hot/hysteresis: as wide as lower-critical and upper-critical"},
		{"a hysteresis almost as wide", edit("upper-critical: 90, upper-fatal: 105, hysteresis: 3",
			"lower-critical: 40, upper-critical: 90, upper-fatal: 105, hysteresis: 49.9"), nil, ""},
		{"a pattern of two ways", edit("gpu{i}.temp0", "gpu{i}.{n}"), platform.ErrMalformed,
			"/limits/gpu-hot/of: a signal that can be read in two ways"},
		{"a number in quotes", edit("90", `"90"`), platform.ErrMalformed, "/limits"},
		{"a number of 7 decimals", edit("90", "90.0000001"), platform.ErrMalformed, "/limits"},
		{"a null", edit("105", ""), platform.ErrMalformed, "/limits/gpu-hot/upper-fatal: a null"},
		{"a hysteresis below zero", edit("hysteresis: 3", "hysteresis: -3"), platform.ErrMalformed, "/hysteresis: below zero"},
		{"a captured hysteresis", edit("hysteresis: 3", "hysteresis: captured"), platform.ErrMalformed, "/hysteresis: no number"},
		{"numbers from nowhere", edit("from: invented, ", ""), platform.ErrMalformed, "/from: none of captured, data-sheet"},
		{"no signal", edit("temp0", "temp7"), platform.ErrReference, "/limits/gpu-hot/of: a name of no signal"},
		{"a pattern that is none", edit("{i}", "{i"), platform.ErrMalformed, "/limits/gpu-hot/of: not the id of a signal, in"},
		{"two holes side by side", edit("{i}", "{i}{j}"), platform.ErrMalformed,
			"/limits/gpu-hot/of: not the id of a signal, in which a hole is written {i} or {name*}, " +
				"with one at most between two dots"},
		{"a signal of two rules", hotRule + `, one: {of: gpu2.temp0, from: invented, upper-caution: 80}`,
			platform.ErrMalformed, "/limits/one/of: a signal that another rule has"},
		{"a signal in exponent form", hotRule + `, one: {of: psu1.leak, from: invented, upper-caution: 80}`,
			platform.ErrMalformed, "/limits/one/of: a signal in exponent form"},
		{"a component turned off", edit("upper-fatal: host", "upper-fatal: gpu1"), platform.ErrReference,
			"/turnsOff/upper-fatal: no computer"},
		{"a limit that is not stated turns off", edit("{upper-fatal: host", "{upper-caution: host"), platform.ErrMalformed,
			"/turnsOff/upper-caution: a limit that the rule does not state"},
		{"past of a limit that is not stated", edit("upper-critical", "upper-caution"), platform.ErrReference,
			"/signals/gpu1.power/from: a limit that no rule of limits states"},
	} {
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": limitsWith(c.limits, "")}), b1)
		if !errors.Is(err, c.is) || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %v of %q", c.name, err, c.is, c.says)
		}
	}
	taken := strings.Replace(limitsWith(hotRule, ""), "  psu1.leak:", "  gpu2.temp0.upper-critical: {from: 1}\n  psu1.leak:", 1)
	if _, err := platform.Load(tree(map[string]string{"hardware.yaml": taken}), b1); !errors.Is(err, platform.ErrMalformed) {
		t.Errorf("a signal with the name of another's limit: %v", err)
	}
}

func TestLimitsOf(t *testing.T) {
	p := load(t, tree(map[string]string{"hardware.yaml": limitsWith(hotRule+", gpu-warm: "+
		`{of: gpu1.temp, from: published, lower-caution: -5.50, upper-caution: 80}`, "")}), b1)
	r, ok := p.Hardware.LimitsOf("gpu2.temp0")
	if !ok || r.Number(statekey.UpperCritical).Text != "90" || r.Number(statekey.UpperCaution).Text != "" ||
		r.Hysteresis.Value() != 3_000_000 || r.TurnsOff[statekey.UpperFatal] != "host" {
		t.Errorf("the limits of a signal are %+v, %v", r, ok)
	}
	if r, _ := p.Hardware.LimitsOf("gpu1.temp"); r.Number(statekey.LowerCaution).Text != "-5.50" ||
		r.Number(statekey.LowerCaution).Value() != -5_500_000 {
		t.Errorf("a number is read as %q", r.Number(statekey.LowerCaution))
	}
	for _, none := range []string{"gpu1.power", "gpu3.temp0"} {
		if r, ok := p.Hardware.LimitsOf(none); ok {
			t.Errorf("%s has the limits %+v", none, r)
		}
	}
	if got := p.Hardware.Limited(); len(got) != 3 || got["gpu1.temp0"] != "gpu-hot" || got["gpu1.temp"] != "gpu-warm" {
		t.Errorf("the signals with limits are %v", got)
	}
	invented := p.Hardware.InventedLimits()
	if len(invented) != 1 || invented[0].Name != "limit gpu-hot" ||
		invented[0].Value != "upper-critical 90, upper-fatal 105, hysteresis 3" || invented[0].From != "provisional" {
		t.Errorf("the invented limits are %+v", invented)
	}
}

// The rules of a file and the signals they are of have a bound each.
func TestLimitBounds(t *testing.T) {
	for _, c := range []struct {
		signals, rules, alarms int
		says                   string
	}{
		{1024, 1, 64, ""}, {1025, 1, 1, "/limits: more than 1024 signals"}, {1, 65, 1, "/limits: more than 64 rules"},
		{1, 1, 257, "/alarms: more than 256 alarms"},
	} {
		h := strings.Replace(base["hardware.yaml"], "signals:\n", "signals:\n"+
			repeated("  gpu1.t%[1]d: {from: 1}\n", c.signals), 1)
		h += "limits:\n  all: {of: \"gpu1.t{i}\", from: invented, upper-critical: 9}\n" +
			repeated("  none-%[1]d: {of: gpu1.temp, from: invented, upper-critical: 99}\n", c.rules-1) +
			"alarms:\n" + repeated("  h%[1]d: {when: {key: f:gpu1.absent}, health: {of: gpu1, is: warning}}\n", c.alarms)
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": h}), b1)
		if (err == nil) != (c.says == "") || err != nil && !strings.HasSuffix(err.Error(), c.says) {
			t.Errorf("%d signals, %d rules and %d alarms: %v, want %q", c.signals, c.rules, c.alarms, err, c.says)
		}
	}
}

func repeated(line string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, line, i+1)
	}
	return b.String()
}

// A numbered hole leaves the parts of a numbered one to another rule. A number with a dot is of a sensor and never of a part, so
// that a health of the owner it would give is nobody's.
func TestLimitsOfNumbered(t *testing.T) {
	hw := strings.Replace(limitsWith(hotRule+`, hbm-hot: {of: "gpu{i}-hbm.temp0", from: invented, upper-critical: 105}`,
		`gpu-hot: {when: {past: "gpu{i}.temp0.upper-critical"}, health: {of: "gpu{i}", is: critical}}`),
		"  psu1.leak:", "  gpu1-hbm.temp0: {from: 60}\n  gpu1.5.temp0: {from: 60}\n  psu1.leak:", 1)
	hw = strings.Replace(hw, "  bridge1:", "  gpu1-hbm: {kind: memory, board: gpu1}\n  bridge1:", 1)
	h := load(t, tree(map[string]string{"hardware.yaml": hw}), b1).Hardware
	if rated := h.Rated(); !slices.Equal(rated, []string{"gpu1", "gpu2"}) {
		t.Errorf("the health of %q is rated", rated)
	}
	got := h.Limited()
	want := map[string]string{"gpu1.temp0": "gpu-hot", "gpu2.temp0": "gpu-hot", "gpu1.5.temp0": "gpu-hot",
		"gpu1-hbm.temp0": "hbm-hot"}
	if !maps.Equal(got, want) {
		t.Errorf("the signals with limits are %v, want %v", got, want)
	}
}

// A limit is passed at its number and beyond, and over once the reading is back by more than the hysteresis.
func TestPassed(t *testing.T) {
	const number, hysteresis = 90_000_000, 3_000_000
	for _, c := range []struct {
		limit   string
		reading int64
		stood   bool
		want    bool
	}{
		{statekey.UpperCritical, 90_000_000, false, true},
		{statekey.UpperCritical, 89_900_000, false, false},
		{statekey.UpperCritical, 87_000_000, true, true},
		{statekey.UpperCritical, 86_900_000, true, false},
		{statekey.LowerCritical, 90_000_000, false, true},
		{statekey.LowerCritical, 90_100_000, false, false},
		{statekey.LowerCritical, 93_000_000, true, true},
		{statekey.LowerCritical, 93_100_000, true, false},
	} {
		if got := platform.Passed(c.limit, c.reading, number, hysteresis, c.stood); got != c.want {
			t.Errorf("%s at %d, where it stood %v: %v, want %v", c.limit, c.reading, c.stood, got, c.want)
		}
	}
}

// Changed thresholds are kept over a reset unless the file says otherwise.
func TestVolatileThresholds(t *testing.T) {
	for text, want := range map[string]bool{"": false, "thresholds: {volatile: false}\n": false,
		"thresholds: {volatile: true}\n": true} {
		h := load(t, tree(map[string]string{"hardware.yaml": limitsWith(hotRule, "") + text}), b1).Hardware
		if h.VolatileThresholds() != want {
			t.Errorf("with %q they are volatile: %v, want %v", text, !want, want)
		}
	}
}
