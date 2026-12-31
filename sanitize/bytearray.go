// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"strconv"
	"strings"

	"github.com/sineferro/roost/internal/rules"
)

// byteList is an array of a JSON text whose elements are bytes, or arrays of them, or the lines of a dump.
type byteList struct {
	at               []int // the offsets of the elements that are no arrays
	asHex, asDecimal []byte
	parts            [][2]int // the elements of each array in it
	lines            []int    // the offsets of the elements that are lines
	mixed            bool     // it has an element of another kind, or is an object
	object           bool
}

// byteArrays are the offsets of the elements of each array in the JSON text body that spells an original: one byte an element,
// a number or a string that holds one, also in rows, which are arrays in it, or many, as the lines of a dump. first are those
// of the first element of each.
func (s *sweeper) byteArrays(body []byte) (all, first map[int]bool) {
	take := func(at []int) {
		if all == nil {
			all, first = map[int]bool{}, map[int]bool{}
		}
		first[at[0]] = true
		for _, a := range at {
			all[a] = true
		}
	}
	bytes := func(l *byteList, from, to int) {
		if to-from >= minBytes && (s.by.Holds(l.asDecimal[from:to]) || s.by.Holds(l.asHex[from:to])) {
			take(l.at[from:to])
		}
	}
	var open []byteList
	closed := func() {
		l := open[len(open)-1]
		open = open[:len(open)-1]
		if l.mixed {
			for _, p := range l.parts {
				bytes(&l, p[0], p[1])
			}
			if len(l.lines) > 1 && len(l.at) == 0 {
				s.dumpLines(body, l.lines, take)
			}
		} else if k := len(open) - 1; k >= 0 && !open[k].mixed && len(l.at) > 0 {
			open[k].join(l)
		} else {
			bytes(&l, 0, len(l.at))
			if k >= 0 {
				open[k].mixed = true
			}
		}
	}
	for i := 0; i < len(body); i++ {
		start := i
		switch c := body[i]; {
		case strings.IndexByte(" \t\r\n,:", c) >= 0:
			continue
		case c == '[' || c == '{':
			open = append(open, byteList{mixed: c == '{', object: c == '{'})
			continue
		case c == ']' || c == '}':
			if len(open) > 0 {
				closed()
			}
			continue
		case c == '"':
			i = stringEnd(body, i) - 1
		default:
			for i+1 < len(body) && strings.IndexByte(" \t\r\n,:[]{}\"", body[i+1]) < 0 {
				i++
			}
		}
		if len(open) == 0 {
			continue
		}
		l := &open[len(open)-1]
		if h, d, ok := byteOf(string(body[start:min(i+1, start+maxByte)])); ok && i-start < maxByte && !l.mixed {
			l.at, l.asHex, l.asDecimal = append(l.at, start), append(l.asHex, h), append(l.asDecimal, d)
			continue
		} else if len(l.at) == 0 && !l.object && body[start] == '"' && i > start && dumpLine(body[start+1:i]) {
			l.lines = append(l.lines, start)
		}
		l.mixed = true
	}
	for len(open) > 0 { // of a document that is cut short, the arrays that are whole
		open[len(open)-1].mixed = true
		closed()
	}
	return all, first
}

// maxByte is the most characters of an element that holds one byte.
const maxByte = len(`"0xff"`)

const (
	// minBytes is the fewest bytes, each written as a number, that are read as a text.
	minBytes = 4
	// maxColumn is the most characters of a dump's column of text, with the signs around it.
	maxColumn = 18
)

// join takes the elements of the array in into l, as one of its parts.
func (l *byteList) join(in byteList) {
	from := len(l.at)
	if from == 0 {
		l.at, l.asHex, l.asDecimal = in.at, in.asHex, in.asDecimal
	} else {
		l.at, l.asHex, l.asDecimal = append(l.at, in.at...), append(l.asHex, in.asHex...), append(l.asDecimal, in.asDecimal...)
	}
	l.parts = append(l.parts, [2]int{from, len(l.at)})
}

// dumpLine says whether the string that raw holds may be a line of a dump.
func dumpLine(raw []byte) bool {
	line := strings.TrimLeft(string(raw[:min(len(raw), maxColumn)]), " \t")
	digits, _ := numberAt(line, 0)
	return digits != "" && hexDigits(digits)
}

// dumpLines takes the lines, elements of body at the offsets at, that a run of numbers over more than one of them stands on. The
// sweep finds what one line holds.
func (s *sweeper) dumpLines(body []byte, at []int, take func([]int)) {
	var text strings.Builder
	starts := make([]int, len(at))
	for i, a := range at {
		starts[i] = text.Len()
		text.WriteString(rules.Unquote(body[a:stringEnd(body, a)]))
		text.WriteByte('\n')
	}
	starts = append(starts, text.Len())
	k := 0
	for _, r := range s.by.Bytes(text.String()) {
		for k < len(at) && starts[k+1] <= r[0] {
			k++
		}
		end := k
		for end < len(at) && starts[end] < r[1] {
			end++
		}
		if end > k+1 {
			take(at[k:end])
		}
	}
}

// numberAt is the word of letters and digits that t has at i, without what marks a number as hex, and its end.
func numberAt(t string, i int) (string, int) {
	from := i
	if rest := t[i:]; len(rest) > 2 && (rest[0] == '0' || rest[0] == '\\') && rest[1]|0x20 == 'x' {
		from += 2
	}
	end := from
	for end < len(t) && alnum(t[end]) {
		end++
	}
	return t[from:end], end
}

// stringEnd is the offset after the JSON string that starts at i.
func stringEnd(body []byte, i int) int {
	for i++; i < len(body) && body[i] != '"'; i++ {
		if body[i] == '\\' {
			i++
		}
	}
	return min(i+1, len(body))
}

// byteOf is the byte that an element of an array gives, read as hex and as decimal; a notation that it is not of gives 0. A
// program whose bytes have a sign writes one from 128 on below zero.
func byteOf(raw string) (asHex, asDecimal byte, ok bool) {
	v := strings.Trim(raw, `"`)
	digits, end := numberAt(v, 0)
	n, err := strconv.ParseInt(v, 10, 16)
	if ok = err == nil && n >= -128 && n <= 255; ok {
		asDecimal = byte(n & 0xff)
	}
	if h, err := strconv.ParseUint(digits, 16, 8); err == nil && end == len(v) && len(digits) <= 2 && v != raw {
		return byte(h), asDecimal, true
	}
	return 0, asDecimal, ok
}
