// SPDX-License-Identifier: BSD-3-Clause

package credential

import (
	"bytes"
	"io"
	"slices"
	"strings"
)

// IsCommon says whether secret may well stand in a body that does not echo it, being short, or one plain word or number:
// a Scrub that held it would wreck the names, the numbers and the serial numbers that it is part of. An empty one is none.
func IsCommon(secret string) bool {
	const short, long = 8, 16
	return secret != "" && (len(secret) < short || len(secret) < long &&
		(strings.IndexFunc(secret, func(r rune) bool { return !isLetter(r) }) < 0 || number(secret)))
}

func isLetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

func number(s string) bool { return strings.Trim(s, "0123456789") == "" }

// Common replaces the common secrets it holds as Scrub does others, in each form a whole secret takes, but only where the
// form is a whole word of a text. It leaves the form in the name of a JSON member and in what of JSON is no string, where it
// is a whole segment of a path, and where it is all that one of the members in idents says. JSON stays JSON for it. What is
// no JSON, or none from some place on, is all text from there. Its zero value holds none.
type Common struct {
	forms   []string // the longest first
	longest int
}

// idents are the members that say which thing a resource or an account is, not what its secret is.
var idents = []string{"Id", "Name", "UserName", "RoleId"}

// Add makes c replace secret from now on.
func (c *Common) Add(secret string) {
	for _, f := range whole(secret) {
		if f != "" && !slices.Contains(c.forms, f) {
			c.forms, c.longest = append(c.forms, f), max(c.longest, len(f))
		}
	}
	slices.SortStableFunc(c.forms, func(a, b string) int { return len(b) - len(a) })
}

// String is v with the secrets c holds replaced, as Reader replaces them.
func (c *Common) String(v string) string {
	if len(c.forms) == 0 {
		return v
	}
	var at place
	out, _ := c.cut(nil, []byte(v), &at, io.EOF)
	return string(out)
}

// Reader is r with the secrets c holds replaced, and every redaction in r left as it is. An error from r other than io.EOF
// is an unclean end: a last few bytes that may be the start of a form are redacted too, and then Reader returns the error.
func (c *Common) Reader(r io.Reader) io.Reader {
	if len(c.forms) == 0 {
		return r
	}
	return &commoned{c: c, r: r}
}

type commoned struct {
	c       *Common
	r       io.Reader
	at      place
	in, out []byte
	off     int
	err     error
}

func (x *commoned) Read(p []byte) (int, error) {
	for x.off == len(x.out) {
		if x.err != nil {
			return 0, x.err
		}
		for want := 2 * x.c.ahead(); len(x.in) < want && x.err == nil; {
			x.in = slices.Grow(x.in, scrubChunk)
			n, err := x.r.Read(x.in[len(x.in) : len(x.in)+scrubChunk])
			x.in, x.err = x.in[:len(x.in)+n], err
		}
		var took int
		x.out, took = x.c.cut(x.out[:0], x.in, &x.at, x.err)
		x.in, x.off = x.in[:copy(x.in, x.in[took:])], 0
	}
	n := copy(p, x.out[x.off:])
	x.off += n
	return n, nil
}

// ahead is how many bytes decide what is done at a place: a form or a redaction, and the longest word of JSON after.
func (c *Common) ahead() int { return max(c.longest, maxMarker) + len("false") }

// cut appends to dst b with its secrets replaced, as far as b decides: to its end once end says how the input ended. It
// returns dst and how much of b it took.
func (c *Common) cut(dst, b []byte, at *place, end error) ([]byte, int) {
	upto := len(b)
	if end == nil {
		upto = max(0, len(b)-c.ahead()+1)
	}
	i := 0
	for i < upto {
		n, drop := 1, false
		if b[i] == '<' {
			n = max(1, MarkedAt(string(b[i:min(len(b), i+maxMarker)])))
		}
		if n > 1 {
			at.passMarker()
		} else {
			at.look(b[i:])
			if m := c.match(b[i:], at, end); m > 0 {
				n, drop = m, true
			}
			for k := i; k < i+n; k++ {
				at.look(b[k:])
				at.pass(b[k])
			}
		}
		if drop {
			dst = append(dst, Redaction(n)...)
		} else {
			dst = append(dst, b[i:i+n]...)
		}
		i += n
	}
	return dst, i
}

// match is the length of the form to replace that b starts with, or, at an unclean end, of the start of one; 0 for none. A b
// shorter than ahead is the input's last.
func (c *Common) match(b []byte, at *place, end error) int {
	if !at.open() {
		return 0
	}
	for _, f := range c.forms {
		n := min(len(f), len(b))
		switch {
		case string(b[:n]) != f[:n], n < len(f) && end == io.EOF, len(b) > n && wordByte(b[n]):
		case at.str && at.ident && at.first && len(b) > n && b[n] == '"':
		case !at.holds(b, n):
		default:
			return n
		}
	}
	return 0
}

// wordByte says whether c joins what stands on either side of it into one word. A byte past ASCII does not: it may be a
// quotation mark, or a letter of a script that writes no spaces.
func wordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

func hexByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// maxNest bounds the objects and arrays a place keeps count of; JSON nested deeper is text.
const maxNest = 10000

// place is where a body has been read to: in its JSON, and in the word and the path that run up to there.
type place struct {
	text    bool // the body is no JSON, or none from somewhere before on
	begun   bool
	nest    []bool // the objects, true, and the arrays open
	naming  bool   // a string that starts here is a member's name
	str     bool   // within a string
	name    bool   // which is a member's name
	first   bool   // at the first byte of the string
	ident   bool   // which is the value of one of idents
	member  []byte // the start of the last member's name
	slashes int    // the backslashes that run up to here
	code    int    // the digits still to come of a \u escape
	percent int    // and of a percent escape
	joined  bool   // the byte before is of the same word as one here
	run     bool   // within a run of the bytes of a path
	path    bool   // which starts with a slash
	slash   bool   // the byte before is a slash
}

// open says whether a form may be replaced here.
func (p *place) open() bool {
	switch {
	case p.joined, p.path && p.slash, p.str && p.name:
		return false
	case p.str && p.slashes%2 == 1, p.code > 0: // the form would take part of an escape with it
		return false
	}
	return true
}

// holds says whether the n bytes b starts with are of a text: they stand in one string and end in no half of an escape, or
// the body is no JSON by their end. Any others are the JSON's own.
func (p place) holds(b []byte, n int) bool {
	p.nest, p.member = slices.Clone(p.nest), slices.Clone(p.member)
	in := p.str
	for i := 0; i < n && !p.text; i++ {
		if p.look(b[i:]); !p.text {
			p.pass(b[i])
			in = in && p.str
		}
	}
	return p.text || in && p.slashes%2 == 0
}

// look finds the body to be text from b on where b goes on with nothing JSON may hold there.
func (p *place) look(b []byte) {
	if p.text || p.str {
		p.text = p.text || b[0] < 0x20
		p.str = p.str && !p.text
		return
	}
	switch c := b[0]; {
	case strings.IndexByte(" \t\r\n", c) >= 0, !p.begun && strings.IndexByte("\xef\xbb\xbf", c) >= 0:
	case !p.begun:
		p.text = c != '{' && c != '['
	case len(p.nest) == 0:
		p.text = true
	case isLetter(rune(c)) && !p.joined:
		p.text = !slices.ContainsFunc([]string{"true", "false", "null"}, func(w string) bool {
			return bytes.HasPrefix(b, []byte(w))
		})
	case c == '}' || c == ']':
		p.text = p.nest[len(p.nest)-1] != (c == '}')
	case c == '{' || c == '[':
		p.text = len(p.nest) == maxNest
	default:
		p.text = !wordByte(c) && strings.IndexByte(`",:+.`, c) < 0
	}
}

// pass moves the place past c, which look took.
func (p *place) pass(c byte) {
	if !p.text {
		p.structure(c)
	}
	escaped := p.slashes > 0 && strings.IndexByte("nrtbfu", c) >= 0
	digit := (p.code > 0 || p.percent > 0) && hexByte(c)
	switch {
	case escaped && c == 'u':
		p.code = 4
	case c == '%':
		p.code, p.percent = 0, 2
	case digit:
		p.code, p.percent = max(0, p.code-1), max(0, p.percent-1)
	default:
		p.code, p.percent = 0, 0
	}
	p.joined = wordByte(c) && !escaped && !digit
	if c == '\\' {
		p.slashes++
		return // a slash written escaped goes on with its path
	}
	p.slashes = 0
	switch of := !escaped && (wordByte(c) || strings.IndexByte("/.%~$+", c) >= 0); {
	case !of:
		p.run, p.path = false, false
	case !p.run:
		p.run, p.path = true, c == '/'
	}
	p.slash = c == '/'
}

// structure follows the strings, objects and arrays of the JSON past c.
func (p *place) structure(c byte) {
	if p.str {
		p.first = false
		if c == '"' && p.slashes%2 == 0 {
			p.str = false
		} else if p.name && len(p.member) < 16 {
			p.member = append(p.member, c)
		}
		return
	}
	switch c {
	case '"':
		p.str, p.name, p.first, p.naming = true, p.naming, true, false
		if p.ident = !p.name && slices.Contains(idents, string(p.member)); p.name || p.ident {
			p.member = p.member[:0]
		}
	case '{', '[':
		p.begun, p.nest, p.naming, p.member = true, append(p.nest, c == '{'), c == '{', p.member[:0]
	case '}', ']':
		p.nest = p.nest[:len(p.nest)-1]
	case ',':
		p.naming, p.member = p.nest[len(p.nest)-1], p.member[:0]
	}
}

// passMarker moves the place past a redaction, which stands for a word of its own.
func (p *place) passMarker() {
	p.first, p.slashes, p.code, p.percent = false, 0, 0, 0
	p.joined, p.run, p.path, p.slash = false, false, false, false
}
