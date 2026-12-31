// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sineferro/libhootl/redact/textset"
	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
	"github.com/sineferro/roost/program/version"
)

// scanTree is the residual scan of the capture directory at dir, opened as at names under lim. set gives the
// properties that hold no identifier.
func scanTree(ctx context.Context, dir string, lim limits, at string, set *rules.Set, opts scanOptions) (*scanResult, error) {
	d, done, err := openDir(dir, lim, at)
	if err != nil {
		return nil, err
	}
	defer done()
	opts.most = capdir.BodyLimit(d.Capture, lim.body)
	return scanDir(ctx, d, set, opts)
}

// scanDir is scanTree of a capture directory open, on disk or in memory.
func scanDir(ctx context.Context, d *capdir.Dir, set *rules.Set, opts scanOptions) (*scanResult, error) {
	s, err := newScanner(opts)
	if err != nil {
		return nil, err
	}
	body := func(r capdir.Request) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if int64(r.Body.Len) > opts.most {
			return nil, capdir.ErrLimit
		}
		return d.Body(r)
	}
	bodies := map[string]bool{}
	for i, r := range d.Requests {
		if r.Body == nil || bodies[r.Body.File] {
			continue
		}
		bodies[r.Body.File] = true
		raw, err := body(r)
		if err != nil {
			return nil, err
		}
		ob := s.budget.first(i, r.RespHeaders, raw)
		data := ob.plain
		json := validJSON(data)
		var leaves []func(rules.Leaf) error
		typ, _ := rules.TypeOf(data)
		if json && !ob.opaque {
			leaves = append(leaves, s.guards.leaf(typ, data), oemLeaf(s.oem, data))
		}
		if !ob.opaque {
			if err := s.learn(typ, r.Body.File, r.URL, data); err != nil {
				return nil, err
			}
		}
		if s.opts.live == nil && !verbatimURL(r.URL) {
			if json && !ob.opaque {
				leaves = append(leaves, liveLeaf(s.live, data))
			} else {
				noteLive(s.live, string(data), false)
			}
		}
		if strings.Contains(string(data), "BEGIN CERTIFICATE") {
			s.collectPrints(string(data))
			if json {
				leaves = append(leaves, func(js rules.Leaf) error {
					if !js.Number {
						s.collectPrints(rules.Unquote(data[js.Start:js.End]))
					}
					return nil
				})
			}
		}
		if len(leaves) > 0 {
			_ = eachJSONString(data, leaves...)
		}
	}
	s.budget.settled()
	if s.opts.live != nil {
		s.live = s.opts.live
	} else if err := liveFields(s.live, d); err != nil {
		return nil, err
	}
	one := func(file string, v any, prefix ...string) error {
		data, err := json.Marshal(v, jsontext.AllowInvalidUTF8(true))
		if err != nil {
			return err
		}
		return (&jsonScan{s: s, file: file, prefix: prefix}).run(data)
	}
	c := d.Capture
	if z := c.Sanitized; z != nil {
		c.Sanitized = &capdir.Sanitized{Sanitizer: z.Sanitizer, Rules: unhashed(z.Rules)}
	} else if s.opts.stamping != nil {
		c.Sanitized = &capdir.Sanitized{Sanitizer: version.Build(), Rules: unhashed(s.opts.stamping)}
	}
	if err := one("capture.json", c); err != nil {
		return nil, err
	}
	for i, r := range d.Requests {
		if err := one("requests.jsonl", r, at(i)); err != nil {
			return nil, err
		}
	}
	n := 0
	err = d.EachLink(func(l capdir.Link) error {
		n++
		return one("links.jsonl", l, at(n-1))
	})
	if err != nil {
		return nil, err
	}
	for i, p := range d.Probes {
		if err := one("probes.jsonl", p, at(i)); err != nil {
			return nil, err
		}
	}
	if err := one("volatile.json", d.Volatile); err != nil {
		return nil, err
	}
	done := map[string]bool{}
	for i, r := range d.Requests {
		if r.Body == nil || done[r.Body.File] {
			continue
		}
		done[r.Body.File] = true
		data, err := body(r)
		if err != nil {
			return nil, err
		}
		ob := s.budget.open(i, r.RespHeaders, data)
		if err := s.scanBody(r.Body.File, r.URL, r.Status, r.RespHeaders, ob, set, true); err != nil {
			return nil, err
		}
	}
	return s.done()
}

// scanBody scans one body of an output, decoded as read, in a capture directory or a trace alike: resp says it is an
// answer, to a request for url with status and headers. One left coded is noticed and not read. One that is not JSON
// is swept as text, or as its bytes, and noticed unless it is a small error page. A JSON one is read for embedded
// JSON; a registry served as one that is not JSON to its end, one served outside the registries, or a body naming its
// JSON Schema outside the schemas, is noticed.
// set is the rules of a capture's body, whose keep and review rules exempt what they name, and whose schemas and
// registries, served where they are, are read as verbatim documents; a trace's body, read with none, has nothing
// exempt, but it is read for credentials by the scanner's creds as a capture's body is by set.
func (s *scanner) scanBody(file, url string, status int, headers [][2]string, ob opened, set *rules.Set, resp bool) error {
	if unread, err := s.coded(file, ob, s.opts.opaque[file]); err != nil || unread {
		return err
	}
	data := ob.plain
	verb := set != nil && resp && verbatimURL(url)
	if !validJSON(data) {
		// A page the input read as none was swept with the notice the input gives it.
		page := resp && errorPage(status, headers, len(data)) && (s.opts.pages == nil || s.opts.pages[file])
		if !verb && len(data) > 0 && !page {
			note := "the body is not JSON: swept as text"
			if !utf8.Valid(data) {
				note = "the body is not text: swept as its bytes"
			}
			if err := s.notice(file, "not-json", note); err != nil {
				return err
			}
		}
		if verb && registryPath(url) && len(data) > 0 && status < 400 {
			if err := s.notice(file, "registry", "the registry could not be read to its end: an attribute it types "+
				"Password may be unknown"); err != nil {
				return err
			}
		}
		if page {
			s.opts.passed.tell(file, "body", string(data))
		}
		if set != nil && !verb {
			if err := s.pairs(where{file: file}, string(data), func(n int) int { return n }); err != nil {
				return err
			}
		}
		return s.text(where{file: file}, string(data), textOpts{shapes: true, path: verb, unruled: verb})
	}
	// No rule reads a verbatim JSON document, a trace's too: only the originals found elsewhere are replaced in it.
	raw := resp && verbatimBody(url, data)
	verbatim := set != nil && raw
	if verbatim && pinned(data) {
		return nil
	}
	if resp && misplacedRegistry(url, data) && !s.guards.linked[normalLink(url)] {
		if err := s.notice(file, "registry",
			"the body is a registry served outside the registries: sanitized as a resource"); err != nil {
			return err
		}
	}
	if resp && misplacedSchema(url, data) {
		if err := s.notice(file, "schema",
			"the body names its JSON Schema but is served outside the schemas: sanitized as a resource"); err != nil {
			return err
		}
	}
	j := &jsonScan{s: s, file: file, body: true, verbatim: verbatim, registry: verb, raw: raw, request: !resp}
	switch {
	case set != nil:
		j.set = set.For(url, s.oem)
		j.cred = j.set
		_, j.bios = s.attrFiles[file]
	case s.opts.creds != nil:
		j.trace = true
		j.cred = s.opts.creds.For(url, s.oem)
	}
	return j.run(data)
}

// noteLive adds the shapes of one string to live.
func noteLive(live map[string]bool, v string, path bool) {
	for _, m := range scan.Matched(v, path) {
		live[shapeKey(m)] = true
	}
}

// liveShapes adds to live the shapes of a body that is not served where registries and schemas are.
func liveShapes(live map[string]bool, url string, data []byte, json bool) error {
	switch {
	case verbatimURL(url):
	case json:
		return eachJSONString(data, liveLeaf(live, data))
	default:
		noteLive(live, string(data), false)
	}
	return nil
}

// liveLeaf adds to live the shapes of each string of a JSON body.
func liveLeaf(live map[string]bool, data []byte) func(rules.Leaf) error {
	return func(js rules.Leaf) error {
		if !js.Number {
			v := rules.Unquote(data[js.Start:js.End])
			noteLive(live, v, strings.HasPrefix(v, "/"))
		}
		return nil
	}
}

// liveFields adds to live the shapes of the fields the format holds outside the bodies.
func liveFields(live map[string]bool, d *capdir.Dir) error {
	for _, v := range []string{d.Capture.Target, d.Capture.TLS.Subject, d.Capture.TLS.Issuer} {
		noteLive(live, v, false)
	}
	for _, r := range d.Requests {
		noteLive(live, r.URL, true)
		noteLive(live, r.From, true)
		for _, hs := range [][][2]string{r.ReqHeaders, r.RespHeaders} {
			for _, h := range hs {
				noteLive(live, h[1], false)
			}
		}
	}
	for _, p := range d.Probes {
		noteLive(live, p.Target, true)
	}
	for _, r := range d.Volatile.Resources {
		noteLive(live, r.URL, true)
	}
	return d.EachLink(func(l capdir.Link) error {
		for _, v := range []string{l.From, l.Raw, l.Key, l.Pointer} {
			noteLive(live, v, true)
		}
		return nil
	})
}

func newScanner(opts scanOptions) (*scanner, error) {
	vocab := dmtf.Words()
	props := dmtf.Properties()
	s := &scanner{opts: opts, vocab: vocab, props: props, prints: map[string]bool{}, live: map[string]bool{},
		oem: map[string]bool{}, seen: map[rawKey]bool{}, guards: newGuards(), budget: newBudget(),
		attrIndex: newAttrIndex()}
	if deny := opts.deny; len(deny) > 0 {
		words := make([]string, len(deny))
		for i, w := range deny {
			words[i], _ = fold(w)
		}
		s.deny = textset.New(words, false)
	}
	return s, nil
}

// classedNote is a kept secret's context: the rules that classed it, as their files write them, which a reviewer
// needs to tell why it stood and which are no data.
func classedNote(by []rules.Origin) string {
	if len(by) == 0 {
		return hidden + " classed by no rule"
	}
	var parts []string
	for i, o := range by {
		if i == maxClassedBy {
			parts = append(parts, "and more")
			break
		}
		p := o.File + "/" + o.Property
		if o.Suffix {
			p += " suffix"
		}
		if o.Type != "" {
			p += " on " + o.Type
		}
		parts = append(parts, p)
	}
	return hidden + " classed by " + strings.Join(parts, ", ")
}

// moreNote is the context of the kept finding that counts the places of one original past the most found each as
// its own.
const moreNote = "and more places of the same original, counted in this finding"

// done adds the originals the output keeps and the places of its words, and tells the findings' places apart.
func (s *scanner) done() (*scanResult, error) {
	secrets := map[string][]int{} // the offsets of those that the sweep left, by their strings
	for _, k := range s.opts.kept {
		if !k.checked && k.class == string(identity.Secret) {
			secrets[k.file+"\x00"+pointerOf(k.path)] = append(secrets[k.file+"\x00"+pointerOf(k.path)], k.offset)
		}
	}
	for _, k := range s.opts.kept {
		if k.checked && slices.ContainsFunc(secrets[k.file+"\x00"+pointerOf(k.path)], func(at int) bool {
			return k.offset <= at && at < k.offset+k.length
		}) {
			continue
		}
		from := len(s.raw)
		note := hidden
		if k.class == string(identity.Secret) {
			note = classedNote(k.by)
		}
		if k.more {
			note = moreNote
		}
		if err := s.add(k.file, k.path, k.index, k.offset, k.length, keptPrefix+k.class, kindKept, note); err != nil {
			return nil, err
		}
		// An original in a member name is the finding's own match, which never shows, though the name is listed.
		if k.name && len(s.raw) > from && len(s.raw[from].shown) > 0 {
			s.raw[from].shown[len(s.raw[from].shown)-1] = hidden
		}
	}
	for _, d := range s.opts.doubts {
		// Not by add, as two of one string may start at one offset, each in a document that the string holds.
		if len(s.raw) >= maxFindings {
			return nil, errTooFindings
		}
		s.raw = append(s.raw, rawFinding{file: d.file, written: pointerOf(d.path), shown: s.show(d.file, d.path, d.index),
			offset: d.at, length: d.length, matcher: loginMatcher, kind: kindNotice, context: unclearNote(d.length),
			mark: d.mark})
	}
	for _, p := range s.opts.words {
		s.review = append(s.review, reviewEntry{File: p.file, Pointer: pointerOf(s.show(p.file, p.path, p.index))})
	}
	for _, d := range s.opts.times {
		e := reviewEntry{File: d.file, Pointer: pointerOf(s.show(d.file, d.path, d.index))}
		if d.count > 1 {
			e.Count = d.count
		}
		s.review = append(s.review, e)
	}
	findings, used := s.result(s.opts.waivers)
	return &scanResult{findings: findings, used: used, review: s.review, listed: s.listed}, nil
}

// unhashed are the rule files that a stamp names without their hashes, which are the sanitizer's own: all else is scanned.
func unhashed(files []rules.Info) []rules.Info {
	out := slices.Clone(files)
	for i := range out {
		out[i].SHA256 = ""
	}
	return out
}
