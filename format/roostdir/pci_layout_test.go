// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"os"
	"testing"
)

// A layout is written whole beside its name and then given it. Whether or not that succeeds, nothing is left beside it.
func TestPutLeavesNothingBeside(t *testing.T) {
	for _, c := range []struct {
		name    string
		there   func(*os.Root) error
		replace bool
		written bool
	}{
		{"new", func(*os.Root) error { return nil }, false, true},
		{"there already", func(r *os.Root) error { return r.WriteFile("pci/a.yaml", []byte("old"), 0o600) }, false, false},
		{"replaced", func(r *os.Root) error { return r.WriteFile("pci/a.yaml", []byte("old"), 0o600) }, true, true},
		{"a directory has the name", func(r *os.Root) error { return r.Mkdir("pci/a.yaml", 0o700) }, true, false},
	} {
		root, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		if err := root.Mkdir("pci", 0o700); err != nil {
			t.Fatal(err)
		}
		if err := c.there(root); err != nil {
			t.Fatal(err)
		}
		if err := put(root, "pci/a.yaml", []byte("body"), c.replace); (err == nil) != c.written {
			t.Errorf("%s: %v, want it written %v", c.name, err, c.written)
		}
		if body, _ := root.ReadFile("pci/a.yaml"); (string(body) == "body") != c.written {
			t.Errorf("%s: holds %q, want it written %v", c.name, body, c.written)
		}
		if _, err := root.Lstat("pci/.a.yaml.new"); err == nil {
			t.Errorf("%s: a file is left beside it", c.name)
		}
	}
}
