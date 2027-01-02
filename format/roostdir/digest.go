// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/files/bounded"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/yamlfile"
)

// digested are the names at a roost's top that its digest covers: the marker and the directories of its kinds. A
// capture, which a roost keeps out of its history, and whatever a site keeps beside the layout, are not its content.
var digested = []string{marker, devices, families, goldens, halls, machines, plants, platforms, racks, sanitizer, scenarios,
	snmpTables, tools}

// The digest's bounds: the entries it walks, the elements of the longest name, and the bytes it reads. Each is above what
// a roost check admits, so a roost the check passes is never refused them.
var (
	maxDigestEntries       = 1 << 21
	maxDigestDepth         = 40
	maxDigestBytes   int64 = 5 << 30
)

// ErrDigest is a roost whose tracked content passes the bounds of its digest.
var ErrDigest = errors.New("roost: the tracked content passes the bounds of its digest")

// digestDomain begins what is hashed, so that no hash made for another end is ever this one.
const digestDomain = "tyto roost digest v1\x00"

// Digest is the roost's content digest: sha256: and the SHA-256, in hex, of its tracked content, the marker and every
// file and link under its kinds' directories. Names starting with a dot are left out, as the layout skips them, but
// within a tool's source directory, whose build copies them. Each file counts by its name below the roost and its bytes,
// each link by its name and the name it holds, never what that reaches. A file's mode counts for nothing, but for the
// owner's exec bit of a file of a tool's source, which its build keeps; a directory with nothing in it counts for
// nothing. Names are taken as the bytes they are, whatever their encoding: the marker and the kinds in a fixed order, and
// each directory's entries in the byte order of their names. So the digest is the same for the same content wherever
// the roost is, and moves with any change to it. Computing it runs nothing. A special file is refused, as is
// content past the bounds.
func (r *Roost) Digest() (string, error) {
	w := &walk{root: r.root, sum: sha256.New(), entries: maxDigestEntries, bytes: maxDigestBytes}
	w.sum.Write([]byte(digestDomain))
	for _, name := range digested {
		fi, err := r.root.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return "", refused(name, yamlfile.ErrRead)
		}
		if err := w.entry(name, name, fs.FileInfoToDirEntry(fi)); err != nil {
			return "", err
		}
	}
	return "sha256:" + hex.EncodeToString(w.sum.Sum(nil)), nil
}

// linkNotices names each link of the tracked content to a file that is none of it, so that the digest stands still as that
// file changes. It is for a roost that a check has read, which refuses a link to a directory and any link of a tool.
func (r *Roost) linkNotices() []string {
	var notices []string
	left := maxDigestEntries
	var look func(name string, t fs.FileMode) error
	look = func(name string, t fs.FileMode) error {
		if t&fs.ModeSymlink != 0 {
			to, err := r.root.Readlink(name)
			if err == nil && !trackedFrom(path.Dir(name), to) {
				notices = append(notices, name+" is a link to a file that the digest leaves out, so a change to that file does "+
					"not change the digest")
			}
			return err
		}
		if !t.IsDir() || name == tools {
			return nil
		}
		es, err := entriesOf(r.root, name, left, yamlfile.Entries)
		left -= len(es)
		for _, e := range es {
			err = cmp.Or(err, look(name+"/"+e.Name(), e.Type()))
		}
		return err
	}
	for _, name := range digested {
		fi, err := r.root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil {
			err = look(name, fi.Mode().Type())
		}
		if err != nil {
			return []string{"the roost was not looked through for links to files that the digest leaves out"}
		}
	}
	return notices
}

// trackedFrom says whether the name that a link in dir holds is one that the digest covers.
func trackedFrom(dir, to string) bool {
	for _, element := range strings.Split(to, "/") {
		if strings.HasPrefix(element, ".") && element != "." && element != ".." {
			return false
		}
	}
	top, _, _ := strings.Cut(path.Join(dir, to), "/")
	return slices.Contains(digested, top)
}

// DigestOf is the content digest of the roost at dir.
func DigestOf(dir string) (string, error) {
	r, err := Open(dir)
	if err != nil {
		return "", err
	}
	defer r.Close()
	return r.Digest()
}

// walk is a digest under way: the hash, and the entries and bytes it may still take.
type walk struct {
	root    *os.Root
	sum     hash.Hash
	entries int
	bytes   int64
}

// The kinds of entry the digest frames, each before its name: a file, a file of a tool's source its owner may run, and
// a link.
const (
	digestFile byte = 'f'
	digestExec byte = 'x'
	digestLink byte = 'l'
)

// entry takes the entry e at name into the digest, kind naming its kind in errors.
func (w *walk) entry(kind, name string, e fs.DirEntry) error {
	if w.entries--; w.entries < 0 || strings.Count(name, "/")+1 > maxDigestDepth {
		return ErrDigest
	}
	switch t := e.Type(); {
	case t.IsDir():
		return w.dir(kind, name)
	case t.IsRegular():
		fi, err := e.Info()
		if err != nil {
			return refused(kind, yamlfile.ErrRead)
		}
		sum, err := fileSum(w.root, name, &w.bytes)
		if err != nil {
			return refusedAt(kind, err)
		}
		as := digestFile
		if strings.Count(name, "/") >= 2 && strings.HasPrefix(name, tools+"/") && fi.Mode()&0o100 != 0 {
			as = digestExec
		}
		w.frame(as, name, sum)
		return nil
	case t&fs.ModeSymlink != 0:
		target, err := w.root.Readlink(name)
		if err != nil {
			return refused(kind, yamlfile.ErrRead)
		}
		if w.bytes -= int64(len(target)); w.bytes < 0 {
			return ErrDigest
		}
		w.frame(digestLink, name, []byte(target))
		return nil
	}
	return refused(kind, fmt.Errorf("%w: an entry that is no file, directory or link", ErrLayout))
}

// dir takes the directory name into the digest, its entries in byte order.
func (w *walk) dir(kind, name string) error {
	list := yamlfile.Entries
	if strings.HasPrefix(name, tools+"/") {
		list = yamlfile.AllEntries
	}
	es, err := entriesOf(w.root, name, w.entries, list)
	if err != nil {
		return refusedAt(kind, err)
	}
	for _, e := range es {
		if err := w.entry(kind, name+"/"+e.Name(), e); err != nil {
			return err
		}
	}
	return nil
}

// entriesOf are the entries of the directory name under root as list gives them, or ErrDigest past most of them.
func entriesOf(root *os.Root, name string, most int, list func(fs.File, int) ([]fs.DirEntry, error)) ([]fs.DirEntry, error) {
	d, err := root.Open(name)
	if err != nil {
		return nil, yamlfile.ErrRead
	}
	defer d.Close()
	es, err := list(d, most)
	if errors.Is(err, yamlfile.ErrEntries) {
		return nil, ErrDigest
	}
	return es, err
}

// fileSum is the SHA-256 of the regular file name under root, taken from the bytes left, which it lessens; ErrDigest
// past them. A file that is not regular when opened, or not the entry named, as one swapped in after its directory was
// read, is refused without waiting on it. A file with other links is taken, as a roost check takes it, which is why
// atrest.OpenRegular, refusing those, is not used.
func fileSum(root *os.Root, name string, left *int64) ([]byte, error) {
	f, err := bounded.OpenIn(root, name)
	if err != nil {
		return nil, yamlfile.ErrRead
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() {
		return nil, yamlfile.ErrRead
	}
	if entry, err := root.Lstat(name); err != nil || !os.SameFile(opened, entry) {
		return nil, yamlfile.ErrRead
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, *left+1))
	if err != nil {
		return nil, yamlfile.ErrRead
	}
	if *left -= n; *left < 0 {
		return nil, ErrDigest
	}
	return h.Sum(nil), nil
}

// refusedAt is err of the content at kind: a passed bound as it is, which names no place.
func refusedAt(kind string, err error) error {
	if errors.Is(err, ErrDigest) {
		return err
	}
	return refused(kind, err)
}

// frame writes one entry: its kind, then its name and its body, each after its length.
func (w *walk) frame(kind byte, name string, body []byte) {
	var b []byte
	b = append(b, kind)
	b = binary.BigEndian.AppendUint64(b, uint64(len(name)))
	b = append(b, name...)
	b = binary.BigEndian.AppendUint64(b, uint64(len(body)))
	w.sum.Write(append(b, body...))
}

// The bounds of a capture's digest, which are those of the one import a node makes of a capture: the files and
// directories it walks, and the bytes it reads. The import, which a node makes first, also bounds the capture's depth.
var (
	maxCaptureEntries       = 1 << 21
	maxCaptureBytes   int64 = 4 << 30
)

// CaptureDigest is the content digest of the roost's sanitized capture name: sha256: and the SHA-256, in hex, of the
// sorted lines "<path> NUL <SHA-256 of the file, hex> LF", one for every regular file of the capture. That is the form
// of a sanitize report's outputSha256, which for a sanitize that wrote no trace or metrics beside the capture covers the
// capture alone; so it equals that report's for a capture as such a sanitize wrote it. It is taken from the tree as it
// stands, not from the report, which a capture tag made after the sanitize leaves behind, so it names what a run read.
// A link or any other entry that is no file or directory is refused, as is a capture past the bounds an import reads
// within.
func (r *Roost) CaptureDigest(name string) (string, error) {
	if !naming.Valid(name) {
		return "", refused(SanitizedDir, ErrLayout)
	}
	dir := SanitizedDir + "/" + name
	if fi, err := r.root.Lstat(dir); err != nil || !fi.IsDir() {
		return "", refused(dir, yamlfile.ErrRead)
	}
	c := &captureWalk{root: r.root, dir: dir, entries: maxCaptureEntries, bytes: maxCaptureBytes}
	if err := c.walk(""); err != nil {
		return "", refusedAt(dir, err)
	}
	slices.Sort(c.lines)
	sum := sha256.Sum256([]byte(strings.Join(c.lines, "")))
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// captureWalk is a capture's digest under way: the lines taken, and the entries and bytes it may still take.
type captureWalk struct {
	root    *os.Root
	dir     string
	lines   []string
	entries int
	bytes   int64
}

// walk takes the directory rel of the capture, and all below it, into the lines.
func (c *captureWalk) walk(rel string) error {
	es, err := entriesOf(c.root, path.Join(c.dir, rel), c.entries, yamlfile.AllEntries)
	if err != nil {
		return err
	}
	for _, e := range es {
		if c.entries--; c.entries < 0 {
			return ErrDigest
		}
		at := path.Join(rel, e.Name())
		switch t := e.Type(); {
		case t.IsDir():
			err = c.walk(at)
		case t.IsRegular():
			var sum []byte
			if sum, err = fileSum(c.root, c.dir+"/"+at, &c.bytes); err == nil {
				c.lines = append(c.lines, at+"\x00"+hex.EncodeToString(sum)+"\n")
			}
		default:
			err = fmt.Errorf("%w: an entry that is no file or directory", ErrLayout)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
