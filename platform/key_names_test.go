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

// A guard reads a quantity that the hardware has: a signal, the number of a limit or what a part is known by.
func TestGuardedQuantities(t *testing.T) {
	for key, held := range map[string]bool{"q:gpu1.temp0": true, "q:gpu1.temp0.upper-fatal": true, "q:gpu1.serial": true,
		"q:gpu1.tmep0": false, "q:gpu1.temp0.upper-caution": false, "q:fan9.serial": false} {
		hw := strings.Replace(limitsWith(hotRule, ""), `"mirror(node.power) == main"`, `"mirror(`+key+`) == 5"`, 1)
		_, err := platform.Load(tree(map[string]string{"hardware.yaml": hw}), b1)
		if (err == nil) != held || err != nil && !errors.Is(err, platform.ErrReference) {
			t.Errorf("a guard on %s: %v, want it held: %v", key, err, held)
		}
	}
}

func TestInventoryDoubts(t *testing.T) {
	ipmi := `ipmi: {fru: [{id: 0, chassis: {serialNumber: {source: "q:gpu1.serial"}, custom: [{source: hots.power}]},
  board: {serialNumber: {source: "/redfish/v1/Chassis/1#/SerialNumber"}}, product: {serialNumber: {source: "q:gpu9.serial"}}}]}
`
	p := load(t, tree(alarmSet(hotRule, "", "{}", `{at: "/redfish/v1/X#/A", source: "q:gpu1.temp0.upper-fatal"}`, ipmi)), b1)
	var got []string
	for _, d := range p.Doubts(profile.Table{}) {
		if strings.HasSuffix(d, "names nothing that the hardware has") {
			got = append(got, strings.TrimPrefix(d, bmcSet+": "))
		}
	}
	if want := []string{"/ipmi/fru/0/chassis/custom/0/source: names nothing that the hardware has",
		"/ipmi/fru/0/product/serialNumber/source: names nothing that the hardware has"}; !slices.Equal(got, want) {
		t.Errorf("the notices are %q, want %q", got, want)
	}
}
