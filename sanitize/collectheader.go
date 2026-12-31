// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"strings"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
)

// credential collects the credentials a header holds, each echoed one a secret so an echo elsewhere is swept; the
// header itself is redacted where it stands.
func (c *collector) credential(name, v string) {
	for _, p := range credential.Secrets(name, v, c.set.CredentialHeaders()) {
		c.secretIf(p, echoed(p, c.vocab))
	}
	if !credential.Header(name, c.set.CredentialHeaders()) && secretHeader(c.set, name) && !credential.Challenge(name) {
		c.secretIf(v, echoed(v, c.vocab))
	}
}

// secretHeader says whether a header's name says it holds a secret: a credential header, a name that holds token, auth,
// cookie or session, or one that would be a credential's in a body. The CORS answer of whether a browser may send
// credentials holds none: its value is the word true, which would be swept from everything beside it.
func secretHeader(set *rules.Set, name string) bool {
	return credential.Named(credential.HeaderName, name) || credential.Header(name, set.CredentialHeaders()) ||
		credMember(name) && !strings.EqualFold(name, "Access-Control-Allow-Credentials")
}

// field collects what each of some fields of the format holds: its sessions, its URLs, what a name beside it tells of and the
// shapes in a pseudonym's form. The other shapes stay findings.
func (c *collector) field(texts ...string) error {
	for _, s := range texts {
		if err := c.sessions(s); err != nil {
			return err
		}
		if err := c.shapes(s, strings.HasPrefix(s, "/"), false); err != nil {
			return err
		}
		if _, err := c.urls(s); err != nil {
			return err
		}
		if err := c.pairs(s); err != nil {
			return err
		}
	}
	return nil
}

// header collects what a header's value holds; an entity tag's digits are no identifier, so its shapes are left.
func (c *collector) header(name, v string) error {
	if datedHeaders[strings.ToLower(name)] {
		if err := c.times.note(v); err != nil {
			return err
		}
	}
	if !etagNames[strings.ToLower(name)] {
		for _, o := range c.logins.headerOriginals(c.set, name, v) {
			if err := c.add(o); err != nil {
				return err
			}
		}
		return c.field(v)
	}
	if err := c.sessions(v); err != nil {
		return err
	}
	if _, err := c.urls(v); err != nil {
		return err
	}
	return c.pairs(v)
}

// relays are the headers in which a proxy names itself, those it speaks for, or whom it asked, lower case.
var relays = map[string]bool{"via": true, "forwarded": true, "x-forwarded-for": true, "x-forwarded-host": true,
	"x-forwarded-server": true, "x-real-ip": true, "x-client-ip": true, "x-served-by": true, "x-backend": true,
	"x-backend-server": true, "x-upstream": true, "x-instance": true, "x-node": true, "x-pod": true}

// headerOriginals are the hosts that a proxy's header names, and what any other header holds whose name's words say so. Server
// names a program.
func (l *logins) headerOriginals(set *rules.Set, name, v string) []identity.Original {
	low := strings.ToLower(name)
	if !relays[low] {
		if h, ok := set.Under(name, v); ok && low != "server" && low != "host" && !strings.Contains(v, "://") {
			return []identity.Original{l.asRead(h.Original)}
		}
		return nil
	}
	var out []identity.Original
	for part := range strings.FieldsFuncSeq(v, func(r rune) bool { return r == ',' || r == ';' }) {
		words := strings.Fields(part)
		switch {
		case low == "via":
			words = words[min(1, len(words)):min(2, len(words))]
		case low == "forwarded" && len(words) > 0:
			key, value, _ := strings.Cut(words[0], "=")
			if strings.EqualFold(key, "proto") {
				continue
			}
			words = []string{strings.Trim(value, `"`)}
		case len(words) > 1:
			// One alone is the name, whatever its form; of several, a plain word may say what the next one is.
			words = slices.DeleteFunc(words, func(w string) bool { return !hostShaped(w) })
		}
		for _, w := range words {
			if c, ok := rules.Shaped(w); ok && c != identity.IP {
				out = append(out, identity.Original{Class: c, Value: w})
				continue
			}
			if o, ok := hostOriginal(rules.Host(w)); ok && (!set.Skip(o.Class, o.Value) || set.Short(o.Value)) {
				out = append(out, o)
			}
		}
	}
	return out
}

// hostShaped says whether a word among others is written as a machine's name or address, not as a plain word or a program's
// name and version.
func hostShaped(w string) bool {
	return strings.ContainsAny(w, "0123456789.-:") && (!strings.Contains(w, "/") || strings.Contains(w, "://"))
}

// requestIDs are the last words of the headers that number a request, whose value a log elsewhere has too.
var requestIDs = []string{"request id", "correlation id", "trace id", "transaction id", "traceparent", "tracestate"}

// numbersRequest says whether a header numbers its request.
func numbersRequest(name string) bool {
	words := " " + strings.Join(rules.Words(name), " ")
	return slices.ContainsFunc(requestIDs, func(id string) bool { return strings.HasSuffix(words, " "+id) })
}

// own is v with each of os that goes only where it was classed replaced by its pseudonym, and whether there was one.
func (p *plan) own(v string, os []identity.Original) (string, bool) {
	any := false
	for _, o := range os {
		r, ok := p.words[o]
		if !ok {
			continue
		}
		for from := 0; ; {
			i := strings.Index(v[from:], o.Value)
			if i < 0 {
				break
			}
			i += from
			from = i + len(o.Value)
			if i > 0 && alnum(v[i-1]) || from < len(v) && alnum(v[from]) {
				continue
			}
			v, from, any = v[:i]+r+v[from:], i+len(r), true
		}
	}
	return v, any
}
