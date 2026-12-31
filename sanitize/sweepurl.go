// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"cmp"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/libhootl/redact/replace"
	"github.com/sineferro/libhootl/redact/texturl"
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

// loginsIn are the credentials and query values of each URL in t, what may be a login unless it is known to be none, and a host
// that is a word, with its pseudonym. What it gives besides are the doubts, and whether one is a word. A value already redacted
// is never read again, as < ends a URL.
func (s *sweeper) loginsIn(t string) ([]replace.Match, swept) {
	if !holdsURL(t) { // most texts, for which nothing is to be allocated
		return nil, swept{}
	}
	return s.loginsOf(t)
}

func (s *sweeper) loginsOf(t string) (found []replace.Match, r swept) {
	if s.logins != nil && len(s.logins.none) > 0 {
		// Those known to be none are told of all the same, so that the waiver finds what it is for.
		for p := range texturl.In(t) {
			if p.Kind == texturl.Unclear && s.logins.known(t[p.Start:p.End]) {
				r.doubts = append(r.doubts, s.doubtOf(t, p))
			}
		}
	}
	for p := range s.logins.urlParts(t) {
		m := replace.Match{Start: p.Start, End: p.End, Kind: replace.KindLogin}
		switch p.Kind {
		case texturl.Host:
			o, ok := hostOriginal(t[p.Start:p.End])
			if m.Now = s.words[o]; !ok || m.Now == "" {
				continue
			}
			m.Kind, r.word = string(o.Class), true
		case texturl.Unclear:
			r.redacted++
			r.doubts = append(r.doubts, s.doubtOf(t, p))
		case texturl.User, texturl.Password, texturl.Value:
			d := p.Value(t)
			m.Now = redaction(len(d))
			r.redacted++
			r.word = r.word || s.names.word != nil && s.names.word(identity.Original{Class: identity.Account, Value: d})
		default:
			continue
		}
		found = append(found, m)
	}
	return found, r
}

// rewritten is t with each of found, which are in order, in its place.
func rewritten(t string, found []replace.Match) string {
	var b strings.Builder
	last := 0
	for _, m := range found {
		if m.Start >= last {
			b.WriteString(t[last:m.Start])
			b.WriteString(cmp.Or(m.Now, redaction(m.End-m.Start)))
			last = m.End
		}
	}
	return b.String() + t[last:]
}

// inURLs is t with what loginsIn finds redacted, and nothing else.
func (s *sweeper) inURLs(t string) swept {
	found, r := s.loginsIn(t)
	r.text = rewritten(t, found)
	return r
}

func (s *sweeper) doubtOf(t string, p texturl.Part) doubt {
	d := doubt{at: p.Start, length: p.End - p.Start}
	if s.logins != nil {
		d.mark = s.logins.mark(t[p.Start:p.End])
	}
	return d
}
