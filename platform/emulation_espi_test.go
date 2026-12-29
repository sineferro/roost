// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"fmt"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/platform"
)

// emuESPI is the rich file with the eSPI bus wired, as keys say.
func emuESPI(keys string) func(string) string {
	return emuSub("    kcs: 3\n", "    espi: "+keys+"\n    kcs: 3\n")
}

func TestEmulationESPI(t *testing.T) {
	of := func(t *testing.T, file string) *platform.RecipeESPI {
		t.Helper()
		r, ok := load(t, emuTree(map[string]string{emuBMC: file}), b1).Emulation["bmc"].For("STD-1.0.1")
		if !ok {
			t.Fatal("no recipe for the level")
		}
		return r.ESPI
	}
	t.Run("the bus is wired where the file says so, and only there", func(t *testing.T) {
		if e := of(t, emuRich); e != nil {
			t.Errorf("a file without the key: %+v, want no bus", e)
		}
		if e := of(t, emuESPI("{}")(emuRich)); e == nil || e.Temperature != "" {
			t.Errorf("a bus with nothing more: %+v", e)
		}
		if e := of(t, emuESPI("{temperature: gpu1.temp}")(emuRich)); e == nil || e.Temperature != "gpu1.temp" {
			t.Errorf("a bus with a temperature: %+v", e)
		}
	})
	t.Run("a bus with nothing more is written and reads back", func(t *testing.T) {
		e, err := platform.ParseEmulation([]byte(emuESPI("{}")(emuRich)))
		if err != nil {
			t.Fatal(err)
		}
		out, err := yaml.Marshal(e)
		if err != nil || !strings.Contains(string(out), "espi: {}\n") {
			t.Fatalf("%v\n%s", err, out)
		}
	})
	t.Run("a file alone names a signal that only a tree has", func(t *testing.T) {
		if _, err := platform.ParseEmulation([]byte(emuESPI("{temperature: chipset.temp}")(emuRich))); err != nil {
			t.Error(err)
		}
	})
	const flash = "size: 16MiB, holds: {component: bios, firmware: fw, format: ffs}"
	flashed := func(with ...func(string) string) func(string) string {
		keys := flash
		for _, f := range with {
			keys = f(keys)
		}
		return emuESPI("{flash: {" + keys + "}}")
	}
	t.Run("the chipset's flash is of its size and holds a part's firmware", func(t *testing.T) {
		want := platform.RecipeESPIFlash{Size: 16 << 20,
			Holds: platform.RecipeHolds{Component: "bios", Firmware: "fw", Format: "ffs"}}
		if e := of(t, flashed()(emuRich)); e == nil || e.Flash == nil || *e.Flash != want {
			t.Errorf("the bus is %+v", e)
		}
		if e := of(t, emuESPI("{}")(emuRich)); e == nil || e.Flash != nil {
			t.Errorf("a bus without the key: %+v, want no flash", e)
		}
		if _, err := platform.ParseEmulation([]byte(emuESPI("{flash: {size: 1MiB, holds: {component: rom, firmware: main, " +
			"format: ffs}}}")(emuRich))); err != nil {
			t.Errorf("a file alone that names a part only a tree has: %v", err)
		}
	})
	large := "{as: emmc, size: 16MiB"
	for i := range 3 {
		large = fmt.Sprintf("{as: flash, index: %d, size: 4GiB}\n      - ", 5+i) + large
	}
	for _, row := range []emuRow{
		{"a flash of no size", flashed(emuSub("size: 16MiB, ", "")), platform.ErrMalformed, "/recipes/0/espi/flash/size", ""},
		{"a flash past the bound", flashed(emuSub("16MiB", "4097MiB")), platform.ErrMalformed, "/recipes/0/espi/flash/size", ""},
		{"a flash that holds nothing", emuESPI("{flash: {size: 1MiB}}"), platform.ErrReference,
			"/recipes/0/espi/flash/holds/component", ""},
		{"a flash of a part the hardware lacks", flashed(emuSub("bios", "nic9")), platform.ErrReference,
			"/recipes/0/espi/flash/holds/component", "nic9"},
		{"a flash of a part the controller does not flash", flashed(emuSub("bios", "gpu1")), platform.ErrReference,
			"/recipes/0/espi/flash/holds/component", ""},
		{"a flash of firmware the part lacks", flashed(emuSub("firmware: fw", "firmware: secret")), platform.ErrReference,
			"/recipes/0/espi/flash/holds/firmware", "secret"},
		{"a flash of a format out of form", flashed(emuSub("ffs", "\"f fs\"")), platform.ErrMalformed,
			"/recipes/0/espi/flash/holds/format", ""},
		{"a flash of what a drive holds, whatever the format", func(s string) string {
			return flashed(emuSub("ffs", "other"))(emuHeld()(s))
		}, platform.ErrMalformed, "/recipes/0/espi/flash/holds", ""},
		{"a flash that takes the flashes past their bound together", func(s string) string {
			return flashed(emuSub("16MiB", "4GiB"))(emuSub("{as: emmc, size: 16MiB", large)(s))
		}, platform.ErrMalformed, "/recipes/0/storage", ""},
		{"a signal the hardware does not have", emuESPI("{temperature: gpu1.nope}"), platform.ErrReference,
			"/recipes/0/espi/temperature", "gpu1.nope"},
		{"a key it has not", emuESPI("{speed: 66}"), platform.ErrMalformed, "/recipes/0/espi/speed", "speed"},
		{"the emulator's device for the bus among the devices", emuSub("driver: tmp105", "driver: espi-extern"),
			platform.ErrMalformed, "/recipes/0/devices/0/driver", ""},
	} {
		t.Run(row.name+" is refused", func(t *testing.T) { emuRefused(t, row, "") })
	}
}
