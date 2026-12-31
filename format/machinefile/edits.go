// SPDX-License-Identifier: BSD-3-Clause

package machinefile

import (
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/fault"
)

// pointerForm is a JSON Pointer to something within a body.
var pointerForm = regexp.MustCompile(`^(/([^~/]|~[01])*)+$`)

// editOK refuses the pointer of an edit where it is none, and its value where it is not JSON. An edit of no pointer replaces the
// whole body, so its value is one.
func editOK(pointer string, value *yaml.Node) error {
	v, err := Value(value)
	if err != nil {
		return fault.Under(err, "value")
	}
	if _, ok := v.(Object); pointer == "" && !ok {
		return invalid("/pointer", "none, for a value that is no whole body")
	}
	if pointer != "" && !pointerForm.MatchString(pointer) {
		return invalid("/pointer", "no JSON Pointer")
	}
	return nil
}

// IdleEdits are the host-off edits, by their index, that no variant has a resource for: one that answers with JSON while the
// host is off.
func (m *Machine) IdleEdits() []int {
	if m.HostOff == nil || len(m.HostOff.Edits) == 0 {
		return nil
	}
	lit := map[string][][]string{} // the conditions of what an edit can change, by path
	for i := range m.Resources {
		if r := &m.Resources[i]; r.Text == "" && !slices.Contains(m.HostOff.Dark, r.Style) {
			lit[r.Path] = append(lit[r.Path], r.When)
		}
	}
	var idle []int
	for i := range m.HostOff.Edits {
		e := &m.HostOff.Edits[i]
		if !slices.ContainsFunc(lit[e.Path], func(conds []string) bool { return together(e.When, conds) }) {
			idle = append(idle, i)
		}
	}
	return idle
}
