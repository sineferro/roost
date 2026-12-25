// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/fault"
)

// States is the platform's register of the named states its captures show.
type States struct {
	Header  `yaml:",inline"`
	Entries map[string]State `yaml:"entries"`
}

// State is one named state: a part of the hardware degraded, or a configuration, that a capture shows.
type State struct {
	What string `yaml:"what"`
}

func checkStates(s *States) error {
	return refusedBy("states.yaml", cmp.Or(refuse(len(s.Entries) > maxStates, "/entries", "more states than a tree declares, 64"),
		fault.Values("entries", s.Entries, func(id string, _ State) error {
			return refuse(!capdir.ValidState(id), "", "a state that is no id of words joined by hyphens")
		})))
}
