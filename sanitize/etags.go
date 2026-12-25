// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/roost/program/exit"
)

// maxETagRounds bounds the rounds that find the tags --drop-etags drops: a body that holds a tag dropped changes, so
// its own ETag goes too, and a chain of more than three such bodies after the first drops every tag the input holds.
const maxETagRounds = 4

func addTags(into map[string]bool, v string) {
	for _, t := range entityTags(v) {
		into[t] = true
	}
}

// everyTag is every tag the input's ETag headers and @odata.etag members hold.
func (j *job) everyTag() (map[string]bool, error) {
	all := map[string]bool{}
	for i, r := range j.d.Requests {
		if j.c.about(i).dropped {
			continue
		}
		for _, h := range r.RespHeaders {
			if strings.EqualFold(h[0], "ETag") {
				addTags(all, h[1])
			}
		}
		if r.Body == nil {
			continue
		}
		data, err := j.d.Body(r)
		if err != nil {
			return nil, refusal(exit.Internal, "the input could not be read again")
		}
		ob := j.c.budget.open(i, r.RespHeaders, data)
		if ob.opaque {
			continue
		}
		_, values, _ := withoutETags(ob.plain, func(string) bool { return true })
		for _, v := range values {
			addTags(all, v)
		}
	}
	return all, nil
}

// droppedTags are the tags --drop-etags drops, each strong one drawn for so it is swept from the whole output. Each
// round reads every body as the output will hold it under the tags found so far, until a round finds no more.
func (j *job) droppedTags() (*etagDrop, error) {
	tags, changed := map[string]bool{}, map[int]bool{}
	for round := 0; ; round++ {
		e := &etagDrop{on: true, changed: changed, tags: tags}
		next := maps.Clone(tags)
		dry := &written{types: map[string]int{}, tagged: map[string]bool{}}
		for i, r := range j.d.Requests {
			if j.c.about(i).dropped {
				continue
			}
			drops := false
			if r.Body != nil {
				data, err := j.d.Body(r)
				if err != nil {
					return nil, refusal(exit.Internal, "the input could not be read again")
				}
				nb, ob, err := j.plan.sweptBody(dry, j.c, i, r, data)
				if err != nil {
					return nil, refusal(exit.Internal, "the input could not be read again")
				}
				if round == 0 {
					changed[i] = !bytes.Equal(nb, ob.plain)
				}
				var values []string
				_, drops, values = e.body(i, ob.opaque, ob.plain, nb)
				for _, v := range values {
					addTags(next, v)
				}
			}
			for _, h := range r.RespHeaders {
				if strings.EqualFold(h[0], "ETag") && (drops || e.has(h[1])) {
					addTags(next, h[1])
				}
			}
		}
		if len(next) == len(tags) {
			return e, nil
		}
		if round == maxETagRounds {
			var err error
			if next, err = j.everyTag(); err != nil {
				return nil, err
			}
		}
		tags = next
		for t := range tags {
			j.c.secret(t)
		}
		if err := j.c.addSecrets(); err != nil {
			return nil, exit.Usagef("the input holds too many identifiers")
		}
		if err := j.draw(); err != nil {
			return nil, err
		}
		if round == maxETagRounds {
			return &etagDrop{on: true, changed: changed, tags: tags}, nil
		}
	}
}

// withoutETags is doc with each @odata.etag member, by its name read and case aside, that drop takes left out, in
// one pass: each member goes with the comma before it, and the first member written after members left out loses
// the comma before it, so adjacent members leave none astray. It says the values left out and whether doc read as
// one JSON document; one that did not is returned as it was.
func withoutETags(doc []byte, drop func(value string) bool) ([]byte, []string, bool) {
	dec := jsontext.NewDecoder(bytes.NewReader(doc), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	var out []byte
	var removed []string
	last := 0
	var kept []bool // per open object, whether a member of it was written
	documents := 0
	// separator is where the comma before the token at i stands, or i when only blanks or an opening come first.
	separator := func(i int) int {
		j := i
		for j > 0 && strings.IndexByte(" \t\r\n", doc[j-1]) >= 0 {
			j--
		}
		if j > 0 && doc[j-1] == ',' {
			return j - 1
		}
		return i
	}
	for {
		depth := dec.StackDepth()
		if k, n := dec.StackIndex(depth); k == '{' && n%2 == 0 && dec.PeekKind() == '"' {
			raw, err := dec.ReadValue()
			if err != nil {
				return doc, nil, false
			}
			at := int(dec.InputOffset()) - len(raw)
			// keep writes the member at at: the first written after those left out takes no comma, nor blanks, before it.
			keep := func() {
				if !kept[len(kept)-1] {
					if c := separator(at); c < at && c >= last {
						last = at
					}
					kept[len(kept)-1] = true
				}
			}
			name, err := jsontext.AppendUnquote(nil, raw)
			if err != nil || !strings.EqualFold(string(name), etagMember) {
				keep()
				continue
			}
			value, err := dec.ReadValue()
			if err != nil {
				return doc, nil, false
			}
			v := string(value)
			if value.Kind() == '"' {
				if u, err := jsontext.AppendUnquote(nil, value); err == nil {
					v = string(u)
				}
			}
			if !drop(v) {
				keep()
				continue
			}
			out, last = append(out, doc[last:separator(at)]...), int(dec.InputOffset())
			removed = append(removed, v)
			continue
		}
		if depth == 0 {
			if documents++; documents > 1 {
				break
			}
		}
		tok, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return doc, nil, false
		}
		switch tok.Kind() {
		case '{':
			kept = append(kept, false)
		case '}':
			kept = kept[:len(kept)-1]
		}
	}
	// A document is one value: none, or a second after it, is not one.
	if _, err := dec.ReadToken(); documents != 2 || err != io.EOF {
		return doc, nil, false
	}
	if removed == nil {
		return doc, nil, true
	}
	return append(out, doc[last:]...), removed, true
}

// withoutHeaders is a header list with the headers drop takes left out, the raw indexes following; it says whether
// any went.
func withoutHeaders(hs [][2]string, raw []int, drop func(k int) bool) ([][2]string, []int, bool) {
	var out [][2]string
	var rawOut []int
	for k, h := range hs {
		if drop(k) {
			continue
		}
		if slices.Contains(raw, k) {
			rawOut = append(rawOut, len(out))
		}
		out = append(out, h)
	}
	return out, rawOut, len(out) < len(hs)
}

// entityTags are the opaque tags an ETag or a condition's list names, without W/ or quotes; a comma inside a tag's
// quotes is the tag's own.
func entityTags(v string) []string {
	var out []string
	add := func(part string) {
		t := strings.TrimPrefix(strings.TrimSpace(part), "W/")
		if len(t) >= 2 && t[0] == '"' && t[len(t)-1] == '"' {
			t = t[1 : len(t)-1]
		}
		if t != "" && t != "*" {
			out = append(out, t)
		}
	}
	start, quoted := 0, false
	for i := range len(v) {
		switch {
		case v[i] == '"':
			quoted = !quoted
		case v[i] == ',' && !quoted:
			add(v[start:i])
			start = i + 1
		}
	}
	add(v[start:])
	return out
}

// etagDrop is what --drop-etags drops: the ETags of each line whose body the run changed, and wherever they stand
// the tags so dropped. A body changed only where a dropped tag stood loses that tag and its own ETag, no more.
type etagDrop struct {
	on      bool
	changed map[int]bool // the lines whose body the sweep changed, ETags aside
	tags    map[string]bool
}

func (e *etagDrop) has(v string) bool {
	return slices.ContainsFunc(entityTags(v), func(t string) bool { return e.tags[t] })
}

// conditional says whether a request header names entity tags a server holds.
func conditional(name string) bool {
	return strings.EqualFold(name, "If-None-Match") || strings.EqualFold(name, "If-Match") || strings.EqualFold(name, "If-Range")
}

// body is line i's output body nb, whose input body is body, with the @odata.etag members dropped: all of them when
// the sweep changed the body, else those of a tag dropped. It says whether the line's ETags go and the members that
// went, as the input holds them.
func (e *etagDrop) body(i int, opaque bool, body, nb []byte) ([]byte, bool, []string) {
	if !e.on || opaque {
		return nb, false, nil
	}
	// The sweep keeps a body's members in order, so the input's members say which of the output's go; a body whose
	// members it does not keep in step loses all of them.
	var decided []bool
	_, values, _ := withoutETags(body, func(v string) bool {
		d := e.changed[i] || e.has(v)
		decided = append(decided, d)
		return d
	})
	k := 0
	out, _, _ := withoutETags(nb, func(string) bool {
		k++
		return k > len(decided) || decided[k-1]
	})
	if k != len(decided) {
		out, _, _ = withoutETags(nb, func(string) bool { return true })
	}
	return out, e.changed[i] || values != nil || !bytes.Equal(nb, body), values
}

// errUntagged is a dropped ETag whose tags the run did not draw for, which would leave them elsewhere.
var errUntagged = errors.New("an ETag is dropped whose tags were not swept")

// etagMember is the body member that carries a resource's ETag.
const etagMember = "@odata.etag"
