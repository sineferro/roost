// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/format/seriesfile"
	"github.com/sineferro/roost/internal/heard"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/statekey"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/machines"
)

const (
	limitsSet = "platforms/limits/controllers/bmc/L1.yaml"
	limitsHW  = "platforms/limits/hardware.yaml"
	gpuTemp   = "/redfish/v1/Chassis/1/Sensors/GPU1_Temp"
	gpuPart   = "/redfish/v1/Systems/1/Processors/GPU1"
	gpuHealth = "#/Status/Health"
)

// gpuLimits, gpuAlarms and gpuRows are what the test roost's machine of limits says of a GPU that gets too hot.
const (
	gpuLimits = `limits:
  gpu-hot: {of: "gpu{i}.temp0", from: invented, upper-critical: 90, upper-fatal: 105, hysteresis: 3,
    turnsOff: {upper-fatal: host}}
`
	gpuAlarms = `  gpu-hot: {when: {past: "gpu{i}.temp0.upper-critical"}, health: {of: "gpu{i}", is: critical},
    log: [{in: events}]}
  gpu-fatal: {when: {past: "gpu{i}.temp0.upper-fatal"}, log: [{in: events}]}
`
	gpuRows = `  - {at: "/redfish/v1/Chassis/1/Sensors/GPU{i}_Temp#/Reading", source: "q:gpu{i}.temp0"}
  - {at: "/redfish/v1/Chassis/1/Sensors/GPU{i}_Temp#/Status/Health", source: "l:gpu{i}.temp0"}
  - {at: "/redfish/v1/Chassis/1/Sensors/GPU{i}_Temp#/Thresholds/UpperCritical/Reading", source: "q:gpu{i}.temp0.upper-critical"}
  - {at: "/redfish/v1/Chassis/1/Sensors/GPU{i}_Temp#/Thresholds/UpperFatal/Reading", source: "q:gpu{i}.temp0.upper-fatal"}
`
)

type edit struct{ file, old, text string }

// limitsRoost is a roost with the test roost's machine of limits, changed by edits. The log that the machine says a second time
// everything in is not in it, and its GPUs are below no computer, so that no rollup is about them.
func limitsRoost(t *testing.T, edits ...edit) string {
	t.Helper()
	dir := authortest.Empty(t)
	own := machines.Own(t)
	for _, tree := range []string{"platforms/limits"} {
		if err := os.CopyFS(filepath.Join(dir, tree), os.DirFS(filepath.Join(own, tree))); err != nil {
			t.Fatal(err)
		}
	}
	authortest.WriteFile(t, dir, "machines/limits.yaml", string(authortest.ReadFile(t, own, "machines/limits.yaml")))
	set := string(authortest.ReadFile(t, dir, limitsSet))
	from, to := strings.Index(set, "      # A log in the words"), strings.Index(set, "  event-service:")
	authortest.WriteFile(t, dir, limitsSet, set[:from]+set[to:])
	hw := string(authortest.ReadFile(t, dir, limitsHW))
	hw, _, _ = strings.Cut(hw, "  gpu1:\n    parent: host\n")
	authortest.WriteFile(t, dir, limitsHW, hw)
	authortest.Edit(t, dir, limitsHW, ", {in: own, entry: hot, clear: cool, standing: true}", "")
	for _, e := range edits {
		authortest.Edit(t, dir, e.file, e.old, e.text)
	}
	return dir
}

// bare are the edits that leave the machine of limits with nothing that a GPU which gets too hot does.
var bare = []edit{
	{limitsHW, gpuLimits, ""}, {limitsHW, gpuAlarms, ""}, {limitsSet, gpuRows, ""},
	{limitsHW, `"past(gpu1.temp0.upper-critical, 300, 700)"`, "700"},
	{limitsHW, `"past(gpu2.temp0.upper-critical, 300, 700)"`, "700"},
	{limitsSet, `  - {at: "/redfish/v1/Systems/1/Processors/GPU1#/Status/Health", source: gpu1.health}` + "\n", ""},
	{limitsSet, `  - {at: "/redfish/v1/Systems/1/Processors/GPU2#/Status/Health", source: gpu2.health}` + "\n", ""},
	{limitsSet, "assertionMask: 0x0a00, deassertionMask: 0x6a00, readingMask: 0x3030, maximum: 255,\n        " +
		"capabilities: {thresholdAccess: 2, hysteresisSupport: 2}, idString: GPU1 Temp}", "maximum: 255, idString: GPU1 Temp}"},
	{limitsSet, "assertionMask: 0x0a00, deassertionMask: 0x6a00, readingMask: 0x30, maximum: 255,\n        " +
		"capabilities: {thresholdAccess: 1, hysteresisSupport: 1}, idString: GPU2 Temp}", "maximum: 255, idString: GPU2 Temp}"},
}

// hotGPU is an invented firmware, which says that GPU 1 got too hot at 90 and cooled below 87.
type hotGPU struct {
	log               []string // entries, as JSON members
	temp              string
	hot, out          bool
	silent            bool // its log says nothing
	unread            bool // its log gives no answer
	stray             bool // it says something of GPU 2 too
	calm              bool // the GPU stays healthy
	unlimited         bool // its sensor publishes no limits
	sick              string
	deaf              bool // its sensor stays at rest
	healthy           bool // its sensor does
	over, under       string
	origin            string
	trips             bool // the machine goes off
	severity, rolling string
	before            func(n int)     // is told the count of the captures before each
	more              func() []answer // what else it answers
	steps             [][]string      // of each round, what the GPU is held at
}

func newHotGPU() *hotGPU {
	return &hotGPU{temp: "60.5", over: "GPU1 is over %s at %s", under: "GPU1 is under %s at %s", severity: "Critical",
		steps: [][]string{{"88", "95", "88", "86", "60.5"}, {"88", "97", "88", "86", "60.5"}}}
}

func (f *hotGPU) say(severity, text string) {
	id := fmt.Sprintf("%s/%d", seriesLog, len(f.log)+1)
	f.log = append(f.log, fmt.Sprintf(`{"@odata.id":%q,"@odata.type":"#LogEntry.v1_9_0.LogEntry","EntryType":"Event",`+
		`"Severity":%q,"Created":"2026-01-01T00:%02d:00Z","Message":%q,"Links":{"OriginOfCondition":{"@odata.id":%q}}}`,
		id, severity, len(f.log), text, f.origin))
}

func (f *hotGPU) heat(v string) {
	n, _ := strconv.ParseFloat(v, 64)
	was := f.hot
	f.temp, f.hot = v, n >= 90 || f.hot && n >= 87
	switch said := fmt.Sprintf("%.1f", n); {
	case f.silent || was == f.hot:
	case f.hot:
		f.say(f.severity, fmt.Sprintf(f.over, "90", said))
		if f.stray {
			f.say("Warning", "GPU2_Temp is seen")
		}
	default:
		f.say("OK", fmt.Sprintf(f.under, "90", said))
	}
}

func (f *hotGPU) answers() []answer {
	health := func(ill bool) string {
		if ill {
			return "Critical"
		}
		return "OK"
	}
	limits, temp := `{"UpperCritical":{"Reading":90},"UpperFatal":{"Reading":105}}`, f.temp
	if f.unlimited {
		limits = "{}"
	}
	if f.deaf {
		temp = "60.5"
	}
	var more []answer
	if f.more != nil {
		more = f.more()
	}
	log := logOf(len(f.log), f.log...)
	if f.unread {
		log = `{"@odata.id":`
	}
	return append(more, []answer{{seriesLog, log},
		{gpuTemp, fmt.Sprintf(`{"@odata.id":%q,"@odata.type":"#Sensor.v1_2_0.Sensor","Name":"GPU1 Temp","Reading":%s,`+
			`"Thresholds":%s,"Status":{"Health":%q}}`, gpuTemp, temp, limits, health(f.hot && !f.deaf && !f.healthy))},
		{gpuPart, fmt.Sprintf(`{"@odata.id":%q,"@odata.type":"#Processor.v1_20_0.Processor","Id":"GPU1",`+
			`"Status":{"Health":%q}}`, gpuPart, health(f.hot && !f.calm))},
		{"/redfish/v1/Systems/1", fmt.Sprintf(`{"@odata.id":"/redfish/v1/Systems/1","@odata.type":`+
			`"#ComputerSystem.v1_20_0.ComputerSystem","Id":"1","PowerState":%q,"Status":{"Health":%q,"HealthRollup":%q}}`,
			map[bool]string{false: "On", true: "Off"}[f.trips && f.hot],
			health(f.sick != "" && f.out), health(f.rolling != "" && f.hot))}}...)
}

// take writes a series of f into a directory: two captures at rest, and the rounds of a trouble of each kind asked for.
func take(t *testing.T, f *hotGPU, troubles ...string) string {
	t.Helper()
	unverified(t)
	roost, dir := authortest.Empty(t), t.TempDir()
	text, n := seriesHead, 0
	shot := func(more string) {
		if f.before != nil {
			f.before(n)
		}
		name := fmt.Sprintf("c%d", n)
		n++
		authortest.Capture(t, roost, "limits", name)
		for _, a := range f.answers() {
			grow(t, roost, name, a.at, a.body)
		}
		for _, end := range []string{"", ".sanitize-report.json"} {
			if err := os.Rename(filepath.Join(roost, roostdir.SanitizedDir, name+end), filepath.Join(dir, name+end)); err != nil {
				t.Fatal(err)
			}
		}
		text += "  - {dir: " + name + more + "}\n"
	}
	shot("")
	shot("")
	for _, trouble := range troubles {
		for round := 1; round <= len(f.steps); round++ {
			if trouble == "gpu-out" {
				f.out = true
				if f.sick != "" {
					f.say("Warning", "GPU1 is gone")
				}
				shot(fmt.Sprintf(", trouble: gpu-out, of: gpu1, round: %d, step: 1, act: machine-remove", round))
				if f.out = false; f.sick != "" {
					f.say("OK", "GPU1 is back")
				}
				shot(fmt.Sprintf(", trouble: gpu-out, of: gpu1, round: %d, step: 2, act: machine-reseat", round))
				continue
			}
			for i, v := range f.steps[round-1] {
				f.heat(v)
				shot(fmt.Sprintf(", trouble: %s, of: gpu1, round: %d, step: %d, act: machine-hold, signal: gpu1.temp0, value: %q",
					trouble, round, i+1, v))
			}
		}
	}
	write(t, dir, seriesfile.Name, text)
	return dir
}

func heldTo(t *testing.T, roost, dir string) SeriesRead {
	t.Helper()
	req := Request{Roost: roost}
	s, err := Series(req, dir)
	if err == nil {
		s, err = s.HeldTo(req, "")
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// heldLines are the findings of the trouble id of s, each on a line, with their places cut to what tells them apart.
func heldLines(s SeriesRead, id string) string {
	var out strings.Builder
	short := strings.NewReplacer(seriesLog, "log", gpuTemp, "temp", gpuPart, "gpu", "/redfish/v1/Systems/1", "system", "#/", " ")
	for _, tr := range s.Troubles {
		if tr.ID == id {
			for _, f := range tr.Held {
				fmt.Fprintf(&out, "%s %d %s\n", f.Class, f.Step, strings.TrimSpace(short.Replace(f.At)+f.Why))
			}
		}
	}
	return out.String()
}

func TestSeriesHeld(t *testing.T) {
	const same = "alike 0 temp Reading\nalike 0 temp Thresholds/UpperCritical/Reading\n"
	const healthy = "alike 2 temp Status/Health\nalike 2 gpu Status/Health\nalike 4 temp Status/Health\nalike 4 gpu " +
		"Status/Health\n"
	inDMTF := func(f *hotGPU) {
		f.over = "Sensor 'gpu1.temp0' reading of %[2]s (Cel) is above the %[1]s upper critical threshold."
		f.under = "Sensor 'gpu1.temp0' reading of %[2]s (Cel) is above the %[1]s."
	}
	for name, c := range map[string]struct {
		edits       []edit
		firm        func(f *hotGPU)
		want        string
		differences int
	}{
		"words of its own": {nil, nil, same + "otherwise 2 log\notherwise 4 log\n" +
			"alike 2 temp Status/Health\nalike 2 gpu Status/Health\nalike 4 temp Status/Health\nalike 4 gpu Status/Health\n", 2},
		"nothing in the log": {nil, func(f *hotGPU) { f.silent = true }, same + "unheard 2 log\nunheard 4 log\n" +
			"alike 2 temp Status/Health\nalike 2 gpu Status/Health\nalike 4 temp Status/Health\nalike 4 gpu Status/Health\n", 2},
		"a health that stays": {nil, func(f *hotGPU) { inDMTF(f); f.calm = true }, same + "otherwise 2 log\notherwise 4 log\n" +
			"alike 2 temp Status/Health\nunheard 2 gpu Status/Health\nalike 4 temp Status/Health\nunheard 4 gpu Status/Health\n",
			4},
		"a roost that states nothing": {bare, nil, "unstated 0 temp Reading\nunstated 0 temp Thresholds/UpperCritical/Reading\n" +
			"unstated 2 log\nunstated 4 log\n" +
			"unstated 2 temp Status/Health\nunstated 2 gpu Status/Health\n" +
			"unstated 4 temp Status/Health\nunstated 4 gpu Status/Health\n", 8},
		"a hysteresis too great, and another number": {[]edit{{limitsHW, "upper-critical: 90, upper-fatal: 105, hysteresis: 3",
			"upper-critical: 91, upper-fatal: 105, hysteresis: 10"}}, func(f *hotGPU) { f.silent = true },
			"alike 0 temp Reading\notherwise 0 temp Thresholds/UpperCritical/Reading\nunheard 2 log\nunheard 5 log\n" +
				"alike 2 temp Status/Health\nalike 2 gpu Status/Health\nunstated 4 temp Status/Health\nunstated 4 gpu " +
				"Status/Health\n" +
				"unheard 5 temp Status/Health\nunheard 5 gpu Status/Health\n", 7},
		"the words of one round alone": {[]edit{{limitsHW, "critical},\n    log: [{in: events}]", "critical},\n    " +
			"log: [{in: events, entry: on}]"}, {limitsSet, "full: wrap}",
			"full: wrap, entries: {on: {entryType: Event, severity: Critical, message: GPU1 is over 90 " +
				"at 95.0}}}"}},
			nil, same + "otherwise 2 log\nunstated 4 log\n" + healthy, 2},
		"the words of the firmware, of the system": {[]edit{{limitsHW, "critical},\n    log: [{in: events}]", "critical},\n    " +
			"log: [{in: events, entry: on, clear: off}]"}, {limitsSet, "full: wrap}", `full: wrap, entries: {
        on: {entryType: Event, severity: Critical,
          message: "GPU{i} is over {limit:0} at {value:1}", origin: "{system}"},
        off: {entryType: Event, severity: OK,
          message: "GPU{i} is under {limit:0} at {value:1}", origin: "/redfish/v1/Systems/1"}}}`}},
			func(f *hotGPU) { f.origin = "/redfish/v1/Systems/1" }, same + "alike 2 log\nalike 4 log\n" + healthy, 0},
		"the number of the capture": {[]edit{{limitsHW, "upper-critical: 90", "upper-critical: captured"}}, nil,
			same + "otherwise 2 log\notherwise 4 log\n" + healthy, 2},
		"a reading of another signal": {[]edit{{limitsSet, "source: \"q:gpu{i}.temp0\"", "source: \"q:gpu{i}.power\""}}, nil,
			"otherwise 0 temp Reading\n" + same[len("alike 0 temp Reading\n"):] + "otherwise 2 log\notherwise 4 log\n" + healthy,
			3},
		"another fatal limit": {[]edit{{limitsHW, "upper-fatal: 105", "upper-fatal: 106"}}, nil,
			same + "otherwise 0 temp Thresholds/UpperFatal/Reading\notherwise 2 log\notherwise 4 log\n" + healthy, 3},
		"past at the first step": {nil, func(f *hotGPU) { f.steps = [][]string{{"95", "60.5"}, {"97", "60.5"}} },
			same + "otherwise 1 log\notherwise 2 log\nalike 1 temp Status/Health\nalike 1 gpu Status/Health\n" +
				"alike 2 temp Status/Health\nalike 2 gpu Status/Health\n", 2},
		"a state that is not worked out": {nil, func(f *hotGPU) {
			f.trips = true
		}, same + "otherwise 2 log\notherwise 4 log\nalike 2 temp Status/Health\nalike 2 gpu Status/Health\n" +
			"alike 4 temp Status/Health\nalike 4 gpu Status/Health\nunheld 2 system PowerState\nunheld 4 system PowerState\n", 2},
		"a GPU that is hot at rest": {nil, func(f *hotGPU) {
			f.temp, f.hot, f.steps = "95", true, [][]string{{"60.5", "95"}, {"61", "95"}}
		}, "alike 0 temp Reading\notherwise 1 log\notherwise 2 log\nalike 1 temp Status/Health\nalike 1 gpu Status/Health\n" +
			"alike 2 temp Status/Health\nalike 2 gpu Status/Health\n", 2},
		"sessions that come and go": {nil, func(f *hotGPU) {
			f.more = func() []answer {
				at := "/redfish/v1/SessionService/Sessions/" + map[bool]string{false: "1", true: "2"}[f.hot]
				return []answer{{at, fmt.Sprintf(`{"@odata.id":%q,"@odata.type":"#Session.v1_5_0.Session"}`, at)}}
			}
		}, same + "otherwise 2 log\notherwise 4 log\n" + healthy, 2},
		"one round alone": {nil, func(f *hotGPU) { f.steps = f.steps[:1] }, "", 0},
		"a sensor that swings by itself": {nil, func(f *hotGPU) {
			f.before = func(n int) {
				if n < 2 {
					f.temp = []string{"60.5", "93"}[n]
				}
			}
		}, "unheld 0 " + whySwings + "\n", 0},
		"a sensor that does not follow": {nil, func(f *hotGPU) { f.deaf, f.silent, f.calm = true, true, true },
			"unheard 0 temp Reading\nunheard 2 log\nunheard 4 log\nunheard 2 temp Status/Health\nunheard 2 gpu Status/Health\n" +
				"unheard 4 temp Status/Health\nunheard 4 gpu Status/Health\n", 7},
	} {
		t.Run(name, func(t *testing.T) {
			f := newHotGPU()
			if c.firm != nil {
				c.firm(f)
			}
			s := heldTo(t, limitsRoost(t, c.edits...), take(t, f, "gpu-hot"))
			if got := heldLines(s, "gpu-hot"); got != c.want || s.Differences() != c.differences {
				t.Errorf("%d differences, want %d\n%swant\n%s", s.Differences(), c.differences, got, c.want)
			}
		})
	}
}

// A part that is pulled is held to what the roost says of its absence. Where neither says anything, that is told, and is no
// difference.
func TestSeriesHeldPulled(t *testing.T) {
	roost := limitsRoost(t)
	if got := heldLines(heldTo(t, roost, take(t, newHotGPU(), "gpu-out")), "gpu-out"); got != "nothing 0 \n" {
		t.Errorf("of a pull that nobody says anything of: %s", got)
	}
	f := newHotGPU()
	f.sick = "yes"
	s := heldTo(t, roost, take(t, f, "gpu-out"))
	if got, want := heldLines(s, "gpu-out"), "unstated 1 log\nunstated 2 log\nunstated 1 system Status/Health\n"+
		"unstated 2 system Status/Health\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	authortest.Edit(t, roost, limitsHW, "alarms:\n",
		"alarms:\n  gpu-out: {when: {key: \"f:gpu{i}.absent\"}, health: {of: host, is: critical}}\n")
	if got, want := heldLines(heldTo(t, roost, take(t, f, "gpu-out")), "gpu-out"), "unstated 1 log\nunstated 2 log\n"+
		"alike 1 system Status/Health\nunheard 1 system Status/HealthRollup\nalike 2 system Status/Health\n"+
		"unheard 2 system Status/HealthRollup\n"; got != want {
		t.Errorf("with an alarm of the host's health: got\n%swant\n%s", got, want)
	}
}

// The series of a simulated BMC against that of a firmware tells what each says that the other does not, and no difference in
// when
// or how often.
func TestSeriesAgainst(t *testing.T) {
	series := func(f *hotGPU) SeriesRead {
		s, err := Series(Request{Roost: authortest.Empty(t)}, take(t, f, "gpu-hot"))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	real, simulated := newHotGPU(), newHotGPU()
	for range 5 {
		simulated.say("OK", "Somebody logged in")
	}
	if s := series(real).Against(series(simulated)); s.Differences() != 0 || s.To == "" {
		t.Errorf("of the same answers, held to %q:\n%s", s.To, heldLines(s, "gpu-hot"))
	}
	simulated = newHotGPU()
	simulated.severity, simulated.calm = "Warning", true
	want := "alike 0 temp\notherwise 2 log\nalike 4 log\nalike 2 temp Status/Health\nunstated 2 gpu Status/Health\n" +
		"alike 4 temp Status/Health\nunstated 4 gpu Status/Health\n"
	if got := heldLines(series(real).Against(series(simulated)), "gpu-hot"); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// Two trees that have the signals leave it open which the series is of.
func TestSeriesHeldOfTwo(t *testing.T) {
	roost, dir := limitsRoost(t), take(t, newHotGPU(), "gpu-hot")
	if err := os.CopyFS(filepath.Join(roost, "platforms/twin"), os.DirFS(filepath.Join(roost, "platforms/limits"))); err != nil {
		t.Fatal(err)
	}
	if s := heldTo(t, roost, dir); s.To != "" {
		t.Errorf("held to %q, though two fit", s.To)
	}
	s, err := Series(Request{Roost: roost}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if s, err = s.HeldTo(Request{Roost: roost}, limitsSet); err != nil || s.To != limitsSet || s.Differences() != 2 {
		t.Errorf("held to %q with %d differences, %v; want the one asked for", s.To, s.Differences(), err)
	}
}

func TestSeriesSame(t *testing.T) {
	trouble := heard.Trouble{Rounds: 2, Steps: []heard.Step{{Values: []string{"95", "97.25"}}},
		Followed: []heard.Reading{{Limits: map[string]float64{"upper-critical": 90}}}}
	said := heard.Heard{Step: 1, Entry: heard.Entry{Type: "Event", Severity: "OK", MessageID: "A.1.0.B", Origin: "/redfish/v1/",
		Message: "at {value:2} of {upper-critical}, turn {?}", Args: []string{"{value:1}"}}}
	stated := func(change func(e *platform.LogEntry)) []platform.LogEntry {
		out := []platform.LogEntry{{Message: "at 95.00 of 90, turn -3.5", MessageArgs: []string{"95.0"}},
			{Message: "at 97.25 of 90, turn 0", MessageArgs: []string{"97.2"}}}
		for i := range out {
			out[i].EntryType, out[i].Severity, out[i].MessageID, out[i].Origin = "Event", "OK", "A.1.0.B", "/redfish/v1"
		}
		change(&out[1])
		return out
	}
	if !same(trouble, said, stated(func(*platform.LogEntry) {})) {
		t.Error("the same words are taken for others")
	}
	for name, change := range map[string]func(e *platform.LogEntry){
		"type":         func(e *platform.LogEntry) { e.EntryType = "SEL" },
		"severity":     func(e *platform.LogEntry) { e.Severity = "Warning" },
		"message id":   func(e *platform.LogEntry) { e.MessageID = "A.1.0.C" },
		"origin":       func(e *platform.LogEntry) { e.Origin = "/redfish/v2" },
		"argument":     func(e *platform.LogEntry) { e.MessageArgs = []string{"95.0"} },
		"no argument":  func(e *platform.LogEntry) { e.MessageArgs = nil },
		"words before": func(e *platform.LogEntry) { e.Message = "look: " + e.Message },
		"words after":  func(e *platform.LogEntry) { e.Message += "%" },
		"no number":    func(e *platform.LogEntry) { e.Message = "at 97.25 of 90, turn left" },
	} {
		if same(trouble, said, stated(change)) {
			t.Errorf("another %s in one round is taken for the same", name)
		}
	}
}

// A rollup is that of what is carried and is there.
func TestSeriesRollup(t *testing.T) {
	dir := limitsRoost(t, edit{limitsHW, "alarms:\n",
		"alarms:\n  gone: {when: {key: \"f:gpu{i}.absent\"}, health: {of: \"gpu{i}\", is: critical}}\n"},
		edit{limitsHW, "statechart:\n", "statechart:\n  gpu1: {parent: host, regions: [power], parentEvents: {ac-loss: " +
			"propagate, " +
			"ac-restore: propagate, standby: propagate, host-reset: propagate, dc-cycle: propagate, ac-cycle: propagate}}\n"})
	pls, _, err := loaded(os.DirFS(filepath.Join(dir, "platforms/limits")))
	if err != nil {
		t.Fatal(err)
	}
	h := holding{hw: &pls[0].Hardware}
	const hot1, hot2, out1 = "l:gpu1.temp0.upper-critical", "l:gpu2.temp0.upper-critical", "f:gpu1.absent"
	for _, c := range []struct {
		s           stand
		owner, want string
	}{
		{stand{hot1: "95"}, "host", "critical"}, {stand{hot2: "95"}, "host", "ok"}, {stand{hot2: "95"}, statekey.Unit,
			"critical"},
		{stand{out1: ""}, "host", "ok"}, {stand{out1: ""}, "gpu1", "ok"}, {stand{}, statekey.Unit, "ok"},
	} {
		if got := h.rollup(c.s, c.owner); got != c.want {
			t.Errorf("the rollup of %s with %v is %q, want %q", c.owner, c.s, got, c.want)
		}
	}
	gpu := h.hw.Components["gpu2"]
	gpu.Board = "gpu1"
	h.hw.Components["gpu2"] = gpu
	for _, owner := range []string{"gpu1", "host"} {
		if got := h.rollup(stand{hot2: "95"}, owner); got != "critical" {
			t.Errorf("the rollup of %s, which carries the GPU that is hot, is %q", owner, got)
		}
	}
}

// What a sensor of the older lists shows, and one that stands whole in the resource above it, is bound as any other.
func TestSeriesPlaces(t *testing.T) {
	f := newHotGPU()
	f.more = func() []answer {
		ill := map[bool]string{false: "OK", true: "Critical"}[f.hot]
		return []answer{{"/redfish/v1/Chassis/1/Thermal", fmt.Sprintf(`{"@odata.id":"/redfish/v1/Chassis/1/Thermal",`+
			`"@odata.type":"#Thermal.v1_7_0.Thermal","Id":"Thermal","Temperatures":[{"@odata.id":`+
			`"/redfish/v1/Chassis/1/Thermal#/Temperatures/0","Name":"GPU1 Temp","ReadingCelsius":%s,"UpperThresholdCritical":90,`+
			`"Status":{"Health":%q}}]}`, f.temp, ill)},
			{"/redfish/v1/Chassis/1/Boards", fmt.Sprintf(`{"@odata.id":"/redfish/v1/Chassis/1/Boards","Members":[{"@odata.id":`+
				`"/redfish/v1/Chassis/1/Boards/Heat/","@odata.type":"#Sensor.v1_2_0.Sensor","Name":"GPU1 Heat","Reading":%s}]}`,
				f.temp)}}
	}
	roost, dir := limitsRoost(t), take(t, f, "gpu-hot")
	text := closes(t, roost, dir, 0)
	if got := heldLines(heldTo(t, roost, dir), "gpu-hot"); !strings.Contains(got,
		"alike 0 temp Thresholds/UpperCritical/Reading\n") {
		t.Errorf("the limit is not held at the first sensor that shows it:\n%s", got)
	}
	for _, want := range []string{`- at: "/redfish/v1/Chassis/1/Thermal#/Temperatures/0/ReadingCelsius"` +
		"\n  source: \"q:gpu1.temp0\"",
		`- at: "/redfish/v1/Chassis/1/Boards/Heat#/Reading"`,
		`- at: "/redfish/v1/Chassis/1/Thermal#/Temperatures/0/UpperThresholdCritical"` +
			"\n  source: \"q:gpu1.temp0.upper-critical\"",
		`- at: "/redfish/v1/Chassis/1/Thermal#/Temperatures/0/Status/Health"` + "\n  source: \"l:gpu1.temp0\""} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestSeriesUnheld(t *testing.T) {
	roost, dir := limitsRoost(t), take(t, newHotGPU(), "gpu-hot")
	req := Request{Roost: roost}
	s, err := Series(req, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.HeldTo(req, "platforms/limits/controllers/bmc/L9.yaml"); !errors.Is(err, ErrSet) {
		t.Errorf("held to a set that is not there: %v, want %v", err, ErrSet)
	}
	text := string(authortest.ReadFile(t, dir, seriesfile.Name))
	write(t, dir, seriesfile.Name, strings.ReplaceAll(text, "gpu1.temp0", "gpu1.warmth"))
	if s, err = Series(req, dir); err != nil {
		t.Fatal(err)
	}
	if held, err := s.HeldTo(req, ""); err != nil || held.To != "" || held.Troubles[0].Held != nil {
		t.Errorf("of a signal that no platform has: held to %q, %v, want to nothing", held.To, err)
	}
	if _, err := s.Propose(req, ""); !errors.Is(err, ErrNoSet) {
		t.Errorf("proposals with no set: %v, want %v", err, ErrNoSet)
	}
	held, err := s.HeldTo(req, limitsSet)
	if got := heldLines(held, "gpu-hot"); err != nil || got != "unheld 0 "+whyNoSignal+"\n" || held.To != limitsSet {
		t.Errorf("held to the set asked for, %q: %s, %v", held.To, got, err)
	}
	if held.Troubles[0].Held[0].Class != heard.Unheld || slices.Equal(held.Troubles[0].Held, s.Troubles[0].Held) {
		t.Error("the series that was held was changed")
	}
}
