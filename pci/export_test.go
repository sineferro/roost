// SPDX-License-Identifier: BSD-3-Clause

package pci

// SetBounds sets the bounds on a listing, and returns what puts them back.
func SetBounds(bytes, line, functions int) func() {
	b, l, f := maxBytes, maxLine, maxFunctions
	maxBytes, maxLine, maxFunctions = bytes, line, functions
	return func() { maxBytes, maxLine, maxFunctions = b, l, f }
}
