// SPDX-License-Identifier: BSD-3-Clause

package physics

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/internal/fault"
)

// feeds finds what the supplies hang on, and shares out what they draw: as the file states it, else by their ratings.
func (r *resolver) feeds() error {
	hangs, err := r.hangs()
	if err != nil {
		return err
	}
	rated := map[string]float64{}
	total := 0.0
	for i, s := range r.d.Supplies {
		rated[hangs[i]] += s.Rated
		total += s.Rated
	}
	names := slices.Collect(maps.Keys(rated))
	// The cords of a device go by their numbers, and the sources of a machine by their names.
	slices.SortFunc(names, func(a, b string) int {
		if r.alone {
			return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
		}
		return strings.Compare(a, b)
	})
	if len(names) == 0 {
		name := ""
		if len(r.Sources) == 1 {
			name = r.Sources[0]
		}
		names, rated[name], total = []string{name}, 1, 1
	}
	for i := range r.d.Supplies {
		r.d.Supplies[i].Feed = slices.Index(names, hangs[i])
	}
	stated := 0
	for _, name := range slices.Sorted(maps.Keys(r.b.Feeds)) {
		at := "/feeds/" + fault.Key(name)
		if name == "" || !slices.Contains(names, name) {
			return unknown(at, "no feed that the device draws from")
		}
		if share := r.b.Feeds[name].Share; share != nil {
			stated++
			if !(*share > 0 && *share <= 1) {
				return refuse(at+"/share", "not above 0 and at most 1")
			}
		}
	}
	if stated > 0 && stated < len(names) {
		return refuse("/feeds", "some have a share and others none")
	}
	sum := 0.0
	for _, name := range names {
		form := r.b.Feeds[name]
		f := Feed{Name: name, Source: Source{From: r.b.From}}
		if form.Share == nil {
			f.Share, f.Filled = rated[name]/total, []string{"share"}
		} else {
			f.Share = *form.Share
		}
		sum += f.Share
		var err error
		if f.Tells, err = r.tells("/feeds/"+fault.Key(name), "", form.Tells, FeedWords); err != nil {
			return err
		}
		r.d.Feeds = append(r.d.Feeds, f)
	}
	if stated > 0 && !(sum > 1-1e-6 && sum < 1+1e-6) {
		return refuse("/feeds", "shares that are not 1 together")
	}
	return nil
}

// hangs are the feeds that the supplies hang on: those of the machine, or the cords of a device, which are 1 to their number.
func (r *resolver) hangs() ([]string, error) {
	out := make([]string, len(r.d.Supplies))
	var cords []int
	for i, s := range r.d.Supplies {
		if r.alone {
			cords = append(cords, r.cords[s.Name])
			out[i] = strconv.Itoa(r.cords[s.Name])
			continue
		}
		from := r.Feeds(s.Name)
		if len(from) != 1 {
			return nil, refuse(r.bodies[s.Name].at, fmt.Sprintf("%s hangs on %d of the feeds of power, where it has to be 1",
				s.Name, len(from)))
		}
		out[i] = from[0]
	}
	slices.Sort(cords)
	for i, cord := range slices.Compact(cords) {
		if cord != i+1 {
			name := r.d.Supplies[slices.Index(out, strconv.Itoa(cord))].Name
			return nil, refuse(r.bodies[name].at+"/cord", "a cord above one that no supply is on")
		}
	}
	return out, nil
}

// held holds the streams to those of the layout, where it says what a fluid passes. A part that a coolant passes may be in the
// way of the air too, and stands in the coolant alone.
func (r *resolver) held() error {
	if r.Layout == nil {
		return nil
	}
	layout, listed := map[string]standing{}, map[standing]bool{}
	var silent []string
	for _, coolant := range []bool{true, false} {
		for _, s := range r.ways(coolant) {
			in := standing{coolant, s.Name}
			listed[in] = len(s.Movers) > 0
			for _, name := range slices.Concat(s.Movers, slices.Concat(s.Past...)) {
				_, isMover := r.movers[name]
				if r.bodies[name] == nil && !isMover {
					if !slices.Contains(silent, name) {
						silent = append(silent, name)
					}
					continue
				}
				if _, both := layout[name]; !both {
					layout[name] = in
				}
			}
		}
	}
	known := func(coolant bool) bool {
		if coolant {
			return r.Layout.Liquid != nil
		}
		return r.Layout.Air != nil
	}
	check := func(at, name string, mover bool) error {
		here, stands := r.stands[name]
		there, passed := layout[name]
		switch {
		case stands && passed && here == there, !stands && !passed:
			return nil
		case stands && here.coolant && !known(true), stands && !passed && !known(here.coolant):
			return nil // the layout does not say what this fluid passes
		case mover && stands && !passed && !listed[here]:
			return nil // nor what moves this stream
		}
		return refuse(at, name+" is in "+here.words(stands)+" here, and in "+there.words(passed)+" in layout.yaml")
	}
	for _, name := range slices.Sorted(maps.Keys(r.bodies)) {
		if err := check(r.bodies[name].at, name, false); err != nil {
			return err
		}
	}
	for _, m := range r.d.Movers {
		if err := check(r.movers[m.Name].at, m.Name, true); err != nil {
			return err
		}
	}
	if len(silent) > 0 {
		slices.Sort(silent)
		r.d.Notices = append(r.d.Notices, ": has no numbers for what the streams of layout.yaml pass: "+some(silent))
	}
	return nil
}

func (s standing) words(is bool) string {
	switch {
	case !is:
		return "no stream"
	case s.coolant:
		return "the coolant " + s.stream
	}
	return "the air " + s.stream
}

// invented tells of the numbers that the file states and says to be nobody's.
func (r *resolver) invented() {
	var keys []string
	others := false
	see := func(key, from string) {
		if from = cmp.Or(from, r.b.From); from == invented {
			keys = append(keys, key)
		} else {
			others = true
		}
	}
	if r.b.Air != nil {
		for key, f := range r.b.Air.Streams {
			see("air/streams/"+key, f.From)
		}
	}
	for key, f := range r.b.Coolant {
		see("coolant/"+key, f.Stream.From)
	}
	for key, f := range r.b.Parts {
		see("parts/"+key, f.From)
	}
	for key, f := range r.b.Movers {
		see("movers/"+key, f.From)
	}
	for key, f := range r.b.Supplies {
		see("supplies/"+key, f.From)
	}
	switch slices.Sort(keys); {
	case len(keys) == 0:
	case !others:
		r.d.Notices = append(r.d.Notices, ": every number is invented")
	default:
		r.d.Notices = append(r.d.Notices, ": has invented numbers: "+some(keys))
	}
}

const invented = "invented"

// some joins names for a line that a person reads: the first few, and how many more there are.
func some(names []string) string {
	const shown = 8
	if more := len(names) - shown; more > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:shown], ", "), more)
	}
	return strings.Join(names, ", ")
}
