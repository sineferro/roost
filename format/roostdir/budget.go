// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/yamlfile"
)

// entries are the names in root's directory dir, called label in errors, but for its dotfiles: each a directory
// when dirs, else a .yaml file named without its extension, and at most most of them.
func entries(root *os.Root, dir, label string, most int, dirs bool) ([]string, error) {
	d, err := root.Open(dir)
	if err != nil {
		return nil, refused(label, yamlfile.ErrRead)
	}
	defer d.Close()
	es, err := listing(d, label, most)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(es))
	for _, e := range es {
		name, yaml := strings.CutSuffix(e.Name(), ".yaml")
		if dirs {
			name, yaml = e.Name(), false
		}
		if !naming.Valid(name) || e.IsDir() != dirs || !dirs && !yaml {
			return nil, refused(label, errStray)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// listing is the entries of the directory d, called label in errors, but for its dotfiles, at most most of them.
func listing(d fs.File, label string, most int) ([]fs.DirEntry, error) {
	es, err := yamlfile.Entries(d, most)
	switch {
	case errors.Is(err, yamlfile.ErrEntries):
		return nil, tooMany(label, most)
	case err != nil:
		return nil, refused(label, yamlfile.ErrRead)
	}
	return es, nil
}

// tooMany refuses the directory called label in errors, of which most entries are read at most.
func tooMany(label string, most int) error {
	return refused(label, fmt.Errorf("%w: at most %d", ErrTooMany, most))
}

// budget is what a check may still read.
type budget struct{ left int }

// charged is a tree whose reads are charged to a budget, refused once it is spent.
type charged struct {
	fs.FS
	b *budget
}

func (c charged) Stat(name string) (fs.FileInfo, error) { return fs.Stat(c.FS, name) }

func (c charged) ReadDir(name string) ([]fs.DirEntry, error) { return fs.ReadDir(c.FS, name) }

func (c charged) Open(name string) (fs.File, error) {
	f, err := c.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return chargedFile{f, c.b}, nil
}

type chargedFile struct {
	fs.File
	b *budget
}

// ReadDir lets a platform walk list a directory in parts, as it bounds what it lists.
func (f chargedFile) ReadDir(n int) ([]fs.DirEntry, error) {
	d, ok := f.File.(fs.ReadDirFile)
	if !ok {
		return nil, fs.ErrInvalid
	}
	return d.ReadDir(n)
}

func (f chargedFile) Read(p []byte) (int, error) {
	if f.b.left < 0 {
		return 0, ErrBytes
	}
	n, err := f.File.Read(p)
	f.b.left -= n
	return n, err
}
