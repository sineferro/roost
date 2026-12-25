// SPDX-License-Identifier: BSD-3-Clause

// Package admitted starts what a roost declares through admission: the tests' way to a resolved start.
package admitted

import (
	"testing"

	"github.com/sineferro/roost/characterize/admission"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/testing/machines"
)

// Resolved is req resolved against the roost at dir, the module's own test roost where dir is empty.
func Resolved(dir string, req admission.Request) (*admission.Resolved, error) {
	r, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return admission.Resolve(r, req)
}

// To is how a node moves to another bundle of the platform tree req names, in the roost at dir: admission.To, with the roost
// opened for each move.
func To(dir string, req admission.Request) func(bundle string) (*admission.Resolved, error) {
	return func(bundle string) (*admission.Resolved, error) {
		r, err := open(dir)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return admission.To(r, req)(bundle)
	}
}

// Families are the families of the roost at dir, the built-in ones beside them.
func Families(dir string) (profile.Table, error) {
	if dir == "" {
		var err error
		if dir, err = machines.OwnDir(); err != nil {
			return profile.Table{}, err
		}
	}
	return roostdir.FamilyTable(dir)
}

// PlatformIn is the platform tree of the roost at dir at bundle.
func PlatformIn(dir, tree, bundle string) (*platform.Platform, error) {
	r, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return r.Platform(tree, bundle)
}

// open opens the roost at dir, the module's own test roost where dir is empty.
func open(dir string) (*roostdir.Roost, error) {
	if dir == "" {
		var err error
		if dir, err = machines.OwnDir(); err != nil {
			return nil, err
		}
	}
	return roostdir.Open(dir)
}

// Own is the families of the test roost, beside those built in.
func Own(tb testing.TB) profile.Table {
	tb.Helper()
	table, err := Families("")
	if err != nil {
		tb.Fatal("the test roost does not load")
	}
	return table
}
