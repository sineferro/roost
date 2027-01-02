// SPDX-License-Identifier: BSD-3-Clause

package plantfile

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/update"
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/tagdump"
)

func TestRoostSchema(t *testing.T) {
	out, err := tagdump.Dump(tagdump.Layout{
		Roots: []tagdump.Root{{File: "plants/*.yaml", Kind: "Plant", Reader: "yaml", Type: reflect.TypeFor[plantForm]()}},
		Words: map[string][]string{
			"Plant probes.*.reads": {"temperature", "pressure", "flow"},
			"every file from":      layoutfile.FromWords,
			"Plant feeds.*.line":   lines[1:],
			"Plant loops.*.hold":   {"speed", "pressure", "flow"},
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

// The JSON of a plant has one style of names: every member says its name, in lower case first.
func TestJSONNames(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(of reflect.Type) {
		switch of.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			walk(of.Elem())
		case reflect.Struct:
			if seen[of] {
				return
			}
			seen[of] = true
			for f := range of.Fields() {
				name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
				if name == "-" || !f.IsExported() {
					continue
				}
				if !f.Anonymous && (name == "" || name[0] < 'a' || name[0] > 'z') {
					t.Errorf("%s.%s is %q in JSON", of, f.Name, name)
				}
				walk(f.Type)
			}
		}
	}
	walk(reflect.TypeFor[Plant]())
}
