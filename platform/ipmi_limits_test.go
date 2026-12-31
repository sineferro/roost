// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/ipmi/records"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/statekey"
)

// limitedRecord is the full record of the first GPU's sensor in a tree of these limits, its text changed by edit.
func limitedRecord(limits string, edit func(string) string) (*platform.Platform, error) {
	noLog := func(s string) string { return strings.Replace(edit(s), "  sel: {log: sel}\n", "", 1) }
	ipmi := strings.Replace(sensorsOf(noLog, 1), "  sel: {log: sel}\n", "", 1)
	return platform.Load(tree(alarmSet(limits, "", "{}", sensorRow, ipmi)), b1)
}

func thresholds(t *testing.T, rs []platform.StoredRecord, err error) records.Full {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return *rs[0].Record.(*records.Full)
}

// A record that leaves its thresholds and its hysteresis out has those of the limits, in the nearest raw values.
func TestThresholdsOfLimits(t *testing.T) {
	p, err := limitedRecord(hotRule, asIs)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := p.Sets["bmc"].IPMI.Records()
	r := thresholds(t, rs, err)
	if want := (records.Thresholds{UpperCritical: 180, UpperNonRecoverable: 210}); r.Thresholds != want ||
		r.PositiveHysteresis != 6 || r.NegativeHysteresis != 6 {
		t.Errorf("the record has %+v and the hysteresis %d and %d, want %+v and 6", r.Thresholds, r.PositiveHysteresis,
			r.NegativeHysteresis, want)
	}
	stated := func(s string) string {
		return strings.Replace(s, "maximum: 255,", "maximum: 255, positiveHysteresis: 6, thresholds: {upperCritical: 180},", 1)
	}
	if _, err := limitedRecord(hotRule, stated); err != nil {
		t.Errorf("the bytes of the limits, stated: %v", err)
	}
}

// A hysteresis is the nearest raw value, 255 at the most, and none for a record that says it has none.
func TestRawHysteresis(t *testing.T) {
	for _, c := range []struct {
		hysteresis, support string
		want                uint8
	}{{"0.3", "1", 1}, {"0.2", "1", 0}, {"200", "1", 255}, {"3", "0", 0}} {
		p, err := limitedRecord(strings.Replace(hotRule, "hysteresis: 3", "hysteresis: "+c.hysteresis, 1), func(s string) string {
			return strings.Replace(s, "hysteresisSupport: 1", "hysteresisSupport: "+c.support, 1)
		})
		if err != nil {
			t.Fatal(err)
		}
		rs, err := p.Sets["bmc"].IPMI.Records()
		if r := thresholds(t, rs, err); r.PositiveHysteresis != c.want || r.NegativeHysteresis != c.want {
			t.Errorf("%s with the support %s is %d and %d, want %d", c.hysteresis, c.support, r.PositiveHysteresis,
				r.NegativeHysteresis, c.want)
		}
	}
}

func TestThresholdsOfLimitsRefuse(t *testing.T) {
	put := func(what string) func(string) string {
		return func(s string) string { return strings.Replace(s, "maximum: 255,", "maximum: 255, "+what+",", 1) }
	}
	raw := func(upperCritical byte) func(string) string {
		return func(string) string {
			b, err := records.Encode(1, &records.Full{Sensor: records.Sensor{Key: records.Key{Owner: 0x20, Number: 0x30}, Type: 1,
				EventType: 1, AssertionMask: 0x0a00, DeassertionMask: 0x6a00, ReadingMask: 0x30, IDString: "GPU1 Temp",
				Capabilities:       records.Capabilities{ThresholdAccess: 1, HysteresisSupport: 1},
				PositiveHysteresis: 6, NegativeHysteresis: 6}, Factors: records.Factors{M: 5, ResultExponent: -1},
				Thresholds: records.Thresholds{UpperCritical: upperCritical, UpperNonRecoverable: 210}})
			if err != nil {
				t.Fatal(err)
			}
			return "    - raw: " + hex.EncodeToString(b) + "\n      reading: {source: q:gpu1.temp0}\n"
		}
	}
	critical := strings.Replace(hotRule, "upper-fatal: 105, hysteresis: 3, turnsOff: {upper-fatal: host}", "hysteresis: 3", 1)
	for _, c := range []struct {
		name, limits string
		edit         func(string) string
		says         string
	}{
		{"raw bytes of the limits", hotRule, raw(180), ""},
		{"raw bytes of another limit", hotRule, raw(181), "/ipmi/sdr/0/raw: another threshold"},
		{"another threshold", hotRule, put("thresholds: {upperCritical: 181}"),
			"/ipmi/sdr/0/full/thresholds/upperCritical: another threshold"},
		{"a threshold of zero", hotRule, put("thresholds: {upperCritical: 0}"), "/upperCritical: another threshold"},
		{"another hysteresis", hotRule, put("negativeHysteresis: 5"), "/ipmi/sdr/0/full/negativeHysteresis: another hysteresis"},
		{"a threshold that no limit has", critical, asIs, "/thresholds/upperNonRecoverable: a threshold that the limits"},
		{"a formula that falls", hotRule, func(s string) string { return strings.Replace(s, "m: 5,", "m: -5,", 1) },
			"/ipmi/sdr/0/full: a record whose raw values fall"},
	} {
		_, err := limitedRecord(c.limits, c.edit)
		if (err == nil) != (c.says == "") || err != nil && (!errors.Is(err, platform.ErrMalformed) ||
			!strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s: %v, want %q", c.name, err, c.says)
		}
	}
}

// The threshold of a captured limit is that of the number that the machine holds as its records are asked for.
func TestRecordsAt(t *testing.T) {
	p, err := limitedRecord(strings.Replace(hotRule, "upper-critical: 90", "upper-critical: captured", 1), asIs)
	if err != nil {
		t.Fatal(err)
	}
	i := p.Sets["bmc"].IPMI
	for number, want := range map[string]uint8{"90": 180, "85.5": 171} {
		rs, err := i.RecordsAt(func(k statekey.Key) string {
			if k != statekey.LimitNumber("gpu1.temp0", statekey.UpperCritical) {
				t.Errorf("asked for %s", k)
			}
			return number
		})
		if r := thresholds(t, rs, err); r.Thresholds.UpperCritical != want || r.Thresholds.UpperNonRecoverable != 210 {
			t.Errorf("at %s the thresholds are %+v, want %d", number, r.Thresholds, want)
		}
	}
	if _, err := i.RecordsAt(func(statekey.Key) string { return "" }); err == nil {
		t.Error("a captured limit with no number is served")
	}
	if rs, err := i.Records(); err != nil || thresholds(t, rs, err).Thresholds.UpperCritical != 0 {
		t.Errorf("the set was changed, or its records are refused: %v", err)
	}
}

func TestLimitDoubts(t *testing.T) {
	doubts := func(limits string) []string {
		p, err := limitedRecord(limits, asIs)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(p.Doubts(profile.Table{}), func(d string) bool {
			return !strings.Contains(d, "limit")
		})
	}
	if got := doubts(hotRule); len(got) != 0 {
		t.Errorf("limits that raw values have are doubted: %q", got)
	}
	got := doubts(strings.Replace(hotRule, "upper-critical: 90", "upper-critical: 90.2", 1))
	if len(got) != 1 || !strings.Contains(got[0], "/ipmi/sdr/0/full/thresholds/upperCritical: rounds the limit") {
		t.Errorf("a limit between two raw values: %q", got)
	}
	for _, c := range []struct{ name, from, to, says string }{
		{"a limit past the last raw value", "upper-fatal: 105", "upper-fatal: 200",
			"/ipmi/sdr/0/full/thresholds/upperNonRecoverable: is the last that the record can hold"},
		{"a hysteresis as wide as the noise", "hysteresis: 3", "hysteresis: 2", ""},
		{"a hysteresis within the noise", "hysteresis: 3", "hysteresis: 1.5", "/gpu-hot/hysteresis: is less than a signal"},
		{"a reading to be back at", "hysteresis: 3", "hysteresis: 90",
			"/limits/gpu-hot/hysteresis: is as much as upper-critical itself"},
	} {
		got := doubts(strings.Replace(hotRule, c.from, c.to, 1))
		if c.says == "" && len(got) != 0 || c.says != "" && (len(got) != 1 || !strings.Contains(got[0], c.says)) {
			t.Errorf("%s: %q, want %q", c.name, got, c.says)
		}
	}
	for _, c := range []struct{ name, hysteresis, from, to, says string }{
		{"masks that leave a limit out", "3", "deassertionMask: 0x6a00, readingMask: 0x30",
			"deassertionMask: 0x2200, readingMask: 0x10",
			"/ipmi/sdr/0/full/thresholds/upperNonRecoverable: is compared by none"},
		{"a hysteresis below half a step", "0.2", "", "", "/ipmi/sdr/0/full: has a step so wide"},
		{"a hysteresis past a byte", "80", "m: 5,", "m: 2,", "/ipmi/sdr/0/full: has a step so small"},
		{"a record with no hysteresis", "0.2", "hysteresisSupport: 1", "hysteresisSupport: 0", ""},
	} {
		p, err := limitedRecord(strings.Replace(hotRule, "hysteresis: 3", "hysteresis: "+c.hysteresis, 1),
			func(s string) string {
				if c.from != "" && !strings.Contains(s, c.from) {
					t.Fatalf("%s: no %q", c.name, c.from)
				}
				s = strings.Replace(s, c.from, c.to, 1)
				if c.from == "deassertionMask: 0x6a00, readingMask: 0x30" {
					s = strings.Replace(s, "assertionMask: 0x0a00", "assertionMask: 0x0200", 1)
				}
				return s
			})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := slices.DeleteFunc(p.Doubts(profile.Table{}), func(d string) bool { return !strings.Contains(d, "/ipmi/sdr/0") })
		if c.says == "" && len(got) != 0 || c.says != "" && !strings.Contains(strings.Join(got, "\n"), c.says) {
			t.Errorf("%s: %q, want %q", c.name, got, c.says)
		}
	}
}

// A raw value is told as the number that a file would write, and one that has no reading, or no steps, as none.
func TestThresholdText(t *testing.T) {
	full := func(f records.Factors) *records.Full {
		r := &records.Full{}
		r.Factors = f
		return r
	}
	half, third, log := full(records.Factors{M: 5, ResultExponent: -1}), full(records.Factors{M: 333, BExponent: 3, B: -1,
		ResultExponent: -3}), full(records.Factors{M: 1, Linearization: 1})
	wide := full(records.Factors{M: 511, ResultExponent: 7})
	for _, c := range []struct {
		name       string
		of         *records.Full
		raw        uint8
		number     string
		hysteresis string
	}{{"halves", half, 181, "90.5", "90.5"}, {"halves", half, 180, "90", "90"}, {"below zero", third, 0, "-1", "0"},
		{"decimals", third, 3, "-0.001", "0.999"}, {"no logarithm of zero", log, 0, "", ""},
		{"a logarithm", log, 2, "0.693147", ""}, {"past the digits of a limit", wide, 255, "", ""}} {
		number, ok := platform.ThresholdText(c.of, c.raw)
		if number != c.number && ok || ok != (c.number != "") {
			t.Errorf("%s: %d is %q, %v, want %q", c.name, c.raw, number, ok, c.number)
		}
		hysteresis, ok := platform.HysteresisText(c.of, c.raw)
		if hysteresis != c.hysteresis && ok || ok != (c.hysteresis != "") {
			t.Errorf("%s: a hysteresis of %d is %q, %v, want %q", c.name, c.raw, hysteresis, ok, c.hysteresis)
		}
	}
}
