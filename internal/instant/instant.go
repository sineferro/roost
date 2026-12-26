// SPDX-License-Identifier: BSD-3-Clause

// Package instant finds the times that a machine writes in text, and moves one in the form it is written in.
package instant

import (
	"math"
	"strconv"
	"strings"
	"time"
)

var (
	first = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	past  = time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC)
)

// Is says whether t may have been read off a clock that was set: one of the years 2001 to 2100. An earlier one is of a clock
// that was never set, and tells how far it was moved. So does the last second that 32 bits hold, which stands for no end.
func Is(t time.Time) bool { return !t.Before(first) && t.Before(past) && t.Unix() != math.MaxInt32 }

// form is a way to write a time.
type form struct {
	layout string // as package time has it, each part of one width
	day    bool   // it is a date alone
	fixed  bool   // it is never moved, as where which of its numbers is the month is not known
	loose  bool   // much that is no time is written so
}

// forms are in the order they are tried: one that starts as another does comes before it where it is longer.
var forms = []form{
	{layout: "2006-01-02T15:04:05"}, {layout: "2006-01-02 15:04:05"}, {layout: "2006-01-02T15-04-05"},
	{layout: "2006-01-02_15-04-05"}, {layout: "2006-01-02-15-04-05"}, {layout: "2006/01/02 15:04:05"},
	{layout: "20060102T150405"}, {layout: "20060102_150405"}, {layout: "20060102-150405"}, {layout: "20060102150405"},
	{layout: "Mon, 02 Jan 2006 15:04:05"}, {layout: "Mon Jan _2 15:04:05 2006"}, {layout: "Mon Jan _2 15:04:05 UTC 2006"},
	{layout: "02 Jan 2006 15:04:05"}, {layout: "02-Jan-2006 15:04:05"}, {layout: "02-Jan-06 15:04:05"},
	{layout: "Jan _2 15:04:05 2006"},
	{layout: "2006-01-02", day: true}, {layout: "2006/01/02", day: true},
	{layout: "01/02/2006", day: true, fixed: true}, {layout: "02/01/2006", day: true, fixed: true},
	{layout: "02 Jan 2006", day: true}, {layout: "02-Jan-2006", day: true}, {layout: "02-Jan-06", day: true},
	{layout: "Jan _2 2006", day: true}, {layout: "Jan _2, 2006", day: true},
	// Moved, these might be longer or shorter.
	{layout: "2 Jan 2006 15:04:05", fixed: true}, {layout: "Jan 2 15:04:05 2006", fixed: true},
	{layout: "2 Jan 2006", day: true, fixed: true}, {layout: "Jan 2 2006", day: true, fixed: true},
	{layout: "Jan 2, 2006", day: true, fixed: true}, {layout: "1/2/2006", day: true, fixed: true},
	{layout: "20060102", day: true, fixed: true, loose: true},
}

// Found is a time that a text holds.
type Found struct {
	// At and End are the span that a move rewrites, and Tail the end of the fraction and the zone after it, which it leaves.
	At, End, Tail int
	Wall          time.Time // as written, as if in UTC
	Time          time.Time // the instant, in UTC where no zone is written
	Day           bool      // it is a date alone
	Loose         bool      // much that is no time is written so: a count of seconds or milliseconds, or eight digits
	form          form
	count         time.Duration // what a count is of, or 0
}

// Find is the times in t, in order and apart, of whatever year.
func Find(t string) []Found {
	var out []Found
	for i := 0; i < len(t); {
		if digit(t[i]) && (i == 0 || !digit(t[i-1])) || letter(t[i]) && (i == 0 || !letter(t[i-1])) {
			if f, ok := at(t, i); ok {
				out = append(out, f)
				i = f.Tail
				continue
			}
		}
		i++
	}
	return out
}

func digit(c byte) bool  { return c >= '0' && c <= '9' }
func letter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// at is the time that starts at i of t.
func at(t string, i int) (Found, bool) {
	for _, f := range forms {
		end := i + len(f.layout)
		if !fits(t[i:], f.layout) || end < len(t) && digit(t[end]) || f.loose && touched(t, i, end) {
			continue
		}
		wall, err := time.Parse(f.layout, t[i:end])
		if err != nil {
			continue
		}
		out := Found{At: i, End: end, Tail: end, Wall: wall, Time: wall, Day: f.day, Loose: f.loose, form: f}
		if f.day {
			out.form.fixed = f.fixed || timed(t[end:])
			return out, true
		}
		var zone time.Duration
		out.Tail, zone = tail(t, end)
		out.Time = wall.Add(-zone)
		return out, true
	}
	return counted(t, i)
}

// fits says whether t starts as a layout is written.
func fits(t, layout string) bool {
	if len(t) < len(layout) {
		return false
	}
	for i := range len(layout) {
		c, l := t[i], layout[i]
		switch {
		case digit(l):
			if !digit(c) {
				return false
			}
		case l == '_' && layout[i-1] == ' ':
			if c != ' ' && !digit(c) {
				return false
			}
		case letter(l) && l != 'T':
			if !letter(c) {
				return false
			}
		case c != l:
			return false
		}
	}
	return true
}

// touched says whether a letter or a digit stands right beside [i, j) of t, or the point of a number before it.
func touched(t string, i, j int) bool {
	word := func(c byte) bool { return digit(c) || letter(c) }
	return i > 0 && word(t[i-1]) || i > 1 && t[i-1] == '.' && digit(t[i-2]) || j < len(t) && word(t[j])
}

// timed says whether t, what follows a date, starts with a time of day that no form has.
func timed(t string) bool {
	return len(t) > 3 && (t[0] == 'T' || t[0] == ' ') && digit(t[1]) && digit(t[2]) && (t[3] == ':' || t[3] == '%')
}

// tail is the end of the fraction and the zone that stand at i of t, and how far the zone is ahead of UTC.
func tail(t string, i int) (int, time.Duration) {
	i = fraction(t, i)
	if i < len(t) && t[i]|0x20 == 'z' && (i+1 == len(t) || !letter(t[i+1])) {
		return i + 1, 0
	}
	for _, layout := range []string{"-07:00", "-0700"} {
		end := i + len(layout)
		if end > len(t) || t[i] != '+' && t[i] != '-' || end < len(t) && digit(t[end]) {
			continue
		}
		if z, err := time.Parse(layout, t[i:end]); err == nil {
			_, ahead := z.Zone()
			return end, time.Duration(ahead) * time.Second
		}
	}
	return i, 0
}

// fraction is the end of the fraction of a second that stands at i of t.
func fraction(t string, i int) int {
	if i+1 < len(t) && (t[i] == '.' || t[i] == ',') && digit(t[i+1]) {
		for i++; i < len(t) && digit(t[i]); i++ {
		}
	}
	return i
}

// counted is the count of seconds or milliseconds since the Unix epoch that starts at i of t: one of ten or thirteen digits.
func counted(t string, i int) (Found, bool) {
	end := i
	for end < len(t) && digit(t[end]) {
		end++
	}
	unit := map[int]time.Duration{10: time.Second, 13: time.Millisecond}[end-i]
	if unit == 0 || touched(t, i, end) {
		return Found{}, false
	}
	n, err := strconv.ParseInt(t[i:end], 10, 64)
	if err != nil {
		return Found{}, false
	}
	at := time.UnixMilli(n * int64(unit/time.Millisecond)).UTC()
	return Found{At: i, End: end, Tail: fraction(t, end), Wall: at, Time: at, Loose: true, count: unit}, true
}

// Move is the span of f in t moved by the given time, in its form, and whether it could be: a date alone moves by whole days.
func (f Found) Move(t string, by time.Duration) (string, bool) {
	was := t[f.At:f.End]
	if f.count > 0 {
		n, _ := strconv.ParseInt(was, 10, 64)
		to := strconv.FormatInt(n+int64(by/f.count), 10)
		// Of another width it would read as a count of something else.
		return to, len(to) == len(was)
	}
	if f.Day {
		by = by.Truncate(24 * time.Hour)
	}
	if f.form.fixed || by == 0 {
		return was, false
	}
	at := f.Wall.Add(by)
	to := at.Format(f.form.layout)
	// A year that the form has no digits for reads back as another, or as none.
	back, err := time.Parse(f.form.layout, to)
	return to, err == nil && back.Equal(at)
}

// Whole is the time that t is, with nothing beside it.
func Whole(t string) (Found, bool) {
	if len(t) == 0 {
		return Found{}, false
	}
	f, ok := at(t, 0)
	return f, ok && f.Tail == len(t)
}

// Shift is v, a time or a count of seconds or milliseconds since the Unix epoch, moved by the given time in its own form. It
// says whether nothing is left to tell of: false for an instant that could not be moved, and for what does not read as one.
// What is no instant by Is stays, as do numbers too small or too large.
func Shift(v string, by time.Duration) (string, bool) {
	if by == 0 {
		return v, true
	}
	f, whole := Whole(v)
	if !whole {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return v, !Count(n)
		}
		return v, unset(v)
	}
	if !Is(f.Time) {
		return v, true
	}
	to, ok := f.Move(v, by)
	if !ok {
		return v, false
	}
	return to + v[f.End:], true
}

// Count says whether n reads as the seconds or milliseconds from the Unix epoch to an instant.
func Count(n float64) bool {
	in := func(s float64) bool {
		return s >= float64(first.Unix()) && s < float64(past.Unix()) && s != math.MaxInt32
	}
	return in(n) || in(n/1000)
}

// unset says whether v, which does not read as a time, holds only times that no clock that was set tells.
func unset(v string) bool {
	found := Find(v)
	for _, f := range found {
		if Is(f.Time) {
			return false
		}
	}
	return len(found) > 0 || strings.HasPrefix(v, "0000-00-00")
}
