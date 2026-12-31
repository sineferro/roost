// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"strings"
	"testing"

	"github.com/sineferro/roost/platform"
)

// muxed is how many parts of r are PMBus parts behind the multiplexer of bus 1.
func muxed(r *platform.Recipe) (n int) {
	for _, x := range r.I2C {
		if x.Kind == platform.PartPMBus && x.Bus == "aspeed.i2c.bus.1" && x.Mux != nil && x.Mux.Address == 0x70 {
			n++
		}
	}
	return n
}

// emuPowered is the fixture hardware with the power parts of the second board's recipe: each a part of the host with power of
// its own, and a signal for each reading.
func emuPowered() string {
	hw := base["hardware.yaml"]
	var parts, signals, charts strings.Builder
	for _, of := range []string{"efuse0", "hsc2", "hsc3"} {
		parts.WriteString("  " + of + ": {kind: hsc}\n")
		parts.WriteString("  " + of + "-input: {kind: hsc}\n")
		charts.WriteString("  " + of + ": {parent: host, regions: [power], parentEvents: {ac-loss: propagate}}\n")
		for _, r := range []string{"-input.vin", ".vout", ".iout", ".pin", "-input.temp"} {
			signals.WriteString("  " + of + r + ": {from: \"noise(12.0, 0.0)\"}\n")
		}
	}
	parts.WriteString("  scm: {kind: board}\n")
	for _, rail := range []string{"p12v", "p5v", "p3v3", "p2v5", "p1v8", "pgppa", "p1v2", "p3v-bat", "p1v0"} {
		signals.WriteString("  scm." + rail + ": {from: 1, kind: voltage}\n")
	}
	hw = strings.Replace(hw, "components:\n", "components:\n"+parts.String(), 1)
	hw = strings.Replace(hw, "signals:\n", "signals:\n"+signals.String(), 1)
	return strings.ReplaceAll(hw+charts.String(), "rly", "hmc")
}

// emuPart is a PMBus part of the rich file's board, behind a multiplexer, its five readings from the card's one signal.
const emuPart = "      - {bus: aspeed.i2c.bus.4, mux: {address: 0x70, channel: 0}, address: 0x22, kind: pmbus, chip: mp5990, " +
	"of: gpu1,\n         signals: {vin: gpu1.temp, vout: gpu1.temp, iout: gpu1.temp, pin: gpu1.temp, temp: gpu1.temp}}\n"

// emuMux is the rich file with PMBus part(s) added.
func emuMux(parts ...string) func(string) string {
	const clock = "    clock: {rtc: two-counter, at: 0x1e781000}\n"
	return emuSub(clock, strings.Join(parts, "")+clock)
}

func TestEmulationPMBus(t *testing.T) {
	edit := func(old, new string) string {
		if !strings.Contains(emuPart, old) {
			t.Fatalf("no %q in the part", old)
		}
		return strings.Replace(emuPart, old, new, 1)
	}
	const at, mux = "/recipes/0/i2c/3", "/recipes/0/i2c/3/mux"
	bad, ref := platform.ErrMalformed, platform.ErrReference
	refused := func(t *testing.T, rows ...emuRow) {
		for _, r := range rows {
			t.Run(r.name, func(t *testing.T) { emuRefused(t, r, "") })
		}
	}
	part := func(name string, p string, is error, at string) emuRow { return emuRow{name, emuMux(p), is, at, ""} }
	t.Run("T-EMUC-115", func(t *testing.T) {
		onParent := func(addr string) string {
			return "      - {bus: aspeed.i2c.bus.4, address: " + addr + ", kind: sensor, signal: gpu1.temp}\n"
		}
		refused(t,
			part("a channel past 7", edit("channel: 0", "channel: 8"), bad, mux+"/channel"),
			part("a channel below 0", edit("channel: 0", "channel: -1"), bad, mux+"/channel"),
			part("no channel", edit(", channel: 0", ""), bad, mux+"/channel"),
			part("a mux below 0x70", edit("address: 0x70", "address: 0x6f"), bad, mux+"/address"),
			part("a mux above 0x77", edit("address: 0x70", "address: 0x78"), bad, mux+"/address"),
			part("no mux address", edit("address: 0x70, ", ""), bad, mux+"/address"),
			part("a part at the mux's own address behind it", edit("address: 0x22", "address: 0x70"), bad, at+"/address"),
			emuRow{"a part on the bus at the mux's address, after it", emuMux(emuPart, onParent("0x70")), bad,
				"/recipes/0/i2c/4/address", ""},
			emuRow{"a part on the bus at the mux's address, before it", emuMux(onParent("0x70"), emuPart), bad,
				"/recipes/0/i2c/3/address", ""},
			emuRow{"a part on the bus at a channel part's address, after it", emuMux(emuPart, onParent("0x22")), bad,
				"/recipes/0/i2c/4/address", ""},
			emuRow{"a part on the bus at a channel part's address, before it", emuMux(onParent("0x22"), emuPart), bad,
				"/recipes/0/i2c/3/address", ""},
			emuRow{"a device at a channel part's address", func(s string) string {
				part := strings.Replace(edit("aspeed.i2c.bus.4", "aspeed.i2c.bus.3"), "address: 0x22", "address: 0x4c", 1)
				return emuMux(part)(s)
			}, bad, "/recipes/0/devices/0/address", ""},
			emuRow{"an SSIF at a channel part's address", func(s string) string {
				return emuSub("    kcs: 3\n", "    ssif: {bus: aspeed.i2c.bus.4, address: 0x22}\n")(emuMux(emuPart)(s))
			}, bad, "/recipes/0/ssif/address", ""},
			emuRow{"two parts on one slot", emuMux(emuPart, emuPart), bad, "/recipes/0/i2c/4/address", ""},
			emuRow{"an SSIF at the mux's address", func(s string) string {
				return emuSub("    kcs: 3\n", "    ssif: {bus: aspeed.i2c.bus.4, address: 0x70}\n")(emuMux(emuPart)(s))
			}, bad, "/recipes/0/ssif/address", ""},
		)
		t.Run("one address on two channels and behind a mux of another bus is taken", func(t *testing.T) {
			doc := emuMux(emuPart, edit("channel: 0", "channel: 7"),
				edit("bus: aspeed.i2c.bus.4, mux", "bus: aspeed.i2c.bus.5, mux"))(emuRich)
			r, ok := load(t, emuTree(map[string]string{emuBMC: doc}), b1).Emulation["bmc"].For("STD-1.0.1")
			if !ok || r.I2C[3].Mux == nil || r.I2C[3].Mux.Address != 0x70 || *r.I2C[4].Mux.Channel != 7 ||
				r.I2C[5].Bus != "aspeed.i2c.bus.5" {
				t.Errorf("parts = %+v", r.I2C)
			}
		})
		t.Run("every kind may sit behind a mux", func(t *testing.T) {
			doc := emuMux("      - {bus: aspeed.i2c.bus.4, mux: {address: 0x77, channel: 3}, address: 0x2c, kind: sensor, " +
				"signal: gpu1.temp}\n")(emuRich)
			load(t, emuTree(map[string]string{emuBMC: doc}), b1)
		})
	})
	t.Run("T-EMUC-116", func(t *testing.T) {
		refused(t,
			part("a chip out of form", edit("mp5990", "LM25066"), bad, at+"/chip"),
			part("no chip", edit("chip: mp5990, ", ""), bad, at+"/chip"),
			part("no of", edit("of: gpu1,", ""), bad, at+"/of"),
			part("an unknown of", edit("of: gpu1", "of: gpu9"), ref, at+"/of"),
			part("an of with no power", edit("of: gpu1", "of: psu1"), ref, at+"/of"),
			part("a reading out of form", edit("vin: gpu1.temp", "vin: gpu1.temp, \"i/in\": gpu1.temp"), bad, at+"/signals"),
			part("no signals", edit(",\n         signals: {vin: gpu1.temp, vout: gpu1.temp, iout: gpu1.temp, pin: gpu1.temp, "+
				"temp: gpu1.temp}", ""), bad, at+"/signals"),
			part("an unknown signal", edit("vin: gpu1.temp", "vin: gpu1.nope"), ref, at+"/signals/vin"),
			part("a key of another kind", edit("of: gpu1,", "of: gpu1, size: 256,"), bad, at+"/size"),
			part("a shunt below nothing", edit("chip: mp5990", "chip: ltc4287, shunt: -1"), bad, at+"/shunt"),
			part("a shunt past the bound", edit("chip: mp5990", "chip: ltc4287, shunt: 10001"), bad, at+"/shunt"),
			emuRow{"signals on a sensor", emuSub("signal: gpu1.temp}", "signal: gpu1.temp, signals: {vin: gpu1.temp}}"), bad,
				"/recipes/0/i2c/0/signals", ""},
			emuRow{"an of on a sensor", emuSub("signal: gpu1.temp}", "signal: gpu1.temp, of: gpu1}"), bad,
				"/recipes/0/i2c/0/of", ""},
		)
		for name, chip := range map[string]string{"mp5990": "chip: mp5990", "xdp710": "chip: xdp710",
			"ltc4287": "chip: ltc4287, shunt: 100"} {
			t.Run("a full entry of "+name+" is taken", func(t *testing.T) {
				p := load(t, emuTree(map[string]string{emuBMC: emuMux(edit("chip: mp5990", chip))(emuRich)}), b1)
				r, _ := p.Emulation["bmc"].For("STD-1.0.1")
				x := r.I2C[3]
				if x.Kind != platform.PartPMBus || x.Chip != name || x.Of != "gpu1" || x.Signals["pin"] != "gpu1.temp" ||
					name == "ltc4287" && x.Shunt != 100 {
					t.Errorf("part = %+v", x)
				}
			})
		}
	})
}
