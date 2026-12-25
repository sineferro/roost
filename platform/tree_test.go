// SPDX-License-Identifier: BSD-3-Clause

package platform_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sineferro/roost/platform"
)

func TestLayout(t *testing.T) {
	t.Run("a name that starts with a dot is skipped, a file or a directory", func(t *testing.T) {
		fsys := tree(map[string]string{".gitkeep": "", ".notes/x.txt": "x", "bundles/.b1.swp": "x", "controllers/.hidden": "x"})
		if _, err := platform.Load(fsys, b1); err != nil {
			t.Errorf("Load = %v", err)
		}
	})
	t.Run("a file with no extension where a set's file belongs is refused", func(t *testing.T) {
		fsys := tree(map[string]string{"controllers/bmc/STD-1.0.2": "x"})
		if _, err := platform.Load(fsys, b1); !errors.Is(err, platform.ErrMalformed) {
			t.Errorf("Load = %v, want malformed", err)
		}
	})
	t.Run("an empty directory the layout does not name is refused", func(t *testing.T) {
		if _, err := platform.Load(dir(tree(nil), "controllers/bmc/capture"), b1); !errors.Is(err, platform.ErrMalformed) {
			t.Errorf("Load = %v, want malformed", err)
		}
	})
	t.Run("a listed controller may hold a level no bundle selects; an unlisted one is refused", func(t *testing.T) {
		if _, err := platform.Load(tree(map[string]string{"controllers/bmc/STD-9.yaml": "x"}), b1); err != nil {
			t.Errorf("Load = %v for an unselected level of a listed controller", err)
		}
		_, err := platform.Load(tree(map[string]string{"controllers/zzz/STD-9.yaml": "x"}), b1)
		if !errors.Is(err, platform.ErrMalformed) || !strings.Contains(err.Error(), "controllers/zzz") {
			t.Errorf("Load = %v for a controller the topology does not list, want malformed, naming it", err)
		}
	})
	t.Run("a link to a file stands where a file belongs; a link where a directory belongs is refused", func(t *testing.T) {
		fsys := tree(map[string]string{"controllers/bmc/.set": base[bmcSet]})
		fsys[bmcSet] = &fstest.MapFile{Data: []byte(".set"), Mode: fs.ModeSymlink}
		if _, err := platform.Load(fsys, b1); err != nil {
			t.Errorf("Load = %v for a link to a set's file", err)
		}
		fsys = tree(nil)
		fsys["controllers/zzz"] = &fstest.MapFile{Data: []byte("bmc"), Mode: fs.ModeSymlink}
		_, err := platform.Load(fsys, b1)
		if !errors.Is(err, platform.ErrMalformed) || !strings.Contains(err.Error(), "zzz") {
			t.Errorf("Load = %v for a link to a controller's directory, want malformed, naming it", err)
		}
	})
	t.Run("the entries of a tree are bounded, its dotfiles not counted", func(t *testing.T) {
		entries := 0
		if err := fs.WalkDir(tree(nil), ".", func(name string, _ fs.DirEntry, err error) error {
			entries++
			return err
		}); err != nil {
			t.Fatal(err)
		}
		entries-- // the root
		defer platform.SetEntries(entries)()
		if _, err := platform.Load(tree(map[string]string{".notes": "x", "bundles/.b9.yaml": "x"}), b1); err != nil {
			t.Errorf("Load = %v with the entries exactly met", err)
		}
		platform.SetEntries(entries - 1)
		if _, err := platform.Load(tree(nil), b1); !errors.Is(err, platform.ErrTooLarge) {
			t.Errorf("Load = %v one entry over, want too large", err)
		}
	})
}
