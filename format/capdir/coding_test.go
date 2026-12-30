// SPDX-License-Identifier: BSD-3-Clause

package capdir_test

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"testing"

	"github.com/sineferro/libhootl/files/bounded"
	"github.com/sineferro/roost/format/capdir"
)

const plain = `{"a":"fake-pass"}`

// codings are plain in each coding, by its name and by raw where a deflate body has no wrapper.
func codings() map[string][]byte {
	var gz, zl, raw bytes.Buffer
	fw, _ := flate.NewWriter(&raw, flate.BestSpeed)
	for _, w := range []io.WriteCloser{gzip.NewWriter(&gz), zlib.NewWriter(&zl), fw} {
		_, _ = w.Write([]byte(plain))
		_ = w.Close()
	}
	return map[string][]byte{"gzip": gz.Bytes(), "deflate": zl.Bytes(), "raw": raw.Bytes()}
}

func TestDecoder(t *testing.T) {
	in := codings()
	gz, zl, raw := in["gzip"], in["deflate"], in["raw"]
	bad := bytes.Clone(zl)
	bad[len(bad)-1] ^= 1
	const most = int64(len(plain))
	for _, c := range []struct {
		name, coding string
		body         []byte
		most         int64
		want         string // what every reader is given
		err, one     error  // how it ends, and how where one stream is all there may be
	}{
		{"gzip", "gzip", gz, most, plain, nil, nil},
		{"deflate in zlib", "deflate", zl, most, plain, nil, nil},
		{"deflate raw", "deflate", raw, most, plain, nil, nil},
		{"no bytes", "gzip", nil, most, "", nil, nil},
		{"one byte past the bound", "deflate", zl, most - 1, plain[:most-1], bounded.ErrTooLong, bounded.ErrTooLong},
		{"cut off", "deflate", raw[:len(raw)-4], most, "", capdir.ErrCoding, capdir.ErrCoding},
		{"zlib of a bad sum is not tried as raw", "deflate", bad, most, plain, capdir.ErrCoding, capdir.ErrCoding},
		{"not gzip", "gzip", raw, most, "", capdir.ErrCoding, capdir.ErrCoding},
		{"bytes after zlib", "deflate", append(bytes.Clone(zl), 'x'), most, plain, nil, capdir.ErrCoding},
		{"bytes after raw", "deflate", append(bytes.Clone(raw), 'x'), most, plain, nil, capdir.ErrCoding},
		{"bytes after gzip", "gzip", append(bytes.Clone(gz), 'x'), most, plain, capdir.ErrCoding, capdir.ErrCoding},
		{"an empty gzip after gzip", "gzip", append(bytes.Clone(gz), empty()...), most, plain, nil, capdir.ErrCoding},
	} {
		t.Run(c.name, func(t *testing.T) {
			for one, want := range map[bool]error{false: c.err, true: c.one} {
				body := bytes.NewReader(c.body)
				d := capdir.NewDecoder(c.coding, body, c.most, one)
				got, err := io.ReadAll(d)
				if err != want || d.Err != want || !bytes.HasPrefix(got, []byte(c.want)) ||
					want == nil && len(got) != len(c.want) {
					t.Errorf("one %t: read %q, %v (Err %v), want %q, %v", one, got, err, d.Err, c.want, want)
				}
				if want == nil && body.Len() != 0 {
					t.Errorf("one %t: %d bytes of the body left unread", one, body.Len())
				}
			}
		})
	}
	for name, body := range in {
		coding := name
		if name == "raw" {
			coding = "deflate"
		}
		if d := capdir.NewDecoder(coding, bytes.NewReader(body), most, true); d.Zlib != (name == "deflate") {
			t.Errorf("%s: in zlib %t", name, d.Zlib)
		}
	}
}

func empty() []byte {
	var b bytes.Buffer
	_ = gzip.NewWriter(&b).Close()
	return b.Bytes()
}

// FuzzDecoded holds that a coded body reads to no more than its bound, whatever its bytes, that it ends short only with
// the error that says why, one a capture tells apart, and that a body of one stream reads alike however it is read.
func FuzzDecoded(f *testing.F) {
	in := codings()
	gz := in["gzip"]
	f.Add("gzip", gz, int64(64))
	f.Add("gzip", gz, int64(3))
	f.Add("gzip", gz[:len(gz)-6], int64(64))
	f.Add("gzip", append(bytes.Clone(gz), 0), int64(64))
	f.Add("deflate", in["deflate"], int64(64))
	f.Add("deflate", in["raw"], int64(64))
	f.Add("deflate", []byte{0x78, 0x9c, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01}, int64(8))
	f.Add("deflate", []byte("not deflate"), int64(8))
	f.Add("gzip", []byte{}, int64(8))
	f.Fuzz(func(t *testing.T, coding string, body []byte, limit int64) {
		if coding != "gzip" {
			coding = "deflate"
		}
		limit = max(0, limit%(1<<16))
		d := capdir.NewDecoder(coding, bytes.NewReader(body), limit, false)
		got, err := io.ReadAll(io.LimitReader(d, 1<<20))
		switch {
		case err != d.Err:
			t.Fatalf("the read ended with %v, but for %v", err, d.Err)
		case int64(len(got)) > limit:
			t.Fatalf("it read %d bytes past a bound of %d", len(got), limit)
		case err != nil && !errors.Is(err, capdir.ErrCoding) && !errors.Is(err, bounded.ErrTooLong):
			t.Fatalf("it ended for %v", err)
		}
		one, oneErr := io.ReadAll(capdir.NewDecoder(coding, bytes.NewReader(body), limit, true))
		if oneErr == nil && (err != nil || !bytes.Equal(one, got)) {
			t.Fatalf("a body of one stream read otherwise: %v", err)
		}
	})
}
