// SPDX-License-Identifier: BSD-3-Clause

package marker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/sineferro/libhootl/files/wholefile"
	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/program/version"
)

// Name is the marker file's name.
const Name = "UNSANITIZED"

// Tool is one of the tools that write raw output. Its name is unexported so no other can be made;
// only the zero value is left to refuse.
type Tool struct{ name string }

// The values are ids that no command line spells: one tool may write its marker under several verbs.
var (
	Capture  = Tool{"capture"}
	Record   = Tool{"record"}
	Fixtures = Tool{"fixtures"}
	Sanitize = Tool{"sanitize"}
)

// Name is the tool as its outputs record it: roost, its name and the version of roost in this build, whichever program it
// runs in.
func (t Tool) Name() string { return "roost " + t.name + " " + version.Code() }

// Create writes the marker into dir, which must be empty: the marker is the first file there.
func Create(dir string, tool Tool, format int, now time.Time) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("marker: %s is not empty", dir)
	}
	return CreateAt(filepath.Join(dir, Name), tool, format, now)
}

// Beside is where the marker of an output that is one file stands: beside it, its name and the marker's.
func Beside(file string) string { return file + "." + Name }

// CreateAt writes a marker as a new file at path: the marker of a directory that is not empty, which has lost
// it, or one beside a file.
func CreateAt(path string, tool Tool, format int, now time.Time) error {
	line, err := body(tool, format, now)
	if err != nil {
		return err
	}
	return atrest.WriteFile(path, line)
}

func body(tool Tool, format int, now time.Time) ([]byte, error) {
	if tool == (Tool{}) {
		return nil, errors.New("marker: no tool named")
	}
	line, err := json.Marshal(struct {
		Unsanitized int    `json:"unsanitized"`
		Tool        string `json:"tool"`
		Format      int    `json:"format"`
		Created     string `json:"created"`
	}{1, tool.Name(), format, now.UTC().Format(time.RFC3339)})
	return append(line, '\n'), err
}

// Replace writes a marker over the one at path in one step, so what it marks is never unmarked. A marker that cannot be
// written leaves the old one as it was.
func Replace(path string, tool Tool, format int, now time.Time) error {
	line, err := body(tool, format, now)
	if err != nil {
		return err
	}
	return wholefile.Replace(path, func(f *os.File) error {
		_, err := f.Write(line)
		return err
	})
}

// Marks says whether an entry is the marker: anything by its name but a directory, so a symlink
// counts without being followed.
func Marks(e fs.DirEntry) bool { return e.Name() == Name && !e.IsDir() }

// Present reports whether the root of fsys, or any directory below it, carries the marker.
func Present(fsys fs.FS) (bool, error) {
	found := false
	err := fs.WalkDir(fsys, ".", func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if Marks(e) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found, err
}

// Above reports whether any directory above dir, an absolute path, carries the marker.
func Above(dir string) (bool, error) {
	for parent := filepath.Dir(dir); parent != dir; dir, parent = parent, filepath.Dir(parent) {
		info, err := os.Lstat(filepath.Join(parent, Name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		if Marks(fs.FileInfoToDirEntry(info)) {
			return true, nil
		}
	}
	return false, nil
}
