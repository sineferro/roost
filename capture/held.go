// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bytes"
	"io"

	"github.com/sineferro/libhootl/files/bounded"
	"github.com/sineferro/roost/format/capdir"
)

// heldBack are the requests sent before the run knows every secret their answers may echo: nothing is written of them until
// commit, though the run goes on from their replies.
type heldBack struct {
	on      bool // from the root GET until the login's token is known, and a resume's root checked
	sent    []*exchange
	drop    bool   // their bodies are dropped, not written: a token the run refused may be in them
	session string // the one a held login made
	known   int    // the held logins, one at most, whose outcome tells what became of their session
}

// commit writes the requests do held, in order, and holds no more: their body files and lines, the journal
// after each but the last, as though each had been written as it came. It returns the first one's body file, if any,
// and whether that file holds less than the body the run read whole.
func (s *state) commit() (*capdir.Body, bool) {
	sent := s.held.sent
	s.held.sent, s.held.on = nil, false
	var first *capdir.Body
	var shorter bool
	for i, x := range sent {
		if i > 0 {
			s.flush()
		}
		if cut := s.release(x); i == 0 {
			first, shorter = x.file, cut
		}
	}
	if s.held.session != "" {
		s.took(s.held.session)
		s.held.session = ""
	}
	s.j.UnnamedLogins -= s.held.known
	s.held.known = 0
	return first, shorter
}

// release writes x, a request held, and says whether its body file holds less than the body the run read whole.
func (s *state) release(x *exchange) (shorter bool) {
	if x.head != nil && !s.held.drop {
		var none error
		body := io.MultiReader(bytes.NewReader(x.kept.Bytes()), &failing{x.cut})
		var past bool
		x.file, past, x.werr = s.bodyFile(x.seq, x.head, body, &none, x.coding != "")
		if shorter = past && x.rep.err == nil; shorter {
			x.rep.err = bounded.ErrTooLong // the run went on from the body as read; the line tells of the file
		}
		switch {
		case x.werr != nil:
			s.refusedWrite(x.werr)
		case x.file != nil:
			x.file.Coding = x.coding
			killHook("body", x.seq)
		}
	}
	s.line(x)
	return shorter
}
