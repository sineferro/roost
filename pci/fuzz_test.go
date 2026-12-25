// SPDX-License-Identifier: BSD-3-Clause

package pci_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/pci"
)

var refusals = []error{pci.ErrForm, pci.ErrMalformed, pci.ErrNumbers, pci.ErrDetail, pci.ErrTooLarge, pci.ErrTwice, pci.ErrDiffer}

// fuzzForm holds the reader of one form to its contract: a listing is refused in fixed words, or its functions, joined, are
// refused in fixed words or are a tree in order that a file holds as it is.
func fuzzForm(f *testing.F, form pci.Form, seeds ...string) {
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		l, err := pci.Read(strings.NewReader(text))
		if err != nil {
			if !slices.ContainsFunc(refusals, func(is error) bool { return errors.Is(err, is) }) {
				t.Fatalf("refused as %v", err)
			}
			return
		}
		if l.Form != form {
			t.Skip()
		}
		fs, err := pci.Join(l)
		if err != nil {
			return
		}
		sorted := slices.IsSortedFunc(fs, func(a, b pci.Function) int { return a.Address.Compare(b.Address) })
		if len(fs) != len(l.Functions) || !sorted {
			t.Fatalf("%d functions of %d, or out of order", len(fs), len(l.Functions))
		}
		out, err := yaml.Marshal(fs)
		if err != nil {
			t.Fatal(err)
		}
		var back []pci.Function
		if err := yaml.Unmarshal(out, &back); err != nil || !reflect.DeepEqual(fs, back) {
			t.Fatalf("read back as %+v, %v, from\n%s", back, err, out)
		}
		if again, err := pci.Join(&pci.Listing{Functions: slices.Clone(fs)}, l); err != nil || !reflect.DeepEqual(again, fs) {
			t.Fatalf("joined with its own source: %v, %v", again, err)
		}
		compareFuzzed(t, fs)
	})
}

// compareFuzzed holds a comparison to no difference between functions and themselves, and none of places or ids where only the
// buses have other numbers: of roots that are alike in those, one may be taken for another.
func compareFuzzed(t *testing.T, fs []pci.Function) {
	c, err := pci.Compare(fs, fs, false)
	if errors.Is(err, pci.ErrUnplaced) || errors.Is(err, pci.ErrRoots) {
		return
	}
	if err != nil || len(c.Differences) != 0 || c.Found != len(fs) {
		t.Fatalf("with themselves: %+v, %v", c, err)
	}
	if other, ok := renumbered(fs); ok {
		c, err := pci.Compare(fs, other, true)
		if err != nil || c.Found != len(fs) || c.Own != nil || c.Guest["id"] > 0 ||
			slices.ContainsFunc(c.Differences, func(d pci.Difference) bool {
				return slices.Contains([]string{"extra", "moved", "id"}, d.Class)
			}) {
			t.Fatalf("renumbered as %v: %+v, %v", places(other), c, err)
		}
	}
}

// renumbered is the functions with the buses of a guest: one domain, whose bus 00 no root of theirs but bus 0000:00 is. It is
// false where one has no place, or is on another bus than its bridge's first, or there are too many buses.
func renumbered(fs []pci.Function) ([]pci.Function, bool) {
	buses := map[pci.Bus]uint8{{}: 0}
	at := func(a pci.Address) pci.Address {
		return pci.Address{Bus: buses[a.On()], Device: a.Device, Function: a.Function}
	}
	out := slices.Clone(fs)
	far := map[pci.Address]*pci.Byte{}
	for _, f := range fs {
		far[f.Address] = f.Secondary
	}
	for i := range out {
		f := &out[i]
		if f.Parent == nil && !f.OnRoot() || f.Parent != nil && uint8(*far[*f.Parent]) != f.Address.Bus {
			return nil, false
		}
		if _, ok := buses[f.Address.On()]; !ok {
			if len(buses) > 0xff {
				return nil, false
			}
			buses[f.Address.On()] = uint8(len(buses)) //nolint:gosec // at most ff
		}
		f.Address = at(f.Address)
		if f.Parent != nil {
			parent := at(*f.Parent)
			f.Parent = &parent
		} else {
			on := f.Address.On()
			f.Root = &on
		}
		f.Secondary = nil
	}
	return out, true
}

func FuzzFunctions(f *testing.F) { fuzzForm(f, pci.FormFunctions, functions) }

func FuzzPaths(f *testing.F) { fuzzForm(f, pci.FormPaths, paths) }

func FuzzLSPCI(f *testing.F) { fuzzForm(f, pci.FormLSPCI, detailed) }
