// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
)

const kindWords = "temperature, power, energy, voltage, current, rotation, module, slot, tray-index"

// signalling is the base hardware with the signals given beside its own.
func signalling(signals string) string {
	return strings.Replace(base["hardware.yaml"], "signals:\n", "signals:\n"+signals, 1)
}

func TestSignalKinds(t *testing.T) {
	for _, kind := range strings.Split(kindWords, ", ") {
		p := load(t, tree(map[string]string{"hardware.yaml": signalling("  psu1.x: {from: 1, kind: " + kind + "}\n")}), b1)
		if got := p.Hardware.Signals["psu1.x"].Kind; string(got) != kind {
			t.Errorf("%s is read as %q", kind, got)
		}
	}
	if got := load(t, tree(nil), b1).Hardware.Signals["gpu1.temp"].Kind; got != "" {
		t.Errorf("a signal that says no kind is of %q, though its name is like one", got)
	}
	for _, word := range []string{"Temperature", "gauge", "trayIndex"} {
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": signalling("  psu1.x: {from: 1, kind: " + word + "}\n")}),
			b1)
		if !errors.Is(err, platform.ErrMalformed) || !strings.HasSuffix(err.Error(), "/signals/psu1.x/kind: none of "+kindWords) {
			t.Errorf("Load of the kind %s = %v, want it refused with the words", word, err)
		}
	}
}

// What a reading's type and unit, or the name of its property, prove, and nothing where they leave a doubt.
func TestKindOfReading(t *testing.T) {
	for _, c := range []struct {
		readingType, units string
		want               platform.SignalKind
	}{
		{"Temperature", "Cel", platform.SignalTemperature}, {"Power", "W", platform.SignalPower},
		{"EnergyJoules", "J", platform.SignalEnergy}, {"Voltage", "V", platform.SignalVoltage},
		{"Current", "A", platform.SignalCurrent}, {"Rotational", "RPM", platform.SignalRotation},
		{"Rotational", "{rev}/min", platform.SignalRotation}, {"", "W", platform.SignalPower},
		{"Temperature", "K", ""}, {"Power", "kW", ""}, {"EnergykWh", "kW.h", ""}, {"Temperature", "", ""}, {"", "", ""},
		{"Power", "Cel", ""}, {"Percent", "%", ""},
	} {
		if got := platform.KindOfReading(c.readingType, c.units); got != c.want {
			t.Errorf("%q in %q is of the kind %q, want %q", c.readingType, c.units, got, c.want)
		}
	}
	for pointer, want := range map[string]platform.SignalKind{
		"/Temperatures/0/ReadingCelsius": platform.SignalTemperature, "/TemperatureCelsius": platform.SignalTemperature,
		"/TemperatureCelsius/Reading":                   platform.SignalTemperature,
		"/TemperatureReadingsCelsius/3/Reading":         platform.SignalTemperature,
		"/Voltages/{n}/ReadingVolts":                    platform.SignalVoltage,
		"/PowerSupplies/0/LineInputVoltage":             platform.SignalVoltage,
		"/PowerSupplies/0/PowerInputWatts":              platform.SignalPower,
		"/PowerSupplies/0/PowerOutputWatts":             platform.SignalPower,
		"/PowerControl/0/PowerConsumedWatts":            platform.SignalPower,
		"/ConsumedPowerWatt":                            platform.SignalPower,
		"/PowerWatts/Reading":                           platform.SignalPower,
		"/PowerControl/0/PowerMetrics/MaxConsumedWatts": "", "/PowerLimitWatts/SetPoint": "", "/Reading": "",
		"/Fans/0/Reading": "", "/Oem/Vendor/ReadingCelsius": "", "/Temperatures/0/UpperThresholdCritical": "",
	} {
		if got := platform.KindOfPointer(pointer); got != want {
			t.Errorf("%s shows the kind %q, want %q", pointer, got, want)
		}
	}
}

// A signal that a place shows in another unit than its kind has is a doubt there, and one of no kind, or shown where no
// unit is known, is none.
func TestKindDoubts(t *testing.T) {
	const signals = `  psu1.t: {from: 1, kind: temperature}
  psu1.w: {from: 1, input: true, kind: power}
  psu1.v: {from: 1, kind: voltage}
  psu1.a: {from: 1, kind: current}
  psu1.none: {from: 1, input: true}
  psu1.slot: {from: 1, input: true, kind: slot}
`
	const record = "  - {id: 1, full: {owner: 0x20, number: 1, type: 1, eventType: 1, m: 1, units: {UNITS}}, reading: " +
		"{source: \"q:SIGNAL\"}}\n"
	sdr := func(units, signal string) string {
		return "ipmi:\n  sdr:\n  " + strings.NewReplacer("UNITS", units, "SIGNAL", signal).Replace(record)
	}
	row := func(pointer, signal string) string {
		return "  - {at: \"/redfish/v1/Chassis/1/X#" + pointer + "\", source: \"q:" + signal + "\"}\n"
	}
	recipe := "apiVersion: roost/v1\nkind: Emulation\nrecipes:\n  - machine: {type: one}\n" +
		"    storage: [{as: flash, size: 1MiB}]\n    network: [{port: eth0, serves: true}]\n    i2c:\n"
	sensor := func(signal string) string {
		return recipe + "      - {bus: b, address: 0x4a, kind: sensor, signal: " + signal + "}\n"
	}
	const powered = "  psu1: {regions: [power]}\n"
	pmbus := func(signals string) string {
		return recipe + "      - {bus: b, address: 0x4a, kind: pmbus, chip: c, of: psu1, signals: {" + signals + "}}\n"
	}
	analog := func(signal string) string {
		return strings.TrimSuffix(recipe, "    i2c:\n") + "    adc: [{engine: 0, channels: [{channel: 3, signal: " + signal +
			"}]}]\n"
	}
	const set, hw, emulation = "controllers/bmc/STD-1.0.1.yaml: ", "hardware.yaml: ", "emulation/bmc.yaml: "
	shows := func(shown, has string) string {
		return ": shows the signal as of the kind " + shown + ", and hardware.yaml has " + has
	}
	for name, c := range map[string]struct {
		signals, hardware, set, emulation string
		want                              []string
	}{
		"places that agree": {"", "enclosure: {load: psu1.w, share: psu1.w}\n", row("/PowerWatts/Reading", "psu1.w") +
			sdr("base: 1", "psu1.t"), sensor("psu1.t"), nil},
		"signals of no kind": {"", "enclosure: {load: psu1.none, share: psu1.none}\n",
			row("/PowerWatts/Reading", "psu1.none") + sdr("base: 1", "psu1.none"), sensor("psu1.none"), nil},
		"places of no known unit": {"", "", row("/Reading", "psu1.slot") + sdr("base: 0", "psu1.slot"),
			pmbus("vin: psu1.v, vout: psu1.v, iout: psu1.a, pin: psu1.w, temp: psu1.t, other: psu1.slot"), nil},
		"an enclosure": {"", "enclosure: {load: psu1.t, share: psu1.slot}\n", "", "",
			[]string{hw + "/enclosure/load" + shows("power", "temperature"), hw + "/enclosure/share" + shows("power", "slot")}},
		"a stated row": {"", "", row("/Voltages/{n}/ReadingVolts", "psu1.a"), "",
			[]string{set + "/stated/1/at" + shows("voltage", "current")}},
		"a sensor of IPMI": {"", "", sdr("base: 6", "psu1.v"), "",
			[]string{set + "/ipmi/sdr/0/full/units/base" + shows("power", "voltage")}},
		"a sensor of IPMI in a unit that no kind has": {"", "", sdr("base: 2", "psu1.t"), "",
			[]string{set + "/ipmi/sdr/0/full/units/base: shows the signal in a unit that no kind has, and hardware.yaml has " +
				"temperature"}},
		"a sensor of IPMI in percent": {"", "", sdr("base: 6, percentage: true", "psu1.w"), "",
			[]string{set + "/ipmi/sdr/0/full/units/percentage: shows the signal as a percentage, and hardware.yaml has power"}},
		"a sensor of IPMI in a unit for each time": {"", "", sdr("base: 1, rate: 3", "psu1.t"), "",
			[]string{set + "/ipmi/sdr/0/full/units/rate: shows the signal as a rate, and hardware.yaml has temperature"}},
		"a sensor of IPMI in a unit of two": {"", "", sdr("base: 6, relation: 2, modifier: 22", "psu1.w"), "",
			[]string{set + "/ipmi/sdr/0/full/units/modifier: shows the signal in a unit made of two, and hardware.yaml has " +
				"power"}},
		"a sensor of IPMI in percent of a signal of no kind": {"", "", sdr("base: 2, percentage: true", "psu1.none"), "", nil},
		"a sensor of the board": {"", "", "", sensor("psu1.w"),
			[]string{emulation + "/recipes/0/i2c/0/signal" + shows("temperature", "power")}},
		"a power part": {"", "", "", pmbus("vin: psu1.a, iout: psu1.v"),
			[]string{emulation + "/recipes/0/i2c/0/signals/iout" + shows("current", "voltage"),
				emulation + "/recipes/0/i2c/0/signals/vin" + shows("voltage", "current")}},
		"an analog input of volts": {"", "", "", analog("psu1.v"), nil},
		"an analog input of amperes": {"", "", "", analog("psu1.a"),
			[]string{emulation + "/recipes/0/adc/0/channels/0/signal" + shows("voltage", "current")}},
		"counts": {"  psu1.c1: {from: \"counter(1)\", kind: energy}\n  psu1.c2: {from: \" counter (1)\", kind: power}\n" +
			"  psu1.c3: {from: \"counter(1)\"}\n", "", "", "",
			[]string{hw + "/signals/psu1.c2/kind: is power, which no count is"}},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{bmcSet: base[bmcSet] + c.set, "hardware.yaml": strings.Replace(
				signalling(signals+c.signals), "statechart:\n", "statechart:\n"+powered, 1) + c.hardware}
			if c.emulation != "" {
				files["emulation/bmc.yaml"] = c.emulation
			}
			got := load(t, tree(files), b1).Doubts(profile.Table{})
			got = slices.DeleteFunc(got, func(d string) bool {
				return !strings.Contains(d, "/kind: ") && !strings.Contains(d, "shows the signal")
			})
			if !slices.Equal(got, c.want) {
				t.Errorf("the doubts are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}
