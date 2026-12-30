// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
)

const (
	// minSpelled is the shortest secret that is looked for in more than its plain spelling: the hex of a shorter one is a number
	// like any other.
	minSpelled = 4
	// maxSpelledBytes bounds the bytes of all secrets that are, as each takes up to some 200 bytes of memory.
	maxSpelledBytes = 1 << 20
)

// errTooSecret says that the secrets of a run pass maxSpelledBytes together.
var errTooSecret = errors.New("the secrets to look for are more than 1 MiB together")

// secrets are the secrets of a run, which it finds in a text however a program would write them there. The sweep looks for
// each as it is besides, as for any other original. So where a secret stands plain between other words, the sweep's rules for
// words hold, and it is found in another case too.
type secrets struct {
	any    credential.Scrub  // wherever they stand
	common credential.Common // as whole words, as they may stand in other text by chance
	bytes  int
	// lastIn and last are the last text and what stands in it: the sweep reads each text several times.
	lastIn string
	last   [][2]int
}

// add takes v as a secret. word says that it is an ordinary word too.
func (s *secrets) add(v string, word bool) error {
	if len(v) < minSpelled || len(v) > rules.MaxValue {
		return nil // the sweep has it as it is
	}
	if s.bytes += len(v); s.bytes > maxSpelledBytes {
		return errTooSecret
	}
	if word || credential.IsCommon(v) {
		s.common.Add(v)
	} else {
		s.any.Add(v)
	}
	return nil
}

// in is where secrets stand in t, but for the redactions that t holds already.
func (s *secrets) in(t string) [][2]int {
	if s == nil || s.bytes == 0 || len(t) < minSpelled {
		return nil
	}
	if t != s.lastIn {
		s.last = append(redactedIn(t, s.any.String), redactedIn(t, s.common.String)...)
		s.lastIn = t
	}
	return s.last
}

// redactedIn is each part of t that scrub writes a redaction for, but for the redactions that t holds already.
func redactedIn(t string, scrub func(string) string) [][2]int {
	var out [][2]int
	at := 0
	for _, m := range append(markers(t), [2]int{len(t), len(t)}) {
		piece := t[at:m[0]]
		for r := scrub(piece); r != piece && r != ""; {
			n := credential.MarkedAt(r)
			if n == 0 {
				r, at = r[1:], at+1
				continue
			}
			size, _ := strconv.Atoi(strings.Trim(r[:n], "<redact:>"))
			out = append(out, [2]int{at, at + size})
			r, at = r[n:], at+size
		}
		at = m[1]
	}
	return out
}

// secretsIn are the secrets in t. One that stands there plain has the pattern of its own, and so the rules for a word.
func (s *sweeper) secretsIn(t string) []hit {
	var out []hit
	for _, sp := range s.spelled.in(t) {
		pat, plain := s.secrets[strings.ToLower(t[sp[0]:sp[1]])]
		if !plain {
			pat = s.spelledPat
		}
		out = append(out, hit{at: sp[0], end: sp[1], pat: pat})
	}
	return out
}

// bytesIn are the runs of spelledBytes in t.
func (s *sweeper) bytesIn(t string) []hit {
	var out []hit
	for _, sp := range s.spelledBytes(t) {
		out = append(out, hit{at: sp[0], end: sp[1], pat: s.spelledPat})
	}
	return out
}

// addSpelled has the sweep replace the secrets that spelled finds.
func (s *sweeper) addSpelled(spelled *secrets) {
	s.spelled, s.spelledPat = spelled, len(s.pats)
	s.texts = append(s.texts, "") // the matcher finds none by it
	repl := func(found string) string { return redaction(len(found)) }
	s.pats = append(s.pats, pattern{class: string(identity.Secret), repl: repl})
}
