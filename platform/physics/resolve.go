// SPDX-License-Identifier: BSD-3-Clause

package physics

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/encoding/numbered"
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/internal/fault"
)

// The bounds of a block: the names that its texts stand for in all, the largest amount of anything, and the least of what may not
// be 0, among them the least flow of air, which takes up 1 W/K.
const (
	maxNames         = 1 << 12
	most             = 1e9
	leastStores      = 1e-3 // J/K
	leastPasses      = 1e-6 // W/K
	leastAir         = 0.05 // m3/min
	mostAir          = 6e7  // m3/min
	mostWithin       = 1e3  // K/W
	leastDie         = 0.01 // J/K
	mostDie          = 1e6  // J/K
	mostDegrees      = 1e3  // C
	perMinute        = 1.0 / 60
	litresPerMinute  = 1.0 / 60_000
	leakageRunsAway  = 0.5 // of the heat that warms a part
	maxLoss, maxLoad = 1e3, 10
	// Of a supply: the times for always, the seconds that a mean of its load is over, those that it is off at least, and those
	// that it may go on without its feed.
	always                          = -1
	leastMean, mostMean, leastRetry = 0.01, 86400, 0.1
	mostHoldUp                      = 60
)

func refuse(at, why string) error { return &fault.Error{Kind: ErrInvalid, At: at, Why: why} }

func unknown(at, why string) error { return &fault.Error{Kind: ErrReference, At: at, Why: why} }

// Resolve returns what b comes to on the machine m. An error is a *fault.Error with the place below the block.
func (b *Block) Resolve(m Machine) (*Device, error) { return b.resolve(m, false) }

// resolve is Resolve, and with alone that of a device, which is held to nothing but itself.
func (b *Block) resolve(m Machine, alone bool) (*Device, error) {
	r := &resolver{Machine: m, b: b, alone: alone, d: &Device{From: b.From, After: b.After, Silent: b.signal() == ""},
		left: maxNames, bodies: map[string]*body{}, movers: map[string]mover{}, stands: map[string]standing{},
		told: map[string]bool{}, cords: map[string]int{}}
	if alone && !r.d.Silent {
		return nil, refuse(b.signal(), "a signal, which a device has none of")
	}
	steps := []func() error{r.head, r.parts, r.supplies, r.moved, r.coolant, r.air, r.loose, r.curves, r.feeds, r.held}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	r.invented()
	return r.d, nil
}

type resolver struct {
	Machine
	b      *Block
	d      *Device
	left   int                 // of the names
	bodies map[string]*body    // the parts and the supplies
	movers map[string]mover    // those that the block has
	stands map[string]standing // where bodies and movers are in a stream
	told   map[string]bool     // the signals that are told something
	alone  bool                // a device, and not the block of a hardware file
	cords  map[string]int      // of the supplies of a device
}

// body is what the block says of a part or a supply as something that stands in a stream.
type body struct {
	at     string // its place in the file
	index  int
	supply bool
	form   bodyForm
	Body
	*Source
	leaks float64
}

// mover is where one is in the file and in the device.
type mover struct {
	at    string
	index int
}

// standing is the stream that something is in.
type standing struct {
	coolant bool
	stream  string
}

func (r *resolver) head() error {
	switch {
	case !slices.Contains(layoutfile.FromWords, r.b.From):
		return refuse("/from", layoutfile.NoFrom)
	case len(r.b.After) > 1<<10:
		return refuse("/after", "over 1024 bytes")
	case len(r.b.Parts) == 0:
		return refuse("/parts", "no part, and so nothing that draws power")
	}
	var err error
	r.d.Tells, err = r.tells("", "", r.b.Tells, DeviceWords)
	return err
}

// names are those that text stands for.
func (r *resolver) names(at, text string) ([]string, error) {
	out := []string{text}
	if numbered.Ranged(text) {
		var err error
		if out, err = numbered.Expand(text, r.left); err != nil {
			return nil, refuse(at, err.Error())
		}
	}
	if r.left -= len(out); r.left < 0 {
		return nil, refuse(at, numbered.ErrMany.Error())
	}
	return out, nil
}

// entry is what a key of a mapping says of one name.
type entry[T any] struct {
	name, at string
	form     T
	nth, of  int // which of the names of its key it is, and how many those are
}

// entries are those of the mapping m under key, by name. Nothing may be a part, a mover and a supply at once.
func entries[T any](r *resolver, key string, m map[string]T) ([]entry[T], error) {
	var out []entry[T]
	for _, text := range slices.Sorted(maps.Keys(m)) {
		at := "/" + key + "/" + fault.Key(text)
		names, err := r.names(at, text)
		if err != nil {
			return nil, err
		}
		for i, name := range names {
			switch {
			case r.Part(name):
			case r.alone:
				return nil, refuse(at, "not a name")
			default:
				return nil, unknown(at, "no component of the hardware")
			}
			out = append(out, entry[T]{name, at, m[text], i, len(names)})
		}
	}
	slices.SortStableFunc(out, func(a, b entry[T]) int { return strings.Compare(a.name, b.name) })
	for i, e := range out {
		_, isBody := r.bodies[e.name]
		if i > 0 && out[i-1].name == e.name || isBody {
			return nil, refuse(e.at, e.name+" is there already")
		}
	}
	return out, nil
}

// signal is the id of the one that text names, for something at at that a signal without a dot is of. The device reads it, as one
// of kind where that is not "".
func (r *resolver) signal(at, owner, text, kind string) (string, error) {
	if text == "" {
		return "", nil
	}
	id, s, err := r.known(at, owner, text)
	if err != nil {
		return "", err
	}
	if !s.Value {
		return "", refuse(at, "a count or a number in exponent form, which cannot be read here")
	}
	r.shows(at, s, kind)
	return id, nil
}

// input is the id of the input that text names.
func (r *resolver) input(at, text, kind string) (string, error) {
	if text == "" {
		return "", nil
	}
	id, s, err := r.known(at, "", text)
	if err == nil && !s.Input {
		err = refuse(at, "a signal that is no input, so that nobody can tell it")
	}
	if err != nil {
		return "", err
	}
	r.shows(at, s, kind)
	return id, nil
}

func (r *resolver) known(at, owner, text string) (string, Signal, error) {
	if owner != "" && !strings.Contains(text, ".") {
		text = owner + "." + text
	}
	s, ok := r.Signal(text)
	if !ok {
		return "", s, unknown(at, "a name of no signal")
	}
	return text, s, nil
}

// shows tells of a signal that the file has as one of another kind.
func (r *resolver) shows(at string, s Signal, kind string) {
	if kind != "" && s.Kind != "" && s.Kind != kind {
		r.notice(at + ": takes the signal as of the kind " + kind + ", and it is " + s.Kind)
	}
}

// notice tells of something once, of however many names a text stands for.
func (r *resolver) notice(says string) {
	if !slices.Contains(r.d.Notices, says) {
		r.d.Notices = append(r.d.Notices, says)
	}
}

// partOfOne tells of the signal id, read at at, where it can be no such number.
func (r *resolver) partOfOne(at, id string) {
	if s, ok := r.Signal(id); ok && (s.Least < 0 || s.Most > 1) {
		r.notice(at + ": can be outside of 0 to 1, to which a program holds it")
	}
}

// The kinds of a signal that a word is told to, or that is read; a word not here has none.
const (
	degrees, watts, turns = "temperature", "power", "rotation"
)

var kinds = map[string]string{Temperature: degrees, Inlet: degrees, Outlet: degrees, Power: watts, Draw: watts, Given: watts,
	Heat: watts, Exhaust: watts, Shed: watts, Rotation: turns}

// tells are the signals that are told something, by word, of what is at at.
func (r *resolver) tells(at, owner string, m map[string]string, words []string) (map[string]string, error) {
	out := make(map[string]string, len(m))
	for _, word := range slices.Sorted(maps.Keys(m)) {
		at := at + "/tells/" + fault.Key(word)
		if !slices.Contains(words, word) {
			return nil, refuse(at, "none of "+strings.Join(words, ", "))
		}
		id, s, err := r.known(at, owner, m[word])
		switch {
		case err != nil:
			return nil, err
		case s.Input:
			return nil, refuse(at, "an input, which is told from outside of the machine")
		case !s.Number:
			return nil, refuse(at, "a signal whose from is no plain number, which is what it reads until it is told")
		case r.told[id]:
			return nil, refuse(at, "a signal that is told something already")
		}
		r.shows(at, s, kinds[word])
		r.told[id], out[word] = true, id
	}
	return out, nil
}

// keyed is a key, and whether the file has it.
type keyed struct {
	key   string
	given bool
}

// stated is the first of the keys that the file has, "" for none.
func stated(keys ...keyed) string {
	for _, k := range keys {
		if k.given {
			return k.key
		}
	}
	return ""
}

// limit is a temperature above which a run says so, which a hardware file states in its limits and a device beside the thing.
func (r *resolver) limit(n *numbers, key string, v *float64) *float64 {
	if v == nil {
		return nil
	}
	if !r.alone && !r.d.Silent {
		n.refuse(key, "a limit, which has its place in limits")
	}
	return new(n.must(key, v, -mostDegrees, mostDegrees))
}

func (r *resolver) region(at, id string) error {
	if id != "" && !r.Region(id) {
		return unknown(at+"/while", "a region that is the power of nothing the model holds")
	}
	return nil
}

func (r *resolver) parts() error {
	all, err := entries(r, "parts", r.b.Parts)
	if err != nil {
		return err
	}
	r.d.Parts = make([]Part, len(all))
	for i, e := range all {
		if err := r.part(&r.d.Parts[i], i, e); err != nil {
			return err
		}
	}
	return nil
}

func (r *resolver) part(p *Part, index int, e entry[partForm]) error {
	f, n := &e.form, r.numbersOf(e.at, e.form.From)
	*p = Part{Name: e.name, While: f.While, Busy: 1, ClockExponent: clockExponent}
	if f.Draw != "" {
		if key := stated(keyed{"idle", f.Idle != nil}, keyed{"busy", f.Busy != nil}, keyed{"ready", f.Ready != nil},
			keyed{"lowest", f.Lowest != nil}, keyed{"clockExponent", f.ClockExponent != nil}, keyed{"load", f.Load != ""},
			keyed{"job", f.Job != ""}); key != "" {
			return refuse(e.at+"/draw", "beside "+key+", where a signal has all that the part draws")
		}
	} else {
		p.Idle = n.may("idle", f.Idle, 0, 0, most)
		p.Busy = n.may("busy", f.Busy, p.Idle, 0, most)
		p.Lowest = n.may("lowest", f.Lowest, 0, 0, most)
		p.ClockExponent = n.may("clockExponent", f.ClockExponent, clockExponent, 1, 3)
		if f.Ready != nil {
			p.Ready = n.must("ready", f.Ready, 0, most)
		}
		switch {
		case p.Busy < p.Idle:
			n.refuse("busy", "below idle")
		case !r.d.Silent && (f.Busy != nil) != (f.Load != ""):
			n.refuse("load", "a load without busy, or busy without a load to reach it")
		case (f.Ready != nil) != (f.Job != ""):
			n.refuse("job", "a job without ready, or ready without a job that says when")
		case f.Ready != nil && (p.Ready < p.Idle || p.Ready > p.Busy):
			n.refuse("ready", "not from idle to busy")
		case p.Lowest > p.Busy:
			n.refuse("lowest", "above busy")
		}
	}
	p.Leaks = n.may("leaks", f.Leaks, 0, 0, most)
	if f.Leaks != nil {
		p.LeaksFrom = n.must("leaksFrom", f.LeaksFrom, -mostDegrees, mostDegrees)
	} else if f.LeaksFrom != nil {
		n.refuse("leaksFrom", "with no leaks")
	}
	p.Body = n.body(&f.Body)
	if f.Die != nil {
		switch {
		case f.Body.Stores == nil:
			n.refuse("die", "with no stores")
		case !(p.Body.Within > 0):
			n.refuse("die", "with no within above 0")
		}
		p.Die = n.must("die", f.Die, leastDie, mostDie)
	}
	p.Limit = r.limit(n, "limit", f.Limit)
	if f.Foul != "" && f.Body.Within == nil && f.Body.Passes == nil {
		n.refuse("foul", "with neither within nor passes, which are what it makes worse")
	}
	p.Source = n.Source
	r.bodies[e.name] = &body{at: e.at, index: index, form: f.Body, Body: p.Body, Source: &p.Source, leaks: p.Leaks}
	var errs [7]error
	p.Load, errs[0] = r.signal(e.at+"/load", e.name, f.Load, "")
	r.partOfOne(e.at+"/load", p.Load)
	if f.Draw != "" {
		p.Load, errs[1] = r.signal(e.at+"/draw", e.name, f.Draw, watts)
	}
	p.Cap, errs[2] = r.signal(e.at+"/cap", e.name, f.Cap, watts)
	if s, ok := r.Signal(p.Cap); ok && s.Least < p.Idle {
		r.notice(e.at + "/cap: can be below idle, which no cap takes a part to")
	}
	p.Job, errs[3] = r.signal(e.at+"/job", e.name, f.Job, "")
	errs[4] = r.region(e.at, f.While)
	p.Tells, errs[5] = r.tells(e.at, e.name, f.Tells, PartWords)
	p.Foul, errs[6] = r.signal(e.at+"/foul", e.name, f.Foul, "")
	return cmp.Or(n.err, cmp.Or(errs[:]...))
}

func (r *resolver) supplies() error {
	all, err := entries(r, "supplies", r.b.Supplies)
	if err != nil {
		return err
	}
	r.d.Supplies = make([]Supply, len(all))
	for i, e := range all {
		s, f, n := &r.d.Supplies[i], &e.form, r.numbersOf(e.at, e.form.From)
		*s = Supply{Name: e.name, Rated: n.must("rated", f.Rated, leastStores, most), Body: n.body(&f.Body)}
		if (f.Loss != nil) == (f.Efficiency != nil) {
			n.refuse("loss", "has to be there, or efficiency, and not both")
		}
		if f.Loss != nil {
			s.Loss = n.loss(f.Loss)
		} else {
			s.Efficiency = n.efficiency(f.Efficiency)
		}
		n.protection(s, f)
		switch {
		case !r.alone && f.Cord != nil:
			n.refuse("cord", "a cord, which power.graph says")
		case f.Cord != nil:
			r.cords[e.name] = int(n.must("cord", new(float64(*f.Cord)), 1, float64(len(all))))
		default:
			r.cords[e.name] = 1
		}
		s.Source = n.Source
		r.bodies[e.name] = &body{at: e.at, index: i, supply: true, form: f.Body, Body: s.Body, Source: &s.Source}
		s.Tells, err = r.tells(e.at, e.name, f.Tells, SupplyWords)
		if err := cmp.Or(n.err, err); err != nil {
			return err
		}
	}
	return nil
}

func (r *resolver) moved() error {
	all, err := entries(r, "movers", r.b.Movers)
	if err != nil {
		return err
	}
	r.d.Movers = make([]Mover, len(all))
	supplies := map[string][]string{} // by the place of a key, those that its in stands for
	for i, e := range all {
		m, f, n := &r.d.Movers[i], &e.form, r.numbersOf(e.at, e.form.From)
		*m = Mover{Name: e.name, Still: n.may("still", f.Still, 0, 0, most), Turning: n.must("turning", f.Turning, 0, most),
			While: f.While}
		_, told := f.Tells[Rotation]
		if told || f.Rotation != nil {
			m.Rotation = n.must("rotation", f.Rotation, 0, most)
		}
		m.Source = n.Source
		r.movers[e.name] = mover{e.at, i}
		if f.In != "" {
			if supplies[e.at] == nil {
				if supplies[e.at], err = r.in(e.at+"/in", f.In, e.of); err != nil {
					return err
				}
			}
			m.In = supplies[e.at][e.nth%len(supplies[e.at])]
		}
		var bad, curved error
		if f.Curve != nil {
			if f.Speed != "" {
				n.refuse("curve", "beside speed")
			}
			m.Curve, curved = r.curve(n, f.Curve)
			m.Source = n.Source
		}
		m.Speed, bad = r.signal(e.at+"/speed", e.name, f.Speed, "")
		r.partOfOne(e.at+"/speed", m.Speed)
		m.Tells, err = r.tells(e.at, e.name, f.Tells, MoverWords)
		if err := cmp.Or(n.err, curved, bad, r.region(e.at, f.While), err); err != nil {
			return err
		}
	}
	return nil
}

// in are the supplies that text names for a key of so many movers: one for all of them, or a range with one for each.
func (r *resolver) in(at, text string, movers int) ([]string, error) {
	names, err := r.names(at, text)
	if err != nil {
		return nil, err
	}
	if numbered.Ranged(text) && len(names) != movers {
		return nil, refuse(at, "a range of another count than that of the key")
	}
	for _, name := range names {
		if b := r.bodies[name]; b == nil || !b.supply {
			return nil, unknown(at, "names no supply of the block")
		}
	}
	return names, nil
}
