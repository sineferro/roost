// SPDX-License-Identifier: BSD-3-Clause

package fixtures

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"

	"github.com/sineferro/roost/identity"
)

// Spelling is a secret as some program writes it.
type Spelling struct{ Name, Text string }

// SecretUser is the name that the spellings of user:password have.
const SecretUser = "root"

// Spellings are the ways in which the programs of a BMC write a secret that they repeat. They are those of the encoders
// themselves, or of the tables in their sources, so that a test does not ask the matcher under test what to look for.
func Spellings(secret string) []Spelling {
	inJSON := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b[1 : len(b)-1])
	}
	percent := func(s, plain, format string) string {
		var b strings.Builder
		for _, c := range []byte(s) {
			if c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || strings.IndexByte(plain, c) >= 0 {
				b.WriteByte(c)
			} else {
				fmt.Fprintf(&b, format, c)
			}
		}
		return b.String()
	}
	var inXML bytes.Buffer
	_ = xml.EscapeText(&inXML, []byte(secret))
	php := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#039;").Replace(secret)
	pair := []byte(SecretUser + ":" + secret)
	std, web := base64.StdEncoding, base64.URLEncoding
	return []Spelling{
		{"as it is", secret},
		{"HTML, of Go", html.EscapeString(secret)},
		{"HTML, of PHP", php},
		{"HTML by numbers, as LuCI writes it", strings.NewReplacer("&", "&#38;", "<", "&#60;", ">", "&#62;", `"`, "&#34;",
			"'", "&#39;").Replace(secret)},
		{"HTML in HTML", html.EscapeString(html.EscapeString(secret))},
		{"XML", inXML.String()},
		{"JSON, of Go", inJSON(secret)},
		{"JSON with its slashes escaped", strings.NewReplacer(`\`, `\\`, `"`, `\"`, "/", `\/`).Replace(secret)},
		{"JSON by numbers", strings.NewReplacer(`\`, `\\`, `"`, `\u0022`, "&", `\u0026`, "'", `\u0027`, "<", `\u003C`,
			">", `\u003E`,
			"+", `\u002B`).Replace(secret)},
		{"JSON in JSON", inJSON(inJSON(secret))},
		{"HTML in JSON", inJSON(html.EscapeString(secret))},
		{"a URL's", percent(secret, "-._~", "%%%02X")},
		{"a URL's, in small letters", percent(secret, "-._~", "%%%02x")},
		{"a URL's, of JavaScript", percent(secret, "-_.!~*'()", "%%%02X")},
		{"a form's", url.QueryEscape(secret)},
		{"a URL's in a URL", url.QueryEscape(url.QueryEscape(secret))},
		{"a string of Go", strings.Trim(strconv.QuoteToASCII(secret), `"`)},
		{"hex", hex.EncodeToString([]byte(secret))},
		{"hex in capitals", strings.ToUpper(hex.EncodeToString([]byte(secret)))},
		{"base64", std.EncodeToString([]byte(secret))},
		{"base64 without padding", std.WithPadding(base64.NoPadding).EncodeToString([]byte(secret))},
		{"base64 for URLs", web.EncodeToString([]byte(secret))},
		{"base64 for URLs without padding", web.WithPadding(base64.NoPadding).EncodeToString([]byte(secret))},
		{"base64 of user:password", std.EncodeToString(pair)},
		{"base64 of user:password for URLs", web.WithPadding(base64.NoPadding).EncodeToString(pair)},
		{"base64 of user:password and more", std.EncodeToString(append(pair, " ok"...))},
	}
}

// Notations is identity.Notations, and of a secret the four most usual spellings: as it is, in JSON, in a URL and in base64.
func Notations(c identity.Class, value string) ([]string, error) {
	out, err := identity.Notations(c, value)
	if err != nil || c != identity.Secret {
		return out, err
	}
	byName := map[string]string{}
	for _, s := range Spellings(value) {
		byName[s.Name] = s.Text
	}
	var inJSON bytes.Buffer
	e := json.NewEncoder(&inJSON)
	e.SetEscapeHTML(false)
	_ = e.Encode(value)
	quoted := strings.TrimSuffix(inJSON.String(), "\n")
	return []string{value, quoted[1 : len(quoted)-1], byName["a URL's"], byName["base64"]}, nil
}
