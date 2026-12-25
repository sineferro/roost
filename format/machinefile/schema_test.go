// SPDX-License-Identifier: BSD-3-Clause

package machinefile

import (
	"flag"
	"reflect"
	"testing"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/testing/tagdump"
	"github.com/sineferro/roost/yamlfile"
)

var update = flag.Bool("update", false, "rewrite testdata/roost-schema.txt")

func schemaLayout() tagdump.Layout {
	var classes []string
	for _, c := range identity.Classes() {
		classes = append(classes, string(c))
	}
	return tagdump.Layout{
		Roots: []tagdump.Root{{File: "machines/*.yaml", Kind: "Machine", Reader: "yaml", Type: reflect.TypeFor[Machine]()}},
		Custom: map[reflect.Type]string{
			reflect.TypeFor[yamlfile.Duration](): "a Go duration in a string: 31s, 5m, 1h",
		},
		Nodes: map[string]string{
			"machinefile.HostOff.edits.value": "free YAML, carried as data",
			"machinefile.Resource.body":       "free YAML, carried as data",
		},
		Words: map[string][]string{
			"Machine identity[].class":  classes,
			"Machine styles.*.encoding": encodings,
		},
	}
}

func TestRoostSchema(t *testing.T) {
	out, err := tagdump.Dump(schemaLayout())
	if err != nil {
		t.Fatal(err)
	}
	if err := tagdump.Golden("testdata/roost-schema.txt", out, *update); err != nil {
		t.Error(err)
	}
}
