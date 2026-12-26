// SPDX-License-Identifier: BSD-3-Clause

package instant_test

import (
	"slices"
	"testing"
	"time"

	"github.com/sineferro/roost/internal/instant"
)

const day = 24 * time.Hour

// TestShift pins every form that is moved, in its own form, and what stays: with nothing to tell of (true) where no clock that
// was set wrote it, and to be told of (false) where one may have.
func TestShift(t *testing.T) {
	const by = 90 * time.Minute
	for _, c := range []struct {
		v    string
		by   time.Duration
		want string
		ok   bool
	}{
		{"2026-03-14T23:09:26Z", by, "2026-03-15T00:39:26Z", true},
		{"2026-03-14T23:09:26Z", -by, "2026-03-14T21:39:26Z", true},
		{"2026-03-14T23:09:26Z", 0, "2026-03-14T23:09:26Z", true},
		{"2026-03-14T23:09:26+01:00", by, "2026-03-15T00:39:26+01:00", true},
		{"2026-03-14T23:09:26-0530", by, "2026-03-15T00:39:26-0530", true},
		{"2026-03-14T23:09:26-00:00", by, "2026-03-15T00:39:26-00:00", true},
		{"2026-03-14T23:09:26,125Z", by, "2026-03-15T00:39:26,125Z", true},
		{"2026-03-14T23:09:26.1234567890+01:00", by, "2026-03-15T00:39:26.1234567890+01:00", true},
		{"2026-03-14T23:09:26", by, "2026-03-15T00:39:26", true},
		{"2026-03-14T23:09:26.5", by, "2026-03-15T00:39:26.5", true},
		{"2026-03-14 23:09:26", by, "2026-03-15 00:39:26", true},
		{"20260314T230926Z", by, "20260315T003926Z", true},
		{"20260314230926", by, "20260315003926", true},
		{"Sat Mar 14 23:09:26 2026", by, "Sun Mar 15 00:39:26 2026", true},
		{"Sat Mar  7 23:09:26 UTC 2026", by, "Sun Mar  8 00:39:26 UTC 2026", true},
		{"1773529766", by, "1773535166", true},
		{"1773529766.25", by, "1773535166.25", true},
		{"1773529766123", by, "1773535166123", true},

		{"2026-03-14", 1000 * time.Hour, "2026-04-24", true},
		{"2026-03-14", -1000 * time.Hour, "2026-02-01", true},
		{"14-Mar-26", 2 * day, "16-Mar-26", true},
		{"2026-03-14", -time.Hour, "2026-03-14", false},
		{"2026-03-14", 23 * time.Hour, "2026-03-14", false},

		{"1970-01-01T00:12:00Z", by, "1970-01-01T00:12:00Z", true},
		{"1970-01-01T05:42:00+05:30", by, "1970-01-01T05:42:00+05:30", true},
		{"1969-12-31T19:00:00-05:00", by, "1969-12-31T19:00:00-05:00", true},
		{"1970-01-01 00:12", by, "1970-01-01 00:12", true},
		{"2000-01-01T00:00:07Z", by, "2000-01-01T00:00:07Z", true},
		{"2000-12-31T23:59:59Z", by, "2000-12-31T23:59:59Z", true},
		{"2001-01-01T00:00:00Z", by, "2001-01-01T01:30:00Z", true},
		{"2001-01-01T01:00:00+02:00", by, "2001-01-01T01:00:00+02:00", true},
		{"1970-01-01", 1000 * time.Hour, "1970-01-01", true},
		{"2000-01-01", 1000 * time.Hour, "2000-01-01", true},
		{"0001-01-01T00:00:00Z", by, "0001-01-01T00:00:00Z", true},
		{"0000-00-00T00:00:00Z", by, "0000-00-00T00:00:00Z", true},
		{"9999-12-31T23:59:59Z", -by, "9999-12-31T23:59:59Z", true},
		{"2100-12-31T23:59:59Z", -by, "2100-12-31T22:29:59Z", true},
		{"2101-01-01T00:00:00Z", -by, "2101-01-01T00:00:00Z", true},
		{"2038-01-19T03:14:07Z", by, "2038-01-19T03:14:07Z", true},
		{"2147483647", by, "2147483647", true},
		{"0", by, "0", true}, {"720", by, "720", true}, {"-5", by, "-5", true}, {"946684800", by, "946684800", true},
		{"4294967295", by, "4294967295", true}, {"4294967295", -by, "4294967295", true},
		{"5000000000", by, "5000000000", true}, {"9999999999999", by, "9999999999999", true},

		{"978307200", by, "978307200", false},
		{"1.773529766e9", by, "1.773529766e9", false},
		{"1000000100", -by, "1000000100", false},
		{"20210304", 1000 * time.Hour, "20210304", false},
		{"Sat, 7 Mar 2026 23:09:26 GMT", by, "Sat, 7 Mar 2026 23:09:26 GMT", false},
		{"7 Mar 2026 23:09:26", by, "7 Mar 2026 23:09:26", false}, {"Mar 7 23:09:26 2026", by, "Mar 7 23:09:26 2026", false},
		{"03/14/2026", 1000 * time.Hour, "03/14/2026", false},
		{"2026-03-14T23:09Z", 1000 * time.Hour, "2026-03-14T23:09Z", false},
		{"2026-03-14T23:09:26 or so", by, "2026-03-14T23:09:26 or so", false},
		{"from 1970-01-01T00:00:00Z to 2026-03-14T23:09:26Z", by, "from 1970-01-01T00:00:00Z to 2026-03-14T23:09:26Z", false},
		{"14-Mar-26", 60 * 365 * day, "14-Mar-26", false},
		{"2026-02-30", 1000 * time.Hour, "2026-02-30", false},
		{"PT5M", by, "PT5M", false}, {"yesterday", by, "yesterday", false},
	} {
		if got, ok := instant.Shift(c.v, c.by); got != c.want || ok != c.ok {
			t.Errorf("%q moved by %v is %q, %v; want %q, %v", c.v, c.by, got, ok, c.want, c.ok)
		}
	}
}

// TestFind pins what of a text is a time, and what only looks like one.
func TestFind(t *testing.T) {
	for _, c := range []struct {
		text  string
		want  []string
		loose bool
	}{
		{"up at 2026-03-14T23:09:26Z, down at 2026-03-14 23:10:00",
			[]string{"2026-03-14T23:09:26", "2026-03-14 23:10:00"}, false},
		{"/Entries/2026-03-14T23:09:26+01:00", []string{"2026-03-14T23:09:26"}, false},
		{"/Entries/2026-03-14T23%3A09%3A26Z", []string{"2026-03-14"}, false},
		{"dump_2026-03-14_23-09-26.tar", []string{"2026-03-14_23-09-26"}, false},
		{"dump-2026-03-14-23-09-26", []string{"2026-03-14-23-09-26"}, false},
		{"dump2026-03-14T23-09-26Z", []string{"2026-03-14T23-09-26"}, false},
		{"dump_20260314_230926.tar", []string{"20260314_230926"}, false},
		{"dump_20260314-230926.tar", []string{"20260314-230926"}, false},
		{"at 2026/03/14 23:09:26", []string{"2026/03/14 23:09:26"}, false},
		{"on 2026/03/14.", []string{"2026/03/14"}, false},
		{"  1 | 03/14/2026 | 23:09:26 | Fan", []string{"03/14/2026"}, false},
		{"  1 | 14/03/2026 | 23:09:26 | Fan", []string{"14/03/2026"}, false},
		{`110 - "stale" "Sat, 14 Mar 2026 23:09:26 GMT"`, []string{"Sat, 14 Mar 2026 23:09:26"}, false},
		{"Saturday, 14-Mar-26 23:09:26 GMT", []string{"14-Mar-26 23:09:26"}, false},
		{"14-Mar-2026 23:09:26", []string{"14-Mar-2026 23:09:26"}, false},
		{"14 Mar 2026 23:09:26", []string{"14 Mar 2026 23:09:26"}, false},
		{"Mar 14 23:09:26 2026", []string{"Mar 14 23:09:26 2026"}, false},
		{"14 Mar 2026", []string{"14 Mar 2026"}, false}, {"14-Mar-2026", []string{"14-Mar-2026"}, false},
		{"Mar  7 2026", []string{"Mar  7 2026"}, false}, {"Mar 14, 2026", []string{"Mar 14, 2026"}, false},
		{"Sat, 7 Mar 2026 23:09:26 GMT", []string{"7 Mar 2026 23:09:26"}, false},
		{"Mar 7 23:09:26 2026", []string{"Mar 7 23:09:26 2026"}, false}, {"3/7/2026", []string{"3/7/2026"}, false},
		{"7 Mar 2026", []string{"7 Mar 2026"}, false}, {"Mar 7 2026", []string{"Mar 7 2026"}, false},
		{"Mar 7, 2026", []string{"Mar 7, 2026"}, false},
		{"seen 1773529766", []string{"1773529766"}, true}, {`W/"1773529766123"`, []string{"1773529766123"}, true},
		{"20260314", []string{"20260314"}, true},
		{"SN1773529766", nil, false}, {"0.1773529766", nil, false}, {"17735297661", nil, false}, {"1773529766Z", nil, false},
		{"A20260314", nil, false}, {"12026-03-14", nil, false}, {"2026-03-141", nil, false}, {"2026-13-14", nil, false},
		{"XSat Mar 14 23:09:26 2026", []string{"Mar 14 23:09:26 2026"}, false},
		{"00-00-5e-20-26-03", nil, false}, {"24.03.14", nil, false}, {"", nil, false},
	} {
		var got []string
		for _, f := range instant.Find(c.text) {
			got = append(got, c.text[f.At:f.End])
			if f.Loose != c.loose {
				t.Errorf("%q holds %q, loose %v", c.text, got, f.Loose)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q holds %q, want %q", c.text, got, c.want)
		}
	}
}

// A date whose time of day no form reads is not moved without it.
func TestMoveHalf(t *testing.T) {
	for _, v := range []string{"2026-03-14T23:09Z", "2026-03-14T23%3A09%3A26Z", "2026-03-14 23:09"} {
		found := instant.Find(v)
		if len(found) != 1 || !found[0].Day {
			t.Fatalf("%q holds %+v, want its date", v, found)
		}
		if to, ok := found[0].Move(v, 1000*time.Hour); ok {
			t.Errorf("the date of %q moved to %q", v, to)
		}
	}
}

func TestZone(t *testing.T) {
	at := time.Date(2026, 3, 14, 23, 9, 26, 0, time.UTC)
	for v, ahead := range map[string]time.Duration{"2026-03-14T23:09:26": 0, "2026-03-14T23:09:26Z": 0,
		"2026-03-14T23:09:26.5+05:30": 330 * time.Minute, "2026-03-14T23:09:26-0800": -8 * time.Hour} {
		if f, ok := instant.Whole(v); !ok || !f.Wall.Equal(at) || !f.Time.Equal(at.Add(-ahead)) {
			t.Errorf("%q reads as %v, the instant %v", v, f.Wall, f.Time)
		}
	}
}

func TestCount(t *testing.T) {
	for n, want := range map[float64]bool{0: false, 978307199: false, 978307200: true, 1773529766.5: true, 4133980799: true,
		4133980800: false, 4294967295: false, 2147483647: false, 1773529766123: true, -1773529766: false, 5e14: false} {
		if got := instant.Count(n); got != want {
			t.Errorf("%v counts to an instant: %v, want %v", n, got, want)
		}
	}
}

var seeds = []string{"2026-03-14T23:09:26Z", "2026-03-14T23:09:26,125-00:00", "2026-03-14 23:09:26", "20260314T230926Z",
	"Sat Mar  7 23:09:26 UTC 2026", "14-Mar-26", "1773529766123", "1773529766.5", "1970-01-01T00:12:00Z", "4294967295",
	"a 2026-03-14T23:09:26Z b 03/14/2026 c", "0000-00-00", "1e9", "2026-03-14T23%3A09%3A26Z"}

// A time that is moved comes back by the opposite move, and nothing but its digits and names changes.
func FuzzShift(f *testing.F) {
	for _, v := range seeds {
		f.Add(v, int32(5400))
		f.Add(v, int32(-3600000))
	}
	f.Fuzz(func(t *testing.T, v string, seconds int32) {
		by := time.Duration(seconds) * time.Second
		got, ok := instant.Shift(v, by)
		if got == v {
			return
		}
		was, read := instant.Whole(v)
		now, reread := instant.Whole(got)
		if was.Day {
			by = by.Truncate(day)
		}
		if !ok || !read || !reread || len(got) != len(v) || now.Time.Sub(was.Time) != by || now.Wall.Sub(was.Wall) != by {
			t.Fatalf("%q moved by %v became %q, %v", v, by, got, ok)
		}
	})
}

// The times found stand in order, apart and inside the text, and each reads the same alone.
func FuzzFind(f *testing.F) {
	for _, v := range seeds {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, text string) {
		end := 0
		for _, x := range instant.Find(text) {
			if x.At < end || x.End <= x.At || x.Tail < x.End || x.Tail > len(text) {
				t.Fatalf("%q holds a time at %d to %d, its tail to %d, after one that ends at %d", text, x.At, x.End, x.Tail, end)
			}
			end = x.Tail
			if alone, ok := instant.Whole(text[x.At:x.End]); !ok || !alone.Wall.Equal(x.Wall) {
				t.Fatalf("%q reads as %v in %q and as %v alone", text[x.At:x.End], x.Wall, text, alone.Wall)
			}
		}
	})
}
