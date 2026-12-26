// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"regexp"
	"strings"
)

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

// words are the runs of letters and digits of a text. A number in any spelling is of maxWords of them at most.
var words = regexp.MustCompile(`[\pL\pN]+`)

const maxWords = 8

// In is the one number of that many digits that Digits reads and that stands apart in text, as it is written there, and what is
// before and after it, whatever that is: a word, braces, or a number of other digits. All three are empty where text has none, or
// several. A number that a letter or digit touches is none, nor is one that goes on: that its own separator joins to a group of
// hex digits as wide as its groups, as six pairs out of seven.
func In(text string, digits int) (before, number, after string) {
	at := words.FindAllStringIndex(text, -1)
	for i := 0; i < len(at); i++ {
		for n := min(maxWords, len(at)-i); n > 0; n-- {
			from, to := at[i][0], at[i+n-1][1]
			d := Digits(text[from:to])
			if d == "" {
				continue
			}
			if len(d) == digits && (n == 1 || !goesOn(text, at, i, n)) {
				if number != "" {
					return "", "", ""
				}
				before, number, after = text[:from], text[from:to], text[to:]
			}
			i += n - 1
			break
		}
	}
	return before, number, after
}

// goesOn says whether the number of the n words of text from the i-th on is part of a longer run.
func goesOn(text string, at [][]int, i, n int) bool {
	separator := text[at[i][1]:at[i+1][0]]
	joined := func(a, b int) bool {
		if a < 0 || b == len(at) || text[at[a][1]:at[b][0]] != separator {
			return false
		}
		_, one := cutMark(text[at[a][0]:at[a][1]]) // the 0x is no part of a group's width
		other := text[at[b][0]:at[b][1]]
		return len(one) == len(other) && len(Hex(one+other)) == len(one+other)
	}
	return joined(i-1, i) || joined(i+n-1, i+n)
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
