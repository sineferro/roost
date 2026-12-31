// SPDX-License-Identifier: BSD-3-Clause

package statekey

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/libhootl/hwid"
)

// Why a text may not be a number of a part.
var (
	ErrNumber = errors.New("the text is not one number of this kind, or is a placeholder")
	ErrGroup  = errors.New("the MAC address, or the one that the GUID is made from, is a group's, which no card has")
	ErrLong   = fmt.Errorf("the text is longer than %d bytes", MaxText)
	// ErrControl is a text that some place of a capture, as a header, could not hold.
	ErrControl = errors.New("the text has a control character")
)

// Digits is how many hex digits a number of the kind has, and 0 for a kind whose numbers are any text, as a serial number is.
func (n NumberKind) Digits() int {
	switch n {
	case UUIDKind:
		return hwid.UUIDDigits
	case NodeGUIDKind, PortGUIDKind:
		return hwid.GUIDDigits
	case MACKind:
		return hwid.MACDigits
	}
	return 0
}

// Fits says why text may not be a number of the kind where was is now. It has to be one number, in any notation, with nothing
// around it but what is around the one in was, and an address no group's. A serial or part number is any text without control
// characters that is not blank.
func (n NumberKind) Fits(was, text string) error {
	if n.Digits() == 0 {
		return printable(text)
	}
	word, _, end := hwid.In(was, n.Digits())
	before, number, after := hwid.In(strings.TrimSuffix(strings.TrimPrefix(text, word), end), n.Digits())
	if number == "" || before+after != "" {
		return ErrNumber
	}
	if a, _ := hwid.Read(number).Address(); a.Group() {
		return ErrGroup
	}
	return nil
}

// Same says whether two texts have one number of the kind, in whatever notation and whatever is around it. Two of any other text,
// as a serial number or where neither has a number, are the same but for the white space around them.
func (n NumberKind) Same(a, b string) bool {
	if size := n.Digits(); size > 0 {
		if digits := hwid.ReadIn(a, size); digits != "" {
			return digits == hwid.ReadIn(b, size)
		}
	}
	return bare(a) == bare(b)
}

// bare is text without the white space around it, which tells no two numbers apart and makes none.
func bare(text string) string { return strings.TrimSpace(text) }

// printable says why no part has text as its serial or part number.
func printable(text string) error {
	switch {
	case len(text) > MaxText:
		return ErrLong
	case !utf8.ValidString(text):
		return ErrNumber
	case strings.ContainsFunc(text, unicode.IsControl):
		return ErrControl
	case bare(text) == "":
		return ErrNumber
	}
	return nil
}
