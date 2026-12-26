// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/record"
	"github.com/sineferro/roost/internal/trace"
)

// clockBody holds every form in which a machine's clock is told, under names that say so and names that do not.
const clockBody = `{"@odata.type":"#Manager.v1_19_0.Manager","DateTime":"2026-12-08T13:00:07+06:00",` +
	`"DateTimeLocalOffset":"+06:00","LastResetTime":"2026-12-08T12:00:00Z",` +
	`"Report":{"Timestamp":"2026-12-08T07:00:06.250Z","MetricValues":[` +
	`{"Timestamp":"2026-12-08T07:00:05Z","MetricValue":"1"}]},"Session":{"CreatedTime":"2026-12-08T07:00:01Z"},` +
	`"Task":{"StartTime":1796713200,"EndTime":"2026-12-08T07:00:00"},` +
	`"Unset":{"Created":"1970-01-01T00:00:00Z","LastResetTime":"1970-01-01T00:00:00Z"},` +
	`"Doc":"{\"Created\":\"2026-12-08T07:00:02Z\"}","ReleaseDate":"2025-01-02T00:00:00Z",` +
	`"Certificate":{"ValidNotAfter":"2027-01-02T00:00:00Z"},"Uptime":{"Timestamp":"PT5M"},` +
	`"Description":"read at 2026-12-08T07:00:03Z"}`

// clockMoved is what 90 minutes make of clockBody.
var clockMoved = map[string]string{"/DateTime": "2026-12-08T14:30:07+06:00", "/DateTimeLocalOffset": "+06:00",
	"/LastResetTime": "2026-12-08T13:30:00Z", "/Report/Timestamp": "2026-12-08T08:30:06.250Z",
	"/Report/MetricValues/0/Timestamp": "2026-12-08T08:30:05Z", "/Session/CreatedTime": "2026-12-08T08:30:01Z",
	"/Task/StartTime": "1796718600", "/Task/EndTime": "2026-12-08T08:30:00",
	"/Unset/Created": "1970-01-01T00:00:00Z", "/Unset/LastResetTime": "1970-01-01T00:00:00Z",
	"/Doc": `{"Created":"2026-12-08T08:30:02Z"}`, "/ReleaseDate": "2025-01-02T00:00:00Z",
	"/Certificate/ValidNotAfter": "2027-01-02T00:00:00Z", "/Uptime/Timestamp": "PT5M",
	"/Description": "read at 2026-12-08T07:00:03Z"}

var clockHeaders = [][2]string{{"Content-Type", "application/json"}, {"Date", "Tue, 08 Dec 2026 23:00:07 GMT"},
	{"last-modified", "Tuesday, 08-Dec-26 22:59:00 GMT"}, {"Expires", "Thu, 01 Jan 1970 00:00:00 GMT"},
	{"Expires", "0"}, {"Retry-After", "120"}, {"Set-Cookie", "sid=a; Expires=Tue, 08 Dec 2026 23:30:00 GMT"},
	{"X-Built", "Tue, 08 Dec 2026 23:00:07 GMT"}, {"Date", "2026-12-08 23:00"}}

var headersMoved = []string{"application/json", "Wed, 09 Dec 2026 00:30:07 GMT", "Wednesday, 09-Dec-26 00:29:00 GMT",
	"Thu, 01 Jan 1970 00:00:00 GMT", "0", "120", "<redacted:44>", "Wed, 09 Dec 2026 00:30:07 GMT", "2026-12-08 23:00"}

const clockSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","Created":"2026-12-08T07:00:00Z"}`

func headerValues(hs [][2]string) (out []string) {
	for _, h := range hs {
		out = append(out, h[1])
	}
	return out
}

func reviewed(r wantReport, file string) (out []string) {
	for _, v := range r.Review {
		if v.File == file {
			out = append(out, v.Pointer)
		}
	}
	slices.Sort(out)
	return out
}

// reviewLines are the review's entries, sorted: file, pointer, and the count of one that stands for more.
func reviewLines(r wantReport) (out []string) {
	for _, v := range r.Review {
		line := v.File + " " + v.Pointer
		if v.Count > 0 {
			line += " " + fmt.Sprint(v.Count)
		}
		out = append(out, line)
	}
	slices.Sort(out)
	return out
}

func sorted(vs []string) []string { return slices.Sorted(slices.Values(vs)) }

func TestTimeShiftCapture(t *testing.T) {
	t.Parallel()
	const by = 90 * time.Minute
	in := small(t, func(c *capdir.Capture) {
		c.End = now.Add(5*time.Minute + 250*time.Millisecond)
		c.Skew = &capdir.Skew{MS: -880, Seq: 1}
		c.Runs = []capdir.Run{{Start: now, Stop: "signal"},
			{Start: now.Add(4 * time.Minute), GapMS: 60000, Stop: "complete", StaleLogout: []string{}}}
	}, served{managerURL, clockBody, clockHeaders}, jsonAt(shapeSchema, clockSchema))
	was := openCapture(t, in).Capture

	t.Run("moved", func(t *testing.T) {
		out, r := sanitized(t, in, testKey, "--time-shift", by.String())
		if r.code != 0 {
			t.Fatalf("exit %d (%q)", r.code, r.stderr)
		}
		d := openCapture(t, out)
		got := d.Capture
		if !got.Start.Equal(was.Start.Add(by)) || !got.End.Equal(was.End.Add(by)) || len(got.Runs) != 2 ||
			!got.Runs[0].Start.Equal(was.Runs[0].Start.Add(by)) || !got.Runs[1].Start.Equal(was.Runs[1].Start.Add(by)) {
			t.Errorf("the capture is of %v to %v, its runs %+v; want each time %v later", got.Start, got.End, got.Runs, by)
		}
		if got.Runs[1].GapMS != 60000 || got.Skew != nil {
			t.Errorf("gap %d and skew %+v, want the gap kept and no skew", got.Runs[1].GapMS, got.Skew)
		}
		if vs := headerValues(d.Requests[0].RespHeaders); !slices.Equal(vs, headersMoved) {
			t.Errorf("headers\n%q, want\n%q", vs, headersMoved)
		}
		body := bodyAt(t, d, 0)
		for ptr, want := range clockMoved {
			if v, ok := valueAt(body, ptr); !ok || fmt.Sprint(v) != want {
				t.Errorf("%s became %v, want %q", ptr, v, want)
			}
		}
		if got := bodyOf(t, d, 1); string(got) != clockSchema {
			t.Errorf("a schema, which stays as it is, became\n%s", got)
		}
		rep := reportOf(t, out)
		if got, want := reviewed(rep, "requests.jsonl"), []string{"/0/respHeaders/8/1"}; !slices.Equal(got, want) {
			t.Errorf("headers for review %q, want %q", got, want)
		}
		if got, want := reviewed(rep, "bodies/1.json"), []string{"/<match>/Timestamp", "/Description"}; !slices.Equal(got, want) {
			t.Errorf("members for review %q, want %q", got, want)
		}
		if v := runVerify(t, "--in", out); v.code != 0 {
			t.Errorf("verify exited %d (%q)", v.code, v.stderr)
		}
	})
	t.Run("kept", func(t *testing.T) {
		out, _ := sanitized(t, in, testKey)
		d := openCapture(t, out)
		if got := d.Capture; !got.Start.Equal(was.Start) || !got.End.Equal(was.End) || !reflect.DeepEqual(got.Runs, was.Runs) ||
			!reflect.DeepEqual(got.Skew, was.Skew) {
			t.Errorf("with no shift the capture is of %v to %v, its runs %+v", got.Start, got.End, got.Runs)
		}
		want := headerValues(clockHeaders)
		want[6] = headersMoved[6]
		if vs := headerValues(d.Requests[0].RespHeaders); !slices.Equal(vs, want) {
			t.Errorf("with no shift the headers are\n%q, want\n%q", vs, want)
		}
		if got := bodyOf(t, d, 0); string(got) != clockBody {
			t.Errorf("with no shift the body became\n%s", got)
		}
		if got := reportOf(t, out).Review; len(got) != 0 {
			t.Errorf("with no shift %+v is for review", got)
		}
	})
}

// A rule of the roost's for one of the members that a shift moves is applied, shift or not.
func TestTimeShiftRuled(t *testing.T) {
	t.Parallel()
	const at = "2026-12-08T07:00:00Z"
	r := roostWith(t, map[string]string{"acme": ruleHead +
		"properties:\n  - {property: Created, action: replace, class: serial}\n"})
	in := small(t, nil, jsonAt(sys, classify("Created", at)))
	kept, _ := sanitized(t, in, testKey, "--roost", r, "--rules", "acme")
	moved, _ := sanitized(t, in, testKey, "--roost", r, "--rules", "acme", "--time-shift", "90m")
	want := stringAt(t, bodyFor0(t, kept, sys), "/Created")
	if got := stringAt(t, bodyFor0(t, moved, sys), "/Created"); want == at || got != want {
		t.Errorf("Created became %q under a shift and %q without, want the one pseudonym", got, want)
	}
}

func TestTimeShiftTrace(t *testing.T) {
	t.Parallel()
	const date, moved = "Tue, 08 Dec 2026 23:00:07 GMT", "Wed, 09 Dec 2026 00:30:07 GMT"
	line := withHeaders(get(managerURL, 200, "application/json", clockBody, "If-Modified-Since", date), "Date", date,
		"Retry-After", date, "Date", "yesterday", "X-Rv-Built", "1796713999")
	at := get("/rv/2026-12-07T07:00:07Z", 200, "application/json", `{}`)
	schema := get(shapeSchema, 200, "application/json", clockSchema)
	line.line.RespHeaders.RetryAfter = date
	line.line.Interim = []trace.Interim{{Status: 103, Headers: fields("Date", date)}}
	line.line.Trailers = fields("Last-Modified", date)
	for _, c := range []struct {
		by     time.Duration
		want   string
		body   string
		review []string
	}{{0, date, "2026-12-08T13:00:07+06:00", nil}, {90 * time.Minute, moved, clockMoved["/DateTime"],
		[]string{"trace/trace.jsonl /2", "trace/trace.jsonl /2",
			"trace/trace.jsonl /4", "trace/bodies/1.resp /Description",
			"trace/bodies/1.resp /<match>/Timestamp"}}} {
		dir := handTrace(t, handHost, []handLine{line, at, schema}, "", &trace.Gap{Lost: 1, From: 1, To: 2})
		r, out := sanitizeHand(t, dir, testKey, "--time-shift", c.by.String())
		if r.code != 0 {
			t.Fatalf("exit %d (%q)", r.code, r.stderr)
		}
		tr := readTraced(t, out)
		if !tr.Header.Start.Equal(now.Add(c.by)) {
			t.Errorf("shift %v: the trace starts at %v, want %v", c.by, tr.Header.Start, now.Add(c.by))
		}
		_, l := tracedLine(t, tr, "GET", managerURL, 1)
		for what, got := range map[string]trace.Text{"If-Modified-Since": l.ReqHeaderList[0].Value,
			"Date":        l.RespHeaderList[1].Value,
			"Retry-After": l.RespHeaderList[2].Value, "the flagged Retry-After": l.RespHeaders.RetryAfter,
			"an interim answer's Date": l.Interim[0].Headers[0].Value, "a trailer": l.Trailers[0].Value} {
			if string(got) != c.want {
				t.Errorf("shift %v: %s is %q, want %q", c.by, what, got, c.want)
			}
		}
		if got := l.RespHeaderList[3].Value; got != "yesterday" {
			t.Errorf("shift %v: a Date that is none became %q", c.by, got)
		}
		if v := stringAt(t, decoded(t, sideOf(t, out, l.RespBody)), "/DateTime"); v != c.body {
			t.Errorf("shift %v: DateTime is %q, want %q", c.by, v, c.body)
		}
		if recs := strings.Join(recordsOf(t, out), "\n"); !strings.Contains(recs, `"From":1,"To":2`) &&
			!strings.Contains(recs, `"from":1,"to":2`) {
			t.Errorf("shift %v: the gap moved: %s", c.by, recs)
		}
		if got := reviewLines(reportAt(t, out)); !slices.Equal(got, sorted(c.review)) {
			t.Errorf("shift %v: %q for review, want %q", c.by, got, c.review)
		}
		_, l = tracedLine(t, tr, "GET", shapeSchema, 1)
		if got := string(sideOf(t, out, l.RespBody)); got != clockSchema {
			t.Errorf("shift %v: a schema became %s", c.by, got)
		}
		var said bytes.Buffer
		if err := record.Verify(t.Context(), record.Env{Stdout: &said, Stderr: &said}, nil, []string{out}); err != nil {
			t.Errorf("shift %v: record verify: %v (%s)", c.by, err, &said)
		}
	}
}

// bodyText is the body served at url, as the output holds it.
func bodyText(t *testing.T, out, url string) string { return string(bodyFor(t, out, url)) }

// A log entry's time stands in its name, its links, its texts, its attachment and its tag, in several forms, and each copy
// moves in its own form, so that a link still leads to what it led to.
func TestTimeShiftCopies(t *testing.T) {
	t.Parallel()
	const (
		entries   = "/redfish/v1/Systems/1/LogServices/Log/Entries"
		was, now2 = "2026-12-08T07:00:07+06:00", "2026-12-08T08:30:07+06:00"
	)
	entry := func(at, day, clock, epoch, tag string) string {
		return `{"@odata.id":"` + entries + `/` + at + `","@odata.etag":"W/\"` + tag + `\"","Id":"` + at + `",` +
			`"Name":"Entry ` + at +
			`","Created":"` + at + `","Message":"at ` + day + ` ` + clock + ` and ` + epoch + `","MessageArgs":["` + at +
			`"],"AdditionalDataURI":"/dump/` + strings.NewReplacer("-", "", ":", "").Replace(at) + `.tar",` +
			`"Seen":` + epoch + `}`
	}
	// 2026-12-08T01:00:07Z is 1796691607.
	in := handmade(t, []reply{
		page(entries, 200, "application/json", `{"Members":[{"@odata.id":"`+entries+`/`+was+`"}],"Members@odata.count":1}`),
		{entries + "/" + was, 200, [][2]string{{"Content-Type", "application/json"}, {"ETag", `W/"1796691607"`}},
			entry(was, "2026-12-08", "01:00:07", "1796691607", "1796691607")},
		page(entries+"/2026-12-08T07%3A00%3A07+06:00", 200, "application/json", `{}`),
	}, fetched(entries, "/Members/0/@odata.id", entries+"/"+was))
	out, r := sanitized(t, in, testKey, "--keep-logs", "--time-shift", "90m")
	if r.code != 0 {
		t.Fatalf("exit %d (%q), findings %+v", r.code, r.stderr, reportOf(t, out).Findings)
	}
	d := openCapture(t, out)
	if got := []string{d.Requests[1].URL, d.Requests[2].URL, d.Links[0].Raw, d.Links[0].Key}; !slices.Equal(got, []string{
		entries + "/" + now2, entries + "/2026-12-08T08%3A30%3A07+06:00", entries + "/" + now2, entries + "/" + now2}) {
		t.Errorf("the entry's URLs and links became %q", got)
	}
	want := entry(now2, "2026-12-08", "02:30:07", "1796697007", "1796697007")
	if got := string(bodyOf(t, d, 1)); got != want {
		t.Errorf("the entry became\n%s, want\n%s", got, want)
	}
	if got := headerValues(d.Requests[1].RespHeaders)[1]; got != `W/"1796697007"` {
		t.Errorf("the entry's tag became %q", got)
	}
	if got := stringAt(t, decoded(t, bodyOf(t, d, 0)), "/Members/0/@odata.id"); got != entries+"/"+now2 {
		t.Errorf("the member link became %q", got)
	}
	if got := reviewLines(reportOf(t, out)); len(got) != 0 {
		t.Errorf("%q is for review, want nothing left", got)
	}

	t.Run("a copy in another zone, or with none, is one of the same instant", func(t *testing.T) {
		const body = `{"Created":"2026-12-08T%02d:%02d:07Z",` +
			`"Description":"at 2026-12-08T%02d:%02d:07+01:00, 2026-12-08 %02d:%02d:07"}`
		out, r := sanitized(t, small(t, nil, jsonAt(sys, fmt.Sprintf(body, 7, 0, 8, 0, 7, 0))), testKey, "--time-shift", "90m")
		if got, want := bodyText(t, out, sys), fmt.Sprintf(body, 8, 30, 9, 30, 8, 30); r.code != 0 || got != want {
			t.Errorf("exit %d, the body became\n%s, want\n%s", r.code, got, want)
		}
	})
	t.Run("in a member's name it stays, and is listed, as is a date alone", func(t *testing.T) {
		const body = `{"Created":"%s","Oem":{"2026-12-08T07:00:07Z":{"Id":1},"of 2026-12-07":{"Id":1}}}`
		out, r := sanitized(t, small(t, nil, jsonAt(sys, fmt.Sprintf(body, "2026-12-08T07:00:07Z"))), testKey,
			"--time-shift", "90m")
		if got, want := bodyText(t, out, sys), fmt.Sprintf(body, "2026-12-08T08:30:07Z"); r.code != 0 || got != want {
			t.Errorf("exit %d, the body became\n%s, want\n%s", r.code, got, want)
		}
		if got := reviewLines(reportOf(t, out)); !slices.Equal(got, []string{"bodies/1.json /Oem/<match> 2"}) {
			t.Errorf("%q for review, want both names in one", got)
		}
	})
	t.Run("a time that moves onto another is moved once", func(t *testing.T) {
		const a, b, c = "2026-12-08T07:00:07Z", "2026-12-08T08:30:07Z", "2026-12-08T10:00:07Z"
		inner := func(x, y string) string {
			return `{"Created":"` + x + `","Modified":"` + y + `","Description":"` + x + ` to ` + y +
				`","Doc":"{\"Created\":\"` + x + `\"}"}`
		}
		doc := jsonAt(sys, inner(a, b))
		doc.headers = append(doc.headers, [2]string{"Date", "Tue, 08 Dec 2026 07:00:07 GMT"},
			[2]string{"Date", "Tue, 08 Dec 2026 08:30:07 GMT"})
		out, r := sanitized(t, small(t, nil, doc), testKey, "--time-shift", "90m")
		if got := bodyText(t, out, sys); r.code != 0 || got != inner(b, c) {
			t.Errorf("exit %d, the body became\n%s, want\n%s", r.code, got, inner(b, c))
		}
		if got := headerValues(openCapture(t, out).Requests[0].RespHeaders)[1:]; !slices.Equal(got,
			[]string{"Tue, 08 Dec 2026 08:30:07 GMT", "Tue, 08 Dec 2026 10:00:07 GMT"}) {
			t.Errorf("the dates became %q", got)
		}
	})
}

// What tells of a clock that was never set, or of no time at all, and the dates that people set stay without a word.
func TestTimeShiftKeeps(t *testing.T) {
	t.Parallel()
	const body = `{"DateTime":"1970-01-01T00:12:00Z","Created":"1970-01-01T05:42:00+05:30","Modified":"2000-01-01T00:00:07Z",` +
		`"CreatedTime":720,"StartTime":4294967295,"EndTime":0,"LastUpdated":"0001-01-01T00:00:00Z","LastStateTime":"",` +
		`"Time":4200000000000,` +
		`"CreateTime":946684807,"LastResetTime":"2000-01-01T00:00:00Z","Note":"since 1970-01-01T00:12:00Z",` +
		`"DaylightSavingTime":{"StartDateTime":"2026-03-08T02:00:00-06:00","EndDateTime":"2026-11-01T02:00:00-06:00"},` +
		`"ReleaseDate":"2026-12-08T07:00:07Z","ValidNotAfter":"2026-12-08T07:00:07Z"}`
	headers := [][2]string{{"Content-Type", "application/json"}, {"Date", "Thu, 01 Jan 1970 00:12:00 GMT"},
		{"Last-Modified", "Sat, 01 Jan 2000 00:00:07 GMT"}, {"Expires", "Mon, 01 Jan 0001 00:00:00 GMT"}, {"ETag", `"rv1"`},
		{"Date", ""}}
	clock := jsonAt(sys, `{"Created":"2026-12-08T07:00:07Z"}`)
	for _, by := range []string{"90m", "-1000h"} {
		out, r := sanitized(t, small(t, func(c *capdir.Capture) {
			c.Start = time.Date(1970, 1, 1, 0, 12, 0, 0, time.UTC)
		}, served{managerURL, body, headers}, clock), testKey, "--time-shift", by)
		if r.code != 0 {
			t.Fatalf("exit %d (%q)", r.code, r.stderr)
		}
		if got := bodyText(t, out, managerURL); got != body {
			t.Errorf("shift %s: the body became\n%s", by, got)
		}
		d := openCapture(t, out)
		if got := d.Requests[0].RespHeaders; !slices.Equal(got, headers) {
			t.Errorf("shift %s: the headers became %q", by, got)
		}
		if got := d.Capture.Start; got.Year() != 1970 || got.Minute() != 12 {
			t.Errorf("shift %s: a start of an unset clock became %v", by, got)
		}
		if got := reviewLines(reportOf(t, out)); len(got) != 0 {
			t.Errorf("shift %s: %q for review, want nothing", by, got)
		}
	}
}

// Dates that nothing moves are listed, once for a member of a body with their count, where they may be of a set clock.
func TestTimeShiftLists(t *testing.T) {
	t.Parallel()
	const at, text = "2026-12-08T07:00:07Z", "text/plain"
	body := `{"Oem":{"Rv":{"RvStamp":"` + at + `","RvClock":1796713207,"RvCount":1796713207,"RvCode":"4001796713"}},` +
		`"EventTimestamp":"soon","LastResetTime":"soon","ProductionDate":"2021-03-04",` +
		`"Actions":{"Rv":"{\"Purpose\":\"since ` + at + `\"}"},"Members":[` +
		strings.TrimSuffix(strings.Repeat(`{"Description":"seen `+at+`"},`, 40), ",") + `],` +
		`"Schedule":{"StartDateTime":"` + at + `"},"Name":"since 1999-12-08T07:00:07Z"}`
	headers := [][2]string{{"Content-Type", "application/json"}, {"Warning", `110 - "stale" "Tue, 08 Dec 2026 07:00:07 GMT"`},
		{"Sunset", "Tue, 08 Dec 2026 07:00:07 GMT"}, {"Content-Disposition", "attachment; filename=dump_20261208.tgz"},
		{"X-Rv-Built", "1796713207"}, {"X-Rv-Year", "1999-12-08"}, {"Date", "Tue, 8 Dec 2026 07:00:07"}}
	in := small(t, nil, served{sys, body, headers},
		served{"/rv/status", "up since 1796713207\n", [][2]string{{"Content-Type", text}}})
	out, r := sanitized(t, in, testKey, "--time-shift", "1h")
	if r.code != 1 { // a text has a finding of its own
		t.Fatalf("exit %d (%q)", r.code, r.stderr)
	}
	want := []string{"bodies/1.json /Actions/<match>", "bodies/1.json /EventTimestamp",
		"bodies/1.json /LastResetTime", "bodies/1.json /Members/0/Description 40",
		"bodies/1.json /Oem/<match>/<match>", "bodies/1.json /Oem/<match>/<match>", "bodies/1.json /ProductionDate",
		"bodies/1.json /Schedule/StartDateTime", "bodies/2.txt ", "requests.jsonl /0/respHeaders/1/1",
		"requests.jsonl /0/respHeaders/2/1", "requests.jsonl /0/respHeaders/3/1", "requests.jsonl /0/respHeaders/4/1",
		"requests.jsonl /0/respHeaders/6/1"}
	if got := reviewLines(reportOf(t, out)); !slices.Equal(got, want) {
		t.Errorf("for review\n%q, want\n%q", got, want)
	}
	if got := bodyText(t, out, sys); got != body {
		t.Errorf("the body became\n%s", got)
	}
	kept, _ := sanitized(t, in, testKey)
	if got := reviewLines(reportOf(t, kept)); len(got) != 0 {
		t.Errorf("with no shift %q is for review", got)
	}
}

// A tag that may be made of a Last-Modified goes with it, unless a condition or the body names it.
func TestTimeShiftTags(t *testing.T) {
	t.Parallel()
	const stamp, moved, epoch = "Tue, 08 Dec 2026 07:00:07 GMT", "Tue, 08 Dec 2026 08:30:07 GMT", "Thu, 01 Jan 1970 00:00:00 GMT"
	with := func(url, body, modified, tag string) handLine {
		return withHeaders(get(url, 200, "application/json", body), "Last-Modified", modified, "ETag", tag)
	}
	lines := []handLine{with("/rv/a", `{"Id":"rvtag1"}`, stamp, `"rvtag1"`),
		with("/rv/b", `{"@odata.etag":"W/\"rvtag2\""}`, stamp, `"rvtag2"`),
		with("/rv/c", `{}`, stamp, `"rvtag3"`), get("/rv/c", 200, "application/json", `{}`, "If-None-Match", `"rvtag3"`),
		withHeaders(with("/rv/d", `{}`, epoch, `"rvtag4"`), "Date", stamp)}
	for i := range lines {
		lines[i].line.RespHeaders.ETag = i != 3
	}
	want := map[string]string{"/rv/a": "", "/rv/b": `"rvtag2"`, "/rv/c": `"rvtag3"`, "/rv/d": `"rvtag4"`}
	tagOf := func(hs [][2]string) (tag string) {
		for _, h := range hs {
			if h[0] == "ETag" {
				tag = h[1]
			}
		}
		return tag
	}
	r, traced := sanitizeHand(t, handTrace(t, handHost, lines, "", nil), testKey, "--time-shift", "90m")
	if r.code != 0 {
		t.Fatalf("exit %d (%q)", r.code, r.stderr)
	}
	tr := readTraced(t, traced)
	for url, tag := range want {
		_, l := tracedLine(t, tr, "GET", url, 1)
		var hs [][2]string
		for _, f := range l.RespHeaderList {
			hs = append(hs, [2]string{string(f.Name), string(f.Value)})
		}
		if got := tagOf(hs); got != tag || l.RespHeaders.ETag != (tag != "") {
			t.Errorf("in the trace the tag of %s became %q, want %q", url, got, tag)
		}
		if !slices.Contains(headerValues(hs), moved) {
			t.Errorf("in the trace the headers of %s are %q", url, hs)
		}
	}
	rep := reportAt(t, traced)
	if got := reviewLines(rep); !slices.Equal(got, []string{"trace/trace.jsonl /3 2"}) {
		t.Errorf("of the trace %q is for review", got)
	}
	if got := fmt.Sprint(rep.DroppedETags); got != "[{/rv/a}]" {
		t.Errorf("the trace's dropped tags are %s", got)
	}

	var rs []served
	for _, l := range lines {
		var hs [][2]string
		for _, f := range l.line.RespHeaderList {
			hs = append(hs, [2]string{string(f.Name), string(f.Value)})
		}
		rs = append(rs, served{string(l.line.RawPath), string(l.resp), hs})
	}
	out, r := sanitized(t, small(t, nil, rs...), testKey, "--time-shift", "90m")
	want["/rv/c"] = "" // no request of this capture names it
	d := openCapture(t, out)
	for i, l := range d.Requests {
		if got := tagOf(l.RespHeaders); i != 3 && got != want[l.URL] {
			t.Errorf("exit %d, the tag of %s became %q, want %q", r.code, l.URL, got, want[l.URL])
		}
	}
	rep = reportOf(t, out)
	if got := reviewLines(rep); !slices.Equal(got, []string{"requests.jsonl /1/respHeaders/2/1"}) {
		t.Errorf("of the capture %q is for review", got)
	}
	if got := fmt.Sprint(rep.DroppedETags); got != "[{/rv/a} {/rv/c}]" {
		t.Errorf("the capture's dropped tags are %s", got)
	}
}

// The parts of a multipart body, their headers and an answer's text are taken as whole ones are.
func TestTimeShiftParts(t *testing.T) {
	t.Parallel()
	const parts = "--b\r\nContent-Type: application/json\r\n\r\n%s\r\n--b\r\nContent-Type: text/plain\r\n\r\n%s\r\n--b--\r\n"
	line := sent("POST", "/redfish/v1/UpdateService/upload", "multipart/form-data; boundary=b",
		fmt.Sprintf(parts, `{"Created":"2026-12-08T07:00:07Z"}`, "at 2026-12-08 07:00:07, not 2026-12-07 07:00:07"),
		202, "application/json",
		`{"StartTime":"2026-12-08T07:00:08Z"}`)
	r, out := sanitizeHand(t, handTrace(t, handHost, []handLine{line}, "", nil), testKey, "--time-shift", "90m")
	_, l := tracedLine(t, readTraced(t, out), "POST", "/redfish/v1/UpdateService/upload", 1)
	want := fmt.Sprintf(parts, `{"Created":"2026-12-08T08:30:07Z"}`, "at 2026-12-08 08:30:07, not 2026-12-07 07:00:07")
	if got := string(sideOf(t, out, l.ReqBody)); r.code != 1 || got != want { // the text part is a finding
		t.Errorf("exit %d (%q), the parts became\n%s, want\n%s", r.code, r.stderr, got, want)
	}
	if got := reviewLines(reportAt(t, out)); len(got) != 1 || !strings.HasPrefix(got[0], "trace/bodies/1.req /") {
		t.Errorf("%q for review, want the part's own", got)
	}
}

// The inputs whose times are not moved list them: one entry for a file of a machine's tools, one for each metric.
func TestTimeShiftOtherInputs(t *testing.T) {
	t.Parallel()
	shift := []string{"--time-shift", "90m"}
	out, r := sanitized(t, ipmiDir(t, map[string]string{
		"sel": "   1 | 12/08/2026 | 07:00:07 | Fan 1 #0x31 | Lower Critical | Asserted\n" +
			"   2 | 12/08/2026 | 07:00:09 | Fan 1 #0x31 | Lower Critical | Deasserted\n" +
			"   3 | 01/01/1970 | 00:12:00 | Fan 2 #0x32 | Ok | Asserted\n",
		"fru":     "FRU Device Description : Builtin FRU Device (ID 0)\n Board Mfg Date        : Tue Dec  8 07:00:00 2026\n",
		"mc-info": "Device ID                 : 32\n"}), testKey, shift...)
	if got := reviewLines(reportOf(t, out)); r.code != 0 || !slices.Equal(got, []string{"fru /1", "sel /0 2"}) {
		t.Errorf("exit %d (%q), of the dumps %q is for review", r.code, r.stderr, got)
	}

	dir := inbandDir(t)
	writtenFile(t, dir+"/dmidecode", []byte(inbandDMI+"BIOS Information\n\tRelease Date: 12/08/2026\n"))
	out, r = sanitized(t, dir, testKey, shift...)
	if got := reviewLines(reportOf(t, out)); r.code != 0 || !slices.Equal(got, []string{"dmidecode /7"}) {
		t.Errorf("exit %d (%q), of the in-band output %q is for review", r.code, r.stderr, got)
	}

	prom := "# TYPE rv_boot_time_seconds gauge\nrv_boot_time_seconds{gpu=\"0\"} 1.796713207e+09\n" +
		"rv_boot_time_seconds{gpu=\"1\"} 1.796713208e+09\n# TYPE rv_bytes gauge\nrv_bytes 1796713207\n" +
		"rv_bytes 5 1796713207123\n" +
		"# TYPE rv_info gauge\nrv_info{built=\"2026-12-08T07:00:07Z\",rv_stamp=\"1796713207\"} 1\n"
	parent := t.TempDir()
	metrics, report := parent+"/"+partMetrics, parent+"/report.json"
	r = runTraced(t, append([]string{"--metrics", writeTemp(t, partMetrics, prom), "--metrics-out", metrics,
		"--key", keyFile(t, testKey),
		"--report", report}, shift...)...)
	if got := string(readFile(t, metrics)); r.code != 0 || got != prom {
		t.Errorf("exit %d (%q), the metrics became\n%s", r.code, r.stderr, got)
	}
	if got := reviewLines(reportAt(t, metrics)); !slices.Equal(got,
		[]string{"metrics.prom /2 2", "metrics.prom /6", "metrics.prom /8", "metrics.prom /8"}) {
		t.Errorf("of the metrics %q is for review", got)
	}
}

// The identity map tells no time, nor the shift, and a run that takes one moves its own times.
func TestTimeShiftMap(t *testing.T) {
	t.Parallel()
	const body = `{"SerialNumber":"SN-RV-00071","CreateTime":"SN-RV-00071","Created":"2026-12-08T07:00:07Z",` +
		`"ProductionDate":"2026-01-08T07:00:07Z"}`
	in, dir := small(t, nil, jsonAt(sys, body)), t.TempDir()+"/map"
	first, _ := sanitized(t, in, testKey, "--emit-map", dir, "--time-shift", "90m")
	_, lines := identityMapOf(t, dir)
	for _, l := range lines {
		if strings.Contains(l.Original+l.Pseudonym, "2026") || l.Class == "timestamp" {
			t.Errorf("the map holds %+v", l)
		}
	}
	second, r := sanitized(t, in, testKey, "--map-in", dir, "--time-shift", "90m")
	if a, b := bodyText(t, first, sys), bodyText(t, second, sys); r.code != 0 || strings.Contains(a, "SN-RV") || a != b ||
		!strings.Contains(a, "2026-12-08T08:30:07Z") ||
		!strings.Contains(a, "2026-01-08T08:30:07Z") {
		t.Errorf("exit %d, the body became\n%s, and with the map\n%s", r.code, a, b)
	}
}

func TestTimeShiftWholeSeconds(t *testing.T) {
	t.Parallel()
	in := small(t, nil, jsonAt(sys, `{}`))
	for by, want := range map[string]int{"1500ms": 2, "1s1ns": 2, "2s": 0} {
		r := runSanitize(t, "--in", in, "--out", t.TempDir()+"/out", "--key", keyFile(t, testKey), "--time-shift", by)
		if r.code != want || want == 2 && !strings.Contains(r.stderr, "whole seconds") {
			t.Errorf("a shift of %s: exit %d (%q), want %d", by, r.code, r.stderr, want)
		}
	}
}

// What an output or a report left with findings tells of the time is moved or hidden too.
func TestTimeShiftLeftovers(t *testing.T) {
	t.Parallel()
	const entries = "/redfish/v1/Systems/1/LogServices/Log/Entries"
	in := small(t, nil, jsonAt(sys, `{"Password":"Rv7pw3secret","Oem":{"qRv7pw3secretz":1}}`),
		jsonAt(entries, `{"@odata.type":"#LogEntryCollection.LogEntryCollection",`+
			`"Members":[{"@odata.id":"`+entries+`/2026-12-08T07:00:07Z"}]}`),
		jsonAt(entries+"/2026-12-08T07:00:07Z", `{"@odata.type":"#LogEntry.v1_16_0.LogEntry","Created":"2026-12-08T07:00:07Z"}`),
		jsonAt(entries+"/2026-12-08T07%3A00%3A08Z/Sub", `{"@odata.type":"#LogEntry.v1_16_0.LogEntry"}`))
	out, r := sanitized(t, in, testKey, "--time-shift", "90m")
	if r.code != 1 {
		t.Fatalf("exit %d (%q), want 1 for the name that holds the password", r.code, r.stderr)
	}
	want := now.Add(90 * time.Minute).UTC().Format(time.RFC3339)
	if got := string(readFile(t, out+"/UNSANITIZED")); !strings.Contains(got, want) {
		t.Errorf("the marker is %q, want its time at %s", got, want)
	}
	if got := fmt.Sprint(reportOf(t, out).Drops); strings.Contains(got, "2026") || strings.Contains(got, "3A") ||
		!strings.Contains(got, "Entries/<match>/") {
		t.Errorf("the report's drops are %s", got)
	}
}
