// SPDX-License-Identifier: BSD-3-Clause

package scenariofile

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/sineferro/roost/format/machinefile"
)

// ErrSchedule is a schedule whose bodies the machine's values do not settle, or hold past a body's bound.
var ErrSchedule = errors.New("roost: a scheduled body that the machine's values do not settle")

// The acts of the operator API that a roost's check or a run of a scenario knows by name; any other is only looked up.
const (
	ActLevel        = "level"         // moves the node to another bundle, on a platform tree alone
	ActScheduleAdd  = "schedule-add"  // holds the act of an entry until it is due
	ActClockAdvance = "clock-advance" // advances the node's clock, with the body {"by": duration}
)

// Scheduled is an entry of the schedule as a node takes it: the act and its body with the machine's values in, due After
// the node holds it.
type Scheduled struct {
	After time.Duration
	Act   string
	Body  []byte
}

// ScheduleOf is the entries of the schedule for machine, whose family gives roles, in the order they are written. The
// machine's own parameters stand in for the scenario's.
func (s *Scenario) ScheduleOf(machine string, roles map[string]string) ([]Scheduled, error) {
	values := s.Values(s.withOf(machine), roles)
	var out []Scheduled
	for _, e := range s.Schedule {
		body, settled, err := EncodeBody(e.Body.V, values)
		if err != nil || !settled {
			return nil, ErrSchedule
		}
		out = append(out, Scheduled{After: time.Duration(*e.After), Act: e.Act, Body: body})
	}
	return out, nil
}

// asAdded is the body of the operator's schedule-add that holds e with body, which the check of the roost judges as it
// judges the call the node is loaded with.
func (e ScheduleEntry) asAdded(body []byte) []byte {
	out, _ := json.Marshal(struct {
		After string          `json:"after"`
		Act   string          `json:"act"`
		Body  json.RawMessage `json:"body"`
	}{time.Duration(*e.After).String(), e.Act, body})
	return out
}

// withOf is the scenario's parameters with the machine's own put over them.
func (s *Scenario) withOf(machine string) map[string]Param {
	with := make(map[string]Param, len(s.With))
	maps.Copy(with, s.With)
	maps.Copy(with, s.Machines[machine].With)
	return with
}

// standIn is values with a path for each role it lacks, which a scenario no machine runs has none of: an entry then still
// settles, so that the check judges its act, its wait and its body whole.
func (s *Scenario) standIn(values func(string) ([]byte, bool)) func(string) ([]byte, bool) {
	return func(name string) ([]byte, bool) {
		if raw, ok := values(name); ok || !slices.Contains(s.Roles, name) {
			return raw, ok
		}
		return []byte(`"/redfish/v1"`), true
	}
}

// StepAct is one operator step of a scenario on one machine that runs it: where it is, the act, and its body as the
// machine's values encode it. File and Machine are left to the caller that knows them. Settled is false when the body
// holds a name only the run knows, or when Past says the machine's values alone take it past its bound as encoded, so
// that no run can send it; Body is then nil and Names its top-level member names. Status is the status it expects, 0 for
// the act's success.
type StepAct struct {
	File, Machine string // scenarios/<name>.yaml; the machine's name
	Step          int    // index into steps
	Act           string
	Body          []byte
	Names         []string
	Settled, Past bool
	Status        int
	// Scheduled says the act is the operator's schedule-add of an entry of the scenario's schedule, whose Step is the
	// entry's index there.
	Scheduled bool
}

// EachAct gives f each entry of the schedule, as the schedule-add that loads it, and then each operator step, with the
// values that with and roles give; it stops at the first error f returns.
func (s *Scenario) EachAct(with map[string]Param, roles map[string]string, f func(StepAct) error) error {
	values := s.Values(with, roles)
	for i, e := range s.Schedule {
		// An entry's body settles, its placeholders held to the closed set that the stand-ins fill: it is judged
		// whole, or is past its bound.
		body, settled, err := EncodeBody(e.Body.V, s.standIn(values))
		a := StepAct{Step: i, Act: ActScheduleAdd, Scheduled: true, Settled: settled, Past: err != nil}
		if settled {
			a.Body = e.asAdded(body)
		}
		if err := f(a); err != nil {
			return err
		}
	}
	for i, st := range s.Steps {
		o := st.Operator
		if o == nil {
			continue
		}
		a := StepAct{Step: i, Act: o.Act}
		if o.Expect != nil {
			a.Status = o.Expect.Status
		}
		body, settled, err := EncodeBody(o.Body.V, values)
		a.Past = err != nil
		if a.Settled = settled; settled {
			a.Body = body
		} else {
			for _, m := range o.Body.V.(machinefile.Object) {
				a.Names = append(a.Names, m.Name)
			}
		}
		if err := f(a); err != nil {
			return err
		}
	}
	return nil
}
