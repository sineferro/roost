// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"encoding/base64"
	"encoding/hex"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/sineferro/roost/identity"
)

const (
	// minBytes is the fewest bytes, each written as a number, that are read as a text.
	minBytes = 4
	// maxColumn is the most characters of a dump's column of text, with the signs around it.
	maxColumn = 18
)

// byteRuns finds the originals that a text spells by the numbers of their bytes.
type byteRuns struct {
	lastIn string // as in secrets
	last   [][2]int
}

// spelledBytes are the runs of t that spell the bytes of an original: in hex, in decimal, or in base64 with line breaks in it.
// Each goes whole, as what is left of one would tell of the rest.
func (s *sweeper) spelledBytes(t string) [][2]int {
	if s.m == nil || s.spelled == nil || len(t) < 2*minBytes {
		return nil
	}
	if t != s.numbered.lastIn {
		s.numbered = byteRuns{t, append(s.numberRuns(t), s.brokenRuns(t)...)}
	}
	return s.numbered.last
}

// numberRun is a run of numbers in one notation, and the bytes that it gives.
type numberRun struct {
	at, end int
	bytes   []byte
	places  [longestRaw]int // where the last bytes are written
	raw     bool            // it holds the bytes of an address or a UUID
}

// push adds to r the bytes b of the number that t has at at, each written in width characters from digits on.
func (s *sweeper) push(r *numberRun, t string, at, digits, end, width int, b ...byte) {
	if len(r.bytes) == 0 {
		r.at, r.raw = at, false
	}
	r.end = end
	for i, c := range b {
		from := digits + i*width
		if i == 0 {
			from = at
		}
		r.places[len(r.bytes)%longestRaw] = from
		r.bytes = append(r.bytes, c)
		if !r.raw {
			n := s.raw.endOf(r.bytes)
			r.raw = n > 0 && !s.written(t, r.places[(len(r.bytes)-n)%longestRaw], digits+i*width+width)
		}
	}
}

// written says whether an address that t spells by its bytes at [i, j) is written there as its text, which has rules of its own.
func (s *sweeper) written(t string, i, j int) bool {
	_, known := s.first[strings.ToLower(t[i:j])]
	word := !strings.ContainsFunc(t[i:j], func(r rune) bool { return !alphanumeric(r) })
	return known || word && freeBefore(t, i) && freeAt(t, j)
}

// numberRuns reads t once, for both notations, as a number such as 52 is of either.
func (s *sweeper) numberRuns(t string) [][2]int {
	var out [][2]int
	var asHex, asDecimal numberRun
	flush := func(r *numberRun, upto int) {
		if len(r.bytes) >= minBytes && (r.raw || s.spells(string(r.bytes)) ||
			s.raw.quad(r.bytes) && !strings.Contains(t[r.at:r.end], ".")) { // one with dots is the address's text, or a version
			out = append(out, [2]int{r.at, max(r.end, upto)})
		}
		r.bytes = r.bytes[:0]
	}
	for i := 0; i < len(t); {
		digits, end := numberAt(t, i)
		if digits == "" {
			i++
			continue
		}
		from := end - len(digits)
		if b, err := hex.DecodeString(digits); err == nil {
			s.push(&asHex, t, i, from, end, 2, b...)
		} else if n, err := strconv.ParseUint(digits, 16, 4); err == nil && len(digits) == 1 {
			s.push(&asHex, t, i, from, end, 1, byte(n))
		} else {
			flush(&asHex, 0)
		}
		if len(digits) > 2*minBytes && hexDigits(digits) {
			// A longer one may start in the middle of a byte.
			if b, _ := hex.DecodeString(digits[1 : len(digits)-(len(digits)+1)%2]); s.spells(string(b)) {
				out = append(out, [2]int{i, end})
			}
		}
		if n, err := strconv.ParseUint(digits, 10, 8); err == nil && len(digits) <= 3 && end-i == len(digits) {
			s.push(&asDecimal, t, i, from, end, len(digits), byte(n))
		} else {
			flush(&asDecimal, 0)
		}
		next, column := nextNumber(t, end)
		if next < 0 {
			flush(&asHex, column)
			flush(&asDecimal, 0)
			next = end
		}
		i = next
	}
	flush(&asHex, 0)
	flush(&asDecimal, 0)
	return out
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

// nextNumber is where the number after the one that ends at i starts, or -1 where the run ends there. Between two of a run stand
// up to three signs, or the end of a line, with the column of text that a dump has there before it and the offset that the next
// line starts with after it. column is the end of the column of text at i, or 0.
func nextNumber(t string, i int) (next, column int) {
	n := i
	for n < len(t) && n-i < 3 && strings.IndexByte(" \t,;:-.", t[n]) >= 0 {
		n++
	}
	if n-i >= 2 && strings.Trim(t[i:n], " \t") == "" {
		for n < len(t) && (t[n] == ' ' || t[n] == '\t') {
			n++
		}
		line := t[n:]
		if len(line) > maxColumn+2 {
			line = line[:maxColumn+2]
		}
		line, _, _ = strings.Cut(line, "\n")
		line = strings.TrimSuffix(line, "\r")
		digits, _ := numberAt(line, 0)
		if len(line) <= maxColumn && (len(digits) != 2 || !hexDigits(digits)) {
			n += len(line)
			column = n
		}
	}
	rest := strings.TrimLeft(t[n:], "\r")
	if !strings.HasPrefix(rest, "\n") {
		if n < len(t) && column == 0 && (alnum(t[n]) || t[n] == '\\') {
			return n, 0
		}
		return -1, column
	}
	n = len(t) - len(strings.TrimLeft(rest, "\r\n \t"))
	if digits, end := numberAt(t, n); len(digits) >= 4 && hexDigits(digits) &&
		(strings.HasPrefix(t[end:], ":") || strings.HasPrefix(t[end:], "  ")) {
		n = end + len(t[end:]) - len(strings.TrimLeft(t[end:], ": \t"))
	}
	if n < len(t) && (alnum(t[n]) || t[n] == '\\') {
		return n, 0
	}
	return -1, column
}

// linePart is what one line holds of a run that lines break: its place in the text, and where in the run it starts.
type linePart struct{ at, end, from int }

// minCoded is the shortest run on one line that is read as base64: most words are shorter, and few numbers fit in less.
const minCoded = 12

// brokenRuns are the parts of runs of base64 or hex that hold a secret which lines break, or a serial number: the whole lines'
// parts, as far as it goes. A secret on a single line its own search finds. A certificate's own names are left.
func (s *sweeper) brokenRuns(t string) [][2]int {
	var out [][2]int
	in := func(c byte) bool { return alnum(c) || strings.IndexByte("+/-_", c) >= 0 }
	for i := 0; i < len(t); i++ {
		if !in(t[i]) {
			continue
		}
		var run []byte
		var pieces []linePart
		for {
			p := linePart{at: i, from: len(run)}
			for ; i < len(t) && in(t[i]); i++ {
				run = append(run, t[i])
			}
			for i < len(t) && t[i] == '=' {
				i++
			}
			p.end = i
			pieces = append(pieces, p)
			next := len(t) - len(strings.TrimLeft(t[i:], "\r\n \t"))
			if next == len(t) || !in(t[next]) || !strings.Contains(t[i:next], "\n") {
				break
			}
			i = next
		}
		if len(run) < minRun || len(pieces) == 1 && len(run) < minCoded {
			continue
		}
		last := -1 // the last piece that is taken
		for _, sp := range s.codedIn(run) {
			first := sort.Search(len(pieces), func(k int) bool { return pieces[k].from > sp.at }) - 1
			end := sort.Search(len(pieces), func(k int) bool { return pieces[k].from >= sp.end }) - 1
			if first == end && sp.secret || end <= last {
				continue
			}
			if first <= last {
				out[len(out)-1][1] = pieces[end].end
			} else {
				out = append(out, [2]int{pieces[first].at, pieces[end].end})
			}
			last = end
		}
	}
	return out
}

// codedSpan is where in a run an original stands, and whether that is a secret.
type codedSpan struct {
	at, end int
	secret  bool
}

// codedIn are where run, read as base64 or as hex from each byte that a group may start at, holds a secret or a serial number, in
// order. It changes run.
func (s *sweeper) codedIn(run []byte) []codedSpan {
	var out []codedSpan
	read := func(from, chars, bytes int, text []byte) {
		for _, h := range s.heldIn(string(text)) {
			if c := s.pats[h.pat].class; c == string(identity.Secret) || c == string(identity.Serial) {
				out = append(out, codedSpan{from + h.at*chars/bytes, min(from+(h.end*chars+bytes-1)/bytes, len(run)),
					c == string(identity.Secret)})
			}
		}
	}
	if hexDigits(string(run)) {
		for from := range 2 {
			b := make([]byte, (len(run)-from)/2)
			if _, err := hex.Decode(b, run[from:from+2*len(b)]); err == nil {
				read(from, 2, 1, b)
			}
		}
	}
	for i, c := range run {
		switch c {
		case '-':
			run[i] = '+'
		case '_':
			run[i] = '/'
		}
	}
	for from := range 4 {
		part := run[from:]
		part = part[:len(part)/4*4+max(0, len(part)%4/2*(len(part)%4))]
		b := make([]byte, base64.RawStdEncoding.DecodedLen(len(part)))
		if _, err := base64.RawStdEncoding.Decode(b, part); err == nil {
			read(from, 4, 3, b)
		}
	}
	slices.SortFunc(out, func(a, b codedSpan) int { return a.at - b.at })
	return out
}

// spells says whether the bytes b hold an original as text, in one byte a character or in two.
func (s *sweeper) spells(b string) bool {
	if s.holds(b) {
		return true
	}
	if strings.Count(b, "\x00") < len(b)/4 {
		return false
	}
	var narrow []byte
	for i := 0; i < len(b); i++ {
		if narrow = append(narrow, b[i]); b[i] != 0 && i+1 < len(b) && b[i+1] == 0 {
			i++
		}
	}
	return s.holds(string(narrow))
}

func (s *sweeper) holds(t string) bool { return len(s.heldIn(t)) > 0 }

// heldIn are the originals of four characters or more in t, some bytes read as text: those that no letter or digit touches, and
// those that are unlikely to stand there by chance.
func (s *sweeper) heldIn(t string) []hit {
	var out []hit
	s.m.each(t, false, func(at, n, pat int) bool {
		if n < minBytes {
			return false
		}
		if k, ok := s.secrets[strings.ToLower(t[at:at+n])]; ok {
			pat = k
		}
		h := hit{at: at, end: at + n, pat: pat}
		apart := freeBefore(t, at) && freeAt(t, at+n) && !s.bare[pat]
		if apart || s.reported(t, h) {
			out = append(out, h)
			return false
		}
		return true
	})
	return out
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
