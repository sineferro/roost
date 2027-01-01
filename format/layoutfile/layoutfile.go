// SPDX-License-Identifier: BSD-3-Clause

package layoutfile

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/libhootl/encoding/numbered"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
)

var (
	// ErrInvalid is a file that reads as YAML and describes no place there can be.
	ErrInvalid = errors.New("is not a valid layout")
	// ErrAbsent is what a caller answers for a platform or a rack that the roost does not have.
	ErrAbsent = errors.New("is not in the roost")
)

// MaxBytes is the most bytes a layout, a rack or a hall may hold.
const MaxBytes = 64 << 10

// The other bounds of a file, those of one document as yamlfile has them. maxNames is the most names that its texts stand for
// in all, and maxLength the longest length, 1 km, and least the shortest of a thing.
const (
	maxNodes, maxWidth, maxDepth = 8 << 10, 1 << 10, 8
	maxNames                     = 1 << 12
	maxLength                    = 1e6
	least                        = 1e-3
)

// slack is how far two numbers may be apart, in mm, and be meant as one.
const slack = 0.01

// FromWords are the words for where the numbers of a file come from, from the best to the least.
var FromWords = []string{"measured", "data-sheet", "published", "fitted", "read-off-a-figure", "invented"}

// NoFrom is why another word is refused.
const NoFrom = "none of measured, data-sheet, published, fitted, read-off-a-figure and invented"

// Box is a space along the axes of what it is in: its lower left front corner, and its width, height and depth.
type Box struct {
	At   [3]float64 `json:"at"`
	Size [3]float64 `json:"size"`
}

func (b Box) end(axis int) float64 { return b.At[axis] + b.Size[axis] }

func (b Box) middle(axis int) float64 { return b.At[axis] + b.Size[axis]/2 }

// overlaps says whether a and b share space. Two that touch do not.
func (b Box) overlaps(o Box) bool {
	return b.Abreast(o) && b.shared(o, 2) >= slack
}

// Abreast says whether b and o share some of the width and the height of what they are in, so that air that goes along its depth
// meets one behind the other. Two that touch do not, also where the rounding of their places makes them seem to.
func (b Box) Abreast(o Box) bool { return b.shared(o, 0) >= slack && b.shared(o, 1) >= slack }

// shared is how far b and o are beside each other along an axis, 0 or less where they are not.
func (b Box) shared(o Box, axis int) float64 {
	return min(b.end(axis), o.end(axis)) - max(b.At[axis], o.At[axis])
}

// within says whether b is inside of what is size large.
func (b Box) within(size [3]float64) bool {
	for i := range size {
		if b.At[i] < -slack || b.end(i) > size[i]+slack {
			return false
		}
	}
	return true
}

// head is what each of the three files opens with.
type head struct {
	APIVersion string    `yaml:"apiVersion"`
	Kind       string    `yaml:"kind"`
	From       string    `yaml:"from"`
	After      string    `yaml:"after"`
	Size       []float64 `yaml:"size"`
}

func (h *head) check() (size [3]float64, err error) {
	switch {
	case !slices.Contains(FromWords, h.From):
		return size, refuse("/from", NoFrom)
	case len(h.After) > 1<<10:
		return size, refuse("/after", "over 1024 bytes")
	}
	return sizeAt("/size", h.Size)
}

// read reads data, a document of kind, into v, its nodes charged to shared where that is given, and then has resolve make of it
// what it comes to.
func read(data []byte, shared *yamlfile.Reader, kind string, v any, resolve func(*names) error) error {
	y := yamlfile.New(yamlfile.Limits{Bytes: MaxBytes, Nodes: maxNodes, Width: maxWidth, Depth: maxDepth,
		KeyWork: 2 * maxWidth * maxWidth})
	err := y.Document(data, kind, v, func(doc *yaml.Node) error { return yamlfile.NoNull(yamlfile.Below(doc), "") })
	if err == nil && shared != nil {
		err = shared.Charge(maxNodes - y.NodesLeft())
	}
	if err == nil {
		err = resolve(&names{left: maxNames})
	}
	if err != nil {
		return yamlfile.Refused(ErrInvalid, err, data)
	}
	return nil
}

func refuse(at, why string) error { return &fault.Error{Kind: ErrInvalid, At: at, Why: why} }

// under is the place of the key name below at.
func under(at, name string) string { return at + "/" + fault.Key(name) }

// names expands the texts of one file, which may stand for only so many names in all.
type names struct{ left int }

// of is the names that text stands for.
func (n *names) of(at, text string) ([]string, error) {
	out := []string{text}
	if numbered.Ranged(text) {
		var err error
		if out, err = numbered.Expand(text, min(n.left, maxNames)); err != nil {
			return nil, refuse(at, err.Error())
		}
	}
	if n.left -= len(out); n.left < 0 {
		return nil, refuse(at, numbered.ErrMany.Error())
	}
	return out, nil
}

// list is the names that the texts of the list at at stand for, none of them twice.
func (n *names) list(at string, texts []string) ([]string, error) {
	var out []string
	for i, text := range texts {
		at := fmt.Sprintf("%s/%d", at, i)
		more, err := n.of(at, text)
		if err != nil {
			return nil, err
		}
		for _, name := range more {
			if slices.Contains(out, name) {
				return nil, refuse(at, "a name twice")
			}
			out = append(out, name)
		}
	}
	return out, nil
}

// each gives f every entry of m, a mapping at at whose keys may have a range: by its key, with the names that this stands for
// and with its place. No name may be there twice, and each has to be valid.
func each[T any](n *names, at string, m map[string]T, valid func(string) bool,
	f func(at string, names []string, v T) error) error {
	seen := map[string]bool{}
	for _, key := range slices.Sorted(maps.Keys(m)) {
		at := under(at, key)
		all, err := n.of(at, key)
		if err != nil {
			return err
		}
		for _, name := range all {
			switch {
			case !valid(name):
				return refuse(at, "no name that a thing may have here")
			case seen[name]:
				return refuse(at, "a name that is there already")
			}
			seen[name] = true
		}
		if err := f(at, all, m[key]); err != nil {
			return err
		}
	}
	return nil
}

// isSlot says whether s names a slot, a manifold or a stream: with a letter first, so that no slot is taken for the number of
// a unit.
func isSlot(s string) bool { return naming.Valid(s) && (s[0] < '0' || s[0] > '9') }

// numbersAt is the list of n lengths at at, each no less than from.
func numbersAt(at string, list []float64, n int, from float64) error {
	if len(list) != n {
		return refuse(at, fmt.Sprintf("not a list of %d numbers", n))
	}
	for i, v := range list {
		if math.IsNaN(v) || v < from || v > maxLength {
			return refuse(fmt.Sprintf("%s/%d", at, i), "a length out of range")
		}
	}
	return nil
}

// sizeAt is the width, the height and the depth at at.
func sizeAt(at string, list []float64) (size [3]float64, err error) {
	if err := numbersAt(at, list, len(size), least); err != nil {
		return size, err
	}
	return [3]float64(list), nil
}

// thousandth is v without what arithmetic leaves far behind its point.
func thousandth(v float64) float64 { return math.Round(v*1000) / 1000 }

// sentence joins some names for a line that a person reads: the first few, and how many more there are.
func sentence(names []string) string {
	const shown = 8
	out, more := "", 0
	for i, name := range names {
		switch {
		case i >= shown:
			more++
		case i > 0:
			out += ", " + name
		default:
			out = name
		}
	}
	if more > 0 {
		out += fmt.Sprintf(" and %d more", more)
	}
	return out
}
