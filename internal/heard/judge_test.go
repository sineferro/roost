// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/seriesfile"
)

const (
	events = "/redfish/v1/Systems/1/LogServices/Events/Entries"
	board  = "/redfish/v1/Chassis/1/Sensors/"
	fuse   = board + "temperature_FUSE_P12V_TEMP_C"
	rail   = board + "voltage_BOARD_P5V_VOLT_V"
	system = "/redfish/v1/Systems/1#/Status/Health"
)

// bmc is an invented BMC, whose sensors are a fuse's temperature and a rail that swings by itself, and whose log is never empty.
type bmc struct {
	temp    float64
	rail    float64
	health  map[string]string
	log     []Entry
	next    int
	noTemp  bool
	noFuse  bool
	cut     bool
	unread  string
	limited bool
	hot     bool
	back    float64 // how far below its limit the fuse has to be to have cooled
	quiet   bool    // the log says nothing of the fuse
	word    string  // what stands for threshold in the log
	bad     string  // the health of a fuse that is hot
	well    bool    // its sensor is healthy always
}

func newBMC() *bmc {
	b := &bmc{temp: 45, rail: 5, limited: true, health: map[string]string{system: "OK", fuse + "#/Status/Health": "OK",
		rail + "#/Status/Health": "OK"}}
	return b.say("OK", "ready")
}

func (b *bmc) say(severity, format string, args ...any) *bmc {
	b.next++
	b.log = append(b.log, Entry{ID: strconv.Itoa(b.next), Severity: severity, Message: fmt.Sprintf(format, args...)})
	return b
}

func (b *bmc) shot() Shot {
	s := Shot{Logs: map[string]Log{events: {Entries: slices.Clone(b.log), Cut: b.cut}}, State: maps.Clone(b.health),
		Sensors: map[string]Sensor{
			fuse: {Name: "FUSE P12V TEMP C", Reading: new(b.temp),
				Limits: map[string]float64{"upper-critical": 110, "lower-critical": 5}},
			rail: {Name: "BOARD P5V VOLT V", Reading: new(b.rail), Limits: map[string]float64{"upper-critical": 5.25}},
		}, Unread: map[string]bool{}}
	for at := range s.Sensors {
		s.State[at] = Present
	}
	if !b.limited {
		clear(s.Sensors[fuse].Limits)
	}
	if b.noFuse {
		delete(s.Sensors, fuse)
		maps.DeleteFunc(s.State, func(at, _ string) bool { return strings.HasPrefix(at, fuse) })
	}
	if b.unread != "" {
		s.Unread[b.unread] = true
		maps.DeleteFunc(s.Logs, func(at string, _ Log) bool { return strings.HasPrefix(at, b.unread) })
		maps.DeleteFunc(s.State, func(at, _ string) bool { return strings.HasPrefix(at, b.unread) })
	}
	return s
}

const (
	assert   = "FUSE_P12V_TEMP_C critical high threshold assert. Reading=%f Threshold=%f."
	deassert = "FUSE_P12V_TEMP_C critical high threshold deassert. Reading=%f Threshold=%f."
	swing    = "BOARD_P5V_VOLT_V critical %s threshold %s. Reading=%f Threshold=%f."
)

// heat sets the fuse to v, and the firmware says what it does of it.
func (b *bmc) heat(v float64) {
	was := b.hot
	b.temp, b.hot = v, v > 110 || b.hot && v > 110-b.back
	if b.hot == was {
		return
	}
	severity, health, text := "OK", "OK", deassert
	if b.hot {
		severity, health, text = "Critical", cmp.Or(b.bad, "Critical"), assert
	}
	text = strings.Replace(text, "threshold", cmp.Or(b.word, "threshold"), 1)
	if !b.well {
		b.health[fuse+"#/Status/Health"] = health
	}
	if !b.quiet {
		b.say(severity, text, v, 110.0)
	}
}

// drive is a series of a trouble whose rounds have the values given, on b, with what else happens before each capture: noise is
// told the count of the captures so far.
func drive(b *bmc, rounds [][]float64, noise func(at int)) ([]seriesfile.Capture, []Shot) {
	var series []seriesfile.Capture
	var shots []Shot
	take := func(c seriesfile.Capture) {
		if noise != nil {
			noise(len(series))
		}
		c.Dir = strconv.Itoa(len(series))
		series, shots = append(series, c), append(shots, b.shot())
	}
	take(seriesfile.Capture{})
	take(seriesfile.Capture{})
	for r, steps := range rounds {
		for i, v := range steps {
			b.heat(v)
			take(seriesfile.Capture{Trouble: "fuse-hot", Fault: "part-hot", Of: "fuse", Round: r + 1, Step: i + 1,
				Act: "machine-hold", Signal: "fuse.temp", Value: strconv.FormatFloat(v, 'f', -1, 64)})
		}
	}
	return series, shots
}

var heated = [][]float64{{109, 111, 45}, {109, 114, 45}, {109, 117, 45}}

// swings makes the rail cross a limit before every capture, each time in another of the four ways that it has.
func swings(b *bmc) func(int) {
	return func(at int) {
		b.rail = 4 + float64(at%3)
		b.say("Critical", swing, []string{"low", "high"}[at%2], []string{"assert", "deassert"}[at/2%2], b.rail, 5.25)
	}
}

func one(t *testing.T, r Result) Trouble {
	t.Helper()
	if len(r.Troubles) != 1 {
		t.Fatalf("%d troubles, want one: %+v", len(r.Troubles), r)
	}
	return r.Troubles[0]
}

func TestHeated(t *testing.T) {
	b := newBMC()
	series, shots := drive(b, heated, swings(b))
	r := Judge(series, shots)
	got := one(t, r)
	for i := range got.Entries {
		if !slices.Equal(got.Entries[i].sensors, []string{fuse}) {
			t.Errorf("entry %d tells of %q, want the fuse", i, got.Entries[i].sensors)
		}
		got.Entries[i].sensors = nil
	}
	want := Trouble{ID: "fuse-hot", Fault: "part-hot", Of: "fuse", Signal: "fuse.temp", Rounds: 3, Verdict: Said,
		Steps: []Step{{"machine-hold", []string{"109", "109", "109"}}, {"machine-hold", []string{"111", "114", "117"}},
			{"machine-hold", []string{"45", "45", "45"}}},
		Followed: []Reading{{At: fuse, Limits: map[string]float64{"upper-critical": 110, "lower-critical": 5}}},
		Entries: []Heard{
			{2, events, Entry{Severity: "Critical", Message: "FUSE_P12V_TEMP_C critical high threshold assert. " +
				"Reading={value:6} Threshold={upper-critical:6}."}, nil},
			{3, events, Entry{Severity: "OK", Message: "FUSE_P12V_TEMP_C critical high threshold deassert. " +
				"Reading={value:6} Threshold={upper-critical:6}."}, nil}},
		Changes: []Changed{{2, fuse + "#/Status/Health", "OK", "Critical"}, {3, fuse + "#/Status/Health", "Critical", "OK"}},
		Aside:   Aside{Chatter: 9}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if want := (Rest{Captures: 2, Entries: 1, Shapes: 1, Restless: []string{rail}}); !reflect.DeepEqual(r.Rest, want) {
		t.Errorf("at rest %+v, want %+v", r.Rest, want)
	}
}

// A sensor may cross its limits at rest with no entry in between: its state or its reading tells.
func TestRestless(t *testing.T) {
	for name, move := range map[string]func(b *bmc, at int){
		"by its health":  func(b *bmc, at int) { b.health[rail+"#/Status/Health"] = []string{"OK", "Critical"}[at%2] },
		"by its reading": func(b *bmc, at int) { b.rail = 5 + float64(at%2) },
	} {
		b := newBMC()
		series, shots := drive(b, heated, func(at int) {
			move(b, at)
			if at > 1 && at%3 == 0 { // the same step of each round, as chance may have it
				b.say("Critical", swing, "high", "assert", 5.3, 5.25)
			}
		})
		r := Judge(series, shots)
		if got := one(t, r); !slices.Equal(r.Rest.Restless, []string{rail}) || got.Aside.Chatter != 3 || len(got.Entries) != 2 ||
			len(got.Changes) != 2 {
			t.Errorf("%s: restless %q, and %+v", name, r.Rest.Restless, got)
		}
	}
	b := newBMC() // and a calm one's entries, at the same step each time, are kept
	series, shots := drive(b, heated, func(at int) {
		if at > 1 && at%3 == 0 {
			b.say("Critical", swing, "high", "assert", 5.3, 5.25)
		}
	})
	if got := one(t, Judge(series, shots)); len(got.Entries) != 3 {
		t.Errorf("of a calm sensor: %+v", got.Entries)
	}
}

// A sensor that goes up and down with a trouble follows it only where it moves by more than twice what it does at rest, and where
// it is not restless; and a state that moves at rest is no answer.
func TestMoves(t *testing.T) {
	for name, c := range map[string]struct {
		rest, by float64
		want     int
	}{"calm": {0, 0.1, 1}, "by more than at rest": {0.05, 0.12, 1}, "by less than twice it": {0.05, 0.08, 0}, "restless": {0.5,
		20, 0}} {
		b := newBMC()
		series, shots := drive(b, heated, func(at int) {
			b.temp, b.rail = 45, 5
			b.health[system] = "OK"
			if at == 1 {
				b.rail += c.rest
				b.health[system] = "Warning"
			}
			if at > 1 && at%3 == 0 {
				b.rail += c.by
				b.health[system] = "Warning"
			}
		})
		got := one(t, Judge(series, shots))
		if len(got.Followed) != c.want || slices.ContainsFunc(got.Changes, func(c Changed) bool { return c.At == system }) {
			t.Errorf("%s: %+v followed, with %+v", name, got.Followed, got.Changes)
		}
	}
}

func TestNotEveryRound(t *testing.T) {
	for name, at := range map[string][]int{"in two rounds of three": {3, 6}, "at another step in one": {3, 6, 10}} {
		b := newBMC()
		series, shots := drive(b, heated, func(n int) {
			if slices.Contains(at, n) {
				b.say("OK", "the lid was opened")
				b.health[system] = "Warning"
			} else {
				b.health[system] = "OK"
			}
		})
		got := one(t, Judge(series, shots))
		if len(got.Entries) != 2 || got.Aside.Once != len(at) || len(got.Changes) != 2 || got.Verdict != Said {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// A sensor that is quiet at rest may still swing by itself. One trouble shows it, where an entry names it in some rounds only,
// and then what names it is no answer to another trouble, though it came in every round of that one. A sensor that goes with
// the other trouble is still heard in it.
func TestIrregular(t *testing.T) {
	b := newBMC()
	series, shots := drive(b, heated, func(at int) {
		if at == 3 || at == 7 {
			b.say("Critical", swing, "high", "assert", 5.3, 5.25)
		}
	})
	more, others := drive(b, [][]float64{{120, 45}, {120, 45}}, func(at int) {
		if at == 2 || at == 4 {
			b.say("Critical", swing, "high", "assert", 5.3, 5.25)
			b.health[rail+"#/Status/Health"] = "Critical"
		}
	})
	for i := range more[2:] {
		c := more[2+i]
		c.Dir, c.Trouble = "b"+c.Dir, "fuse-hotter"
		series, shots = append(series, c), append(shots, others[2+i])
	}
	r := Judge(series, shots)
	if !slices.Equal(r.Irregular, []string{rail}) || len(r.Rest.Restless) != 0 {
		t.Errorf("irregular %q and restless %q, want the rail to be irregular", r.Irregular, r.Rest.Restless)
	}
	for i, chatter := range []int{2, 2} {
		got := r.Troubles[i]
		if got.Verdict != Said || len(got.Entries) != 2 || len(got.Changes) != 2 || got.Aside != (Aside{Chatter: chatter}) {
			t.Errorf("%s: %+v", got.ID, got)
		}
	}
	shots[4].Logs[events].Entries[len(shots[4].Logs[events].Entries)-1].Message = "FUSE_P12V_TEMP_C is odd" // in one round alone
	if r := Judge(series, shots); slices.Contains(r.Irregular, fuse) || len(r.Troubles[1].Entries) != 2 {
		t.Errorf("irregular %q, want the sensor that follows left out of it", r.Irregular)
	}
}

// A # that a BMC writes is no number, in whatever round it comes.
func TestHash(t *testing.T) {
	b := newBMC()
	said := map[int]string{3: "slot 5 of 7", 6: "slot # of 7", 9: "slot 5 of 7"}
	series, shots := drive(b, heated, func(at int) {
		if said[at] != "" {
			b.say("OK", "%s", said[at])
		}
	})
	if got := one(t, Judge(series, shots)); got.Aside.Once != 3 || len(got.Entries) != 2 {
		t.Errorf("%+v, want the three set aside", got)
	}
}

// One round is no proof, however much came in it.
func TestOneRound(t *testing.T) {
	series, shots := drive(newBMC(), heated[:1], nil)
	got := one(t, Judge(series, shots))
	if got.Verdict != Void || !slices.Equal(got.Why, []string{whyOne}) || len(got.Entries) != 2 {
		t.Errorf("%+v", got)
	}
}

func TestNumbers(t *testing.T) {
	always := func(text string) func(float64, int) string { return func(float64, int) string { return text } }
	first := [][]float64{{109, 110, 45}, {109, 114, 45}, {109, 117, 45}}
	for name, c := range map[string]struct {
		rounds [][]float64
		say    func(v float64, round int) string
		want   string
	}{
		"the value":              {heated, func(v float64, _ int) string { return fmt.Sprintf("now %.1f", v) }, "now {value:1}"},
		"the value, whole":       {heated, func(v float64, _ int) string { return fmt.Sprintf("now %.0f", v) }, "now {value}"},
		"another each time":      {heated, func(_ float64, r int) string { return fmt.Sprintf("count %d", 7+r) }, "count {?}"},
		"another in one round":   {heated, func(_ float64, r int) string { return fmt.Sprintf("count %d", 7+r/2) }, "count {?}"},
		"the same each time":     {heated, always("slot 3 of 8"), "slot 3 of 8"},
		"a limit":                {heated, always("FUSE P12V TEMP C past 110"), "FUSE P12V TEMP C past {upper-critical}"},
		"a limit met once":       {first, always("past 110"), "past {upper-critical}"},
		"a limit always the top": {[][]float64{{109, 110, 45}, {109, 110, 45}}, always("past 110"), "past {?}"},
	} {
		b := newBMC()
		series, shots := drive(b, c.rounds, func(at int) {
			if at > 1 && at%3 == 0 {
				b.say("OK", "%s", c.say(b.temp, at/3-1))
			}
		})
		got := one(t, Judge(series, shots))
		if !slices.ContainsFunc(got.Entries, func(h Heard) bool { return h.Step == 2 && h.Message == c.want }) {
			t.Errorf("%s: %+v, want %q", name, got.Entries, c.want)
		}
	}
}

func TestVerdicts(t *testing.T) {
	quiet := [][]float64{{60, 70, 45}, {60, 72, 45}, {60, 74, 45}}
	fixed := func(b *bmc) func(int) { // the fuse's sensor does not follow
		return func(int) { b.temp = 45 }
	}
	for name, c := range map[string]struct {
		rounds [][]float64
		noise  func(b *bmc) func(at int)
		want   Verdict
		why    string
	}{
		"followed, and nothing said": {quiet, nil, Silent, ""},
		"not followed":               {quiet, fixed, Unreached, ""},
		"not followed by a restless one": {quiet, func(b *bmc) func(int) {
			f, s := fixed(b), swings(b)
			return func(at int) { f(at); s(at) }
		}, Unreached, ""},
		"the log was emptied": {heated, func(b *bmc) func(int) {
			return func(at int) {
				if at == 6 {
					b.log = nil
					b.say("OK", "cleared")
				}
			}
		}, Void, "a log lost entries between two captures"},
		"the log was not read whole": {heated, func(b *bmc) func(int) { return func(at int) { b.cut = at == 4 } }, Void,
			"a log was not read to its end"},
		"the log gave no answer": {heated, func(b *bmc) func(int) {
			return func(at int) {
				if b.unread = ""; at == 4 {
					b.unread = events
				}
			}
		}, Void, "a log gave no answer"},
		"it does not mend": {heated, func(b *bmc) func(int) {
			return func(at int) {
				if at > 2 {
					b.health[system] = "Critical"
				}
			}
		}, Void, "a change of the first round was not undone by its end"},
		"it came late in one round": {quiet, func(b *bmc) func(int) {
			return func(at int) {
				if at == 3 || at == 6 || at == 10 {
					b.say("Critical", "FUSE_P12V_TEMP_C is warm")
				}
			}
		}, Void, whyUnequal},
	} {
		b := newBMC()
		var noise func(int)
		if c.noise != nil {
			noise = c.noise(b)
		}
		got := one(t, Judge(drive(b, c.rounds, noise)))
		if got.Verdict != c.want || c.why != "" && !slices.Contains(got.Why, c.why) || c.why == "" && len(got.Why) > 0 {
			t.Errorf("%s: %s %q, want %s %q", name, got.Verdict, got.Why, c.want, c.why)
		}
	}
}

// A log that a capture could not read, or whose ids do not hold, tells nothing of what came since: no old entry is taken for a
// new one, and no trouble is judged by it.
func TestUntold(t *testing.T) {
	byPlace := func(entries []Entry) []Entry { // the newest first, each numbered by where it stands
		out := slices.Clone(entries)
		slices.Reverse(out)
		for i := range out {
			out[i].ID = strconv.Itoa(i + 1)
		}
		return out
	}
	unreadAt := func(at ...int) func(int, *Log) bool {
		return func(n int, _ *Log) bool { return !slices.Contains(at, n) }
	}
	for name, c := range map[string]struct {
		read    func(n int, l *Log) bool // how capture n gives the log, and whether it does
		atRest  []string
		why     []string
		entries int
	}{
		"read each time": {unreadAt(), nil, nil, 2},
		"first read in the second at rest": {unreadAt(0), []string{whyUnread, whyFirst},
			[]string{whyRest}, 2},
		"first read in a round": {unreadAt(0, 1, 2), []string{whyUnread}, []string{whyUnread, whyFirst, whyRest}, 1},
		"cut in the second at rest": {func(n int, l *Log) bool { l.Cut = n == 1; return true }, []string{whyCut},
			[]string{whyCut, whyRest}, 2},
		"numbered by place": {func(_ int, l *Log) bool { l.Entries = byPlace(l.Entries); return true }, nil,
			[]string{whyReused}, 0},
		"numbered anew once": {func(n int, l *Log) bool {
			for i := range l.Entries {
				l.Entries[i].Created = strconv.Itoa(max(0, n-5))
			}
			return n < 7
		}, nil, []string{whyReused, whyUnread}, 0},
	} {
		b := newBMC()
		b.well = true
		b.heat(120) // the log holds the like of what is to come
		b.heat(45)
		series, shots := drive(b, heated, nil)
		for i, s := range shots {
			l := s.Logs[events]
			if !c.read(i, &l) {
				delete(s.Logs, events)
				s.Unread[events] = true
				continue
			}
			s.Logs[events] = l
		}
		r := Judge(series, shots)
		got := one(t, r)
		verdict := Said
		if len(c.why) > 0 {
			verdict = Void
		}
		slices.Sort(c.why)
		slices.Sort(c.atRest)
		if got.Verdict != verdict || !slices.Equal(got.Why, c.why) || !slices.Equal(r.Rest.Why, c.atRest) ||
			len(got.Entries) != c.entries || got.Aside.Chatter != 0 || len(r.Rest.Restless)+len(r.Irregular) != 0 {
			t.Errorf("%s: %s %q with %d entries, at rest %+v; want %s %q with %d, at rest %q", name, got.Verdict, got.Why,
				len(got.Entries), r.Rest, verdict, c.why, c.entries, c.atRest)
		}
		if text := r.Text(strings.Clone); strings.Count(text, "rest why - ") != len(c.atRest) {
			t.Errorf("%s: the lines do not tell %q:\n%s", name, c.atRest, text)
		}
	}
}

// One pair of captures at rest that both give a log is enough, wherever it stands.
func TestLaterRest(t *testing.T) {
	b := newBMC()
	b.unread = events
	take := func(rounds [][]float64) ([]seriesfile.Capture, []Shot) {
		return drive(b, rounds, func(n int) {
			if n == 1 {
				b.unread = ""
			}
		})
	}
	series, shots := take(nil)
	more, others := take(heated)
	series, shots = append(series, more...), append(shots, others...)
	r := Judge(series, shots)
	if got := one(t, r); got.Verdict != Said || len(got.Entries) != 2 || r.Rest.Captures != 4 || len(r.Rest.Why) == 0 {
		t.Errorf("%s %q, at rest %+v", got.Verdict, got.Why, r.Rest)
	}
}

// A trouble whose log was not read once is void, and makes no sensor irregular: what names the sensor is an answer to another
// trouble still. Nor is the next trouble told what came while nobody read the log.
func TestUntoldAlone(t *testing.T) {
	b := newBMC()
	b.quiet = true
	var series []seriesfile.Capture
	var shots []Shot
	take := func(c seriesfile.Capture) {
		c.Dir = strconv.Itoa(len(series))
		series, shots = append(series, c), append(shots, b.shot())
		b.unread = ""
	}
	take(seriesfile.Capture{})
	take(seriesfile.Capture{})
	for _, trouble := range []string{"one", "two", "three"} {
		for r := 1; r <= 2; r++ {
			b.say("Critical", swing, "high", "assert", 5.3, 5.25)
			if trouble == "one" && r == 2 {
				b.unread = events
			}
			take(seriesfile.Capture{Trouble: trouble, Of: "rail", Round: r, Step: 1, Act: "machine-remove"})
			if trouble == "one" && r == 2 {
				b.unread = events
			}
			take(seriesfile.Capture{Trouble: trouble, Of: "rail", Round: r, Step: 2, Act: "machine-reseat"})
		}
	}
	r := Judge(series, shots)
	for i, want := range []Verdict{Void, Void, Said} {
		if got := r.Troubles[i]; got.Verdict != want || want == Void && !slices.Equal(got.Why, []string{whyUnread}) {
			t.Errorf("%s: %s %q, want %s", got.ID, got.Verdict, got.Why, want)
		}
	}
	if len(r.Irregular) > 0 {
		t.Errorf("irregular %q, want none", r.Irregular)
	}
}

// A trouble that sets no signal is one of a state: what went with it is what moved with it each time.
func TestState(t *testing.T) {
	b := newBMC()
	var series []seriesfile.Capture
	var shots []Shot
	take := func(c seriesfile.Capture) {
		b.rail = 5 + float64(len(series)%4)/100
		c.Dir = strconv.Itoa(len(series))
		series, shots = append(series, c), append(shots, b.shot())
	}
	take(seriesfile.Capture{})
	take(seriesfile.Capture{})
	for r := 1; r <= 2; r++ {
		b.noFuse = true
		take(seriesfile.Capture{Trouble: "fuse-out", Of: "fuse", Round: r, Step: 1, Act: "machine-remove"})
		b.noFuse = false
		take(seriesfile.Capture{Trouble: "fuse-out", Of: "fuse", Round: r, Step: 2, Act: "machine-reseat"})
	}
	got := one(t, Judge(series, shots))
	want := []Changed{{1, fuse, Present, ""}, {2, fuse, "", Present}}
	if got.Verdict != Said || !slices.Equal(got.Changes, want) {
		t.Errorf("%s with changes %+v, want said with the sensor alone, gone and back", got.Verdict, got.Changes)
	}
	for i := range shots { // a sensor that falls while the fuse is out, by more than it moves at rest
		s := shots[i].Sensors[rail]
		if series[i].Step == 1 {
			s.Reading = new(1.0)
		}
		shots[i].Sensors[rail] = s
	}
	if got := one(t, Judge(series, shots)); len(got.Followed) != 1 || got.Followed[0].At != rail {
		t.Errorf("followed %+v, want the rail", got.Followed)
	}
}

// What gave no answer has not changed, nor has what is under it.
func TestUnread(t *testing.T) {
	for _, at := range []string{fuse, "/redfish/v1/Chassis/1/Sensors"} {
		b := newBMC()
		series, shots := drive(b, heated, func(n int) {
			if b.unread = ""; n > 1 && n%3 == 1 {
				b.unread = at
			}
		})
		if got := one(t, Judge(series, shots)); len(got.Changes) != 1 || got.Changes[0].Step != 2 || len(got.Entries) != 2 {
			t.Errorf("with %s unread after each round: %+v, want its fall and not its way back", at, got.Changes)
		}
	}
}

// The last round of a series may have been broken off. It does not count.
func TestBrokenOff(t *testing.T) {
	b := newBMC()
	series, shots := drive(b, heated, nil)
	got := one(t, Judge(series[:len(series)-1], shots[:len(shots)-1]))
	if got.Rounds != 2 || got.Verdict != Said || len(got.Entries) != 2 {
		t.Errorf("%+v", got)
	}
	if r := Judge(series[:3], shots[:3]); len(r.Troubles) != 1 || r.Troubles[0].Verdict != Void ||
		!slices.Contains(r.Troubles[0].Why, whyEnd) {
		t.Errorf("of a first round broken off: %+v", r.Troubles)
	}
}

// The lines hold no text of an entry, which is as private as the capture it is of.
func TestText(t *testing.T) {
	b := newBMC()
	series, shots := drive(b, heated, swings(b))
	const want = "rest captures 2, entries 1 in 1 shapes, restless sensors 1\n" +
		"rest restless - " + rail + "\n" +
		"fuse-hot said, rounds 3\n" +
		"fuse-hot followed - " + fuse + "\n" +
		"fuse-hot entry 2 " + events + "\n" +
		"fuse-hot entry 3 " + events + "\n" +
		"fuse-hot change 2 " + fuse + "#/Status/Health \"OK\" to \"Critical\"\n" +
		"fuse-hot change 3 " + fuse + "#/Status/Health \"Critical\" to \"OK\"\n" +
		"fuse-hot aside - 9 of chatter, 0 not in every round\n"
	if got := Judge(series, shots).Text(strings.Clone); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	const oem = `quiet, "said" unit 7`
	r := Result{Troubles: []Trouble{{ID: "out", Verdict: Said, Rounds: 2, Changes: []Changed{{1, "/a b", "On", oem}}}}}
	if got := r.Text(func(string) string { return "shown" }); !strings.HasSuffix(got,
		"out change 1 shown \"On\" to \"other\"\n") {
		t.Errorf("a state in words of the BMC's own is printed as %q", got)
	}
}
