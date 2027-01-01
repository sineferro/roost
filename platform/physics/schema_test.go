// SPDX-License-Identifier: BSD-3-Clause

package physics

import (
	"reflect"
	"testing"

	"github.com/sineferro/libhootl/testing/update"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/tagdump"
	"github.com/sineferro/roost/yamlfile"
)

func TestRoostSchema(t *testing.T) {
	out, err := tagdump.Dump(tagdump.Layout{
		Roots:  []tagdump.Root{{File: "devices/*.yaml", Kind: "Device", Reader: "yaml", Type: reflect.TypeFor[deviceForm]()}},
		Custom: map[reflect.Type]string{reflect.TypeFor[layoutfile.Stage](): "a text, or a list of texts"},
		Words: map[string][]string{"every file apiVersion": {yamlfile.APIVersion},
			"Device from": layoutfile.FromWords},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := tagdump.Golden("testdata/roost-schema.txt", out, update.Asked()); err != nil {
		t.Error(err)
	}
}
