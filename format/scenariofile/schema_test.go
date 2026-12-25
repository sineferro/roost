// SPDX-License-Identifier: BSD-3-Clause

package scenariofile

import (
	"flag"
	"reflect"
	"slices"
	"testing"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/toolfile"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/testing/tagdump"
	"github.com/sineferro/roost/yamlfile"
)

var update = flag.Bool("update", false, "rewrite testdata/roost-schema.txt")

func schemaLayout() tagdump.Layout {
	return tagdump.Layout{
		Roots: []tagdump.Root{{File: "scenarios/*.yaml", Kind: "Scenario", Reader: "yaml", Type: reflect.TypeFor[Scenario]()}},
		Custom: map[reflect.Type]string{
			reflect.TypeFor[Doc]():               "any JSON value, as YAML writes it",
			reflect.TypeFor[Login]():             "admin | {user, password}",
			reflect.TypeFor[IPMILogin]():         "admin | {user, password}",
			reflect.TypeFor[Num]():               "a whole number from 0, in decimal digits or as 0x and hexadecimal ones",
			reflect.TypeFor[PathRef]():           "true | a path",
			reflect.TypeFor[yamlfile.Duration](): "a Go duration in a string: 31s, 5m, 1h",
			reflect.TypeFor[HeaderValue]():       "a string, or null for a header that is absent",
			reflect.TypeFor[Param]():             "a JSON scalar | a list of strings",
			reflect.TypeFor[Expect]():            "the name of one of the scenario's checks | the mapping of its keys",
			reflect.TypeFor[Test](): "a scalar | {source: a row name} | one member of {not, oneOf, has, same, equal}, " +
				"and a mask beside it for the bytes of an ipmi command",
		},
		Words: map[string][]string{
			"Scenario roles reserved":           reservedRoles,
			"Scenario needs":                    slices.Concat(machinefile.Features, platform.CapabilityNames()),
			"Scenario request method":           methods,
			"Scenario expect outcome":           outcomes,
			"Scenario client auth":              toolfile.Auths,
			"Scenario expect exit":              {"0", "nonzero", "1 to 255"},
			"Scenario save header":              headers,
			"Scenario ipmi level":               privileges,
			"Scenario ipmi expect login":        {"refused"},
			"Scenario redfishtool args options": options,
			"Scenario expect.at operators":      testOps,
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
