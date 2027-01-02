// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/internal/take"
)

// outlets is what is plugged into a PDU: the numbered ones that are taken, and how many cords name none.
type outlets struct {
	all, banks, cords int
	taken             map[int]bool
	// sizes are the outlets of each bank, or all of them of a PDU without banks.
	sizes []int
}

// plug takes an outlet for a cord that names none: the lowest free one of the bank with the most free ones, the first such bank
// on a tie, so that no one breaker carries all. ref has seen to it that one is free.
func (o *outlets) plug() (outlet int) {
	first, most := 1, 0
	for _, size := range o.sizes {
		free, lowest := 0, 0
		for n := first + size - 1; n >= first; n-- {
			if !o.taken[n] {
				free, lowest = free+1, n
			}
		}
		if free > most {
			outlet, most = lowest, free
		}
		first += size
	}
	o.taken[outlet] = true
	return outlet
}

// empty is a PDU of this kind with nothing plugged into it.
func (k PDUKind) empty() *outlets {
	o := &outlets{all: k.Outlets, banks: len(k.Banks), taken: map[int]bool{}}
	for _, b := range k.Banks {
		o.all, o.sizes = o.all+b.Outlets, append(o.sizes, b.Outlets)
	}
	if o.sizes == nil {
		o.sizes = []int{o.all}
	}
	return o
}

// The ways that a thing may name a feed, beside its own name.
const (
	anOutlet = 1 << iota // pdu/5, which nothing else may then have
	anyCord              // the name of a PDU, which gives the cord an outlet
	itself               // the name of a PDU, as what is read or held
	aBank                // pdu/bank1
)

// The modes of the references: where power is taken from, where a pump or a chiller is plugged in, what a program holds and
// what a probe is plugged into.
const (
	source = anOutlet
	cord   = anOutlet | anyCord
	held   = anOutlet | itself | aBank
	probed = itself
)

// ref refuses a reference to a feed that is not there or that may not be named so, and takes the outlet that it names.
func (r *reader) ref(at, name string, mode int) error {
	base, part, sub := strings.Cut(name, "/")
	p := r.pdus[base]
	switch {
	case name == "":
	case p == nil:
		if _, ok := r.p.Feeds[name]; !ok {
			return r.Refuse(at, "no feed or PDU")
		}
	case !sub:
		if mode&(anyCord|itself) == 0 {
			return r.Refuse(at, "a PDU is no outlet: it has to name one, as its name/1")
		}
		if mode&anyCord != 0 {
			p.cords++
			if p.cords+len(p.taken) > p.all {
				return r.Refuse(at, "the PDU has no outlet left")
			}
		}
	default:
		if n, ok := strings.CutPrefix(part, "bank"); ok {
			if i, err := strconv.Atoi(n); err != nil || i < 1 || i > p.banks || strconv.Itoa(i) != n || mode&aBank == 0 {
				return r.Refuse(at, "no bank that may be named here")
			}
			return nil
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 1 || n > p.all || strconv.Itoa(n) != part || mode&anOutlet == 0 {
			return r.Refuse(at, "no outlet that may be named here")
		}
		if mode&itself != 0 {
			return nil
		}
		if p.taken[n] {
			return r.Refuse(at, "two things on one outlet")
		}
		if p.taken[n] = true; p.cords+len(p.taken) > p.all {
			return r.Refuse(at, "the PDU has no outlet left")
		}
	}
	return nil
}

// rating is what the breaker before the reference holds, 0 for none.
func (r *reader) rating(name string) float64 {
	base, part, sub := strings.Cut(name, "/")
	pdu, ok := r.p.PDUs[base]
	if !ok {
		return r.p.Feeds[name].Rating
	}
	k := r.p.Kinds.PDUs[pdu.Kind]
	if !sub {
		return k.Rating
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(part, "bank")); err == nil && strings.HasPrefix(part, "bank") {
		return k.Banks[n-1].Rating
	}
	return 0
}

func (r *reader) feed(t *take.Taker, f feedForm, p pair) Feed {
	out := Feed{On: p.of("on", f.On), Breaker: f.Breaker, Line: line(t, "line", f.Line), UPS: f.UPS}
	out.From = r.from(t, f.From, f.Breaker != "" || f.Loss != nil || f.Transfer != nil || f.Generator != nil)
	out.Rating = r.guards(t, f.Breaker, f.Rating)
	if l := f.Loss; l != nil {
		out.Loss = &Loss{Rated: t.Above("loss/rated", l.Rated, mostAmount),
			Efficiency: efficiency(t, "loss/efficiency", l.Efficiency, true)}
	}
	if out.UPS != "" {
		if f.Breaker != "" || f.Loss != nil {
			t.Fail("ups", "it has neither a breaker nor a loss of its own")
		}
		if _, ok := r.p.Kinds.UPS[out.UPS]; !ok {
			t.Fail("ups", "no kind of UPS")
		}
	}
	if s := f.Transfer; s != nil {
		if out.On == "" || out.UPS != "" {
			t.Fail("transfer", "the feed has to be on another, and no UPS")
		}
		if s.Other == "" {
			t.Fail("transfer/other", "it has to name a feed")
		}
		out.Transfer = &Transfer{Other: p.of("transfer/other", s.Other), Waits: t.Must("transfer/waits", s.Waits, 0, mostSeconds),
			Gap: t.Must("transfer/gap", s.Gap, 0, mostSeconds), Returns: t.Must("transfer/returns", s.Returns, 0, mostSeconds)}
	}
	if g := f.Generator; g != nil {
		if out.On != "" || out.UPS != "" || out.Transfer != nil {
			t.Fail("generator", "it hangs on nothing, and is neither a UPS nor behind a switch")
		}
		out.Generator = &Generator{Starts: t.Must("generator/starts", g.Starts, 1, mostSeconds)}
	}
	return out
}

func (r *reader) pdu(t *take.Taker, f pduForm, p pair) PDU {
	out := PDU{Kind: f.Kind, On: p.of("on", f.On), Line: line(t, "line", f.Line),
		Serial: told(t, "serial", p.of("serial", f.Serial)), Label: told(t, "label", p.of("label", f.Label))}
	if _, ok := r.p.Kinds.PDUs[f.Kind]; !ok {
		t.Fail("kind", "no kind of PDU")
	}
	return out
}

// feeds reads the feeds and PDUs, and then what they hang on, which may be any of them.
func (r *reader) feeds(f *plantForm) (err error) {
	if r.p.Feeds, err = entries(r, "feeds", f.Feeds, r.feed); err != nil {
		return err
	}
	if r.p.PDUs, err = entries(r, "pdus", f.PDUs, r.pdu); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(r.p.PDUs)) {
		p := r.p.PDUs[name]
		if _, ok := r.p.Feeds[name]; ok {
			return r.Refuse(take.Under("/pdus", name), "there is a feed of that name as well")
		}
		r.pdus[name] = r.p.Kinds.PDUs[p.Kind].empty()
	}
	above := map[string][]string{}
	for _, name := range slices.Sorted(maps.Keys(r.p.Feeds)) {
		at := take.Under("/feeds", name)
		feed := r.p.Feeds[name]
		other := ""
		if feed.Transfer != nil {
			other = feed.Transfer.Other
		}
		if err := r.ref(at+"/on", feed.On, source); err != nil {
			return err
		}
		if err := r.ref(at+"/transfer/other", other, source); err != nil {
			return err
		}
		above[name] = []string{feed.On, other}
	}
	for _, name := range slices.Sorted(maps.Keys(r.p.PDUs)) {
		on := r.p.PDUs[name].On
		if err := r.ref(take.Under("/pdus", name)+"/on", on, source); err != nil {
			return err
		}
		above[name] = []string{on}
	}
	if name := circle(above); name != "" {
		section := "/feeds"
		if _, ok := r.p.PDUs[name]; ok {
			section = "/pdus"
		}
		return r.Refuse(take.Under(section, name), "it ends up hanging on itself")
	}
	all := ancestry{known: map[string]map[string]bool{}, on: func(name string) (out [2]string) {
		for i, on := range above[name] {
			out[i], _, _ = strings.Cut(on, "/")
		}
		return out
	}}
	for _, name := range slices.Sorted(maps.Keys(above)) {
		if len(all.of(name)) > mostAbove+1 {
			section := "/feeds"
			if _, ok := r.p.PDUs[name]; ok {
				section = "/pdus"
			}
			return r.Refuse(take.Under(section, name), "it hangs on more than 64 feeds and PDUs")
		}
	}
	return nil
}

// mostAbove is how many feeds and PDUs one may hang on in all, so that what hangs on what is looked up in little time.
const mostAbove = 64

// ancestry finds all that a name hangs on, itself included, each once. on gives what it hangs on directly, and no name may hang
// on itself.
type ancestry struct {
	on    func(string) [2]string
	known map[string]map[string]bool
}

// of stops at one more than mostAbove allows.
func (a ancestry) of(name string) map[string]bool {
	if name == "" {
		return nil
	}
	if all, ok := a.known[name]; ok {
		return all
	}
	all := map[string]bool{name: true}
	for _, on := range a.on(name) {
		for above := range a.of(on) {
			if len(all) > mostAbove+1 {
				break
			}
			all[above] = true
		}
	}
	a.known[name] = all
	return all
}

// circle is the first name that hangs on itself by way of others, "" if none does.
func circle(above map[string][]string) string {
	const open, done = 1, 2
	state := map[string]int{}
	var look func(string) bool
	look = func(name string) bool {
		name, _, _ = strings.Cut(name, "/")
		if state[name] != 0 {
			return state[name] == done
		}
		state[name] = open
		for _, on := range above[name] {
			if on != "" && !look(on) {
				return false
			}
		}
		state[name] = done
		return true
	}
	for _, name := range slices.Sorted(maps.Keys(above)) {
		if !look(name) {
			return name
		}
	}
	return ""
}

// onFeeds reads a list of n feeds for the pumps or chillers at at, or none.
func (r *reader) onFeeds(at string, texts []string, n int) ([]string, error) {
	var out []string
	for i, text := range texts {
		all, err := r.Of(fmt.Sprintf("%s/%d", at, i), text)
		if err != nil {
			return nil, err
		}
		for _, name := range all {
			if err := r.ref(fmt.Sprintf("%s/%d", at, i), name, cord); err != nil {
				return nil, err
			}
			out = append(out, name)
		}
	}
	if len(out) != 0 && len(out) != n {
		return nil, r.Refuse(at, fmt.Sprintf("one for each of %d, or none", n))
	}
	return out, nil
}
