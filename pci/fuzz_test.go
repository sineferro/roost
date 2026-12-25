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
	})
}

func FuzzFunctions(f *testing.F) { fuzzForm(f, pci.FormFunctions, functions) }

func FuzzPaths(f *testing.F) { fuzzForm(f, pci.FormPaths, paths) }

func FuzzLSPCI(f *testing.F) { fuzzForm(f, pci.FormLSPCI, detailed) }
