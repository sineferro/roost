// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"iter"
	"maps"
	"regexp"
	"slices"

	"github.com/sineferro/libhootl/redact/texturl"
)

// loginMatcher is the matcher of the finding of a text that may be the login of a URL. A run hides the text and tells of it.
const loginMatcher = "login"

// logins are the texts that look like the login of a URL and are none, as a person said in a waiver. A nil one knows of none.
type logins struct {
	key []byte
	// none are the marks of those of the input, each with the length of its text.
	none map[string]int
	// written are those texts as they stand in the output, where names and values in them are replaced.
	written map[string]bool
}

func newLogins(key []byte, waivers []Waiver) *logins {
	l := &logins{key: key, none: map[string]int{}, written: map[string]bool{}}
	for _, w := range waivers {
		if w.NotLogin {
			l.none[w.URL] = w.Length
		}
	}
	return l
}

// writtenLogins are those of an output that is verified, by its report's list.
func writtenLogins(texts []string) *logins {
	l := &logins{written: map[string]bool{}}
	for _, t := range texts {
		l.written[t] = true
	}
	return l
}

// markForm is the form of a mark.
var markForm = regexp.MustCompile(`^[0-9a-f]{16}$`)

// mark names a text that may be a login without telling anything of it: a MAC under the run's key, so that nobody without the key
// can check a guess. A waiver that gives it holds for that text and no other, whatever comes to stand at its place.
func (l *logins) mark(text string) string {
	h := hmac.New(sha256.New, l.key)
	h.Write([]byte("roost-login\x00" + text))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// known says whether text is no login.
func (l *logins) known(text string) bool {
	return l != nil && (l.written[text] || len(l.none) > 0 && l.none[l.mark(text)] == len(text))
}

// urls are the parts of the URLs in t.
func (l *logins) urls(t string) iter.Seq[texturl.Part] {
	if l == nil || len(l.none)+len(l.written) == 0 {
		return texturl.In(t)
	}
	return texturl.Settled(t, l.known)
}

// wrote notes the texts of the output t that are no logins, all others being hidden.
func (l *logins) wrote(t string) {
	for p := range texturl.In(t) {
		if p.Kind == texturl.Unclear {
			l.written[t[p.Start:p.End]] = true
		}
	}
}

// list is what a report tells a verify.
func (l *logins) list() []string { return slices.Sorted(maps.Keys(l.written)) }

// readings calls f with the parts of the URLs in t, and where it is not known whether some are of a login, once more with them
// as if they were of none: what each reading finds is an original.
func (l *logins) readings(t string, f func(iter.Seq[texturl.Part]) error) error {
	unclear := false
	err := f(func(yield func(texturl.Part) bool) {
		for p := range l.urls(t) {
			unclear = unclear || p.Kind == texturl.Unclear
			if !yield(p) {
				return
			}
		}
	})
	if err != nil || !unclear {
		return err
	}
	return f(texturl.Settled(t, func(string) bool { return true }))
}

// doubt is a text that may be the login of a URL: its mark, its length, and where it starts in the string that was read.
type doubt struct {
	mark       string
	at, length int
}

// doubted is a doubt at its place.
type doubted struct {
	placeRef
	doubt
}

// doubt notes what a sweep of the string at a place hid, or left since a waiver says that it is no login. Past the first
// maxKeptOf places of a text, no more are told: one waiver settles all.
func (w *written) doubt(file string, path []string, index []bool, ds []doubt) {
	for _, d := range ds {
		if w.doubtsOf == nil {
			w.doubtsOf = map[string]int{}
		}
		if w.doubtsOf[d.mark]++; w.doubtsOf[d.mark] <= maxKeptOf {
			w.doubts = append(w.doubts, doubted{placeRef{file, slices.Clone(path), slices.Clone(index)}, d})
		}
	}
}
