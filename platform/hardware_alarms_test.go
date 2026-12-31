// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/statekey"
)

func TestAlarmHealth(t *testing.T) {
	for _, c := range []struct {
		name, rule string
		is         error
		says       string
	}{
		{"a limit", `{when: {past: "gpu{i}.temp0.upper-critical"}, health: {of: "gpu{i}", is: warning}}`, nil, ""},
		{"a part that is out", `{when: {key: "f:psu{n}.absent"}, health: {of: host, is: critical}}`, nil, ""},
		{"a cable of any port", `{when: {key: "host.cable.{port*}"}, health: {of: host, is: warning}}`, nil, ""},
		{"a link of one port", `{when: {key: host.link-down.P1}, health: {of: host, is: warning}}`, nil, ""},
		{"a cable of a numbered port", `{when: {key: "host.cable.P{n}"}, health: {of: host, is: warning}}`, nil, ""},
		{"a hole of any text", `{when: {key: "f:{part*}.absent"}, health: {of: "{part}", is: warning}}`, nil, ""},
		{"a health with the hole of a key", `{when: {key: "f:{part*}.absent"}, health: {of: "{part*}", is: warning}}`,
			platform.ErrMalformed, "/health/of: a hole that is not written by its name"},
		{"a quantity", `{when: {key: "q:gpu{i}.power"}, health: {of: "gpu{i}", is: warning}}`, platform.ErrReference,
			"/when/key: a reading, which a limit judges"},
		{"a region at a word", `{when: {key: "gpu{i}.power", is: "off"}, health: {of: "gpu{i}", is: warning}}`, nil, ""},
		{"a health", `{when: {key: gpu1.health, is: critical}, health: {of: host, is: critical}}`, platform.ErrMalformed,
			"/alarms/r/when/key: a health"},
		{"any region, a health among them",
			`{when: {key: "gpu{i}.{region*}", is: critical}, health: {of: "gpu{i}", is: critical}}`,
			platform.ErrMalformed, "/when/key: a health"},
		{"a rollup", `{when: {key: node.health-rollup, is: critical}, health: {of: host, is: critical}}`, platform.ErrMalformed,
			"a health"},
		{"a region with no word", `{when: {key: gpu1.power}, health: {of: gpu1, is: warning}}`, platform.ErrMalformed,
			"/when/is: left out"},
		{"a word that no power has", `{when: {key: gpu1.power, is: dim}, health: {of: gpu1, is: warning}}`, platform.ErrReference,
			"/alarms/r/when/is: a text that the key never has"},
		{"a text of a limit", `{when: {key: l:gpu1.temp0.upper-critical, is: "95"}, health: {of: gpu1, is: warning}}`,
			platform.ErrMalformed, "/when/is: a text of a limit's key"},
		{"a limit that is not stated", `{when: {past: "gpu{i}.temp0.upper-caution"}, health: {of: "gpu{i}", is: warning}}`,
			platform.ErrReference, "/when/past: a limit that no rule"},
		{"a cable of a part", `{when: {key: "gpu1.cable.{port*}"}, health: {of: gpu1, is: warning}}`, platform.ErrReference,
			"/when/key: a key that"},
		{"a part that is none", `{when: {key: "f:gpu{i}.absent"}, health: {of: "fan{i}", is: warning}}`, platform.ErrReference,
			"/health/of: no part or computer"},
		{"the node", `{when: {key: f:gpu1.absent}, health: {of: node, is: warning}}`, platform.ErrReference,
			"/health/of: no part or computer"},
		{"a hole that the key lacks", `{when: {key: f:gpu1.absent}, health: {of: "gpu{i}", is: warning}}`, platform.ErrMalformed,
			"/health/of: a hole"},
		{"no word of health", `{when: {key: f:gpu1.absent}, health: {of: gpu1, is: ok}}`, platform.ErrMalformed,
			"/health/is: none of"},
	} {
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": limitsWith(hotRule, "r: "+c.rule)}), b1)
		if !errors.Is(err, c.is) || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %v of %q", c.name, err, c.is, c.says)
		}
	}
	for source, says := range map[string]string{"host.health": "a health that no alarm gives",
		"host.condition": "a health", "gpu1.health": "", "l:gpu1.power": "a signal that has no limits"} {
		row := `{at: "/redfish/v1/Systems/1#/Status/Health", source: "` + source + `"}`
		_, err := platform.Load(tree(alarmSet(hotRule, "hot: "+`{when: {key: f:gpu1.absent}, health: {of: gpu1, is: warning}}`,
			"{}", row, "")), b1)
		if (err == nil) != (says == "") || err != nil && !strings.Contains(err.Error(), "/stated/0/source: "+says) {
			t.Errorf("a row of %s where only a part has an alarm: %v, want %q", source, err, says)
		}
	}
}

func TestAlarmForms(t *testing.T) {
	const out = `{when: {key: "f:psu{n}.absent"}, `
	of := func(n int, one string) string { return strings.Repeat(one+", ", n-1) + one }
	for _, c := range []struct{ name, alarm, says string }{
		{"a limit and a key", `{when: {past: gpu1.temp0.upper-fatal, key: f:gpu1.absent}, log: []}`, "/when: not one of"},
		{"no cause", `{when: {is: "on"}, log: []}`, "/when: not one of"},
		{"past what is no limit", `{when: {past: gpu1.temp0.top}, log: []}`, "/when/past: no limit"},
		{"no effect", `{when: {key: f:gpu1.absent}}`, "/alarms/r: no effect"},
		{"no log at all", out + "log: []}", ""},
		{"a wait", out + "for: 30s, log: []}", ""},
		{"a wait of a day", out + "for: 24h, log: []}", ""},
		{"a wait past a day", out + "for: 24h1s, log: []}", "/for: outside"},
		{"a wait before now", out + "for: -1s, log: []}", "/for: outside"},
		{"a value that is there at all times, and a wait", `{when: {key: host.power}, for: 1s, log: []}`, "/when/is: left out"},
		{"a value that is there at all times", `{when: {key: host.power}, log: []}`, ""},
		{"a reading", `{when: {key: "q:gpu1.temp0"}, log: []}`, "/when/key: a reading, which a limit judges"},
		{"nine logs", out + "log: [" + of(9, "{in: a}") + "]}", "/log: more than 8"},
		{"a log twice", out + "log: [{in: sel, entry: e}, {in: sel, entry: e, standing: true}]}", "/log/1: given twice"},
		{"a log told as it stands, with no word for it", out + "log: [{in: sel, clear: e, standing: true}]}",
			"/log/0/standing"},
		{"17 properties", out + "set: [" + of(17, `{at: "/a#/b", to: 1}`) + "]}", "/set: more than 16"},
		{"a property", out + `set: [{at: "/a/{n}#/b", to: 1}, {at: "/a#/c", to: "x"}]}`, ""},
		{"a property twice", out + `set: [{at: "/a#/b", to: 1}, {at: "/a#/b", to: 2}]}`, "/set/1/at: the place of another"},
		{"a place with no path", out + `set: [{at: "a", to: 1}]}`, "/set/0/at: not written <path>#<pointer>"},
		{"a property twice, by both spellings of its path", out + `set: [{at: "/a#/b", to: 1}, {at: "/a/#/b", to: 2}]}`,
			"/set/1/at: the place of another"},
		{"a place that selects", out + `set: [{at: "/a#/b/{*:Name=x}/c", to: 1}]}`, "/set/0/at: "},
		{"a place of no hole", out + `set: [{at: "/a/{m}#/b", to: 1}]}`, "/set/0/at: a hole that the key"},
		{"a property of a list", out + `set: [{at: "/a#/b", to: [1]}]}`, "no text, number"},
		{"a property of null", out + `set: [{at: "/a#/b", to: null}]}`, "/set/0/to: left out or null"},
		{"a property at none", out + `set: [{at: "/a#/b"}]}`, "/set/0/to: left out or null"},
		{"a text too long", out + `set: [{at: "/a#/b", to: ` + strings.Repeat("x", 513) + "}]}", "/set/0/to: over 512"},
	} {
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": limitsWith(hotRule, "r: "+c.alarm)}), b1)
		if (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", c.name, err, c.says)
		}
	}
}

// An alarm as a whole is no longer than a text that the machine holds, so that whoever takes it can also hold and restore it,
// turned off too.
func TestAlarmBytes(t *testing.T) {
	a := platform.Alarm{When: platform.AlarmCause{Key: "f:gpu1.absent"}, Enabled: new(false)}
	for len(a.Text()) < statekey.MaxText-500 {
		a.Set = append(a.Set, platform.AlarmSet{At: fmt.Sprintf("/a#/%d%s", len(a.Set), strings.Repeat("x", 400)),
			To: platform.AlarmValue{RawMessage: json.RawMessage("1")}})
	}
	last := &a.Set[len(a.Set)-1]
	last.At += strings.Repeat("x", 100)
	last.To.RawMessage = json.RawMessage(strings.Repeat("1", statekey.MaxText-len(a.Text())+1))
	hw := &platform.Hardware{Components: map[string]platform.Component{"gpu1": {Kind: "gpu"}}}
	for _, on := range []*bool{nil, new(true), new(false)} {
		a.Enabled = on
		if err := hw.CheckAlarm("big", a); err != nil {
			t.Errorf("one of just as many bytes: %v", err)
		}
	}
	last.At, a.Enabled = last.At+"x", nil
	if err := hw.CheckAlarm("big", a); err == nil || !strings.Contains(err.Error(), "over 4096 bytes in all") {
		t.Errorf("one of a byte more: %v, want it refused as a whole", err)
	}
}

// The names that a node has for acts beside its alarms are no alarms', as one so named could not be read by its name.
func TestAlarmNames(t *testing.T) {
	for name, says := range map[string]string{"set": "an act", "clear": "an act", "enable": "an act", "set-point": "", "Set": "",
		"a.b": "no plain name"} {
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": limitsWith(hotRule,
			name+`: {when: {key: "f:psu{n}.absent"}, log: []}`)}), b1)
		if (err == nil) != (says == "") || err != nil && (!errors.Is(err, platform.ErrMalformed) ||
			!strings.Contains(err.Error(), "/alarms/"+name+": ") || !strings.Contains(err.Error(), says)) {
			t.Errorf("an alarm named %s: %v, want %q", name, err, says)
		}
	}
}

// A key with holes fits only so many of the machine.
func TestAlarmFits(t *testing.T) {
	for n, held := range map[int]bool{1024: true, 1025: false} {
		h := strings.Replace(base["hardware.yaml"], "  bridge1:", repeated("  x%[1]d: {kind: gpu, board: baseboard}\n", n)+
			"  bridge1:", 1) + `alarms: {out: {when: {key: "f:x{n}.absent"}, log: []}}`
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": h}), b1)
		if (err == nil) != held {
			t.Errorf("%d parts: %v", n, err)
		}
	}
}

// An alarm reads back from JSON as it was written.
func TestAlarmJSON(t *testing.T) {
	const text = `{"when":{"past":"gpu{i}.temp0.upper-critical"},"for":"30s","health":{"of":"gpu{i}","is":"critical"},` +
		`"log":[{"in":"sel","entry":"hot","standing":true}],"set":[{"at":"/a#/b","to":"x"}],"enabled":false}`
	var a platform.Alarm
	if err := json.Unmarshal([]byte(text), &a); err != nil {
		t.Fatal(err)
	}
	if got, err := json.Marshal(a); err != nil || string(got) != text || a.On() {
		t.Errorf("read back as %s, %v", got, err)
	}
}

func TestWorsens(t *testing.T) {
	a := platform.Alarm{When: platform.AlarmCause{Key: "gpu{i}.link-width", Is: "0"},
		Health: &platform.AlarmHealth{Of: "gpu{i}", Is: "critical"}}
	if of := a.Worsens("gpu7.link-width"); of != "gpu7" || !a.Holds("0") || a.Holds("8") {
		t.Errorf("a link that is down worsens %q", of)
	}
	if of := a.Worsens("gpu7.link-set"); of != "" {
		t.Errorf("another key worsens %q", of)
	}
}

// Only what an alarm names has a condition beside its health, a computer has a health only so, and a rollup is there with any
// such alarm.
func TestRated(t *testing.T) {
	hot := `hot: {when: {past: "gpu{i}.temp0.upper-critical"}, health: {of: "gpu{i}", is: critical}}`
	guarded := func(health, key string) error {
		hw := strings.Replace(limitsWith(hotRule, health), `{power-on: "mirror(node.power) == main"}`,
			`{power-on: "mirror(`+key+`) != critical"}`, 1)
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1)
		return err
	}
	for _, c := range []struct {
		health, key string
		held        bool
	}{
		{hot, "gpu1.condition", true}, {hot, "psu1.condition", false}, {hot, "host.health", false}, {hot, "psu1.health", true},
		{hot, "host.health-rollup", true}, {hot, "node.health-rollup", true}, {outAlarm, "host.health", true},
		{outAlarm, "host.condition", true}, {"", "host.health-rollup", false}, {"", "gpu1.condition", false},
	} {
		if err := guarded(c.health, c.key); (err == nil) != c.held {
			t.Errorf("%s with {%s}: %v, want it held: %v", c.key, c.health, err, c.held)
		}
	}
	p := load(t, tree(map[string]string{"hardware.yaml": limitsWith(hotRule, hot+", "+outAlarm)}), b1)
	if got := p.Hardware.Rated(); !slices.Equal(got, []string{"gpu1", "gpu2", "host"}) {
		t.Errorf("the alarms name %v", got)
	}
}

// Whatever holes a key has, it fits of all the keys of the hardware the ones that it matches: what the owner or the word alone
// rules out is no other.
func TestCausesAreAllThatFit(t *testing.T) {
	hw := &platform.Hardware{
		Computers:  map[string]platform.Computer{"host": {}, "host2": {}},
		Statechart: map[string]platform.Chart{"host": {Regions: []string{statekey.BootProgress}}},
		Components: map[string]platform.Component{"gpu1": {Firmware: []string{"vbios"}}, "gpu12": {Board: "gpu1"}, "nic1": {}},
		Alarms: map[string]platform.Alarm{"rated": {When: platform.AlarmCause{Key: "f:nic1.absent"},
			Health: &platform.AlarmHealth{Of: "host", Is: statekey.HealthWarning}}},
	}
	causes := func(key string) []statekey.Key {
		return hw.Causes(platform.Alarm{When: platform.AlarmCause{Key: key}})
	}
	for _, class := range []string{"", "f:"} {
		all := slices.Concat(causes(class+"{a*}.{b*}"), causes(class+"{a*}.{b*}.{c*}"))
		if len(all) < 12 {
			t.Fatalf("%q has the keys %q", class, all)
		}
		for _, k := range all {
			owner, word, _ := strings.Cut(strings.TrimPrefix(k.String(), class), ".")
			for _, pattern := range []string{owner + "." + word, "{a*}." + word, strings.TrimRight(owner, "12") + "{i}." + word,
				owner + ".{b*}", "{a*}" + owner[1:] + "." + word[:1] + "{b*}"} {
				var want []statekey.Key
				for _, one := range all {
					if _, fits := binding.Match(class+pattern, one.String()); fits {
						want = append(want, one)
					}
				}
				slices.Sort(want)
				if got := causes(class + pattern); !slices.Equal(got, want) {
					t.Errorf("%s fits %q, want %q", class+pattern, got, want)
				}
			}
		}
	}
}
