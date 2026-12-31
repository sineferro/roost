// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/format/seriesfile"
	"github.com/sineferro/roost/internal/heard"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/start/importer"
	"github.com/sineferro/roost/testing/authortest"
)

const (
	seriesLog  = "/redfish/v1/Systems/1/LogServices/Events/Entries"
	seriesOne  = "/redfish/v1/Chassis/1/Sensors/T1"
	seriesHead = "apiVersion: roost/v1\nkind: Series\ncaptures:\n"
)

// unverified lets a capture that a test has changed pass for one that verifies.
func unverified(t *testing.T) {
	was := verifyReport
	t.Cleanup(func() { verifyReport = was })
	verifyReport = func(sanitize.Output) (sanitize.Verdict, error) { return sanitize.Verdict{}, nil }
}

// answer is a body that a capture of a series holds at a path.
type answer struct{ at, body string }

// logged is the log as a BMC that writes its entries into the collection answers it, with the texts given, oldest first.
func logged(texts ...string) answer {
	var members []string
	for i, text := range texts {
		members = append(members, fmt.Sprintf(`{"@odata.id":"%s/%d","@odata.type":"#LogEntry.v1_9_0.LogEntry","Severity":"OK",`+
			`"Created":"2026-01-01T00:00:%02dZ","Message":%q}`, seriesLog, i, i, text))
	}
	return answer{seriesLog, logOf(len(texts), members...)}
}

func logOf(count int, members ...string) string {
	return fmt.Sprintf(`{"@odata.id":%q,"@odata.type":"#LogEntryCollection.LogEntryCollection",`+
		`"Members@odata.count":%d,"Members":[%s]}`, seriesLog, count, strings.Join(members, ","))
}

func heat(reading, health string) answer {
	return answer{seriesOne, `{"@odata.id":"` + seriesOne + `","@odata.type":"#Sensor.v1_2_0.Sensor",` +
		`"Name":"FAN 1 TEMP","Reading":` + reading +
		`,"Thresholds":{"UpperCritical":{"Reading":90}},"Status":{"Health":"` + health + `"}}`}
}

// seriesOf is a roost, and a directory with a series of a capture of each list of answers: two at rest, then the rounds of a
// trouble of two steps.
func seriesOf(t *testing.T, captures ...[]answer) (roost, dir string) {
	t.Helper()
	roost, dir = authortest.Empty(t), t.TempDir()
	text := seriesHead
	for i, answers := range captures {
		name := fmt.Sprintf("c%d", i)
		authortest.Capture(t, roost, "plain", name)
		for _, a := range answers {
			grow(t, roost, name, a.at, a.body)
		}
		for _, end := range []string{"", ".sanitize-report.json"} {
			if err := os.Rename(filepath.Join(roost, roostdir.SanitizedDir, name+end), filepath.Join(dir, name+end)); err != nil {
				t.Fatal(err)
			}
		}
		if text += "  - {dir: " + name; i > 1 {
			text += fmt.Sprintf(", trouble: hot, round: %d, step: %d, signal: fan1.temp, value: %q", i/2, i%2+1,
				[]string{"95", "40"}[i%2])
		}
		text += "}\n"
	}
	write(t, dir, seriesfile.Name, text)
	return roost, dir
}

// hotRounds are the answers of a series of two rounds, in which the BMC says that a fan got hot and that it cooled.
func hotRounds() [][]answer {
	said := []string{"up"}
	calm := []answer{logged(said...), heat("40.0", "OK")}
	out := [][]answer{calm, calm}
	for range 2 {
		said = append(said, "FAN_1_TEMP over 90.00")
		out = append(out, []answer{logged(said...), heat("95.0", "Critical")})
		said = append(said, "FAN_1_TEMP under 90.00")
		out = append(out, []answer{logged(said...), heat("40.0", "OK")})
	}
	return out
}

func TestSeries(t *testing.T) {
	unverified(t)
	was := maxCaptures
	t.Cleanup(func() { maxCaptures = was })
	maxCaptures = 2 // which bounds a run over a roost's captures, and no series
	roost, dir := seriesOf(t, hotRounds()...)
	r, err := Series(Request{Roost: roost}, dir)
	if err != nil {
		t.Fatal(err)
	}
	const want = "rest captures 2, entries 0 in 0 shapes, restless sensors 0\n" +
		"hot said, rounds 2\n" +
		"hot followed - " + seriesOne + "\n" +
		"hot entry 1 " + seriesLog + "\n" +
		"hot entry 2 " + seriesLog + "\n" +
		"hot change 1 " + seriesOne + "#/Status/Health \"OK\" to \"Critical\"\n" +
		"hot change 2 " + seriesOne + "#/Status/Health \"Critical\" to \"OK\"\n"
	if got := SeriesText(r.Result); got != want {
		t.Fatalf("got\n%swant\n%s", got, want)
	}
	if got := r.Troubles[0].Entries[0].Message; got != "FAN_1_TEMP over {upper-critical:2}" {
		t.Errorf("the first entry is %q", got)
	}
}

// A part that is pulled may leave its sensor there with no reading, and healthy: that is a change too.
func TestSeriesReadingGone(t *testing.T) {
	unverified(t)
	calm, out := []answer{logged(), heat("40.0", "OK")}, []answer{logged(), heat("null", "OK")}
	roost, dir := seriesOf(t, calm, calm, out, calm, out, calm)
	r, err := Series(Request{Roost: roost}, dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []heard.Changed{{Step: 1, At: seriesOne + "#/Reading", Was: heard.Given, Is: heard.NoReading},
		{Step: 2, At: seriesOne + "#/Reading", Was: heard.NoReading, Is: heard.Given}}
	if got := r.Troubles[0]; got.Verdict != heard.Said || !slices.Equal(got.Changes, want) {
		t.Errorf("%s with %+v, want said with %+v", got.Verdict, got.Changes, want)
	}
}

func TestSeriesRefused(t *testing.T) {
	unverified(t)
	edit := func(rel, old, text string) func(*testing.T, string) {
		return func(t *testing.T, dir string) { authortest.Edit(t, dir, rel, old, text) }
	}
	for name, c := range map[string]struct {
		change func(t *testing.T, dir string)
		want   error
	}{
		"with no file": {func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, seriesfile.Name)); err != nil {
				t.Fatal(err)
			}
		}, ErrSeries},
		"whose file is none":  {edit(seriesfile.Name, "kind: Series", "kind: Sequel"), ErrSeries},
		"with a capture gone": {edit(seriesfile.Name, "dir: c1", "dir: c9"), ErrCapture},
		"with a marked one": {func(t *testing.T, dir string) { write(t, dir, "c1/UNSANITIZED", "raw\n") },
			importer.ErrUnsanitized},
		"in a marked directory": {func(t *testing.T, dir string) { write(t, dir, "UNSANITIZED", "raw\n") },
			importer.ErrUnsanitized},
		"with one that has no report": {func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "c1.sanitize-report.json")); err != nil {
				t.Fatal(err)
			}
		}, ErrReport},
		"with one of another key": {func(t *testing.T, dir string) {
			at := filepath.Join(dir, "c1.sanitize-report.json")
			data, err := os.ReadFile(at)
			if err != nil {
				t.Fatal(err)
			}
			i := bytes.Index(data, []byte(`"keyId"`)) + len(`"keyId"`)
			q := i + bytes.IndexByte(data[i:], '"') + 1
			data[q] = "01"[(int(data[q])+1)%2]
			if err := os.WriteFile(at, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}, ErrKeys},
		"with one that did not complete": {edit("c1/capture.json", `"stop":"complete"`, `"stop":"max-requests"`), ErrPartial},
		"with one whose entries were dropped": {edit("c1/capture.json", `"caps":[]`, `"caps":[{"collection":"`+seriesLog+
			`","pages":1,"entries":0,"count":4}]`), ErrNoLogs},
	} {
		t.Run(name, func(t *testing.T) {
			roost, dir := seriesOf(t, []answer{logged()}, []answer{logged()})
			c.change(t, dir)
			if r, err := Series(Request{Roost: roost}, dir); !errors.Is(err, c.want) || r.Troubles != nil {
				t.Errorf("Series = %v, want %v", err, c.want)
			}
		})
	}
	t.Run("past the bytes read of one", func(t *testing.T) {
		was := maxSeriesBytes
		t.Cleanup(func() { maxSeriesBytes = was })
		maxSeriesBytes = 500
		roost, dir := seriesOf(t, hotRounds()[:2]...)
		if _, err := Series(Request{Roost: roost}, dir); !errors.Is(err, ErrSeriesSize) {
			t.Errorf("Series = %v, want %v", err, ErrSeriesSize)
		}
	})
}

// Every capture of a series is held to its report, and a value that the verify of one finds refuses the series.
func TestSeriesVerifies(t *testing.T) {
	roost, dir := seriesOf(t, nil, nil)
	was := verifyReport
	t.Cleanup(func() { verifyReport = was })
	var asked []sanitize.Output
	verifyReport = func(o sanitize.Output) (sanitize.Verdict, error) {
		if asked = append(asked, o); len(asked) == 4 {
			return sanitize.Verdict{}, &exit.Error{Kind: exit.Findings}
		}
		return was(o)
	}
	req := Request{Roost: roost, Denylist: filepath.Join(dir, seriesfile.Name)}
	if _, err := Series(req, dir); err != nil {
		t.Errorf("Series of two that nobody changed = %v", err)
	}
	if want := (sanitize.Output{In: filepath.Join(dir, "c1"), Roost: roost, Denylist: req.Denylist}); len(asked) != 2 ||
		!reflect.DeepEqual(asked[1], want) {
		t.Errorf("verified %+v, want the two captures, the second as %+v", asked, want)
	}
	if _, err := Series(req, dir); !errors.Is(err, ErrFinding) {
		t.Errorf("Series = %v, want %v", err, ErrFinding)
	}
}

// shot is what the reader makes of one capture that holds the answers.
func shot(t *testing.T, answers ...answer) heard.Shot {
	t.Helper()
	roost, dir := seriesOf(t, answers)
	r := shotReader{req: Request{Roost: roost}, dir: dir, left: maxSeriesBytes, entries: map[string]heard.Entry{}}
	s, err := r.read("c0")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A log is read the same whether its entries stand in the collection or it links them, and says when its newest are missing.
func TestSeriesLog(t *testing.T) {
	unverified(t)
	member := func(n int) string { return fmt.Sprintf(`{"@odata.id":"%s/%d"}`, seriesLog, n) }
	entry := func(n, second int) answer {
		at := fmt.Sprintf("%s/%d", seriesLog, n)
		return answer{at, fmt.Sprintf(`{"@odata.id":%q,"@odata.type":"#LogEntry.v1_9_0.LogEntry","EntryType":"Event",`+
			`"Severity":"Warning","MessageId":"Lab.1.0.Hot","MessageArgs":["T1"],`+
			`"Message":"hot","Created":"2026-01-01T00:00:%02dZ","Links":{"OriginOfCondition":{"@odata.id":%q}}}`,
			at, second, seriesOne)}
	}
	for name, c := range map[string]struct {
		answers []answer
		entries int
		cut     bool
	}{
		"in the collection": {[]answer{logged("one", "two")}, 2, false},
		"linked":            {[]answer{{seriesLog, logOf(2, member(1), member(2))}, entry(1, 1), entry(2, 2)}, 2, false},
		"linked, and the newest not read": {[]answer{{seriesLog, logOf(3, member(1), member(2), member(3))}, entry(1, 1),
			entry(2, 2)}, 2, true},
		"linked, and the oldest not read": {[]answer{{seriesLog, logOf(3, member(3), member(2), member(1))}, entry(3, 3),
			entry(2, 2)}, 2, false},
		"empty": {[]answer{logged()}, 0, false},
	} {
		if got := shot(t, c.answers...).Logs[seriesLog]; len(got.Entries) != c.entries || got.Cut != c.cut {
			t.Errorf("%s: %d entries, cut %v; want %d, %v", name, len(got.Entries), got.Cut, c.entries, c.cut)
		}
	}
	want := heard.Entry{ID: seriesLog + "/1", Created: "2026-01-01T00:00:01Z", Type: "Event", Severity: "Warning",
		MessageID: "Lab.1.0.Hot", Message: "hot",
		Args: []string{"T1"}, Origin: seriesOne}
	got := shot(t, answer{seriesLog, logOf(1, member(1))}, entry(1, 1)).Logs[seriesLog].Entries
	if len(got) != 1 || !slices.Equal(got[0].Args, want.Args) || fmt.Sprint(got[0]) != fmt.Sprint(want) {
		t.Errorf("read %+v, want %+v", got, want)
	}
}

// What tells of a machine's state is read at its own place, wherever a BMC writes it.
func TestSeriesState(t *testing.T) {
	unverified(t)
	const (
		sensors = "/redfish/v1/Chassis/1/Sensors"
		thermal = "/redfish/v1/Chassis/1/Thermal"
		listed  = thermal + "#/Temperatures/0"
	)
	s := shot(t,
		answer{sensors, `{"@odata.id":"` + sensors + `","@odata.type":"#SensorCollection.SensorCollection","Members":[` +
			heat("41.5", "Warning").body + `]}`},
		answer{thermal, `{"@odata.id":"` + thermal + `","@odata.type":"#Thermal.v1_7_0.Thermal","Status":{"HealthRollup":"OK"},` +
			`"Temperatures":[{"@odata.id":"` + listed + `","Name":"Inlet","ReadingCelsius":21,"UpperThresholdCritical":45,` +
			`"Status":{"State":"Enabled"}}]}`},
		answer{"/redfish/v1/Chassis/1/Port", `{"@odata.id":"/redfish/v1/Chassis/1/Port","LinkStatus":"LinkDown"}`},
		answer{"/redfish/v1/Chassis/1/Broken", `{"@odata.id":`})
	for at, want := range map[string]string{
		seriesOne: heard.Present, seriesOne + "#/Status/Health": "Warning", thermal + "#/Status/HealthRollup": "OK",
		listed + "/Status/State": "Enabled", "/redfish/v1/Chassis/1/Port#/LinkStatus": "LinkDown",
	} {
		if s.State[at] != want {
			t.Errorf("%s is %q, want %q", at, s.State[at], want)
		}
	}
	for at, want := range map[string]struct {
		name           string
		reading, limit float64
	}{seriesOne: {"FAN 1 TEMP", 41.5, 90}, listed: {"Inlet", 21, 45}} {
		got := s.Sensors[at]
		if at := map[string]string{"FAN 1 TEMP": seriesOne + "#/Thresholds/UpperCritical/Reading",
			"Inlet": listed + "/UpperThresholdCritical"}[want.name]; got.Shows["upper-critical"] != at {
			t.Errorf("%s shows its limit at %q, want %q", want.name, got.Shows["upper-critical"], at)
		}
		if got.Name != want.name || got.Reading == nil || *got.Reading != want.reading ||
			got.Limits["upper-critical"] != want.limit {
			t.Errorf("%s reads %+v, want %+v", at, got, want)
		}
	}
	if !s.Unread["/redfish/v1/Chassis/1/Broken"] {
		t.Errorf("unread %v, want the body that is no JSON", s.Unread)
	}
}

// A log that was not read to its end lacks its latest entries, unless it gives those first.
func TestSeriesCut(t *testing.T) {
	const at = "/redfish/v1/Systems/1/LogServices/Events/Entries"
	for name, c := range map[string]struct {
		count, first, second string
		want                 bool
	}{"whole": {"2", "01", "02", false}, "the oldest first": {"3", "01", "02", true}, "the newest first": {"3", "02", "01",
		false}} {
		r := shotReader{entries: map[string]heard.Entry{}}
		entry := func(id, day string) Map {
			return Map{{"@odata.id", at + "/" + id}, {"Created", "2026-01-" + day + "T00:00:00Z"}}
		}
		page := Map{{"Members@odata.count", Raw(c.count)}, {"Members", List{entry("1", c.first), entry("2", c.second)}}}
		if l, given := r.log(at, map[string][]Map{at: {page}}); l.Cut != c.want || given != 2 {
			t.Errorf("%s: cut %v of %d, want %v", name, l.Cut, given, c.want)
		}
	}
}
