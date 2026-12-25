// SPDX-License-Identifier: BSD-3-Clause

package capdir

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"

	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/internal/strictjson"
)

// maxTop is the most entries Check lists in the directory itself.
const maxTop = 64

// Resumed is a capture directory checked to go on with it, and what a kill left in it to repair.
type Resumed struct {
	*Writer
	Capture  Capture
	Requests []Request
	whole    int64    // the bytes of requests.jsonl in whole lines
	torn     bool     // a last line with no newline follows them
	strays   []string // what a kill left: the body of the request after the last line, and replace's own files
}

// bodyExtensions are those Body gives a file.
var bodyExtensions = []string{".json", ".xml", ".html", ".txt", ".bin"}

// Check reads the capture directory at dir to go on with it after a run that may have been killed,
// changing nothing. It refuses a symlink or anything but a regular file where it reads, a seq other than
// 1, 2, 3 and so on, a body whose length or hash differs from its line's, a line over MaxLine bytes, a
// last line with no newline over it, more than most lines or MaxLines bytes of them, a body over maxBody
// bytes, a body file no line names but the one a kill can leave, of the request after the last line, and
// a directory without the marker. Of links.jsonl and probes.jsonl, which Rewrite empties, it judges no line.
func Check(dir string, most int, maxBody int64) (*Resumed, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	r := &Resumed{}
	if r.Capture, err = ReadCapture(root); err != nil {
		return nil, err
	}
	if r.Requests, r.whole, r.torn, err = readBounded(root, most); err != nil {
		return nil, err
	}
	for _, name := range rewritten {
		f, err := atrest.OpenRegular(root, name, os.O_RDONLY)
		if err != nil {
			return nil, err
		}
		f.Close()
	}
	named, held := map[string]bool{}, int64(0)
	for i, req := range r.Requests {
		if req.Seq != i+1 {
			return nil, fmt.Errorf("capdir: requests.jsonl line %d has seq %d", i+1, req.Seq)
		}
		if err := checkRequest(req); err != nil {
			return nil, fmt.Errorf("capdir: requests.jsonl line %d: %w", i+1, err)
		}
		if req.Body == nil {
			continue
		}
		if int64(req.Body.Len) > maxBody {
			return nil, fmt.Errorf("capdir: the body of line %d is over %d bytes", i+1, maxBody)
		}
		if err := hashed(root, *req.Body); err != nil {
			return nil, err
		}
		named[req.Body.File] = true
		held += int64(req.Body.Len)
	}
	top, err := list(root, ".", maxTop)
	if err != nil {
		return nil, err
	}
	marked := false
	for _, e := range top {
		switch name := e.Name(); {
		case name == "bodies" && e.Type().IsDir():
		case !e.Type().IsRegular() || hardLinked(e):
			return nil, atrest.ErrNotRegular
		case name == marker.Name:
			marked = true
		case slices.ContainsFunc([]string{"journal", "capture.json", "volatile.json"}, func(n string) bool {
			return name == strictjson.TempName(n)
		}):
			r.strays = append(r.strays, name)
		}
	}
	if !marked {
		return nil, errors.New("capdir: no marker")
	}
	bodies, err := list(root, "bodies", most+1)
	if err != nil {
		return nil, err
	}
	next := "bodies/" + strconv.Itoa(len(r.Requests)+1)
	for _, e := range bodies {
		switch name := "bodies/" + e.Name(); {
		case !e.Type().IsRegular() || hardLinked(e):
			return nil, atrest.ErrNotRegular
		case named[name]:
		case slices.ContainsFunc(bodyExtensions, func(ext string) bool {
			return name == next+ext || name == rescrubName(next+ext)
		}):
			r.strays = append(r.strays, name)
		default:
			return nil, errors.New("capdir: a body file no line names")
		}
	}
	last := math.MinInt
	if n := len(r.Requests); n > 0 {
		last = r.Requests[n-1].Seq
	}
	r.Writer = &Writer{dir: dir, last: last, bodies: held}
	return r, nil
}

// hardLinked says whether the file e names has another name besides, or cannot be told.
func hardLinked(e os.DirEntry) bool {
	info, err := e.Info()
	return err != nil || atrest.Linked(info)
}

// hashed refuses the body file b records when its length or hash differs, reading it a block at a time.
func hashed(root *os.Root, b Body) error {
	f, err := atrest.OpenRegular(root, b.File, os.O_RDONLY)
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, int64(b.Len)+1))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if !b.matches(n, hash.Sum(nil)) {
		return errBodyRecord
	}
	return nil
}

// list reads the entries of the directory name under root, refusing a symlink to one and more than most
// entries, without reading past them.
func list(root *os.Root, name string, most int) ([]os.DirEntry, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if entry, err := root.Lstat(name); err != nil || !opened.IsDir() || !os.SameFile(opened, entry) {
		return nil, errors.Join(err, fmt.Errorf("capdir: %s is not a directory", name))
	}
	var out []os.DirEntry
	for {
		batch, err := f.ReadDir(256)
		if out = append(out, batch...); len(out) > most {
			return nil, fmt.Errorf("capdir: %s holds more than %d entries", name, most)
		}
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// Repair cuts away the last line with no newline and removes the files a kill left that Check found.
func (r *Resumed) Repair() error {
	return r.in(func(root *os.Root) error {
		if r.torn {
			f, err := atrest.OpenRegular(root, "requests.jsonl", os.O_WRONLY)
			if err != nil {
				return err
			}
			if err := errors.Join(f.Truncate(r.whole), f.Close()); err != nil {
				return err
			}
		}
		for _, name := range r.strays {
			if err := root.Remove(name); err != nil {
				return err
			}
		}
		return nil
	})
}

func parseLines[T any](data []byte, name string) ([]T, error) {
	var out []T
	for line := range bytes.Lines(data) {
		var v T
		if err := strictjson.Decode(line, &v); err != nil {
			return nil, &Place{File: name, Line: len(out) + 1, Err: err}
		}
		out = append(out, v)
	}
	return out, nil
}

// readBounded reads requests.jsonl a line at a time, each at most MaxLine bytes, at most most of them and
// MaxLines bytes in all, and reports the bytes in whole lines and whether a last line with no newline
// follows.
func readBounded(root *os.Root, most int) ([]Request, int64, bool, error) {
	f, err := atrest.OpenRegular(root, "requests.jsonl", os.O_RDONLY)
	if err != nil {
		return nil, 0, false, err
	}
	defer f.Close()
	var out []Request
	var whole int64
	for line, err := range lines(f) {
		switch {
		case errors.Is(err, ErrLong):
			return nil, 0, false, fmt.Errorf("capdir: requests.jsonl line %d over %d bytes", len(out)+1, MaxLine)
		case err != nil:
			return nil, 0, false, err
		case line[len(line)-1] != '\n':
			return out, whole, true, nil
		case len(out) >= most:
			return nil, 0, false, fmt.Errorf("capdir: requests.jsonl holds more than %d lines", most)
		case whole+int64(len(line)) > MaxLines:
			return nil, 0, false, fmt.Errorf("capdir: requests.jsonl over %d bytes", MaxLines)
		}
		var req Request
		if err := strictjson.Decode(line, &req); err != nil {
			return nil, 0, false, fmt.Errorf("capdir: requests.jsonl line %d: %w", len(out)+1, err)
		}
		out = append(out, req)
		whole += int64(len(line))
	}
	return out, whole, false, nil
}

// rewritten are the files that Rewrite empties.
var rewritten = []string{"links.jsonl", "probes.jsonl"}

// Rewrite empties links.jsonl and probes.jsonl, for a run that writes them again whole.
func (w *Writer) Rewrite() error {
	return w.in(func(root *os.Root) error {
		for _, name := range rewritten {
			f, err := atrest.OpenRegular(root, name, os.O_WRONLY)
			if err != nil {
				return err
			}
			if err := errors.Join(f.Truncate(0), f.Close()); err != nil {
				return err
			}
		}
		return nil
	})
}
