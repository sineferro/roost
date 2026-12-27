// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"maps"
	"slices"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/profile"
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
	// ActDCCycleOrSkip is a DC cycle that the controller takes whatever the hardware's guard on it says. Where the guard does not
	// let it by, the controller answers as for one that is done, and nothing happens. Any other refusal of it stays one.
	ActDCCycleOrSkip ResetAct = "dc-cycle-or-skip"
)

// ResetActs lists every ResetAct.
var ResetActs = []ResetAct{ActOn, ActOff, ActShutdown, ActRestart, ActNMI, ActButton, ActHostReset, ActDCCycle,
	ActACCycle, ActDCCycleForced, ActDCCycleOrSkip}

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

// checkSkips holds each act of s that skips a cycle, and each log entry that waits for a reset, to a computer that controller
// powers, and to a guard on its cycle where one is skipped.
func (h *Hardware) checkSkips(controller string, s *ControllerSet) error {
	computer, c := h.Wiring[controller].Power, &s.Capabilities
	_, guarded := h.Statechart[computer].Guards[dcCycle]
	lacks := func(missing bool, at, why string) error {
		if !missing {
			return nil
		}
		return &fault.Error{Kind: ErrReference, At: at, Why: why}
	}
	const unguarded = ", where no guard is on the dc-cycle of a computer that the controller powers"
	act := func(at string, a ResetAct) error {
		return lacks(a == ActDCCycleOrSkip && !guarded, at, "a cycle to skip"+unguarded)
	}
	if c.Reset != nil {
		if err := fault.Values("acts", c.Reset.Acts, func(_ string, a ResetAct) error { return act("", a) }); err != nil {
			return fault.Below(err, "/capabilities/reset")
		}
	}
	if c.MachineActs != nil {
		if err := fault.Each("acts", c.MachineActs.Acts, func(a MachineAct) error { return act("/act", a.Act) }); err != nil {
			return fault.Below(err, "/capabilities/machine-acts")
		}
	}
	if s.IPMI != nil {
		for _, r := range s.IPMI.Control.Rows() {
			if err := act("/ipmi/control/"+r.Name, r.Act); err != nil {
				return err
			}
		}
	}
	if c.EventLog == nil {
		return nil
	}
	return fault.Below(fault.Values("logs", c.EventLog.Logs, func(_ string, m LogModel) error {
		return fault.Values("entries", m.Entries, func(_ string, e LogEntry) error {
			return fault.Each("on", e.On, func(t LogTrigger) error {
				return cmp.Or(lacks(t.Event == LogCycleSkipped && !guarded, "/event", "a skipped cycle"+unguarded),
					lacks((t.Event == hostReset || t.Event == dcCycle) && computer == "", "/event",
						"a reset of a computer that the controller does not power"))
			})
		})
	}), "/capabilities/event-log")
}

// skips says whether an act of s, or an OEM command that its family of serves over IPMI, skips a cycle that a guard does not
// let by.
func (s *ControllerSet) skips(of profile.Profile) bool {
	c := &s.Capabilities
	return c.Reset != nil && slices.Contains(slices.Collect(maps.Values(c.Reset.Acts)), ActDCCycleOrSkip) ||
		c.MachineActs != nil && slices.ContainsFunc(c.MachineActs.Acts,
			func(a MachineAct) bool { return a.Act == ActDCCycleOrSkip }) ||
		s.IPMI != nil && (slices.ContainsFunc(s.IPMI.Control.Rows(),
			func(r ControlRow) bool { return r.Act == ActDCCycleOrSkip }) ||
			slices.ContainsFunc(of.IPMI.OEM.V,
				func(o profile.OEMCommand) bool { return ResetAct(o.Act) == ActDCCycleOrSkip }))
}
