// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/platform/statekey"
)

const normalRange = "SensorReadingNormalRange"

// standIn is DMTF's message for a at c, in the log of s of the name: none where another limit's has the last word.
func (s *Teller) standIn(a Alarm, log string, c LogChange) (LogEntry, error) {
	if of := measures[s.h.Signals[c.Key.Owner()].Kind]; a.OfLimit() && of.units != nil {
		return s.standInForLimit(log, of.units[0], c), nil
	}
	owner := a.Worsens(c.Key)
	if owner == "" {
		return LogEntry{}, refuse(true, "",
			"no entry, of an alarm that no message of DMTF tells of: they tell of the limits of a "+
				"signal whose kind has a unit, and of a health")
	}
	is := a.Health.Is
	if c.Gone {
		is = statekey.HealthOK
	}
	source := statekey.Region(owner, statekey.HealthRegion)
	word := statekey.Rendered(source, is)
	m, ok := dmtf.ResourceEvent("ResourceStatusChanged" + word)
	if !ok {
		return LogEntry{}, fmt.Errorf("no message of DMTF for the health %s", is)
	}
	return s.standInEntry(m, source.String(), owner, word), nil
}

func (s *Teller) standInForLimit(log, unit string, c LogChange) LogEntry {
	id, limit := c.Key.Owner(), c.Key.Name()
	rule, _ := s.h.LimitsOf(id)
	stated := rule.Stated()
	i := slices.IndexFunc(stated, func(l StatedLimit) bool { return l.Limit == limit })
	past, mildest := "Below", i == len(stated)-1 || isUpper(stated[i+1].Limit)
	if isUpper(limit) {
		past, mildest = "Above", i == 0 || !isUpper(stated[i-1].Limit)
	}
	if c.Gone {
		if past = map[string]string{"Below": "Above", "Above": "Below"}[past]; c.Clear && !mildest {
			return LogEntry{}
		}
	}
	side, rank, _ := strings.Cut(limit, "-")
	m, _ := dmtf.SensorEvent("Reading" + past + title(side) + title(rank) + "Threshold")
	args := []string{id, c.Text, unit, c.Limit}
	if c.Gone && mildest {
		m, _ = dmtf.SensorEvent(normalRange)
		args = args[:3]
	}
	e := s.standInEntry(m, quantityPrefix+id, args...)
	if s.IPMI != nil && s.IPMI.SEL != nil && s.IPMI.SEL.Log == log {
		if e.Event = s.crossing(c, ""); e.Event != nil {
			e.EntryType = "SEL"
		}
	}
	return e
}

// standInEntry is an entry of m, of the resource that shows source.
func (s *Teller) standInEntry(m dmtf.Event, source string, args ...string) LogEntry {
	return LogEntry{EntryType: logEntryTypes[0], Severity: m.Severity, Message: m.Fill(args...), MessageID: m.ID,
		MessageArgs: args, Origin: s.shows(source)}
}

func title(word string) string { return strings.ToUpper(word[:1]) + word[1:] }

// StandIns is a line for each alarm of h that a message of DMTF stands in for in a log of s, as a report lists what no capture
// supplied.
func (h *Hardware) StandIns(s *ControllerSet) []profile.Sourced {
	var out []profile.Sourced
	t := h.Teller(s)
	for _, name := range slices.Sorted(maps.Keys(h.Alarms)) {
		a := h.Alarms[name]
		i := slices.IndexFunc(a.Log, func(l AlarmLog) bool { _, has := s.log(l.In); return has && l.StandsIn() })
		if i < 0 {
			continue
		}
		e, err := t.standIn(a, a.Log[i].In, LogChange{Key: h.Causes(a)[0]})
		if err == nil {
			out = append(out, profile.Sourced{Name: "alarm " + name,
				Value: e.MessageID[:max(strings.LastIndexByte(e.MessageID, '.'), 0)], From: profile.Provisional})
		}
	}
	return out
}
