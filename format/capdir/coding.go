// SPDX-License-Identifier: BSD-3-Clause

package capdir

import (
	"bufio"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"strings"

	"github.com/sineferro/libhootl/files/bounded"
)

// ContentCoding is the one content coding a response's Content-Encoding values name, gzip or deflate, empty for none or
// identity. It says false for a coding that is not read and for more than one.
func ContentCoding(values []string) (string, bool) {
	var all []string
	for c := range strings.SplitSeq(strings.Join(values, ","), ",") {
		if c = strings.ToLower(strings.TrimSpace(c)); c != "" && c != "identity" {
			all = append(all, c)
		}
	}
	switch {
	case len(all) == 0:
		return "", true
	case len(all) == 1 && (all[0] == "gzip" || all[0] == "x-gzip"):
		return "gzip", true
	case len(all) == 1 && all[0] == "deflate":
		return "deflate", true
	}
	return "", false
}

// ErrCoding is a body in a content coding that is not read, or one that stops decoding.
var ErrCoding = errors.New("a content coding not read")

// Decoder reads a body decoded from its content coding, as far as it decodes and to no more than a bound: at bytes that
// do not decode, or past the bound, it ends, and Err, ErrCoding or bounded.ErrTooLong, says why.
type Decoder struct {
	Zlib bool        // a deflate body is wrapped in zlib
	Gzip gzip.Header // of a gzip body
	Err  error

	r    io.Reader
	src  io.Reader // the body as sent
	left int64
	one  bool
}

// NewDecoder is body decoded from coding, gzip or deflate, which a server sends zlib-wrapped or raw, to no more than most
// bytes. Where one is set, a body with anything after its first stream does not decode; else gzip streams after one another
// are one body, and what follows a deflate stream is dropped.
func NewDecoder(coding string, body io.Reader, most int64, one bool) *Decoder {
	br := bufio.NewReader(body)
	d := &Decoder{r: br, src: br, left: most, one: one}
	var err error
	switch h, _ := br.Peek(2); {
	case len(h) == 0:
		// No bytes on the wire are an empty body, whatever its coding says.
	case coding == "gzip":
		var zr *gzip.Reader
		if zr, err = gzip.NewReader(br); err == nil {
			zr.Multistream(!one)
			d.r, d.Gzip = zr, zr.Header
		}
	case len(h) == 2 && h[0]&0x0f == 8 && (uint16(h[0])<<8|uint16(h[1]))%31 == 0:
		// The header of zlib, which no raw stream starts with: read as one, it is a stored block whose padding is not zero.
		d.r, err = zlib.NewReader(br)
		d.Zlib = true
	default:
		d.r = flate.NewReader(br)
	}
	if err != nil {
		d.Err = ErrCoding
	}
	return d
}

func (d *Decoder) Read(p []byte) (int, error) {
	if d.Err != nil {
		return 0, d.Err
	}
	if len(p) == 0 {
		return 0, nil
	}
	n, err := d.r.Read(p[:min(int64(len(p)), d.left+1)])
	if int64(n) > d.left {
		n, d.Err = int(d.left), bounded.ErrTooLong
	}
	d.left -= int64(n)
	switch {
	case d.Err != nil:
		return n, nil // the fault is told at the next read, once these bytes are taken
	case err != nil && err != io.EOF:
		d.Err = ErrCoding
		return n, nil
	case err == io.EOF:
		// A deflate stream ends before the body does, and a body not read to its end costs the connection. What its
		// reading meets there is the exchange's to tell.
		if past, _ := io.Copy(io.Discard, d.src); past > 0 && d.one {
			d.Err = ErrCoding
			return n, nil
		}
	}
	return n, err
}
