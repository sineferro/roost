// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/libhootl/redfish"
	"github.com/sineferro/roost/crawl"
	"github.com/sineferro/roost/format/capdir"
)

// begin starts the crawl at the root, which step 1 sent: the seeds after it, then what the root links.
func (s *state) begin(root reply) *stop {
	root = s.planRoot(root)
	scope, _ := crawl.ParseScope(s.r.Only) // the settings refuse one that does not parse
	c, rootItem := newCrawler(s.collection, slices.Concat(crawl.Seeds, s.r.Family, scope.Seeds()), scope)
	s.cr, s.root = c, rootItem
	s.keep(rootItem, root)
	var err error
	if body, ok := linkBody(root); ok {
		err = c.intake(s.r.Limits, rootItem, body)
	}
	if s.prior == nil || s.prior.root == nil {
		s.tellSilent(rootItem, root)
	}
	return limitStop(err)
}

// limitStop is the stop a crawl that met a bound on its links ends with.
func limitStop(err error) *stop {
	if err == nil {
		return nil
	}
	return stopped(capdir.StopMaxLinks)
}

// drain requests what is queued, one at a time, in order, reading each body for the links in it.
func (s *state) drain(ctx context.Context) *stop {
	c := s.cr
	for it := c.pop(); it != nil; it = c.pop() {
		if s.redacted(it.url) {
			c.tainted[it.key] = capdir.RuleRedacted
			continue
		}
		before := s.seq
		rep, st := s.get(ctx, call{phase: capdir.PhaseCrawl, target: it.url, from: it.from, links: true})
		if it.sent = s.seq > before; it.sent {
			c.count(it)
			s.keep(it, rep)
		}
		if st != nil {
			return st
		}
		if body, ok := linkBody(rep); ok {
			if err := c.intake(s.r.Limits, it, body); err != nil {
				return limitStop(err)
			}
		}
		s.tellSilent(it, rep)
	}
	return nil
}

// tellSilent logs a 2xx answer to it that should have given links and gave none, since what it links is then missing
// from a capture that ends complete: a root or a collection that names nothing and does not say it is empty, a body that
// does not parse or was not read whole, and a resource right under the root that is no JSON.
func (s *state) tellSilent(it *item, rep reply) {
	if s.r.Log == nil || rep.resp == nil || rep.resp.Status/100 != 2 {
		return
	}
	silent := it.silent
	if _, ok := linkBody(rep); !ok {
		top, under := strings.CutPrefix(it.key, serviceRoot)
		silent = rep.err != nil && mayLink(rep.resp) || it == s.root || under && !strings.ContainsAny(top, "/$")
	}
	if silent {
		s.r.Log.Warn("an answer gave no links: what it should link is not captured", "url", s.secrets.clean(it.url),
			"seq", rep.seq)
	}
}

// linkBody is the body of a reply that gives links: a 2xx JSON answer read whole. One sent as plain text or as no type
// is JSON when it begins as an object does.
func linkBody(rep reply) ([]byte, bool) {
	if rep.err != nil || rep.resp == nil || !mayLink(rep.resp) ||
		!gives(rep.resp) && !bytes.HasPrefix(bytes.TrimLeft(rep.resp.Body, " \t\r\n"), []byte("{")) {
		return nil, false
	}
	return rep.resp.Body, true
}

// mayLink says whether the crawl reads resp's body to see if it gives links.
func mayLink(resp *wire.Response) bool {
	media := mediaType(resp)
	return gives(resp) || resp.Status/100 == 2 && (media == "" || media == "text/plain")
}

// withoutBOM is body without a leading UTF-8 byte order mark, as the run reads it; its file keeps the mark.
func withoutBOM(body []byte) []byte { return bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")) }

func gives(resp *wire.Response) bool {
	media := mediaType(resp)
	return resp.Status >= 200 && resp.Status <= 299 && (media == "application/json" || strings.HasSuffix(media, "+json"))
}

// mediaType is the media type of resp's first Content-Type, in lower case, without parameters.
func mediaType(resp *wire.Response) string {
	v, _ := wire.Get(resp.Headers, "Content-Type")
	media, _, _ := strings.Cut(v, ";")
	return strings.ToLower(strings.TrimSpace(media))
}

// collects says whether doc is a collection, and does not say it is empty.
func collects(doc redfish.Resource) bool {
	if doc.Count != nil {
		return *doc.Count != 0 || doc.Members > 0
	}
	return !doc.EmptyMembers && (doc.Members > 0 || strings.Contains(doc.ODataType, "Collection."))
}

// names says whether doc links anything but itself.
func names(doc redfish.Resource) bool {
	return slices.ContainsFunc(doc.Links, func(l redfish.Link) bool { return l.Pointer != "/@odata.id" })
}

// finish writes what the crawl found: its links and the caps of the collections it reached as settle gives
// them, then the probes, and then volatile.json.
func (s *state) finish() {
	if s.cr != nil && s.writeFound() != nil {
		s.writeFailed()
	}
}

// maxCaps is the most bytes of capture.json that the caps take, far past those of the few logs a node keeps. With all else
// the file may hold, it stays within what a reader takes.
const maxCaps = 64 << 10

// boundedCaps are the first of caps that maxCaps has room for.
func boundedCaps(caps []capdir.Cap) []capdir.Cap {
	n := 0
	for i, c := range caps {
		b, _ := json.Marshal(c) // of strings and numbers, so it has no error
		if n += len(b) + 1; n > maxCaps {
			return caps[:i]
		}
	}
	return caps
}

func (s *state) writeFound() error {
	if s.r.resume != nil {
		if err := s.w.Rewrite(); err != nil {
			return err
		}
	}
	links, caps := s.cr.settle()
	told := boundedCaps(caps)
	s.c.Caps = append(s.c.Caps, told...)
	if left := len(caps) - len(told); left > 0 && s.r.Log != nil {
		s.r.Log.Warn("the BMC has more collections of log entries, or cut ones, than capture.json has room for", "left_out", left)
	}
	for _, l := range links {
		err := linkHook(l)
		if err == nil {
			sc := s.secrets.clean
			err = s.w.AddLink(capdir.Link{From: sc(l.From), Pointer: sc(l.Pointer), Raw: sc(l.Raw), Key: sc(l.Key),
				Action: l.Action, Rule: l.Rule})
		}
		if err != nil {
			return err
		}
	}
	for _, p := range s.probes {
		p.Target = s.secrets.clean(p.Target)
		if err := s.w.AddProbe(p); err != nil {
			return err
		}
	}
	if s.vol == nil {
		return nil
	}
	if err := volatileHook(*s.vol); err != nil {
		return err
	}
	return s.w.Volatile(s.scrubbedVolatile(*s.vol))
}

// scrubbedVolatile is v with the run's secrets scrubbed from the paths and pointers it names.
func (s *state) scrubbedVolatile(v capdir.Volatile) capdir.Volatile {
	v.Resources = slices.Clone(v.Resources)
	for i, r := range v.Resources {
		r.URL, r.Changes = s.secrets.clean(r.URL), slices.Clone(r.Changes)
		for j := range r.Changes {
			r.Changes[j].Pointer = s.secrets.clean(r.Changes[j].Pointer)
		}
		v.Resources[i] = r
	}
	return v
}
