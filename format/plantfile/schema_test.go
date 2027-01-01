// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"reflect"
	"testing"

	"github.com/sineferro/libhootl/testing/update"
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/tagdump"
)

func TestRoostSchema(t *testing.T) {
	out, err := tagdump.Dump(tagdump.Layout{
		Roots: []tagdump.Root{{File: "plants/*.yaml", Kind: "Plant", Reader: "yaml", Type: reflect.TypeFor[plantForm]()}},
		Words: map[string][]string{
			"every file from":    layoutfile.FromWords,
			"Plant feeds.*.line": lines[1:],
			"Plant loops.*.hold": {"speed", "pressure", "flow"},
			"Plant probes.*.side": {layoutfile.Front, layoutfile.Rear, layoutfile.DoorName,
				"floor", "ceiling", "supply", "return"},
			"Plant kinds.loops.*.coolant": {"water", "pg25"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := tagdump.Golden("testdata/roost-schema.txt", out, update.Asked()); err != nil {
		t.Error(err)
	}
}
