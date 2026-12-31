// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/internal/heard"
	rowform "github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/signal"
	"github.com/sineferro/roost/start/admission"
	"github.com/sineferro/roost/testing/authortest"
)

// printed is what the series in dir has the roost state, as it is printed.
func printed(t *testing.T, roost, dir string) string {
	t.Helper()
	req := Request{Roost: roost}
	s, err := Series(req, dir)
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.Propose(req, "")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, p := range all {
		out.WriteString(p.Text())
	}
	return out.String()
}

// closes applies what the series in dir proposes to the roost and holds that the roost is then a good one, that differences of
// the two are left, and that nothing more is proposed but what is judged. It gives what was proposed.
func closes(t *testing.T, roost, dir string, left int) string {
	t.Helper()
	text := printed(t, roost, dir)
	authortest.ApplyPrinted(t, roost, text)
	r, err := roostdir.Open(roost)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.Checked(); err != nil {
		t.Errorf("with the proposals applied the roost is refused: %v\n%s", err, text)
		return text
	}
	if s := heldTo(t, roost, dir); s.Differences() != left {
		t.Errorf("%d differences are left, want %d\n%s%s", s.Differences(), left, text, SeriesText(s.Result))
	}
	for _, f := range authortest.ReadPrinted(t, printed(t, roost, dir)) {
		if strings.TrimSpace(f.YAML) != "" {
			t.Errorf("a second run proposes at %s of %s:\n%s", f.At, f.File, f.YAML)
		}
	}
	return text
}

const seriesProposed = `---
# proposed: gpu-hot limit 1
# file: platforms/limits/hardware.yaml
# at: /limits/gpu-hot
# judgement: upper-critical: past it at 95 and not at 88, and the sensor publishes 90
# judgement: upper-critical: over at 86 and not at 88, so the hysteresis is from 2 to under 4, and the least is given
# judgement: the sensor publishes upper-fatal 105 too, which this trouble did not pass, so it is left out
of: gpu1.temp0
from: captured
upper-critical: 90
hysteresis: 2
---
# proposed: gpu-hot log-entry 1
# file: platforms/limits/controllers/bmc/L1.yaml
# at: /capabilities/event-log/logs/events/entries/gpu-hot-upper-critical
entryType: Event
severity: Critical
message: "GPU1 is over {limit:0} at {value:1}"
from: "series, gpu-hot: past it at 95 and not at 88"
---
# proposed: gpu-hot log-entry 1
# file: platforms/limits/controllers/bmc/L1.yaml
# at: /capabilities/event-log/logs/events/entries/gpu-hot-upper-critical-clear
entryType: Event
severity: OK
message: "GPU1 is under {limit:0} at {value:1}"
from: "series, gpu-hot: over at 86 and not at 88"
---
# proposed: gpu-hot alarm 1
# file: platforms/limits/hardware.yaml
# at: /alarms/gpu-hot-upper-critical
when:
  past: gpu1.temp0.upper-critical
health:
  of: gpu1
  is: critical
log:
  - in: events
    entry: gpu-hot-upper-critical
    clear: gpu-hot-upper-critical-clear
---
# proposed: gpu-hot row 4
# file: platforms/limits/controllers/bmc/L1.yaml
# at: /stated
- at: "/redfish/v1/Chassis/1/Sensors/GPU1_Temp#/Reading"
  source: "q:gpu1.temp0"
  form: as-captured
- at: "/redfish/v1/Chassis/1/Sensors/GPU1_Temp#/Thresholds/UpperCritical/Reading"
  source: "q:gpu1.temp0.upper-critical"
  form: as-captured
- at: "/redfish/v1/Chassis/1/Sensors/GPU1_Temp#/Status/Health"
  source: "l:gpu1.temp0"
- at: "/redfish/v1/Systems/1/Processors/GPU1#/Status/Health"
  source: gpu1.health
`

// noLogText is what is left of the logs of the machine of limits without any.
const noLogText = `  event-log:
    logs:
      # DMTF's messages stand in for the words of a firmware, and the sensors' events are the SEL's.
      events: {service: /redfish/v1/Systems/1/LogServices/Events, capacity: 32, full: wrap}
`

// carried has the host carry GPU 1.
const carried = `statechart:
  gpu1: {parent: host, regions: [power], parentEvents: {ac-loss: propagate, ac-restore: propagate, standby: propagate,
    host-reset: propagate, dc-cycle: propagate, ac-cycle: propagate}}
`

// A roost that says nothing of a GPU which gets too hot comes to say all that the firmware does.
func TestSeriesPropose(t *testing.T) {
	text := closes(t, limitsRoost(t, bare...), take(t, newHotGPU(), "gpu-hot"), 0)
	if text != seriesProposed {
		t.Errorf("got\n%swant\n%s", text, seriesProposed)
	}
}

func TestSeriesProposes(t *testing.T) {
	noLog := func(from, to string) edit { return edit{limitsSet, from, to} }
	for name, c := range map[string]struct {
		edits    []edit
		firm     func(f *hotGPU)
		troubles []string
		left     int
		has, not []string
	}{
		"words in place of DMTF's": {nil, nil, []string{"gpu-hot"}, 0,
			[]string{"# replaces: /alarms/gpu-hot/log\n",
				"at gpu-hot\n# judgement: it spoke for every signal that gpu{i}.temp0.upper-critical fits, and the series " +
					"is of " +
					"gpu1.temp0\n[]\n", "# at: /alarms/gpu-hot-upper-critical\n",
				"# at: /capabilities/event-log/logs/events/entries/gpu-hot-upper-critical\n",
				"# at: /capabilities/event-log/logs/events/entries/gpu-hot-upper-critical-clear\n",
				"message: \"GPU1 is over {limit:0} at {value:1}\""},
			[]string{"at: /limits/", "/stated", whyStray, "health:"}},
		"silence in place of DMTF's": {nil, func(f *hotGPU) { f.silent = true }, []string{"gpu-hot"}, 0,
			[]string{"# replaces: /alarms/gpu-hot/log\n"}, []string{"/entries"}},
		"another number and hysteresis": {[]edit{{limitsHW, "upper-critical: 90, upper-fatal: 105, hysteresis: 3",
			"upper-critical: 91, upper-fatal: 105, hysteresis: 10"}}, nil, []string{"gpu-hot"}, 0,
			[]string{"# replaces: /limits/gpu-hot/upper-critical\n", "\n90\n", "# replaces: /limits/gpu-hot/hysteresis\n",
				"\n2\n",
				"from 2 to under 4", "of every signal that gpu{i}.temp0 fits"}, []string{"/limits/gpu-hot-"}},
		"a limit that no sensor publishes": {bare, func(f *hotGPU) { f.unlimited = true }, []string{"gpu-hot"}, 0,
			[]string{"upper-critical: 95\n", "past it at 95 and not at 88", "publishes no number"},
			[]string{"Thresholds"}},
		"no log": {append(slices.Clone(bare), noLog("  event-service: {subscriptions: 2, streams: 1, timeout: 5s}\n", ""),
			noLog("  sel: {log: events}\n", ""), noLog(noLogText, ""),
			edit{limitsHW, "critical}, log: [{in: events}]}", "critical}}"}), nil, []string{"gpu-hot"}, 0,
			[]string{"# at: /capabilities/event-log/logs/events\n",
				"service: \"/redfish/v1/Systems/1/LogServices/Events\"\n", "capacity: 512\n"},
			nil},
		"a part that is pulled": {nil, func(f *hotGPU) { f.sick = "yes" }, []string{"gpu-out"}, 2,
			[]string{"# at: /alarms/gpu-out\n", "key: \"f:gpu1.absent\"", "of: host\n", "is: critical\n",
				"entries/gpu-out\n", "entries/gpu-out-clear\n", "clear: gpu-out-clear\n"}, []string{"/limits/gpu"}},
		"a pull that nobody says anything of": {nil, nil, []string{"gpu-out"}, 0, nil, []string{"proposed"}},
		"a sensor that did not follow": {nil, func(f *hotGPU) { f.deaf, f.silent, f.calm = true, true, true },
			[]string{"gpu-hot"}, 7,
			[]string{"# proposed: gpu-hot unassigned 7\n", whyUnreached}, []string{"/alarms/"}},
		"an entry of another sensor": {nil, func(f *hotGPU) { f.stray = true }, []string{"gpu-hot"}, 0,
			[]string{"# at: /capabilities/event-log/logs/events/entries/gpu-hot-upper-critical-2\n# judgement: " + whyStray},
			nil},
		"a firmware that says nothing at all": {nil, func(f *hotGPU) { f.silent, f.calm, f.healthy = true, true, true },
			[]string{"gpu-hot"},
			4, []string{"# replaces: /alarms/gpu-hot/log\n", "# proposed: gpu-hot unassigned 4\n", "unheard at step 2, " +
				gpuPart + gpuHealth},
			[]string{"/entries"}},
		"an entry that a file states by hand": {[]edit{noLog("full: wrap}", "full: wrap, entries: {"+
			"on: {entryType: Event, severity: Critical, message: hot}, "+
			"twice: {entryType: Event, severity: Critical, message: too}}}"), {limitsHW,
			"gpu{i}.temp0.upper-critical\"}, health: " +
				"{of: \"gpu{i}\"", "gpu1.temp0.upper-critical\"}, health: {of: gpu1"}, {limitsHW,
			"critical},\n    log: [{in: events}]",
			"critical},\n    log: [{in: events, entry: on}, {in: events, entry: twice}]"}}, nil,
			[]string{"gpu-hot"}, 1, []string{"# replaces: /capabilities/event-log/logs/events/entries/on\n",
				"the log events says twice there", "entries/gpu-hot-upper-critical-clear\n"},
			[]string{"entries/gpu-hot-upper-critical\n"}},
		"a second log": {nil, func(f *hotGPU) {
			f.more = func() []answer {
				const log = "/redfish/v1/Systems/1/LogServices/Fw/Entries"
				var es []string
				for _, e := range f.log {
					es = append(es, strings.ReplaceAll(e, seriesLog, log))
				}
				return []answer{{log, strings.ReplaceAll(logOf(len(es), es...), seriesLog, log)}}
			}
		}, []string{"gpu-hot"}, 0, []string{"# at: /capabilities/event-log/logs/fw\n",
			"logs/fw/entries/gpu-hot-upper-critical-clear\n",
			"does not show /redfish/v1/Systems/1/LogServices/Fw: "}, nil},
		"a reading of another signal": {[]edit{noLog("source: \"q:gpu{i}.temp0\"", "source: \"q:gpu{i}.power\"")}, nil,
			[]string{"gpu-hot"}, 1, []string{"show q:gpu1.power, and the series shows it to be q:gpu1.temp0: settle it by hand"},
			nil},
		"an entry at no limit": {nil, func(f *hotGPU) {
			f.before = func(int) {
				if f.temp == "88" {
					f.say("OK", "The fans went up")
				}
			}
		}, []string{"gpu-hot"}, 2, []string{"entries that came at a reading which passes no limit"}, nil},
		"a rollup of what the host carries": {append(slices.Clone(bare), edit{limitsHW, "statechart:\n", carried},
			noLog("  - {at: \"/redfish/v1/Systems/1#/Status/HealthRollup\", source: host.health-rollup}\n", "")),
			func(f *hotGPU) { f.rolling = "yes" }, []string{"gpu-hot"}, 0,
			[]string{"- at: \"/redfish/v1/Systems/1#/Status/HealthRollup\"\n  source: host.health-rollup\n"}, nil},
		"a rollup of a part that shows no health": {[]edit{{limitsHW, "statechart:\n", carried},
			noLog("  - {at: \"/redfish/v1/Systems/1#/Status/HealthRollup\", source: host.health-rollup}\n", "")},
			func(f *hotGPU) { f.rolling, f.calm = "yes", true }, []string{"gpu-hot"}, 2,
			[]string{"- at: \"/redfish/v1/Systems/1#/Status/HealthRollup\"\n  source: host.health-rollup\n"}, nil},
		"a rollup of what the roost has already": {[]edit{{limitsHW, "statechart:\n", carried},
			noLog("  - {at: \"/redfish/v1/Systems/1#/Status/HealthRollup\", source: host.health-rollup}\n", "")},
			func(f *hotGPU) { f.rolling = "yes" }, []string{"gpu-hot"}, 0,
			[]string{"- at: \"/redfish/v1/Systems/1#/Status/HealthRollup\"\n  source: host.health-rollup\n"},
			[]string{"health:"}},
		"two troubles, one after the other": {bare, nil, []string{"gpu-hot", "gpu-hotter"}, 0,
			[]string{"# proposed: gpu-hot "}, []string{"# proposed: gpu-hotter "}},
		"a rollup": {[]edit{{limitsSet, "  - {at: \"/redfish/v1/Systems/1#/Status/HealthRollup\", source: host.health-rollup}\n",
			""}},
			func(f *hotGPU) { f.rolling = "yes" }, []string{"gpu-hot"}, 2, []string{"no part below it has a health that does"},
			[]string{"health-rollup"}},
		"a brace in the firmware's words": {nil, func(f *hotGPU) { f.over = "GPU {1} %s %s" }, []string{"gpu-hot"}, 1,
			[]string{whyBrace, "gpu-hot-upper-critical-clear"}, []string{"GPU {1}"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newHotGPU()
			if c.firm != nil {
				c.firm(f)
			}
			text := closes(t, limitsRoost(t, c.edits...), take(t, f, c.troubles...), c.left)
			for _, want := range c.has {
				if !strings.Contains(text, want) {
					t.Errorf("no %q in\n%s", want, text)
				}
			}
			for _, not := range c.not {
				if strings.Contains(text, not) {
					t.Errorf("%q in\n%s", not, text)
				}
			}
		})
	}
}

// A log whose old entries may pass for new ones does not tell, and nothing is proposed by it.
func TestSeriesProposesVoid(t *testing.T) {
	f := newHotGPU()
	f.heat("95")
	f.heat("60.5")
	f.unread = true
	f.before = func(n int) { f.unread = n == 0 }
	roost, dir := limitsRoost(t), take(t, f, "gpu-hot")
	s := heldTo(t, roost, dir)
	if got := s.Troubles[0]; got.Verdict != heard.Void || len(got.Why) == 0 || got.Held != nil || s.To != limitsSet {
		t.Errorf("held to %q: %s", s.To, SeriesText(s.Result))
	}
	if got := printed(t, roost, dir); got != "" {
		t.Errorf("of a series that does not tell is proposed:\n%s", got)
	}
}

// What a start would refuse is judged, and not proposed.
func TestSeriesProposesNoStart(t *testing.T) {
	starts := 0
	s, err := Series(Request{Roost: authortest.Empty(t)}, take(t, newHotGPU(), "gpu-hot"))
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.Propose(Request{Roost: limitsRoost(t), Starts: func(_ *roostdir.Roost, req admission.Request) error {
		if starts++; req.Tree != nil {
			return errors.New("no such place")
		}
		return nil
	}}, "")
	if err != nil || len(all) != 1 || starts == 0 {
		t.Fatalf("%d proposals after %d starts, %v", len(all), starts, err)
	}
	for _, f := range all[0].Fragments {
		if f.Value != nil || f.Class != classOther && !strings.Contains(strings.Join(f.Judgements, " "),
			"refused: no such place") {
			t.Errorf("proposed though no node starts with it: %+v", f)
		}
	}
}

func TestSeriesWords(t *testing.T) {
	w := writer{holding: &holding{}, t: heard.Trouble{ID: "hot", Steps: []heard.Step{{Values: []string{"95"}}},
		Followed: []heard.Reading{{Limits: map[string]float64{"upper-critical": 90, "upper-fatal": 105}}}}}
	for text, c := range map[string]struct{ want, why string }{
		"{value} of {upper-critical:2}": {"{value:0} of {limit:2}", ""},
		"{value:6}":                     {"{value:6}", ""},
		"{value:7}":                     {"{value:6}", "more decimals"},
		"{upper-critical:7}":            {"90.0000000", ""},
		"{upper-fatal:1} comes next":    {"105.0 comes next", ""},
		"turn {?}":                      {"turn 0", "0 stands for it"},
		"a {b}":                         {"", whyBrace},
		"{value:999999999}":             {"", whyBrace},
	} {
		v, why := w.words(heard.Heard{Step: 1, Entry: heard.Entry{Severity: "OK", Message: text}}, "upper-critical", "x")
		got := ""
		if v != nil {
			got = memberOf(v.(Map), "message").(string)
		}
		if got != c.want || (c.why == "") != (len(why) == 0) || !strings.Contains(strings.Join(why, " "), c.why) {
			t.Errorf("%q is %q, judged %q; want %q, %q", text, got, why, c.want, c.why)
		}
	}
	if v, why := w.words(heard.Heard{Step: 1}, "", ""); memberOf(v.(Map), "severity") != "OK" || len(why) != 1 {
		t.Errorf("with no severity %v, judged %q", v, why)
	}
}

// A rule has one hysteresis, the least that each of its limits allows, where there is one.
func TestSeriesHysteresis(t *testing.T) {
	at := func(limit string, number, stood, over int64) heard.Passing {
		return heard.Passing{Limit: limit, Number: number * 1e6, Stood: new(stood * 1e6), Over: new(over * 1e6)}
	}
	for name, c := range map[string]struct {
		of   []heard.Passing
		want int64
		says string
		no   bool
	}{
		"both allow it": {[]heard.Passing{at("upper-critical", 90, 85, 80), at("upper-fatal", 105, 103, 98)}, 5e6,
			"from 2 to under 7", false},
		"none does": {[]heard.Passing{at("upper-critical", 90, 85, 80), at("upper-fatal", 105, 103, 102)}, 5e6,
			"settle it by hand", true},
		"never over": {[]heard.Passing{{Limit: "upper-critical"}}, 0, "nothing tells how far back", false},
	} {
		got, why := (&writer{}).hysteresis(c.of)
		says := strings.Join(why, "\n")
		if got != c.want || !strings.Contains(says, c.says) || strings.Contains(says, "settle") != c.no {
			t.Errorf("%s: %d, judged\n%s\nwant %d, %q", name, got, says, c.want, c.says)
		}
	}
}

// What is proposed for a text says, once a log fills it in, what the BMC wrote.
func FuzzSeriesWords(f *testing.F) {
	for _, text := range []string{"at {value:2} of {upper-critical}", "{value}", "{value:7}",
		"{upper-fatal:1} {upper-critical:6}", "{?}",
		"a {b}", "{{value}}", "{value:", "{limit:2}", "{value:999}", "{value:999999999}", "{lower-odd}"} {
		f.Add(text, "95.25")
	}
	f.Fuzz(func(t *testing.T, text, value string) {
		if v, _, ok := signal.Number(value); !ok || plainNumber(v) != value || !utf8.ValidString(text) || len(text) > 1024 {
			return
		}
		tr := heard.Trouble{ID: "hot", Rounds: 1, Steps: []heard.Step{{Values: []string{value}}},
			Followed: []heard.Reading{{Limits: map[string]float64{"upper-critical": 90, "upper-fatal": 105}}}}
		w, e := writer{holding: &holding{}, t: tr}, heard.Heard{Step: 1, Entry: heard.Entry{Severity: "OK", Message: text}}
		v, why := w.words(e, "upper-critical", "")
		if v == nil || len(why) > 0 {
			return
		}
		message := memberOf(v.(Map), "message").(string)
		filled := rowform.Fill(message, map[string]string{"value": value, "limit": "90"})
		if want := writtenIn(tr, e, text, 0); filled != want {
			t.Errorf("%q is stated %q, which a log writes %q, want %q", text, message, filled, want)
		}
	})
}
