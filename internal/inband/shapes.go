// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"slices"
	"strings"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/scan"
)

// form is what a shape is.
type form int

const (
	_         form = iota
	formMAC        // 48 bits
	formID64       // 64 bits: an EUI-64, a GUID, a WWN or a device's serial number
	formUUID       // 128 bits
	formPort       // the 160 bits of an InfiniBand port: flags and queue pair, the subnet's prefix, a GUID
	formIP         // an address of version 4 or 6
	formOther      // of an identifier's kind, but of none of these forms: redacted
)

// shape is an identifier found by its form alone. Its digits are those of a number in hexadecimal, in lower case.
type shape struct {
	at, end int
	form    form
	digits  string
}

// layout is a way to write a number: groups of so many digits, with one and the same separator between them.
type layout struct {
	name   string
	form   form
	groups []int
	seps   string
}

// grouped says whether a shape in v is written as a number of its form alone is, and not bare or in two halves, as a part's or
// a serial number may be too.
func (s shape) grouped(v string) bool {
	return s.end-s.at > len(s.digits)+1 || s.at > 0 && v[s.at-1] == 'x'
}

func groups(n, width int) []int { return slices.Repeat([]int{width}, n) }

// layouts are the ways to write a number in groups. At a group the first that fits is taken, so a longer one stands before
// what it begins with.
var layouts = []layout{
	{"port of pairs", formPort, groups(20, 2), ":-"},
	{"uuid of pairs", formUUID, groups(16, 2), ":-"},
	{"id of pairs", formID64, groups(8, 2), ":-"},
	{"mac of pairs", formMAC, groups(6, 2), ":-_."},
	{"uuid", formUUID, []int{8, 4, 4, 4, 12}, "-_"},
	{"id of fours", formID64, groups(4, 4), ":-"},
	{"mac of fours", formMAC, groups(3, 4), ".-:"},
	{"id of halves", formID64, groups(2, 8), "-:"},
	{"mac of halves", formMAC, groups(2, 6), "-:"},
}

// bare are the numbers written as one group, by their digits. Any other of minBare digits or more is formOther.
var bare = map[int]form{12: formMAC, 16: formID64, 32: formUUID, 40: formPort}

const (
	minBare  = 12
	minPairs = 6 // a longer run of pairs that is no layout, as a hex dump, is formOther
)

// shapesIn finds the identifiers in s that their form tells, whatever letters and digits stand beside them, in order and
// apart.
func shapesIn(s string) []shape {
	var out []shape
	for i := 0; i < len(s); {
		if !isHex(s[i]) {
			i++
			continue
		}
		out, i = numbers(out, s, i)
	}
	for _, a := range addressesIn(s) {
		out = slices.DeleteFunc(out, func(o shape) bool { return a.at <= o.at && o.end <= a.end })
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b shape) int { return a.at - b.at })
	// What is redacted takes the rest of its run with it, which alone would look like another number, and two that
	// overlap are redacted as one.
	kept := out[:0]
	for _, o := range out {
		if n := len(kept); n > 0 && o.at < kept[n-1].end {
			kept[n-1] = shape{kept[n-1].at, max(kept[n-1].end, o.end), formOther, ""}
			continue
		}
		for o.form == formOther && o.end < len(s) && (isHex(s[o.end]) || s[o.end] == ':') {
			o.end++
		}
		kept = append(kept, o)
	}
	return kept
}

// numbers appends the shapes of the run of groups that begins at i of s, and gives where the run ends.
func numbers(out []shape, s string, i int) ([]shape, int) {
	var at, end []int
	for {
		j := i
		for j < len(s) && isHex(s[j]) {
			j++
		}
		at, end, i = append(at, i), append(end, j), j
		if j+1 >= len(s) || strings.IndexByte(":-_. ", s[j]) < 0 || !isHex(s[j+1]) {
			break
		}
		i = j + 1
	}
	add := func(from, to int, f form) bool {
		digits := identity.Hex(s[from:to])
		if strings.Trim(digits, "0") != "" && strings.Trim(digits, "f") != "" {
			out = append(out, shape{from, to, f, digits})
			return true
		}
		return false
	}
	for k := 0; k < len(at); {
		if from, to, f, n := groupsAt(s, at[k:], end[k:]); n > 0 {
			k += n
			if !add(from, to, f) || f == formOther {
				k-- // its last group may be the first of a number that is one
			}
			continue
		}
		if n := end[k] - at[k]; n >= minBare {
			f, ok := bare[n]
			if !ok {
				f = formOther
			}
			add(at[k], end[k], f)
		}
		k++
	}
	return out, i
}

// groupsAt is the shape that begins at the first of the groups, and how many of them it takes, or none. The first group and
// the last may be longer than theirs, as a word may end or begin in letters that are digits too, but for groups
// of four and halves.
func groupsAt(s string, at, end []int) (from, to int, f form, n int) {
	if len(at) < 2 {
		return 0, 0, 0, 0
	}
	fits := func(widths []int, sep byte) bool {
		if len(at) < len(widths) {
			return false
		}
		for g, w := range widths {
			size, outer := end[g]-at[g], g == 0 || g == len(widths)-1
			if size != w && (!outer || size < w || widths[0] == 4 || len(widths) == 2) || g > 0 && s[at[g]-1] != sep {
				return false
			}
		}
		return true
	}
	sep := s[end[0]]
	pairs := 0
	for pairs < len(at) && (pairs == 0 || s[at[pairs]-1] == sep) && end[pairs]-at[pairs] >= 2 {
		pairs++
		if pairs > 1 && end[pairs-1]-at[pairs-1] != 2 {
			break
		}
	}
	span := func(widths []int) (int, int) {
		last := len(widths) - 1
		return end[0] - widths[0], at[last] + widths[last]
	}
	for _, l := range layouts {
		if strings.IndexByte(l.seps, sep) < 0 || !fits(l.groups, sep) {
			continue
		}
		if l.groups[0] == 2 && len(l.groups) != pairs {
			break
		}
		if n := len(l.groups); l.groups[0] == 4 && n < len(at) && s[at[n]-1] == sep && (sep == ':' || end[n]-at[n] >= 4) {
			continue
		}
		from, to = span(l.groups)
		if (len(l.groups) == 2 || sep == ':' && l.form == formMAC && l.groups[0] == 4) && !apart(s, from, to) {
			continue
		}
		if l.form == formMAC && l.groups[0] == 4 && strings.Trim(s[from:to], "0123456789.-") == "" {
			return from, to, formOther, len(l.groups) // a serial number as likely, of which a MAC address keeps the first half
		}
		last := len(l.groups) - 1
		if from > at[0] && end[0]-at[0] >= minBare || end[last] > to && end[last]-at[last] >= minBare {
			return at[0], end[last], formOther, len(l.groups) // a number of its own is joined to another
		}
		return from, to, l.form, len(l.groups)
	}
	// More groups than any other thing has with colons are of an address, or of what one was made part of.
	if fields := colonGroups(s, at); fields > 4 {
		return at[0], end[fields-1], formOther, fields
	}
	fours := 0
	for fours < len(at) && (fours == 0 || s[at[fours]-1] == sep) && end[fours]-at[fours] >= 4 {
		fours++
		if fours > 1 && end[fours-1]-at[fours-1] > 4 {
			break
		}
	}
	if fours > 3 || fours == 3 && sep != ':' {
		return at[0], end[fours-1], formOther, fours
	}
	if pairs >= minPairs {
		return at[0], end[pairs-1], formOther, pairs
	}
	return 0, 0, 0, 0
}

// apart says whether what is written in halves, or as three groups with colons, can be a number of a card's: it has digits and
// letters, touches nothing that would make it part of another name, as a HID device's is, and is no serial number's pseudonym.
func apart(s string, from, to int) bool {
	const digits = "0123456789"
	n := s[from:to]
	if !strings.ContainsAny(n, digits) || strings.Trim(n, digits+"-:") == "" || strings.HasSuffix(s[:from], markedSerial) {
		return false
	}
	if from > 0 && (alnum(s[from-1]) && s[from-1] != 'x' || s[from-1] == ':') {
		return false
	}
	return to == len(s) || !alnum(s[to]) && (s[to] != '.' && s[to] != ':' || to+1 == len(s) || !isHex(s[to+1]))
}

// colonGroups is how many of the groups that begin at the places at are joined by colons.
func colonGroups(s string, at []int) int {
	n := 1
	for n < len(at) && s[at[n]-1] == ':' {
		n++
	}
	return n
}

// addressesIn finds what package scan does and numbers does not: IP addresses, e-mail addresses, secrets and long runs of
// base64. A text of which none can be is not scanned.
func addressesIn(s string) []shape {
	if strings.Count(s, ".") < 3 && strings.Count(s, ":") < 2 && len(s) < 40 && !strings.ContainsAny(s, "@$") {
		return nil
	}
	var out []shape
	for _, m := range scan.Raw(s, false) {
		sh := shape{m.At, m.At + len(m.Text), formOther, ""}
		switch m.Matcher {
		case scan.MAC, scan.UUID, scan.Hex:
			continue
		case scan.IPv4, scan.IPv6:
			sh.form = formIP
		}
		if n := len(out); n > 0 && sh.at < out[n-1].end {
			out[n-1].end = max(out[n-1].end, sh.end)
			out[n-1].form = formOther
			continue
		}
		out = append(out, sh)
	}
	return out
}

// whole is the one shape that all of s is.
func whole(s string) (shape, bool) {
	if all := shapesIn(s); len(all) == 1 && all[0].at == 0 && all[0].end == len(s) && all[0].form != formOther {
		return all[0], true
	}
	return shape{}, false
}

// The bytes that stand between the two halves of a MAC address in a number of 64 bits made of it: those of an EUI-64, those
// of a device's serial number, and those of a GUID of an InfiniBand card.
var fillers = map[string]bool{"fffe": true, "ffff": true, "0300": true}

// macIn is the MAC address that an identifier of 64 bits is made of, and how to write one of another address, when known
// says that the address is one or its form does.
func macIn(id string, known func(mac string) bool) (mac string, write func(mac string) string, ok bool) {
	split := func(m string) string { return m[:6] + id[6:10] + m[6:] }
	flipped := func(m string) string { return split(flip(m)) }
	tail := func(m string) string { return id[:4] + m }
	halves := id[:6] + id[10:]
	filler := fillers[id[6:10]]
	blank := func(m string) bool { return strings.Trim(m, "0") == "" || strings.Trim(m, "f") == "" }
	switch {
	case known(id[4:]):
		return id[4:], tail, true
	case known(halves):
		return halves, split, true
	case known(flip(halves)):
		return flip(halves), flipped, true
	case blank(halves), blank(flip(halves)), blank(id[4:]): // of no card's
	case id[6:10] == "fffe" && flip(halves) < halves: // the bit is set, so it was turned
		return flip(halves), flipped, true
	case filler:
		return halves, split, true
	case id[:4] == "1000": // a WWN of the first format
		return id[4:], tail, true
	}
	return "", nil, false
}

// flip turns the bit of a MAC address that an interface identifier turns.
func flip(mac string) string {
	const digits = "0123456789abcdef"
	return mac[:1] + string(digits[strings.IndexByte(digits, mac[1])^2]) + mac[2:]
}
