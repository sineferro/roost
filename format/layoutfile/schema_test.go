// SPDX-License-Identifier: BSD-3-Clause

package layoutfile

import (
	"reflect"
	"testing"

	"github.com/sineferro/libhootl/testing/update"
	"github.com/sineferro/roost/testing/tagdump"
)

func schemaLayout() tagdump.Layout {
	return tagdump.Layout{
		Roots: []tagdump.Root{
			{File: "layout.yaml", Kind: "Layout", Reader: "yaml", Type: reflect.TypeFor[layoutForm]()},
			{File: "racks/*.yaml", Kind: "Rack", Reader: "yaml", Type: reflect.TypeFor[rackForm]()},
			{File: "halls/*.yaml", Kind: "Hall", Reader: "yaml", Type: reflect.TypeFor[hallForm]()},
		},
		Custom: map[reflect.Type]string{reflect.TypeFor[Stage](): "a text, or a list of texts"},
		Words: map[string][]string{
			"every file from":        FromWords,
			"Layout airflow":         {FrontToRear, RearToFront},
			"Rack slots.*.faces":     {Front, Rear},
			"Hall rows.*.faces":      {North, South, East, West},
			"Hall aisles.*.contains": {Hot, Cold},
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
