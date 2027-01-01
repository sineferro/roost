// SPDX-License-Identifier: BSD-3-Clause

package layoutfile

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/internal/take"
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

// maxNames is the most names that the texts of a file stand for in all, and maxLength the longest length, 1 km, and least the
// shortest of a thing.
const (
	maxNames  = 1 << 12
	maxLength = 1e6
	least     = 1e-3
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
func read(data []byte, shared *yamlfile.Reader, kind string, v any, resolve func(*take.Names) error) error {
	return take.File{Bytes: MaxBytes, Names: maxNames, Invalid: ErrInvalid}.Read(data, shared, kind, v, resolve)
}

func refuse(at, why string) error { return &fault.Error{Kind: ErrInvalid, At: at, Why: why} }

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
