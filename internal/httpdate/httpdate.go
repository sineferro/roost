// SPDX-License-Identifier: BSD-3-Clause

// Package httpdate reads the dates of HTTP headers strictly, as RFC 9110 writes them, and moves one in its own form.
package httpdate

import (
	"net/http"
	"strings"
	"time"

	"github.com/sineferro/roost/internal/instant"
)

const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// forms are RFC 9110's three forms of an HTTP date, and whether each writes the day's whole name. GMT
// is written as text: a zone parsed as one would be written back in the local zone's name.
var forms = []struct {
	layout string
	long   bool
}{{http.TimeFormat, false}, {"Monday, 02-Jan-06 15:04:05 GMT", true}, {time.ANSIC, false}}

// Parse is the time v tells and the layout it is written in. A date is as its form writes it, but its day name need not be
// the date's.
func Parse(v string) (at time.Time, layout string, ok bool) {
	rest := strings.TrimLeft(v, letters)
	name := v[:len(v)-len(rest)]
	for _, f := range forms {
		// time.Parse also takes a fraction of a second and a day name in any case, which no form writes.
		if at, err := time.Parse(f.layout, v); err == nil && strings.TrimLeft(at.Format(f.layout), letters) == rest &&
			dayName(name, f.long) {
			return at, f.layout, true
		}
	}
	return time.Time{}, "", false
}

// Shift is v moved by the given whole seconds, in the form it is written in, and whether nothing is left to tell of, as
// instant.Shift has it, which also takes what is no HTTP date.
func Shift(v string, by time.Duration) (string, bool) {
	at, layout, ok := Parse(v)
	if !ok {
		return instant.Shift(v, by)
	}
	if by == 0 || !instant.Is(at) {
		return v, true
	}
	to := at.Add(by)
	moved := to.Format(layout)
	// A year past the form's digits reads back as another.
	if back, _, ok := Parse(moved); !ok || !back.Equal(to) {
		return v, false
	}
	return moved, true
}

// dayName says whether name is a day's name as a form writes it: whole, or its first three letters.
func dayName(name string, long bool) bool {
	for d := range time.Weekday(7) {
		if n := d.String(); long && name == n || !long && name == n[:3] {
			return true
		}
	}
	return false
}
