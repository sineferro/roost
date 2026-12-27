// SPDX-License-Identifier: BSD-3-Clause

package quantity

import "github.com/sineferro/roost/platform/profile"

// Form is how a row writes its value, in the words a stated row's form and a binding file hold. It is
// profile.Number as those files spell it, with BySurface for the number form the profile gives the row's surface.
type Form string

const (
	BySurface  Form = "surface"     // by the number form the family profile gives the row's surface
	AsCaptured Form = "as-captured" // keeping the captured literal's JSON type and count of decimals
	Shortest   Form = "shortest"    // in the fewest digits, an integral value as an integer
	IntString  Form = "int-string"  // as a string of an integer
)

// Transform is what a stated row does to its source's value before writing it.
type Transform string

// Floor takes the greatest integer not above the value.
const Floor Transform = "floor"

// Row binds one place of a captured body to the machine value of a quantity.
type Row struct {
	Path, Pointer string
	Controller    string // the controller that answers the place's body
	Rule          Placement
	Source        Source          // the machine key of the value shown, or the component whose presence it shows
	Surface       profile.Surface // the place's surface; none for a stated row
	Form          Form
	Transform     Transform
	At, Held      string // a report entry's captured Timestamp and value, and empty elsewhere
	Kind          Kind   // what its quantity is; a stated row bound where no quantity is, as its literal reads
	Apart         bool   // the place was captured reading another value than its quantity's first place
}

// Place is the row's place, path#pointer.
func (r Row) Place() string { return r.Path + "#" + r.Pointer }
