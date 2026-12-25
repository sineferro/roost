// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/statekey"
)

// HostInstall is how an image that installs a computer goes, whoever sent it: the computer resets, or starts if it is off,
// and holds the boot progress State for For, running nothing. Part is the component that the image is for: one that sets
// none of its firmware installs nothing.
type HostInstall struct {
	Part  string        `yaml:"part"`
	State string        `yaml:"state"`
	For   time.Duration `yaml:"for"`
}

// checkInstall holds an install of the computer c to a part whose firmware a controller that powers it writes, to a state
// that its boot has not, and where one cut short leaves the part unable to boot, to a host that shows so.
func (h *Hardware) checkInstall(c string) error {
	host := h.Hosts[c]
	in := host.Install
	if in == nil {
		return nil
	}
	if !slices.Contains(h.Statechart[c].Regions, statekey.BootProgress) {
		return &fault.Error{Kind: ErrReference, Why: "an install of a computer whose chart has no boot-progress region"}
	}
	firmware := h.Components[in.Part].Firmware
	if len(firmware) == 0 {
		return &fault.Error{Kind: ErrReference, At: "/part", Why: "no part with firmware"}
	}
	if !slices.ContainsFunc(slices.Collect(maps.Values(h.Wiring)), func(w Wiring) bool {
		return w.Power == c && w.flashes(in.Part)
	}) {
		return &fault.Error{Kind: ErrReference, At: "/part", Why: "a part that no controller which powers the computer flashes"}
	}
	lost := slices.ContainsFunc(firmware, func(fw string) bool {
		r, _ := h.FirmwareRule(in.Part, fw)
		return r.Interrupted == Recovery || r.Interrupted == Dark
	})
	taken := in.State == "" || in.State == statekey.BootNone || in.State == host.Complete || in.State == host.NoBoot ||
		statekey.Own(statekey.Region(c, statekey.BootProgress), in.State) != nil ||
		slices.ContainsFunc(host.Post, func(s PostStep) bool { return s.State == in.State })
	return cmp.Or(refuse(lost && host.NoBoot == "", "/part",
		"a part that an install cut short leaves unable to boot, of a host with no noBoot"),
		refuse(taken, "/state", "the state of a boot that has not begun, or one that the computer's boot has"),
		refuse(in.For <= 0 || in.For > MaxApply, "/for", "not over zero and at most an hour"))
}
