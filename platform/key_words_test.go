// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

// What waits for a word of a key waits for one that the key can have.
func TestWordsOfKeys(t *testing.T) {
	const alarmIs, record = "/alarms/a/when/is: a text that the key never has", "/ipmi/sdr/0/reading/states/"
	sensor := func(reading string) string {
		return `ipmi: {sdr: [{id: 1, compact: {owner: 0x20, number: 1, entity: {id: 7, instance: 1}, type: 7, eventType: 0x6f,
  readingMask: 0x7fff, units: {}, idString: State}, reading: ` + reading + "}]}\n"
	}
	for _, c := range []struct {
		name, when, reading, says string
	}{
		{"a power as the machine has it", `{key: host.power, is: "off"}`, `{source: host.power, states: {"on": 1}}`, ""},
		{"a power as Redfish has it", `{key: host.power, is: "Off"}`, "", alarmIs},
		{"a power of any computer or part", `{key: "{c*}.power", is: "of"}`, "", alarmIs},
		{"a power that the node alone has", `{key: "{c*}.power", is: standby}`, "", ""},
		{"a health", `{key: gpu1.health, is: warning}`, `{source: "l:gpu1.temp0", states: {critical: 1, warning: 2}}`, ""},
		{"a health that is none", `{key: "gpu{i}.health", is: bad}`, "", alarmIs},
		{"a text of a key that has any", "{key: gpu1.fw.active, is: v7}", "", ""},
		{"a state that is none", "", `{source: host.power, states: {"on": 1, "offf": 0x40}}`, record + "offf"},
		{"a presence", "", `{source: "c:gpu1", states: {present: 1, absent: 2}}`, ""},
		{"a presence that is none", "", `{source: "c:gpu1", states: {present: 1, gone: 2}}`, record + "gone"},
		{"a health of limits that is none", "", `{source: "l:gpu1.temp0", states: {Critical: 1}}`, record + "Critical"},
	} {
		when, ipmi := c.when, ""
		if when == "" {
			when = "{key: host.power}"
		}
		if c.reading != "" {
			ipmi = sensor(c.reading)
		}
		files := alarmSet(hotRule, "a: {when: "+when+", log: []}", "{}", "", ipmi)
		_, err := platform.Load(tree(files), b1)
		if (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", c.name, err, c.says)
		}
	}
}

// A sensor reads no signal in exponent form, whose raw value would be 0 or the last one.
func TestSensorOfFixedSignal(t *testing.T) {
	files := alarmSet(hotRule, "", "{}", "", strings.NewReplacer("sel: {log: sel}\n  ", "", "q:gpu1.temp0", "q:psu1.leak").
		Replace(sensorsOf(asIs, 1)))
	files[bmcSet] = strings.Replace(files[bmcSet], "assertionMask: 0x0a00, deassertionMask: 0x6a00, ", "", 1)
	_, err := platform.Load(tree(files), b1)
	if !errors.Is(err, platform.ErrMalformed) ||
		!strings.Contains(err.Error(), "/ipmi/sdr/0/reading/source: a signal in exponent") {
		t.Errorf("a sensor of a signal in exponent form: %v", err)
	}
}
