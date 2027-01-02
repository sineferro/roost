// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"errors"
	"fmt"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/snmpfile"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/internal/take"
)

// The bounds of numbers that are no amounts, and what is taken where a file leaves a number out.
const (
	mostAmount  = take.MostAmount
	mostAir     = 6e7
	mostSeconds = 1e6
	mostPoints  = 64   // of a trip curve
	mostParts   = 1024 // pumps and chillers of a loop
	mostOutlets = 1000 // of a PDU

	loopExponent   = 1.7
	chargeSeconds  = 1533
	chargeKnee     = 0.217
	battery        = 1.24
	cut, target    = 0.97, 0.95
	release, raise = 0.9, 0.05
	window, hold   = 7, 30

	handlerRamp, chillerRamp = 30, 180 // s
	draws, blows             = 2000, 300
	// J/(m3 K) of air at 20 C or so, and of water.
	airPerDegree, waterPerDegree = 1206, 4.17e6
	mostHeight                   = 20_000 // mm
	// Below this a height is most likely one in metres.
	leastHeight = 10
)

// lines are the lines that a feed, a PDU and a bank may be on.
var lines = []string{"", "L1", "L2", "L3", "L1-L2", "L2-L3", "L3-L1"}

const noLine = "none of L1, L2, L3, L1-L2, L2-L3 and L3-L1"

func line(t *take.Taker, key, l string) string {
	if !slices.Contains(lines, l) {
		t.Fail(key, noLine)
	}
	return l
}

// count is a whole number from 1 to hi that the file has to state.
func count(t *take.Taker, key string, v, hi int) int {
	if v < 1 || v > hi {
		t.Fail(key, fmt.Sprintf("not from 1 to %d", hi))
	}
	return v
}

// pairs is a list of pairs, each number of which check judges beside the pair before.
func pairs(t *take.Taker, key string, list [][]float64, least int, check func(i int, p, before [2]float64) bool,
	why string) (out [][2]float64) {
	if len(list) < least {
		t.Fail(key, fmt.Sprintf("fewer than %d pairs", least))
	}
	var before [2]float64
	for i, p := range list {
		if len(p) != 2 || !check(i, [2]float64(p), before) {
			t.Fail(fmt.Sprintf("%s/%d", key, i), why)
			return nil
		}
		before = [2]float64(p)
		out = append(out, before)
	}
	return out
}

// efficiency is that of what loses power, none if the file leaves it out.
func efficiency(t *take.Taker, key string, list [][]float64, needed bool) [][2]float64 {
	if list == nil && !needed {
		return nil
	}
	return pairs(t, key, list, 3, func(i int, p, before [2]float64) bool {
		return p[0] > 0 && p[0] <= 10 && (i == 0 || p[0] > before[0]) && p[1] > 0 && p[1] <= 1
	}, "not a load above 0, above the one before and at most 10, and an efficiency above 0 and at most 1")
}

// limits are pairs of a load and the seconds that its mean is taken over.
func limits(t *take.Taker, key string, list [][]float64) [][2]float64 {
	if list == nil {
		return nil
	}
	return pairs(t, key, list, 1, func(_ int, p, _ [2]float64) bool {
		return p[0] > 0 && p[0] <= mostAmount && p[1] >= 0.01 && p[1] <= 86400
	}, "not a load above 0 and from 0.01 to 86400 seconds")
}

// guards refuses a breaker without a rating, one that is not there and a rating without one.
func (r *reader) guards(t *take.Taker, breaker string, rating *float64) float64 {
	switch {
	case breaker == "":
		if rating != nil {
			t.Fail("rating", "it is that of a breaker, and there is none")
		}
		return 0
	case r.p.Kinds.Breakers[breaker].Points == nil:
		t.Fail("breaker", "no kind of breaker")
	}
	return t.Above("rating", rating, mostAmount)
}

func (r *reader) breaker(t *take.Taker, f breakerForm) Breaker {
	b := Breaker{From: r.from(t, f.From, true), RunsOn: "early", TestedFrom: [2]float64{0, 1}}
	b.Points = pairs(t, "points", f.Points, 2, func(i int, p, before [2]float64) bool {
		if i == 0 {
			return p[0] >= 1.01 && p[0] <= 1000 && p[1] > 0 && p[1] <= mostAmount
		}
		return p[0] > before[0] && p[0] <= 1000 && p[1] > 0 && p[1] < before[1]
	}, "not a load from 1.01, rising, and seconds above 0, falling")
	if len(f.Points) > mostPoints {
		t.Fail("points", "more than 64 pairs")
	}
	switch {
	case f.TestedFrom == nil:
		t.Fill("testedFrom/0", 0)
		t.Fill("testedFrom/1", 1)
	case len(f.TestedFrom) != 2 || !(f.TestedFrom[0] >= 0 && f.TestedFrom[0] <= f.TestedFrom[1] && f.TestedFrom[1] <= 1):
		t.Fail("testedFrom", "not two loads from 0 to 1, the first not above the second")
	default:
		b.TestedFrom = [2]float64(f.TestedFrom)
	}
	switch f.RunsOn {
	case "", "early":
	case "late":
		b.RunsOn = f.RunsOn
	default:
		t.Fail("runsOn", "neither early nor late")
	}
	return b
}

func (r *reader) pduKind(t *take.Taker, f pduKindForm) PDUKind {
	k := PDUKind{From: r.from(t, f.From, true), Breaker: f.Breaker}
	if f.Manage != nil {
		k.Manage = r.manage(t, f.Manage)
	}
	k.Rating = r.guards(t, f.Breaker, f.Rating)
	if f.Volts != nil {
		k.Volts = t.Must("volts", f.Volts, 0, 1e6)
	}
	sum := 0
	switch {
	case (f.Outlets != nil) == (f.Banks != nil):
		t.Fail("outlets", "it has either outlets or banks of them")
	case f.Outlets != nil:
		k.Outlets = count(t, "outlets", *f.Outlets, mostOutlets)
		sum = k.Outlets
	case len(f.Banks) == 0:
		t.Fail("banks", "none")
	}
	for i, b := range f.Banks {
		at := r.taker(fmt.Sprintf("%s/banks/%d", t.At, i))
		bank := Bank{Breaker: b.Breaker, Rating: r.guards(at, b.Breaker, b.Rating),
			Outlets: count(at, "outlets", b.Outlets, mostOutlets), Line: line(at, "line", b.Line)}
		k.Banks, sum = append(k.Banks, bank), sum+bank.Outlets
		keep(t, r.done(at))
	}
	if sum > mostOutlets {
		t.Fail("banks", "more than 1000 outlets")
	}
	return k
}

func (r *reader) airHandlerKind(t *take.Taker, f airHandlerKindForm) AirHandlerKind {
	k := AirHandlerKind{From: r.from(t, f.From, true), Flow: t.Above("flow", f.Flow, mostAir),
		Standing: optional(t, "standing", f.Standing, mostAir), Fan: optional(t, "fan", f.Fan, mostAmount),
		Coil: layoutfile.Exchanger(t.Coil("coil", f.Coil, mostAir)), Passes: optional(t, "passes", f.Passes, mostAmount),
		Ramp: t.May("ramp", f.Ramp, handlerRamp, 0, mostSeconds), Draws: t.May("draws", f.Draws, draws, 0, mostHeight),
		Blows: t.May("blows", f.Blows, blows, 0, mostHeight)}
	// Rounded, so that machines whose logarithm differs in the last bit resolve the same plant.
	stores := 0.0
	if ua := rated(k.Coil); ua >= 0 {
		stores = math.Round(CoilSeconds * ua)
	} else {
		t.Fail("coil/watts", "more than any exchanger passes between these two streams")
	}
	if f.Stores != nil {
		k.Stores = t.Above("stores", f.Stores, mostAmount)
	} else {
		k.Stores = t.May("stores", nil, stores, 0, mostAmount)
		// A coil that was refused has said why, and that stays what is told.
		if !(stores > 0 && stores <= mostAmount) {
			t.Fail("coil", "the metal that it stores by default, 60 s of its UA, is not above 0 and at most 1e9")
		}
	}
	for _, h := range []struct {
		key string
		mm  float64
	}{{"draws", k.Draws}, {"blows", k.Blows}} {
		if h.mm > 0 && h.mm < leastHeight {
			r.p.Notices = append(r.p.Notices, t.At+"/"+h.key+": below 10, and heights are in mm")
		}
	}
	return k
}

// rated is the UA of a coil of an air handler at its two flows, and below 0 where its watts are more than an exchanger in
// counterflow passes. A coil that was refused already has 0.
func rated(c layoutfile.Exchanger) float64 {
	if c.UA != 0 || !(c.Watts > 0 && c.Difference > 0 && c.Flow > 0 && c.Water > 0) {
		return c.UA
	}
	// W/K that the air, in m3/min, and the water, in l/min, take to warm by a degree.
	air, water := c.Flow/60*airPerDegree, c.Water/60000*waterPerDegree
	least := min(air, water)
	ratio, part := least/max(air, water), c.Watts/float64(least*c.Difference)
	switch {
	case !(part < 1):
		return -1
	case 1-ratio < 1e-7:
		return least * (part / (1 - part))
	}
	return least * (math.Log((1-float64(part*ratio))/(1-part)) / (1 - ratio))
}

// optional is a number from 0 to hi that says of itself that there is nothing where it is left out.
func optional(t *take.Taker, key string, v *float64, hi float64) float64 {
	if v == nil {
		return 0
	}
	return t.Must(key, v, 0, hi)
}

func drop(t *take.Taker, key string, f *take.DropForm) *layoutfile.Drop {
	if f == nil {
		return nil
	}
	d := layoutfile.Drop(t.Drop(key+"/", f))
	return &d
}

func (r *reader) loopKind(t *take.Taker, f loopKindForm) LoopKind {
	k := LoopKind{From: r.from(t, f.From, true), Coolant: f.Coolant, Volume: t.Above("volume", f.Volume, mostAmount),
		Exponent: t.May("exponent", f.Exponent, loopExponent, 1, 2), Pumps: count(t, "pumps", f.Pumps, mostParts),
		InSeries: f.InSeries, Unit: drop(t, "unit", f.Unit), Common: drop(t, "common", f.Common),
		Passes: optional(t, "passes", f.Passes, mostAmount)}
	if f.Coolant != "water" && f.Coolant != "pg25" {
		t.Fail("coolant", "neither water nor pg25")
	}
	if p := f.Pump; p == nil {
		t.Fail("pump", "left out")
	} else {
		k.Pump = Pump{Head: t.Above("pump/head", p.Head, mostAmount), At: t.Above("pump/at", p.At, mostAmount),
			Watts: optional(t, "pump/watts", p.Watts, mostAmount)}
		k.Pump.Falls = optional(t, "pump/falls", p.Falls, k.Pump.Head)
	}
	if k.Unit == nil && k.Common == nil && k.Pump.Falls == 0 {
		t.Fail("unit", "one of unit, common and pump/falls has to hold back the flow")
	}
	switch c := f.Chillers; {
	case (c == nil) == (f.Exchanger == nil):
		t.Fail("exchanger", "it has either an exchanger or chillers")
	case c == nil:
		x := layoutfile.Exchanger(t.Coil("exchanger", f.Exchanger, mostAmount))
		k.Exchanger = &x
	default:
		k.Chillers = &Chillers{Number: count(t, "chillers/number", c.Number, mostParts),
			Watts: t.Above("chillers/watts", c.Watts, mostAmount), COP: t.Above("chillers/cop", c.COP, 100),
			Restart: t.Must("chillers/restart", c.Restart, 0, mostSeconds),
			Ramp:    t.May("chillers/ramp", c.Ramp, chillerRamp, 0, mostSeconds)}
	}
	return k
}

func (r *reader) upsKind(t *take.Taker, f upsForm) UPSKind {
	k := UPSKind{From: r.from(t, f.From, true), Rated: t.Above("rated", f.Rated, mostAmount),
		Efficiency: efficiency(t, "efficiency", f.Efficiency, false), Transfer: optional(t, "transfer", f.Transfer, 60),
		Limits: limits(t, "limits", f.Limits), BatteryLimits: limits(t, "batteryLimits", f.BatteryLimits)}
	k.Runtimes = pairs(t, "runtimes", f.Runtimes, 1, func(_ int, p, _ [2]float64) bool {
		return p[0] > 0 && p[0] <= mostAmount && p[1] >= 1 && p[1] <= mostAmount
	}, "not a load above 0 and 1 second or more")
	switch {
	case len(f.Runtimes) == 1:
		k.Exponent = t.May("exponent", f.Exponent, battery, 1, 2)
	case f.Exponent != nil:
		t.Fail("exponent", "it is for a battery with one runtime")
	}
	c := f.Charge
	if c == nil {
		c = &chargeForm{}
	}
	k.Charge = Charge{Watts: t.Above("charge/watts", c.Watts, mostAmount), Seconds: chargeSeconds,
		Knee: t.May("charge/knee", c.Knee, chargeKnee, 0, 1)}
	if c.Seconds == nil {
		t.Fill("charge/seconds", chargeSeconds)
	} else {
		k.Charge.Seconds = t.Above("charge/seconds", c.Seconds, mostAmount)
	}
	if k.Charge.Knee == 0 {
		t.Fail("charge/knee", "not above 0")
	}
	return k
}

func (r *reader) cappingKind(t *take.Taker, f cappingKindForm) CappingKind {
	k := CappingKind{From: r.from(t, f.From, true), Cut: t.May("cut", f.Cut, cut, 0, 10),
		Target: t.May("target", f.Target, target, 0, 10), Release: t.May("release", f.Release, release, 0, 10),
		Window: t.May("window", f.Window, window, 0.1, 3600), Delay: t.Must("delay", f.Delay, 0, mostSeconds),
		Hold: t.May("hold", f.Hold, hold, 0, mostSeconds), Raise: t.May("raise", f.Raise, raise, 0, 10)}
	if !(0 < k.Release && k.Release < k.Target && k.Target < k.Cut) {
		t.Fail("target", "release is above 0, below target, which is below cut")
	}
	if !(k.Raise > 0 && k.Raise < k.Cut-k.Release) {
		t.Fail("raise", "not above 0 and below cut less release")
	}
	return k
}

func (r *reader) kinds(f *plantForm) (err error) {
	k, from := &r.p.Kinds, &f.Kinds
	if k.Breakers, err = kinds(r, "breakers", from.Breakers, r.breaker); err != nil {
		return err
	}
	if k.PDUs, err = kinds(r, "pdus", from.PDUs, r.pduKind); err != nil {
		return err
	}
	if k.AirHandlers, err = kinds(r, "airHandlers", from.AirHandlers, r.airHandlerKind); err != nil {
		return err
	}
	if k.Loops, err = kinds(r, "loops", from.Loops, r.loopKind); err != nil {
		return err
	}
	if k.UPS, err = kinds(r, "ups", from.UPS, r.upsKind); err != nil {
		return err
	}
	k.Capping, err = kinds(r, "capping", from.Capping, r.cappingKind)
	return err
}

// maxTold is the most bytes of a text by which a thing tells what it is.
const maxTold = 64

// told is a text of printable characters, or nothing.
func told(t *take.Taker, key, text string) string {
	if len(text) > maxTold || strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) {
		t.Fail(key, "not at most 64 bytes of printable characters")
	}
	return text
}

// cycle is the s that a power-cycled outlet stays off where its kind does not say, and mostCycle the most that it may say.
const cycle, mostCycle = 5, 3600

func (r *reader) manage(t *take.Taker, f *manageForm) *Manage {
	m := &Manage{Maker: told(t, "manage/maker", f.Maker), Model: told(t, "manage/model", f.Model),
		PartNumber: told(t, "manage/partNumber", f.PartNumber), Firmware: told(t, "manage/firmware", f.Firmware),
		OutletType: told(t, "manage/outletType", f.OutletType), Switched: f.Switched, SNMP: f.SNMP}
	switch {
	case f.Switched:
		m.CycleSeconds = t.May("manage/cycleSeconds", f.CycleSeconds, cycle, 0, mostCycle)
	case f.CycleSeconds != nil:
		t.Fail("manage/cycleSeconds", "only outlets that switch are power-cycled")
	}
	if f.SNMP != "" {
		keep(t, r.table(t.At+"/manage/snmp", f.SNMP))
	}
	return m
}

// table takes the SNMP table of a name into the plant.
func (r *reader) table(at, name string) error {
	if r.p.SNMP[name] != nil {
		return nil
	}
	find := r.p.lookup.SNMP
	if find == nil || !naming.Valid(name) {
		return r.Refuse(at, "no table of that name")
	}
	table, err := find(name)
	switch {
	case errors.Is(err, layoutfile.ErrAbsent):
		return r.Refuse(at, "no table of that name")
	case err != nil:
		return err
	}
	if r.p.SNMP == nil {
		r.p.SNMP = map[string]*snmpfile.Table{}
	}
	r.p.SNMP[name] = table
	return nil
}
