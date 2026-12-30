// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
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
		if to-from >= minBytes && (s.tellsBytes(l.asDecimal[from:to]) || s.tellsBytes(l.asHex[from:to])) {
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

// tellsBytes says whether b holds an original, as text or as the bytes of an address or a UUID.
func (s *sweeper) tellsBytes(b []byte) bool {
	return s.spells(string(b)) || s.raw.in(b) || s.raw.quad(b)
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
	for _, r := range s.numberRuns(text.String()) {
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
