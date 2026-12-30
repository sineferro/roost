// SPDX-License-Identifier: BSD-3-Clause

package atrest

import (
	"errors"
	"io/fs"
	"os"
	"syscall"

	"github.com/sineferro/libhootl/files/bounded"
)

var (
	// ErrLimit is the refusal of a file, or of what a reader holds, past the bound it was read under.
	ErrLimit = bounded.ErrTooLong
	// ErrNotRegular is the refusal of a name that is not a regular file, or in a directory is not the one such file
	// the name leads to.
	ErrNotRegular = bounded.ErrNotRegular
)

// OpenRegular opens name under root for reading, with errors that never name the file, refusing anything but a regular
// file with one link that the entry named is. It never waits on a FIFO.
func OpenRegular(root *os.Root, name string) (*os.File, error) {
	f, err := bounded.OpenIn(root, name)
	return only(root, name, f, err)
}

// OpenToWrite is OpenRegular for a file that is there, to write to as flag says.
func OpenToWrite(root *os.Root, name string, flag int) (*os.File, error) {
	f, err := root.OpenFile(name, flag|syscall.O_NONBLOCK, 0)
	return only(root, name, f, err)
}

// only is f, opened by name under root, held to the entry by that name: os.Root follows a symlink that stays inside it,
// and a hard link would reach a file elsewhere.
func only(root *os.Root, name string, f *os.File, err error) (*os.File, error) {
	if err != nil {
		return nil, bare(err)
	}
	opened, err := f.Stat()
	if err == nil {
		var entry os.FileInfo
		if entry, err = root.Lstat(name); err == nil && (!opened.Mode().IsRegular() || !os.SameFile(opened, entry) ||
			Linked(opened)) {
			err = ErrNotRegular
		}
	}
	if err != nil {
		return nil, errors.Join(bare(err), f.Close())
	}
	return f, nil
}

// bare is err without the name of the file it is about, which a directory's own files may take from a hostile
// capture; the cause stays for errors.Is.
func bare(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}
	return err
}

// Linked says whether the file info describes has another name besides.
func Linked(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return !ok || st.Nlink > 1
}

// ReadRegular reads name under root as OpenRegular opens it, refusing with ErrLimit more than most bytes, and a file
// its size already shows to be longer unread. No error names the file.
func ReadRegular(root *os.Root, name string, most int64) ([]byte, error) {
	f, err := OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > most {
		return nil, ErrLimit
	}
	data, err := bounded.Read(f, most)
	return data, bare(err)
}

// ReadFile reads the file an operator named by path, which may be a symlink to one, refusing a file that is not
// regular, without waiting on a FIFO, and with ErrLimit more than most bytes. No error names the file. It is for a
// path the operator gave, where ReadRegular is for a name in a directory the tool holds.
func ReadFile(path string, most int64) ([]byte, error) {
	data, err := bounded.File(path, most)
	return data, bare(err)
}
