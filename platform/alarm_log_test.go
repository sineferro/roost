// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/statekey"
)

// sensorsOf are the IPMI blocks of a set whose records read the temperature of each GPU, at half a degree a step and with
// thresholds left out, numbered from 0x30. edit changes the text of each record.
func sensorsOf(edit func(string) string, gpus ...int) string {
	out := "ipmi:\n  sel: {log: sel}\n  sdr:\n"
	for _, n := range gpus {
		out += edit(fmt.Sprintf(`    - id: %d
      full: {owner: 0x20, number: 0x%x, entity: {id: 11, instance: %d}, type: 1, eventType: 1, units: {base: 1}, m: 5,
        resultExponent: -1, assertionMask: 0x0a00, deassertionMask: 0x6a00, readingMask: 0x30, maximum: 255,
        capabilities: {thresholdAccess: 1, hysteresisSupport: 1}, idString: GPU%d Temp}
      reading: {source: "q:gpu%d.temp0"}
`, n, 0x2f+n, n, n, n))
	}
	return out
}

func asIs(s string) string { return s }

const sensorRow = `{at: "/redfish/v1/Chassis/1/Sensors/GPU{i}_Temp#/Reading", source: "q:gpu{i}.temp0"}`

// alarmSet is a tree whose BMC has the event log caps and these stated rows and IPMI blocks beside it.
func alarmSet(limits, alarms, caps, rows, ipmi string) map[string]string {
	set, _, _ := strings.Cut(bmcWith(caps), "stated:\n")
	return map[string]string{"hardware.yaml": limitsWith(limits, alarms), bmcSet: set + "stated: [" + rows + "]\n" + ipmi}
}

// logs are a log named sel of these entries.
func logs(entries string) string { return logOf("{"+entries+"}", "") }

// standsIn are an alarm for each limit of hotRule, which DMTF's messages stand in for.
const standsIn = `gpu-hot: {when: {past: "gpu{i}.temp0.upper-critical"}, log: [{in: sel}]}, ` +
	`gpu-hotter: {when: {past: "gpu{i}.temp0.upper-fatal"}, log: [{in: sel}]}`

// toldOf is what the first log of an alarm says at c.
func toldOf(t *testing.T, p *platform.Platform, alarm string, c platform.LogChange) platform.LogEntry {
	t.Helper()
	a, ok := p.Hardware.Alarms[alarm]
	if !ok {
		t.Fatalf("no alarm %s", alarm)
	}
	e, ok := p.Hardware.Teller(&p.Sets["bmc"].ControllerSet).Told(a, a.Log[0], c)
	if !ok {
		t.Errorf("%s says nothing at %+v", alarm, c)
	}
	return e
}

const (
	hotText = `entryType: SEL, severity: Critical, message: "GPU{i} at {value:6} of {limit:6}", ` +
		`messageArgs: ["{value}", "{limit}"]`
)

var (
	passed = platform.LogChange{Key: "l:gpu2.temp0.upper-critical", Text: "95.0", Limit: "90"}
	back   = platform.LogChange{Key: passed.Key, Gone: true, Text: "61.4", Limit: "90"}
)

func TestTold(t *testing.T) {
	entries := "hot: {" + hotText + `, origin: "{system}/Sensors/GPU{i}", event: {fromSensor: true}},
		cool: {` + hotText + `, event: {fromSensor: true, data: "59"}},
		plain: {entryType: Event, severity: OK, message: "is {value}"}`
	p := load(t, tree(alarmSet(hotRule, `gpu-hot: {when: {past: "gpu{i}.temp0.upper-critical"}, log: [{in: sel, entry: hot,
		clear: cool}]}, power: {when: {key: host.power}, log: [{in: sel, entry: plain}]}`, logs(entries), sensorRow,
		sensorsOf(asIs, 1, 2))), b1)

	hot := toldOf(t, p, "gpu-hot", passed)
	if hot.Message != "GPU2 at 95.000000 of 90.000000" || !slices.Equal(hot.MessageArgs, []string{"95.0", "90"}) ||
		hot.Origin != "{system}/Sensors/GPU2" {
		t.Errorf("the entry is %+v", hot)
	}
	want := platform.LogEvent{Generator: "0x0020", SensorType: "Temperature", SensorNumber: 0x31, EventType: 1,
		Direction: "assert", Data: "59beb4"}
	if hot.Event == nil || *hot.Event != want {
		t.Errorf("its event is %+v, want %+v", hot.Event, want)
	}
	cool := toldOf(t, p, "gpu-hot", back)
	if want.Direction, want.Data = "deassert", "59"; cool.Event == nil || *cool.Event != want {
		t.Errorf("the event of the way back is %+v, want %+v", cool.Event, want)
	}
	if got := toldOf(t, p, "power", platform.LogChange{Key: "host.power", Text: "on"}); got.Message != "is on" {
		t.Errorf("the power is told as %q", got.Message)
	}
	lost, a, set := back, p.Hardware.Alarms["gpu-hot"], &p.Sets["bmc"].ControllerSet
	lost.Text = ""
	if e, ok := p.Hardware.Teller(set).Told(a, a.Log[0], lost); ok {
		t.Errorf("a limit whose signal has no reading any more is told to be over: %+v", e)
	}
	if e, ok := p.Hardware.Teller(set).Told(a, platform.AlarmLog{In: "sel", Entry: "hot"}, back); ok {
		t.Errorf("an end that has no entry is told: %+v", e)
	}
	model := set.Capabilities.EventLog.Logs["sel"].Entries
	if model["hot"].MessageArgs[0] != "{value}" || !model["hot"].Event.FromSensor {
		t.Errorf("the model was changed: %+v", model["hot"])
	}
}

// The event of a limit has the LUN of its sensor, and a type that has no name by its number.
func TestCrossingSensor(t *testing.T) {
	entry := "hot: {" + hotText + `, event: {fromSensor: true}}`
	p := load(t, tree(alarmSet(hotRule, `gpu-hot: {when: {past: "gpu{i}.temp0.upper-critical"}, log: [{in: sel, entry: hot}]}`,
		logs(entry), sensorRow, sensorsOf(func(s string) string {
			s = strings.ReplaceAll(s, "type: 1,", "type: 0xc0,")
			return strings.ReplaceAll(s, "owner: 0x20,", "owner: 0x20, lun: 2,")
		}, 1, 2))), b1)
	got := toldOf(t, p, "gpu-hot", passed)
	if got.Event == nil || got.Event.Generator != "0x0220" || got.Event.SensorType != "0xc0" {
		t.Errorf("the event is %+v", got.Event)
	}
}

// The resource of a signal is its sensor's, whichever row the file has first.
func TestOriginIsTheSensor(t *testing.T) {
	const other = `{at: "/redfish/v1/Chassis/1/Thermal#/Temperatures/{i}/ReadingCelsius", source: "q:gpu{i}.temp0"}, `
	got := toldOf(t, load(t, tree(alarmSet(hotRule, standsIn, logs(""), other+sensorRow, "")), b1), "gpu-hot", passed)
	if got.Origin != "/redfish/v1/Chassis/1/Sensors/GPU2_Temp" {
		t.Errorf("the origin is %q", got.Origin)
	}
}

// A row that names a source and one that has holes for it show it in the order of the file, but for one that has a hole left.
func TestOriginIsTheFirstThatShows(t *testing.T) {
	const holed = `{at: "/redfish/v1/Chassis/{i}#/Temp", source: "q:gpu{i}.temp0"}`
	const named = `{at: "/redfish/v1/Chassis/GPU2#/Temp", source: "q:gpu2.temp0"}`
	const other = `{at: "/redfish/v1/Chassis/GPU1#/Temp", source: "q:gpu1.temp0"}`
	const open = `{at: "/redfish/v1/Chassis/{n}#/Temp", source: "q:gpu2.temp0"}`
	for rows, want := range map[string]string{
		other + ", " + holed + ", " + named: "/redfish/v1/Chassis/2",
		other + ", " + named + ", " + holed: "/redfish/v1/Chassis/GPU2",
		open + ", " + named:                 "/redfish/v1/Chassis/GPU2",
		other:                               "",
	} {
		p := load(t, tree(alarmSet(hotRule, standsIn, logs(""), rows, "")), b1)
		if got := toldOf(t, p, "gpu-hot", passed); got.Origin != want {
			t.Errorf("with the rows %s the origin is %q, want %q", rows, got.Origin, want)
		}
	}
}

// What a set says of an alarm it can fill in: from the holes of the key, and the value and the limit where there are some.
func TestAlarmEntries(t *testing.T) {
	const text = "entryType: Event, severity: OK, message: m"
	const hot, out, power = `{past: "gpu{i}.temp0.upper-critical"}`, `{key: "f:gpu{i}.absent"}`, `{key: "{c*}.power", is: "on"}`
	for _, c := range []struct {
		name, when, entry string
		is                error
		says              string
	}{
		{"a value of a region", power, `entryType: Event, severity: OK, message: "{c} is {value}"`, nil, ""},
		{"an origin with a hole", hot, `origin: "/redfish/v1/Chassis/GPU{i}", ` + text, nil, ""},
		{"where it was seen", power, "from: a trial, " + text, nil, ""},
		{"a hole named value", `{key: "f:gpu{value}.absent"}`, text, platform.ErrMalformed, "/alarms/a/when/key: a key that"},
		{"a placeholder of no hole", hot, `entryType: Event, severity: OK, message: "{n}"`, platform.ErrMalformed,
			"/alarms/a/log/0/entry/message: a placeholder that"},
		{"a limit of a region", power, `entryType: Event, severity: OK, message: "{limit}"`, platform.ErrMalformed,
			"/entry/message: a placeholder that"},
		{"a value of a fault that goes", out, `messageArgs: [a, "{value}"], ` + text, platform.ErrMalformed,
			"/clear/messageArgs/1: a placeholder that"},
		{"a brace", hot, `entryType: Event, severity: OK, message: "{"`, platform.ErrMalformed, "/entries/e/message: a brace"},
		{"an origin that is no path", hot, `origin: "GPU{i}", ` + text, platform.ErrMalformed, "/entries/e/origin: no path"},
		{"an event of the controller's beside a hole", hot, `on: [{event: controller-reset}], origin: "/a/{i}", ` + text,
			platform.ErrMalformed, "/entries/e/on: given of an entry"},
		{"an event of the controller's beside an alarm", hot, `on: [{event: controller-reset}], ` + text, nil, ""},
		{"a sensor's event of a region", power, "event: {fromSensor: true}, " + text, platform.ErrMalformed,
			"/entry: an entry with the event of a sensor, which"},
		{"a sensor's event with a type", hot, "event: {fromSensor: true, sensorType: Fan}, " + text, platform.ErrMalformed,
			"/event: given beside fromSensor"},
		{"a sensor's event of no sensor", hot, "event: {fromSensor: true}, " + text, platform.ErrMalformed,
			"/entry: an entry with the event of a sensor, of a signal that no sensor record"},
	} {
		alarm := "a: {when: " + c.when + ", log: [{in: sel, entry: e, clear: e}]}"
		if c.name == "a value of a region" {
			alarm = strings.Replace(alarm, ", clear: e", "", 1)
		}
		_, err := platform.Load(tree(alarmSet(hotRule, alarm, logs("e: {"+c.entry+"}"), sensorRow, sensorsOf(asIs, 1))), b1)
		if !errors.Is(err, c.is) || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %v of %q", c.name, err, c.is, c.says)
		}
	}
}

// A log or an entry that no controller of the tree has is a mistake, and one that a single level of firmware lacks is not.
func TestAlarmOfNoLog(t *testing.T) {
	for name, c := range map[string]struct{ log, says string }{
		"an entry that is there": {"{in: sel, entry: e}", ""},
		"no such log":            {"{in: sell, entry: e}", "/alarms/a/log/0/in: a log that no"},
		"no such entry":          {"{in: sel, entry: f}", "/alarms/a/log/0/entry: an entry that no"},
		"no such end":            {"{in: sel, entry: e, clear: f}", "/alarms/a/log/0/clear: an entry that no"},
	} {
		files := tree(alarmSet(hotRule, "a: {when: {key: f:gpu1.absent}, log: ["+c.log+"]}",
			logs("e: {entryType: Event, severity: OK, message: m}"), "", ""))
		if _, err := platform.Load(files, b1); err != nil {
			t.Errorf("%s: one bundle does not load: %v", name, err)
		}
		_, err := platform.LoadBundles(files, []string{b1.Bundle})
		if (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
}

// A platform's own words, with no id of a message and no arguments, and with as many decimals as its firmware writes.
func TestFirmwareWords(t *testing.T) {
	limits := `inlet: {of: gpu1.temp, upper-critical: captured, lower-critical: captured, from: captured}`
	entry := func(word, severity string) string {
		return `{entryType: Event, severity: ` + severity +
			`, message: "Inlet too hot: ` + word + `, at {value:6}, limit {limit:6}."}`
	}
	p := load(t, tree(alarmSet(hotRule+", "+limits, `inlet: {when: {past: gpu1.temp.upper-critical},
		log: [{in: sel, entry: up, clear: down}]}`, logs("up: "+entry("begins", "Critical")+", down: "+entry("ends", "OK")),
		"", "")), b1)
	c := platform.LogChange{Key: "l:gpu1.temp.upper-critical", Text: "111", Limit: "110"}
	up := toldOf(t, p, "inlet", c)
	c.Gone, c.Text = true, "45.0"
	down := toldOf(t, p, "inlet", c)
	if up.Message != "Inlet too hot: begins, at 111.000000, limit 110.000000." ||
		down.Message != "Inlet too hot: ends, at 45.000000, limit 110.000000." ||
		up.MessageID+down.MessageID != "" || up.MessageArgs != nil || down.MessageArgs != nil {
		t.Errorf("the entries are %+v and %+v", up, down)
	}
}

func TestStandIn(t *testing.T) {
	rule := strings.Replace(hotRule, "upper-critical: 90", "lower-critical: 5, upper-critical: 90", 1)
	p := load(t, tree(alarmSet(rule, standsIn+`, gpu-cold: {when: {past: "gpu{i}.temp0.lower-critical"}, log: [{in: sel}]}, `+
		strings.TrimSuffix(outAlarm, "}")+", log: [{in: sel}]}", logs(""), sensorRow+
		`, {at: "/redfish/v1/Systems/1#/Status/Health", source: host.health}`, sensorsOf(asIs, 2))), b1)
	const origin = "/redfish/v1/Chassis/1/Sensors/GPU2_Temp"
	for _, c := range []struct {
		alarm                         string
		at                            platform.LogChange
		severity, id, message, origin string
		args                          []string
	}{
		{"gpu-hot", passed, "Critical", "SensorEvent.1.2.ReadingAboveUpperCriticalThreshold",
			"Sensor 'gpu2.temp0' reading of 95.0 (Cel) is above the 90 upper critical threshold.", origin,
			[]string{"gpu2.temp0", "95.0", "Cel", "90"}},
		{"gpu-hot", back, "OK", "SensorEvent.1.2.SensorReadingNormalRange",
			"Sensor 'gpu2.temp0' reading of 61.4 (Cel) is within normal operating range.", origin,
			[]string{"gpu2.temp0", "61.4", "Cel"}},
		{"gpu-hotter", platform.LogChange{Key: "l:gpu2.temp0.upper-fatal", Gone: true,
			Text: "101.0", Limit: "105"},
			"Critical", "SensorEvent.1.2.ReadingBelowUpperFatalThreshold", "Sensor 'gpu2.temp0' reading of 101.0 (Cel) is now " +
				"below the 105 upper fatal threshold but remains outside of normal range.", origin,
			[]string{"gpu2.temp0", "101.0", "Cel", "105"}},
		{"gpu-cold", platform.LogChange{Key: "l:gpu2.temp0.lower-critical", Text: "4.0", Limit: "5"}, "Critical",
			"SensorEvent.1.2.ReadingBelowLowerCriticalThreshold",
			"Sensor 'gpu2.temp0' reading of 4.0 (Cel) is below the 5 lower critical threshold.", origin,
			[]string{"gpu2.temp0", "4.0", "Cel", "5"}},
		{"psu-out", platform.LogChange{Key: "f:psu1.absent"}, "Critical", "ResourceEvent.1.5.ResourceStatusChangedCritical",
			"The health of resource 'host' has changed to Critical.", "/redfish/v1/Systems/1", []string{"host", "Critical"}},
		{"psu-out", platform.LogChange{Key: "f:psu1.absent", Gone: true}, "OK",
			"ResourceEvent.1.5.ResourceStatusChangedOK", "The health of resource 'host' has changed to OK.",
			"/redfish/v1/Systems/1", []string{"host", "OK"}},
	} {
		got := toldOf(t, p, c.alarm, c.at)
		if got.Severity != c.severity || got.MessageID != c.id || got.Message != c.message || got.Origin != c.origin ||
			!slices.Equal(got.MessageArgs, c.args) {
			t.Errorf("%s is %+v, want %+v", c.alarm, got, c)
		}
	}
	sel := toldOf(t, p, "gpu-hot", passed)
	if sel.EntryType != "SEL" || sel.Event == nil {
		t.Errorf("the entry of a sensor that a record reads is %+v, want one of the SEL", sel)
	} else if r, err := sel.Event.Record(); err != nil {
		t.Error(err)
	} else {
		r = r.Logged(1, time.Date(2026, 3, 4, 12, 0, 5, 0, time.UTC))
		if got := hex.EncodeToString(r[:]); got != "010002c51ea86920000401310159beb4" {
			t.Errorf("its record is %s", got)
		}
	}
	other := passed
	other.Key = statekey.Limit("gpu1.temp0", statekey.UpperCritical)
	if got := toldOf(t, p, "gpu-hot", other); got.EntryType != "Event" || got.Event != nil ||
		got.Origin != "/redfish/v1/Chassis/1/Sensors/GPU1_Temp" {
		t.Errorf("the entry of a sensor that no record reads is %+v, want none of the SEL", got)
	}
	var lines []string
	for _, l := range p.Hardware.StandIns(&p.Sets["bmc"].ControllerSet) {
		lines = append(lines, fmt.Sprint(l.Name, " ", l.Value, " ", l.From))
	}
	want := []string{"alarm gpu-cold SensorEvent.1.2 provisional", "alarm gpu-hot SensorEvent.1.2 provisional",
		"alarm gpu-hotter SensorEvent.1.2 provisional", "alarm psu-out ResourceEvent.1.5 provisional"}
	if !slices.Equal(lines, want) {
		t.Errorf("the lines are %q, want %q", lines, want)
	}
}

// The entry of a health has the origin of its owner, whether the key of its rule has a hole or not.
func TestStandInOrigin(t *testing.T) {
	const host = `{at: "/redfish/v1/Systems/1#/Status/Health", source: host.health}`
	for _, c := range []struct{ key, of, row, want string }{
		{"f:psu{n}.absent", "host", host, "/redfish/v1/Systems/1"},
		{"f:psu1.absent", "host", host, "/redfish/v1/Systems/1"},
		{"f:{part*}.absent", "{part}", `{at: "/redfish/v1/Chassis/PSU1#/Status/Health", source: psu1.health}`,
			"/redfish/v1/Chassis/PSU1"},
	} {
		alarm := `out: {when: {key: "` + c.key + `"}, health: {of: "` + c.of + `", is: critical}, log: [{in: sel}]}`
		p := load(t, tree(alarmSet(hotRule, alarm, logs(""), c.row, "")), b1)
		if got := toldOf(t, p, "out", platform.LogChange{Key: "f:psu1.absent"}); got.Origin != c.want {
			t.Errorf("%s has the origin %q, want %q", alarm, got.Origin, c.want)
		}
	}
	const named = `{at: "/redfish/v1/Chassis/1/Sensors/{part*}#/Reading", source: "q:{part}.temp0"}`
	p := load(t, tree(alarmSet(hotRule, standsIn, logs(""), named, "")), b1)
	if got := toldOf(t, p, "gpu-hot", passed); got.Origin != "/redfish/v1/Chassis/1/Sensors/gpu2" {
		t.Errorf("the origin at a row with a hole of any text is %q", got.Origin)
	}
}

// A reading that comes back past two limits at once is told of once, as normal.
func TestStandInBackPastTwo(t *testing.T) {
	rule := strings.Replace(hotRule, "upper-critical: 90", "lower-fatal: 1, lower-critical: 5, upper-critical: 90", 1)
	of := func(limit string) string {
		return limit + `: {when: {past: "gpu{i}.temp0.` + limit + `"}, log: [{in: sel}]}`
	}
	p := load(t, tree(alarmSet(rule, of("lower-fatal")+", "+of("lower-critical")+", "+of("upper-critical")+", "+
		of("upper-fatal"), logs(""), sensorRow, "")), b1)
	for limit, mildest := range map[string]bool{"lower-fatal": false, "lower-critical": true, "upper-critical": true,
		"upper-fatal": false} {
		c := platform.LogChange{Key: statekey.Limit("gpu1.temp0", limit), Gone: true, Text: "45"}
		e := toldOf(t, p, limit, c)
		if normal := e.MessageID == "SensorEvent.1.2.SensorReadingNormalRange"; normal != mildest {
			t.Errorf("the way back past %s is %s", limit, e.MessageID)
		}
		c.Clear = true
		a := p.Hardware.Alarms[limit]
		if _, told := p.Hardware.Teller(&p.Sets["bmc"].ControllerSet).Told(a, a.Log[0], c); told != mildest {
			t.Errorf("the way back past %s, with no other that stands, is told: %v", limit, told)
		}
	}
}

func TestStandInRefuses(t *testing.T) {
	for name, c := range map[string]struct{ limits, alarm, says string }{
		"a cause that no message tells": {hotRule, "{when: {key: f:gpu1.absent}, log: [{in: sel}]}",
			"/log/0: no entry, of an alarm"},
		"a signal with no kind": {hotRule + ", old: {of: gpu1.temp, from: invented, upper-caution: 50}",
			"{when: {past: gpu1.temp.upper-caution}, log: [{in: sel}]}", "/log/0: no entry, of an alarm"},
		"a health at such a limit": {hotRule + ", old: {of: gpu1.temp, from: invented, upper-caution: 50}",
			"{when: {past: gpu1.temp.upper-caution}, health: {of: gpu1, is: warning}, log: [{in: sel}]}", ""},
		"a region at a word": {hotRule, `{when: {key: "gpu{i}.power", is: "off"}, health: {of: "gpu{i}", is: warning}, ` +
			"log: [{in: sel}]}", ""},
	} {
		_, err := platform.Load(tree(alarmSet(c.limits, "a: "+c.alarm, logs(""), sensorRow, "")), b1)
		if (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), "/alarms/a"+c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
}

// A platform is read in proportion to its parts, though each of them has rows of its own that an alarm finds it by. The other way
// it takes near 16 times as much for 4 times the parts; 6 leaves room for what grows in steps.
func TestLoadGrowsWithTheParts(t *testing.T) {
	allocs := func(gpus int) float64 {
		var signals, parts, rows strings.Builder
		for i := range gpus {
			fmt.Fprintf(&signals, "  gpu%d.temp0: {from: \"40\", kind: temperature}\n", i+3)
			fmt.Fprintf(&parts, "  gpu%d: {kind: gpu}\n", i+3)
			fmt.Fprintf(&rows, `{at: "/redfish/v1/Chassis/1/Sensors/GPU%[1]d#/Reading", source: "q:gpu%[1]d.temp0"}, `, i+3)
		}
		edits := alarmSet(hotRule, standsIn, logs(""), strings.TrimSuffix(rows.String(), ", "), "")
		hardware := strings.Replace(edits["hardware.yaml"], "signals:\n", "signals:\n"+signals.String(), 1)
		edits["hardware.yaml"] = strings.Replace(hardware, "components:\n", "components:\n"+parts.String(), 1)
		fsys := tree(edits)
		return testing.AllocsPerRun(1, func() { load(t, fsys, b1) })
	}
	few, many := allocs(100), allocs(400)
	if many > 6*few {
		t.Errorf("400 GPUs take %.0f allocations and 100 take %.0f", many, few)
	}
}
