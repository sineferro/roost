// SPDX-License-Identifier: BSD-3-Clause

//go:build unix

package atrest_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/sineferro/roost/internal/atrest"
	"github.com/sineferro/roost/testing/testkit"
)

func TestReadRegular(t *testing.T) {
	dir := t.TempDir()
	testkit.Must(t, os.WriteFile(filepath.Join(dir, "four"), []byte("abcd"), 0o600))
	testkit.Must(t, os.WriteFile(filepath.Join(dir, "other"), []byte("zz"), 0o600))
	testkit.Must(t, os.Mkdir(filepath.Join(dir, "sub"), 0o700))
	testkit.Must(t, syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600))
	testkit.Must(t, os.Symlink("other", filepath.Join(dir, "link")))
	testkit.Must(t, os.Link(filepath.Join(dir, "other"), filepath.Join(dir, "hard")))
	root, err := os.OpenRoot(dir)
	testkit.Must(t, err)
	defer root.Close()
	for _, c := range []struct {
		name string
		file string
		most int64
		want string
		err  error
	}{
		{"a file of exactly the bound", "four", 4, "abcd", nil},
		{"a file one byte over the bound", "four", 3, "", atrest.ErrLimit},
		{"a bound of zero on an empty read", "four", 0, "", atrest.ErrLimit},
		{"a missing file", "absent", 4, "", os.ErrNotExist},
		{"a directory", "sub", 4, "", atrest.ErrNotRegular},
		{"a FIFO is refused, not waited on", "pipe", 4, "", atrest.ErrNotRegular},
		{"a symlink", "link", 4, "", atrest.ErrNotRegular},
		{"a file with a second name", "hard", 4, "", atrest.ErrNotRegular},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := atrest.ReadRegular(root, c.file, c.most)
			if c.err == nil && (err != nil || string(got) != c.want) {
				t.Fatalf("ReadRegular = %q, %v; want %q", got, err, c.want)
			}
			if c.err != nil && (!errors.Is(err, c.err) || got != nil) {
				t.Fatalf("ReadRegular = %q, %v; want %v", got, err, c.err)
			}
			if err != nil && strings.Contains(err.Error(), c.file) {
				t.Errorf("an error that names the file: %v", err)
			}
		})
	}
}

// How a file is opened and bounded is tested where bounded.File is; here only that the error it gives loses the path.
func TestReadFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "four")
	testkit.Must(t, os.WriteFile(name, []byte("abcd"), 0o600))
	if got, err := atrest.ReadFile(name, 4); err != nil || string(got) != "abcd" {
		t.Errorf("ReadFile = %q, %v; want the file", got, err)
	}
	for path, want := range map[string]error{name: atrest.ErrLimit, name + "-absent": os.ErrNotExist} {
		if got, err := atrest.ReadFile(path, 3); !errors.Is(err, want) || got != nil || strings.Contains(err.Error(), name) {
			t.Errorf("ReadFile = %q, %v; want %v, and the file not named", got, err, want)
		}
	}
}

// A procfs file reports size 0, so only the bound on the bytes read refuses one over it.
func TestReadFileOfUnreportedSize(t *testing.T) {
	const name = "/proc/self/status"
	if got, err := atrest.ReadFile(name, 8); !errors.Is(err, atrest.ErrLimit) || got != nil {
		t.Errorf("a file over the bound: %d bytes, %v; want ErrLimit", len(got), err)
	}
	if got, err := atrest.ReadFile(name, 1<<20); err != nil || len(got) == 0 {
		t.Errorf("a file under the bound: %d bytes, %v; want its content", len(got), err)
	}
}

// A file that opens and then does not read is refused without its name, too.
func TestReadRegularFails(t *testing.T) {
	root, err := os.OpenRoot("/proc/self")
	if err != nil {
		t.Skip("no /proc/self")
	}
	defer root.Close()
	// Nothing is mapped at the first byte of a process's memory.
	if got, err := atrest.ReadRegular(root, "mem", 8); !errors.Is(err, syscall.EIO) || got != nil ||
		strings.Contains(err.Error(), "mem") {
		t.Errorf("ReadRegular = %q, %v; want an I/O error that names no file", got, err)
	}
}

func FuzzReadRegular(f *testing.F) {
	for _, s := range []string{"", "a", "abcd", "abcde", strings.Repeat("x", 64)} {
		f.Add([]byte(s), int64(4))
	}
	f.Fuzz(func(t *testing.T, data []byte, most int64) {
		dir := t.TempDir()
		testkit.Must(t, os.WriteFile(filepath.Join(dir, "f"), data, 0o600))
		root, err := os.OpenRoot(dir)
		testkit.Must(t, err)
		defer root.Close()
		got, err := atrest.ReadRegular(root, "f", most)
		switch {
		case int64(len(data)) <= most && (err != nil || string(got) != string(data)):
			t.Fatalf("a file of %d bytes under %d: %q, %v", len(data), most, got, err)
		case int64(len(data)) > most && (!errors.Is(err, atrest.ErrLimit) || got != nil):
			t.Fatalf("a file of %d bytes over %d: %q, %v", len(data), most, got, err)
		}
	})
}
