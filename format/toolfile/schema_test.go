// SPDX-License-Identifier: BSD-3-Clause

package toolfile

import (
	"reflect"
	"testing"

	"github.com/sineferro/libhootl/testing/update"
	"github.com/sineferro/roost/testing/tagdump"
	"github.com/sineferro/roost/yamlfile"
)

func schemaLayout() tagdump.Layout {
	return tagdump.Layout{
		Roots: []tagdump.Root{{File: "tools/*.yaml", Kind: "Tool", Reader: "yaml", Type: reflect.TypeFor[Tool]()}},
		Custom: map[reflect.Type]string{
			reflect.TypeFor[yamlfile.Duration](): "a Go duration in a string: 31s, 5m, 1h",
		},
		Words: map[string][]string{
			"Tool output":   outputs,
			"Tool run auth": Auths,
		},
	}
}

func TestRoostSchema(t *testing.T) {
	out, err := tagdump.Dump(schemaLayout())
	if err != nil {
		t.Fatal(err)
	}
	if err := tagdump.Golden("testdata/roost-schema.txt", out, update.Asked()); err != nil {
		t.Error(err)
	}
}
