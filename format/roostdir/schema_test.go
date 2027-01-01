// SPDX-License-Identifier: BSD-3-Clause

package roostdir

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sineferro/libhootl/testing/update"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/tagdump"
	"github.com/sineferro/roost/yamlfile"
)

func schemaLayout() tagdump.Layout {
	var rulable []string
	for _, c := range identity.Classes() {
		if c != identity.Freetext && c != identity.Timestamp {
			rulable = append(rulable, string(c))
		}
	}
	return tagdump.Layout{
		Roots: []tagdump.Root{
			{File: "roost.yaml", Kind: "Roost", Reader: "yaml", Type: reflect.TypeFor[platform.Header]()},
			{File: "sanitizer/*.yaml", Kind: "SanitizerRules", Reader: "yaml", Type: reflect.TypeFor[rules.RoostFile]()},
		},
		Words: map[string][]string{
			"every file apiVersion": {yamlfile.APIVersion},
			"SanitizerRules action": {string(rules.ActionReplace)},
			"SanitizerRules class":  rulable,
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

// The kinds the packages of a roost's files decode are those the goldens describe.
func TestSchemaKinds(t *testing.T) {
	for dir, want := range map[string]string{".": "Roost", "../machinefile": "Machine", "../scenariofile": "Scenario",
		"../toolfile": "Tool", "../../platform/physics": "Device"} {
		if got, err := tagdump.KindsIn(dir); err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("the code in %s decodes the kinds %v, %v; want %s", dir, got, err, want)
		}
	}
}
