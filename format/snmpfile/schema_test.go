// SPDX-License-Identifier: BSD-3-Clause

package snmpfile

import (
	"reflect"
	"testing"

	"github.com/sineferro/libhootl/testing/update"
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/testing/tagdump"
)

func TestRoostSchema(t *testing.T) {
	out, err := tagdump.Dump(tagdump.Layout{
		Roots: []tagdump.Root{{File: "snmp/*.yaml", Kind: "SNMPTable", Reader: "yaml", Type: reflect.TypeFor[Table]()}},
		Nodes: map[string]string{"snmpfile.Act.body": "the body of the act, as the thing's operator takes it"},
		Words: map[string][]string{
			"every file from":                   layoutfile.FromWords,
			"SNMPTable objects.*.type":          types,
			"SNMPTable tables.*.columns.*.type": types,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := tagdump.Golden("testdata/roost-schema.txt", out, update.Asked()); err != nil {
		t.Error(err)
	}
}
