// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/httpdate"
	"github.com/sineferro/roost/internal/instant"
)

// datedHeaders are the headers, lower case, whose value is a date, or for some a number in its place.
var datedHeaders = map[string]bool{"date": true, "last-modified": true, "expires": true, "retry-after": true,
	"if-modified-since": true, "if-unmodified-since": true}

// clockMembers are the members, by the names the DMTF schemas give, that hold a time read off a machine's clock. They are
// no rules of base, since a run without a shift does nothing with them.
var clockMembers = map[string]bool{"DateTime": true, "Timestamp": true, "EventTimestamp": true, "Created": true,
	"CreateTime": true, "CreatedDate": true, "CreatedTime": true, "CreationTime": true, "Modified": true, "LastUpdated": true,
	"LastStateTime": true, "LastOperationTime": true, "ReadingTime": true, "PeakReadingTime": true, "LowestReadingTime": true,
	"SensorResetTime": true, "SetPointUpdateTime": true, "CoefficientUpdateTime": true, "FirstOverflowTimestamp": true,
	"LastOverflowTimestamp": true, "PresentedPublicHostKeyTimestamp": true, "LifetimeStartDateTime": true, "StartTime": true,
	"EndTime": true, "EstimatedCompletionTime": true, "ReservationTime": true, "Time": true, "InstallDate": true}

// setMembers are those that hold a date which a person or a maker set: whoever knows it would read the shift from it, moved.
var setMembers = map[string]bool{"ReleaseDate": true, "ExpirationDate": true, "AccountExpiration": true,
	"PasswordExpiration": true, "ValidNotBefore": true, "ValidNotAfter": true, "ServicedDate": true, "CalibrationTime": true,
	"MaintenanceWindowStartTime": true, "InitialStartTime": true}

// setByPerson says whether the value at a path is a date that a person or a maker set. Those of the change to summer time
// are named as a machine's own times might be.
func setByPerson(path []string, index []bool) bool {
	return setMembers[memberOf(path, index)] || len(path) > 1 && path[len(path)-2] == "DaylightSavingTime"
}

// namesTime says whether a name says that it is of a time, so that a count under it is one of seconds.
func namesTime(name string) bool {
	name = strings.ToLower(name)
	return slices.ContainsFunc([]string{"time", "date", "stamp", "clock"}, func(word string) bool {
		return strings.Contains(name, word)
	})
}

// moments are the times of the input that a shift moves, by which the sweep finds their copies in whatever form. A nil one is
// of a run without a shift.
type moments struct {
	by   time.Duration
	days map[int64]bool // the dates alone
	at   map[int64]bool // the seconds of the others, as written and in UTC
}

func newMoments(by time.Duration) *moments {
	if by == 0 {
		return nil
	}
	return &moments{by: by, days: map[int64]bool{}, at: map[int64]bool{}}
}

// note takes v as a time that is moved, if it is one.
func (m *moments) note(v string) error {
	if m == nil {
		return nil
	}
	f, ok := instant.Whole(v)
	if at, _, http := httpdate.Parse(v); http {
		f, ok = instant.Found{Wall: at, Time: at}, true
	} else if ok {
		_, ok = f.Move(v, m.by)
	}
	switch {
	case !ok || !instant.Is(f.Time):
	case f.Day:
		m.days[f.Wall.Unix()] = true
	default:
		m.at[f.Wall.Unix()], m.at[f.Time.Unix()] = true, true
	}
	if len(m.days)+len(m.at) > valueLimit {
		return errTooMany
	}
	return nil
}

// moved is each time in t that is one of those noted, and what it becomes.
func (m *moments) moved(t string, f func(at instant.Found, to string)) {
	if m == nil {
		return
	}
	for _, x := range instant.Find(t) {
		if x.Day && !m.days[x.Wall.Unix()] || !x.Day && !m.at[x.Wall.Unix()] && !m.at[x.Time.Unix()] {
			continue
		}
		if to, ok := x.Move(t, m.by); ok {
			f(x, to)
		}
	}
}

// copied is the number n of a body moved, if it is a copy of a time noted.
func (p *plan) copied(n string) (moved string, ok bool) {
	if !p.sw.settled {
		p.sw.times.moved(n, func(at instant.Found, to string) { moved, ok = to+n[at.End:], at.Tail == len(n) })
	}
	return moved, ok
}

// addTimes has the sweep move the copies of the times of m.
func (s *sweeper) addTimes(m *moments) {
	if m == nil {
		return
	}
	s.times, s.timePat = m, len(s.pats)
	s.texts = append(s.texts, "") // the matcher finds none by it
	s.pats = append(s.pats, pattern{class: string(identity.Timestamp), repl: func(found string) string {
		f, _ := instant.Whole(found)
		to, _ := f.Move(found, m.by) // timesIn has only those that can be moved
		return to
	}})
}

// timesIn are the times in t that the sweep moves.
func (s *sweeper) timesIn(t string) (out []hit) {
	if s.settled {
		return nil
	}
	s.times.moved(t, func(at instant.Found, _ string) { out = append(out, hit{at: at.At, end: at.End, pat: s.timePat}) })
	return out
}

// settle has the sweep leave every time as it is until the function it gives is called: a time moved may read as another that
// is to be moved, and a public text has none of the machine's.
func (s *sweeper) settle() func() {
	was := s.settled
	s.settled = true
	return func() { s.settled = was }
}

// clock notes the time v at a path of a body, if a shift moves it.
func (c *collector) clock(path []string, index []bool, v string) error {
	if c.times == nil || !clockMembers[memberOf(path, index)] {
		return nil
	}
	return c.times.note(v)
}

// moment is a time of the run's own moved by the shift. One that no clock that was set told stays.
func (p *plan) moment(t time.Time) time.Time {
	if !instant.Is(t) {
		return t
	}
	return t.Add(p.shift)
}

// headerMoment is the value v of a header moved by the shift, and whether it is to be told of as a date that stays.
func (p *plan) headerMoment(name, v string) (moved string, stays bool) {
	if p.shift == 0 || v == "" || !datedHeaders[strings.ToLower(name)] {
		return v, false
	}
	moved, ok := httpdate.Shift(v, p.shift)
	return moved, !ok
}

// settledIn is settle for the sweep of a header, where its own date is one that headerMoment moves or tells of.
func (p *plan) settledIn(name string) func() {
	if !datedHeaders[strings.ToLower(name)] {
		return func() {}
	}
	return p.sw.settle()
}

// marked is a marker's line, its time moved by the shift: an output with findings keeps the marker.
func (p *plan) marked(line []byte) []byte {
	var out []byte
	text, last := string(line), 0
	for _, f := range instant.Find(text) {
		if to, ok := f.Move(text, p.shift); ok && instant.Is(f.Time) {
			out, last = append(append(out, text[last:f.At]...), to...), f.End
		}
	}
	return append(out, text[last:]...)
}

// memberMoment is headerMoment for the value v under a member of a body.
func (p *plan) memberMoment(member, v string) (moved string, stays bool) {
	if p.shift == 0 || p.sw.settled || v == "" || !clockMembers[member] {
		return v, false
	}
	moved, ok := instant.Shift(v, p.shift)
	return moved, !ok
}

// dated is times met under one member or header of a file: the first place, and how many places there are.
type dated struct {
	placeRef
	what, last string
	count      int
}

// time lists a place that holds a time which stays, with the others under what, a member, a header or a field, of its file.
func (w *written) time(at placeRef, what string, count int) {
	place := pointerOf(at.path)
	i := slices.IndexFunc(w.times, func(d dated) bool { return d.file == at.file && d.what == what })
	if i < 0 {
		at.path, at.index = slices.Clone(at.path), slices.Clone(at.index)
		w.times = append(w.times, dated{at, what, place, count})
	} else if w.times[i].last != place {
		w.times[i].last = place
		w.times[i].count += count
	}
}

// dates lists the place at where text, once swept, still holds a time that a clock which was set may have told, one in the
// spans of pseudo aside. counts says that a count of seconds is one too.
func (p *plan) dates(w *written, at placeRef, what, text string, pseudo [][2]int, counts bool) {
	if w == nil || p.shift == 0 || p.sw.settled {
		return
	}
	if slices.ContainsFunc(instant.Find(text), func(f instant.Found) bool {
		return instant.Is(f.Time) && (counts || !f.Loose) && !within(pseudo, f.At, f.End)
	}) {
		w.time(at, what, 1)
	}
}

// samples lists the lines of a metrics file, as written, that hold a time: a value under a name that says so, or the time of a
// sample.
func (p *plan) samples(w *written, text string) {
	if w == nil || p.shift == 0 {
		return
	}
	n := 0
	for line := range strings.Lines(text) {
		n++
		end := strings.IndexAny(line, "{ \t")
		if end < 1 || line[0] == '#' {
			continue
		}
		name, at := line[:end], placeRef{file: "metrics.prom", path: []string{strconv.Itoa(n)}}
		if i := strings.LastIndexByte(line, '}'); i >= 0 {
			end = i + 1
		}
		for i, v := range strings.Fields(line[end:]) {
			if f, err := strconv.ParseFloat(v, 64); err == nil && instant.Count(f) && (i == 1 || namesTime(name)) {
				w.time(at, name, 1)
			}
		}
	}
}

// dropMasks are what the report hides of the URL of an entry that was dropped: with a shift also each segment that holds a
// time, which nothing moved.
func (p *plan) dropMasks(url string) [][2]int {
	out := p.sw.masks(url)
	if p.shift == 0 {
		return out
	}
	for _, f := range instant.Find(url) {
		if end := strings.IndexByte(url[f.End:], '/'); instant.Is(f.Time) && end >= 0 {
			out = append(out, [2]int{strings.LastIndexByte(url[:f.At], '/') + 1, f.End + end})
		} else if instant.Is(f.Time) {
			out = append(out, [2]int{strings.LastIndexByte(url[:f.At], '/') + 1, len(url)})
		}
	}
	return out
}

// staleTag is what becomes of the ETag of an answer whose Last-Modified moved, as a server may make the tag of the time: it
// goes, unless a replay needs it: a condition of a request names it, as said has them, or the body the answer has, plain, does
// as its @odata.etag.
func (p *plan) staleTag(headers [][2]string, said map[string]bool, plain []byte) (drop, stays bool) {
	moved := slices.ContainsFunc(headers, func(h [2]string) bool {
		to, _ := p.headerMoment(h[0], h[1])
		return strings.EqualFold(h[0], "Last-Modified") && to != h[1]
	})
	if !moved {
		return false, false
	}
	own := map[string]bool{}
	_, _, _ = withoutETags(plain, func(v string) bool {
		addTags(own, v)
		return false
	})
	for _, h := range headers {
		if strings.EqualFold(h[0], "ETag") &&
			slices.ContainsFunc(entityTags(h[1]), func(tag string) bool { return said[tag] || own[tag] }) {
			return false, true
		}
	}
	return true, false
}

// conditions adds the tags that the conditions of a request name.
func conditions(into map[string]bool, headers [][2]string) {
	for _, h := range headers {
		if conditional(h[0]) {
			addTags(into, h[1])
		}
	}
}
