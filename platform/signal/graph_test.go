// SPDX-License-Identifier: BSD-3-Clause

package signal_test

import (
	"errors"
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
	t.Run("a region is no input, and is listed once", func(t *testing.T) {
		g := parsed(t, map[string]string{"gpu1.temp": "40",
			"psu1.load": "on(node.power, sum(gpu1.temp, 1), on(host.power, 2, on(node.power, 1, 0)))"})
		s, reads := signalOf(t, g, "psu1.load")
		if !slices.Equal(reads, []string{"gpu1.temp"}) || !slices.Equal(s.Regions, []string{"host.power", "node.power"}) {
			t.Errorf("it reads %v in the regions %v", reads, s.Regions)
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
	{"on of a region that is a call", "on(sum(1), 2, 3)", onTakes},
	{"a counter of no rate", "counter()", noName},
	{"a counter of two rates", "counter(1, 2)", "counter takes one rate"},
	{"a counter inside a sum", "sum(counter(1), 1)", within},
	{"a counter inside on", "on(host.power, counter(1), 0)", within},
	{"noise of a counter", "noise(counter(1), 1)", within},
	{"a counter of a counter", "counter(counter(1))", within},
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

// FuzzParse holds a definition to a graph of its own or a refusal at its place in fixed words, and one fixed in exponent
// form to a number that is not zero and that no signal reads.
func FuzzParse(f *testing.F) {
	for _, def := range []string{"1.5e-254", "-9.99E+400", " 2.50e+007\t", "1e99999999999999999999", "24.50", "noise(40, 2)",
		"on(host.power, 1, -2.5)", "counter(2)", "sum(a.k, 1)"} {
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
