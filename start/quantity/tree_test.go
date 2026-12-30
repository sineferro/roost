// SPDX-License-Identifier: BSD-3-Clause

package quantity_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/start/quantity"
)

// Only a dark controller's rows are left out, and only where the capture holds nothing that they name: any other row stays,
// to be refused where it binds nothing.
func TestRowsOf(t *testing.T) {
	set := func(path string) *platform.Set {
		return &platform.Set{ID: path, Stated: []platform.StatedRow{{At: path + "#/A", Source: "q:a"}}}
	}
	pl := &platform.Platform{Sets: map[string]*platform.Set{"dark": set("/gone"),
		"darkheld": set("/held"), "lit": set("/absent"), "norows": {ID: "norows"}}}
	rows := quantity.RowsOf([]quantity.Resource{{Path: "/held", Body: []byte("{}")}}, pl, []string{"dark", "darkheld", "norows"})
	var at []string
	for _, r := range rows.All {
		at = append(at, r.At)
	}
	if want := []string{"/held#/A", "/absent#/A"}; !slices.Equal(at, want) {
		t.Errorf("rows at %q, want %q", at, want)
	}
	if got := slices.Sorted(maps.Keys(rows.Skipped)); !slices.Equal(got, []string{"dark"}) {
		t.Errorf("left out the rows of %q, want of dark alone", got)
	}
}
