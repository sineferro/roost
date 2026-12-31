// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"net/url"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/identity"
)

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// unescaped is t with each %XX decoded, and each + after a ? as a space, with for each of its bytes the offset
// in t of the text it came from, and one more for the end; off is nil when nothing was decoded.
func unescaped(t string) (dec string, off []int32) { return unescapedIn(t, false) }

// unescapedIn is unescaped for t from a query, if query, where each + is a space.
func unescapedIn(t string, query bool) (dec string, off []int32) {
	q := strings.IndexByte(t, '?')
	if query {
		q = -1
	}
	escaped := func(i int) int {
		switch {
		case t[i] == '%' && i+2 < len(t) && isHexDigit(t[i+1]) && isHexDigit(t[i+2]):
			return 3
		case t[i] == '+' && (query || q >= 0 && i > q):
			return 1
		}
		return 0
	}
	i := 0
	for i < len(t) && escaped(i) == 0 {
		i++
	}
	if i == len(t) {
		return t, nil
	}
	b := []byte(t[:i])
	off = slices.Grow(off, len(t)+1)
	for k := range i {
		off = append(off, i32(k))
	}
	for i < len(t) {
		off = append(off, i32(i))
		switch escaped(i) {
		case 3:
			b = append(b, unhex(t[i+1])<<4|unhex(t[i+2]))
			i += 3
		case 1:
			b = append(b, ' ')
			i++
		default:
			b = append(b, t[i])
			i++
		}
	}
	return string(b), append(off, i32(len(t)))
}

// pathSpan is where the path of a URL or a pointer lies in t: from its first slash to its query.
func pathSpan(t string) (start, end int, ok bool) {
	switch {
	case strings.HasPrefix(t, "/"):
	case strings.Contains(t, "://"):
		i := strings.Index(t, "://") + 3
		j := strings.IndexByte(t[i:], '/')
		if j < 0 {
			return 0, 0, false
		}
		start = i + j
	default:
		return 0, 0, false
	}
	end = len(t)
	if q := strings.IndexByte(t[start:], '?'); q >= 0 {
		end = start + q
	}
	return start, end, true
}

// segments are where the path segments of a string lie, found once: the path's span, the separators in it,
// and the fragment's start, from which its segments are a JSON pointer's.
type segments struct {
	ok          bool
	start, end  int
	frag        int // the offset after the #, or -1
	seps        []int
	pointerOnly bool
}

func segmentsOf(t string, pointer bool) *segments {
	g := &segments{frag: -1, pointerOnly: pointer}
	if pointer {
		g.start, g.end, g.ok = 0, len(t), strings.HasPrefix(t, "/")
	} else {
		g.start, g.end, g.ok = pathSpan(t)
	}
	if !g.ok {
		return g
	}
	for k := g.start; k < g.end; k++ {
		switch {
		case t[k] == '/':
			g.seps = append(g.seps, k)
		case t[k] == '#' && !pointer && g.frag < 0:
			g.frag = k + 1
			g.seps = append(g.seps, k)
		}
	}
	return g
}

// protected says whether [i, j) of t lies inside a path segment that names a member: in a JSON pointer, or a
// URL's fragment.
func (s *sweeper) protected(t string, g *segments, i, j int) bool {
	if !g.ok || i <= g.start || j > g.end {
		return false
	}
	k, _ := slices.BinarySearch(g.seps, i)
	if k == 0 || k < len(g.seps) && g.seps[k] < j {
		return false
	}
	a, b := g.seps[k-1], g.end
	if k < len(g.seps) {
		b = g.seps[k]
	}
	seg := strings.ToLower(t[a+1 : b])
	if g.pointerOnly || g.frag >= 0 && a+1 >= g.frag {
		return s.names.all[seg] || s.names.all[jsondoc.Unescape(seg)]
	}
	return false
}

// stays says whether the match of pattern pat at [i, j) of t is a word kept where it stands: t whole, or a whole
// segment of the path of a URL or a pointer.
func (s *sweeper) stays(t string, i, j, pat int) bool {
	return s.pats[pat].whole && (i == 0 && j == len(t) || pathSegment(t, i, j))
}

// urlBytes are the bytes that may stand in a URL.
const urlBytes = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~:/?#[]@!$&'()*+,;=%"

// pathSegment says whether [i, j) of t is a whole segment of the path of a URL or a pointer that stands in t as one
// run of bytes a URL may hold, before any query: free text after a URL or a file's path is none.
func pathSegment(t string, i, j int) bool {
	if i == 0 || t[i-1] != '/' || j < len(t) && !strings.ContainsRune("/?# \t\n\r", rune(t[j])) {
		return false
	}
	head := t[strings.LastIndexFunc(t[:i], func(c rune) bool { return !strings.ContainsRune(urlBytes, c) })+1 : i]
	if strings.Contains(head, "?") {
		return false
	}
	if strings.HasPrefix(head, "/") {
		return true
	}
	_, rest, ok := strings.Cut(head, "://")
	return ok && strings.Contains(rest, "/")
}

// view is a reading of a string: the text the sweep reads, and for each of its bytes, and one more for the end,
// the offset in the string it came from; nil when they are one.
type view struct {
	text string
	off  []int32
}

func (v view) at(i int) int {
	if v.off == nil {
		return i
	}
	return int(v.off[i])
}

// written is r, which stands at i of v in place of a text as long, each character that stays as in has it, escape and all.
func (v view) written(in string, i int, r string) string {
	var b strings.Builder
	for k := range len(r) {
		if v.text[i+k] == r[k] {
			b.WriteString(in[v.at(i+k):v.at(i+k+1)])
		} else {
			b.WriteByte(r[k])
		}
	}
	return b.String()
}

// unescapedView is t with its escapes decoded, twice over for an escape escaped again.
func unescapedView(t string) view {
	once, off1 := unescaped(t)
	if off1 == nil {
		return view{t, nil}
	}
	twice, off2 := unescaped(once)
	if off2 == nil {
		return view{once, off1}
	}
	off := make([]int32, len(off2))
	for k, o := range off2 {
		off[k] = off1[o]
	}
	return view{twice, off}
}

// escapedAs is r escaped as the text it replaces, written was, was escaped: once or twice, by path or query.
func escapedAs(r, written, found string, query bool) string {
	esc := url.PathEscape
	if query {
		esc = url.QueryEscape
	}
	if written == found {
		return r
	}
	if once, _ := unescapedIn(written, query); once == found {
		return esc(r)
	}
	return esc(esc(r))
}

// inURLs is t with the credentials and query values of each URL in it redacted, and a host that is a word replaced
// by its pseudonym; word says one was a word, and n counts the values redacted. A value already redacted is never
// read again, as < ends a URL.
func (s *sweeper) inURLs(t string) (out string, pseudo [][2]int, word bool, n int) {
	var b strings.Builder
	last := 0
	_ = urlParts(t, func(p urlPart) error {
		text, repl := t[p.at:p.end], ""
		if p.kind == partHost {
			o, ok := hostOriginal(text)
			if r, isWord := s.words[o]; ok && isWord {
				repl, word = r, true
			}
		} else {
			d := partValue(text, p.kind)
			repl = redaction(len(d))
			n++
			word = word || s.names.word != nil && s.names.word(identity.Original{Class: identity.Account, Value: d})
		}
		if repl != "" {
			b.WriteString(t[last:p.at])
			pseudo = append(pseudo, [2]int{b.Len(), b.Len() + len(repl)})
			b.WriteString(repl)
			last = p.end
		}
		return nil
	})
	if last == 0 {
		return t, nil, word, 0
	}
	b.WriteString(t[last:])
	return b.String(), pseudo, word, n
}
