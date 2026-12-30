// SPDX-License-Identifier: BSD-3-Clause

package fixtures_test

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"html"
	"net/url"
	"testing"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/testing/fixtures"
)

// The notations of a secret are itself raw, JSON-escaped, percent-encoded and in base64.
func TestSecretNotations(t *testing.T) {
	for _, c := range []struct{ secret, percent, base64 string }{
		{"Pl@nted\"pa/ss+wd\\x\n~", "Pl%40nted%22pa%2Fss%2Bwd%5Cx%0A~", "UGxAbnRlZCJwYS9zcyt3ZFx4Cn4="},
		{"pa55~~~", "pa55~~~", "cGE1NX5+fg=="},
		{"a b-._*\u00e9", "a%20b-._%2A%C3%A9", "YSBiLS5fKsOp"},
		{"<a&b>\t\x01\u00e9\u2028", "%3Ca%26b%3E%09%01%C3%A9%E2%80%A8", "PGEmYj4JAcOp4oCo"},
	} {
		got, err := fixtures.Notations(identity.Secret, c.secret)
		if err != nil || len(got) != 4 || got[0] != c.secret || got[2] != c.percent || got[3] != c.base64 {
			t.Errorf("Notations(secret, %q) = %q, %v; want it raw, %q and %q", c.secret, got, err, c.percent, c.base64)
			continue
		}
		var read string
		if err := json.Unmarshal([]byte(`"`+got[1]+`"`), &read); err != nil || read != c.secret {
			t.Errorf("Notations(secret, %q) has %q for JSON", c.secret, got[1])
		}
	}
}

// Each spelling is read back as the secret by what reads its kind.
func TestSpellings(t *testing.T) {
	const secret = `Hq7&x/Q"z9'W+m<`
	byJSON := func(s string) (out string) { _ = json.Unmarshal([]byte(`"`+s+`"`), &out); return out }
	byURL := func(s string) string { s, _ = url.PathUnescape(s); return s }
	byForm := func(s string) string { s, _ = url.QueryUnescape(s); return s }
	pair := fixtures.SecretUser + ":"
	in64 := func(e *base64.Encoding, before, after string) func(string) string {
		return func(s string) string {
			b, _ := e.DecodeString(s)
			return string(b[min(len(before), len(b)):max(len(before), len(b)-len(after))])
		}
	}
	readers := map[string]func(string) string{
		"as it is":                           func(s string) string { return s },
		"HTML, of Go":                        html.UnescapeString,
		"HTML, of PHP":                       html.UnescapeString,
		"HTML by numbers, as LuCI writes it": html.UnescapeString,
		"HTML in HTML":                       func(s string) string { return html.UnescapeString(html.UnescapeString(s)) },
		"XML":                                html.UnescapeString,
		"JSON, of Go":                        byJSON,
		"JSON with its slashes escaped":      byJSON,
		"JSON by numbers":                    byJSON,
		"JSON in JSON":                       func(s string) string { return byJSON(byJSON(s)) },
		"HTML in JSON":                       func(s string) string { return html.UnescapeString(byJSON(s)) },
		"a URL's":                            byURL,
		"a URL's, in small letters":          byURL,
		"a URL's, of JavaScript":             byURL,
		"a form's":                           byForm,
		"a URL's in a URL":                   func(s string) string { return byForm(byForm(s)) },
		"a string of Go":                     byJSON,
		"hex":                                func(s string) string { b, _ := hex.DecodeString(s); return string(b) },
		"hex in capitals":                    func(s string) string { b, _ := hex.DecodeString(s); return string(b) },
		"base64":                             in64(base64.StdEncoding, "", ""),
		"base64 without padding":             in64(base64.RawStdEncoding, "", ""),
		"base64 for URLs":                    in64(base64.URLEncoding, "", ""),
		"base64 for URLs without padding":    in64(base64.RawURLEncoding, "", ""),
		"base64 of user:password":            in64(base64.StdEncoding, pair, ""),
		"base64 of user:password for URLs":   in64(base64.RawURLEncoding, pair, ""),
		"base64 of user:password and more":   in64(base64.StdEncoding, pair, " ok"),
	}
	all := fixtures.Spellings(secret)
	if len(all) != len(readers) {
		t.Errorf("%d spellings, %d readers", len(all), len(readers))
	}
	for _, s := range all {
		read, ok := readers[s.Name]
		if !ok {
			t.Errorf("%s: no reader", s.Name)
		} else if got := read(s.Text); got != secret {
			t.Errorf("%s: %q reads as %q", s.Name, s.Text, got)
		}
	}
}
