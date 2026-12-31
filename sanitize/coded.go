// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"encoding/base64"
	"encoding/hex"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/redact/textset"
	"github.com/sineferro/roost/identity"
)

const (
	// maxLayers is how many codings, one within another, are undone, and maxUndone how many bytes they may give for each of the
	// text.
	maxLayers = 3
	maxUndone = 16
	// minRun is the shortest run of digits or letters that is read as hex or base64.
	minRun = 8
)

// jsonEscape is an escape of JSON, or of a language that writes them so.
var jsonEscape = regexp.MustCompile(`\\(?:u[0-9A-Fa-f]{4}|x[0-9A-Fa-f]{2}|["\\/'&])`)

// reading is a text, or what a part of one decodes to: that part starts at byte at and has size bytes.
type reading struct {
	text     string
	at, size int
	packed   bool // it was in hex or base64
}

// coded are the secrets that t holds in some coding: it decodes t and looks for each as it is. That is a check of what the
// secrets of the sweep find, which look for the coded forms instead, so that a form one of the two does not know is not lost
// on both.
func (s *sweeper) coded(t string) []leftover {
	if len(s.secrets) == 0 {
		return nil
	}
	low := strings.ToLower(t)
	var out []leftover
	layer, room := []reading{{text: t, size: len(t)}}, maxUndone*len(t)
	for range maxLayers {
		var next []reading
		for _, r := range layer {
			for _, d := range r.decoded() {
				if room -= len(d.text); room < 0 {
					return out
				}
				next = append(next, d)
				if s.tells(d, low) {
					out = append(out, leftover{t[d.at : d.at+d.size], identity.Secret, d.at, nil})
				}
			}
		}
		layer = next
	}
	return out
}

// secretSet are the secrets among known.
func secretSet(known []sought) *textset.Set {
	texts := make([]string, len(known))
	for i, o := range known {
		texts[i] = o.secret
	}
	return textset.New(texts, false)
}

// tells says whether r, read from a text that is low in lower case, holds a secret: one that is not likely to stand there by
// chance, or any that stands as the password of user:password. One that the text holds as it is the sweep has reported by itself.
func (s *sweeper) tells(r reading, low string) bool {
	found := false
	s.check.Each(r.text, false, func(at, n, k int) bool {
		text := r.text[at : at+n]
		if !r.packed && strings.Contains(low, strings.ToLower(text)) {
			return true
		}
		telling := !s.known[k].word && (n >= minGluedSecret || !oneKind(text))
		found = found || telling || r.packed && at > 0 && r.text[at-1] == ':' && textset.EndsWord(r.text, at+n)
		return !found
	})
	return found
}

// decoded is what r may stand for: as a whole by the escapes of HTML, a URL and JSON, and each run in it by hex and base64. A run
// may be the middle of a longer one, so it is read from each of its first bytes on that a group may start at.
func (r reading) decoded() []reading {
	var out []reading
	whole := func(text string) {
		if text != r.text {
			out = append(out, reading{text, r.at, r.size, r.packed})
		}
	}
	if strings.Contains(r.text, "&") {
		whole(html.UnescapeString(r.text))
	}
	once, _ := unescaped(r.text)
	whole(once)
	if strings.Contains(r.text, `\`) {
		whole(jsonEscape.ReplaceAllStringFunc(r.text, func(e string) string {
			if len(e) == 2 {
				return e[1:]
			}
			n, _ := strconv.ParseUint(e[2:], 16, 16)
			return string(rune(n))
		}))
	}
	for i := 0; i < len(r.text); i++ {
		start := i
		for i < len(r.text) && (alnum(r.text[i]) || strings.IndexByte("+/-_", r.text[i]) >= 0) {
			i++
		}
		if i-start < minRun {
			continue
		}
		at, size := r.at, r.size
		if r.size == len(r.text) { // r is the text itself, or a part of it as long
			at, size = r.at+start, i-start
		}
		for _, text := range unpacked([]byte(r.text[start:i])) {
			out = append(out, reading{text, at, size, true})
		}
	}
	return out
}

// unpacked is what run may be the hex or the base64 of. It changes run.
func unpacked(run []byte) []string {
	var out []string
	digits := longestHex(run)
	for from := 0; from < 2 && len(digits)-from >= minRun; from++ {
		b := make([]byte, (len(digits)-from)/2)
		if _, err := hex.Decode(b, digits[from:from+2*len(b)]); err == nil {
			out = append(out, string(b))
		}
	}
	for i, c := range run {
		switch c {
		case '-':
			run[i] = '+'
		case '_':
			run[i] = '/'
		}
	}
	for from := 0; from < 4 && len(run)-from >= minRun; from++ {
		part := run[from:]
		if len(part)%4 == 1 {
			part = part[:len(part)-1]
		}
		b := make([]byte, base64.RawStdEncoding.DecodedLen(len(part)))
		if _, err := base64.RawStdEncoding.Decode(b, part); err == nil {
			out = append(out, string(b))
		}
	}
	return out
}

// longestHex is the longest run of hex digits in b.
func longestHex(b []byte) []byte {
	var best []byte
	for i := 0; i < len(b); i++ {
		from := i
		for i < len(b) && isHexDigit(b[i]) {
			i++
		}
		if i-from > len(best) {
			best = b[from:i]
		}
	}
	return best
}
