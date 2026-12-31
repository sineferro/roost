// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"regexp"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redact/texturl"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
	"github.com/sineferro/roost/internal/rules"
)

// jsonScan reads one JSON document, a file of the tree or one line of one.
type jsonScan struct {
	s        *scanner
	file     string
	prefix   []string
	set      *rules.Set // the rules of a body, whose kept and review properties are exempt, or nil
	cred     *rules.Set // the rules that say which credentials are ruled, a body's set or a trace body's, or nil
	body     bool       // a body, not a line of a file of fixed fields
	verbatim bool
	registry bool
	request  bool // a request's body
	raw      bool // a verbatim document's, whatever its rule set
	piece    bool // one of several documents of a body, which prefix numbers
	trace    bool // a trace's, whose credentials are looked for by their place, ruled or not
	bios     bool // a capture's Bios body, whose attributes' values its registry may list
	only     *standIn
}

// ruledMatcher is the matcher of a finding of a name or an account under a member that names one, which is no pseudonym.
const ruledMatcher = "ruled"

// replaced says whether v holds what the sanitizer writes for a name or an account.
func replaced(v string) bool { return pseudonymIn.MatchString(v) || strings.Contains(v, "<redacted") }

var pseudonymIn = regexp.MustCompile(`(?i)\b(host|dom|user)-[0-9a-f]{8}`)

func (j *jsonScan) run(data []byte) error {
	var lastPtr, lastStr string
	// A hit comes before the string it is at.
	keepAt, reviewedAt, ruledAt, secretAt, skuAt := -1, -1, -1, -1, -1
	hit := func(h rules.Hit) {
		if j.trace && h.Kind == rules.Identify && h.Original.Class == identity.Secret {
			secretAt = h.Offset
		}
		if j.set == nil {
			return
		}
		if j.keptSKU(h) {
			skuAt = h.Offset
		}
		switch h.Kind {
		case rules.Keep:
			keepAt = h.Offset
		case rules.Review:
			if h.Offset >= 0 {
				reviewedAt = h.Offset
			}
			names, index := h.Names, h.Index
			if j.only != nil {
				names, index = j.only.w.path, j.only.w.index
			}
			j.s.review = append(j.s.review, reviewEntry{File: j.file, Pointer: pointerOf(j.s.show(j.file, names, index))})
		case rules.Identify:
			// A run judges by the forms of the pseudonyms alone, as verify has to, so that the two agree; a serial's has no
			// form of its own. In a verbatim document no rule has replaced it.
			o := h.Original
			if h.Offset >= 0 && facts.Named(o.Class) && !o.Image && !replaced(o.Value) && !j.s.opts.given.in(o.Value) {
				ruledAt = h.Offset
			}
		}
	}
	walk := j.set
	if walk == nil {
		walk = j.cred
	}
	var beside map[int]told
	if j.cred != nil {
		beside = j.s.told(data, j.raw, j.request)
	}
	schema := j.verbatim && schemaRoot(data)
	var values map[int]givenValue
	if j.body && j.only == nil {
		values = givenValues(data)
	}
	_, err := walk.Scan(data, false, hit, func(js rules.Leaf) error {
		if j.only != nil && js.Start != j.only.at {
			return nil
		}
		w := where{j.file, js.Names, js.Index}
		if len(j.prefix) > 0 {
			w.path = append(slices.Clone(j.prefix), js.Names...)
			w.index = nil
			if j.piece {
				w.index = append([]bool{true}, js.Index...)
			}
		}
		if j.only != nil {
			w = j.only.w
		}
		if v, ok := values[js.Start]; ok && beside[js.Start] != toldPassword {
			return j.given(where{w.file, slices.Clone(w.path), slices.Clone(w.index)}, v)
		}
		if js.Number {
			raw := string(data[js.Start:js.End])
			if j.cred != nil && !js.Ruled {
				if err := j.numberAt(w, js, raw, beside[js.Start], 0); err != nil {
					return err
				}
			}
			if !js.Ruled {
				j.numbers(js, raw)
			}
			// The shapes are a string's; a number is read for the denylist's words alone.
			return j.s.text(w, raw, textOpts{})
		}
		v := rules.Unquote(data[js.Start:js.End])
		o := textOpts{shapes: true, path: j.verbatim || strings.HasPrefix(v, "/") || strings.HasPrefix(v, "./"),
			registry: j.registry, unruled: j.raw}
		o.static = j.registry && staticText(js.Names, js.Index)
		if js.Name {
			// A body's member names are never rewritten; capture.json's host state keys are.
			o.static, o.raw = false, j.body
			j.names(js, v)
			return j.s.text(w, v, o)
		}
		if j.body && !j.verbatim {
			if note := unread(v, 0); note != "" {
				if err := j.s.add(w.file, w.path, w.index, 0, 0, "embedded", kindNotice, note); err != nil {
					return err
				}
			}
		}
		last := ""
		if len(js.Names) > 0 {
			last = js.Names[len(js.Names)-1]
		}
		if js.Start == ruledAt && (!schema || !defines(js.Names, js.Index)) {
			if err := j.s.add(w.file, w.path, w.index, 0, len(v), ruledMatcher, kindScan, hidden); err != nil {
				return err
			}
		}
		j.paths(js, v)
		if j.body && (js.Kept || js.Start == skuAt) {
			j.keeps(js, v)
		}
		if j.body && !js.Ruled {
			if _, document := embeddedJSON(v); !document {
				j.passes(js, v)
			}
		}
		if j.cred != nil && !js.Ruled && v != "" {
			found, err := j.credentialAt(w, js, v, beside[js.Start], 0)
			if err == nil && !found && !j.raw {
				err = j.embedded(w, js, v, 0, func(n int) int { return n })
			}
			if err != nil {
				return err
			}
		}
		if !j.raw {
			if err := j.placed(w, js, v, js.Start == secretAt); err != nil {
				return err
			}
		}
		// A body's pointer is never built for every string: a long member name would make that quadratic. The
		// other files are lines of fixed fields, whose pointer is built only where a header's name and value pair.
		var field []string
		full := ""
		if !j.body {
			field = lineField(j.prefix, js.Names)
			if j.file == "capture.json" || headerItem(field) {
				full = pointerOf(w.path)
			}
		}
		switch {
		case js.Start == keepAt:
			o.of = unitIn(promiseOf(js.Names, js.Index))
		case js.Start == reviewedAt:
			o.shapes = false
		case last == "ETag" || last == "@odata.etag" || full == "/tls/leafSha256" && j.file == "capture.json" ||
			j.file == "requests.jsonl" && slices.Equal(field, []string{"body", "sha256"}):
			o.shapes = false
		case last == "@odata.id" || last == "@odata.nextLink" || len(field) == 1 && linkFields[field[0]]:
			o.path = true
		case j.file == "requests.jsonl" && headerItem(field) && field[2] == "1" && lastPtr == full[:len(full)-1]+"0":
			n := strings.ToLower(lastStr)
			o.shapes = !etagNames[n]
			o.path = o.path || pathNames[n]
		}
		lastPtr, lastStr = full, v
		return j.s.text(w, v, o)
	})
	return err
}

// keptSKU says whether h is a SKU that the run kept, a part number beside it or not.
func (j *jsonScan) keptSKU(h rules.Hit) bool {
	return h.SKU && j.s.opts.products[productText(h.Original.Value)]
}

// placed records the credentials of string v that its place tells: v itself where a rule names it a secret, and those
// that stand in it beside a name, or as a URL's password.
func (j *jsonScan) placed(w where, js rules.Leaf, v string, secret bool) error {
	if secret && v != "" && !credential.Marked(v) {
		return j.s.addCred(w, memberOf(js.Names, js.Index), 0, len(v), placeNote(len(v)))
	}
	if !j.trace {
		// A capture's pointers and schema names stay as they are, and a string that is JSON is read by its own strings.
		if _, document := embeddedJSON(v); document || !readForPairs(js) {
			return nil
		}
	}
	return j.s.pairs(w, v, func(n int) int { return n })
}

// readForPairs says whether the sweep of a capture reads a string for the credentials that names in it tell of.
func readForPairs(js rules.Leaf) bool {
	last := js.Names[max(0, len(js.Names)-1):]
	return !slices.ContainsFunc(last, func(n string) bool {
		return n == "@odata.type" || n == "@odata.context" || n == "pointer"
	})
}

// pairs records the credentials that text tells by a name beside them, and the passwords of its URLs. at gives the offset in w's
// string of one in text.
func (s *scanner) pairs(w where, text string, at func(int) int) error {
	for _, p := range toldPairs(text) {
		if err := s.addCred(w, p.Name, at(p.Start), len(p.Value), placeNote(len(p.Value))); err != nil {
			return err
		}
	}
	for p := range s.opts.logins.urlParts(text) {
		if n := p.End - p.Start; p.Kind == texturl.Password && !credential.Marked(text[p.Start:p.End]) {
			if err := s.addCred(w, "", at(p.Start), n, placeNote(n)); err != nil {
				return err
			}
		}
	}
	return nil
}

// lineField is the field of a line file a string is at: the tokens of its pointer after the first, which must be a
// line's number; nil when it is not. A line's number is its prefix, or the pointer's first name when it has none.
func lineField(prefix, names []string) []string {
	switch {
	case len(prefix) == 0 && len(names) > 0 && digits(names[0]):
		return names[1:]
	case len(prefix) == 1 && digits(prefix[0]):
		return names
	}
	return nil
}

// headerItem says whether field is a header's name or value: reqHeaders or respHeaders, the header's index, then 0
// or 1.
func headerItem(field []string) bool {
	return len(field) == 3 && (field[0] == "reqHeaders" || field[0] == "respHeaders") && digits(field[1]) &&
		(field[2] == "0" || field[2] == "1")
}

// digits says whether s is a run of ASCII digits.
func digits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// credentialAt records a credential finding of string v at an offset in the string at w, and says whether it is one: one
// a registry gives as a password's value, or, outside a verbatim document, whose own words a member's name is not, one
// that is no redaction and that a credential's name holds, or an attribute of a Bios body that a registry types Password,
// or that is paired with a credential's name. beside is what the members beside v tell of it.
func (j *jsonScan) credentialAt(w where, js rules.Leaf, v string, beside told, at int) (bool, error) {
	name, ok := j.s.credential(js.Names, js.Index)
	note := ""
	switch {
	case beside == toldPassword:
		name, note = js.Names[len(js.Names)-1], credNote(false, len(v), true)
	case j.raw || credential.Marked(v):
		return false, nil
	case ok && secretLike(v):
		note = credNote(false, len(v), false)
		// A value the registry lists is a setting's word, not a credential; a reviewer is told why any other stood.
		if j.bios && len(js.Names) == 2 && js.Names[0] == "Attributes" && !js.Index[1] {
			why := j.s.unlisted(j.file, js.Names[1], v)
			if why == "" || why == noRegistry && beside == 0 && asksPassword(name, v) {
				return false, nil
			}
			note += "; " + why
		}
	case (beside == toldTyped || beside == toldUnder) && holdsWritten(v, 1):
		note = typedNote(false, len(v))
	case beside == toldPair && secretLike(v):
		note = pairNote(len(v))
	default:
		return false, nil
	}
	return true, j.s.addCred(w, name, at, len(v), note)
}

// numberAt is credentialAt for a number, as written; one of a password's attribute is a credential unless it is zero.
func (j *jsonScan) numberAt(w where, js rules.Leaf, raw string, beside told, at int) error {
	name, ok := j.s.credential(js.Names, js.Index)
	switch {
	case j.raw:
	case ok && secretNumber(name, raw):
		return j.s.addCred(w, name, at, len(raw), credNote(true, len(raw), false))
	case (beside == toldTyped || beside == toldUnder) && strings.ContainsAny(raw, "123456789"):
		return j.s.addCred(w, name, at, len(raw), typedNote(true, len(raw)))
	}
	return nil
}

// embedded records the credentials in the JSON document that v, the string outer in the string at w, holds, as deep as
// the sweep reads one: each value judged by its path in the document below outer's. at gives the offset in w's string of
// one in v.
func (j *jsonScan) embedded(w where, outer rules.Leaf, v string, depth int, at func(int) int) error {
	if depth >= maxEmbedded {
		return nil
	}
	doc, ok := embeddedJSON(v)
	if !ok {
		return nil
	}
	beside := j.s.told(doc, false, false)
	skuAt := -1
	hit := func(h rules.Hit) {
		if j.keptSKU(h) {
			skuAt = h.Offset
		}
	}
	_, err := j.cred.Scan(doc, false, hit, func(js rules.Leaf) error {
		if js.Kept || js.Start == skuAt {
			j.keeps(js, rules.Unquote(doc[js.Start:js.End]))
		}
		if js.Name {
			j.names(js, rules.Unquote(doc[js.Start:js.End]))
		}
		if js.Name || js.Ruled {
			return nil
		}
		raw, start := doc[js.Start:js.End], js.Start
		js.Names, js.Index = slices.Concat(outer.Names, js.Names), slices.Concat(outer.Index, js.Index)
		if js.Number {
			j.numbers(js, string(raw))
			return j.numberAt(w, js, string(raw), beside[start], at(start))
		}
		in, inner := rules.Unquote(raw), offsets{raw: raw}
		within := func(n int) int { return at(start + inner.of(n)) }
		j.paths(js, in)
		j.passes(js, in)
		found, err := j.credentialAt(w, js, in, beside[start], at(start+1))
		if err != nil || found {
			return err
		}
		if _, document := embeddedJSON(in); !j.trace && (!document || depth+1 >= maxEmbedded) {
			return j.s.pairs(w, in, within)
		}
		return j.embedded(w, js, in, depth+1, within)
	})
	return err
}

// unread is why a string that starts as JSON is not read as the sweep reads it: not JSON, or holding JSON
// deeper than is read; empty when it is read or holds no JSON.
func unread(v string, depth int) string {
	if !startsJSON(v) {
		return ""
	}
	// One copy for the whole document: a conversion for each of its strings takes quadratic time.
	b := []byte(v)
	n := depthOf(b)
	if n < 0 {
		return "the string starts as JSON but is not JSON: swept as text"
	}
	if depth >= maxEmbedded || n > maxNesting {
		return "the string holds JSON deeper than is read: swept as text"
	}
	note := ""
	_ = eachJSONString(b, func(s rules.Leaf) error {
		if note == "" && !s.Name && !s.Number {
			note = unread(rules.Unquote(b[s.Start:s.End]), depth+1)
		}
		return nil
	})
	return note
}
