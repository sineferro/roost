// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"errors"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/statekey"
)

// Choice is a setting of a part that takes one of a closed list of values, such as the mode a card starts in. One that is set
// is staged, and becomes the active one at the last of the resets that realise it.
type Choice struct {
	// Values are the values it takes, the first the one it starts at. A guard can name one that is of letters, digits, `_`, `.`
	// and `-` alone.
	Values []string `yaml:"values"`
	// RealisedBy are the resets that make a staged value active, in order.
	RealisedBy ResetSteps `yaml:"realisedBy"`
}

// ResetSteps are reset classes that are gone through in order, one a reset. A file writes a single one as its word alone, and
// not as a list.
type ResetSteps []string

var errResetSteps = errors.New("resets that are no class and no list of 2 to 4 of them")

// UnmarshalYAML reads one class, or a list of several.
func (r *ResetSteps) UnmarshalYAML(n *yaml.Node) error {
	if !oneOrSeveral(n, (*[]string)(r)) {
		return errResetSteps
	}
	return nil
}

// oneOrSeveral reads one text, or a list of any number but one, and says whether n is either.
func oneOrSeveral(n *yaml.Node, into *[]string) bool {
	var one string
	if n.Kind == yaml.ScalarNode && n.Decode(&one) == nil {
		*into = []string{one}
		return true
	}
	return n.Decode(into) == nil && len(*into) != 1
}

const none = "none"

// maxResetSteps is the most resets that a choice waits for.
const maxResetSteps = 4

// Holds says whether the choice may have a value in slot: one that no reset need realise is never staged, and one that a
// single reset realises counts none.
func (c Choice) Holds(slot string) bool {
	switch slot {
	case statekey.Active:
		return true
	case statekey.Pending:
		return !slices.Contains(c.RealisedBy, none)
	case statekey.Passed:
		return len(c.RealisedBy) > 1
	}
	return false
}

// states are the texts that k may hold, those of the values of a choice among them, and nil where it holds any text.
func (h *Hardware) states(k statekey.Key) []string {
	p := k.Parts()
	ch, chosen := h.Components[p.Owner].Choices[p.Name]
	if chosen && p.Class == statekey.SlotKey && p.Slot != statekey.Passed {
		return ch.Values
	}
	return statekey.States(k)
}

func (c Choice) check() error {
	return cmp.Or(refuse(len(c.Values) < 2 || len(c.Values) > maxCapEntries, "/values", "fewer than 2 values, or more than 64"),
		texts("values", c.Values), once("values", c.Values),
		refuse(len(c.RealisedBy) == 0 || len(c.RealisedBy) > maxResetSteps, "/realisedBy", "no reset, or more than 4"),
		fault.Each("realisedBy", c.RealisedBy, func(class string) error {
			return cmp.Or(word("", class, ResetClasses), refuse(class == none && len(c.RealisedBy) > 1, "",
				"none, beside other resets"))
		}))
}

// checkChoices holds the choices of c to names that no other key of the machine is spelled with, and to their forms.
func (c Component) checkChoices() error {
	return cmp.Or(refuse(len(c.Choices) > maxCapEntries, "/choices", "more than 64 entries"),
		fault.Values("choices", c.Choices, func(name string, ch Choice) error {
			return cmp.Or(refuse(!IsName(name), "", "a name that is not a plain name"),
				refuse(slices.Contains(c.Firmware, name), "", "a choice named as a firmware kind of the part"),
				refuse(slices.Contains(statekey.ClassWords, name), "", "a choice named as a word of the machine's own keys"),
				ch.check())
		}))
}
