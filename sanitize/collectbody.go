// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/libhootl/redact/textpair"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
)

// walk collects what the rules class in a body of the resource type typ, in the one pass that reads its strings
// to leaf. For the body of a request, top says to note too, by offset, the originals a rule collects at its strings,
// and the offset of the last string a rule classed.
func (c *collector) walk(set *rules.Set, typ string, body []byte, top bool, leaf func(rules.Leaf) error) error {
	var addErr error
	var certs, named, subject []string
	if top {
		c.classedAt, c.here, c.secretsAt = -1, map[int][]identity.Original{}, map[int]bool{}
	}
	_, err := set.ScanAs(body, typ, true, func(h rules.Hit) {
		if top && h.Kind != rules.Plain && h.Offset >= 0 {
			c.classedAt = h.Offset
			if h.Kind == rules.Identify && h.Original.Value != "" && !h.Short {
				c.here[h.Offset] = append(c.here[h.Offset], c.logins.asRead(h.Original))
			}
		}
		if addErr != nil {
			return
		}
		if h.Kind == rules.Plain {
			addErr = c.value(h.Value)
			return
		}
		if h.SKU {
			if addErr = c.sku(h.Original, h.Kind == rules.Keep); addErr != nil || h.Kind != rules.Keep {
				return
			}
		}
		if h.Kind == rules.Keep && len(h.Value) <= maxKeptValue {
			addErr = c.note(c.keptValues, rules.Unpadded(h.Value))
			return
		}
		if h.Kind != rules.Identify {
			return
		}
		written := h.Original.Value
		if h.Original = c.logins.asRead(h.Original); h.Original.Value != written {
			if addErr = c.alias(h.Original, written); addErr != nil {
				return
			}
		}
		if h.Fallback {
			c.fallbacks[string(h.Original.Class)+"\x00"+h.Original.Value] = true
		}
		if by := c.classedBy[h.Original]; h.Original.Class == identity.Secret && len(by) <= maxClassedBy &&
			!slices.Contains(by, h.Rule) {
			c.classedBy[h.Original] = append(by, h.Rule)
		}
		if by, met := c.guessed[h.Original]; h.Guess == rules.Ruled {
			c.guessed[h.Original] = false
		} else if !met || by {
			c.guessed[h.Original] = true
		}
		switch class := h.Original.Class; {
		case h.Guess != rules.Ruled:
			// What a name only suggests makes no word of the vocabulary an original to sweep for.
		case class == identity.Cert:
			certs = append(certs, h.Original.Value)
		case facts.Named(class):
			if slices.Contains(h.Names, "Subject") || slices.Contains(h.Names, "Issuer") {
				subject = append(subject, strings.ToLower(h.Original.Value))
			} else {
				named = append(named, strings.ToLower(h.Original.Value))
			}
		}
		addErr = c.add(h.Original)
		if h.Original.Class == identity.Secret && addErr == nil {
			if h.Original.Value = unpaddedSecret(h.Original.Value); h.Original.Value != "" {
				addErr = c.add(h.Original)
			}
		}
	}, leaf)
	if err = errors.Join(err, addErr); err != nil {
		return err
	}
	// A certificate's subject and issuer values are names a Manufacturer value can make words.
	if typ != "Certificate" {
		named = append(named, subject...)
	}
	for _, n := range named {
		c.named[n] = true
	}
	for _, t := range certs {
		if err := c.certificate(t); err != nil {
			return err
		}
	}
	return nil
}

// text collects what a string holds that no rule names: the MACs, addresses and partition GUIDs of device paths and
// boot options and of URLs, the hosts of URLs and their strong credentials and query values, what the names in it tell of, and
// the documents it holds as JSON.
func (c *collector) text(set *rules.Set, typ, member, v string, depth int) error {
	url, err := c.urls(v)
	if err != nil {
		return err
	}
	found := set.Parts(typ, member, v)
	if shapeMember(member) || url || strings.Contains(v, "://") {
		found = append(found, freeText(v)...)
	}
	if bootOrder(member) {
		found = append(found, bareMACs(v)...)
	}
	for _, o := range found {
		if err := c.addUnskipped(o); err != nil {
			return err
		}
	}
	if depth < maxEmbedded {
		if inner, ok := embeddedJSON(v); ok {
			_, err = c.scan(set, typ, inner, depth+1)
			return err
		}
	}
	return c.pairs(v)
}

// pairs collects what a text tells by the names beside it: the credentials, each to be swept elsewhere when strong, and the
// serial numbers.
func (c *collector) pairs(s string) error {
	for _, p := range toldPairs(s) {
		for _, v := range textpair.Candidates(p.Value, p.Loose) {
			c.secret(v)
		}
	}
	for _, v := range toldSerials(s) {
		if err := c.addUnskipped(identity.Original{Class: identity.Serial, Value: v}); err != nil {
			return err
		}
	}
	return nil
}

func (c *collector) addUnskipped(o identity.Original) error {
	if c.set.Skip(o.Class, o.Value) {
		return nil
	}
	return c.add(o)
}

// scan collects what a JSON document holds, in the one pass that reads it: what its rules class, then what its
// strings hold that no rule names, then the sessions they name, whatever order the pass meets them in. typ is the
// resource type of a body, and of the document an embedded one is in; depth is 0 for a body. It says the body's type.
func (c *collector) scan(set *rules.Set, typ string, body []byte, depth int) (string, error) {
	own, err := rules.TypeOf(body)
	if err != nil {
		return "", err
	}
	if depth == 0 {
		typ = own
	}
	outer := c.sink
	var found, sessions batch
	err = c.walk(set, own, body, depth == 0, func(s rules.Leaf) error {
		c.sink = &found
		err := c.each(set, typ, body, depth, s)
		if err == nil && depth == 0 {
			c.sink = &sessions
			err = c.sessionsIn(body, s)
		}
		c.sink = outer
		return err
	})
	if err != nil {
		return "", err
	}
	if err := c.flush(&found); err != nil {
		return "", err
	}
	return typ, c.flush(&sessions)
}

// sessionsIn collects the sessions a string of a body names, and gathers the body's member names.
func (c *collector) sessionsIn(body []byte, s rules.Leaf) error {
	if s.Number {
		return nil
	}
	v := rules.Unquote(body[s.Start:s.End])
	if s.Name {
		if err := c.addMember(v); err != nil {
			return err
		}
	}
	if strings.Contains(v, "Sessions") {
		return c.sessions(v)
	}
	return nil
}

// each collects what a string of a body holds that no rule names.
func (c *collector) each(set *rules.Set, typ string, body []byte, depth int, s rules.Leaf) error {
	// A member name is never rewritten, but an original collected is noted where one holds it.
	if s.Name && depth == 0 {
		if err := c.shapes(rules.Unquote(body[s.Start:s.End]), false, false); err != nil {
			return err
		}
	}
	if s.Name && len(s.Names) > 1 && s.Names[len(s.Names)-2] == "Oem" {
		return c.note(c.vendors, rules.Unquote(body[s.Start:s.End]))
	}
	if s.Name {
		return nil
	}
	v := string(body[s.Start:s.End])
	if !s.Number {
		v = rules.Unquote(body[s.Start:s.End])
	}
	if err := c.clock(s.Names, s.Index, v); err != nil {
		return err
	}
	if s.Number {
		return nil
	}
	member := memberOf(s.Names, s.Index)
	if n := len(s.Names); member == "Model" && !s.Index[n-1] {
		if err := c.note(c.vendors, v); err != nil {
			return err
		}
	}
	last := ""
	if len(s.Names) > 0 {
		last = s.Names[len(s.Names)-1]
	}
	at := -1
	if depth == 0 {
		at = s.Start
	}
	if depth == 0 && !s.Ruled && v != "" && c.beside[s.Start] == toldTyped {
		if err := c.password(v, s.Start); err != nil {
			return err
		}
	}
	if last == "TaskMonitor" {
		if err := c.monitor(v, at); err != nil {
			return err
		}
	}
	if err := c.image(typ, last, v, at); err != nil {
		return err
	}
	if depth == 0 && c.classedAt != s.Start && last != "ETag" && last != "@odata.etag" {
		path := strings.HasPrefix(v, "/") || strings.HasPrefix(v, "./") || last == "@odata.id"
		if err := c.shapes(v, path, true); err != nil {
			return err
		}
	}
	if depth == 0 && s.Kept {
		if err := c.shapesOf(v, false, true, unitIn(promiseOf(s.Names, s.Index))); err != nil {
			return err
		}
	}
	if member == "Id" {
		if err := c.protect(v); err != nil {
			return err
		}
	}
	if err := c.protectPath(v); err != nil {
		return err
	}
	return c.text(set, typ, member, v, depth)
}

// password takes v, at offset at of a Bios body, as the password its registry says it is: redacted there whatever it is.
func (c *collector) password(v string, at int) error {
	if credential.Marked(v) {
		return nil
	}
	c.secretsAt[at], c.classedAt = true, at
	return c.echoes(v)
}

// echoes takes v, a password only a registry tells of, as one to sweep elsewhere: wherever it stands where it looks a
// secret, and else as one of common.
func (c *collector) echoes(v string) error {
	if !looksSecret(v, c.vocab) {
		return c.note(c.common, v)
	}
	return c.add(c.logins.asRead(identity.Original{Class: identity.Secret, Value: v}))
}

// shapes collects the shapes the scan would report in v, but those in the parts of its URLs that are redacted in
// place, as originals of their classes. With all false, it collects only those in a pseudonym's marked form: the
// input holds no pseudonyms, so each is an original, which the scan of the output would take for a pseudonym and
// leave unreported.
func (c *collector) shapes(v string, path, all bool) error {
	return c.shapesOf(v, path, all, func(scan.Found) bool { return true })
}

// shapesOf is shapes for those that of takes.
func (c *collector) shapesOf(v string, path, all bool, of func(scan.Found) bool) error {
	raw := scan.Raw(v, path)
	if len(raw) == 0 {
		return nil
	}
	redacted := c.logins.urlSecrets(v)
	reported := map[scan.Found]bool{}
	for _, m := range scan.Matched(v, path) {
		reported[m] = true
	}
	for _, m := range raw {
		cl, ok := facts.OfShape(m.Matcher)
		marked := !reported[m]
		// A bare MAC is read only in a boot order, where it is collected as one, and in the kernel's name of an interface;
		// elsewhere twelve hex digits are as often a part number, so it stays a finding.
		bare := m.Matcher == scan.MAC && len(m.Text) == 12 && !scan.AfterKernelName(v, m.At)
		if !ok || !of(m) || !marked && (!all || bare) || c.guards.skip(v, m) || within(redacted, m.At, m.At+len(m.Text)) {
			continue
		}
		o := identity.Original{Class: cl, Value: m.Text, Shaped: cl == identity.Serial}
		if cl == identity.IP {
			if plain, ok := identity.Unpad(o.Value); ok {
				o.Value = plain
			}
		}
		if !cl.Admits(o.Value) || c.set.Skip(o.Class, o.Value) {
			continue
		}
		if err := c.addFrom(o, true); err != nil {
			return err
		}
	}
	return nil
}

// body collects what body i, one JSON document, holds, and what the values it gives of attributes do.
func (c *collector) body(i int, body []byte, set *rules.Set) error {
	read, err := c.read(body, set)
	if err != nil {
		return err
	}
	b := c.of(i)
	b.typ, b.placed, b.passwords = read.typ, read.placed, read.passwords
	return c.given(i, body, set)
}

// read collects what a JSON document holds.
func (c *collector) read(body []byte, set *rules.Set) (collected, error) {
	c.beside = nil
	if c.sets(body) {
		c.beside = c.told(body, false, false)
	}
	typ, err := c.scan(set, "", body, 0)
	out := collected{typ: typ, placed: c.here, passwords: c.secretsAt}
	c.here, c.secretsAt = nil, nil
	return out, err
}
