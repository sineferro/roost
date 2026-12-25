// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"testing"

	"github.com/sineferro/roost/platform"
)

// emuHeld is the rich file's second flash made a part's own, changed by with.
func emuHeld(with ...func(string) string) func(string) string {
	held := "{as: flash, index: 2, size: 1MiB, holds: {component: bios, firmware: fw, format: ffs}}"
	for _, f := range with {
		held = f(held)
	}
	return emuSub("{as: flash, index: 2, size: 1MiB}", held)
}

func TestEmulationHolds(t *testing.T) {
	t.Run("T-EMUC-106", func(t *testing.T) {
		p := load(t, emuTree(map[string]string{emuBMC: emuHeld()(emuRich)}), b1)
		r, _ := p.Emulation["bmc"].For("STD-1.0.1")
		if h := r.Storage[1].Holds; h == nil || *h != (platform.RecipeHolds{Component: "bios", Firmware: "fw",
			Format: "ffs"}) {
			t.Fatalf("Holds = %+v", h)
		}
		twice := "{as: flash, index: 3, size: 1MiB, holds: {component: bios, firmware: fw, format: ffs}}\n      - " +
			"{as: emmc, size: 16MiB"
		for _, row := range []emuRow{
			{name: "on the boot flash", mutate: emuSub("size: 64MiB, pieces: [{at: 1MiB, length: 1MiB}, {at: 0, length: 64KiB}]}",
				"size: 64MiB, holds: {component: bios, firmware: fw, format: ffs}}"), is: platform.ErrMalformed,
				at: "/recipes/0/storage/0/holds"},
			{name: "on an eMMC", mutate: emuSub("{as: emmc, size: 16MiB, pieces: [{at: 0, from: 64KiB}]}",
				"{as: emmc, size: 16MiB, holds: {component: bios, firmware: fw, format: ffs}}"), is: platform.ErrMalformed,
				at: "/recipes/0/storage/2/holds"},
			{name: "a part the hardware lacks", mutate: emuHeld(emuSub("component: bios", "component: nic9")),
				is: platform.ErrReference, at: "/recipes/0/storage/1/holds/component"},
			{name: "a part the controller does not flash", mutate: emuHeld(emuSub("component: bios", "component: gpu1")),
				is: platform.ErrReference, at: "/recipes/0/storage/1/holds/component"},
			{name: "firmware the part lacks", mutate: emuHeld(emuSub("firmware: fw", "firmware: secret")),
				is: platform.ErrReference, at: "/recipes/0/storage/1/holds/firmware", leak: "secret"},
			{name: "a format out of form", mutate: emuHeld(emuSub("format: ffs", "format: \"f fs\"")), is: platform.ErrMalformed,
				at: "/recipes/0/storage/1/holds/format", leak: "squash"},
			{name: "a slot held twice", mutate: func(s string) string {
				return emuSub("{as: emmc, size: 16MiB", twice)(emuHeld()(s))
			}, is: platform.ErrMalformed, at: "/recipes/0/storage/2/holds"},
			{name: "with pieces", mutate: emuHeld(emuSub("size: 1MiB,", "size: 1MiB, pieces: [{at: 0}],")),
				is: platform.ErrMalformed, at: "/recipes/0/storage/1/pieces"},
			{name: "no index", mutate: emuHeld(emuSub("index: 2, ", "")), is: platform.ErrMalformed,
				at: "/recipes/0/storage/1/index"},
		} {
			t.Run(row.name, func(t *testing.T) { emuRefused(t, row, "") })
		}
	})
}
