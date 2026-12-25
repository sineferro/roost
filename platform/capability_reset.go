// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"

	"github.com/sineferro/roost/internal/fault"
)

// ResetAct is what a system's reset does to the computer it stands for.
type ResetAct string

// The acts a system's reset can do to the computer it stands for.
const (
	ActOn        ResetAct = "on"
	ActOff       ResetAct = "off"
	ActShutdown  ResetAct = "shutdown"
	ActRestart   ResetAct = "restart"
	ActNMI       ResetAct = "nmi"
	ActButton    ResetAct = "button"
	ActHostReset ResetAct = "host-reset"
	ActDCCycle   ResetAct = "dc-cycle"
	ActACCycle   ResetAct = "ac-cycle"
	// ActDCCycleForced is a DC cycle that no guard of the hardware keeps.
	ActDCCycleForced ResetAct = "dc-cycle-forced"
)

// ResetActs lists every ResetAct.
var ResetActs = []ResetAct{ActOn, ActOff, ActShutdown, ActRestart, ActNMI, ActButton, ActHostReset, ActDCCycle,
	ActACCycle, ActDCCycleForced}

// Reset switches a system's reset on, and gives the act each of its ResetTypes does over the defaults.
type Reset struct {
	Acts map[string]ResetAct `yaml:"acts"`
}

func (r *Reset) check() error {
	return cmp.Or(refuse(len(r.Acts) > maxCapEntries, "/acts", "more than 64 entries"),
		fault.Values("acts", r.Acts, func(n string, a ResetAct) error {
			return cmp.Or(refuse(!value(n), "", noValue), word("", a, ResetActs))
		}))
}
