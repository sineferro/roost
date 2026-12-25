// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"testing"

	"github.com/sineferro/roost/platform"
)

// A file is held to its form and to what is possible. Which chips, pins and layouts a simulator has is not for it to say, so
// one that a simulator lacks is read as any other.
func TestEmulationBeyondASimulator(t *testing.T) {
	part := func(edits ...func(string) string) func(string) string {
		p := emuPart
		for _, f := range edits {
			p = f(p)
		}
		return emuMux(p)
	}
	for _, e := range []struct {
		name   string
		mutate func(string) string
	}{
		{"a power part of another chip", part(emuSub("mp5990", "lm25066"))},
		{"a power part that leaves a reading out", part(emuSub("vout: gpu1.temp, ", ""))},
		{"a power part of a further reading", part(emuSub("vin: gpu1.temp", "vin: gpu1.temp, iin: gpu1.temp"))},
		{"a power part with a shunt", part(emuSub("of: gpu1,", "of: gpu1, shunt: 10000,"))},
		{"a CPLD of another chip", chain(emuConfigured, emuSub("lcmxo3lf-4300c", "lcmxo9-1"))},
		{"a clock of another chip", emuChip(emuSub("chip: nct3018y", "chip: ds1338"))},
		{"a clock of another layout", emuSub("rtc: two-counter", "rtc: ds1338")},
		{"a clock in the last word", emuSub("at: 0x1e781000", "at: 0xfffffffc")},
		{"a pin of another machine", emuSub("pin: gpioG0", "pin: gpio187")},
		{"a flash of another format", emuHeld(emuSub("format: ffs", "format: squash"), emuSub("size: 1MiB", "size: 100"))},
	} {
		t.Run(e.name, func(t *testing.T) { load(t, emuTree(map[string]string{emuBMC: e.mutate(emuRich)}), b1) })
	}
	t.Run("parts on the board of the HMC", func(t *testing.T) {
		const parts = "    i2c: [{bus: aspeed.i2c.bus.4, address: 0x48, kind: sensor, signal: gpu1.temp}]\n"
		pl := load(t, emuTree(map[string]string{emuHMC: emuSideless(t) + parts}), b1)
		if x := pl.Emulation["hmc"].Recipes[0].I2C; len(x) != 1 || x[0].Kind != platform.PartSensor {
			t.Errorf("the HMC's parts are %+v", x)
		}
	})
}
