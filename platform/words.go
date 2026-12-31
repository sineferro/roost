// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"regexp"

	"github.com/sineferro/roost/platform/statekey"
)

var (
	// fromWords are the words that say where a value or a stated difference came from.
	fromWords = []string{"capture", "emulated", "manual", "provisional"}
	// numberFrom are the words that say where the numbers of a rule came from.
	numberFrom = []string{Captured, "data-sheet", "published", Invented}
	// Decimal is decimal text, a measured value as the machine holds one.
	Decimal = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?([eE][-+]?[0-9]+)?$`)
)

// Invented is said of a number that somebody chose.
const Invented = "invented"

// IsName says whether s is a plain name, as a machine key's owner and words are.
func IsName(s string) bool { return statekey.IsName(s) }
