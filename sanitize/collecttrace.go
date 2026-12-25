// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"encoding/base64"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/credential"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/trace"
)

func basicCred(v string) (user, pw string, ok bool) {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(v), " ")
	if !strings.EqualFold(scheme, "basic") {
		return "", "", false
	}
	d, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest))
	if err != nil {
		return "", "", false
	}
	return strings.Cut(string(d), ":")
}

// note takes v, held under name, as a secret of line k's request. Secrets count against the collector's bytes as
// originals do, each as at least minCharge bytes, which bounds their number too.
func (t *traceIn) note(c *collector, k int, name, v string) error {
	if v == "" || credential.Marked(v) {
		return nil
	}
	if key := (ownKey{k, v}); !t.owned[key] {
		t.owned[key] = true
		t.own[k] = append(t.own[k], v)
	}
	if t.all[v] {
		return nil
	}
	if c.bytes += max(len(v), minCharge); c.bytes > maxValueBytes {
		return errTooMany
	}
	t.all[v], t.under[v] = true, name
	switch {
	case strings.Trim(v, "0123456789") == "":
		t.forced = append(t.forced, v)
	case strong(v, c.vocab):
		c.secret(v)
	case tooCommon(v, c.vocab):
		t.common[v] = true
	}
	return nil
}

// minCharge is the least a secret counts against the collector's bytes: their cap over it is the cap on values.
const minCharge = maxValueBytes / maxValues

func account(c *collector, user string) error {
	if user == "" {
		return nil
	}
	return c.add(identity.Original{Class: identity.Account, Value: user})
}

// collectHeader takes a credential header's whole value as a secret, and each secret its form carries: a cookie's
// values, a scheme's credential, a Basic password. A challenge is read for its own secret parameters alone.
func collectHeader(c *collector, t *traceIn, k int, f trace.Field) error {
	name, v := string(f.Name), string(f.Value)
	if !secretHeader(c.set, name) {
		c.pairs(v)
		return c.header(name, v)
	}
	if credential.Marked(v) {
		return nil
	}
	// A cookie's value is redacted in its header; elsewhere only an echoed one is taken for an echo of it.
	cookie := strings.EqualFold(name, "Cookie") || strings.EqualFold(name, "Set-Cookie")
	for _, s := range append([]string{v}, credential.Secrets(name, v, c.set.CredentialHeaders())...) {
		if cookie && !echoed(s, c.vocab) {
			continue
		}
		if err := t.note(c, k, name, s); err != nil {
			return err
		}
	}
	if user, pw, ok := basicCred(v); ok {
		if err := t.note(c, k, name, pw); err != nil {
			return err
		}
		return account(c, user)
	}
	return nil
}

// credentials notes the credentials among fs, the fields of line k's request, as its secrets, and its users as accounts. A
// number is never a secret.
func (t *traceIn) credentials(c *collector, k int, fs []field) error {
	for _, f := range fs {
		var err error
		switch {
		case f.number:
		case f.kind == fieldAccount:
			err = account(c, f.value)
		case !f.open():
		case f.kind == fieldSetting:
			err = c.echoes(f.value)
		default:
			err = t.note(c, k, f.name, f.value)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// credService says whether a request's target, however written, is under the session or account service.
func credService(raw, templated string) bool {
	for _, p := range []string{raw, templated} {
		if i := strings.Index(p, "://"); i >= 0 {
			rest := p[i+3:]
			if j := strings.IndexByte(rest, '/'); j >= 0 {
				p = rest[j:]
			}
		}
		if u, err := url.PathUnescape(p); err == nil {
			p = u
		}
		for strings.Contains(p, "//") {
			p = strings.ReplaceAll(p, "//", "/")
		}
		p = strings.ToLower(p)
		if strings.HasPrefix(p, "/redfish/v1/sessionservice") || strings.HasPrefix(p, "/redfish/v1/accountservice") {
			return true
		}
	}
	return false
}

// pairs notes the credentials that a text of a trace tells by the names beside them, each to be swept elsewhere when
// strong.
func (c *collector) pairs(s string) {
	for _, p := range toldPairs(s) {
		c.secret(p.value)
	}
}

// typeOf is a body's media type: its Content-Type header, else the type its line records.
func typeOf(hs []trace.Field, b *trace.Body) string {
	for _, h := range hs {
		if strings.EqualFold(string(h.Name), "Content-Type") {
			return string(h.Value)
		}
	}
	if b != nil {
		return string(b.Type)
	}
	return ""
}

// collectSide collects what one sidecar of line k holds, decoded as the capture's bodies are; one coded in a way
// that is not read, or past the budget, holds nothing that can be read, and one that is not one JSON document is read
// piece by piece.
func collectSide(c *collector, set *rules.Set, t *traceIn, k int, l *trace.Line, sd side) error {
	raw, err := t.load(sd.file)
	if err != nil {
		return err
	}
	ob := c.budget.open(t.idx[sd.file], fieldPairs(sd.headers), raw)
	if ob.opaque {
		return nil
	}
	data := ob.plain
	if sd.resp && sd.part == 0 && t.cleared[k] {
		data = emptyMembers(leading(data))
	}
	if !sd.resp {
		fs := t.fieldsOf(t.attrs, l, sd, data)
		if err := t.credentials(c, k, fs); err != nil {
			return err
		}
		if !validJSON(data) && utf8.Valid(data) && credService(string(l.RawPath), string(l.Path)) {
			return t.note(c, k, "", string(data))
		}
		data = blanked(data, fs)
	}
	for n, pc := range piecesOf(sideType(l, sd), data) {
		var err error
		switch {
		case pc.lost:
		case pc.doc == nil:
			in := string(data[pc.start:pc.end])
			c.pairs(in)
			err = c.field(in)
		case sd.resp && verbatimBody(string(l.RawPath), pc.doc):
			err = c.given(pieceKey(t.idx[sd.file], n), pc.doc, set)
		default:
			if err = c.body(pieceKey(t.idx[sd.file], n), pc.doc, set); err != nil {
				return err
			}
			err = eachJSONString(pc.doc, func(s rules.Leaf) error {
				if !s.Name && !s.Number {
					c.pairs(rules.Unquote(pc.doc[s.Start:s.End]))
				}
				return nil
			})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// sideType is the media type of a sidecar of l.
func sideType(l *trace.Line, sd side) string {
	b := l.ReqBody
	switch {
	case sd.part > 0:
		b = nil
	case sd.resp:
		b = l.RespBody
	}
	return typeOf(sd.headers, b)
}

// fieldsOf are the fields of a sidecar of l's request.
func (t *traceIn) fieldsOf(a *attrIndex, l *trace.Line, sd side, data []byte) []field {
	name := ""
	for _, h := range sd.headers {
		if sd.part > 0 && strings.EqualFold(string(h.Name), "Content-Disposition") {
			name = partName(string(h.Value))
		}
	}
	return a.fields(name, sideType(l, sd), data, 0)
}

// lineTexts are a line's text fields and its header lists, the request's first.
func lineTexts(l *trace.Line) ([]trace.Text, []headerList) {
	texts := []trace.Text{l.Method, l.RawPath, l.RawQuery, l.Path, l.RespHeaders.Location, l.RespHeaders.RetryAfter,
		l.ReqHeaders.ContentType, trace.Text(l.Label)}
	for _, p := range l.Query {
		texts = append(texts, p.Name)
		if p.Value != nil {
			texts = append(texts, *p.Value)
		}
	}
	for _, b := range []*trace.Body{l.ReqBody, l.RespBody} {
		if b != nil {
			texts = append(texts, b.Type)
		}
	}
	return texts, headerLists(l)
}

// headerList is a header list of a line, and its place there.
type headerList struct {
	path   []string
	fields []trace.Field
}

func headerLists(l *trace.Line) []headerList {
	lists := []headerList{{[]string{"reqHeaderList"}, l.ReqHeaderList}, {[]string{"respHeaderList"}, l.RespHeaderList},
		{[]string{"trailers"}, l.Trailers}}
	for i, x := range l.Interim {
		lists = append(lists, headerList{[]string{"interim", strconv.Itoa(i), "headers"}, x.Headers})
	}
	for s, b := range []*trace.Body{l.ReqBody, l.RespBody} {
		if b == nil {
			continue
		}
		for i, p := range b.Parts {
			lists = append(lists, headerList{[]string{[]string{"reqBody", "respBody"}[s], "parts", strconv.Itoa(i), "headers"},
				p.Headers})
		}
	}
	return lists
}

// first is the first pass over the trace's sidecars, in reading order: it settles which coded ones are decoded, reads
// the attributes a registry answered types Password, and with dropLogs finds the log entries as a capture's are, by
// their answers' types. An entry's line is dropped, as is the line of an untyped answer a log entry collection names as
// a member, and a collection keeps no member.
func (t *traceIn) first(c *collector, dropLogs bool) error {
	members := map[string]bool{}
	var untyped []int
	for k, rec := range t.recs {
		if rec.Line == nil {
			continue
		}
		err := eachSide(rec.Line, func(sd side) error {
			raw, err := t.load(sd.file)
			if err != nil {
				return err
			}
			ob := c.budget.first(t.idx[sd.file], fieldPairs(sd.headers), raw)
			if !sd.resp || sd.part > 0 || ob.opaque {
				return nil
			}
			doc := leading(ob.plain)
			typ, _ := rules.TypeOf(doc)
			err = c.learn(typ, "trace/"+sd.file, string(rec.Line.RawPath), ob.plain)
			if err != nil || !dropLogs || doc == nil {
				return err
			}
			switch typ {
			case typeEntry:
				t.dropped[k] = true
			case typeEntries:
				t.cleared[k] = true
				return eachJSONString(doc, entryLeaf(members, doc))
			case "":
				untyped = append(untyped, k)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	c.budget.settled()
	for _, k := range untyped {
		if members[resource(string(t.recs[k].Line.RawPath))] {
			t.dropped[k] = true
		}
	}
	return nil
}

func collectTrace(c *collector, set *rules.Set, t *traceIn, dropLogs bool) error {
	t.common, t.under = map[string]bool{}, map[string]string{}
	t.own, t.owned, t.all = map[int][]string{}, map[ownKey]bool{}, map[string]bool{}
	t.dropped, t.cleared, t.attrs = map[int]bool{}, map[int]bool{}, c.attrIndex
	t.vocab = c.vocab
	if err := t.first(c, dropLogs); err != nil {
		return err
	}
	if err := c.host(t.header.Upstream); err != nil {
		return err
	}
	if err := c.field(t.header.Label, t.header.Proxy); err != nil {
		return err
	}
	for k, rec := range t.recs {
		if rec.Role != "" {
			if err := c.field(rec.Role); err != nil {
				return err
			}
			continue
		}
		l := rec.Line
		if l == nil || t.dropped[k] {
			continue
		}
		texts, lists := lineTexts(l)
		for _, s := range texts {
			c.pairs(string(s))
			if err := c.field(string(s)); err != nil {
				return err
			}
		}
		for _, hs := range lists {
			for _, f := range hs.fields {
				if err := collectHeader(c, t, k, f); err != nil {
					return err
				}
			}
		}
		if err := eachSide(l, func(sd side) error { return collectSide(c, set, t, k, l, sd) }); err != nil {
			return err
		}
	}
	for _, v := range t.forced {
		if err := c.add(identity.Original{Class: identity.Secret, Value: v}); err != nil {
			return err
		}
	}
	return c.addSecrets()
}

// secretsWin drops every original of another class that equals a secret, so a value that is both is only a secret,
// swept everywhere as any but a common one is, even where the path shield or a held value would keep a secret out. A line
// of a carried map so dropped is left out of the map's check and of the map written.
func secretsWin(c *collector, t *traceIn) error {
	secret := maps.Clone(t.all)
	for _, v := range c.secrets {
		secret[v] = true
	}
	both := map[string]bool{}
	keep := c.list[:0]
	moved := make(map[int]int, len(c.list))
	for i, o := range c.list {
		if o.Class != identity.Secret && secret[o.Value] {
			both[o.Value] = true
			continue
		}
		moved[i] = len(keep)
		keep = append(keep, o)
	}
	c.list = keep
	for i, at := range c.carriedAt {
		if to, ok := moved[at]; ok {
			c.carriedAt[i] = to
		} else {
			c.carriedAt[i] = -1
		}
	}
	var swept []string
	for _, v := range slices.Sorted(maps.Keys(secret)) {
		if t.common[v] && !both[v] {
			continue
		}
		// A string that the vocabulary's members hold too is still the credential.
		c.named[strings.ToLower(v)] = true
		if err := c.add(identity.Original{Class: identity.Secret, Value: v}); err != nil {
			return err
		}
		if strong(v, c.vocab) {
			swept = append(swept, v)
		}
	}
	t.strong = notations(swept)
	t.held = newMatcher(slices.Sorted(maps.Keys(t.common)), true)
	return nil
}
