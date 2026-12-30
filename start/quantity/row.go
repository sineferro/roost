// SPDX-License-Identifier: BSD-3-Clause

package quantity

import (
	"github.com/sineferro/roost/platform/binding"
	"github.com/sineferro/roost/platform/profile"
)

// BySurface writes a value by the number form that the family profile gives the row's surface. No stated row says it.
const BySurface binding.Form = "surface"

// Row binds one place of a captured body to the machine value of a quantity.
type Row struct {
	Path, Pointer string
	Controller    string // the controller that answers the place's body
	Rule          Placement
	Source        Source          // the machine key of the value shown, or the component whose presence it shows
	Surface       profile.Surface // the place's surface; none for a stated row
	Form          binding.Form
	Transform     binding.Transform
	At, Held      string // a report entry's captured Timestamp and value, and empty elsewhere
	Kind          Kind   // what its quantity is; a stated row bound where no quantity is, as its literal reads
	Apart         bool   // the place was captured reading another value than its quantity's first place
}

// Place is the row's place, path#pointer.
func (r Row) Place() string { return r.Path + "#" + r.Pointer }
