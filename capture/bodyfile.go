// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bytes"
	"cmp"
	"errors"
	"io"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/credential"
	"github.com/sineferro/roost/wire"
)

// Decoded is body as a capture writes it from an answer with head, and the content coding it was decoded from: gzip or
// deflate, decoded whole to no more than limit bytes. A body that is not so decoded, being of no bytes, of no coding or
// of one a capture does not read, or not decoding whole within limit, is as it came, its coding none.
func Decoded(head []wire.Header, body []byte, limit int64) (string, []byte) {
	coding, ok := capdir.ContentCoding(wire.Values(head, "Content-Encoding"))
	if !ok || coding == "" || len(body) == 0 {
		return "", body
	}
	plain, err := io.ReadAll(capdir.NewDecoder(coding, bytes.NewReader(body), limit, false))
	if err != nil {
		return "", body
	}
	return coding, plain
}

// bodyFile writes request seq's body, scrubbed and kept to --max-body, and when the scrub recalled a form in it, reads
// the file again in its place, so the form is replaced before where it was met too; each writing is kept to the cap,
// and it says whether either dropped bytes. Its reading ends at the first error but io.EOF, kept in cut; a coded body
// that ended so before any byte decoded has no file.
func (s *state) bodyFile(seq int, head [][2]string, body io.Reader, cut *error, coded bool) (*capdir.Body, bool, error) {
	scrubbed := s.secrets.scrub.Reader(body)
	kept := &keptTo{r: s.secrets.common.Reader(scrubbed), left: s.r.Limits.MaxBody}
	file, err := s.w.Body(seq, head, &ended{r: kept, cut: cut, none: coded})
	switch {
	case errors.Is(err, errNothing):
		return nil, false, nil
	case err != nil || !credential.Recalled(scrubbed):
		return file, kept.over, err
	}
	killHook("again", seq)
	again := s.secrets.scrub.Again
	if kept.over {
		again = s.secrets.scrub.AgainCut // a form the cut ran through is not whole in the file, and Again would keep its start
	}
	rekept := &keptTo{left: s.r.Limits.MaxBody}
	file, err = s.w.Rescrub(seq, func(r io.Reader) io.Reader {
		rekept.r = again(r)
		return rekept
	})
	return file, kept.over || rekept.over, err
}

// keptTo is r kept to left bytes, the most a body file holds, which a redaction longer than what it replaces can
// pass though the body read did not. Past them it reads r to its end, so the scrub and the connection see the whole
// body, and over says bytes were dropped.
type keptTo struct {
	r    io.Reader
	left int64
	over bool
}

func (k *keptTo) Read(p []byte) (int, error) {
	if k.left == 0 {
		n, err := io.Copy(io.Discard, k.r)
		k.over = k.over || n > 0
		return 0, cmp.Or(err, io.EOF)
	}
	n, err := k.r.Read(p[:min(int64(len(p)), k.left)])
	k.left -= int64(n)
	return n, err
}

// ending is a body that tells the scrub when it ended uncleanly, cut short or past the cap, as a read error.
type ending struct {
	r     io.Reader
	clean func() bool
}

func (e *ending) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err == io.EOF && !e.clean() {
		err = errUnclean
	}
	return n, err
}

// errUnclean is a body that did not end at its own end; the exchange's error says how.
var errUnclean = errors.New("a body ended uncleanly")

// ended is r ending at its first error other than io.EOF, kept in cut, so a body file keeps what came before an
// unclean end: unless none, when nothing came, so no file is written.
type ended struct {
	r    io.Reader
	cut  *error
	none bool
	n    int64
}

// errNothing is a decoded body that ended uncleanly before any byte: it has no file.
var errNothing = errors.New("nothing decoded")

func (e *ended) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	e.n += int64(n)
	if err == nil || err == io.EOF {
		return n, err
	}
	*e.cut = err
	if e.none && e.n == 0 {
		return 0, errNothing
	}
	return n, io.EOF
}

// failing is a reader that fails with err, or ends when err is nil.
type failing struct{ err error }

func (f *failing) Read([]byte) (int, error) { return 0, cmp.Or(f.err, io.EOF) }
