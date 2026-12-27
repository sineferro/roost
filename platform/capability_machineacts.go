// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"strings"

	"github.com/sineferro/roost/internal/fault"
)

// MachineActs are the writes a controller takes as machine acts, each in the one form stated.
type MachineActs struct {
	// Acts are the forms, each of one write.
	Acts []MachineAct `yaml:"acts"`
}

// MachineAct is one form, doing Act to the computer of the system Path is at or under, or to Computer. One with neither
// Pointer nor Value is a POST with no body, or one that holds nothing.
type MachineAct struct {
	// Path is an action's target, taken by a POST, or a resource, a write of which is taken by a PATCH.
	Path string `yaml:"path"`
	// Pointer is where the body holds the value that names the act: the action's parameter, or the property written. It and
	// Value are left out together, for a POST that holds nothing.
	Pointer string `yaml:"pointer"`
	// Value is the text the body holds there.
	Value string `yaml:"value"`
	// Act is what the form does, as a reset act. A `dc-cycle-forced` is a `dc-cycle` that no guard of the hardware keeps, where
	// its power constraints may. A `dc-cycle-or-skip` is one that is answered as done where the guard keeps it.
	Act ResetAct `yaml:"act"`
	// Method, where given, is the one method, POST or PATCH, that takes the form, in place of the one its path implies.
	Method string `yaml:"method,omitempty"`
	// Computer, where given, is the computer of the hardware that Act is done to, for a Path that is no system's, such as a
	// chassis: the one whose power the set's controller is wired to.
	Computer string `yaml:"computer,omitempty"`
}

func (m *MachineActs) check() error {
	if n := len(m.Acts); n == 0 || n > maxCapEntries {
		return refuse(true, "/acts", "no act, or more than 64")
	}
	seen := map[[4]string]bool{}
	return fault.Each("acts", m.Acts, func(a MachineAct) error {
		form := [4]string{a.Taken(), a.Path, a.Pointer, a.Value}
		twice := seen[form]
		seen[form] = true
		bare := a.Pointer == "" && a.Value == ""
		return cmp.Or(pathAt("/path", a.Path, true), pointerAt("/pointer", a.Pointer, !bare),
			refuse(strings.Contains(a.Pointer, "@"), "/pointer", "an annotation"),
			refuse(!bare && !value(a.Value), "/value", noValue),
			refuse(bare && a.Taken() != "POST", "/pointer", "left out, of a form that no POST takes"),
			word("/act", a.Act, ResetActs), word("/method", a.Method, []string{"", "POST", "PATCH"}), refuse(twice, "", repeated))
	})
}

// Taken is the method that takes a form: the one it states, else POST for an action and PATCH for a resource.
func (a MachineAct) Taken() string {
	switch {
	case a.Method != "":
		return a.Method
	case strings.Contains(a.Path, "/Actions/"):
		return "POST"
	}
	return "PATCH"
}
