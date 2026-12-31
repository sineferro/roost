// SPDX-License-Identifier: BSD-3-Clause

package signal_test

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/signal"
)

// canary marks text a refusal must never quote.
const canary = "zq9canary"

func parsed(t *testing.T, defs map[string]string) *signal.Graph {
	t.Helper()
	g, err := signal.Parse(defs)
	if err != nil {
		t.Fatalf("Parse(%v) = %v", defs, err)
	}
	return g
}

// signalOf is the signal id of g, and the ids of what it reads.
func signalOf(t *testing.T, g *signal.Graph, id string) (*signal.Signal, []string) {
	t.Helper()
	i := slices.IndexFunc(g.Signals, func(s *signal.Signal) bool { return s.ID == id })
	if i < 0 {
		t.Fatalf("the graph has no %s", id)
	}
	var reads []string
	for _, in := range g.Signals[i].Inputs {
		reads = append(reads, g.Signals[in].ID)
	}
	return g.Signals[i], reads
}

// What a value can come to goes by the definition, through the signals that it reads.
func TestRange(t *testing.T) {
	g := parsed(t, map[string]string{"a.temp": "noise(40, 1.5)", "a.other": "-2", "a.sum": "sum(a.temp, a.other)",
		"a.most": "max(a.temp, a.other, 41)", "a.least": "min(a.temp, a.other)", "a.on": "on(host.power, a.temp, 0.5)",
		"a.past": "past(a.temp.upper-critical, a.other, 7)", "a.table": "table(a.temp, 30: -1, 60: 0.6)",
		"a.wait": "hysteresis(a.sum, 9)", "a.count": "counter(3)"})
	for id, want := range map[string][2]float64{"a.temp": {38.5, 41.5}, "a.other": {-2, -2}, "a.sum": {36.5, 39.5},
		"a.most": {41, 41.5}, "a.least": {-2, -2},
		"a.on": {0.5, 41.5}, "a.past": {-2, 7}, "a.table": {-1, 0.6}, "a.wait": {36.5, 39.5},
		"a.count": {0, float64(signal.Max) / signal.Unit}} {
		s, _ := signalOf(t, g, id)
		least, most := g.Range(s.Expr)
		if got := [2]float64{float64(least) / signal.Unit, float64(most) / signal.Unit}; got != want {
			t.Errorf("%s goes from %v to %v, want %v", id, got[0], got[1], want)
		}
	}
}

func TestParse(t *testing.T) {
	t.Run("the order puts each signal after what it reads, and says what each reads", func(t *testing.T) {
		g := parsed(t, map[string]string{
			"psu1.out":   "noise(12.0, 0.25)",
			"gpu1.temp":  "noise(sum(psu1.out, 28), 2)",
			"gpu1.power": "sum( gpu1.temp , psu1.out,-1 )",
			"amb":        "21",
		})
		var order []string
		for _, s := range g.Signals {
			order = append(order, s.ID)
		}
		if want := []string{"amb", "psu1.out", "gpu1.temp", "gpu1.power"}; !slices.Equal(order, want) {
			t.Errorf("the order is %v, want %v", order, want)
		}
		for id, want := range map[string][]string{"amb": nil, "gpu1.temp": {"psu1.out"},
			"gpu1.power": {"gpu1.temp", "psu1.out"}} {
			if _, got := signalOf(t, g, id); !slices.Equal(got, want) {
				t.Errorf("%s reads %v, want %v", id, got, want)
			}
		}
	})
	t.Run("a signal has the decimals and the bound of what it is made from", func(t *testing.T) {
		g := parsed(t, map[string]string{"a.x": "-3.25", "a.n": "noise(a.x, 0.125)", "a.s": "sum(a.x, 40, -0.5)",
			"a.on": "on(host.power, a.x, 7)", "a.c": "counter(0.5)", "a.edge": "noise(-999999999, 0.999999)"})
		for id, want := range map[string]struct {
			bound int64
			scale int
		}{"a.x": {3_250_000, 2}, "a.n": {3_375_000, 3}, "a.s": {43_750_000, 2}, "a.on": {7_000_000, 2},
			"a.c": {signal.Max, 1}, "a.edge": {signal.Max, 6}} {
			s, _ := signalOf(t, g, id)
			if s.Bound != want.bound || s.Expr.Scale != want.scale || s.Counter() != (id == "a.c") {
				t.Errorf("%s: bound %d, %d decimals, a counter %v; want %+v", id, s.Bound, s.Expr.Scale, s.Counter(), want)
			}
		}
	})
	t.Run("a signal's own draw is found wherever it is, and not that of what it reads", func(t *testing.T) {
		g := parsed(t, map[string]string{"a.x": "sum(1, on(host.power, noise(2, 0.5), 3))", "a.y": "sum(a.x, 1)"})
		for id, want := range map[string]int64{"a.x": 500_000, "a.y": 0} {
			if s, _ := signalOf(t, g, id); s.Noise() != want {
				t.Errorf("%s has the noise %d, want %d", id, s.Noise(), want)
			}
		}
	})
	t.Run("a region is no input, and is listed once", func(t *testing.T) {
		g := parsed(t, map[string]string{"gpu1.temp": "40",
			"psu1.load": "on(node.power, sum(gpu1.temp, 1), on(host.power, 2, on(node.power, 1, 0)))"})
		s, reads := signalOf(t, g, "psu1.load")
		if !slices.Equal(reads, []string{"gpu1.temp"}) || !slices.Equal(s.Regions, []string{"host.power", "node.power"}) {
			t.Errorf("it reads %v in the regions %v", reads, s.Regions)
		}
	})
	t.Run("a limit is no input, so that its signal may read what asks for it", func(t *testing.T) {
		g := parsed(t, map[string]string{"gpu1.temp": "sum(gpu1.power, 1)",
			"gpu1.power": "past(gpu1.temp.upper-critical, 400, past(gpu1.temp.upper-caution, 500.5, 700))"})
		s, reads := signalOf(t, g, "gpu1.power")
		if len(reads) != 0 || !slices.Equal(s.Limits, []string{"gpu1.temp.upper-caution", "gpu1.temp.upper-critical"}) ||
			len(s.Regions) != 0 || s.Bound != 700*signal.Unit || s.Expr.Scale != 1 {
			t.Errorf("it reads %v, asks for %v and %v, and is bound by %d with %d decimals", reads, s.Limits, s.Regions,
				s.Bound, s.Expr.Scale)
		}
	})
	t.Run("a table has its points, and the decimals and the bound of its values alone", func(t *testing.T) {
		g := parsed(t, map[string]string{"gpu1.temp": "40.125", "gpu2.temp": "-50", "a.hot": "max(gpu1.temp, gpu2.temp, 7)",
			"a.fans": "table( max(gpu1.temp,gpu2.temp) ,-5:0.25 , 60.5 : 0.5,80:0.5)"})
		s, reads := signalOf(t, g, "a.fans")
		want := []signal.Point{{At: -5_000_000, Is: 250_000}, {At: 60_500_000, Is: 500_000}, {At: 80_000_000, Is: 500_000}}
		if !slices.Equal(s.Expr.Points, want) || len(s.Expr.Args) != 1 || s.Expr.Args[0].Fn != signal.Most ||
			!slices.Equal(reads, []string{"gpu1.temp", "gpu2.temp"}) || s.Bound != 500_000 || s.Expr.Scale != 2 {
			t.Errorf("it reads %v, is bound by %d with %d decimals, and has %+v", reads, s.Bound, s.Expr.Scale, s.Expr)
		}
		if s, _ := signalOf(t, g, "a.hot"); s.Bound != 50_000_000 || s.Expr.Scale != 3 {
			t.Errorf("the most of three is bound by %d with %d decimals", s.Bound, s.Expr.Scale)
		}
	})
	t.Run("a hysteresis has the decimals and the bound of what it reads, and goes by what it last read", func(t *testing.T) {
		g := parsed(t, map[string]string{"a.x": "-40.5", "a.h": "hysteresis( max(a.x, 7), 2.25 )", "a.c": "counter(1)"})
		s, reads := signalOf(t, g, "a.h")
		if s.Expr.Value != 2_250_000 || s.Expr.Scale != 1 || s.Bound != 40_500_000 || len(s.Expr.Args) != 1 || !s.Recalls() ||
			!slices.Equal(reads, []string{"a.x"}) || s.Noise() != 0 {
			t.Errorf("it is bound by %d and is %+v", s.Bound, s.Expr)
		}
		if c, _ := signalOf(t, g, "a.c"); !c.Recalls() {
			t.Error("a count does not go by what it last read")
		}
		if x, _ := signalOf(t, g, "a.x"); x.Recalls() {
			t.Error("a number goes by what it last read")
		}
	})
	t.Run("the least of three has the decimals and the bound of the most", func(t *testing.T) {
		s, reads := signalOf(t, parsed(t, map[string]string{"a.x": "-50.25", "a.y": "min( a.x ,7, 9)"}), "a.y")
		if s.Expr.Fn != signal.Least || len(s.Expr.Args) != 3 || s.Bound != 50_250_000 || s.Expr.Scale != 2 ||
			!slices.Equal(reads, []string{"a.x"}) {
			t.Errorf("it is bound by %d and is %+v", s.Bound, s.Expr)
		}
	})
	t.Run("a signal lacks a reading for want of one it reads, but in a table, and in a min of all", func(t *testing.T) {
		for def, lost := range map[string]string{
			"7": "", "a.x": "a", "sum(a.x, b.x)": "a b ab", "max(a.x, 7)": "a", "noise(a.x, 1)": "a", "hysteresis(a.x, 1)": "a",
			"table(sum(a.x, b.x), 0: 0, 1: 1)": "", "max(table(a.x, 0: 0, 1: 1), b.x)": "b ab",
			"min(a.x, b.x)": "ab", "min(a.x, 7)": "", "min(sum(a.x, 1), max(a.x, b.x))": "a ab",
			"sum(min(a.x, b.x), b.x)": "b ab",
			"on(host.power, a.x, 1)":  "a", "past(b.x.upper-fatal, min(a.x, 2), 1)": "",
		} {
			g := parsed(t, map[string]string{"a.x": "1", "b.x": "2", "c.x": def})
			s, _ := signalOf(t, g, "c.x")
			for _, out := range []string{"", "a", "b", "ab"} {
				at, lacks := s.Expr.Lacks(func(i int) bool { return strings.Contains(out, g.Signals[i].ID[:1]) })
				want := out != "" && slices.Contains(strings.Fields(lost), out) || out == "ab" && lost == "a"
				if lacks != want || lacks && !strings.Contains(out, g.Signals[at].ID[:1]) {
					t.Errorf("without %q, %s lacks %v at %d, want %v", out, def, lacks, at, want)
				}
			}
		}
	})
	t.Run("of two refusals, the one of the id first in byte order is given, every run", func(t *testing.T) {
		defs := map[string]string{"a.x": "sum(1.5e-254, 1)", "b.x": "sum(1a, 2)"}
		for range 64 {
			if _, err := signal.Parse(defs); err == nil || !strings.Contains(err.Error(), "/a.x/from") {
				t.Fatalf("Parse = %v; want a.x's refusal", err)
			}
		}
	})
	t.Run("an id that is not a plain dotted name is refused", func(t *testing.T) {
		for _, id := range []string{"", "a b", "a(b)", "1a", "a,b"} {
			if _, err := signal.Parse(map[string]string{id: "1"}); !errors.Is(err, signal.ErrDefinition) {
				t.Errorf("Parse with id %q = %v; want refused", id, err)
			}
		}
	})
}

const (
	noNumber   = "a number that is not one"
	noName     = "a name that is not one"
	noSignal   = "a name of no signal"
	noFunction = "an unknown function"
	noExponent = "a number in exponent form is a whole definition, within its bounds, that no signal reads"
	notClosed  = "a call not closed"
	onTakes    = "on takes a region and two values"
	outOfRange = "a value out of range"
	within     = "a counter within a definition"
	tableTakes = "table takes what it goes by and from 2 to 20 points, each a number, a colon and a value"
	noRise     = "a table whose points do not rise"
	falls      = "a table whose values fall, so that none is safe for a reading that is missing"
	trailing   = "text after the expression"
	missing    = "an expression missing"
)

// refusals are the definitions that x.y may not have, beside amb, a signal of 21, and tiny, one of 1.5e-254.
var refusals = []struct{ name, def, why string }{
	{"empty", "", missing},
	{"blank", "   ", missing},
	{"an unknown function", canary + "(1)", noFunction},
	{"an unknown signal", "sum(" + canary + ", 1)", noSignal},
	{"trailing text", "noise(1, 1) " + canary, trailing},
	{"a counter in a sum of signs", "counter(1) + 1", trailing},
	{"an unclosed call", "sum(1, 2", notClosed},
	{"a stray close", "1)", trailing},
	{"an empty argument", "sum(1, , 2)", noName},
	{"a call with no arguments", "sum()", noName},
	{"a bare function name", "noise", noSignal},
	{"noise of one argument", "noise(1)", "noise takes two arguments"},
	{"a noise amplitude that is not a number", "noise(1, amb)",
		"a noise amplitude that is not a number of zero or more"},
	{"a negative noise amplitude", "noise(1, -1)", "a noise amplitude that is not a number of zero or more"},
	{"two noises in one signal", "sum(noise(1, 1), noise(2, 1))", "more than one draw"},
	{"two noises across on's branches", "on(host.power, noise(1, 1), noise(2, 1))", "more than one draw"},
	{"a number too long", "1234567890", noNumber},
	{"too many decimals", "1.1234567", noNumber},
	{"a number with no digits after the point", "1.", noNumber},
	{"an exponent of two whole digits", "12e3", noExponent},
	{"an exponent led by a zero", "0.5e3", noExponent},
	{"a zero in exponent form", "0e0", noExponent},
	{"an exponent of no digits", "1e", noExponent},
	{"an exponent of four digits", "1e0001", noExponent},
	{"an exponent past the bound", "1e401", noExponent},
	{"an exponent past the bound below", "1e-401", noExponent},
	{"a zero exponent with a minus", "1e-00", noExponent},
	{"an exponent after too many decimals", "1.00000000000000001e-9", noExponent},
	{"no digits between a dot and an e", "1.e3", noNumber},
	{"an exponent signed twice", "1e+-3", noExponent},
	{"an exponent with text after it", "1e3 x", noExponent},
	{"an exponent in a sum", "sum(1.5e-254, 1)", noExponent},
	{"an exponent after 7 decimals in a sum", "sum(1.2345678e-9, 1)", noExponent},
	{"an exponent of a capital E in a sum", "sum(1E3, 1)", noExponent},
	{"an exponent below zero in a sum", "sum(-1.5e-9, 1)", noExponent},
	{"an exponent in noise", "noise(1.5e-9, 0)", noExponent},
	{"an exponent as an amplitude", "noise(1, 1.5e-9)", noExponent},
	{"an exponent in on", "on(host.power, 1.5e-9, 0)", noExponent},
	{"a counter of an exponent", "counter(1.5e-9)", noExponent},
	{"a name of one in exponent form", "tiny", noExponent},
	{"a sum over one in exponent form", "sum(tiny, 1)", noExponent},
	{"a counter of one in exponent form", "counter(tiny)", noExponent},
	{"a plus sign", "+1", noName},
	{"calls nested too deep", strings.Repeat("sum(", 9) + "1" + strings.Repeat(")", 9), "calls nested too deep"},
	{"on nested too deep", strings.Repeat("sum(", 8) + "on(host.power, 1, 2)" + strings.Repeat(")", 8),
		"calls nested too deep"},
	{"too many arguments", "sum(1, 2, 3, 4, 5, 6, 7, 8, 9)", "too many arguments"},
	{"a sum out of range", "sum(" + strings.Repeat("999999999, ", 7) + "999999999)", outOfRange},
	{"noise that could leave the range", "noise(999999999, 1)", outOfRange},
	{"on that could leave the range", "sum(on(host.power, 999999999, 0), 999999999)", outOfRange},
	{"a rate that could leave the range", "counter(sum(999999999, 999999999))", outOfRange},
	{"a sum over a counter", "sum(ticks, 1)", outOfRange},
	{"a reference to itself", "sum(x.y, 1)", "a signal that reads itself, at some depth"},
	{"a non-ASCII byte", "sum(1, \xff)", noName},
	{"a quote", `"1"`, noName},
	{"a definition too long, and only that", "sum(1," + strings.Repeat(" ", 300) + "1)", "a definition too long"},
	{"a number run into a name", "sum(1a, 2)", notClosed},
	{"on with no comma after its region", "on(host.power 11, 2)", onTakes},
	{"on of four arguments", "on(host.power, 1, 2, 3)", onTakes},
	{"on of a region that is not a name", "on(1, 2, 3)", noName},
	{"past with no comma after its limit", "past(a.x.upper-critical 11, 2)", "past takes a limit and two values"},
	{"past of one value", "past(a.x.upper-critical, 1)", "past takes a limit and two values"},
	{"past of a number", "past(1, 2, 3)", noName},
	{"past that could leave the range", "sum(past(a.x.upper-fatal, 999999999, 0), 999999999)", outOfRange},
	{"max with no arguments", "max()", noName},
	{"max that could leave the range", "sum(max(1, -999999999), 999999999)", outOfRange},
	{"max of a counter", "max(counter(1), 1)", within},
	{"min with no arguments", "min()", noName},
	{"min that could leave the range", "sum(min(1, 999999999), 999999999)", outOfRange},
	{"min of a hysteresis", "min(hysteresis(amb, 2), 1)", "a hysteresis within a definition"},
	{"a table of nothing", "table()", noName},
	{"a table of no points", "table(amb)", tableTakes},
	{"a table of one point", "table(amb, 30: 1)", tableTakes},
	{"a table of 21 points", "table(amb" + rising(21) + ")", tableTakes},
	{"a table of values with no points", "table(amb, 30, 60)", tableTakes},
	{"a table of a point with no value", "table(amb, 30: 1, 60:)", noNumber},
	{"a table at a signal", "table(amb, amb: 1, 60: 2)", noNumber},
	{"a table of a signal's value", "table(amb, 30: 1, 60: amb)", noNumber},
	{"a table of a value in exponent form", "table(amb, 30: 1, 60: 2e3)", noExponent},
	{"a table not closed", "table(amb, 30: 1, 60: 2", notClosed},
	{"a table of a point that is there twice", "table(amb, 30: 1, 30: 2)", noRise},
	{"a table that falls", "table(amb, 30: 1, 60: 0.5)", falls},
	{"a table that could leave the range", "sum(table(amb, 0: -999999999, 1: 0), -999999999)", outOfRange},
	{"a table of itself", "table(x.y, 0: 0, 1: 1)", "a signal that reads itself, at some depth"},
	{"a hysteresis within a definition", "max(hysteresis(amb, 2), 1)", "a hysteresis within a definition"},
	{"a hysteresis of one argument", "hysteresis(amb)", "hysteresis takes two arguments"},
	{"a hysteresis of three", "hysteresis(amb, 1, 2)", "hysteresis takes two arguments"},
	{"a hysteresis of a signal", "hysteresis(1, amb)", "a hysteresis that is not a number of zero or more"},
	{"a hysteresis below zero", "hysteresis(1, -2)", "a hysteresis that is not a number of zero or more"},
	{"a hysteresis of a counter", "hysteresis(counter(1), 1)", within},
	{"a point in a sum", "sum(30: 1, 60: 2)", notClosed},
	{"on of a region that is a call", "on(sum(1), 2, 3)", onTakes},
	{"a counter of no rate", "counter()", noName},
	{"a counter of two rates", "counter(1, 2)", "counter takes one rate"},
	{"a counter inside a sum", "sum(counter(1), 1)", within},
	{"a counter inside on", "on(host.power, counter(1), 0)", within},
	{"noise of a counter", "noise(counter(1), 1)", within},
	{"a counter of a counter", "counter(counter(1))", within},
}

// rising is n points of a table.
func rising(n int) (points string) {
	for i := range n {
		points += fmt.Sprintf(", %d: %d", i, i)
	}
	return points
}

func TestParseRefuses(t *testing.T) {
	for _, c := range refusals {
		t.Run(c.name, func(t *testing.T) {
			g, err := signal.Parse(map[string]string{"amb": "21", "tiny": "1.5e-254", "ticks": "counter(1)", "x.y": c.def})
			e, ok := errors.AsType[*fault.Error](err)
			if !ok || g != nil || !errors.Is(err, signal.ErrDefinition) || e.At != "/x.y/from" || e.Why != c.why ||
				errors.Is(err, signal.ErrUnknown) != (c.why == noSignal) {
				t.Fatalf("Parse = %v, %v; want it refused at the signal: %s", g, err, c.why)
			}
			if strings.Contains(err.Error(), canary) {
				t.Errorf("the refusal %q quotes the definition", err)
			}
		})
	}
	t.Run("the most points that a table may have", func(t *testing.T) {
		s, _ := signalOf(t, parsed(t, map[string]string{"a.x": "table(1" + rising(20) + ")"}), "a.x")
		if len(s.Expr.Points) != 20 {
			t.Errorf("a table of 20 points has %d", len(s.Expr.Points))
		}
	})
	t.Run("a cycle is refused at a signal on it, not at one that only reads it", func(t *testing.T) {
		_, err := signal.Parse(map[string]string{"a.x": "sum(c.x, 1)", "b.x": "sum(d.x, 1)", "c.x": "sum(b.x, k.x)",
			"d.x": "sum(b.x, k.x)", "k.x": "1"})
		if e, ok := errors.AsType[*fault.Error](err); !ok || e.At != "/b.x/from" && e.At != "/d.x/from" {
			t.Errorf("Parse of a cycle = %v; want it refused at b.x or d.x", err)
		}
	})
}

func TestFixed(t *testing.T) {
	for _, c := range [][2]string{{"1.5e-254", "1.5e-254"}, {" \t2.50e+007 ", "2.50e+007"}, {"-9.99E+400", "-9.99E+400"},
		{"1e-400", "1e-400"}, {"1.2345678901234567e0", "1.2345678901234567e0"}} {
		if got, ok := signal.Fixed(c[0]); !ok || got != c[1] {
			t.Errorf("Fixed(%q) = %q, %v, want %q", c[0], got, ok, c[1])
		}
		if s, _ := signalOf(t, parsed(t, map[string]string{"a.x": c[0]}), "a.x"); s.Fixed != c[1] {
			t.Errorf("a signal of %q is fixed as %q", c[0], s.Fixed)
		}
	}
	for _, def := range []string{"1e401", "1e-401", "0e1", "24.50", "noise(1e3, 1)", "1e", "1.23456789012345678e1", ""} {
		if got, ok := signal.Fixed(def); ok {
			t.Errorf("Fixed(%q) = %q, want it refused", def, got)
		}
	}
}

func TestNumber(t *testing.T) {
	for text, want := range map[string]struct {
		value int64
		scale int
	}{"24.50": {24_500_000, 2}, "-0.000001": {-1, 6}, "007": {7_000_000, 0}, "999999999": {999_999_999_000_000, 0}} {
		if v, scale, ok := signal.Number(text); !ok || v != want.value || scale != want.scale {
			t.Errorf("Number(%q) = %d, %d, %v, want %+v", text, v, scale, ok, want)
		}
	}
	for _, text := range []string{"", "-", "1.", ".5", " 1", "1 ", "+1", "1e3", "1234567890", "1.1234567", "x"} {
		if v, _, ok := signal.Number(text); ok {
			t.Errorf("Number(%q) = %d, want it refused", text, v)
		}
	}
}

// A machine reads the text of each of its signals at every second, so that a text costs no memory, be it a number or not.
func TestNumberAllocatesNothing(t *testing.T) {
	for _, text := range []string{"-12.500", "x", ""} {
		if n := testing.AllocsPerRun(10, func() { signal.Number(text) }); n != 0 {
			t.Errorf("Number(%q) allocates %v times", text, n)
		}
	}
}

// FuzzParse holds a definition to a graph of its own or a refusal at its place in fixed words, and one fixed in exponent
// form to a number that is not zero and that no signal reads.
func FuzzParse(f *testing.F) {
	for _, def := range []string{"1.5e-254", "-9.99E+400", " 2.50e+007\t", "1e99999999999999999999", "24.50", "noise(40, 2)",
		"on(host.power, 1, -2.5)", "counter(2)", "sum(a.k, 1)",
		"hysteresis(noise(a.k, 1), 0.5)", "min(a.k, 2.5)",
		"table(max(a.k, 1), -1: 0.25, 30.5: 0.5)", "table(noise(a.k, 1)" + rising(20) + ")"} {
		f.Add(def)
	}
	whys := map[string]bool{}
	for _, c := range refusals {
		f.Add(c.def)
		whys[c.why] = true
	}
	f.Fuzz(func(t *testing.T, def string) {
		g, err := signal.Parse(map[string]string{"a.x": def, "a.k": "2"})
		text, fixed := signal.Fixed(def)
		if err != nil {
			if e, ok := errors.AsType[*fault.Error](err); !ok || e.At != "/a.x/from" || !whys[e.Why] || fixed && len(def) <= 256 {
				t.Fatalf("%q, fixed %v: %v", def, fixed, err)
			}
			return
		}
		s, _ := signalOf(t, g, "a.x")
		if s.Fixed != text || s.Bound < 0 || s.Bound > signal.Max || s.Expr.Scale < 0 || s.Expr.Scale > 6 {
			t.Fatalf("%q is parsed as %+v", def, s)
		}
		if points := s.Expr.Points; s.Expr.Fn == signal.Table {
			if len(points) < 2 || len(points) > 20 {
				t.Fatalf("%q is a table of %d points", def, len(points))
			}
			for i, p := range points[1:] {
				if p.At <= points[i].At || p.Is < points[i].Is {
					t.Fatalf("%q does not rise: %+v", def, points)
				}
			}
		}
		if !fixed {
			return
		}
		if n, ok := new(big.Rat).SetString(text); !ok || n.Sign() == 0 || text != strings.Trim(def, " \t") {
			t.Fatalf("%q is fixed as %q, no number but zero as it is written", def, text)
		}
		if _, err := signal.Parse(map[string]string{"a.x": def, "a.r": "a.x"}); err == nil {
			t.Fatalf("a signal reads %q", def)
		}
	})
}
