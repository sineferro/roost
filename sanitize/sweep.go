// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redact/replace"
	"github.com/sineferro/libhootl/redact/textset"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
	"github.com/sineferro/roost/internal/rules"
)

// errTooSecret says that the secrets of a run are more than the replacer looks for.
var errTooSecret = errors.New("the secrets to look for are more than 1 MiB together")

// sought is an original that the sweep looks for, at the index that a replace.Found gives.
type sought struct {
	class identity.Class
	by    []rules.Origin // the rules that classed a secret
	// secret is the text of one, and word says that it is a word of the capture too, which stays where a string or a segment of a
	// path is that word alone. One that is replace.Ordinary stays but where something names it.
	secret string
	word   bool
	// core is a text that is padded, in lower case and without its padding.
	core string
	mac  hwid.Digits // the pseudonym of a MAC address, of which a GUID may be made
	// texts are what becomes now, as two values may not: a host and the URLs of it, a number and its padded forms.
	texts []string
	now   string
	value replace.Value // of all else
}

// sweeper replaces collected originals in a string. Nothing inside a JSON pointer's segment equal to any member name is
// replaced, so every pointer still finds its member, whose name is never rewritten.
type sweeper struct {
	by    *replace.Replacer
	known []sought
	// numbers are the indices in known of the numbers and addresses, by one spelling of each.
	numbers map[string]int
	names   names
	// words are the pseudonyms of the word originals, which no pass replaces; a URL's host is replaced by one.
	words map[identity.Original]string
	// first is the original that each text registered first stands for, by its lower case, and became that of each pseudonym.
	first, became map[string]int
	// shaped are the lower-case texts registered under a class other than a name's or an account's, and bare those that a
	// registry or schema's prose keeps: a name or account alone, a word of no dot or digit.
	shaped, bare map[string]bool
	// secrets are the first of each lower-case text collected as a secret, counted from 1, by which a text left is judged
	// whatever class collected it first, and check finds them apart from the replacer.
	secrets map[string]int
	check   *textset.Set
	// all finds every text registered, wherever it stands. It is made when a finding is first shown.
	all *textset.Set
	// met are the digits of the pseudonyms written for GUIDs that were made from a MAC address.
	met map[string]bool
	// times are those of the input that a shift moves, and settled says to leave every one.
	times   *moments
	settled bool
	logins  *logins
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

// add takes an original, and texts that stand for it, of which each that is registered already stays what it is.
func (s *sweeper) add(o sought, texts ...string) int {
	if s.first == nil {
		s.first, s.became, s.numbers, s.shaped = map[string]int{}, map[string]int{}, map[string]int{}, map[string]bool{}
		s.secrets, s.met = map[string]int{}, map[string]bool{}
	}
	for _, t := range texts {
		low := strings.ToLower(t)
		if _, ok := s.first[low]; !ok {
			s.first[low] = len(s.known)
		}
		if !facts.Named(o.class) {
			s.shaped[low] = true
		}
	}
	s.known = append(s.known, o)
	return len(s.known) - 1
}

// numbered takes the number or address o, one of whose spellings is id. Another text of one that is known stands for that.
func (s *sweeper) numbered(o sought, id, text string) {
	k, ok := s.numbers[id]
	if !ok {
		k = s.add(o, id)
		s.numbers[id] = k
	}
	low := strings.ToLower(text)
	if _, ok := s.first[low]; !ok {
		s.first[low] = k
	}
}

// text has each of texts become now.
func (s *sweeper) text(c identity.Class, now string, texts ...string) {
	for _, t := range texts {
		low := strings.ToLower(t)
		_, known := s.first[low]
		if known && !facts.Named(c) {
			s.shaped[low] = true
		}
		if t == "" || known {
			continue
		}
		k, ok := s.became[strings.ToLower(now)]
		if !ok || now == "" {
			k = s.add(sought{class: c, now: now})
			s.became[strings.ToLower(now)] = k
		}
		o := &s.known[k]
		o.texts, s.first[low] = append(o.texts, t), k
		if !facts.Named(c) {
			s.shaped[low] = true
		}
		if core := rules.Unpadded(low); core != low {
			o.core = core
		}
	}
}

// number has a MAC address, a GUID or a UUID become now, or says that one of the two is none.
func (s *sweeper) number(c identity.Class, was, now string) bool {
	d, n := hwid.ReadAny(was), hwid.ReadAny(now)
	if d == "" || len(d) != len(n) {
		return false
	}
	o := sought{class: c, value: replace.Number(string(c), d, n)}
	if c == identity.MAC {
		o.mac = n
	}
	s.numbered(o, string(d), was)
	return true
}

// address has an IP address become now, each with the length of a prefix or without.
func (s *sweeper) address(was, now string) {
	read := func(v string) (netip.Addr, error) {
		v, _, _ = strings.Cut(v, "/")
		a, err := netip.ParseAddr(v)
		return a.Unmap().WithZone(""), err
	}
	a, err := read(was)
	b, err2 := read(now)
	if err != nil || err2 != nil || a.Is4() != b.Is4() {
		s.text(identity.IP, now, was)
		return
	}
	s.numbered(sought{class: identity.IP, value: replace.Address(string(identity.IP), a, b)}, a.String(), was)
}

// secret has v hidden. word says that it is a word of the capture too, and by are the rules that classed it.
func (s *sweeper) secret(v string, word bool, by []rules.Origin) {
	if v == "" {
		return
	}
	o := sought{class: identity.Secret, by: by, secret: v, word: word, value: replace.Secret(string(identity.Secret), v)}
	if len(v) > rules.MaxValue { // every spelling of it would take too much memory
		o.value = replace.Value{Kind: string(identity.Secret), Text: v,
			Write: func(found string) string { return redaction(len(found)) }}
	}
	var texts []string
	if !word {
		texts = []string{v}
	}
	k, low := s.add(o, texts...), strings.ToLower(v)
	s.shaped[low] = true
	if s.secrets[low] == 0 {
		s.secrets[low] = k + 1
	}
}

func (s *sweeper) build() error {
	values := make([]replace.Value, len(s.known))
	for i := range s.known {
		o := &s.known[i]
		if values[i] = o.value; len(o.texts) > 0 {
			values[i] = replace.Text(string(o.class), o.texts[0], o.now, o.texts[1:]...)
		}
		o.texts, o.value = nil, replace.Value{}
	}
	s.bare = map[string]bool{}
	for low := range s.first {
		if !s.shaped[low] && !strings.ContainsAny(low, ".0123456789") {
			s.bare[low] = true
		}
	}
	s.shaped, s.became = nil, nil
	s.check = secretSet(s.known)
	var err error
	s.by, err = replace.New(values, replace.Options{Also: s.timesIn, Logins: func(t string) []replace.Match {
		found, _ := s.loginsIn(t)
		return found
	}})
	if errors.Is(err, replace.ErrTooMuch) {
		return errTooSecret
	}
	return err
}

func alnum(c byte) bool {
	return c >= '0' && c <= '9' || isLetter(c)
}

// maxPasses bounds the passes over one string for what names in it tell.
const maxPasses = 3

// leftover is an original a string still holds: its text, its class, and its offset in the string as written.
type leftover struct {
	text  string
	class identity.Class
	at    int
	by    []rules.Origin
}

// swept is a string once swept: the text, what was replaced in it, the originals still in it, and whether it holds a word that
// is listed for review.
type swept struct {
	text string
	// found says of each place in text where a pseudonym or a redaction stands which original it was, by its index in the
	// sweeper's known, and in what form. The redactions that a name beside them told of are in none.
	found    []replace.Found
	places   []leftover
	word     bool
	redacted int // the credentials, query values and private keys redacted in place
	doubts   []doubt
}

// spans are the places in the text where something was replaced, in order.
func (r swept) spans() [][2]int {
	var out [][2]int
	for _, f := range r.found {
		start, end := f.Place()
		if n := len(out); n == 0 || out[n-1] != [2]int{start, end} {
			out = append(out, [2]int{start, end})
		}
	}
	return out
}

// redaction is how a redacted value is written: its length in bytes.
func redaction(n int) string { return credential.Redaction(n) }

// overlaps says whether [i, j) meets a span of spans, which are sorted and apart.
func overlaps(spans [][2]int, i, j int) bool {
	k, _ := slices.BinarySearchFunc(spans, i, func(sp [2]int, at int) int { return sp[1] - at - 1 })
	return k < len(spans) && spans[k][0] < j
}

// sweep is in swept: the credentials and query values of its URLs redacted in place, each original replaced, and its private
// keys redacted. pointer says in is a JSON pointer, which holds no URL.
func (s *sweeper) sweep(in string, pointer bool) swept {
	return s.sweepIn(in, pointer, !pointer, false)
}

// sweepIn is sweep, reading URLs only if urls. prose says in is a registry or schema's prose, public text in which a
// bare name or account is a word of the language: each is kept, and the string listed for review.
func (s *sweeper) sweepIn(in string, pointer, urls, prose bool) swept {
	var out swept
	first := true
	got := s.by.Under(replace.Options{Also: s.timesIn, Keep: s.keep(in, pointer, prose), Logins: func(t string) []replace.Match {
		if !urls {
			return nil
		}
		found, r := s.loginsIn(t)
		out.word, out.redacted = out.word || r.word, out.redacted+r.redacted
		for _, d := range r.doubts {
			if !first { // t is what base64 in the string holds
				d.at = 0
			}
			out.doubts = append(out.doubts, d)
		}
		first = false
		return found
	}}).Text(in)
	out.text, out.found = got.Text, got.Replaced
	for _, f := range got.Replaced {
		switch {
		case f.Kind == replace.KindKey:
			out.redacted++
		case f.Form.Derived != replace.NotDerived && f.Value >= 0:
			s.met[replace.Form{Notation: guidDigits, Derived: f.Form.Derived}.Write(string(s.known[f.Value].mac))] = true
		}
	}
	for _, f := range got.Left {
		l := s.leftover(out.text, f)
		if f.Why == replace.Word || f.Why == replace.Kept && (s.isWord(f) || prose && s.bare[strings.ToLower(l.text)]) {
			out.word = true
			continue
		}
		out.places = append(out.places, l)
	}
	if slices.ContainsFunc(out.doubts, func(d doubt) bool { return s.logins.none[d.mark] == d.length }) {
		s.logins.wrote(out.text)
	}
	return out
}

// guidDigits is the notation of a GUID by its digits alone.
const guidDigits = "0000000000000000"

func (s *sweeper) isWord(f replace.Found) bool { return f.Value >= 0 && s.known[f.Value].word }

// keep says of each place in a text whether it stays: in a segment that names a member, in prose a bare name, and a secret that
// is a word where it is all of the string in or a segment of a path.
func (s *sweeper) keep(in string, pointer, prose bool) func(string) func(replace.Found) bool {
	return func(t string) func(replace.Found) bool {
		g := segmentsOf(t, pointer)
		return func(f replace.Found) bool {
			if s.isWord(f) && stays(t, unescapedView(in).text, f.Start, f.End) {
				return true
			}
			return prose && f.Value >= 0 && s.bare[strings.ToLower(t[f.Start:f.End])] || s.protected(t, g, f.Start, f.End)
		}
	}
}

// leftover is f, which text holds still.
func (s *sweeper) leftover(text string, f replace.Found) leftover {
	start, end := f.Place()
	l := leftover{text: text[start:end], class: identity.Class(f.Kind), at: start}
	if f.In == nil && len(f.Form.Escapes) > 0 {
		l.text = unescapedView(l.text).text
	}
	if f.Value >= 0 {
		l.by = s.known[f.Value].by
	}
	switch k := s.secrets[strings.ToLower(l.text)]; {
	case k > 0:
		l.class, l.by = identity.Secret, s.known[k-1].by
	case f.Kind == "", f.Kind == replace.KindLogin, f.Kind == replace.KindRaw, f.Kind == replace.KindKey:
		l.class = identity.Secret // base64 has no kind of its own
	}
	return l
}

func (s *sweeper) str(in string) string { return s.sweep(in, false).text }

// confirmed says whether text is a secret that is an ordinary word, and path names a password: it goes there, though the rules
// class nothing, as in a schema.
func (s *sweeper) confirmed(text string, path []string) bool {
	return s.secrets[strings.ToLower(text)] > 0 && replace.Ordinary(text) &&
		slices.ContainsFunc(path, func(name string) bool { return credential.Named(credential.Member, name) })
}

// replaced says whether a sweep replaced text, by the original that the text stands for; a text that stands for none is none
// the sweep replaces.
func (s *sweeper) replaced(r swept, text string) bool {
	low := strings.ToLower(text)
	k, ok := s.first[low]
	return !ok || slices.ContainsFunc(r.found, func(f replace.Found) bool {
		return f.Value == k || f.Value >= 0 && s.known[f.Value].core == low
	})
}

// kept is what a text the output keeps as it is holds: each original but a word, and each URL credential and query
// value.
func (s *sweeper) kept(t string) []leftover {
	out := s.foundIn(t, func(string, replace.Found) bool { return true })
	for _, sp := range s.logins.urlSecrets(t) {
		out = append(out, leftover{t[sp[0]:sp[1]], identity.Secret, sp[0], nil})
	}
	return out
}

// found is each original in t but a word where that stays, member names and path segments included, and those a letter or digit
// touches, which the sweep leaves in place.
func (s *sweeper) found(t string) []leftover {
	whole := unescapedView(t).text
	return s.foundIn(t, func(text string, f replace.Found) bool {
		return stays(text, whole, f.Start, f.End)
	})
}

// foundIn is each original in t but a word where stays says so.
func (s *sweeper) foundIn(t string, stays func(string, replace.Found) bool) []leftover {
	var out []leftover
	for _, f := range s.by.Find(t) {
		if !s.isWord(f) || !stays(t, f) {
			out = append(out, s.leftover(t, f))
		}
	}
	return out
}

// stays says whether a word stays at [i, j) of t: it is all of the string, which is whole without its escapes, or a segment of a
// path.
func stays(t, whole string, i, j int) bool {
	return i == 0 && j == len(t) && (t == whole || unescapedView(t).text == whole) || pathSegment(t, i, j)
}

// gluedIn is what is found in t, a number as written, that is not likely to stand in one by chance.
func (s *sweeper) gluedIn(t string) []leftover {
	if len(t) < minGluedSecret {
		return nil
	}
	return slices.DeleteFunc(s.found(t), func(l leftover) bool {
		switch l.class {
		case identity.Secret:
			return len(l.text) < minGluedSecret
		case identity.MAC, identity.UUID:
			return false
		}
		return !mixed(l.text) && !longDigits(l.text)
	})
}

// minGluedSecret is the shortest secret of letters alone or digits alone that is reported where it is glued to other text.
const minGluedSecret = 6

// oneKind says whether text is all letters or all digits.
func oneKind(text string) bool {
	return strings.Trim(text, "0123456789") == "" ||
		!slices.ContainsFunc([]byte(text), func(c byte) bool { return !isLetter(c) })
}

// masks are the spans of t that a report showing t hides: each original where the sweep would take it, and each
// one glued that it reports.
func (s *sweeper) masks(t string) [][2]int {
	var out [][2]int
	for _, f := range s.by.Find(t) {
		out = append(out, [2]int{f.Start, f.End})
	}
	return out
}

// spans are masks, and wherever else the text of an original stands in t.
func (s *sweeper) spans(t string) [][2]int {
	if s.all == nil {
		texts := make([]string, 0, len(s.first)+len(s.secrets))
		for low := range s.first {
			texts = append(texts, low)
		}
		for low := range s.secrets {
			texts = append(texts, low)
		}
		s.all = textset.New(texts, false)
	}
	out := s.masks(t)
	s.all.Each(t, false, func(at, n, _ int) bool {
		out = append(out, [2]int{at, at + n})
		return true
	})
	return out
}

// strong are the secrets that no other text holds by chance, for a search of its own.
func (s *sweeper) strong() *credential.Scrub {
	out := &credential.Scrub{}
	for _, o := range s.known {
		if o.secret != "" && !o.word && len(o.secret) <= rules.MaxValue && !credential.IsCommon(o.secret) {
			out.Add(o.secret)
		}
	}
	return out
}
