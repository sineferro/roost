// SPDX-License-Identifier: BSD-3-Clause

package admission

import (
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/answerer"
	"github.com/sineferro/roost/platform/profile"
)

// UsersError is how the bundles of a tree that serve IPMI differ in whose its users are.
type UsersError = platform.UsersError

// SplitUsers says whether the users of the BMC's IPMI are a table of their own: at each bundle of the platform alike, and
// at no bundle of one that serves no IPMI.
func (r *Resolved) SplitUsers() bool {
	if r.pl == nil {
		return false
	}
	// A capture directory may show another image than the capture its set takes its templates from, and so have another
	// profile; a node that serves one stays at its bundle.
	if s := r.pl.Sets[string(answerer.BMC)]; s != nil && s.IPMI != nil {
		return r.sel.Profile.IPMI.Users.V == profile.Split
	}
	return r.users == profile.Split
}
