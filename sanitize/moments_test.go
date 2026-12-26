// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/instant"
	"github.com/sineferro/roost/internal/rules"
)

// timesOf lists the times v holds, setting each to at first when at is not nil.
func timesOf(v reflect.Value, at *time.Time) (out []time.Time) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			out = timesOf(v.Elem(), at)
		}
	case reflect.Slice:
		for i := range v.Len() {
			out = append(out, timesOf(v.Index(i), at)...)
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			if at != nil {
				v.Set(reflect.ValueOf(*at))
			}
			return []time.Time{v.Interface().(time.Time)}
		}
		for i := range v.NumField() {
			out = append(out, timesOf(v.Field(i), at)...)
		}
	}
	return out
}

// TestCaptureMovesEveryTime pins that a shift moves every time of capture.json, one added to it later too, once each and
// not in the input, and that one never set or moved past the years a time is written in stays.
func TestCaptureMovesEveryTime(t *testing.T) {
	const by = 90 * time.Minute
	for _, c := range []struct{ at, want time.Time }{
		{time.Date(2026, 12, 8, 23, 0, 7, 5, time.UTC), time.Date(2026, 12, 9, 0, 30, 7, 5, time.UTC)},
		{time.Time{}, time.Time{}},
		{time.Date(9999, 12, 31, 23, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 23, 0, 0, 0, time.UTC)},
	} {
		var in capdir.Capture
		n := 0
		filled(t, reflect.ValueOf(&in).Elem(), &n)
		in.Sanitized = nil
		if got := timesOf(reflect.ValueOf(&in), &c.at); len(got) != 3 {
			t.Fatalf("capture.json holds %d times, want its start, its end and a run's start", len(got))
		}
		s := &sweeper{}
		s.build()
		p := &plan{sw: s, shift: by}
		for range 2 {
			out := p.capture(in, nil)
			for _, got := range timesOf(reflect.ValueOf(&out), nil) {
				if !got.Equal(c.want) || got.Location() != time.UTC {
					t.Errorf("%v moved by %v is %v, want %v in UTC", c.at, by, got, c.want)
				}
			}
		}
	}
}

// The names a shift goes by, stated here once more, so that one left out of the tables, or put into them, is told.
var (
	wantClock = "CoefficientUpdateTime CreateTime Created CreatedDate CreatedTime CreationTime DateTime EndTime " +
		"EstimatedCompletionTime EventTimestamp FirstOverflowTimestamp InstallDate LastOperationTime LastOverflowTimestamp " +
		"LastStateTime LastUpdated LifetimeStartDateTime LowestReadingTime Modified PeakReadingTime " +
		"PresentedPublicHostKeyTimestamp ReadingTime ReservationTime SensorResetTime SetPointUpdateTime StartTime Time Timestamp"
	wantSet = "AccountExpiration CalibrationTime ExpirationDate InitialStartTime MaintenanceWindowStartTime " +
		"PasswordExpiration ReleaseDate ServicedDate ValidNotAfter ValidNotBefore"
	wantDated = "date expires if-modified-since if-unmodified-since last-modified retry-after"
)

func TestMomentNames(t *testing.T) {
	props, err := rules.ShippedProperties()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what string
		got  map[string]bool
		want string
	}{{"clock", clockMembers, wantClock}, {"set", setMembers, wantSet}, {"header", datedHeaders, wantDated}} {
		if got := slices.Sorted(maps.Keys(c.got)); !slices.Equal(got, strings.Fields(c.want)) {
			t.Errorf("the %s names are %q, want %q", c.what, got, c.want)
		}
		for name := range c.got {
			if c.what != "header" && !props.Has(name) {
				t.Errorf("%s is no property of the DMTF schemas", name)
			}
		}
	}
}

// Each clock member's time moves, each date set by a person stays without a word, and so does an empty one.
func TestMomentMembers(t *testing.T) {
	const was, now = "2026-12-08T07:00:07Z", "2026-12-08T08:30:07Z"
	p := &plan{sw: &sweeper{}, shift: 90 * time.Minute}
	for name := range strings.FieldsSeq(wantClock) {
		if got, stays := p.memberMoment(name, was); got != now || stays {
			t.Errorf("%s became %q, told of %v", name, got, stays)
		}
		if setByPerson([]string{name}, []bool{false}) {
			t.Errorf("%s is taken for a date that a person set", name)
		}
	}
	for name := range strings.FieldsSeq(wantSet + " StartDateTime EndDateTime TotalTime") {
		if got, _ := p.memberMoment(name, was); got != was {
			t.Errorf("%s became %q", name, got)
		}
	}
	for name := range strings.FieldsSeq(wantDated) {
		if got, stays := p.headerMoment(strings.ToUpper(name), was); got != now || stays {
			t.Errorf("%s became %q, told of %v", name, got, stays)
		}
		if got, stays := p.headerMoment(name, ""); got != "" || stays {
			t.Errorf("an empty %s became %q, told of %v", name, got, stays)
		}
	}
	if got, stays := p.memberMoment("Created", ""); got != "" || stays {
		t.Errorf("an empty Created became %q, told of %v", got, stays)
	}
	if got, stays := p.memberMoment("Created", "soon"); got != "soon" || !stays {
		t.Errorf("a Created of no time became %q, told of %v", got, stays)
	}
}

// The times whose copies are looked for are bounded, and one that stays is none of them.
func TestMomentsBound(t *testing.T) {
	was := valueLimit
	valueLimit = 3
	defer func() { valueLimit = was }()
	m := newMoments(90 * time.Minute)
	for _, v := range []string{"2026-12-08T07:00:07Z", "2026-12-08T07:00:07.5Z", "Tue, 08 Dec 2026 07:00:07 GMT",
		"1970-01-01T00:12:00Z", "2026-12-08", "soon", "2026-12-08T09:00:07+01:00"} {
		if err := m.note(v); err != nil {
			t.Fatalf("%s: %v", v, err)
		}
	}
	if err := m.note("2026-12-08T07:00:08Z"); !errors.Is(err, errTooMany) {
		t.Errorf("a fourth time: %v, want it refused", err)
	}
}

// A body and a header past that bound are refused as they are read.
func TestMomentsBoundRead(t *testing.T) {
	base, err := rules.Embedded("base")
	if err != nil {
		t.Fatal(err)
	}
	c := newCollector(baseSet(t, base), nil)
	c.times = newMoments(time.Hour)
	was := valueLimit
	valueLimit = 1
	defer func() { valueLimit = was }()
	if _, err := c.scan(c.set, "", []byte(`{"Created": "2026-12-08T07:00:07Z"}`), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := c.scan(c.set, "", []byte(`{"Created": "2026-12-08T07:00:08Z"}`), 0); !errors.Is(err, errTooMany) {
		t.Errorf("a body with a second time: %v, want it refused", err)
	}
	c.times = newMoments(time.Hour)
	if err := c.header("Date", "Tue, 08 Dec 2026 07:00:07 GMT"); err != nil {
		t.Fatal(err)
	}
	if err := c.header("Date", "Tue, 08 Dec 2026 07:00:08 GMT"); !errors.Is(err, errTooMany) {
		t.Errorf("a header with a second time: %v, want it refused", err)
	}
}

// A text whose times are all noted keeps its length and holds each moved, and nothing else of it changes.
func FuzzMovedText(f *testing.F) {
	for _, v := range []string{"at 2026-12-08T07:00:07Z", "/Entries/2026-12-08T07%3A00%3A07+06:00/x",
		"2026-12-08T07%253A00%253A07Z", "1796713207 and 1796713207123", "Tue Dec  8 07:00:07 2026 to 2026-12-08T08:30:07Z",
		"20261208T070007Z.tar",
		"%32026-12-08", "?at=2026-12-08+07:00:07"} {
		f.Add(v)
	}
	const by = 90 * time.Minute
	f.Fuzz(func(t *testing.T, text string) {
		m := newMoments(by)
		view := unescapedView(text)
		for _, x := range instant.Find(view.text) {
			if err := m.note(view.text[x.At:x.End]); err != nil {
				t.Fatal(err)
			}
		}
		s := &sweeper{}
		s.addTimes(m)
		s.build()
		hits := s.timesIn(view.text)
		out, _, changed := s.pass(text, view, nil, false, false, new([]int))
		if changed != (len(hits) > 0) || !changed && out != text {
			t.Fatalf("%q with %d times became %q", text, len(hits), out)
		}
		now := unescapedView(out).text
		if len(now) != len(view.text) {
			t.Fatalf("%q became %q, of another length", text, out)
		}
		for _, h := range hits {
			was, _ := instant.Whole(view.text[h.at:h.end])
			is, ok := instant.Whole(now[h.at:h.end])
			if !ok || is.Wall.Sub(was.Wall) != by {
				t.Fatalf("%q became %q, whose time at %d is %v, want %v later", text, out, h.at, is.Wall, by)
			}
		}
	})
}
