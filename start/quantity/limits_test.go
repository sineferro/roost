// SPDX-License-Identifier: BSD-3-Clause

package quantity_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/start/quantity"
)

func TestCheckLimits(t *testing.T) {
	const at, part = c1 + "/Sensors/GPU1", "/redfish/v1/Systems/1/Processors/GPU1"
	hardware := func(critical string) *platform.Hardware {
		h := &platform.Hardware{}
		if err := yaml.Unmarshal([]byte(`
signals: {gpu1.temp0: {from: 60, kind: temperature}}
limits: {hot: {of: "gpu{i}.temp0", from: invented, upper-critical: `+critical+`}}
alarms: {gpu-hot: {when: {past: "gpu{i}.temp0.upper-critical"}, health: {of: "gpu{i}", is: critical}}}`), h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	row := func(pointer, source string) platform.StatedRow {
		return platform.StatedRow{At: at + "#" + pointer, Source: source, Stated: true}
	}
	rows := []platform.StatedRow{row("/Reading", "q:gpu1.temp0"), row("/Status/Health", "l:gpu1.temp0"),
		{At: part + "#/Status/Health", Source: "gpu1.health", Stated: true},
		row("/Thresholds/UpperCritical/Reading", "q:gpu1.temp0.upper-critical")}
	for _, c := range []struct {
		name, critical, reading, number, sensor, part string
		rows                                          int
		index                                         int
		want                                          error
	}{
		{"all in order", "90", "60.5", "90.0", "OK", "OK", 4, 0, nil},
		{"a captured number", "captured", "60.5", "85", "OK", "OK", 4, 0, nil},
		{"past the limit, and shown so", "90", "90", "90", "Critical", "Critical", 4, 0, nil},
		{"another number", "90", "60.5", "85", "OK", "OK", 4, 3, quantity.ErrLimitNumber},
		{"no number", "captured", "60.5", "null", "OK", "OK", 4, 3, quantity.ErrLimitNumber},
		{"a number that no row shows", "captured", "60.5", "85", "OK", "OK", 3, -1, quantity.ErrLimitUnseen},
		{"a sensor that is OK past its limit", "90", "95", "90", "OK", "Critical", 4, 1, quantity.ErrLimitHealth},
		{"a part that is OK past a captured limit", "captured", "88", "85", "Critical", "OK", 4, 2, quantity.ErrLimitHealth},
	} {
		capture := resources(map[string]string{
			at: fmt.Sprintf(`{"@odata.type":"#Sensor.v1_9_0.Sensor","Reading":%s,"Status":{"Health":%q},`+
				`"Thresholds":{"UpperCritical":{"Reading":%s}}}`, c.reading, c.sensor, c.number),
			part: fmt.Sprintf(`{"@odata.type":"#Processor.v1_20_0.Processor","Status":{"Health":%q}}`, c.part)}, nil)
		bound, err := quantity.Expand(capture, rows[:c.rows])
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		err = quantity.CheckLimits(hardware(c.critical), rows[:c.rows], bound)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
		if of, ok := errors.AsType[*quantity.RowError](err); ok != (c.want != nil && c.index >= 0) || ok && of.Index != c.index {
			t.Errorf("%s: %v names another row than %d", c.name, err, c.index)
		}
	}
	holed := []platform.StatedRow{{At: c1 + "/Sensors/GPU{i}#/Status/Health", Source: "l:gpu{i}.temp0", Stated: true}}
	bound, err := quantity.Expand(resources(map[string]string{c1 + "/Sensors/GPU7": `{"Status":{"Health":"OK"}}`}, nil), holed)
	if err != nil {
		t.Fatal(err)
	}
	if err := quantity.CheckLimits(hardware("90"), holed, bound); !errors.Is(err, quantity.ErrLimitless) {
		t.Errorf("a row whose hole names a signal without limits: %v", err)
	}
	if _, err := quantity.Expand(resources(map[string]string{at: `{"X":{"G1":1}}`}, nil),
		[]platform.StatedRow{row("/X/G{i}", "l:gpu{i}.temp0.upper-critical")}); !errors.Is(err, binding.ErrRow) {
		t.Errorf("a row that shows whether one limit is passed: %v", err)
	}
}

// limitedBy is a capture of a GPU at reading, whose rows show words, by source, and the hardware that has these limits.
func limitedBy(t *testing.T, limits, reading string, shows ...[2]string) error {
	t.Helper()
	h := &platform.Hardware{}
	if err := yaml.Unmarshal([]byte(`
computers: {host: {}}
components: {tray: {kind: chassis}, gpu1: {kind: gpu, board: tray}, gpu2: {kind: gpu}, psu1: {kind: psu}}
statechart: {tray: {parent: host}}
signals: {gpu1.temp0: {from: 60, kind: temperature}}
limits: {hot: {of: "gpu{i}.temp0", from: captured, `+limits+`}}
alarms:
  warm: {when: {past: "gpu{i}.temp0.upper-caution"}, health: {of: "gpu{i}", is: warning}}
  gpu-hot: {when: {past: "gpu{i}.temp0.upper-critical"}, health: {of: "gpu{i}", is: critical}}
  off: {when: {past: "gpu{i}.temp0.upper-caution"}, health: {of: "gpu{i}", is: critical}, enabled: false}`), h); err != nil {
		t.Fatal(err)
	}
	body := `{"Reading":` + reading
	rows := []platform.StatedRow{{At: "/x#/Reading", Source: "q:gpu1.temp0", Stated: true}}
	for i, s := range shows {
		body += fmt.Sprintf(`,"M%d":%s`, i, s[1])
		r := platform.StatedRow{At: fmt.Sprintf("/x#/M%d", i), Source: s[0], Stated: true}
		if strings.Contains(s[1], "Fine") {
			r.Words = map[string]string{"ok": "Fine"}
		}
		rows = append(rows, r)
	}
	bound, err := quantity.Expand(resources(map[string]string{"/x": body + "}"}, nil), rows)
	if err != nil {
		t.Fatal(err)
	}
	return quantity.CheckLimits(h, rows, bound)
}

// What a capture shows is no better than the limits that its reading passed give, and may be worse.
func TestLimitHealths(t *testing.T) {
	const two = "upper-caution: 80, upper-critical: 90"
	for _, c := range []struct {
		reading, source, shown string
		want                   error
	}{
		{"95", "l:gpu1.temp0", `"Warning"`, quantity.ErrLimitHealth}, {"85", "l:gpu1.temp0", `"Warning"`, nil},
		{"85", "l:gpu1.temp0", `"Critical"`, nil}, {"85", "l:gpu1.temp0", `"OK"`, quantity.ErrLimitHealth},
		{"95", "gpu1.health", `"Warning"`, quantity.ErrLimitHealth}, {"95", "gpu1.health", `"Critical"`, nil},
		{"85", "gpu1.health", `"Warning"`, nil}, // an alarm that is off would give worse
		{"95", "gpu1.health", `"Fine"`, quantity.ErrLimitHealth},
		{"95", "gpu1.health-rollup", `"Warning"`, quantity.ErrLimitHealth},
		{"95", "tray.health-rollup", `"OK"`, quantity.ErrLimitHealth},
		{"95", "host.health-rollup", `"OK"`, quantity.ErrLimitHealth},
		{"95", "node.health-rollup", `"OK"`, quantity.ErrLimitHealth}, {"95", "node.health-rollup", `"Critical"`, nil},
		{"95", "gpu2.health-rollup", `"OK"`, nil}, {"70", "host.health-rollup", `"OK"`, nil},
	} {
		if err := limitedBy(t, two, c.reading, [2]string{c.source, c.shown}); !errors.Is(err, c.want) {
			t.Errorf("%s shown as %s at %s: %v, want %v", c.source, c.shown, c.reading, err, c.want)
		}
	}
}

// The numbers of a capture are held to the order that those of the file have, and to the hysteresis.
func TestLimitOrder(t *testing.T) {
	const caution, critical = "q:gpu1.temp0.upper-caution", "q:gpu1.temp0.upper-critical"
	for _, c := range []struct {
		name, limits string
		shows        [][2]string
		row          int
	}{
		{"in order", "upper-caution: captured, upper-critical: 105", [][2]string{{caution, "90"}}, -1},
		{"a captured one past one of the file", "upper-caution: captured, upper-critical: 105",
			[][2]string{{critical, "105"}, {caution, "120"}}, 2},
		{"two captured", "upper-caution: captured, upper-critical: captured", [][2]string{{caution, "105"}, {critical, "90"}}, 2},
		{"nearer than the hysteresis", "lower-critical: 40, upper-critical: captured, hysteresis: 50",
			[][2]string{{critical, "90"}}, 1},
	} {
		err := limitedBy(t, c.limits, "60", c.shows...)
		of, named := errors.AsType[*quantity.RowError](err)
		if c.row < 0 && err != nil || c.row >= 0 && (!errors.Is(err, quantity.ErrLimitOrder) || !named || of.Index != c.row) {
			t.Errorf("%s: %v, want row %d", c.name, err, c.row)
		}
	}
}
