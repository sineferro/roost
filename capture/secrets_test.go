// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bytes"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/clock"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/credential"
	"github.com/sineferro/roost/internal/journal"
	"github.com/sineferro/roost/wire"
)

// TestIssuedBounded pins that the digests kept for the journal are bounded, by tokens and by the lengths among
// them, the oldest dropped and counted, so no journal the run writes is refused; and that a token holding the
// password has none kept. A journal's tokens and hidden sessions are bounded together, the oldest tokens dropped
// before any hidden session, so a hidden session of a new length leaves the journal one a resume reads.
func TestIssuedBounded(t *testing.T) {
	login := func(s *state, token string) { s.secrets.issue(token) }
	fresh := func() *state {
		s := &state{secrets: secrets{key: credential.NewKey("fake-pass", []byte("salt"))}}
		s.secrets.pw.Add("fake-pass")
		return s
	}
	t.Run("by tokens", func(t *testing.T) {
		s := fresh()
		for i := range journal.MaxSecrets + 2 {
			login(s, "tokSameLength000"+string(rune('a'+i)))
		}
		if x := &s.secrets; len(x.issued) != journal.MaxSecrets || x.issuedOut != 2 || lengths(x.issued) > journal.MaxLengths {
			t.Errorf("it keeps %d tokens, %d dropped, want %d and 2", len(x.issued), x.issuedOut, journal.MaxSecrets)
		}
	})
	t.Run("by lengths", func(t *testing.T) {
		s := fresh()
		for i := range journal.MaxSecrets {
			login(s, strings.Repeat("t<\"/\u00e9", 3+7*i)) // escaped in many ways, of many lengths
		}
		x := &s.secrets
		if n := lengths(x.issued); n > journal.MaxLengths || len(x.issued) == journal.MaxSecrets || x.issuedOut == 0 {
			t.Errorf("it keeps %d tokens of %d lengths, %d dropped", len(x.issued), n, x.issuedOut)
		}
	})
	t.Run("none of a token holding the password", func(t *testing.T) {
		s := fresh()
		login(s, "tok-fake-pass-000")
		login(s, "tokPlain4f8e2a0000")
		if len(s.secrets.issued) != 1 || s.secrets.issuedOut != 0 {
			t.Errorf("it keeps %d tokens, %d dropped, want the plain one alone", len(s.secrets.issued), s.secrets.issuedOut)
		}
	})
	t.Run("a hidden session of a new length drops the oldest token, not itself", func(t *testing.T) {
		var tokens [][]journal.Digest
		for i := range journal.MaxLengths {
			if i%8 == 0 {
				tokens = append(tokens, nil)
			}
			tokens[len(tokens)-1] = append(tokens[len(tokens)-1], journal.Digest{Len: i + 1})
		}
		hidden := []journal.Digest{{Len: journal.MaxLengths + 1}}
		kept, still, out, lost := fitted(tokens, hidden)
		if n := lengths(append(kept, still)); n > journal.MaxLengths || len(still) != 1 || out != 1 || lost != 0 ||
			len(kept) != len(tokens)-1 {
			t.Errorf("it keeps %d tokens and %d hidden of %d lengths, %d and %d dropped", len(kept), len(still), n, out,
				lost)
		}
		if kept, still, out, lost := fitted(tokens, nil); len(kept) != len(tokens) || len(still) != 0 || out+lost != 0 {
			t.Errorf("within the bound it drops %d tokens and %d hidden", out, lost)
		}
	})
	t.Run("a run's journal, its tokens at the bound, keeps a session of a new length hidden within it", func(t *testing.T) {
		s := fresh()
		s.r, s.secrets.salt = &Run{Clock: clock.NewDriven(time.Unix(0, 0))}, make([]byte, 32)
		const token = "tokHiddenPath0000"
		login(s, token)
		path := "/redfish/v1/SessionService/Sessions/" + token
		var tokens [][]journal.Digest // in its place, tokens of as many lengths as a journal holds, none the path's
		for i := range journal.MaxLengths {
			if i%8 == 0 {
				tokens = append(tokens, nil)
			}
			tokens[len(tokens)-1] = append(tokens[len(tokens)-1], journal.Digest{Len: len(path) + 1 + i})
		}
		s.secrets.issued = tokens
		s.undeleted = []string{path}
		j := s.journal()
		if n := lengths(append(slices.Clone(j.Secrets), j.HiddenSessions)); n > journal.MaxLengths ||
			len(j.HiddenSessions) != 1 || j.HiddenSessions[0].Len != len(path) || j.SessionsDropped != 0 ||
			j.SecretsDropped != 1 || len(j.Secrets) != len(s.secrets.issued)-1 {
			t.Errorf("the journal holds %d lengths, hidden %+v, %d sessions and %d tokens dropped; want at most %d, the "+
				"session kept and the oldest token dropped", n, j.HiddenSessions, j.SessionsDropped, j.SecretsDropped,
				journal.MaxLengths)
		}
	})
	t.Run("hidden sessions alone past the bound drop the latest", func(t *testing.T) {
		var hidden []journal.Digest
		for i := range journal.MaxLengths + 1 {
			hidden = append(hidden, journal.Digest{Len: i + 1})
		}
		if _, still, _, lost := fitted(nil, hidden); len(still) != journal.MaxLengths || lost != 1 ||
			still[len(still)-1].Len != journal.MaxLengths {
			t.Errorf("it keeps %d hidden, %d dropped", len(still), lost)
		}
	})
}

// A credential of a header past the bounds on how many the scrub looks for, or how long, is left out, and the log says so
// once; those a run holds are not counted again; and none displaces a login's token from the journal.
func TestLearnBounded(t *testing.T) {
	cookie := func(i int) string { return fmt.Sprintf("cookie%032dValue", i) }
	answer := func(cookies ...string) *exchange {
		x := &exchange{c: call{method: "GET", phase: capdir.PhaseCrawl}}
		for _, v := range cookies {
			x.fields = append(x.fields, wire.Header{Name: "Set-Cookie", Value: "a=" + v})
		}
		return x
	}
	var many []string
	for i := range maxTaken {
		many = append(many, cookie(i))
	}
	for name, c := range map[string]struct {
		answers []*exchange
		kept    []string
		out     string
	}{
		"as many as are looked for, twice": {answers: []*exchange{answer(many...), answer(many...)}, kept: many},
		"one more": {answers: []*exchange{answer(many...), answer("one1More"), answer("one2More")}, kept: many,
			out: "one1More"},
		"the longest": {answers: []*exchange{answer(strings.Repeat("a1", maxToken/2))},
			kept: []string{strings.Repeat("a1", maxToken/2)}},
		"one longer": {answers: []*exchange{answer(strings.Repeat("a1", maxToken/2) + "b")},
			out: strings.Repeat("a1", maxToken/2) + "b"},
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			s := &state{r: &Run{Log: slog.New(slog.NewTextHandler(&log, nil))}}
			s.secrets.hold(Auth{User: "root", Password: "fake-pass"})
			for _, x := range c.answers {
				s.learn(x)
			}
			for _, v := range c.kept {
				if s.secrets.clean(v) != credential.Redaction(len(v)) {
					t.Errorf("a credential of %d bytes is not looked for", len(v))
				}
			}
			told := strings.Count(log.String(), "level=WARN")
			if out := c.out != ""; out && (s.secrets.within(c.out) || told != 1) || !out && told != 0 {
				t.Errorf("the log tells %d times of one left out", told)
			}
		})
	}
	t.Run("a token is kept for the journal before a cookie", func(t *testing.T) {
		s := &state{r: &Run{}}
		s.secrets.hold(Auth{User: "root", Password: "fake-pass"})
		s.secrets.issue("tokPlain4f8e2a0000")
		token := s.secrets.issued[0]
		s.learn(answer(many...))
		if x := &s.secrets; !slices.Equal(x.issued[0], token) || len(x.issued) != journal.MaxSecrets ||
			x.issuedOut != maxTaken-journal.MaxSecrets {
			t.Errorf("it keeps %d, %d dropped, the token first: %v", len(x.issued), x.issuedOut, slices.Equal(x.issued[0], token))
		}
	})
}
