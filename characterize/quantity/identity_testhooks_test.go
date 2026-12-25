// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package quantity_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize/quantity"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
)

// Nothing is read where no row names a part that the hardware has.
func TestIdentitiesUnread(t *testing.T) {
	rs := identified(nil)
	read := 0
	quantity.OnBodyRead(func() { read++ })
	t.Cleanup(func() { quantity.OnBodyRead(nil) })
	for _, r := range []platform.StatedRow{
		{At: accel + "#/SerialNumber", Source: "q:other.thing"}, {At: accel + "#/SerialNumber", Source: "q:accel9.serial"},
		{At: function + "#/Ethernet/MACAddress", Source: "q:accel1.mac.P1"},
		{At: "/redfish/v1/Systems/1/Processors/{p}#/Status/State", Source: "q:{p}.state"},
	} {
		got := quantity.Identities(rs, func() quantity.Shown { t.Errorf("read for %+v", r); return nil },
			quantity.Aliases(rs, profile.Aliases{}), []platform.StatedRow{r}, func(part string) bool { return part == "accel1" })
		if len(got) != 0 || read != 0 {
			t.Errorf("proposed %v and read %d bodies for %+v", got, read, r)
		}
	}
	named := []platform.StatedRow{{At: "/redfish/v1/Systems/1/Processors/{p}#/SerialNumber", Source: "q:{p}.serial"}}
	got := quantity.Identities(rs, func() quantity.Shown { return quantity.ShownIn(rs) }, quantity.Aliases(rs, profile.Aliases{}),
		named, func(part string) bool { return part == "Accel1" })
	if len(got) != 2 || read != 1 {
		t.Errorf("proposed %v of %d bodies for a row of a pattern, want the part number and the UUID of one", got, read)
	}
	quantity.Identities(rs, func() quantity.Shown { t.Error("read for a part that the hardware lacks"); return nil },
		quantity.Aliases(rs, profile.Aliases{}), named, func(string) bool { return false })
}

// A controller that shows one address everywhere costs work and memory in step with what it answers, not with the square of it.
func TestIdentitiesLinear(t *testing.T) {
	const few, many = 200, 1600
	resourcesOf := map[string]func(n int) map[string]string{
		"functions and interfaces of one address": func(n int) map[string]string {
			changed := map[string]string{}
			for i := range n {
				changed[fmt.Sprintf("%s/NetworkDeviceFunctions/G%d", card, i)] = netFunction(inUse, portGUID)
				changed[fmt.Sprintf("%sQ%d", eth, i)] = typed("EthernetInterface", inUse)
			}
			return changed
		},
		"functions of one address and one interface": func(n int) map[string]string {
			changed := map[string]string{}
			for i := range n {
				changed[fmt.Sprintf("%s/NetworkDeviceFunctions/G%d", card, i)] = netFunction(inUse,
					fmt.Sprintf(`"PortGUID":"02005e03%08x","NodeGUID":"02005e0300002000"`, i+1))
			}
			return changed
		},
		"a port that lists one address": func(n int) map[string]string {
			return map[string]string{adapter: adapterPort(strings.TrimSuffix(strings.Repeat(`"02:00:5e:00:20:01",`, n), ","), "")}
		},
	}
	for name, changed := range resourcesOf {
		t.Run(name, func(t *testing.T) {
			cost := func(n int) (steps int, bytes uint64) {
				rs := identified(changed(n))
				table := quantity.Aliases(rs, profile.Aliases{})
				quantity.OnStep(func() { steps++ })
				defer quantity.OnStep(nil)
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				quantity.Identities(rs, func() quantity.Shown { return quantity.ShownIn(rs) }, table,
					[]platform.StatedRow{{At: card + "#/SerialNumber", Source: "q:nic1.serial"}},
					func(part string) bool { return part == "nic1" })
				runtime.ReadMemStats(&after)
				return steps, after.TotalAlloc - before.TotalAlloc
			}
			steps, bytes := cost(few)
			moreSteps, moreBytes := cost(many)
			if most := 2 * many / few; steps < few || moreSteps > most*steps || moreBytes > uint64(most)*bytes {
				t.Errorf("%d steps and %d bytes for %d, %d and %d for %d; want both in step", steps, bytes, few, moreSteps,
					moreBytes, many)
			}
		})
	}
}
