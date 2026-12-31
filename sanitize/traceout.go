// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/trace"
)

// maxOwnBytes bounds the bytes of the secrets of a line, each of which takes some 200 of memory to look for.
const maxOwnBytes = 1 << 20

const zeroSum = "0000000000000000000000000000000000000000000000000000000000000000"

// ownSearch is the search for the secrets of a line. Most lines of a trace carry the same token, and to prepare the search for a
// long one takes longer than all else of a line.
type ownSearch struct {
	of    []string
	scrub *credential.Scrub
}

// ownSecrets finds the secrets of line k's request, whatever their strength, and in capital or small letters too. One too long
// to be looked for in every spelling is left to the sweep.
func (t *traceIn) ownSecrets(k int) (*credential.Scrub, error) {
	if t.last.scrub != nil && slices.Equal(t.last.of, t.own[k]) {
		return t.last.scrub, nil
	}
	s, bytes := &credential.Scrub{}, 0
	for _, v := range t.own[k] {
		if len(v) > rules.MaxValue {
			continue
		}
		if bytes += len(v); bytes > maxOwnBytes {
			return nil, errTraceSecrets
		}
		s.Add(v)
		s.Add(strings.ToUpper(v))
		s.Add(strings.ToLower(v))
	}
	t.last = ownSearch{t.own[k], s}
	return s, nil
}

// markers are the spans of the redactions s holds, which nothing is matched inside.
func markers(s string) [][2]int {
	var out [][2]int
	for at := 0; ; {
		i := strings.Index(s[at:], "<redacted:")
		if i < 0 {
			return out
		}
		i += at
		if n := credential.MarkedAt(s[i:]); n > 0 {
			out = append(out, [2]int{i, i + n})
			at = i + n
			continue
		}
		at = i + 1
	}
}

// blank is s with every strong secret, and each of own's, redacted wherever it stands.
func (t *traceIn) blank(own *credential.Scrub, s string) string {
	return scrubbed(own, scrubbed(t.strong, s))
}

// scrubbed is s with the secrets of by redacted, but for the redactions that it holds already.
func scrubbed(by *credential.Scrub, s string) string {
	if by == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range markers(s) {
		b.WriteString(by.String(s[last:m[0]]))
		b.WriteString(s[m[0]:m[1]])
		last = m[1]
	}
	b.WriteString(by.String(s[last:]))
	return b.String()
}

// tell notes each common secret that s, as written at a place, holds as a word, spelled as it was: it may be the word
// or the credential, so it stays, and a reader is told the name that held it.
func (t *traceIn) tell(w *written, at placeRef, s string) {
	var left []leftover
	marks := markers(s)
	t.held.Each(s, true, func(i, n, _ int) bool {
		if v := s[i : i+n]; t.common[v] && !overlaps(marks, i, i+n) {
			name := hidden
			if t.vocab.Has(t.under[v]) {
				name = t.under[v]
			}
			left = append(left, leftover{v, identity.Secret, i, []rules.Origin{{File: "trace", Property: name}}})
		}
		return true
	})
	w.note(at.file, at.path, at.index, left)
}

// sweepFields sweeps a header list of the record at at.
func sweepFields(p *plan, w *written, t *traceIn, c *collector, at placeRef, fs []trace.Field,
	own *credential.Scrub) []trace.Field {
	if fs == nil {
		return nil
	}
	out := make([]trace.Field, len(fs))
	for i, f := range fs {
		out[i].Name = f.Name
		w.note(at.file, []string{"headers", strconv.Itoa(i), "0"}, nil, p.sw.found(string(f.Name)))
		v := string(f.Value)
		switch {
		case credential.Marked(v):
			out[i].Value = f.Value
		case secretHeader(c.set, string(f.Name)), v != "" && numbersRequest(string(f.Name)), t.all[v]:
			out[i].Value = trace.Text(redaction(len(v)))
			w.redacted++
		default:
			name := string(f.Name)
			var stays bool
			if v, stays = p.headerMoment(name, v); stays {
				w.time(at, name, 1)
			}
			v, _ = p.own(v, c.logins.headerOriginals(c.set, name, v))
			settled := p.settledIn(name)
			r := p.text(w, at.file, nil, v, false)
			p.dates(w, at, name, r.text, r.spans(), true)
			settled()
			v = blankPairs(t.blank(own, r.text))
			out[i].Value = trace.Text(v)
			w.passed.header(at.file, name, v)
		}
	}
	return out
}

// settleDoc blanks a JSON document's secrets once the sweep is done: any one where it is a whole string or number, those
// own matches anywhere, member names and numbers included, and those a string tells by a name beside them; what a string
// still holds of the common ones is noted. prose says the document is one whose own words are public.
func (t *traceIn) settleDoc(w *written, at placeRef, doc []byte, own *credential.Scrub, prose bool) ([]byte, error) {
	out, _, err := rewriteStrings(doc, nil, nil, func(v string, path []string, index []bool, _ int, num bool) string {
		r := v
		if t.all[v] {
			r = redaction(len(v))
		} else {
			r = t.blank(own, v)
		}
		switch {
		case num && r != v:
			return `"` + r + `"`
		case !num && !prose:
			r = blankPairs(r)
			t.tell(w, at.below(path, index), r)
		}
		return r
	}, func(v string, _ []string, _ []bool) string { return t.blank(own, v) })
	return out, err
}

// settleText is settleDoc for text, or for bytes that are none.
func (t *traceIn) settleText(w *written, at placeRef, s string, own *credential.Scrub) string {
	s = blankPairs(t.blank(own, s))
	t.tell(w, at, s)
	return s
}

// sweepSide is one sidecar of line k swept, coded again as it was read; what is coded in a way that is not read, or past
// the budget, or cannot be read for what it holds is redacted.
func sweepSide(p *plan, w *written, c *collector, t *traceIn, k int, l *trace.Line, sd side,
	own *credential.Scrub) ([]byte, error) {
	raw, err := t.load(sd.file)
	if err != nil {
		return nil, err
	}
	name := "trace/" + sd.file
	ob := c.budget.open(t.idx[sd.file], fieldPairs(sd.headers), raw)
	if ob.opaque {
		w.opaque[name] = true
		return []byte(redacted(string(raw))), nil
	}
	data := ob.plain
	if sd.resp && sd.part == 0 && t.cleared[k] {
		data = emptyMembers(leading(data))
	}
	whole := validJSON(data)
	if !sd.resp {
		if !whole && credService(string(l.RawPath), string(l.Path)) {
			return ob.out(raw, []byte(redacted(string(data)))), nil
		}
		data = blankedAs(data, func(data []byte) []field { return t.fieldsOf(t.attrs, l, sd, data) })
	}
	pieces := piecesOf(sideType(l, sd), data)
	var out []byte
	for n, pc := range pieces {
		at := placeRef{file: name}
		if len(pieces) > 1 {
			at.path, at.index = []string{strconv.Itoa(n)}, []bool{true}
		}
		in := string(data[pc.start:pc.end])
		switch {
		case pc.lost:
			out = append(out, redacted(in)...)
		case pc.doc == nil:
			r := p.sw.sweep(in, false)
			w.swept(r, at)
			p.dates(w, at, "", r.text, r.spans(), true)
			out = append(out, t.settleText(w, at, r.text, own)...)
		default:
			// An answer served where registries and schemas are is one, whose prose is swept as prose.
			url := string(l.RawPath)
			told := c.about(pieceKey(t.idx[sd.file], n))
			unsettle := func() {}
			if sd.resp && verbatimBody(url, pc.doc) {
				unsettle = p.sw.settle()
			}
			doc, _, err := p.sweepDoc(w, docSweep{set: p.set, file: name, registry: sd.resp && verbatimURL(url),
				under: at, placed: told.placed, passwords: told.passwords, given: told.given}, pc.doc)
			unsettle()
			if err == nil {
				doc, err = t.settleDoc(w, at, doc, own, sd.resp && verbatimBody(url, pc.doc))
			}
			if err != nil {
				return nil, err
			}
			out = append(out, pc.write(doc)...)
		}
	}
	if !whole && sd.resp && errorPage(l.Status.Code, fieldPairs(sd.headers), len(data)) {
		w.pages[name] = true
		w.errorPages++
	}
	return ob.out(raw, out), nil
}

// redacted is s redacted whole, unless it is a redaction or empty.
func redacted(s string) string {
	if s == "" || credential.Marked(s) {
		return s
	}
	return redaction(len(s))
}

func writeTraceOut(p *plan, w *written, c *collector, t *traceIn, out string) error {
	const tf = "trace/trace.jsonl"
	t.strong = p.sw.strong()
	h := t.header
	// An input's stamp is another run's; this run stamps its own output only once it is clean.
	h.Sanitized = nil
	h.Start = p.moment(h.Start)
	h.Upstream = p.field(w, tf, nil, h.Upstream, false)
	h.Label = p.field(w, tf, nil, h.Label, false)
	if !marker.Ours(h.Proxy) {
		h.Proxy = p.field(w, tf, nil, h.Proxy, false)
	}
	w.passed.tell(tf, "label", h.Label)
	tw, err := trace.Create(out, h, 1<<40)
	if err != nil {
		return err
	}
	defer tw.Close()
	// Pseudonyms and redactions may be longer than what they stand for, so the output is held to twice what its
	// input was read under, as its read-back reads it, with room past that for the records a limit keeps back.
	tw.Limit(trace.Limits{Lines: 2*t.lim.Lines + 4, Bytes: 2*t.lim.Bytes + 1<<20, Cost: 2 * t.lim.Cost})
	if err := marker.Replace(filepath.Join(out, marker.Name), marker.Sanitize, trace.Format, h.Start); err != nil {
		return err
	}
	listed := map[string]bool{}
	said := map[string]bool{}
	for _, rec := range t.recs {
		if rec.Line != nil {
			conditions(said, fieldPairs(rec.Line.ReqHeaderList))
		}
	}
	defer func() { w.line = nil }()
	n := 1 // the header is the output's first record, as its scan counts them
	for k, rec := range t.recs {
		if rec.Line != nil && t.dropped[k] {
			if u := p.sw.str(pathOf(string(rec.Line.RawPath))); !listed[u] {
				listed[u] = true
				w.drops = append(w.drops, u)
			}
			continue
		}
		n++
		// A common secret is blanked whole and in its own answer; what may be an echo of it in another record is noted.
		at := placeRef{file: tf, path: []string{strconv.Itoa(n)}}
		w.line = at.path
		switch {
		case rec.Gap != nil:
			err = tw.Gap(*rec.Gap)
		case rec.Stop != nil:
			err = tw.Stop(*rec.Stop)
		case rec.Line == nil:
			role := t.settleText(w, at, p.field(w, tf, nil, rec.Role, false), nil)
			w.passed.tell(tf, "role", role)
			err = tw.Role(role)
		default:
			err = writeTraceLine(p, w, c, t, tw, k, *rec.Line, at, said)
		}
		if errors.Is(err, trace.ErrOver) {
			return errTraceLimit
		}
		if err != nil {
			return err
		}
	}
	return tw.Close()
}

// redactQuery is a query with every value redacted but the Redfish parameters', as the proxy records a query, and
// every bare token but theirs; bare are the tokens redacted.
func redactQuery(w *written, q string) (out string, bare map[string]bool) {
	parts := strings.Split(q, "&")
	for i, part := range parts {
		name, v, ok := strings.Cut(part, "=")
		switch {
		case part == "" || credential.Marked(v) || redfishParam(name):
			continue
		case !ok:
			if bare == nil {
				bare = map[string]bool{}
			}
			bare[part] = true
			parts[i] = redaction(len(part))
		case v == "":
			continue
		default:
			parts[i] = name + "=" + redaction(len(v))
		}
		w.redacted++
	}
	return strings.Join(parts, "&"), bare
}

// redfishParam says whether a query parameter's name, as written or escaped, is a Redfish one.
func redfishParam(name string) bool {
	if n, err := url.QueryUnescape(name); err == nil {
		name = n
	}
	return trace.RedfishParam(name)
}

// writeTraceLine writes line k swept, the record at at; said are the tags that the conditions of the trace's requests name.
func writeTraceLine(p *plan, w *written, c *collector, t *traceIn, tw *trace.Writer, k int, l trace.Line, at placeRef,
	said map[string]bool) error {
	const tf = "trace/trace.jsonl"
	orig := l
	own, err := t.ownSecrets(k)
	if err != nil {
		return err
	}
	sw := func(s trace.Text) trace.Text { return trace.Text(blankPairs(p.field(w, tf, nil, string(s), false))) }
	answer := func(s trace.Text) trace.Text { return trace.Text(t.blank(own, string(sw(s)))) }
	l.Label = string(sw(trace.Text(l.Label)))
	w.passed.tell(tf, "label", l.Label)
	query, bare := redactQuery(w, string(l.RawQuery))
	l.Method, l.Path, l.RawQuery = sw(l.Method), sw(l.Path), sw(trace.Text(query))
	if path, q, ok := strings.Cut(string(l.RawPath), "?"); ok {
		q, _ = redactQuery(w, q)
		l.RawPath = sw(trace.Text(path + "?" + q))
	} else {
		l.RawPath = sw(l.RawPath)
	}
	q := make([]trace.Param, len(l.Query))
	for i, pr := range l.Query {
		q[i] = trace.Param{Name: sw(pr.Name)}
		switch {
		case pr.Value == nil && bare[string(pr.Name)]:
			q[i].Name = trace.Text(redaction(len(pr.Name)))
			w.redacted++
		case pr.Value == nil:
		case redfishParam(string(pr.Name)):
			v := sw(*pr.Value)
			q[i].Value = &v
		default:
			v := trace.Text(redaction(len(*pr.Value)))
			q[i].Value = &v
			w.redacted++
		}
	}
	l.Query = q
	l.ReqHeaderList = sweepFields(p, w, t, c, at, l.ReqHeaderList, nil)
	l.RespHeaderList = sweepFields(p, w, t, c, at, l.RespHeaderList, own)
	headers := fieldPairs(orig.RespHeaderList)
	var plain []byte
	if b := orig.RespBody; b != nil && b.File != "" {
		raw, err := t.load(b.File)
		if err != nil {
			return err
		}
		plain = c.budget.open(t.idx[b.File], headers, raw).plain
	}
	drop, stays := p.staleTag(headers, said, plain)
	if stays {
		w.time(at, "ETag", 1)
	}
	if n := len(l.RespHeaderList); drop {
		l.RespHeaderList = slices.DeleteFunc(l.RespHeaderList, func(f trace.Field) bool {
			return strings.EqualFold(string(f.Name), "ETag")
		})
		l.RespHeaders.ETag = false
		w.untagged(pathOf(string(l.RawPath)), len(l.RespHeaderList) < n)
	}
	l.Trailers = sweepFields(p, w, t, c, at, l.Trailers, own)
	l.Interim = slices.Clone(l.Interim)
	for i, x := range l.Interim {
		l.Interim[i].Headers = sweepFields(p, w, t, c, at, x.Headers, own)
	}
	l.ReqHeaders.ContentType = sw(l.ReqHeaders.ContentType)
	// The list has it too, and tells of one that stays.
	retry, _ := p.headerMoment("Retry-After", string(l.RespHeaders.RetryAfter))
	settled := p.settledIn("Retry-After")
	l.RespHeaders.RetryAfter = answer(trace.Text(retry))
	settled()
	l.RespHeaders.Location = answer(l.RespHeaders.Location)
	for s, bp := range []**trace.Body{&l.ReqBody, &l.RespBody} {
		if *bp == nil {
			continue
		}
		b := **bp
		var echo *credential.Scrub // an answer's part may echo its request's secrets, as its headers may
		if s == 1 {
			echo = own
		}
		b.Parts = slices.Clone(b.Parts)
		for i, pt := range b.Parts {
			b.Parts[i].Headers = sweepFields(p, w, t, c, at, pt.Headers, echo)
			b.Parts[i].SHA256 = zeroSum
		}
		if b.Reason != "" {
			b.SHA256 = zeroSum
		}
		b.Type = sw(b.Type)
		if s == 1 {
			b.Type = answer(b.Type)
		}
		*bp = &b
	}
	err = eachSide(&orig, func(sd side) error {
		data, err := sweepSide(p, w, c, t, k, &orig, sd, own)
		if err != nil {
			return err
		}
		nb, err := tw.Put(sd.file, data)
		if err != nil {
			return err
		}
		if sd.part > 0 {
			body := l.ReqBody
			if sd.resp {
				body = l.RespBody
			}
			body.Parts[sd.part-1].Len, body.Parts[sd.part-1].SHA256 = nb.Len, nb.SHA256
			return nil
		}
		b, hs, n := l.ReqBody, l.ReqHeaderList, &l.ReqBytes
		if sd.resp {
			b, hs, n = l.RespBody, l.RespHeaderList, &l.RespBytes
		}
		delta := nb.Len - b.Stored
		for i, f := range hs {
			hs[i].Value = trace.Text(lengthNow(string(f.Name), string(f.Value), b.Len, b.Len+delta))
		}
		*n += delta
		if b.Truncated {
			b.Len, b.Stored, b.SHA256 = b.Len+delta, nb.Len, zeroSum
		} else {
			b.Len, b.Stored, b.SHA256 = nb.Len, nb.Stored, nb.SHA256
		}
		return nil
	})
	if err != nil {
		return err
	}
	texts, lists := lineTexts(&l)
	for _, hs := range lists {
		for _, f := range hs.fields {
			texts = append(texts, f.Value)
		}
	}
	for _, s := range texts {
		t.tell(w, at, string(s))
	}
	return tw.Add(l)
}
