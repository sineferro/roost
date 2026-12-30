// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"bytes"
	"cmp"
	"errors"
	"io"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/format/capdir"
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
// and it says whether either dropped bytes. Its reading ends at the first error of the body, kept in cut; a coded body
// that ended so before any byte decoded has no file.
func (s *state) bodyFile(seq int, head [][2]string, body io.Reader, cut *error, coded bool) (*capdir.Body, bool, error) {
	first := s.secrets.scrub.Reader(body)
	kept := &keptTo{r: s.secrets.common.Reader(first), left: s.r.Limits.MaxBody}
	end := &ended{r: kept, cut: cut, none: coded}
	file, err := s.w.Body(seq, head, end)
	switch {
	case errors.Is(err, errNothing):
		return nil, false, nil
	case err != nil || !end.again:
		return file, kept.over, err
	}
	killHook("again", seq)
	text := credential.Whole
	if kept.over {
		text = credential.Cut // a form the cut ran through is not whole in the file, and Again would keep its start
	}
	rekept := &keptTo{left: s.r.Limits.MaxBody}
	file, err = s.w.Rescrub(seq, func(r io.Reader) io.Reader {
		rekept.r = first.Again(r, text)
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

// ended is r ending at its first error other than io.EOF, kept in cut, so a body file keeps what came before an
// unclean end: unless none, when nothing came, so no file is written. A scrub's asking for a second pass is no unclean
// end, and kept in again.
type ended struct {
	r     io.Reader
	cut   *error
	none  bool
	n     int64
	again bool
}

// errNothing is a decoded body that ended uncleanly before any byte: it has no file.
var errNothing = errors.New("nothing decoded")

func (e *ended) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	e.n += int64(n)
	if err == nil || err == io.EOF {
		return n, err
	}
	if e.again = errors.Is(err, credential.ErrAgain); err == credential.ErrAgain {
		return n, io.EOF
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
