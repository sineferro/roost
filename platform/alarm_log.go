// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/sineferro/libhootl/ipmi/records"
	"github.com/sineferro/libhootl/ipmi/sel"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/platform/statekey"
)

// LogChange is an alarm that stands, or is over, as a log takes it: by the machine key that it waits for.
type LogChange struct {
	Key  statekey.Key
	Gone bool
	// Text is what the key took. Of a limit it is the reading that passed it or, as it goes, the one that is back; a limit that
	// goes with none is one whose signal has no reading any more.
	Text string
	// Limit is the number of the limit, as the machine holds it at statekey.LimitNumber, for a limit's key alone.
	Limit string
	// Clear says of a limit that goes that the reading is past no other of its side any more, as where it comes back past two at
	// once.
	Clear bool
}

// Teller says what the logs of a set tell of the alarms of a hardware. It reads the stated rows of the set once, so that nothing
// may change them while it is used.
type Teller struct {
	*ControllerSet
	h    *Hardware
	rows func() shownRows
}

// Teller is the one of s, on h.
func (h *Hardware) Teller(s *ControllerSet) *Teller {
	return &Teller{s, h, sync.OnceValue(func() shownRows { return shownBy(s.Stated) })}
}

// Told is what the log l of s says of the alarm a at c, with nothing left to fill: its placeholders, its origin and the event of
// its sensor. It says nothing where s has no such log or entry, where a limit is over for want of a reading, and where a message
// of DMTF says that a reading is back past one limit and a milder one of the side is over with it, which has the last word. An
// event of a sensor that no record reads is left out, and the entry is then no SEL's.
func (s *Teller) Told(a Alarm, l AlarmLog, c LogChange) (LogEntry, bool) {
	m, has := s.log(l.In)
	bound, fits := a.Fits(c.Key)
	if !has || !fits || c.Gone && c.Text == "" && a.OfLimit() {
		return LogEntry{}, false
	}
	if l.StandsIn() {
		e, err := s.standIn(a, l.In, c)
		return e, err == nil && e.Message != ""
	}
	name := l.Entry
	if c.Gone {
		name = l.Clear
	}
	e, has := m.Entries[name]
	if !has {
		return LogEntry{}, false
	}
	return s.written(e, bound, c), true
}

func (s *Teller) written(e LogEntry, bound map[string]string, c LogChange) LogEntry {
	values := map[string]string{"value": c.Text, "limit": c.Limit}
	maps.Copy(values, bound)
	e.On = nil
	e.Message, e.MessageArgs = binding.Fill(e.Message, values), slices.Clone(e.MessageArgs)
	for i, a := range e.MessageArgs {
		e.MessageArgs[i] = binding.Fill(a, values)
	}
	e.Origin = binding.Fill(e.Origin, values)
	if e.Event != nil && e.Event.FromSensor {
		if e.Event = s.crossing(c, e.Event.Data); e.Event == nil {
			e.EntryType = logEntryTypes[0]
		}
	}
	return e
}

// sensorOf is the record with thresholds whose sensor reads the signal, nil where none does.
func (s *ControllerSet) sensorOf(signal string) *records.Full {
	if s.IPMI == nil {
		return nil
	}
	source := quantityPrefix + signal
	for _, r := range s.IPMI.SDR {
		if r.Reading == nil || r.Reading.Source != source {
			continue
		}
		if full := r.full(); full != nil && full.HasThresholds() {
			return full
		}
	}
	return nil
}

// full is the full record that r is, in either form, nil for another.
func (r IPMIRecord) full() *records.Full {
	if r.Raw == nil {
		return r.Full
	}
	raw, err := rawRecord(*r.Raw)
	if err != nil {
		return nil
	}
	full, _ := raw.Record.(*records.Full)
	return full
}

// crossing is the event of the sensor whose signal c passed a limit of, with data in place of its own where that is given.
func (s *Teller) crossing(c LogChange, data string) *LogEvent {
	full := s.sensorOf(c.Key.Owner())
	if full == nil {
		return nil
	}
	var raw [2]uint8
	for i, text := range []string{c.Text, c.Limit} {
		v, _, _ := signal.Number(text)
		var err error
		if raw[i], err = full.Raw(float64(v) / signal.Unit); err != nil {
			return nil
		}
	}
	e := sel.Event{}.Crossing(ThresholdBit(c.Key.Name()), raw[0], raw[1])
	name, named := sel.SensorTypeName(full.Type)
	if !named {
		name = fmt.Sprintf("%#02x", full.Type)
	}
	return &LogEvent{Generator: fmt.Sprintf("0x%02x%02x", full.Channel<<4|full.LUN, full.Owner), SensorType: name,
		SensorNumber: int(full.Number), EventType: int(e.EventType), Direction: logDirections[btoi(c.Gone)],
		Data: cmp.Or(data, hex.EncodeToString(e.Data[:]))}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// shownRows are stated rows as a source finds those that show it.
type shownRows struct {
	rows []shownRow
	of   map[string][]int // by the source of those that have but one, their places
	many []int            // the places of the others
}

type shownRow struct {
	pattern, path string
	reading       bool // whether it shows a sensor's own reading
}

func shownBy(stated []StatedRow) shownRows {
	x := shownRows{of: map[string][]int{}}
	for i, r := range stated {
		at, pointer, _ := strings.Cut(r.At, "#")
		row := shownRow{r.pattern(), binding.Named(at), pointer == "/Reading"}
		x.rows = append(x.rows, row)
		if strings.Contains(row.pattern, "{") {
			x.many = append(x.many, i)
		} else {
			x.of[row.pattern] = append(x.of[row.pattern], i)
		}
	}
	return x
}

// shows is the path of the resource that shows source by a stated row, "" for none: a sensor's own, whose reading is all that it
// shows, before any other, and else the first.
func (s *Teller) shows(source string) string {
	x, path := s.rows(), ""
	near := slices.Concat(x.of[source], x.many)
	slices.Sort(near)
	for _, i := range near {
		r := x.rows[i]
		bound, fits := binding.Match(r.pattern, source)
		if !fits {
			continue
		}
		at := binding.Fill(r.path, bound)
		if strings.Contains(at, "{") {
			continue
		}
		if r.reading {
			return at
		}
		path = cmp.Or(path, at)
	}
	return path
}

// pattern is of the sources that r shows, each at one of its places.
func (r StatedRow) pattern() string {
	place, _ := binding.ParsePlace(r.At)
	return place.PatternOf(r.Source)
}

// Templated says whether e has something that only an alarm fills, so that nothing else can append it.
func (e LogEntry) Templated() bool {
	return e.Event != nil && e.Event.FromSensor || slices.ContainsFunc(append([]string{e.Message, e.origin()}, e.MessageArgs...),
		func(s string) bool { return strings.Contains(s, "{") })
}

// origin is Origin past the resource that it may start at.
func (e LogEntry) origin() string {
	return strings.TrimPrefix(strings.TrimPrefix(e.Origin, "{system}"), "{manager}")
}

// checkFilled holds the texts of e to placeholders of the names known, of any where known is nil.
func (e LogEntry) checkFilled(known []string) error {
	text := func(at, s string) error {
		names, err := binding.Placeholders(s)
		if err != nil {
			return refuse(true, at, "a brace that is of no placeholder")
		}
		return refuse(known != nil && slices.ContainsFunc(names, func(n string) bool { return !slices.Contains(known, n) }), at,
			"a placeholder that the alarm has no text for")
	}
	return cmp.Or(text("/message", e.Message),
		fault.Each("messageArgs", e.MessageArgs, func(a string) error { return text("", a) }), text("/origin", e.origin()))
}

// sample is a path with something in place of each of its placeholders, by which its form is checked.
func (e LogEntry) sample() string {
	values := map[string]string{}
	names, _ := binding.Placeholders(e.origin())
	for _, n := range names {
		values[n] = "x"
	}
	return binding.Fill(e.Origin, values)
}

// checkSensor holds an event that is worked out from a sensor to nothing else given but data.
func (e LogEntry) checkSensor() error {
	v := e.Event
	if v == nil || !v.FromSensor {
		return nil
	}
	return cmp.Or(refuse(*v != LogEvent{FromSensor: true, Data: v.Data}, "/event", "given beside fromSensor, which works it out"),
		refuse(v.Data != "" && !eventData.MatchString(v.Data), "/event/data", noData))
}
