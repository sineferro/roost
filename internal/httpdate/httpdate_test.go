// SPDX-License-Identifier: BSD-3-Clause

package httpdate_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/sineferro/roost/internal/httpdate"
)

const (
	rfc850 = "Monday, 02-Jan-06 15:04:05 GMT"
)

func TestShift(t *testing.T) {
	const by = 90 * time.Minute
	for _, c := range []struct {
		v    string
		by   time.Duration
		want string
		ok   bool
	}{
		{"Sat, 14 Mar 2026 23:09:26 GMT", by, "Sun, 15 Mar 2026 00:39:26 GMT", true},
		{"Saturday, 14-Mar-26 23:09:26 GMT", by, "Sunday, 15-Mar-26 00:39:26 GMT", true},
		{"Sat Mar 14 23:09:26 2026", by, "Sun Mar 15 00:39:26 2026", true},
		{"Sat, 14 Mar 2026 23:09:26 GMT", -by, "Sat, 14 Mar 2026 21:39:26 GMT", true},
		{"Mon, 14 Mar 2026 23:09:26 GMT", by, "Sun, 15 Mar 2026 00:39:26 GMT", true},
		{"Sat, 14 Mar 2026 23:09:26 GMT", 0, "Sat, 14 Mar 2026 23:09:26 GMT", true},
		{"Thu, 01 Jan 1970 00:00:00 GMT", by, "Thu, 01 Jan 1970 00:00:00 GMT", true},
		{"Thu, 01 Jan 1970 00:12:00 GMT", by, "Thu, 01 Jan 1970 00:12:00 GMT", true},
		{"Thursday, 01-Jan-70 00:12:00 GMT", by, "Thursday, 01-Jan-70 00:12:00 GMT", true},
		{"Sat, 01 Jan 2000 00:00:07 GMT", by, "Sat, 01 Jan 2000 00:00:07 GMT", true},
		{"Mon, 01 Jan 0001 00:00:00 GMT", by, "Mon, 01 Jan 0001 00:00:00 GMT", true},
		{"Tue, 19 Jan 2038 03:14:07 GMT", by, "Tue, 19 Jan 2038 03:14:07 GMT", true},
		{"Sat, 14 Mar 2026 23:09:26 +0000", by, "Sat, 14 Mar 2026 23:09:26 +0000", false},
		{"2026-03-14T23:09:26Z", by, "2026-03-15T00:39:26Z", true},
		{"1773529766", by, "1773535166", true}, {"120", by, "120", true}, {"-1", by, "-1", true},
		{"Fri, 31 Dec 9999 23:59:59 GMT", -by, "Fri, 31 Dec 9999 23:59:59 GMT", true},
		{"Monday, 31-Dec-68 23:59:59 GMT", by, "Monday, 31-Dec-68 23:59:59 GMT", false},
		{"", by, "", false},
	} {
		if got, ok := httpdate.Shift(c.v, c.by); got != c.want || ok != c.ok {
			t.Errorf("%q moved by %v is %q, %v; want %q, %v", c.v, c.by, got, ok, c.want, c.ok)
		}
	}
}

// A date moves by the whole seconds of the shift in its own form, and any other text stays.
func FuzzShift(f *testing.F) {
	for _, v := range []string{"Sat, 14 Mar 2026 23:09:26 GMT", "Saturday, 14-Mar-26 23:09:26 GMT", "Sat Mar 14 23:09:26 2026",
		"Thu, 01 Jan 1970 00:00:00 GMT", "Fri, 31 Dec 9999 23:59:59 GMT", "Sat, 14 Mar 2026 23:09:26.5 GMT", "0", "-1", "soon"} {
		f.Add(v, int32(5400))
		f.Add(v, int32(-5400))
	}
	f.Fuzz(func(t *testing.T, v string, seconds int32) {
		by := time.Duration(seconds) * time.Second
		got, ok := httpdate.Shift(v, by)
		if !ok || got == v {
			if got != v {
				t.Fatalf("%q did not move and became %q", v, got)
			}
			return
		}
		was, layout, read := httpdate.Parse(v)
		if !read {
			return // package instant's
		}
		now, same, reread := httpdate.Parse(got)
		if !reread || same != layout || now.Sub(was) != by {
			t.Fatalf("%q moved by %v became %q", v, by, got)
		}
	})
}

func TestParse(t *testing.T) {
	at := time.Date(2026, 3, 14, 23, 9, 26, 0, time.UTC)
	for _, layout := range []string{http.TimeFormat, rfc850, time.ANSIC} {
		if got, l, ok := httpdate.Parse(at.Format(layout)); !ok || !got.Equal(at) || l != layout {
			t.Errorf("%q reads as %v in %q, %v", at.Format(layout), got, l, ok)
		}
	}
	for _, v := range []string{"Sat, 14 Mar 2026 23:09:26.5 GMT", "sat, 14 Mar 2026 23:09:26 GMT",
		"Sxt, 14 Mar 2026 23:09:26 GMT", "Sat, 14-Mar-26 23:09:26 GMT", " Sat, 14 Mar 2026 23:09:26 GMT"} {
		if _, _, ok := httpdate.Parse(v); ok {
			t.Errorf("%q reads as a date, which no form writes so", v)
		}
	}
}
