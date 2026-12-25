// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"net/netip"
	"strings"

	"github.com/sineferro/roost/identity"
)

// certificate adds the names and addresses a collected certificate holds.
func (c *collector) certificate(text string) error {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return nil
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil
	}
	var values []string
	for _, n := range append(cert.Subject.Names, cert.Issuer.Names...) {
		if s, ok := n.Value.(string); ok && len(s) > 2 {
			values = append(values, s)
		}
	}
	values = append(values, cert.DNSNames...)
	values = append(values, cert.EmailAddresses...)
	for _, u := range cert.URIs {
		if h := u.Hostname(); h != "" {
			if a, _, _, ok := identity.ParseAddr(h); ok {
				if !identity.Kept(a) {
					if err := c.add(identity.Original{Class: identity.IP, Value: h}); err != nil {
						return err
					}
				}
				continue
			}
			values = append(values, h)
		}
	}
	for _, v := range values {
		if strings.Trim(v, ".") != "" && !c.set.Skip(identity.Name, v) {
			if err := c.add(identity.Original{Class: identity.Name, Value: v}); err != nil {
				return err
			}
		}
	}
	for _, ip := range cert.IPAddresses {
		if a, ok := netip.AddrFromSlice(ip); ok && !identity.Kept(a.Unmap()) {
			if err := c.add(identity.Original{Class: identity.IP, Value: a.Unmap().String()}); err != nil {
				return err
			}
		}
	}
	return nil
}

// attr is one attribute of a distinguished name in RFC 4514 form: its type, its value unescaped, the separator
// after it, and whether the value was written in hex and could not be read as a string.
type attr struct {
	typ, value, sep string
	opaque          bool
}

func parseDN(s string) []attr {
	var out []attr
	var cur strings.Builder
	a := attr{}
	inValue, hexed := false, false
	flush := func(sep string) {
		v := cur.String()
		cur.Reset()
		a.sep = sep
		if hexed {
			raw, err := hex.DecodeString(strings.TrimPrefix(v, "#"))
			var str string
			if _, aerr := asn1.Unmarshal(raw, &str); err != nil || aerr != nil {
				a.opaque = true
			}
			v = str
		}
		a.value = v
		out = append(out, a)
		a, inValue, hexed = attr{}, false, false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\\' && i+2 < len(s) && isHexDigit(s[i+1]) && isHexDigit(s[i+2]):
			cur.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
			i += 2
		case ch == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		case !inValue && ch == '=':
			a.typ, inValue = cur.String(), true
			cur.Reset()
			hexed = i+1 < len(s) && s[i+1] == '#'
		case inValue && (ch == ',' || ch == '+'):
			flush(string(ch))
		default:
			cur.WriteByte(ch)
		}
	}
	if inValue || cur.Len() > 0 {
		if !inValue {
			a.typ = cur.String()
			cur.Reset()
		}
		flush("")
	}
	return out
}

// escapeDN writes a value as a distinguished name holds it.
func escapeDN(v string) string {
	var b strings.Builder
	for i := range len(v) {
		ch := v[i]
		if strings.IndexByte(",+\"\\<>;", ch) >= 0 || (ch == ' ' && (i == 0 || i == len(v)-1)) || (ch == '#' && i == 0) {
			b.WriteByte('\\')
		}
		b.WriteByte(ch)
	}
	return b.String()
}

// dn adds the attribute values of a distinguished name.
func (c *collector) dn(s string) error {
	for _, a := range parseDN(s) {
		if v := a.value; !a.opaque && len(v) > 2 && !c.set.Skip(identity.Name, v) {
			if err := c.add(identity.Original{Class: identity.Name, Value: v}); err != nil {
				return err
			}
		}
	}
	return nil
}
