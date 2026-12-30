// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"strings"
	"testing"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/libhootl/redact/credential"
)

func TestFieldOf(t *testing.T) {
	etag := func(name string, values ...string) *wire.Response {
		r := &wire.Response{}
		for _, v := range values {
			r.Headers = append(r.Headers, wire.Header{Name: name, Value: v})
		}
		return r
	}
	for _, c := range []struct {
		name string
		a, b *wire.Response
		same bool
	}{
		{"the same value", etag("ETag", `"a"`), etag("ETag", `"a"`), true},
		{"a value in another case", etag("ETag", `"A"`), etag("ETag", `"a"`), false},
		{"a name in another case", etag("etag", `"a"`), etag("ETag", `"a"`), true},
		{"the first of two fields alone", etag("ETag", `"a"`, `"b"`), etag("ETag", `"a"`), true},
		{"the first of two fields differing", etag("ETag", `"b"`, `"a"`), etag("ETag", `"a"`), false},
		{"neither present", etag("ETag"), etag("ETag"), true},
		{"one present, one absent", etag("ETag", `"a"`), etag("ETag"), false},
		{"an empty value is not absent", etag("ETag", ""), etag("ETag"), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := fieldOf(c.a, "ETag") == fieldOf(c.b, "ETag"); got != c.same {
				t.Errorf("same = %v, want %v", got, c.same)
			}
		})
	}
}

// TestUnmarked pins that a compared body holds each redaction as one marker, whatever its length, and grows by no
// byte: two scrubs of a body whose redactions ran to other lengths compare alike, and text that only looks like a
// marker is kept.
func TestUnmarked(t *testing.T) {
	a := `{"D":"` + credential.Redaction(9) + `x` + credential.Redaction(12345) + `"}`
	b := `{"D":"` + credential.Redaction(0) + `x` + credential.Redaction(7) + `"}`
	if ua, ub := string(unmarked([]byte(a))), string(unmarked([]byte(b))); ua != ub || len(ua) > len(a) ||
		len(ub) > len(b) {
		t.Errorf("unmarked gives %q and %q of %q and %q", ua, ub, a, b)
	}
	for _, kept := range []string{`<redacted:x>`, `<redacted:01>`, `<<`, `<redacted:` + strings.Repeat("9", 30) + `>`} {
		if got := string(unmarked([]byte(kept))); got != kept {
			t.Errorf("unmarked(%q) = %q, want it kept", kept, got)
		}
	}
	if got := string(unmarked([]byte(credential.Redaction(9) + credential.Redaction(9)))); got != oneMarker+oneMarker {
		t.Errorf("two redactions side by side are %q", got)
	}
}
