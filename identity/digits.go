// SPDX-License-Identifier: BSD-3-Clause

package identity

import "strings"

// How many Digits a text has, by which its kind is told.
const (
	MACDigits  = 12
	GUIDDigits = 16
	UUIDDigits = 32
)

// guidForms are those of a GUID of 64 bits, as InfiniBand's are, after its 0x where it has one.
var guidForms = []form{
	{"", []int{16}}, {":", []int{4, 4, 4, 4}}, {"-", []int{4, 4, 4, 4}},
	{":", []int{2, 2, 2, 2, 2, 2, 2, 2}}, {"-", []int{2, 2, 2, 2, 2, 2, 2, 2}},
}

// Digits is the hex digits, in lower case, of the MAC address, the GUID of 64 bits or the UUID that text is in any of its
// spellings and nothing besides. A GUID may have 0x or 0X before it in each of its spellings, the others in none. It is empty for
// any other text, and for a placeholder, whose digits are all the same. A GUID of decimal digits in a row looks as a serial
// number does, so ask only where a GUID may stand.
func Digits(text string) string {
	digits, ok := guidDigits(text)
	for _, forms := range [][]form{macForms, uuidForms} {
		if !ok {
			digits, ok = readForms(text, forms)
		}
	}
	if !ok || strings.Trim(digits, digits[:1]) == "" {
		return ""
	}
	return digits
}

// WriteAs writes digits, which are hex in either case, as like is written: with its 0x, its separators and its case. Like is a
// text that Digits reads, or a placeholder in such a form. WriteAs only counts the hex digits of it: any other text of as many
// gets them in place of its own and keeps the rest. It is empty where the count differs, and where digits are not all hex.
func WriteAs(like, digits string) string {
	_, bare := cutMark(like)
	if digits == "" || Hex(digits) != strings.ToLower(digits) || len(Hex(bare)) != len(digits) {
		return ""
	}
	return writeHex(like, strings.ToLower(digits))
}

// cutMark is the 0x or 0X that v starts with, if any, and the rest.
func cutMark(v string) (mark, rest string) {
	if strings.HasPrefix(v, "0x") || strings.HasPrefix(v, "0X") {
		return v[:2], v[2:]
	}
	return "", v
}

// guidDigits are the digits of a GUID in lower case, a placeholder's too.
func guidDigits(v string) (digits string, ok bool) {
	_, v = cutMark(v)
	return readForms(v, guidForms)
}
