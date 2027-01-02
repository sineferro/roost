// SPDX-License-Identifier: BSD-3-Clause

package take

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/libhootl/encoding/numbered"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
)

// The bounds of one document, as yamlfile has them.
const maxNodes, maxWidth, maxDepth = 8 << 10, 1 << 10, 8

// File is what a kind of file may hold: its bytes, the names that its texts stand for in all, and the kind of its refusals.
type File struct {
	Bytes, Names int
	// Depth is how deep it may be nested, 0 for 8.
	Depth   int
	Invalid error
}

// Read reads data, a document of kind, into v, its nodes charged to shared where that is given, and then has resolve make of
// it what it comes to.
func (f File) Read(data []byte, shared *yamlfile.Reader, kind string, v any, resolve func(*Names) error) error {
	y := yamlfile.New(yamlfile.Limits{Bytes: f.Bytes, Nodes: maxNodes, Width: maxWidth, Depth: cmp.Or(f.Depth, maxDepth),
		KeyWork: 2 * maxWidth * maxWidth})
	err := y.Document(data, kind, v, func(doc *yaml.Node) error { return yamlfile.NoNull(yamlfile.Below(doc), "") })
	if err == nil && shared != nil {
		err = shared.Charge(maxNodes - y.NodesLeft())
	}
	if err == nil {
		err = resolve(&Names{Invalid: f.Invalid, most: f.Names, left: f.Names})
	}
	if err != nil {
		return yamlfile.Refused(f.Invalid, err, data)
	}
	return nil
}

// Names expands the texts of one file, which may stand for only so many names in all.
type Names struct {
	Invalid    error
	most, left int
}

// NewNames is the Names of what may stand for at most most names in all.
func NewNames(invalid error, most int) *Names {
	return &Names{Invalid: invalid, most: most, left: most}
}

// Refuse refuses the file at a place.
func (n *Names) Refuse(at, why string) error { return &fault.Error{Kind: n.Invalid, At: at, Why: why} }

// Under is the place of the key name below at.
func Under(at, name string) string { return at + "/" + fault.Key(name) }

// Of is the names that text stands for.
func (n *Names) Of(at, text string) ([]string, error) {
	out := []string{text}
	if numbered.Ranged(text) {
		var err error
		if out, err = numbered.Expand(text, min(n.left, n.most)); err != nil {
			return nil, n.Refuse(at, err.Error())
		}
	}
	if n.left -= len(out); n.left < 0 {
		return nil, n.Refuse(at, numbered.ErrMany.Error())
	}
	return out, nil
}

// List is the names that the texts of the list at at stand for, none of them twice.
func (n *Names) List(at string, texts []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for i, text := range texts {
		at := fmt.Sprintf("%s/%d", at, i)
		more, err := n.Of(at, text)
		if err != nil {
			return nil, err
		}
		for _, name := range more {
			if seen[name] {
				return nil, n.Refuse(at, "a name twice")
			}
			seen[name] = true
			out = append(out, name)
		}
	}
	return out, nil
}

// Each gives f every entry of m, a mapping at at whose keys may have a range: by its key, with the names that this stands for
// and with its place. No name may be there twice, and each has to be valid.
func Each[T any](n *Names, at string, m map[string]T, valid func(string) bool,
	f func(at string, names []string, v T) error) error {
	seen := map[string]bool{}
	for _, key := range slices.Sorted(maps.Keys(m)) {
		at := Under(at, key)
		all, err := n.Of(at, key)
		if err != nil {
			return err
		}
		for _, name := range all {
			switch {
			case !valid(name):
				return n.Refuse(at, "no name that a thing may have here")
			case seen[name]:
				return n.Refuse(at, "a name that is there already")
			}
			seen[name] = true
		}
		if err := f(at, all, m[key]); err != nil {
			return err
		}
	}
	return nil
}
