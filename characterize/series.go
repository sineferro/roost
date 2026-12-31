// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/format/seriesfile"
	"github.com/sineferro/roost/internal/heard"
	"github.com/sineferro/roost/platform/answerer"
	"github.com/sineferro/roost/platform/statekey"
	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/start/importer"
	"github.com/sineferro/roost/start/quantity"
)

// The refusals of a series, beside those of a capture.
var (
	ErrSeries     = errors.New("characterize: the directory holds no series.yaml that can be read")
	ErrPartial    = errors.New("characterize: the capture did not complete")
	ErrKeys       = errors.New("characterize: the capture was sanitized with another key than the first of the series")
	ErrNoLogs     = errors.New("characterize: the capture's log entries were dropped: keep-logs in capture's file keeps them")
	ErrSeriesSize = errors.New("characterize: the captures of the series pass the bytes that one is read within")
)

// maxSeriesBytes bounds the bodies that are read of all the captures of a series.
var maxSeriesBytes int64 = 1 << 30

// SeriesRead is a series read: what it shows, and what the first of its captures holds, which was taken at rest.
type SeriesRead struct {
	heard.Result
	calm heard.Shot
	rs   []quantity.Resource
}

// Series reads the series in dir and says what followed from each of its troubles. Each capture is read only as open reads one,
// once it has no marker and its report verifies, but it may be of a part of a service, and its family is not asked for. Of the
// request it takes the roost, whose rules the reports are held to, and the lists.
func Series(req Request, dir string) (SeriesRead, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return SeriesRead{}, ErrSeries
	}
	series, err := seriesAt(dir)
	if err != nil {
		return SeriesRead{}, err
	}
	switch raw, err := marker.Above(filepath.Join(dir, seriesfile.Name)); {
	case err != nil:
		return SeriesRead{}, ErrMarker
	case raw:
		return SeriesRead{}, importer.ErrUnsanitized
	}
	r := shotReader{req: req, dir: dir, left: maxSeriesBytes, entries: map[string]heard.Entry{}}
	shots := make([]heard.Shot, len(series.Captures))
	for i, c := range series.Captures {
		if shots[i], err = r.read(c.Dir); err != nil {
			return SeriesRead{}, fmt.Errorf("%s: %w", c.Dir, err)
		}
	}
	return SeriesRead{heard.Judge(series.Captures, shots), shots[0], r.first}, nil
}

// SeriesText is r in lines, its places as a gap shows one.
func SeriesText(r heard.Result) string { return r.Text(shown) }

func seriesAt(dir string) (*seriesfile.Series, error) {
	f, err := os.Open(filepath.Join(dir, seriesfile.Name))
	if err != nil {
		return nil, ErrSeries
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, ErrSeries
	}
	data, err := io.ReadAll(io.LimitReader(f, seriesfile.MaxBytes+1))
	if err != nil {
		return nil, ErrSeries
	}
	s, err := seriesfile.Read(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSeries, err)
	}
	return s, nil
}

// shotReader reads the captures of a series.
type shotReader struct {
	req     Request
	dir     string
	left    int64                  // of maxSeriesBytes
	key     string                 // the id of the key that the first was sanitized with
	first   []quantity.Resource    // what the first of them holds
	entries map[string]heard.Entry // by path, so that an entry that every capture shows is held once
}

func (r *shotReader) read(name string) (heard.Shot, error) {
	at := filepath.Join(r.dir, name)
	if fi, err := os.Lstat(at); err != nil || !fi.IsDir() {
		return heard.Shot{}, ErrCapture
	}
	switch raw, err := marker.Present(os.DirFS(at)); {
	case err != nil:
		return heard.Shot{}, ErrMarker
	case raw:
		return heard.Shot{}, importer.ErrUnsanitized
	}
	report := at + ".sanitize-report.json"
	if fi, err := os.Lstat(report); err != nil || !fi.Mode().IsRegular() {
		return heard.Shot{}, ErrReport
	}
	if err := verifyAt(r.req, name, sanitize.Output{In: at, Roost: r.req.Roost, Denylist: r.req.Denylist,
		Waivers: r.req.Waivers}); err != nil {
		return heard.Shot{}, err
	}
	if err := r.sameKey(report); err != nil {
		return heard.Shot{}, err
	}
	d, err := capdir.OpenCapture(at, capdir.DefaultTotal)
	if err != nil {
		return heard.Shot{}, err
	}
	defer d.Close()
	if d.Capture.Stop != capdir.StopComplete {
		return heard.Shot{}, ErrPartial
	}
	return r.shot(d)
}

func (r *shotReader) sameKey(report string) error {
	f, err := os.Open(report)
	if err != nil {
		return ErrReport
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(maxMachineBytes))) // one cut short is no JSON
	if err != nil {
		return ErrReport
	}
	var key string
	if jsondoc.Get(data, "/pseudonyms/keyId", &key) != nil || key == "" {
		return ErrReport
	}
	if r.key == "" {
		r.key = key
	}
	if key != r.key {
		return ErrKeys
	}
	return nil
}

// shot is what the crawl of d shows. Of a path that was read twice the later answer counts.
func (r *shotReader) shot(d *capdir.Dir) (heard.Shot, error) {
	s := heard.Shot{Logs: map[string]heard.Log{}, State: map[string]string{}, Sensors: map[string]heard.Sensor{},
		Unread: map[string]bool{}}
	last := map[string]int{}
	for i, q := range d.Requests {
		if q.Phase == capdir.PhaseCrawl && q.Method == http.MethodGet {
			last[q.URL] = i
		}
	}
	docs := map[string][]Map{} // a collection may have come in pages
	for _, i := range slices.Sorted(maps.Values(last)) {
		q := d.Requests[i]
		u, err := url.Parse(q.URL)
		if err != nil {
			continue
		}
		at := strings.TrimSuffix(u.Path, "/")
		if q.Status == http.StatusNotFound || q.Status == http.StatusGone {
			continue
		}
		var doc Map
		if q.Status == http.StatusOK && q.Body != nil {
			body, err := d.Body(q)
			if err != nil {
				return s, err
			}
			if r.left -= int64(len(body)); r.left < 0 {
				return s, ErrSeriesSize
			}
			doc, _ = object(body)
		}
		if doc == nil {
			s.Unread[at] = true
			continue
		}
		docs[at] = append(docs[at], doc)
	}
	counts := map[string]int{}
	for _, c := range d.Capture.Caps {
		if c.Count != nil {
			counts[c.Collection] = *c.Count
		}
	}
	for _, at := range slices.Sorted(maps.Keys(docs)) {
		typ := typeOf(docs[at][0])
		switch {
		case typ == "LogEntryCollection":
			log, given := r.log(at, docs)
			if given == 0 && counts[at] > 0 {
				return s, ErrNoLogs
			}
			if !s.Unread[at] {
				s.Logs[at] = log
			}
		case typ != "LogEntry" && !passing(at):
			for _, doc := range docs[at] {
				resource(&s, at, doc, 0)
			}
		}
	}
	if r.first == nil {
		r.first = []quantity.Resource{}
		for _, at := range slices.Sorted(maps.Keys(docs)) {
			if typeOf(docs[at][0]) != "LogEntry" {
				r.keep(at, docs[at][0])
			}
		}
	}
	return s, nil
}

// keep adds the resource m at a path to those of the first capture, and each that stands whole in it, as one that was expanded.
func (r *shotReader) keep(at string, m Map) {
	r.first = append(r.first, quantity.Resource{Path: at, Body: jsonOf(m), Controller: string(answerer.BMC)})
	var in func(v any)
	in = func(v any) {
		switch v := v.(type) {
		case Map:
			if id, _ := memberOf(v, "@odata.id").(string); id != "" && len(v) > 1 && !strings.Contains(id, "#") &&
				typeOf(v) != "LogEntry" {
				r.keep(strings.TrimSuffix(id, "/"), v)
				return
			}
			for _, x := range v {
				in(x.Val)
			}
		case List:
			for _, e := range v {
				in(e)
			}
		}
	}
	for _, x := range m {
		in(x.Val)
	}
}

// passing says whether what is at a path comes and goes with whoever talks to the BMC.
func passing(at string) bool {
	return strings.HasPrefix(at, "/redfish/v1/SessionService/") || strings.HasPrefix(at, "/redfish/v1/TaskService/")
}

// typeOf is the name of a resource's type, without its namespace and version.
func typeOf(m Map) string {
	t, _ := memberOf(m, "@odata.type").(string)
	return t[strings.LastIndexByte(t, '.')+1:]
}

// log is the log whose entries are the collection at, whether they stand in it or it links them, and how many it gave.
func (r *shotReader) log(at string, docs map[string][]Map) (heard.Log, int) {
	var l heard.Log
	var first, last string // when the first and the last of them were made
	given, count := 0, 0
	for _, page := range docs[at] {
		if n, ok := memberOf(page, "Members@odata.count").(Raw); ok {
			c, _ := strconv.Atoi(string(n))
			count = max(count, c)
		}
		members, _ := memberOf(page, "Members").(List)
		for _, m := range members {
			given++
			m, _ := m.(Map)
			id, _ := memberOf(m, "@odata.id").(string)
			if len(m) == 1 && len(docs[id]) > 0 {
				m = docs[id][0]
			}
			if len(m) < 2 || id == "" {
				continue
			}
			made, _ := memberOf(m, "Created").(string)
			if last = made; len(l.Entries) == 0 {
				first = made
			}
			l.Entries = append(l.Entries, r.entry(id, m))
		}
	}
	// What a log has more than was read is old where it gives the newest first.
	l.Cut = len(l.Entries) < max(given, count) && first <= last
	return l, given
}

func (r *shotReader) entry(id string, m Map) heard.Entry {
	text := func(m Map, name string) string {
		t, _ := memberOf(m, name).(string)
		return t
	}
	e := heard.Entry{ID: id, Created: text(m, "Created"), Type: text(m, "EntryType"), Severity: text(m, "Severity"),
		MessageID: text(m, "MessageId"), Message: text(m, "Message")}
	args, _ := memberOf(m, "MessageArgs").(List)
	for _, a := range args {
		a, _ := a.(string)
		e.Args = append(e.Args, a)
	}
	if links, ok := memberOf(m, "Links").(Map); ok {
		origin, _ := memberOf(links, "OriginOfCondition").(Map)
		e.Origin = text(origin, "@odata.id")
	}
	if held, ok := r.entries[id]; ok && held.Is(e) {
		return held
	}
	r.entries[id] = e
	return e
}

// states are the members whose text tells of power or of a link.
var states = []string{"PowerState", "LinkStatus", "LinkState"}

// resource gives s what the object m at a place shows, and what the objects in it do. One in it that has an id of its own and
// more than that stands at its own place.
func resource(s *heard.Shot, place string, m Map, depth int) {
	if !strings.Contains(place, "#") {
		s.State[place] = heard.Present
	}
	for _, name := range states {
		if v, ok := memberOf(m, name).(string); ok {
			s.State[under(place, name)] = v
		}
	}
	if status, ok := memberOf(m, "Status").(Map); ok {
		for _, name := range []string{"Health", "HealthRollup", "State"} {
			if v, ok := memberOf(status, name).(string); ok {
				s.State[under(place, "Status", name)] = v
			}
		}
	}
	if sensor, ok := sensorOf(place, m); ok {
		s.Sensors[place], s.State[under(place, "Reading")] = sensor, heard.Given
		if sensor.Reading == nil {
			s.State[under(place, "Reading")] = heard.NoReading
		}
	}
	if depth == maxDepth {
		return
	}
	for _, x := range m {
		if x.Key == "Thresholds" || x.Key == "Links" || x.Key == "Status" {
			continue
		}
		inside(s, under(place, x.Key), x.Val, depth+1)
	}
}

func inside(s *heard.Shot, place string, v any, depth int) {
	switch v := v.(type) {
	case Map:
		id, _ := memberOf(v, "@odata.id").(string)
		switch {
		case id != "" && len(v) == 1:
		case id != "":
			resource(s, strings.TrimSuffix(id, "/"), v, depth)
		default:
			resource(s, place, v, depth)
		}
	case List:
		for i, e := range v {
			inside(s, place+"/"+strconv.Itoa(i), e, depth)
		}
	}
}

// under is the place of what the names lead to in the object at place.
func under(place string, names ...string) string {
	if !strings.Contains(place, "#") {
		place += "#"
	}
	for _, n := range names {
		place = place + "/" + strings.ReplaceAll(strings.ReplaceAll(n, "~", "~0"), "/", "~1")
	}
	return place
}

// readings are the members that hold what a sensor reads, in a resource of its own or in one that lists sensors.
var readings = []string{"Reading", "ReadingCelsius", "ReadingVolts"}

// limitWords are the words that a hardware file has for limits, by the names that a sensor gives them: one of its own, or a
// listed one.
var limitWords = map[string]string{
	"LowerFatal": statekey.LowerFatal, "LowerCritical": statekey.LowerCritical, "LowerCaution": statekey.LowerCaution,
	"UpperCaution": statekey.UpperCaution, "UpperCritical": statekey.UpperCritical, "UpperFatal": statekey.UpperFatal,
	"LowerThresholdFatal": statekey.LowerFatal, "LowerThresholdCritical": statekey.LowerCritical,
	"LowerThresholdNonCritical": statekey.LowerCaution, "UpperThresholdNonCritical": statekey.UpperCaution,
	"UpperThresholdCritical": statekey.UpperCritical, "UpperThresholdFatal": statekey.UpperFatal,
}

// sensorOf is the sensor that the object m at a place is, and whether it is one.
func sensorOf(place string, m Map) (heard.Sensor, bool) {
	i := slices.IndexFunc(m, func(x Member) bool { return slices.Contains(readings, x.Key) })
	name, _ := memberOf(m, "Name").(string)
	if i < 0 || name == "" {
		return heard.Sensor{}, false
	}
	s := heard.Sensor{Name: name, Limits: map[string]float64{}, Reads: under(place, m[i].Key), Shows: map[string]string{}}
	if v, ok := numberOf(m[i].Val); ok {
		s.Reading = &v
	}
	limit := func(name string, val any, at ...string) {
		if v, ok := numberOf(val); ok && limitWords[name] != "" {
			s.Limits[limitWords[name]], s.Shows[limitWords[name]] = v, under(place, at...)
		}
	}
	for _, x := range m {
		limit(x.Key, x.Val, x.Key)
	}
	limits, _ := memberOf(m, "Thresholds").(Map)
	for _, x := range limits {
		of, _ := x.Val.(Map)
		limit(x.Key, memberOf(of, "Reading"), "Thresholds", x.Key, "Reading")
	}
	return s, true
}

func numberOf(v any) (float64, bool) {
	raw, ok := v.(Raw)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseFloat(string(raw), 64)
	return n, err == nil
}
