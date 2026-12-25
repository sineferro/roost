// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"cmp"

	"github.com/sineferro/roost/internal/fault"
)

// Divergences is the platform's register of stated differences from the hardware.
type Divergences struct {
	Header  `yaml:",inline"`
	Entries map[string]Divergence `yaml:"entries"`
}

// Divergence is one stated difference.
type Divergence struct {
	Path string `yaml:"path"`
	What string `yaml:"what"`
	From string `yaml:"from"`
}

func checkDivergences(d *Divergences) error {
	return refusedBy("divergences.yaml", fault.Values("entries", d.Entries, func(id string, e Divergence) error {
		return cmp.Or(refuse(!IsName(id), "", "a difference whose id is no name"), word("/from", e.From, fromWords))
	}))
}
