// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
	"github.com/sineferro/roost/internal/rules"
)

// pattern is a text the sweep replaces: repl takes the text as it was found.
type pattern struct {
	repl  func(found string) string
	ip    int    // 4 or 6 for an address, which a further group of digits continues
	class string // the class of the original, which a finding of it that is kept names
	// whole says the text is an ordinary word a rule classed a secret: replaced inside a longer string, but kept
	// where a string holds it alone, as an enum value or an Id does, and as a whole segment of a URL's path, which
	// must still resolve.
	whole bool
	by    []rules.Origin // the rules that classed a secret
	// core is the text of a padded number that an older identity map holds, in lower case and without its blanks.
	core string
}

// sweeper replaces collected originals in a string, case aside, only where no letter or digit touches the match,
// longest first at each position; replaced text is never matched again. Nothing inside a JSON pointer's segment
// equal to any member name is replaced, so every pointer still finds its member, whose name is never rewritten.
type sweeper struct {
	texts []string
	pats  []pattern
	m     *matcher
	names names
	// words are the pseudonyms of the word originals, which no pass replaces; a URL's host is replaced by one.
	words map[identity.Original]string
	// first is the pattern each text registered first takes, by its lower case, which is the one the sweep uses.
	first map[string]int
	// shaped are the lower-case texts registered under a class other than a name's or an account's.
	shaped map[string]bool
	// bare are the patterns a registry or schema's prose keeps: a name or account alone, a word of no dot or digit.
	bare map[int]bool
	// secrets are the first secret pattern of each lower-case text collected as a secret, by which a glued text is
	// judged whatever class collected it first.
	secrets map[string]int
	// made are the pseudonyms of the GUIDs that may be made from the MAC addresses, by their digits: a pattern for each spelling
	// of each would take many times the memory of all others. madePat is the pattern of them all, and met those replaced.
	made    map[hwid.Digits]hwid.Digits
	madePat int
	met     map[string]bool
	// spelled finds the secrets however they are written, and spelledPat is the pattern of those that stand in no plain spelling.
	spelled    *secrets
	spelledPat int
	// numbered finds the originals that a text spells by the numbers of their bytes, which spelledPat replaces too.
	numbered byteRuns
	raw      rawValues
	// times are those of the input that a shift moves, timePat the pattern of them all, and settled says to leave every one.
	times   *moments
	timePat int
	settled bool
}

// names are the capture's member names, lower case.
type names struct {
	all map[string]bool
	// word says whether an original is an ordinary word, which is replaced where it was classed alone.
	word func(identity.Original) bool
	// vendor says whether a lower-case name is a certificate's alone that equals an OEM namespace or a Model, which
	// is left as a Model holds it and replaced elsewhere.
	vendor func(string) bool
}

// add registers text; of texts equal case aside, the first registered is the one replaced.
func (s *sweeper) add(text string, p pattern) {
	if text == "" {
		return
	}
	if s.first == nil {
		s.first, s.shaped, s.secrets = map[string]int{}, map[string]bool{}, map[string]int{}
	}
	low := strings.ToLower(text)
	if _, ok := s.first[low]; !ok {
		s.first[low] = len(s.pats)
	}
	if c, err := identity.Parse(p.class); err != nil || !facts.Named(c) {
		s.shaped[low] = true
	}
	if _, ok := s.secrets[low]; !ok && p.class == string(identity.Secret) {
		s.secrets[low] = len(s.pats)
	}
	if t := rules.Unpadded(low); t != low {
		p.core = t
	}
	s.texts = append(s.texts, text)
	s.pats = append(s.pats, p)
}

func (s *sweeper) build() {
	s.m = newMatcher(s.texts, true)
	s.bare = map[int]bool{}
	for low, k := range s.first {
		if !s.shaped[low] && !strings.ContainsAny(low, ".0123456789") {
			s.bare[k] = true
		}
	}
	s.texts, s.shaped = nil, nil
}

func alnum(c byte) bool {
	return c >= '0' && c <= '9' || isLetter(c)
}

func continues(c byte, ip int) bool { return ip == 6 && c == ':' || ip != 0 && c == '.' }

// ipFree says whether an address at [i, j) of t is not part of a longer one.
func ipFree(t string, i, j, ip int) bool {
	if ip == 0 {
		return true
	}
	return (i < 2 || !continues(t[i-1], ip) || !alnum(t[i-2])) && (j+1 >= len(t) || !continues(t[j], ip) || !alnum(t[j+1]))
}

// hit is one match: its span and pattern.
type hit struct{ at, end, pat int }

// run is matches that overlap, each starting inside the one before and ending past it, replaced as a whole;
// kept says it stays as it is.
type run struct {
	at, end int
	hits    []hit
	kept    bool
}

// runs are the matches the sweep takes in t, in order: at each offset from the start the longest, joined into
// one run with any that overlaps it; a match inside another is taken with it. keep says whether a match stays as
// it is, and a run with one kept is kept whole. In prose, a bare pattern is no match.
func (s *sweeper) runs(t string, keep func(i, j, pat int) bool, prose bool) []run {
	var all []hit
	s.m.each(t, true, func(at, n, pat int) bool {
		if !ipFree(t, at, at+n, s.pats[pat].ip) || prose && s.bare[pat] {
			return true
		}
		all = append(all, hit{at: at, end: at + n, pat: pat})
		return false
	})
	all = s.withMade(all, t, true)
	var out []run
	for _, h := range slices.Backward(all) {
		k := len(out) - 1
		switch {
		case k >= 0 && h.end <= out[k].end:
			continue
		case k >= 0 && h.at < out[k].end:
			out[k].end = h.end
			out[k].hits = append(out[k].hits, h)
		default:
			out = append(out, run{at: h.at, end: h.end, hits: []hit{h}})
			k++
		}
		out[k].kept = out[k].kept || keep != nil && keep(h.at, h.end, h.pat)
	}
	return out
}

// hits are the matches of runs, in order.
func hitsOf(rs []run) []hit {
	var out []hit
	for _, r := range rs {
		out = append(out, r.hits...)
	}
	return out
}

// maxPasses bounds the sweep's passes over one string.
const maxPasses = 3

// leftover is an original a string still holds: its text, its class, and its offset in the string as written.
type leftover struct {
	text, class string
	at          int
	by          []rules.Origin
}

// swept is a string once swept: the text, the spans of the pseudonyms in it, the originals still in it after
// the last pass, and whether a URL in it held a word, which is listed for review.
type swept struct {
	text     string
	pseudo   [][2]int
	left     []string
	places   []leftover
	word     bool
	redacted int   // the credentials, query values and private keys redacted in place
	fired    []int // the patterns the passes replaced
}

// redaction is how a redacted value is written: its length in bytes.
func redaction(n int) string { return credential.Redaction(n) }

// overlaps says whether [i, j) meets a span of spans, which are sorted and apart.
func overlaps(spans [][2]int, i, j int) bool {
	k, _ := slices.BinarySearchFunc(spans, i, func(sp [2]int, at int) int { return sp[1] - at - 1 })
	return k < len(spans) && spans[k][0] < j
}

// straddles says whether [i, j) of in meets a pseudonym of pseudo that it does not hold whole as a redaction, which
// an original read as the sweep reads it, its query values redacted, holds.
func straddles(in string, pseudo [][2]int, i, j int) bool {
	k, _ := slices.BinarySearchFunc(pseudo, i, func(sp [2]int, at int) int { return sp[1] - at - 1 })
	for ; k < len(pseudo) && pseudo[k][0] < j; k++ {
		if sp := pseudo[k]; sp[0] < i || sp[1] > j || credential.MarkedAt(in[sp[0]:]) == 0 {
			return true
		}
	}
	return false
}

// pass replaces each run of v, a view of in, that no pseudonym in pseudo touches.
func (s *sweeper) pass(in string, v view, pseudo [][2]int, pointer, prose bool, fired *[]int) (string, [][2]int, bool) {
	g := segmentsOf(v.text, pointer)
	rs := s.runs(v.text, func(i, j, pat int) bool {
		return s.protected(v.text, g, i, j) || s.stays(v.text, i, j, pat)
	}, prose)
	if len(rs) == 0 {
		return in, pseudo, false
	}
	q := strings.IndexByte(in, '?')
	var b strings.Builder
	var spans [][2]int
	last, k, changed := 0, 0, false
	carry := func(upto int) {
		for ; k < len(pseudo) && pseudo[k][1] <= upto; k++ {
			d := b.Len() - last
			spans = append(spans, [2]int{pseudo[k][0] + d, pseudo[k][1] + d})
		}
		b.WriteString(in[last:upto])
	}
	for _, r := range rs {
		oi, oj := v.at(r.at), v.at(r.end)
		if r.kept || straddles(in, pseudo, oi, oj) {
			continue
		}
		var repl strings.Builder
		for _, h := range r.hits {
			repl.WriteString(s.pats[h.pat].repl(v.text[h.at:h.end]))
			*fired = append(*fired, h.pat)
		}
		text := escapedAs(repl.String(), in[oi:oj], v.text[r.at:r.end], q >= 0 && oi > q)
		if s.times != nil && len(r.hits) == 1 && r.hits[0].pat == s.timePat {
			text = v.written(in, r.at, repl.String())
		}
		carry(oi)
		spans = append(spans, [2]int{b.Len(), b.Len() + len(text)})
		b.WriteString(text)
		last, changed = oj, true
	}
	if !changed {
		return in, pseudo, false
	}
	carry(len(in))
	return b.String(), spans, true
}

// sweep is in swept: with urls, first each URL's credentials and query values redacted in place; then each run of
// originals replaced by the pseudonyms of its originals in order, reading in unescaped and as written, pass over
// pass until nothing changes or the passes run out, a pseudonym never swept again; then each private key redacted.
// pointer says in is a JSON pointer, which holds no URL.
func (s *sweeper) sweep(in string, pointer bool) swept {
	return s.sweepIn(in, pointer, !pointer, false)
}

// sweepIn is sweep, reading URLs only if urls. prose says in is a registry or schema's prose, public text in which a
// bare name or account is a word of the language: each is kept, and the string listed for review.
func (s *sweeper) sweepIn(in string, pointer, urls, prose bool) swept {
	out := swept{text: in}
	if urls {
		out.text, out.pseudo, out.word, out.redacted = s.inURLs(in)
	}
	for range maxPasses {
		changed := false
		for _, raw := range []bool{false, true} {
			v := view{out.text, nil}
			if !raw {
				v = unescapedView(out.text)
			}
			var c bool
			out.text, out.pseudo, c = s.pass(out.text, v, out.pseudo, pointer, prose, &out.fired)
			changed = changed || c
		}
		if !changed {
			break
		}
	}
	out.places = s.foundIn(out.text, out.pseudo, prose, false)
	out.word = out.word || s.keepsWord(out.text)
	if prose && len(s.foundIn(out.text, out.pseudo, false, false)) > len(out.places) {
		out.word = true
	}
	// Last, so a key that is a collected secret is redacted as its whole value.
	var keys [][2]int
	out.text, keys = redactKeys(out.text)
	out.redacted += len(keys)
	out.places = afterKeys(out.places, keys)
	for _, l := range out.places {
		out.left = append(out.left, l.text)
	}
	return out
}

// keepsWord says whether t, as written or unescaped, keeps a word where it stands, which is listed for review.
func (s *sweeper) keepsWord(t string) bool {
	for _, v := range []view{unescapedView(t), {t, nil}} {
		for _, h := range hitsOf(s.runs(v.text, nil, false)) {
			if s.stays(v.text, h.at, h.end, h.pat) {
				return true
			}
		}
	}
	return false
}

func (s *sweeper) str(in string) string { return s.sweep(in, false).text }

// replaced says whether a sweep replaced text, by the pattern the text takes; a text no pattern takes is none
// the sweep replaces.
func (s *sweeper) replaced(r swept, text string) bool {
	low := strings.ToLower(text)
	k, ok := s.first[low]
	return !ok || slices.ContainsFunc(r.fired, func(f int) bool { return f == k || s.pats[f].core == low })
}

// kept is what a text the output keeps as it is holds: each original but a word, and each URL credential and query
// value.
func (s *sweeper) kept(t string) []leftover {
	out := s.foundIn(t, nil, false, true)
	for _, sp := range urlSecrets(t) {
		out = append(out, leftover{t[sp[0]:sp[1]], string(identity.Secret), sp[0], nil})
	}
	return out
}

// found is each original in t, as written there and unescaped, outside the pseudonyms spans marks, member names
// and path segments included, and those a letter or digit touches, which the sweep leaves in place.
func (s *sweeper) found(t string, pseudo [][2]int) []leftover {
	return s.foundIn(t, pseudo, false, false)
}

// foundIn is found, in prose if prose; a word is none where it stays, and none at all in a text kept as it is, if
// asIs, as a member name is.
func (s *sweeper) foundIn(t string, pseudo [][2]int, prose, asIs bool) []leftover {
	var out []leftover
	for _, v := range []view{unescapedView(t), {t, nil}} {
		for _, h := range append(hitsOf(s.runs(v.text, nil, prose)), s.glued(v.text)...) {
			if s.pats[h.pat].whole && (asIs || s.stays(v.text, h.at, h.end, h.pat)) {
				continue
			}
			if i, j := v.at(h.at), v.at(h.end); !overlaps(pseudo, i, j) {
				out = append(out, leftover{v.text[h.at:h.end], s.pats[h.pat].class, i, s.pats[h.pat].by})
			}
		}
		if v.off == nil {
			break
		}
	}
	return out
}

// glued are the matches in t that are reported, each a text collected as a secret by its secret pattern: at each
// offset the longest, none inside another, so that a longer match that is not reported hides none.
func (s *sweeper) glued(t string) []hit {
	var all []hit
	s.m.each(t, false, func(at, n, pat int) bool {
		if k, ok := s.secrets[strings.ToLower(t[at:at+n])]; ok {
			pat = k
		}
		h := hit{at: at, end: at + n, pat: pat}
		if !ipFree(t, at, h.end, s.pats[pat].ip) || !s.reported(t, h) {
			return true
		}
		all = append(all, h)
		return false
	})
	all = s.withMade(all, t, false)
	var out []hit
	reach := 0
	for _, h := range slices.Backward(all) {
		if h.end > reach {
			out, reach = append(out, h), h.end
		}
	}
	return out
}

// gluedIn is what glued finds in t, a number as written, each a place of its own.
func (s *sweeper) gluedIn(t string) []leftover {
	var out []leftover
	for _, h := range s.glued(t) {
		out = append(out, leftover{t[h.at:h.end], s.pats[h.pat].class, h.at, s.pats[h.pat].by})
	}
	return out
}

// reported says whether a glued match h of t is reported: a secret unless it is a word, which stands inside other
// words by chance, or short and of letters alone or digits alone, as common as one; of every other class only one
// distinct, and no address a further hex digit continues.
func (s *sweeper) reported(t string, h hit) bool {
	p := s.pats[h.pat]
	if p.class == string(identity.Secret) {
		return !p.whole && (h.end-h.at >= minGluedSecret || !oneKind(t[h.at:h.end]))
	}
	return distinct(t[h.at:h.end], p.class) && (p.ip == 0 || !hexBeside(t, h.at, h.end))
}

// minGluedSecret is the shortest glued secret of letters alone or digits alone that is reported.
const minGluedSecret = 6

// oneKind says whether text is all letters or all digits.
func oneKind(text string) bool {
	return strings.Trim(text, "0123456789") == "" ||
		!slices.ContainsFunc([]byte(text), func(c byte) bool { return !isLetter(c) })
}

// distinct says whether an original is unlikely to stand inside other text by chance: one of letters and digits, or of
// many digits, by its characters alone, as a serial that reads as a number is no less one; or an identifier of twelve
// hex digits or more. A short name part, a domain or a word is none.
func distinct(text, class string) bool {
	c := identity.Class(class)
	return mixed(text) || longDigits(text) || (sweeps[c] == sweepHex || c == identity.Cert) && len(hwid.Hex(text)) >= 12
}

// hexBeside says whether a hex digit stands right before or after [i, j) of t, which makes an address there part
// of another.
func hexBeside(t string, i, j int) bool {
	return i > 0 && isHexDigit(t[i-1]) || j < len(t) && isHexDigit(t[j])
}

// masks are the spans of t that a report showing t hides: each original where the sweep would take it, and each
// one glued that it reports.
func (s *sweeper) masks(t string) [][2]int {
	out := s.spans(t, true)
	for _, h := range s.glued(t) {
		out = append(out, [2]int{h.at, h.end})
	}
	return out
}

// spans are where each collected original stands in t, case aside; bounded, only where the sweep would take it.
func (s *sweeper) spans(t string, bounded bool) [][2]int {
	var out [][2]int
	s.m.each(t, bounded, func(at, n, _ int) bool {
		out = append(out, [2]int{at, at + n})
		return true
	})
	for _, h := range slices.Concat(s.madeIn(t, bounded), s.secretsIn(t), s.bytesIn(t)) {
		out = append(out, [2]int{h.at, h.end})
	}
	return out
}
