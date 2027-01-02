// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/take"
)

const (
	dewPoint   = 10
	share      = 0.5
	mostUnits  = 100
	coldest    = -100.0
	hottest    = 1000.0
	mostLength = 1e6
)

func water(t *take.Taker, f *waterForm) *Water {
	if f == nil {
		return nil
	}
	return &Water{Temperature: t.Must("water/temperature", f.Temperature, coldest, hottest),
		Flow: t.Must("water/flow", f.Flow, 0, mostAmount)}
}

func (r *reader) loop(t *take.Taker, f loopForm, p pair) Loop {
	k, ok := r.p.Kinds.Loops[f.Kind]
	if !ok {
		t.Fail("kind", "no kind of loop")
		return Loop{}
	}
	out := Loop{Kind: f.Kind, Water: water(t, f.Water), Loop: p.of("loop", f.Loop), Hold: "speed", Running: k.Pumps,
		Set: t.May("set", f.Set, 0, coldest, hottest)}
	switch {
	case k.Chillers != nil && (out.Loop != "" || out.Water != nil):
		t.Fail("loop", "its chillers cool it, and so neither water nor a loop")
	case out.Loop != "" && out.Water != nil:
		t.Fail("loop", "it has either a loop that cools it or water")
	case k.Chillers == nil && out.Loop == "" && out.Water == nil:
		t.Fail("water", "nothing cools it: it has water, a loop or chillers in its kind")
	case out.Loop != "" && k.Passes == 0:
		t.Fail("loop", "its kind has to say what it passes, as another loop cools it")
	}
	most := mostAmount
	switch f.Hold {
	case "", "speed":
		most = 1
	case "pressure", "flow":
		out.Hold = f.Hold
		if f.Held == nil {
			t.Fail("held", "how much the pumps hold")
		}
	default:
		t.Fail("hold", "none of speed, pressure and flow")
	}
	out.Held = t.May("held", f.Held, 1, 0, most)
	if f.Running != nil {
		if out.Running = *f.Running; out.Running < 0 || out.Running > k.Pumps {
			t.Fail("running", "no more pumps run than there are")
		}
	}
	chillers := 0
	if k.Chillers != nil {
		chillers = k.Chillers.Number
	}
	var err error
	out.Feeds, err = r.onFeeds(t.At+"/feeds", f.Feeds, k.Pumps)
	keep(t, err)
	out.ChillerFeeds, err = r.onFeeds(t.At+"/chillerFeeds", f.ChillerFeeds, chillers)
	keep(t, err)
	return out
}

func (r *reader) loops(f *plantForm) (err error) {
	if r.p.Loops, err = entries(r, "loops", f.Loops, r.loop); err != nil {
		return err
	}
	return r.cooling()
}

// cooling refuses a loop that is cooled by none that there is, or by itself by way of others.
func (r *reader) cooling() error {
	by := map[string][]string{}
	for _, name := range slices.Sorted(maps.Keys(r.p.Loops)) {
		l := r.p.Loops[name]
		if _, ok := r.p.Loops[l.Loop]; l.Loop != "" && !ok {
			return r.Refuse(take.Under("/loops", name)+"/loop", "no loop")
		}
		by[name] = []string{l.Loop}
	}
	if name := circle(by); name != "" {
		return r.Refuse(take.Under("/loops", name), "it ends up cooling itself")
	}
	return nil
}

// coilOn refuses a loop that is not there, and what would hang on one without saying what it passes.
func (r *reader) coilOn(t *take.Taker, loop string, w *Water, passes float64) {
	_, ok := r.p.Loops[loop]
	switch {
	case (loop == "") == (w == nil):
		t.Fail("loop", "it has either a loop or water")
	case loop != "" && !ok:
		t.Fail("loop", "no loop")
	case loop != "" && passes == 0:
		t.Fail("loop", "its kind has to say what it passes, as it hangs on a loop")
	}
}

func (r *reader) airHandler(t *take.Taker, f airHandlerForm, p pair) AirHandler {
	k, ok := r.p.Kinds.AirHandlers[f.Kind]
	if !ok {
		t.Fail("kind", "no kind of air handler")
	}
	out := AirHandler{Kind: f.Kind, Set: t.May("set", f.Set, 0, coldest, hottest), Speed: t.May("speed", f.Speed, 1, 0, 1),
		Feed: p.of("feed", f.Feed), Loop: p.of("loop", f.Loop), Water: water(t, f.Water)}
	r.coilOn(t, out.Loop, out.Water, k.Passes)
	keep(t, r.ref(t.At+"/feed", out.Feed, source))
	return out
}

func (r *reader) halls(f *plantForm) error {
	r.p.Halls = map[string]Hall{}
	return take.Each(r.Names, "/halls", f.Halls, naming.Valid, func(at string, names []string, f hallForm) error {
		for i, name := range names {
			t := r.taker(at)
			p := pair{r, t, i, len(names)}
			h := Hall{Layout: p.of("layout", f.Layout),
				DewPoint: t.May("dewPoint", f.DewPoint, dewPoint, coldest, 100)}
			if h.Layout == "" {
				h.Layout = name
			}
			if t.Err != nil {
				return t.Err
			}
			var err error
			if h.Room, err = r.layout(at, h.Layout); err != nil {
				return err
			}
			t.At = take.Under("/halls", name)
			// Its air handlers have to hold some pressure over a plenum.
			if air := h.Room.Physics; air.Floor != nil || air.Ceiling != nil {
				h.Push = t.Above("push", f.Push, mostAmount)
			} else {
				h.Push = t.May("push", f.Push, 0, 0, mostAmount)
			}
			for _, a := range h.Room.Physics.Aisles {
				r.aisles[name+"/"+a.Name] = true
			}
			if err := r.done(t); err != nil {
				return err
			}
			units, err := entries(r, "halls/"+name+"/airHandlers", f.AirHandlers, r.airHandler)
			if err != nil {
				return err
			}
			h.AirHandlers = units
			r.p.Halls[name] = h
		}
		return nil
	})
}

// layout is the hall of the roost that one of the plant is laid out as, which has to say its air.
func (r *reader) layout(at, name string) (*layoutfile.Hall, error) {
	if !naming.Valid(name) {
		return nil, r.Refuse(at+"/layout", "no name of a hall")
	}
	if h := r.rooms[name]; h != nil {
		return h, nil
	}
	h, err := r.hall(name)
	switch {
	case errors.Is(err, layoutfile.ErrAbsent):
		return nil, r.Refuse(at, "a hall that the roost does not have")
	case err != nil:
		return nil, err
	case h.Physics == nil:
		return nil, r.Refuse(at, "the hall says nothing of its air")
	}
	r.rooms[name] = h
	return h, nil
}

// devices is the names that a list of racks, devices or parts of devices stands for.
func (r *reader) devices(at string, texts []string) ([]string, error) {
	all, err := r.List(at, texts)
	for _, name := range all {
		parts := strings.Split(name, "/")
		if len(parts) > 3 || slices.ContainsFunc(parts, func(s string) bool { return !naming.Valid(s) }) {
			return nil, r.Refuse(at, "no name of a rack, a device or a part")
		}
	}
	return all, err
}

func (r *reader) capping(t *take.Taker, f cappingForm, p pair) Capping {
	out := Capping{Kind: f.Kind, Feed: p.of("feed", f.Feed), Floor: f.Floor, Most: f.Most}
	out.From = r.from(t, f.From, f.Limit != nil || f.Floor != nil || f.Most != nil)
	if _, ok := r.p.Kinds.Capping[f.Kind]; !ok {
		t.Fail("kind", "no kind of capping")
	}
	if err := r.ref(t.At+"/feed", out.Feed, held); err != nil {
		keep(t, err)
		return out
	}
	switch {
	case f.Limit != nil:
		out.Limit = t.Above("limit", f.Limit, mostAmount)
	case out.Feed != "":
		out.Limit = r.rating(out.Feed)
	}
	if out.Limit == 0 {
		t.Fail("limit", "only that of a feed with a breaker may be left out")
	}
	if f.Floor != nil {
		t.Must("floor", f.Floor, 0, mostAmount)
	}
	if f.Most != nil {
		t.Above("most", f.Most, mostAmount)
	}
	if f.Floor != nil && f.Most != nil && *f.Floor >= *f.Most {
		t.Fail("floor", "not below most")
	}
	if out.Feed == "" && len(f.Of) == 0 {
		t.Fail("of", "it has no device")
	}
	var err error
	out.Of, err = r.devices(t.At+"/of", f.Of)
	keep(t, err)
	return out
}

func (r *reader) cappings(f *plantForm) (err error) {
	r.p.Capping, err = entries(r, "capping", f.Capping, r.capping)
	return err
}

func (r *reader) job(t *take.Taker, f jobForm, _ pair) Job {
	out := Job{From: r.from(t, f.From, true), High: t.Above("high", f.High, mostAmount),
		Period: t.Must("period", f.Period, 0.001, 86400), Share: t.May("share", f.Share, share, 0.01, 0.99)}
	out.Low = t.Must("low", f.Low, 0, mostAmount)
	if out.Low >= out.High {
		t.Fail("low", "not below high")
	}
	var err error
	out.Of, err = r.devices(t.At+"/of", f.Of)
	keep(t, err)
	if len(out.Of) == 0 {
		t.Fail("of", "it runs on no device")
	}
	return out
}

func (r *reader) jobs(f *plantForm) (err error) {
	r.p.Jobs, err = entries(r, "jobs", f.Jobs, r.job)
	return err
}

// temperature is what a probe reads where it does not say.
const temperature = "temperature"

// For each thing that a probe reads, the kinds of place where it does, and the sides that it may name there, "" where it may
// name none. Pressures are against the open room, and of whole aisles and plenums.
var sides = map[string]map[string][]string{
	temperature: {
		"rack":       {layoutfile.Front, layoutfile.Rear, layoutfile.DoorName},
		"hall":       {"", "floor", "ceiling"},
		"aisle":      {""},
		"device":     {"inlet", "outlet"},
		"airHandler": {"supply", "return"},
		"loop":       {"supply", "return", "cooled"},
	},
	"pressure": {"rack": {""}, "hall": {"floor", "ceiling"}, "aisle": {""}},
	"flow":     {"aisle": {""}, "device": {""}, "airHandler": {""}},
}

// lacks says whether a side of a hall is a space that it does not have.
func lacks(air *layoutfile.HallPhysics, side string) bool {
	return side == "floor" && air.Floor == nil || side == "ceiling" && air.Ceiling == nil
}

// inHall refuses what is not named as hall/name, of a hall of the plant.
func (r *reader) inHall(name string, has func(Hall, string) bool) bool {
	hall, rest, ok := strings.Cut(name, "/")
	h, known := r.p.Halls[hall]
	return ok && known && has(h, rest)
}

func (r *reader) probe(t *take.Taker, f probeForm, p pair) Probe {
	out := Probe{Rack: p.of("rack", f.Rack), Hall: p.of("hall", f.Hall), Loop: p.of("loop", f.Loop), Side: f.Side,
		Aisle: p.of("aisle", f.Aisle), AirHandler: p.of("airHandler", f.AirHandler), Device: p.of("device", f.Device),
		Feed: p.of("feed", f.Feed), Reads: cmp.Or(f.Reads, temperature),
		Lag: optional(t, "lag", f.Lag, mostSeconds)}
	if f.Error != nil {
		out.Error = t.Must("error", f.Error, -100, 100)
	}
	places := map[string]string{"rack": out.Rack, "hall": out.Hall, "aisle": out.Aisle, "airHandler": out.AirHandler,
		"loop": out.Loop, "device": out.Device}
	maps.DeleteFunc(places, func(_, name string) bool { return name == "" })
	if len(places) != 1 {
		t.Fail("rack", "it is at one of rack, hall, aisle, airHandler, loop and device")
		return out
	}
	at, known := sides[out.Reads]
	if !known {
		t.Fail("reads", "neither temperature, pressure nor flow")
		return out
	}
	byHeight := out.Reads == temperature
	for kind, name := range places {
		switch {
		case at[kind] == nil:
			t.Fail("reads", fmt.Sprintf("no %s is read at a %s", out.Reads, kind))
		case !slices.Contains(at[kind], out.Side) && byHeight:
			t.Fail("side", fmt.Sprintf("no side of a probe at its %s", kind))
		case !slices.Contains(at[kind], out.Side):
			t.Fail("side", fmt.Sprintf("no place at its %s where a %s is read", kind, out.Reads))
		}
		ok := true
		switch kind {
		case "rack":
			ok = naming.Valid(name)
		case "hall":
			h, known := r.p.Halls[name]
			ok = known
			if known && lacks(h.Room.Physics, out.Side) {
				t.Fail("side", "the hall has no such space")
			}
		case "aisle":
			ok = r.aisles[name]
		case "airHandler":
			ok = r.inHall(name, func(h Hall, unit string) bool { _, ok := h.AirHandlers[unit]; return ok })
		case "loop":
			_, ok = r.p.Loops[name]
		case "device":
			parts := strings.Split(name, "/")
			ok = len(parts) <= 2 && !slices.ContainsFunc(parts, func(s string) bool { return !naming.Valid(s) })
		}
		if !ok {
			t.Fail(kind, "not there")
		}
		if !byHeight && (f.Unit != nil || f.Offset != nil) {
			t.Fail("unit", "a pressure and a flow are of a whole place, with no unit or offset")
		}
		if f.Unit != nil && kind != "rack" && kind != "aisle" && (kind != "hall" || out.Side != "") {
			t.Fail("unit", "unit is for a probe at a rack, or at an aisle or a hall with no side")
		}
		if f.Offset != nil && kind != "rack" {
			t.Fail("offset", "offset is for a probe at a rack")
		}
	}
	if f.Unit != nil {
		out.Unit = count(t, "unit", *f.Unit, mostUnits)
	}
	if f.Offset != nil {
		if len(f.Offset) != 3 || f.Unit == nil {
			t.Fail("offset", "not 3 numbers from a unit")
		} else {
			for i, v := range f.Offset {
				out.Offset[i] = t.Must(fmt.Sprintf("offset/%d", i), &v, -mostLength, mostLength)
			}
		}
	}
	keep(t, r.ref(t.At+"/feed", out.Feed, probed))
	return out
}

func (r *reader) probes(f *plantForm) (err error) {
	r.p.Probes, err = entries(r, "probes", f.Probes, r.probe)
	return err
}
