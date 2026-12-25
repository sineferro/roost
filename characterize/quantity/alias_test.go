// SPDX-License-Identifier: BSD-3-Clause

package quantity_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize/quantity"
	"github.com/sineferro/roost/platform/profile"
)

const (
	c1      = "/redfish/v1/Chassis/1"
	c2      = "/redfish/v1/Chassis/2"
	gpu     = "/redfish/v1/Chassis/RELAY_ACC_1"
	report  = "/redfish/v1/TelemetryService/MetricReports/RELAY_Report_0"
	stampA  = "2025-12-01T07:59:41.000+00:00"
	stampB  = "2025-12-01T07:59:50+00:00"
	cpuTemp = c1 + "/Sensors/ProcTempA"
	gpuTemp = gpu + "/Sensors/RELAY_ACC_1_TEMP_0"
	energy  = gpu + "/Sensors/RELAY_ACC_1_Energy_0"
	power   = gpu + "/Sensors/RELAY_ACC_1_Power_0"
	port    = gpu + "/Ports/Link_0/Metrics"
)

// nums are the aliases a family names: where a sensor resource gives its number, which a legacy member names.
var nums = profile.Aliases{SensorNumber: "/Oem/Vendor/SensorNumber"}

func sensor(id, typ, units, reading string, number int) string {
	b := `{"@odata.type":"#Sensor.v1_10_1.Sensor","Id":"` + id + `"`
	if typ != "" {
		b += `,"ReadingType":"` + typ + `","ReadingUnits":"` + units + `"`
	}
	b += `,"Reading":` + reading + `,"Thresholds":{"UpperCritical":{"Reading":88}}`
	if number > 0 {
		b += fmt.Sprintf(`,"Oem":{"Vendor":{"SensorNumber":%d}}`, number)
	}
	return b + "}"
}

func entry(property, value, stamp string) string {
	return `{"MetricId":"m","MetricProperty":"` + property + `","MetricValue":"` + value + `","Timestamp":"` + stamp + `"}`
}

// capture is a small capture holding each rule's case. Its report names the relayed controller's sensors by their bare
// paths, as it writes them, and the BMC's by its Reading's pointer: sensors, legacy members joined by sensor number,
// listed readings joined by their source, report entries joined by their property, and readings joined to nothing.
var capture = map[string]string{
	cpuTemp:                  sensor("ProcTempA", "Temperature", "Cel", "52", 1),
	c1 + "/Sensors/FanA":     sensor("FanA", "Rotational", "RPM", "6100", 31),
	c1 + "/Sensors/BatteryA": sensor("BatteryA", "", "", "4", 12),
	c1 + "/Sensors/Broken":   `{"@odata.type":"#Sensor.v1_10_1.Sensor","ReadingType":"Temperature","Reading":`,
	c1 + "/Thermal": `{"@odata.type":"#Thermal.v1_6_2.Thermal","Temperatures":[` +
		`{"SensorNumber":1,"ReadingCelsius":52,"UpperThresholdCritical":88},{"SensorNumber":17,"ReadingCelsius":33}],` +
		`"Fans":[{"SensorNumber":31,"Reading":6100}]}`,
	c2 + "/Thermal": `{"@odata.type":"#Thermal.v1_6_2.Thermal","Temperatures":[{"SensorNumber":1,"ReadingCelsius":30}]}`,
	c1 + "/Power": `{"@odata.type":"#Power.v1_7_3.Power","Voltages":[{"SensorNumber":99,"ReadingVolts":12.18}],` +
		`"PowerControl":[{"PowerConsumedWatts":2380,"PowerMetrics":{"IntervalInMin":1,"MinConsumedWatts":2000}}]}`,
	c1 + "/ThermalSubsystem/ThermalMetrics": `{"@odata.type":"#ThermalMetrics.v1_0_0.ThermalMetrics",` +
		`"TemperatureReadingsCelsius":[{"DataSourceUri":"` + cpuTemp + `","Reading":52}]}`,
	gpuTemp:                               sensor("RELAY_ACC_1_TEMP_0", "Temperature", "Cel", "38.375", 0),
	power:                                 sensor("RELAY_ACC_1_Power_0", "Power", "W", "312.5", 0),
	energy:                                sensor("RELAY_ACC_1_Energy_0", "EnergyJoules", "J", "123456789", 0),
	gpu + "/Sensors/RELAY_ACC_1_Energy_1": sensor("RELAY_ACC_1_Energy_1", "EnergyJoules", "J", "null", 0),
	gpu + "/ThermalSubsystem/ThermalMetrics": `{"@odata.type":"#ThermalMetrics.v1_0_0.ThermalMetrics",` +
		`"TemperatureReadingsCelsius":[{"DataSourceUri":"` + gpuTemp + `","Reading":"38.375000"},` +
		`{"DataSourceUri":"/redfish/v1/Nowhere","Reading":"1.000000"}]}`,
	gpu + "/EnvironmentMetrics": `{"@odata.type":"#EnvironmentMetrics.v1_2_0.EnvironmentMetrics",` +
		`"PowerWatts":{"DataSourceUri":"` + power + `","Reading":312.5},` +
		`"EnergyJoules":{"DataSourceUri":"` + energy + `","Reading":123456789}}`,
	port: `{"@odata.type":"#PortMetrics.v1_9_1.PortMetrics","RXBytes":1000,"Networking":{"RXFrames":5}}`,
	report: `{"@odata.type":"#MetricReport.v1_5_2.MetricReport","MetricValues":[` +
		entry(gpuTemp, "38.375000", stampA) + "," + entry(energy, "123456789", stampA) + "," +
		entry(cpuTemp+"#/Reading", "52", stampB) + "," + entry(port+"#/RXBytes", "1000", stampA) + "," +
		entry(c1+"/Power#/PowerControl/0", "2380", stampA) + "," + entry("/redfish/v1/Absent#/Reading", "1", stampA) +
		"," + entry(port, "1000", stampA) + "]}",
}

const (
	sensorAt = profile.SensorReading
	legacyAt = profile.Legacy
	listedAt = profile.Listed
	reportAt = profile.Report
)

type wantQ struct {
	kind   quantity.Kind
	value  string
	places []string
}

func place(path, pointer string, s profile.Surface, r quantity.Placement, at ...string) string {
	return fmt.Sprintf("%s#%s|%d|%s|%s", path, pointer, s, r, strings.Join(at, ""))
}

const (
	bySensor   = quantity.SensorRule
	byNumber   = quantity.NumberRule
	bySource   = quantity.SourceRule
	byProperty = quantity.PropertyRule
	asTarget   = quantity.TargetRule
	unjoined   = quantity.UnjoinedRule
)

// wantTable is the alias table of capture, by quantity.
var wantTable = map[string]wantQ{
	c1 + "/Power#/PowerControl/0/PowerConsumedWatts": {quantity.Gauge, "2380",
		[]string{place(c1+"/Power", "/PowerControl/0/PowerConsumedWatts", legacyAt, unjoined)}},
	c1 + "/Power#/PowerControl/0/PowerMetrics/MinConsumedWatts": {quantity.Gauge, "2000",
		[]string{place(c1+"/Power", "/PowerControl/0/PowerMetrics/MinConsumedWatts", legacyAt, unjoined)}},
	c1 + "/Power#/Voltages/0/ReadingVolts": {quantity.Gauge, "12.18",
		[]string{place(c1+"/Power", "/Voltages/0/ReadingVolts", legacyAt, unjoined)}},
	cpuTemp + "#/Reading": {quantity.Gauge, "52", []string{place(cpuTemp, "/Reading", sensorAt, bySensor),
		place(c1+"/Thermal", "/Temperatures/0/ReadingCelsius", legacyAt, byNumber),
		place(c1+"/ThermalSubsystem/ThermalMetrics", "/TemperatureReadingsCelsius/0/Reading", listedAt, bySource),
		place(report, "/MetricValues/2/MetricValue", reportAt, byProperty, stampB)}},
	c1 + "/Sensors/FanA#/Reading": {quantity.Gauge, "6100", []string{
		place(c1+"/Sensors/FanA", "/Reading", sensorAt, bySensor), place(c1+"/Thermal", "/Fans/0/Reading", legacyAt, byNumber)}},
	c1 + "/Sensors/BatteryA#/Reading": {quantity.Discrete, "4",
		[]string{place(c1+"/Sensors/BatteryA", "/Reading", sensorAt, bySensor)}},
	c1 + "/Thermal#/Temperatures/1/ReadingCelsius": {quantity.Gauge, "33",
		[]string{place(c1+"/Thermal", "/Temperatures/1/ReadingCelsius", legacyAt, unjoined)}},
	c2 + "/Thermal#/Temperatures/0/ReadingCelsius": {quantity.Gauge, "30",
		[]string{place(c2+"/Thermal", "/Temperatures/0/ReadingCelsius", legacyAt, unjoined)}},
	port + "#/RXBytes": {quantity.Counter, "1000", []string{place(port, "/RXBytes", 0, asTarget),
		place(report, "/MetricValues/3/MetricValue", reportAt, byProperty, stampA)}},
	energy + "#/Reading": {quantity.Counter, "123456789", []string{place(energy, "/Reading", sensorAt, bySensor),
		place(gpu+"/EnvironmentMetrics", "/EnergyJoules/Reading", listedAt, bySource),
		place(report, "/MetricValues/1/MetricValue", reportAt, byProperty, stampA)}},
	power + "#/Reading": {quantity.Gauge, "312.5", []string{place(power, "/Reading", sensorAt, bySensor),
		place(gpu+"/EnvironmentMetrics", "/PowerWatts/Reading", listedAt, bySource)}},
	gpuTemp + "#/Reading": {quantity.Gauge, "38.375", []string{place(gpuTemp, "/Reading", sensorAt, bySensor),
		place(gpu+"/ThermalSubsystem/ThermalMetrics", "/TemperatureReadingsCelsius/0/Reading", listedAt, bySource),
		place(report, "/MetricValues/0/MetricValue", reportAt, byProperty, stampA)}},
	gpu + "/ThermalSubsystem/ThermalMetrics#/TemperatureReadingsCelsius/1/Reading": {quantity.Gauge, "1.000000",
		[]string{place(gpu+"/ThermalSubsystem/ThermalMetrics", "/TemperatureReadingsCelsius/1/Reading", listedAt, unjoined)}},
}

func resources(bodies map[string]string, r *rand.Rand) []quantity.Resource {
	var out []quantity.Resource
	for p, b := range bodies {
		out = append(out, quantity.Resource{Path: p, Body: []byte(b)})
	}
	if r != nil {
		r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	}
	return out
}

func tableOf(tb quantity.Table) map[string]wantQ {
	out := map[string]wantQ{}
	for _, q := range tb.Quantities {
		w := wantQ{kind: q.Kind, value: q.Value}
		for _, p := range q.Places {
			w.places = append(w.places, place(p.Path, p.Pointer, p.Surface, p.Rule, p.At))
		}
		out[q.ID()] = w
	}
	return out
}

func TestAliases(t *testing.T) {
	t.Run("every quantity with its kind, its class and every place that shows it", func(t *testing.T) {
		got := quantity.Aliases(resources(capture, nil), nums)
		for id, w := range wantTable {
			if g, ok := tableOf(got)[id]; !ok || !reflect.DeepEqual(g, w) {
				t.Errorf("%s:\n got %+v (%v)\nwant %+v", id, g, ok, w)
			}
		}
		for id := range tableOf(got) {
			if _, ok := wantTable[id]; !ok {
				t.Errorf("a quantity %s, want none", id)
			}
		}
		for i := 1; i < len(got.Quantities); i++ {
			if got.Quantities[i-1].ID() >= got.Quantities[i].ID() {
				t.Errorf("quantity %s listed after %s; want them by ID", got.Quantities[i].ID(), got.Quantities[i-1].ID())
			}
		}
	})
	t.Run("the table does not depend on the order it read the bodies in", func(t *testing.T) {
		want := quantity.Aliases(resources(capture, nil), nums)
		for seed := range uint64(8) {
			if got := quantity.Aliases(resources(capture, rand.New(rand.NewPCG(seed, 1))), nums); !reflect.DeepEqual(got, want) {
				t.Fatalf("shuffled with seed %d, the table differs", seed)
			}
		}
	})
	t.Run("a body past its bound shows no quantity, and nothing that names it joins it", func(t *testing.T) {
		big := strings.TrimSuffix(sensor("Big", "Temperature", "Cel", "50", 0), "}") + `,"Pad":[` +
			strings.Repeat("0,", 1<<16) + "0]}"
		got := tableOf(quantity.Aliases(resources(map[string]string{
			c1 + "/Sensors/Big":   big,
			c1 + "/Sensors/Small": sensor("Small", "Temperature", "Cel", "47", 0),
			c1 + "/ThermalSubsystem/ThermalMetrics": `{"@odata.type":"#ThermalMetrics.v1_0_0.ThermalMetrics",` +
				`"TemperatureReadingsCelsius":[{"DataSourceUri":"` + c1 + `/Sensors/Big","Reading":50}]}`,
		}, nil), nums))
		if _, ok := got[c1+"/Sensors/Big#/Reading"]; ok || len(got[c1+"/Sensors/Small#/Reading"].places) != 1 {
			t.Errorf("table %v; want the small sensor alone, and the listed reading its own quantity", got)
		}
		listed := c1 + "/ThermalSubsystem/ThermalMetrics#/TemperatureReadingsCelsius/0/Reading"
		if w := got[listed]; w.kind != quantity.Gauge || len(w.places) != 1 {
			t.Errorf("the listed reading of the unread sensor: %+v, want a gauge of its own, at its one place", w)
		}
	})
	t.Run("a body built to cost what its size does not, by deep names or unread scalars, costs little", func(t *testing.T) {
		name := strings.Repeat("n", 1000)
		deep := strings.Repeat(`{"`+name+`":`, 60) + "[" + strings.Repeat("0,", 30000) + "0]" + strings.Repeat("}", 60)
		wide := `{"@odata.type":"#Thermal.v1_6_2.Thermal","Pad":[` + strings.Repeat("0,", 60000) + "0]}"
		if n, size := quantity.Kept(quantity.Resource{Path: c1 + "/Thermal", Body: []byte(wide)}); n != 1 ||
			size != len("/@odata.type#Thermal.v1_6_2.Thermal") {
			t.Errorf("of the wide body the table keeps %d scalars of %d bytes; want its type alone", n, size)
		}
		for what, body := range map[string]string{"deep": deep, "wide": wide} {
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			got := quantity.Aliases([]quantity.Resource{{Path: c1 + "/Thermal", Body: []byte(body)}}, nums)
			runtime.ReadMemStats(&after)
			if len(got.Quantities) != 0 || after.TotalAlloc-before.TotalAlloc > 64<<20 {
				t.Errorf("%s, %d bytes: %d quantities after allocating %d bytes; want none, under 64 MiB", what, len(body),
					len(got.Quantities), after.TotalAlloc-before.TotalAlloc)
			}
		}
	})
}

func FuzzAliases(f *testing.F) {
	for p, b := range capture {
		f.Add(p, []byte(b))
	}
	f.Add(c1+"/Sensors/FanB", []byte(sensor("FanB", "Rotational", "RPM", "900", 31))) // the number of another
	f.Fuzz(func(t *testing.T, path string, body []byte) {
		bodies := map[string]string{}
		for p, b := range capture {
			bodies[p] = b
		}
		bodies[path] = string(body)
		tb := quantity.Aliases(resources(bodies, nil), nums)
		seen := map[string]bool{}
		for _, q := range tb.Quantities {
			if len(q.Places) == 0 || seen[q.ID()] {
				t.Fatalf("a quantity with no place, or listed twice: %+v", q)
			}
			seen[q.ID()] = true
			for _, p := range q.Places {
				if _, ok := bodies[p.Path]; !ok {
					t.Fatalf("a place %s#%s in no body", p.Path, p.Pointer)
				}
			}
		}
	})
}

// A report entry's property that no rule reads takes its kind from its captured literal and its name: true or false
// is a bool, an ISO 8601 duration a duration, any other string an enum, and a number a counter where its name counts
// (a count, bytes, a lifetime total or a PCIe error) and a gauge elsewhere.
func TestTargetKinds(t *testing.T) {
	metrics := gpu + "/Processors/ACC_1/ProcessorMetrics"
	props := []struct {
		pointer, literal string
		want             quantity.Kind
	}{
		{"/Enabled", "true", quantity.Bool}, {"/Stale", "false", quantity.Bool},
		{"/Oem/Vendor/AccumulatedSMUtilizationDuration", `"PT1H2M3.456S"`, quantity.Duration},
		{"/Oem/Vendor/Idle", `"P1DT0S"`, quantity.Duration},
		{"/LinkStatus", `"LinkUp"`, quantity.Enum}, {"/Mode", `"P"`, quantity.Enum}, {"/Width", `"PT"`, quantity.Enum},
		{"/CorrectableECCErrorCount", "3", quantity.Counter}, {"/TXBytes", "1000", quantity.Counter},
		{"/LifeTime/UncorrectableECCErrorCount", "0", quantity.Counter}, {"/PCIeErrors/ReplayCount", "7", quantity.Counter},
		{"/CacheMetricsTotal/LifeTime/BlocksRead", "2", quantity.Counter},
		{"/OperatingSpeedMHz", "1980", quantity.Gauge}, {"/BandwidthPercent", "12.5", quantity.Gauge},
		{"/CountdownSeconds", "4", quantity.Gauge}, {"/BytesPerSecond", "4", quantity.Gauge},
		{"/PowerLimitWatts", "null", quantity.Gauge},
	}
	body, entries := "{", ""
	for i, p := range props {
		name := strings.TrimPrefix(p.pointer, "/")
		if strings.Count(name, "/") > 0 {
			continue
		}
		if i > 0 && body != "{" {
			body += ","
		}
		body += `"` + name + `":` + p.literal
	}
	body += `,"Oem":{"Vendor":{"AccumulatedSMUtilizationDuration":"PT1H2M3.456S","Idle":"P1DT0S"}},` +
		`"LifeTime":{"UncorrectableECCErrorCount":0},"PCIeErrors":{"ReplayCount":7},` +
		`"CacheMetricsTotal":{"LifeTime":{"BlocksRead":2}}}`
	for i, p := range props {
		if i > 0 {
			entries += ","
		}
		entries += entry(metrics+"#"+p.pointer, "1", stampA)
	}
	got := tableOf(quantity.Aliases(resources(map[string]string{metrics: body,
		report: `{"@odata.type":"#MetricReport.v1_5_2.MetricReport","MetricValues":[` + entries + "]}"}, nil), nums))
	if len(got) != len(props) {
		t.Errorf("%d quantities, want %d", len(got), len(props))
	}
	for _, p := range props {
		q, ok := got[metrics+"#"+p.pointer]
		if !ok || q.kind != p.want {
			t.Errorf("%s: %+v (%v), want a %s", p.pointer, q, ok, p.want)
		}
	}
}

func TestSensorKindWithoutReadingType(t *testing.T) {
	const at = "/redfish/v1/Chassis/C1/Sensors/S"
	kindOf := func(t *testing.T, fields string) quantity.Kind {
		t.Helper()
		body := `{"@odata.type":"#Sensor.v1_10_1.Sensor","Id":"S",` + fields + `"Reading":5}`
		q, ok := tableOf(quantity.Aliases([]quantity.Resource{{Path: at, Body: []byte(body)}}, nums))[at+"#/Reading"]
		if !ok {
			t.Fatal("the sensor's reading is no quantity")
		}
		return q.kind
	}
	t.Run("units with a null or absent type make a gauge", func(t *testing.T) {
		for name, fields := range map[string]string{"null": `"ReadingType":null,"ReadingUnits":"Cel",`,
			"absent": `"ReadingUnits":"Cel",`} {
			if got := kindOf(t, fields); got != quantity.Gauge {
				t.Errorf("%s type: kind %s, want gauge", name, got)
			}
		}
	})
	t.Run("no units, or empty ones, leave it discrete", func(t *testing.T) {
		for name, fields := range map[string]string{"none": `"ReadingType":null,`, "empty": `"ReadingUnits":"",`,
			"null": `"ReadingUnits":null,`} {
			if got := kindOf(t, fields); got != quantity.Discrete {
				t.Errorf("%s units: kind %s, want discrete", name, got)
			}
		}
	})
	t.Run("energy units with a null or absent type make a counter", func(t *testing.T) {
		for name, fields := range map[string]string{"null": `"ReadingType":null,"ReadingUnits":"kW.h",`,
			"absent": `"ReadingUnits":"J",`} {
			if got := kindOf(t, fields); got != quantity.Counter {
				t.Errorf("%s type: kind %s, want counter", name, got)
			}
		}
	})
	t.Run("a type that is no string is no absent type", func(t *testing.T) {
		for name, fields := range map[string]string{"number": `"ReadingType":5,"ReadingUnits":"Cel",`,
			"bool": `"ReadingType":true,"ReadingUnits":"kW.h",`} {
			if got := kindOf(t, fields); got != quantity.Discrete {
				t.Errorf("%s type: kind %s, want discrete", name, got)
			}
		}
	})
	t.Run("an explicit type still wins over the units", func(t *testing.T) {
		if got := kindOf(t, `"ReadingType":"EnergykWh","ReadingUnits":"Cel",`); got != quantity.Counter {
			t.Errorf("energy type: kind %s, want counter", got)
		}
		if got := kindOf(t, `"ReadingType":"Temperature",`); got != quantity.Discrete {
			t.Errorf("a type with no units: kind %s, want discrete", got)
		}
	})
}
