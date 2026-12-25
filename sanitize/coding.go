// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"
	"strings"

	"github.com/sineferro/roost/format/capdir"
)

// maxDecoded is the most bytes a body decodes to.
const maxDecoded = 64 << 20

// opened is a body as it is read: its content, decoded when its coding is one that is read.
type opened struct {
	plain  []byte
	coding string // gzip or deflate; empty for none
	zlib   bool   // a deflate body is zlib-wrapped
	dirty  bool   // a gzip header carries what writing the body again drops
	opaque bool   // a coding that is not read, or a body not settled to be decoded
	bom    bool   // plain had a leading byte-order mark, which out writes back
}

// unmarked is o with the byte-order mark cut from its content, as a JSON reader ignores it.
func (o opened) unmarked() opened {
	if !o.opaque {
		o.plain, o.bom = cutBOM(o.plain)
	}
	return o
}

// codingOf is a response's one content coding, as capdir.ContentCoding reads it.
func codingOf(headers [][2]string) (string, bool) {
	var values []string
	for _, h := range headers {
		if strings.EqualFold(h[0], "Content-Encoding") {
			values = append(values, h[1])
		}
	}
	return capdir.ContentCoding(values)
}

// budget settles which coded bodies a run decodes, in reading order: each within the cap and within what is left
// of the run's budget of decoded bytes. A body refused is charged what was inflated, which bounds the time spent
// inflating as well as the bytes held.
type budget struct {
	left    int64
	most    int64       // the most a body decodes to
	sizes   map[int]int // what a body decodes to, by its place in reading order
	scratch []byte      // what the first pass reads each body into
}

func newBudget() *budget {
	return &budget{left: decodeBudget(), most: decodeCap(), sizes: map[int]int{}}
}

// held is the most a body decodes to that the first pass holds as it inflates; a longer one is counted first and
// read again once it fits, so a body refused past the cap is never held.
const held = 1 << 20

// first reads body key in the first pass over the bodies, deciding whether it is decoded: within the cap and what
// is left of the budget. A body of at most held bytes is inflated once; the content returned is good until the next
// call.
func (b *budget) first(key int, headers [][2]string, data []byte) opened {
	return b.firstRead(key, headers, data).unmarked()
}

func (b *budget) firstRead(key int, headers [][2]string, data []byte) opened {
	c, ok := codingOf(headers)
	if !ok || c == "" || len(data) == 0 || b.left <= 0 {
		return b.read(key, headers, data)
	}
	w := &spill{b: b.scratch[:0]}
	o, err := decodeTo(c, data, w, min(b.most, b.left))
	b.scratch, b.left = w.b, b.left-int64(w.n)
	if err != nil {
		return opened{plain: data, opaque: true}
	}
	b.sizes[key] = w.n
	if w.over {
		return b.read(key, headers, data)
	}
	o.plain = w.b
	return o
}

// settled lets go of what the first pass read into.
func (b *budget) settled() { b.scratch = nil }

// spill takes writes into a buffer it grows up to held bytes, past which it only counts them.
type spill struct {
	b    []byte
	n    int
	over bool
}

func (w *spill) Write(p []byte) (int, error) {
	if w.over = w.over || w.n+len(p) > held; !w.over {
		if len(w.b)+len(p) > cap(w.b) {
			grown := make([]byte, len(w.b), min(held, max(2*cap(w.b), len(w.b)+len(p), 64<<10)))
			copy(grown, w.b)
			w.b = grown
		}
		w.b = append(w.b, p...)
	}
	w.n += len(p)
	return len(p), nil
}

// open reads body key with the headers of its response, decoded when the first pass let it be. An empty body holds no
// stream to read, so it is no content.
func (b *budget) open(key int, headers [][2]string, data []byte) opened {
	return b.read(key, headers, data).unmarked()
}

func (b *budget) read(key int, headers [][2]string, data []byte) opened {
	c, ok := codingOf(headers)
	if !ok {
		return opened{plain: data, opaque: len(data) > 0}
	}
	if c == "" || len(data) == 0 {
		return opened{plain: data}
	}
	n, ok := b.sizes[key]
	if !ok {
		return opened{plain: data, opaque: true}
	}
	buf := bytes.NewBuffer(make([]byte, 0, n+bytes.MinRead)) // the room it asks for before each read, so it never grows
	o, err := decodeTo(c, data, buf, int64(n))
	if err != nil {
		return opened{plain: data, opaque: true}
	}
	o.plain = buf.Bytes()
	return o
}

// decodeTo reads one stream of the coding into dst, and returns how it is coded. It refuses a stream past most bytes, cut
// off, failing its checksum or followed by any byte.
func decodeTo(c string, data []byte, dst io.Writer, most int64) (opened, error) {
	d := capdir.NewDecoder(c, bytes.NewReader(data), most, true)
	n, err := io.Copy(dst, d)
	counted("decoded", int(n))
	h := d.Gzip
	dirty := h.Name != "" || h.Comment != "" || h.Extra != nil || !h.ModTime.IsZero()
	return opened{coding: c, zlib: d.Zlib, dirty: dirty}, err
}

// out is the bytes a body is written as once swept to content: as it was read when nothing changed, else the
// content coded again as it was read, at a fixed level.
func (o opened) out(original, content []byte) []byte {
	if o.coding == "" || o.opaque {
		if o.bom {
			return append([]byte(bom), content...)
		}
		return content
	}
	if bytes.Equal(content, o.plain) && !o.dirty {
		return original
	}
	var b bytes.Buffer
	var w io.WriteCloser
	switch {
	case o.coding == "gzip":
		w, _ = gzip.NewWriterLevel(&b, gzip.BestCompression)
	case o.zlib:
		w, _ = zlib.NewWriterLevel(&b, zlib.BestCompression)
	default:
		w, _ = flate.NewWriter(&b, flate.BestCompression)
	}
	if o.bom {
		_, _ = w.Write([]byte(bom))
	}
	_, _ = w.Write(content)
	_ = w.Close()
	return b.Bytes()
}
