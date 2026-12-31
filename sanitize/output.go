// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"context"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
)

type written struct {
	drops  []string
	etags  []string        // the URLs whose ETag was dropped, in order
	tagged map[string]bool // the same, to list each once
	types  map[string]int
	// kept are the originals the output holds where it must: in member names, pointers, numbers and the fields of
	// a fixed vocabulary.
	kept []keptText
	// keptOf counts the kept places of each original, by class and lower case, and keptAt holds those counted, a
	// place noted twice being one finding.
	keptOf map[[2]string]int
	keptAt map[keptPlace]bool
	// doubts are the texts that may be logins, and doubtsOf counts the places of each by its mark.
	doubts   []doubted
	doubtsOf map[string]int
	// words are the places of word originals, each replaced where it was classed.
	words []placeRef
	// times are the places of times that a shift leaves, by member, and line the record of a trace being written, which stands
	// for a field's own place.
	times []dated
	line  []string
	// redacted counts the credentials, query values and private keys redacted in place.
	redacted int
	// errorPages counts the small error pages swept as text.
	errorPages int
	// passed gathers what no rule knows for the report, nil for a sweep that has none.
	passed *passing
	// opaque are the body files written as they were read, coded, and pages the small error pages, each as the
	// input decided it, so the scan of the output follows the input.
	opaque, pages map[string]bool
}

// errorPage says whether an answer of n bytes decoded that is not JSON is a small error page, which is swept and scanned as
// text with no notice: a 4xx or 5xx status, a text type or none, and at most 4096 bytes.
func errorPage(status int, headers [][2]string, n int) bool {
	media, typed := "", false
	for _, h := range headers {
		if strings.EqualFold(h[0], "Content-Type") {
			media, _, _ = strings.Cut(h[1], ";")
			typed = true
		}
	}
	media = strings.ToLower(strings.TrimSpace(media))
	return status >= 400 && status <= 599 && (!typed || strings.HasPrefix(media, "text/")) && n <= 4096
}

// untagged lists the URL of an answer whose ETag went, if it did.
func (w *written) untagged(url string, gone bool) {
	if gone && !w.tagged[url] {
		if w.tagged == nil {
			w.tagged = map[string]bool{}
		}
		w.tagged[url] = true
		w.etags = append(w.etags, url)
	}
}

// placeRef is a place in a file: its path, and for a body which segments are array indexes.
type placeRef struct {
	file  string
	path  []string
	index []bool
}

// below is the place at path, a path of its caller's to reuse, in what stands at r.
func (r placeRef) below(path []string, index []bool) placeRef {
	return placeRef{r.file, slices.Concat(r.path, path), slices.Concat(r.index, index)}
}

// keptText is one original the output keeps: where it is, its offset in the string as written, its length as
// read, its class, whether it is in the member name its path ends in, and the rules that classed a secret.
type keptText struct {
	placeRef
	offset, length int
	class          string
	name           bool
	by             []rules.Origin
	// more says the finding counts the places of its original past maxKeptOf, this the first of them.
	more bool
	// checked says that the check of what the run wrote found it, by decoding the text from offset on.
	checked bool
}

// keptPlace is where a kept finding stands, as the scan tells findings apart.
type keptPlace struct {
	file, pointer string
	offset        int
	class         string
}

// maxKeptOf is the most kept places of one original found each as its own finding, so that a common one glued
// throughout a capture holds no more memory than this.
const maxKeptOf = 64

// note records what a sweep of a field left, each a finding at file and path.
func (w *written) note(file string, path []string, index []bool, left []leftover) {
	for _, l := range left {
		if l.class == identity.Timestamp {
			continue // dates lists it, with those that are no copy
		}
		of := [2]string{string(l.class), strings.ToLower(l.text)}
		if w.keptOf == nil {
			w.keptOf, w.keptAt = map[[2]string]int{}, map[keptPlace]bool{}
		}
		// Past the first maxKeptOf, the next place stands for the rest.
		at := keptPlace{file, pointerOf(path), l.at, string(l.class)}
		if w.keptOf[of] > maxKeptOf || w.keptAt[at] {
			continue
		}
		w.keptOf[of]++
		w.keptAt[at] = true
		ref := placeRef{file, slices.Clone(path), slices.Clone(index)}
		w.kept = append(w.kept, keptText{placeRef: ref, offset: l.at, length: len(l.text), class: string(l.class), by: l.by,
			more: w.keptOf[of] > maxKeptOf})
	}
}

// field is s swept, what the sweep kept or left noted at file and path, and a word in a URL, or a version's quad
// outside a version member, listed there. A credential that s tells by a name beside it is redacted.
func (p *plan) field(w *written, file string, path []string, s string, pointer bool) string {
	r := p.told(w, file, path, s, pointer)
	if w != nil {
		at := placeRef{file: file, path: path}
		if path == nil {
			at.path = w.line
		}
		p.dates(w, at, lastName(path, nil), r.text, r.spans(), false)
	}
	return r.text
}

// lastName is the last segment of a path that is no index, or empty: the member, or the field of a line.
func lastName(path []string, index []bool) string {
	for i := len(path) - 1; i >= 0; i-- {
		if i < len(index) && !index[i] || i >= len(index) && !digits(path[i]) {
			return path[i]
		}
	}
	return ""
}

// text is field, the times aside that the text still holds.
func (p *plan) text(w *written, file string, path []string, s string, pointer bool) swept {
	return p.noted(w, file, path, s, p.sw.sweep(s, pointer))
}

// told is text, the credentials aside that names in s tell of. A JSON pointer has none.
func (p *plan) told(w *written, file string, path []string, s string, pointer bool) swept {
	r := p.sw.sweep(s, pointer)
	if !pointer {
		r = r.withoutPairs()
	}
	return p.noted(w, file, path, s, r)
}

// noted is r, what the sweep made of s, with what it kept or left noted at file and path.
func (p *plan) noted(w *written, file string, path []string, s string, r swept) swept {
	at := placeRef{file, slices.Clone(path), nil}
	if w != nil {
		w.swept(r, at)
		if n := len(path); n > 0 && p.versionQuad(path[n-1], s) { //nolint:gosec // n is above 0
			w.words = append(w.words, at)
		}
	}
	return r
}

// swept records what the sweep of the text at a place did and left.
func (w *written) swept(r swept, at placeRef) {
	w.redacted += r.redacted
	w.note(at.file, at.path, at.index, r.places)
	w.doubt(at.file, at.path, at.index, r.doubts)
	w.reviewed(r, at)
}

// reviewed lists the place of a string whose URL held a word.
func (w *written) reviewed(r swept, at placeRef) {
	if r.word {
		w.words = append(w.words, at)
	}
}

// rawField is a header value or reason swept: one escaped, as a value that is not UTF-8 is written, is swept as
// its bytes and escaped again. It says whether the result is escaped. header names the header, and is empty for a reason.
func (p *plan) rawField(w *written, file string, path []string, header, s string, escaped bool) (string, bool) {
	raw, ok := capdir.UnescapeNonUTF8(s)
	if escaped = escaped && ok; escaped {
		s = raw
	}
	r := p.told(w, file, path, s, false)
	p.dates(w, placeRef{file: file, path: path}, header, r.text, r.spans(), header != "")
	if !escaped {
		return r.text, false
	}
	return capdir.EscapeNonUTF8(r.text)
}

func at(i int) string { return strconv.Itoa(i) }

var number = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// emptyMembers is a log entry collection with no members: its Members array empty and its count 0.
func emptyMembers(body []byte) []byte {
	d := jsonDecoder(body)
	if tok, err := d.ReadToken(); err != nil || tok.Kind() != '{' {
		return body
	}
	var out []byte
	last := 0
	for d.PeekKind() != '}' {
		name, err := d.ReadToken()
		if err != nil {
			return body
		}
		member := name.String()
		with, kind := "", d.PeekKind()
		switch {
		case member == "Members" && kind == '[':
			with = "[]"
		case member == "Members@odata.count" && kind == '0':
			with = "0"
		default:
			if err := d.SkipValue(); err != nil {
				return body
			}
			continue
		}
		v, err := d.ReadValue()
		if err != nil {
			return body
		}
		end := int(d.InputOffset())
		out = append(append(out, body[last:end-len(v)]...), with...)
		last = end
	}
	return append(out, body[last:]...)
}

// lengthNow is the value v of a header once its body of was bytes takes now. A length written with a sign or leading
// zeros counts as the number it reads as.
func lengthNow(name, v string, was, now int64) string {
	if n, err := strconv.ParseInt(v, 10, 64); strings.EqualFold(name, "Content-Length") && err == nil && n == was {
		return strconv.FormatInt(now, 10)
	}
	return v
}

// headers is a line's headers swept, with the indexes of the values still escaped. Each original in a header
// name, which is kept, is noted.
func (p *plan) headers(w *written, line int, field string, hs [][2]string, raw []int) ([][2]string, []int) {
	out := make([][2]string, len(hs))
	var still []int
	for i, h := range hs {
		w.note("requests.jsonl", []string{at(line), field, at(i), "0"}, nil, p.sw.found(h[0]))
		escaped := slices.Contains(raw, i)
		name := h[0]
		challenge := credential.Challenge(name)
		// A credential is never written as received, whatever recorded it; an empty one holds nothing. A challenge keeps
		// its schemes.
		if h[1] != "" && ((secretHeader(p.set, name) || numbersRequest(name)) && !challenge && !credential.Marked(h[1]) ||
			challenge && escaped) {
			n := len(h[1])
			if s, ok := capdir.UnescapeNonUTF8(h[1]); ok && escaped {
				n = len(s)
			}
			out[i] = [2]string{h[0], redaction(n)}
			w.redacted++
			continue
		}
		if challenge {
			// A challenge keeps its schemes and parameter names; the values, which may be bound to a session, go.
			v, n, _ := credential.RedactChallenge(name, h[1])
			w.redacted += n
			h[1] = v
		}
		place := []string{at(line), field, at(i), "1"}
		var named, stays bool
		if h[1], stays = p.headerMoment(name, h[1]); stays {
			w.time(placeRef{"requests.jsonl", place, nil}, name, 1)
		}
		if h[1], named = p.own(h[1], p.sw.logins.headerOriginals(p.set, name, h[1])); named {
			w.words = append(w.words, placeRef{"requests.jsonl", place, nil})
		}
		settled := p.settledIn(name)
		v, esc := p.rawField(w, "requests.jsonl", place, name, h[1], slices.Contains(raw, i))
		settled()
		out[i] = [2]string{h[0], v}
		if esc {
			still = append(still, i)
		}
	}
	return out, still
}

func (p *plan) keys(w *written, side string, m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		path := []string{"hostState", side, k}
		out[p.field(w, "capture.json", path, k, false)] = p.field(w, "capture.json", path, m[k], false)
	}
	return out
}

// opaqueValue stands for a distinguished name's value that is no string. It carries no length, unlike credential.Redaction,
// and its bytes are those of earlier sanitized output.
const opaqueValue = "<redacted>"

// dn rebuilds a distinguished name from its attributes, each type and value swept, what the sweep of a type leaves
// noted at capture.json's tls member name in w, when given; a hex value that is no string is redacted.
func (p *plan) dn(w *written, name, s string) string {
	var b strings.Builder
	var left []leftover
	// A subject that is no distinguished name is all type.
	for _, a := range parseDN(s) {
		typ := p.sw.sweep(a.typ, false)
		for _, l := range typ.places {
			left = append(left, leftover{l.text, l.class, b.Len() + l.at, l.by})
		}
		b.WriteString(typ.text + "=")
		// A value is collected whole, so its sweep leaves nothing.
		v, word := p.words[identity.Original{Class: identity.Name, Value: a.value}]
		if !word {
			r := p.sw.sweep(a.value, false)
			if v = r.text; w != nil {
				w.doubt("capture.json", []string{"tls", name}, nil, r.doubts)
			}
		}
		if a.opaque {
			v = opaqueValue
		}
		b.WriteString(escapeDN(v) + a.sep)
	}
	if w != nil {
		w.note("capture.json", []string{"tls", name}, nil, left)
	}
	return b.String()
}

// capture is capture.json as the output holds it; what its sweep keeps is noted in w, when given. A stamp of the input's is of
// another run, and an output is stamped once its scan finds nothing.
func (p *plan) capture(c capdir.Capture, w *written) capdir.Capture {
	c.Sanitized = nil
	c.Start, c.End = p.moment(c.Start), p.moment(c.End)
	if p.shift != 0 {
		c.Skew = nil // of a clock that was never set, it is the time of the run
	}
	c.Runs = slices.Clone(c.Runs)
	for i := range c.Runs {
		c.Runs[i].Start = p.moment(c.Runs[i].Start)
	}
	if host := rules.Host(c.Target); host != "" {
		if r, ok := p.words[identity.Original{Class: identity.Name, Value: host}]; ok {
			_, rest, ok := strings.Cut(c.Target, "://")
			if !ok {
				rest = c.Target
			}
			c.Target = c.Target[:len(c.Target)-len(rest)] + strings.Replace(rest, host, r, 1)
		}
	}
	for _, f := range []struct {
		path []string
		v    *string
	}{{[]string{"target"}, &c.Target}, {[]string{"note"}, &c.Note}, {[]string{"platformId"}, &c.PlatformID},
		{[]string{"role"}, &c.Role}, {[]string{"family"}, &c.Family}, {[]string{"auth"}, &c.Auth},
		{[]string{"tls", "version"}, &c.TLS.Version}, {[]string{"tls", "cipher"}, &c.TLS.Cipher}} {
		*f.v = p.field(w, "capture.json", f.path, *f.v, false)
	}
	if !marker.Ours(c.Tool) {
		c.Tool = p.field(w, "capture.json", []string{"tool"}, c.Tool, false)
	}
	// The note is an operator's free text, which no rule reads.
	if w != nil && c.Note != "" {
		w.words = append(w.words, placeRef{file: "capture.json", path: []string{"note"}})
	}
	if w != nil {
		w.passed.tell("capture.json", "note", c.Note)
		w.passed.tell("capture.json", "platformId", c.PlatformID)
	}
	c.States = slices.Clone(c.States)
	for i := range c.States {
		c.States[i] = p.field(w, "capture.json", []string{"states", at(i)}, c.States[i], false)
	}
	c.Unit = p.field(w, "capture.json", []string{"unit"}, c.Unit, false)
	c.Only = slices.Clone(c.Only)
	for i := range c.Only {
		c.Only[i] = p.field(w, "capture.json", []string{"only", at(i)}, c.Only[i], false)
	}
	c.HostState.Start, c.HostState.End = p.keys(w, "start", c.HostState.Start), p.keys(w, "end", c.HostState.End)
	c.Caps = slices.Clone(c.Caps)
	for i := range c.Caps {
		c.Caps[i].Collection = p.field(w, "capture.json", []string{"caps", at(i), "collection"}, c.Caps[i].Collection, false)
	}
	if p.leaf != "" && p.subject != "" {
		c.TLS.Subject, c.TLS.Issuer = p.subject, p.issuer
	} else {
		c.TLS.Subject, c.TLS.Issuer = p.dn(w, "subject", c.TLS.Subject), p.dn(w, "issuer", c.TLS.Issuer)
	}
	if p.leaf != "" {
		c.TLS.LeafSHA256 = p.leaf
	}
	return c
}

// resource is the resource a URL names: its path, a trailing slash aside.
func resource(url string) string { return strings.TrimSuffix(pathOf(url), "/") }

// docSweep is how the sweep takes one JSON document.
type docSweep struct {
	set  *rules.Set
	file string
	// verbatim says the document is a registry or schema, and registry that it is served where they are, whose prose is
	// swept as prose.
	verbatim, registry bool
	// depth is how many strings the document is within, and outer the place, in the file, of the outermost.
	depth      int
	outer      []string
	outerIndex []bool
	// under is the place of the document in its file, where that holds more than the one.
	under placeRef
	// placed are the originals collected at its classed strings, by offset, each of which the sweep must replace there, or
	// it is kept; passwords are the offsets of strings redacted whole.
	placed    map[int][]identity.Original
	passwords map[int]bool
	given     map[int]collected // what is told of the values it gives of attributes, by offset
	// only is the offset of the one value to sweep, 0 for all.
	only int
	// pairs says that a credential which a string tells by a name beside it is redacted. A trace's go once its lines' own are.
	pairs bool
}

// sweepDoc is a JSON body with every string value and number swept. The body's member names and the type
// annotations, which name the schema, are never rewritten; each original in one, or in a path segment that names
// a member, or left after the sweep, is noted. A number swept to what is no number stays, and is noted; so does
// every number of a verbatim document, which is never rewritten. An original inside a longer number is noted
// as one glued in a string is. A word is replaced where a rule classed it alone, a number too
// short to draw by 0, as each element of an array of bytes that spells an original is, and a string that holds JSON, two
// documents deep, is swept value by value and name by name.
func (p *plan) sweepDoc(w *written, d docSweep, body []byte) ([]byte, int, error) {
	// A hit comes before the string it is at, so the last one read is the only one a string can have.
	var hit func(rules.Hit)
	var read *rules.Set // the rules, when a hit is wanted
	classedAt, reviewedAt, unshiftedAt, roughAt := -1, -1, -1, -1
	var classedTo func(string) string
	if !d.verbatim {
		read = d.set
		hit = func(h rules.Hit) {
			if h.Kind == rules.Rough {
				roughAt = h.Offset
			}
			if h.Kind != rules.Identify || h.Offset < 0 || h.Original.Value == "" {
				return
			}
			if o := p.sw.logins.asRead(h.Original); p.words[o] != "" {
				classedAt, classedTo = h.Offset, func(string) string { return p.words[o] }
				if o.Class == identity.Serial {
					classedTo = func(v string) string { return strings.Replace(v, o.Value, p.words[o], 1) }
				}
			} else if p.wordParts[o] {
				reviewedAt = h.Offset
			} else if p.unshifted[o] {
				unshiftedAt = h.Offset
			}
		}
	}
	var values map[int]givenValue
	if d.depth == 0 {
		values = givenValues(body)
	}
	var spelled, first map[int]bool
	if !d.verbatim {
		spelled, first = p.sw.byteArrays(body)
	}
	return rewriteStrings(body, read, hit, func(v string, path []string, index []bool, at int, num bool) string {
		if d.only > 0 && at != d.only {
			return v
		}
		member := memberOf(path, index)
		if p.shift != 0 && setByPerson(path, index) {
			defer p.sw.settle()()
		}
		common := !num && !d.verbatim && p.common[strings.ToLower(v)] && credMember(member)
		if d.depth > 0 {
			path, index = d.outer, d.outerIndex
		} else if len(d.under.path) > 0 {
			at := d.under.below(path, index)
			path, index = at.path, at.index
		}
		if g, ok := values[at]; ok {
			if r, err := p.given(w, d, g, at, path, index); err == nil {
				return r
			}
		}
		if n := len(path); n > 0 && path[n-1] == "@odata.type" {
			w.note(d.file, path, index, p.sw.kept(v))
			return v
		}
		if n := len(path); n > 0 && path[n-1] == "@odata.context" {
			// The context names the schema, so only its URL's credentials and query values go.
			r := p.sw.inURLs(v)
			w.redacted += r.redacted
			w.note(d.file, path, index, p.sw.found(r.text))
			w.doubt(d.file, path, index, r.doubts)
			return r.text
		}
		if n := len(path); n > 0 && path[n-1] == "Model" && !num && p.vendor != nil && p.vendor(strings.ToLower(v)) {
			return v
		}
		if d.passwords[at] || common {
			w.redacted++
			return redaction(len(v))
		}
		if at == classedAt && !num {
			w.words = append(w.words, placeRef{d.file, slices.Clone(path), slices.Clone(index)})
			return classedTo(v)
		}
		if !num && p.sw.confirmed(v, path) {
			w.redacted++
			return redaction(len(v))
		}
		if at == roughAt && num {
			w.words = append(w.words, placeRef{d.file, slices.Clone(path), slices.Clone(index)})
			return "0"
		}
		if at == reviewedAt {
			w.words = append(w.words, placeRef{d.file, slices.Clone(path), slices.Clone(index)})
		}
		here := placeRef{d.file, path, index}
		if spelled[at] {
			if first[at] {
				w.redacted++
				w.words = append(w.words, placeRef{d.file, slices.Clone(path), slices.Clone(index)})
			}
			if num {
				return "0"
			}
			return redaction(len(v))
		}
		if at == unshiftedAt {
			w.time(here, member, 1)
		}
		if len(d.placed[at]) == 0 {
			moved, stays := p.memberMoment(member, v)
			if moved != v {
				return moved
			}
			if stays {
				w.time(here, member, 1)
			}
		}
		if num {
			if moved, ok := p.copied(v); ok {
				return moved
			}
			p.dates(w, here, member, v, nil, namesTime(member))
		}
		// A classed value is replaced whole, whatever it holds.
		if d.depth < maxEmbedded && !d.verbatim && !num && len(d.placed[at]) == 0 {
			if inner, ok := embeddedJSON(v); ok {
				// What the document keeps is noted where it stands in the string, by the string's own sweep where the
				// document spells it as it is.
				in := &written{}
				if out, _, err := p.sweepDoc(in, docSweep{set: d.set, file: d.file, depth: d.depth + 1, outer: path,
					outerIndex: index, pairs: d.pairs}, inner); err == nil {
					settled := p.sw.settle()
					r := p.sw.sweep(string(out), false)
					settled()
					w.redacted += in.redacted + r.redacted
					for _, d := range in.doubts {
						w.doubt(d.file, d.path, d.index, []doubt{d.doubt})
					}
					w.doubt(d.file, path, index, r.doubts)
					w.words = append(w.words, in.words...)
					for _, t := range in.times {
						w.time(t.placeRef, t.what, t.count)
					}
					w.note(d.file, path, index, r.places)
					if len(in.kept) > 0 {
						if held, ok := p.held(r.text, d.depth); ok {
							w.note(d.file, path, index, held)
						} else {
							w.kept = append(w.kept, in.kept...)
						}
					}
					w.reviewed(r, placeRef{d.file, slices.Clone(path), slices.Clone(index)})
					return r.text
				}
			}
		}
		if num && !p.numbers[v] {
			left := []leftover{{v, identity.Serial, 0, nil}}
			if !p.tokens[v] {
				left = p.sw.gluedIn(v)
			}
			w.note(d.file, path, index, left)
			return v
		}
		r := p.sw.sweepIn(v, false, !num, d.registry && d.depth == 0 && !num && staticText(path, index))
		if d.pairs && !num {
			r = r.withoutPairs()
		}
		w.redacted += r.redacted
		if num && r.text != v && (d.verbatim || !number.MatchString(r.text)) {
			w.note(d.file, path, index, []leftover{{v, identity.Serial, 0, nil}})
			return v
		}
		w.note(d.file, path, index, r.places)
		w.doubt(d.file, path, index, r.doubts)
		if n := len(path); n > 0 && !num && p.versionQuad(path[n-1], v) {
			w.words = append(w.words, placeRef{d.file, slices.Clone(path), slices.Clone(index)})
		}
		var read, low string
		if len(d.placed[at]) > 0 {
			read, low = strings.ToLower(p.sw.logins.inPlace(v)), strings.ToLower(v)
		}
		for _, o := range d.placed[at] {
			// An original is held as written or as read once its query values are redacted.
			if ov := strings.ToLower(o.Value); (strings.Contains(read, ov) || strings.Contains(low, ov)) &&
				!p.sw.replaced(r, o.Value) {
				w.note(d.file, path, index, []leftover{{o.Value, o.Class, 0, nil}})
			}
		}
		w.reviewed(r, placeRef{d.file, slices.Clone(path), slices.Clone(index)})
		p.dates(w, here, member, r.text, r.spans(), namesTime(member))
		return r.text
	}, func(name string, path []string, index []bool) string {
		if d.only > 0 {
			return name
		}
		if d.depth == 0 {
			from, at := len(w.kept), d.under.below(path, index)
			w.note(d.file, at.path, at.index, p.sw.kept(name))
			p.dates(w, placeRef{d.file, at.path, at.index}, "a name", name, nil, false)
			for i := from; i < len(w.kept); i++ {
				w.kept[i].name = true
			}
			return name
		}
		// Nothing points into a string, so an embedded document's names are swept as its values are.
		r := p.sw.sweep(name, false)
		w.redacted += r.redacted
		w.note(d.file, d.outer, d.outerIndex, r.places)
		w.doubt(d.file, d.outer, d.outerIndex, r.doubts)
		return r.text
	})
}

// held is what the strings of the document that text holds keep, as a reader of the document has them, each at its place in
// text. It says whether text still reads as a document.
func (p *plan) held(text string, depth int) ([]leftover, bool) {
	doc, ok := embeddedJSON(text)
	if !ok {
		return nil, false
	}
	var out []leftover
	_, err := (*rules.Set)(nil).Scan(doc, false, nil, func(s rules.Leaf) error {
		if s.Number {
			return nil // written one way only, so the text's own sweep finds it
		}
		raw := doc[s.Start:s.End]
		v := rules.Unquote(raw)
		left := p.sw.sweep(v, false).places
		if depth+1 < maxEmbedded {
			deeper, _ := p.held(v, depth+1)
			left = append(left, deeper...)
		}
		in := offsets{raw: raw}
		for _, l := range left {
			l.at = s.Start + in.of(l.at)
			out = append(out, l)
		}
		return nil
	})
	return out, err == nil
}

// offsets gives where in raw, a JSON string with its quotes, what stands n bytes into the string it reads as is. It goes on
// from the last place asked for, so asking for each in turn reads raw once.
type offsets struct {
	raw   []byte
	at, n int
}

func (o *offsets) of(n int) int {
	if o.at == 0 || n < o.n {
		o.at, o.n = 1, 0
	}
	from := o.at
	for o.n < n && o.at < len(o.raw)-1 {
		size, read := 1, 1
		if o.raw[o.at] == '\\' {
			size = 2
			if o.raw[o.at+1] == 'u' {
				size = 6
				if r, err := strconv.ParseUint(string(o.raw[o.at+2:o.at+6]), 16, 32); err == nil && r >= 0xd800 && r < 0xdc00 &&
					bytes.HasPrefix(o.raw[o.at+6:], []byte(`\u`)) {
					size = 12
				}
				read = len(rules.Unquote(slices.Concat([]byte{'"'}, o.raw[o.at:o.at+size], []byte{'"'})))
			}
		}
		o.at, o.n = o.at+size, o.n+read
	}
	counted("offsets", o.at-from)
	return o.at
}

// sweptBody is request i's body, read from data, as the output holds it decoded, ETags aside, and the body as read.
func (p *plan) sweptBody(res *written, c *collector, i int, r capdir.Request, data []byte) ([]byte, opened, error) {
	ob := c.budget.open(i, r.RespHeaders, data)
	body, told := ob.plain, c.about(i)
	if told.verbatim {
		defer p.sw.settle()()
	}
	switch {
	case ob.opaque:
		return body, ob, nil
	case !validJSON(body):
		take := p.told
		if told.verbatim {
			take = p.text
		}
		t := take(res, r.Body.File, nil, string(body), false)
		p.dates(res, placeRef{file: r.Body.File}, "", t.text, t.spans(), true)
		return []byte(t.text), ob, nil
	}
	b := body
	if told.cleared {
		b = emptyMembers(b)
	}
	set := c.set.For(r.URL, c.oem)
	nb, changed, err := p.sweepDoc(res, docSweep{set: set, file: r.Body.File, verbatim: told.verbatim,
		registry: told.verbatim && verbatimURL(r.URL), placed: told.placed, passwords: told.passwords,
		given: told.given, pairs: !told.verbatim}, b)
	if err != nil {
		return nil, ob, err
	}
	if t := told.typ; t != "" && changed > 0 {
		res.types[t] += changed
	}
	return nb, ob, nil
}

// write makes the output directory's files from the input, swept, and returns what it dropped and changed; passed gathers
// what no rule knows.
func write(ctx context.Context, out string, mark []byte, d *capdir.Dir, c *collector, p *plan, e *etagDrop,
	passed *passing) (*written, error) {
	res := &written{types: map[string]int{}, tagged: map[string]bool{}, opaque: map[string]bool{}, pages: map[string]bool{},
		passed: passed}
	w, err := capdir.CreateCarrying(out, p.marked(mark), p.capture(d.Capture, res))
	if err != nil {
		return nil, err
	}
	droppedURLs, clearedURLs, listed := map[string]bool{}, map[string]bool{}, map[string]bool{}
	said := map[string]bool{}
	for _, r := range d.Requests {
		conditions(said, r.ReqHeaders)
	}
	line := 0
	for i, r := range d.Requests {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		told := c.about(i)
		if told.dropped {
			droppedURLs[resource(r.URL)] = true
			if u := p.sw.str(r.URL); !listed[u] {
				listed[u] = true
				res.drops = append(res.drops, u)
			}
			continue
		}
		if told.cleared {
			clearedURLs[resource(r.URL)] = true
		}
		n := r
		f := func(name, v string) string { return p.field(res, "requests.jsonl", []string{at(line), name}, v, false) }
		n.URL, n.From, n.Error = f("url", r.URL), f("from", r.From), f("error", r.Error)
		n.Reason, n.RawReason = p.rawField(res, "requests.jsonl", []string{at(line), "reason"}, "", r.Reason, r.RawReason)
		n.ReqHeaders, _ = p.headers(res, line, "reqHeaders", r.ReqHeaders, nil)
		n.RespHeaders, n.RawHeaders = p.headers(res, line, "respHeaders", r.RespHeaders, r.RawHeaders)
		if e.on {
			for k, h := range r.ReqHeaders {
				if conditional(h[0]) && e.has(h[1]) {
					n.ReqHeaders[k][1] = redaction(len(h[1]))
					res.redacted++
				}
			}
		}
		n.Body = nil
		drops, opaque, page := false, false, false
		var nb, plain []byte
		var members []string
		if r.Body != nil {
			data, err := d.Body(r)
			if err != nil {
				return nil, err
			}
			var ob opened
			if nb, ob, err = p.sweptBody(res, c, i, r, data); err != nil {
				return nil, err
			}
			if page = !ob.opaque && !validJSON(ob.plain) && errorPage(r.Status, r.RespHeaders, len(ob.plain)); page {
				res.errorPages++
			}
			opaque, plain = ob.opaque, ob.plain
			nb, drops, members = e.body(i, ob.opaque, ob.plain, nb)
			if nb = ob.out(data, nb); !bytes.Equal(nb, data) {
				for k, h := range n.RespHeaders {
					n.RespHeaders[k][1] = lengthNow(h[0], h[1], int64(len(data)), int64(len(nb)))
				}
			}
		}
		if e.on {
			isETag := func(k int) bool {
				return strings.EqualFold(r.RespHeaders[k][0], "ETag") && (drops || e.has(r.RespHeaders[k][1]))
			}
			for k := range r.RespHeaders {
				if v := r.RespHeaders[k][1]; isETag(k) && !e.has(v) && entityTags(v) != nil {
					return nil, errUntagged
				}
			}
			hs, raw, any := withoutHeaders(n.RespHeaders, n.RawHeaders, isETag)
			n.RespHeaders, n.RawHeaders = hs, raw
			res.untagged(n.URL, any || members != nil)
		}
		drop, stays := p.staleTag(r.RespHeaders, said, plain)
		if drop {
			var gone bool
			n.RespHeaders, n.RawHeaders, gone = withoutHeaders(n.RespHeaders, n.RawHeaders, func(k int) bool {
				return strings.EqualFold(n.RespHeaders[k][0], "ETag")
			})
			res.untagged(n.URL, gone)
		}
		for k, h := range n.RespHeaders {
			if stays && strings.EqualFold(h[0], "ETag") {
				res.time(placeRef{file: "requests.jsonl", path: []string{at(line), "respHeaders", at(k), "1"}}, h[0], 1)
			}
		}
		if r.Body != nil {
			step("write", "")
			if n.Body, err = w.Body(r.Seq, n.RespHeaders, bytes.NewReader(nb)); err != nil {
				return nil, err
			}
			n.Body.Coding = r.Body.Coding // one of the format's words, which tells nothing of the unit
			res.opaque[n.Body.File], res.pages[n.Body.File] = opaque, page
		}
		for _, h := range slices.Concat(n.ReqHeaders, n.RespHeaders) {
			res.passed.header("requests.jsonl", h[0], h[1])
		}
		if err := w.Add(n); err != nil {
			return nil, err
		}
		line++
	}
	of := func(u string, urls map[string]bool) bool { return urls[resource(u)] }
	line = 0
	err = d.EachLink(func(l capdir.Link) error {
		if of(l.From, droppedURLs) || of(l.Key, droppedURLs) || of(l.From, clearedURLs) &&
			(l.Pointer == "/Members" || strings.HasPrefix(l.Pointer, "/Members/")) {
			return nil
		}
		n := l
		f := func(name, v string, pointer bool) string {
			return p.field(res, "links.jsonl", []string{at(line), name}, v, pointer)
		}
		n.From, n.Key = f("from", l.From, false), f("key", l.Key, false)
		n.Pointer, n.Raw = f("pointer", l.Pointer, true), f("raw", l.Raw, false)
		line++
		return w.AddLink(n)
	})
	if err != nil {
		return nil, err
	}
	for k, pr := range d.Probes {
		pr.Target = p.field(res, "probes.jsonl", []string{at(k), "target"}, pr.Target, false)
		if err := w.AddProbe(pr); err != nil {
			return nil, err
		}
	}
	v := d.Volatile
	v.Resources = nil
	for _, r := range d.Volatile.Resources {
		if of(r.URL, droppedURLs) {
			continue
		}
		k := at(len(v.Resources))
		r.URL = p.field(res, "volatile.json", []string{"resources", k, "url"}, r.URL, false)
		// A reason is a word of the format's own vocabulary, so one equal to an original stays and is noted.
		res.note("volatile.json", []string{"resources", k, "reason"}, nil, p.sw.found(r.Reason))
		r.Changes = slices.Clone(r.Changes)
		for i := range r.Changes {
			r.Changes[i].Pointer = p.field(res, "volatile.json", []string{"resources", k, "changes", at(i), "pointer"},
				r.Changes[i].Pointer, true)
		}
		v.Resources = append(v.Resources, r)
	}
	if err := w.Volatile(v); err != nil {
		return nil, err
	}
	return res, w.Close(p.capture(d.Capture, nil))
}
