// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"
	"strings"

	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform/statekey"
)

// Choices takes the choices of the parts that the controller flashes where a client writes them.
type Choices struct {
	// Places are where they are written, each of one choice.
	Places []ChoicePlace `yaml:"places"`
}

// ChoicePlace is one place that writes a choice.
type ChoicePlace struct {
	// Choice is the choice written, as `<part>.<choice>`.
	Choice string `yaml:"choice"`
	// At is where it is written, as `<path>#<pointer>`: an action's target and the parameter that a POST of it gives, where
	// the path has `/Actions/` in it, and else a resource and the property that a PATCH of it sets.
	At string `yaml:"at"`
	// Pending, where given, is the place, written alike, that shows the staged value, and the active one while none is staged.
	Pending string `yaml:"pending,omitempty"`
}

func (c *Choices) check() error {
	if n := len(c.Places); n == 0 || n > maxCapEntries {
		return refuse(true, "/places", "no place, or more than 64")
	}
	seen := map[string]bool{}
	return fault.Each("places", c.Places, func(p ChoicePlace) error {
		twice := seen[p.At]
		seen[p.At] = true
		return cmp.Or(placeAt("/at", p.At, true), refuse(twice, "/at", repeated),
			refuse(strings.Contains(p.At, "@"), "/at", "an annotation"), placeAt("/pending", p.Pending, false))
	})
}

// placeAt refuses a place at at that is none, `<path>#<pointer>`, or is left out where it is needed.
func placeAt(at, place string, needed bool) error {
	path, pointer, _ := strings.Cut(place, "#")
	needed = needed || place != ""
	return cmp.Or(pathAt(at, path, needed), pointerAt(at, pointer, needed))
}

// checkChoices requires each place of a controller's choices to be of one that a part it flashes has, and one that shows what
// is staged to be of one that is ever staged.
func (h *Hardware) checkChoices(controller string, c *Choices) error {
	if c == nil {
		return nil
	}
	return fault.Under(fault.Each("places", c.Places, func(p ChoicePlace) error {
		part, name, _ := strings.Cut(p.Choice, ".")
		switch ch, ok := h.Components[part].Choices[name]; {
		case !ok || !h.Wiring[controller].flashes(part):
			return &fault.Error{Kind: ErrReference, At: "/choice", Why: "no choice of a part that the controller flashes"}
		case p.Pending != "" && !ch.Holds(statekey.Pending):
			return &fault.Error{Kind: ErrReference, At: "/pending", Why: "the staged value of a choice that has none"}
		}
		return nil
	}), "capabilities/choices")
}
