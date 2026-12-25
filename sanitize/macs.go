// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"regexp"
	"slices"

	"github.com/sineferro/roost/identity"
)

// drawnMAC is the digits of a MAC address's pseudonym.
var drawnMAC = regexp.MustCompile(`^[0-9a-f]{6}5a[0-9a-f]{4}$`)

// macs are the digits of the pseudonyms drawn for the MAC addresses of list, each once and in order; empty for none.
func (p *plan) macs(list []identity.Original) []string {
	out := []string{}
	for i, o := range list {
		if o.Class == identity.MAC && p.drawn[i] != o.Value {
			out = append(out, identity.Hex(p.drawn[i]))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// listedMACs is a report's list of MAC pseudonyms as a scan asks for them; nil for no list.
func listedMACs(list []string) map[string]bool {
	if list == nil {
		return nil
	}
	set := make(map[string]bool, len(list))
	for _, m := range list {
		set[m] = true
	}
	return set
}
