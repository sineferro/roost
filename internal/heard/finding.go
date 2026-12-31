// SPDX-License-Identifier: BSD-3-Clause

package heard

import (
	"cmp"
	"fmt"
)

// Class is how what a BMC said compares to what it is held to.
type Class string

const (
	Alike     Class = "alike"     // both say it, in the same words
	Otherwise Class = "otherwise" // both say something at that step and place, and not the same
	Unheard   Class = "unheard"   // the BMC did not say what it is held to
	Unstated  Class = "unstated"  // the BMC said what the other does not
	Unheld    Class = "unheld"    // the two cannot be compared there
	Nothing   Class = "nothing"   // nothing followed the trouble, and the other says nothing either
)

// Finding is one comparison of a trouble.
type Finding struct {
	Class Class `json:"class"`
	// Step is 0 for what is of no step.
	Step int `json:"step,omitempty"`
	// At is the place, of a log its collection of entries.
	At string `json:"at,omitempty"`
	// Why says in fixed words why something is unheld.
	Why string `json:"why,omitempty"`
}

// differs says whether f tells of a difference.
func (f Finding) differs() bool {
	return f.Class == Otherwise || f.Class == Unheard || f.Class == Unstated
}

func (f Finding) text(shown func(place string) string) string {
	step := "-"
	if f.Step > 0 {
		step = fmt.Sprint(f.Step)
	}
	if f.At == "" {
		return fmt.Sprintf("%s %s %s", f.Class, step, cmp.Or(f.Why, "-"))
	}
	return fmt.Sprintf("%s %s %s", f.Class, step, shown(f.At))
}

// Differences counts what r and what it is held to say differently, in the troubles that both have.
func (r Result) Differences() int {
	n := 0
	for _, t := range r.Troubles {
		for _, f := range t.Held {
			if f.differs() {
				n++
			}
		}
	}
	return n
}
