// SPDX-License-Identifier: BSD-3-Clause

package quantity_test

import (
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/start/quantity"
)

// The kind of a signal is what the capture says of the reading, and none where it says nothing, or two things.
func TestSignalOfQuantity(t *testing.T) {
	const thermal, metrics = c1 + "/Thermal", c1 + "/EnvironmentMetrics"
	legacy := func(typ, members string) string { return `{"@odata.type":"#` + typ + `.v1_7_0.X",` + members + `}` }
	of := func(basis string) string {
		return `{"@odata.type":"#Sensor.v1_10_1.Sensor","ReadingType":"Temperature","ReadingUnits":"Cel",` +
			`"ReadingBasis":` + basis + `,"Reading":38}`
	}
	for name, c := range map[string]struct {
		bodies map[string]string
		id     string
		want   platform.SignalKind
	}{
		"a sensor by its type and units": {map[string]string{cpuTemp: sensor("S", "Temperature", "Cel", "52", 0)},
			cpuTemp + "#/Reading", platform.SignalTemperature},
		"a sensor in another unit": {map[string]string{cpuTemp: sensor("S", "Temperature", "K", "325", 0)},
			cpuTemp + "#/Reading", ""},
		"a sensor from zero": {map[string]string{cpuTemp: of(`"Zero"`)}, cpuTemp + "#/Reading", platform.SignalTemperature},
		"a sensor of no basis": {map[string]string{cpuTemp: of("null")}, cpuTemp + "#/Reading",
			platform.SignalTemperature},
		"what is left to a limit": {map[string]string{cpuTemp: of(`"Headroom"`)}, cpuTemp + "#/Reading", ""},
		"a difference":            {map[string]string{cpuTemp: of(`"Delta"`)}, cpuTemp + "#/Reading", ""},
		"a sensor that says nothing": {map[string]string{cpuTemp: sensor("CPU Temperature", "", "", "52", 0)},
			cpuTemp + "#/Reading", ""},
		"a counter of energy": {map[string]string{energy: sensor("S", "EnergyJoules", "J", "5", 0)},
			energy + "#/Reading", platform.SignalEnergy},
		"an old member whose name has the unit": {map[string]string{c1 + "/Power": legacy("Power",
			`"PowerControl":[{"PowerConsumedWatts":23}]`)}, c1 + "/Power#/PowerControl/0/PowerConsumedWatts",
			platform.SignalPower},
		"the least of a time": {map[string]string{c1 + "/Power": legacy("Power",
			`"PowerControl":[{"PowerMetrics":{"MinConsumedWatts":23}}]`)},
			c1 + "/Power#/PowerControl/0/PowerMetrics/MinConsumedWatts", ""},
		"a fan with its unit": {map[string]string{thermal: legacy("Thermal", `"Fans":[{"Reading":50,"ReadingUnits":"RPM"}]`)},
			thermal + "#/Fans/0/Reading", platform.SignalRotation},
		"a fan in percent": {map[string]string{thermal: legacy("Thermal", `"Fans":[{"Reading":50,"ReadingUnits":"Percent"}]`)},
			thermal + "#/Fans/0/Reading", ""},
		"a fan without a unit": {map[string]string{thermal: legacy("Thermal", `"Fans":[{"Reading":50}]`)},
			thermal + "#/Fans/0/Reading", ""},
		"a property that a report names": {map[string]string{metrics: legacy("EnvironmentMetrics", `"PowerWatts":{"Reading":7}`),
			report: `{"@odata.type":"#MetricReport.v1_5_2.MetricReport","MetricValues":[` +
				entry(metrics+"#/PowerWatts/Reading", "7", stampA) + "]}"}, metrics + "#/PowerWatts/Reading",
			platform.SignalPower},
		"a sensor and an old member that agree": {map[string]string{cpuTemp: sensor("S", "Temperature", "Cel", "52", 1),
			thermal: legacy("Thermal", `"Temperatures":[{"SensorNumber":1,"ReadingCelsius":52}]`)},
			cpuTemp + "#/Reading", platform.SignalTemperature},
		"a sensor and a reading that names it as its source that do not": {map[string]string{
			cpuTemp: sensor("S", "Power", "W", "52", 1), c1 + "/ThermalMetrics": legacy("ThermalMetrics",
				`"TemperatureReadingsCelsius":[{"Reading":52,"DataSourceUri":"`+cpuTemp+`"}]`)},
			cpuTemp + "#/Reading", ""},
	} {
		t.Run(name, func(t *testing.T) {
			for _, q := range quantity.Aliases(resources(c.bodies, nil), nums).Quantities {
				if q.ID() == c.id {
					if q.Signal != c.want {
						t.Errorf("a signal of it is of the kind %q, want %q", q.Signal, c.want)
					}
					return
				}
			}
			t.Error("the capture shows no such quantity")
		})
	}
}
