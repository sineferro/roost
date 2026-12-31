// SPDX-License-Identifier: BSD-3-Clause

package platform

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/yamlfile"
)

// layout is every file a tree holds, by path. A segment of "*" is any id, and "*.yaml" an id and its extension.
var layout = [][]string{
	{"topology.yaml"}, {"hardware.yaml"}, {"divergences.yaml"}, {"states.yaml"}, {"firmware-steps.yaml"},
	{"images.yaml"}, {placementFile}, {layoutFile}, {"bundles", "*.yaml"},
	{"controllers", "*", "*.yaml"}, {"emulation", "*.yaml"}, {"pci", "*", "*.yaml"},
}

// stray refuses the first entry of the tree the layout does not name, a controller the topology does not list, and a
// tree of more than maxEntries entries. A name that starts with a dot is skipped, and does not count.
func (r *reader) stray(controllers map[string]Controller) error {
	left := maxEntries
	return fs.WalkDir(capped{r.fsys, &left}, ".", func(name string, d fs.DirEntry, err error) error {
		path, listed := strings.Split(name, "/"), true
		switch {
		case len(path) == 2 && path[0] == "controllers":
			_, listed = controllers[path[1]]
		case len(path) == 2 && path[0] == "emulation":
			_, listed = controllers[strings.TrimSuffix(path[1], ".yaml")]
		}
		switch {
		case errors.Is(err, yamlfile.ErrEntries):
			return refusal(name, ErrTooLarge, "more entries than allowed")
		case err != nil:
			return fmt.Errorf("platform: %s %w", name, ErrRead)
		case name == ".":
		case !named(path, d.IsDir()):
			return refusal(name, ErrMalformed, "an entry outside the layout; a later release may know it")
		case !listed:
			return refusal(name, ErrMalformed, "a controller the topology does not list")
		}
		return nil
	})
}

// capped lists a directory for a walk without its dotfiles, and reads no listing past what is left.
type capped struct {
	fs.FS
	left *int
}

func (c capped) Stat(name string) (fs.FileInfo, error) { return fs.Stat(c.FS, name) }

func (c capped) ReadDir(name string) ([]fs.DirEntry, error) {
	f, err := c.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	es, err := yamlfile.Entries(f, *c.left)
	*c.left -= len(es)
	return es, err
}

// named reports whether the layout names a file at path, or a directory that holds one.
func named(path []string, dir bool) bool {
	for _, want := range layout {
		if len(path) > len(want) || !dir && len(path) < len(want) || dir && len(path) == len(want) {
			continue
		}
		fits := true
		for i, seg := range path {
			switch want[i] {
			case "*":
				fits = naming.Valid(seg)
			case "*.yaml":
				fits = naming.ValidFile(seg)
			default:
				fits = seg == want[i]
			}
			if !fits {
				break
			}
		}
		if fits {
			return true
		}
	}
	return false
}
