// SPDX-License-Identifier: BSD-3-Clause

package physics

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/internal/fault"
)

func (r *resolver) coolant() error {
	r.d.Coolant = make([]Coolant, 0, len(r.b.Coolant))
	for _, name := range slices.Sorted(maps.Keys(r.b.Coolant)) {
		f, at := r.b.Coolant[name], "/coolant/"+fault.Key(name)
		n := r.numbersOf(at, f.Stream.From)
		c := Coolant{Passes: n.may("passes", f.Passes, 0, 0, most) * litresPerMinute}
		c.Capacity = n.must("capacity", f.Capacity, 1, most)
		c.Full = n.must("full", f.Stream.Full, 0, most) * litresPerMinute
		if n.err == nil && !(c.Full*c.Capacity >= 1) {
			n.refuse("full", "too little to take up 1 W/K")
		}
		if err := r.stream(n, &c.Stream, name, true, &f.Stream, 0); err != nil {
			return err
		}
		if f.Inlet == "" && !r.d.Silent {
			return refuse(at+"/inlet", "left out, so that nothing says how warm the coolant comes")
		}
		if f.Flow == "" && !c.moved() && !r.d.Silent {
			return refuse(at+"/flow", "left out of a circuit with no mover, so that nothing ever passes")
		}
		var errs [4]error
		c.Inlet, errs[0] = r.signal(at+"/inlet", "", f.Inlet, degrees)
		c.Flow, errs[1] = r.input(at+"/flow", f.Flow, "")
		c.Open, errs[2] = r.signal(at+"/open", "", f.Open, "")
		r.partOfOne(at+"/open", c.Open)
		c.Tells, errs[3] = r.tells(at, "", f.Stream.Tells, CoolantWords)
		if err := cmp.Or(errs[:]...); err != nil {
			return err
		}
		r.d.Coolant = append(r.d.Coolant, c)
	}
	return nil
}

// moved says whether a mover is in the stream.
func (s *Stream) moved() bool {
	return slices.ContainsFunc(s.Stages, func(t Stage) bool { return len(t.Movers) > 0 })
}

func (r *resolver) air() error {
	f := r.b.Air
	switch {
	case f != nil:
	case r.d.Silent:
		f = &airForm{}
	default:
		return refuse("/air", "left out, so that nothing says how warm the air is")
	}
	n := r.numbersOf("/air", "")
	a := &r.d.Air
	a.Line = n.may("line", f.Line, airLine, 0, 0.95)
	moved, full := false, 0.0
	for _, name := range slices.Sorted(maps.Keys(f.Streams)) {
		form, at := f.Streams[name], "/air/streams/"+fault.Key(name)
		n := r.numbersOf(at, form.From)
		s := Stream{Full: n.must("full", form.Full, leastAir, mostAir) * perMinute}
		if err := r.stream(n, &s, name, false, &form, airExponent); err != nil {
			return err
		}
		var err error
		if s.Tells, err = r.tells(at, "", form.Tells, AirWords); err != nil {
			return err
		}
		moved, full = moved || s.moved(), full+s.Full
		a.Streams = append(a.Streams, s)
	}
	r.face(n, f, full)
	a.InletLimit = r.limit(n, "inletLimit", f.InletLimit)
	a.Source = n.Source
	switch {
	case n.err != nil:
		return n.err
	case f.Inlet == "" && !r.d.Silent:
		return refuse("/air/inlet", "left out, so that nothing says how warm the air comes")
	case len(f.Streams) > 0 && f.Flow == "" && !moved && !r.d.Silent:
		return refuse("/air/flow", "left out where no stream has a mover, so that nothing ever passes")
	}
	var errs [3]error
	a.Inlet, errs[0] = r.signal("/air/inlet", "", f.Inlet, degrees)
	a.Sensor, errs[1] = r.input("/air/sensor", f.Sensor, degrees)
	a.Flow, errs[2] = r.input("/air/flow", f.Flow, "")
	return cmp.Or(errs[:]...)
}

// face is what a room needs, where the file has it. The whole passage lets pass what all streams do together.
func (r *resolver) face(n *numbers, f *airForm, full float64) {
	if f.Stops == nil {
		if f.Intake != nil || f.Misreads != nil {
			n.refuse("stops", "left out, beside what is of no use without it")
		}
		return
	}
	total := Passage{Full: full, Stops: n.must("stops", f.Stops, leastStores, most), Line: r.d.Air.Line}
	if full == 0 {
		n.refuse("stops", "a pressure against no stream")
	}
	face := Face{Total: total, Intake: total, Misreads: n.may("misreads", f.Misreads, 0, 0, 1)}
	if f.Intake != nil {
		face.Intake.Full = n.must("intake/full", f.Intake.Full, leastAir, mostAir) * perMinute
		face.Intake.Stops = n.must("intake/stops", f.Intake.Stops, leastStores, most)
	} else {
		n.fill("intake")
	}
	r.d.Air.Face = &face
}

// stream reads what air and a coolant have alike into s, where Full and Capacity are read already.
func (r *resolver) stream(n *numbers, s *Stream, name string, coolant bool, f *streamForm, exponent float64) error {
	s.Name = name
	s.Exponent = n.may("exponent", f.Exponent, exponent, 0, 1)
	s.Walls = n.may("walls", f.Walls, 0, 0, 1)
	s.Chassis = n.may("chassis", f.Chassis, 0, 0, 1)
	s.Hole = n.may("hole", f.Hole, 0, 0, most)
	mixes := n.may("mixes", f.Mixes, 0, 0, 1)
	s.Source = n.Source
	if n.err != nil {
		return n.err
	}
	past, err := r.past(n.at, name, coolant, f.Past)
	if err != nil {
		return err
	}
	in := standing{coolant, name}
	for i, names := range past {
		at := fmt.Sprintf("%s/past/%d", n.at, i)
		if f.Past == nil {
			at = n.at
		}
		t := Stage{Mixes: mixes}
		for _, thing := range names {
			if _, twice := r.stands[thing]; twice {
				return refuse(at, thing+" is in a stream already")
			}
			r.stands[thing] = in
			b, isBody := r.bodies[thing]
			switch m, isMover := r.movers[thing]; {
			case isMover:
				t.Movers = append(t.Movers, m.index)
			case !isBody:
				return refuse(at, "names what is no part, supply or mover of the block")
			case b.supply:
				t.Supplies = append(t.Supplies, Place{Index: b.index})
			default:
				t.Parts = append(t.Parts, Place{Index: b.index})
			}
		}
		if err := r.share(&t, at, names); err != nil {
			return err
		}
		s.Stages = append(s.Stages, t)
	}
	return r.lanes(s, past)
}

// past are the stages of a stream: what the block says, else those of the layout's stream of that name, its movers before all
// else.
func (r *resolver) past(at, name string, coolant bool, stated []layoutfile.Stage) ([][]string, error) {
	var out [][]string
	if stated != nil {
		for i, texts := range stated {
			var stage []string
			for _, text := range texts {
				names, err := r.names(fmt.Sprintf("%s/past/%d", at, i), text)
				if err != nil {
					return nil, err
				}
				stage = append(stage, names...)
			}
			out = append(out, stage)
		}
		return out, nil
	}
	for _, s := range r.ways(coolant) {
		if s.Name != name {
			continue
		}
		for _, stage := range append([][]string{s.Movers}, s.Past...) {
			var here []string
			for _, thing := range stage {
				_, isBody := r.bodies[thing]
				_, isMover := r.movers[thing]
				in, stands := r.stands[thing]
				switch {
				case !isBody && !isMover:
				case !coolant && stands && in.coolant: // its way to the air is ToAir
				default:
					here = append(here, thing)
				}
			}
			if len(here) > 0 {
				out = append(out, here)
			}
		}
	}
	if out == nil && r.alone {
		return nil, refuse(at+"/past", "left out, and a device has no layout to say it")
	}
	if out == nil {
		return nil, refuse(at+"/past", "left out, and layout.yaml has no stream of that name past something that the block knows")
	}
	return out, nil
}

// ways are the streams of the layout that the inside of a device has: one that is cooled within the machine is a loop.
func (r *resolver) ways(coolant bool) []layoutfile.Stream {
	if r.Layout == nil {
		return nil
	}
	ways := r.Layout.Air
	if coolant {
		ways = r.Layout.Liquid
	}
	return slices.DeleteFunc(slices.Clone(ways), func(s layoutfile.Stream) bool { return s.CooledBy != "" })
}

// share gives each place of a stage its part of the stream: what the file states, else as much as every other.
func (r *resolver) share(t *Stage, at string, names []string) error {
	sum, own, all := 0.0, 0, len(t.Parts)+len(t.Supplies)
	set := func(name string, share float64) {
		b := r.bodies[name]
		places := t.Parts
		if b.supply {
			places = t.Supplies
		}
		for i := range places {
			if places[i].Index == b.index {
				places[i].Share = share
			}
		}
	}
	for _, name := range names {
		b := r.bodies[name]
		if b == nil {
			continue
		}
		if b.form.Passes == nil {
			return refuse(b.at+"/passes", "left out, where "+name+" stands in a stream")
		}
		if b.form.Share == nil {
			set(name, 1/float64(all))
			n := numbers{Source: *b.Source}
			n.fill("share")
			*b.Source = n.Source
			continue
		}
		own++
		if v := *b.form.Share; !(v > 0 && v <= 1) {
			return refuse(b.at+"/share", "not above 0 and at most 1")
		}
		sum += *b.form.Share
		set(name, *b.form.Share)
	}
	switch {
	case own > 0 && own < all:
		return refuse(at, "a stage where some have a share and others none")
	case sum > 1+1e-9:
		return refuse(at, "a stage whose shares are more than the stream")
	}
	return nil
}

// lanes says which movers each place of a stream is behind: what the file states, else, where the stream has walls, those that
// the layout has before or after it as the stream goes.
func (r *resolver) lanes(s *Stream, past [][]string) error {
	boxes := map[string]layoutfile.Box{}
	if r.Layout != nil && s.Walls > 0 {
		for _, p := range r.Layout.Parts {
			if p.On == "" {
				boxes[p.Name] = p.Box
			}
		}
	}
	in, movers := standing{}, []string{}
	for _, stage := range past {
		for _, name := range stage {
			in = r.stands[name]
			if _, ok := r.movers[name]; ok {
				movers = append(movers, name)
			}
		}
	}
	for i := range s.Stages {
		for _, name := range past[i] {
			b := r.bodies[name]
			if b == nil {
				continue
			}
			var behind []int
			for j, text := range b.form.Behind {
				at := fmt.Sprintf("%s/behind/%d", b.at, j)
				names, err := r.names(at, text)
				if err != nil {
					return err
				}
				for _, mover := range names {
					m, ok := r.movers[mover]
					if !ok || r.stands[mover] != in {
						return refuse(at, "names what is no mover of the stream that "+name+" stands in")
					}
					if slices.Contains(behind, m.index) {
						return refuse(at, "a name twice")
					}
					behind = append(behind, m.index)
				}
			}
			if box, placed := boxes[name]; placed && b.form.Behind == nil {
				for _, mover := range movers {
					if other, placed := boxes[mover]; placed && box.Abreast(other) {
						behind = append(behind, r.movers[mover].index)
					}
				}
			}
			places := s.Stages[i].Parts
			if b.supply {
				places = s.Stages[i].Supplies
			}
			for j := range places {
				if places[j].Index == b.index {
					places[j].Behind = behind
				}
			}
		}
	}
	return nil
}

// loose holds the bodies that stand in no stream to have nothing that only one in a stream has, and all to hold what they leak.
func (r *resolver) loose() error {
	for _, name := range slices.Sorted(maps.Keys(r.bodies)) {
		b := r.bodies[name]
		if _, stands := r.stands[name]; !stands {
			if key := stated(keyed{"passes", b.form.Passes != nil}, keyed{"share", b.form.Share != nil},
				keyed{"behind", b.form.Behind != nil}); key != "" {
				return refuse(b.at+"/"+key, "stated, and "+name+" stands in no stream")
			}
		}
		// The way out through the stream is at most this wide, whatever passes.
		if b.leaks > 0 && b.Body != (Body{}) && !(b.leaks*(b.Within+1/(b.Passes+b.ToAir)) < leakageRunsAway) {
			return refuse(b.at+"/leaks", "so much more as it warms that nothing holds it")
		}
	}
	return nil
}
