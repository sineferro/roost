// SPDX-License-Identifier: BSD-3-Clause

package capdir

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"slices"

	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/strictjson"
)

// ReadMarker reads the marker of the capture directory at dir: a regular file, at most marker.MaxLine bytes, of one
// marker line.
func ReadMarker(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return ReadMarkerIn(root)
}

// ReadMarkerIn is ReadMarker for the directory root is open on.
func ReadMarkerIn(root *os.Root) ([]byte, error) {
	f, err := atrest.OpenRegular(root, marker.Name, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	line, err := io.ReadAll(io.LimitReader(f, marker.MaxLine+1))
	if err != nil {
		return nil, err
	}
	if err := checkMarker(line); err != nil {
		return nil, err
	}
	return line, nil
}

// lines are the lines of r, each with its newline, which a last line torn off lacks. They end at the first error: ErrLong
// for a line over MaxLine bytes, before more of it is held.
func lines(r io.Reader) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		br := bufio.NewReaderSize(r, 64<<10)
		var line []byte
		for {
			part, err := br.ReadSlice('\n')
			if len(line)+len(part) > MaxLine {
				yield(nil, ErrLong)
				return
			}
			line = append(line, part...)
			switch {
			case err == bufio.ErrBufferFull:
				continue
			case err == io.EOF:
				if len(line) > 0 {
					yield(line, nil)
				}
				return
			case !yield(line, err) || err != nil:
				return
			}
			line = nil
		}
	}
}

// Place is a refusal of one of a directory's files, at a line of it where Line is above zero. File and Line name the
// place, and Err, the cause, says what is wrong in fixed words.
type Place struct {
	File string
	Line int
	Err  error
}

func (p *Place) Error() string {
	if p.Line > 0 {
		return fmt.Sprintf("capdir: %s line %d: %v", p.File, p.Line, p.Err)
	}
	return fmt.Sprintf("capdir: %s: %v", p.File, p.Err)
}

func (p *Place) Unwrap() error { return p.Err }

// in is err placed in the file name, unless it is placed already.
func in(name string, err error) error {
	if _, placed := errors.AsType[*Place](err); err == nil || placed {
		return err
	}
	return &Place{File: name, Err: err}
}

// later is err, told as one of a file that a later release may read where the format or a member is not known here. tool is the
// tool text of the capture.
func later(err error, tool string) error {
	if _, told := errors.AsType[*marker.Later](err); told ||
		!errors.Is(err, ErrFormat) && !errors.Is(err, strictjson.ErrUnknown) {
		return err
	}
	return &marker.Later{Text: tool, Err: err}
}

// EachLink calls f with each link, in order, read from links.jsonl a line at a time, each at most MaxLine bytes.
func (d *Dir) EachLink(f func(Link) error) error {
	file, err := atrest.OpenRegular(d.root, "links.jsonl", os.O_RDONLY)
	if err != nil {
		return in("links.jsonl", err)
	}
	defer file.Close()
	most := d.linkSize
	n, read := 0, int64(0)
	for line, err := range lines(io.LimitReader(file, most+1)) {
		n++
		if errors.Is(err, ErrLong) {
			return fmt.Errorf("capdir: links.jsonl line %d: %w", n, err)
		}
		if err != nil {
			return err
		}
		if read += int64(len(line)); read > most {
			return fmt.Errorf("capdir: links.jsonl over %d bytes: %w", most, ErrLimit)
		}
		if most := d.bounds.Links; most > 0 && n > most {
			return fmt.Errorf("capdir: links.jsonl over %d lines: %w", most, ErrLimit)
		}
		var l Link
		if err := strictjson.Decode(line, &l); err != nil {
			return later(&Place{File: "links.jsonl", Line: n, Err: err}, d.Capture.Tool)
		}
		if err := checkLink(l); err != nil {
			return &Place{File: "links.jsonl", Line: n, Err: err}
		}
		if err := f(l); err != nil {
			return err
		}
	}
	return nil
}

func (d *Dir) read() error {
	data, err := d.file("capture.json", MaxLine)
	if err != nil {
		return in("capture.json", err)
	}
	if d.Capture, err = parseCapture(data); err != nil {
		return err
	}
	if d.Requests, err = d.readRequests(); err != nil {
		return in("requests.jsonl", err)
	}
	if d.linkSize, err = d.sized("links.jsonl", MaxLinkFile); err != nil {
		return in("links.jsonl", err)
	}
	if data, err = d.file("probes.jsonl", MaxLine); err != nil {
		return in("probes.jsonl", err)
	}
	if d.Probes, err = parseLines[Probe](data, "probes.jsonl"); err != nil {
		return in("probes.jsonl", err)
	}
	for i, p := range d.Probes {
		if err := checkProbe(p); err != nil {
			return &Place{File: "probes.jsonl", Line: i + 1, Err: err}
		}
	}
	most := int64(MaxLinkFile)
	if d.bounds.Volatile > 0 {
		most = min(most, d.bounds.Volatile)
	}
	if data, err = d.file("volatile.json", most); err != nil {
		return in("volatile.json", err)
	}
	if err := entriesWithin(data); err != nil {
		return in("volatile.json", err)
	}
	if err := strictjson.Decode(data, &d.Volatile); err != nil {
		return in("volatile.json", err)
	}
	if err := checkVolatile(d.Volatile); err != nil {
		return in("volatile.json", err)
	}
	return nil
}

// parseCapture is capture.json, refused as Open refuses it.
func parseCapture(data []byte) (Capture, error) {
	var c Capture
	if err := checkFormat(data); err != nil {
		return Capture{}, later(in("capture.json", err), marker.TextIn(data))
	}
	if err := strictjson.Decode(data, &c); err != nil {
		return Capture{}, later(in("capture.json", err), marker.TextIn(data))
	}
	if err := checkCapture(c); err != nil {
		return Capture{}, in("capture.json", err)
	}
	return c, nil
}

// sized checks the file name of the directory as sizedRegular does, without reading it, and returns its size.
func (d *Dir) sized(name string, most int64) (int64, error) {
	size, err := sizedRegular(d.root, name, d.within(most))
	if err == nil {
		d.left -= size
	}
	return size, err
}

// readRequests reads requests.jsonl a line at a time, checking each line, and each bound, as it is read: no more is
// decoded once one line fails. A file that grows past the size charged for it is refused.
func (d *Dir) readRequests() ([]Request, error) {
	const name = "requests.jsonl"
	f, err := atrest.OpenRegular(d.root, name, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size > d.within(MaxLines) {
		return nil, fmt.Errorf("capdir: %s over %d bytes: %w", name, d.within(MaxLines), ErrLimit)
	}
	d.left -= size
	if err := d.counted(f, size); err != nil {
		return nil, err
	}
	var out []Request
	var read, held int64
	n, headers, reqs, resps := 0, 0, 0, 0
	for line, err := range lines(io.LimitReader(f, size+1)) {
		n++
		if errors.Is(err, ErrLong) {
			return nil, fmt.Errorf("capdir: %s line %d over %d bytes: %w", name, n, MaxLine, ErrLong)
		}
		if err != nil {
			return nil, err
		}
		if read += int64(len(line)); read > size {
			return nil, fmt.Errorf("capdir: %s grew past %d bytes: %w", name, size, ErrLimit)
		}
		var req Request
		if err := strictjson.Decode(line, &req); err != nil {
			return nil, &Place{File: name, Line: n, Err: err}
		}
		if k := len(out); k > 0 && req.Seq <= out[k-1].Seq {
			return nil, &Place{File: name, Line: n, Err: fmt.Errorf("seq %d after %d", req.Seq, out[k-1].Seq)}
		}
		if err := checkRequest(req); err != nil {
			return nil, &Place{File: name, Line: n, Err: err}
		}
		headers += len(req.ReqHeaders) + len(req.RespHeaders)
		reqs, resps = reqs+len(req.ReqHeaders), resps+len(req.RespHeaders)
		held += int64(len(line)) + lineCost + headerCost*int64(len(req.ReqHeaders)+len(req.RespHeaders))
		if d.bounds.past(len(out)+1, headers, max(reqs, resps), req.ReqHeaders, req.RespHeaders) ||
			d.bounds.Held > 0 && held > d.bounds.Held {
			return nil, fmt.Errorf("capdir: %s line %d: %w", name, n, ErrLimit)
		}
		out = append(out, req)
	}
	return out, nil
}

// counted refuses requests.jsonl, f, of size bytes, when its lines are more than the bounds take, or would hold more
// than they take at lineCost alone, before any is decoded; f is left at its start.
func (d *Dir) counted(f *os.File, size int64) error {
	lines, h := d.bounds.Lines, d.bounds.Held
	if h > 0 && (lines == 0 || h/lineCost < int64(lines)) {
		lines = int(h / lineCost)
	} else if lines == 0 {
		return nil
	}
	n, buf := 0, make([]byte, 64<<10)
	r := io.LimitReader(f, size)
	for {
		k, err := r.Read(buf)
		n += bytes.Count(buf[:k], []byte{'\n'})
		if n > lines {
			return fmt.Errorf("capdir: requests.jsonl over %d lines: %w", lines, ErrLimit)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	_, err := f.Seek(0, io.SeekStart)
	return err
}

// past says whether the lines'th line, with all the headers so far, the most of one list so far, and its request and
// response headers, each list bounded alone, passes b.
func (b Bounds) past(lines, all, list int, lists ...[][2]string) bool {
	over := func(n, most int) bool { return most > 0 && n > most }
	long := func(h [2]string) bool { return b.Header > 0 && len(h[0])+len(h[1]) > b.Header }
	return over(lines, b.Lines) || over(all, b.AllHeaders) || over(list, b.ListHeaders) ||
		slices.ContainsFunc(lists, func(l [][2]string) bool {
			return over(len(l), b.Headers) || slices.ContainsFunc(l, long)
		})
}

// Read is the bytes read so far of a directory OpenRoot opened, the files and the bodies together.
func (d *Dir) Read() int64 { return d.bounds.Bytes - d.left }

// within is most, or the budget still left if that is less.
func (d *Dir) within(most int64) int64 { return min(most, d.left) }

// file is the file name of the directory, read as atrest.ReadRegular reads it.
func (d *Dir) file(name string, most int64) ([]byte, error) {
	data, err := atrest.ReadRegular(d.root, name, d.within(most))
	d.left -= int64(len(data))
	return data, err
}

// Body returns r's body, refusing a file whose length or hash differs from r's record of it.
func (d *Dir) Body(r Request) ([]byte, error) {
	if r.Body == nil {
		return nil, fmt.Errorf("capdir: request %d has no body", r.Seq)
	}
	if !d.charged[r.Seq] {
		if int64(r.Body.Len) > d.left {
			return nil, fmt.Errorf("capdir: request %d: %w", r.Seq, ErrLimit)
		}
		d.left -= int64(r.Body.Len)
		if d.charged == nil {
			d.charged = map[int]bool{}
		}
		d.charged[r.Seq] = true
	}
	return readBody(d.root, *r.Body)
}

// matches says whether n bytes of the hash sum are the body its line records.
func (b Body) matches(n int64, sum []byte) bool {
	return n == int64(b.Len) && hex.EncodeToString(sum) == b.SHA256
}

// readBody reads no more than one byte past b's length, which is enough to refuse a longer file, and refuses a
// length over MaxBody unread.
func readBody(root *os.Root, b Body) ([]byte, error) {
	if b.Len > MaxBody {
		return nil, fmt.Errorf("capdir: a body over %d bytes: %w", MaxBody, ErrLimit)
	}
	f, err := atrest.OpenRegular(root, b.File, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || info.Size() != int64(b.Len) {
		return nil, errors.Join(errBodyRecord, err, f.Close())
	}
	// The file is as long as its record says, so the record's length is no more than there is to read.
	data := make([]byte, b.Len)
	n, err := io.ReadFull(f, data)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		err = nil // a file cut since it was measured differs from its record
	}
	past, _ := f.Read(make([]byte, 1))
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(data); !b.matches(int64(n+past), sum[:]) {
		return nil, errBodyRecord
	}
	return data, nil
}

// Close releases the directory.
func (d *Dir) Close() error {
	if d.borrowed {
		return nil
	}
	return d.root.Close()
}

// errBodyRecord is the refusal of a body file whose length or hash differs from the record of it.
var errBodyRecord = errors.New("capdir: a body differs from its record")

// sizedRegular checks name under root is a regular file with one link, of at most most bytes, reading none, and
// returns its size.
func sizedRegular(root *os.Root, name string, most int64) (int64, error) {
	f, err := atrest.OpenRegular(root, name, os.O_RDONLY)
	if err != nil {
		return 0, err
	}
	info, err := f.Stat()
	if err != nil {
		return 0, errors.Join(err, f.Close())
	}
	if info.Size() > most {
		err = ErrLimit
	}
	return info.Size(), errors.Join(err, f.Close())
}
