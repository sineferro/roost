// SPDX-License-Identifier: BSD-3-Clause

package variables_test

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/redact/replace"
	"github.com/sineferro/roost/internal/variables"
)

// aMap has a place of each sort.
func aMap() *variables.Map {
	v := func(name string, k variables.Kind, value, from string) variables.Variable {
		return variables.Variable{Name: name, Kind: k, Value: value, From: from, Rule: variables.RuleOf(k, value)}
	}
	return &variables.Map{
		Variables: []variables.Variable{v("bmc.mac", variables.MAC, "02:00:5e:12:34:56", ""),
			v("bmc.ipv6", variables.IP, "fe80::5eff:fe12:3456", "bmc.mac"), v("gpu1.serial", variables.Serial, "S1A2B3C4", ""),
			v("bmc.host", variables.Host, "host-s1a2b3c4", "gpu1.serial"), v("cert1.sha256", variables.Print, "00ff", "")},
		Files: []variables.File{
			{Name: "bodies/1.json", Places: []replace.Found{
				{Start: 3, End: 20, Value: 0, Form: replace.Form{Notation: "00-00-00-00-00-00", Case: 2, Derived: 1,
					Escapes: []replace.Escape{{Code: 3, Signs: "/", Lower: true}}}},
				{Start: 30, End: 40, Value: -1},
				{Start: 50, End: 90, Value: 2, In: &replace.Run{Start: 4, End: 12, URL: true, Width: 76, Break: "\n",
					In: &replace.Run{Start: 1, End: 9, Bare: true}}},
			}, Certs: []variables.Cert{{Start: 100, End: 200, Number: 1, Break: "\n"}}},
			{Name: "capture.json", Places: []replace.Found{{Start: 1, End: 4, Value: 1}}},
		},
	}
}

// A map is read as it was written, and one that was cut off anywhere is not.
func TestMapReadsBack(t *testing.T) {
	var b bytes.Buffer
	if err := aMap().Write(&b); err != nil {
		t.Fatal(err)
	}
	got, err := variables.Read(bytes.NewReader(b.Bytes()))
	if err != nil || !reflect.DeepEqual(got, aMap()) {
		t.Errorf("read back it is %+v (%v)", got, err)
	}
	for n := range b.Len() - 1 {
		if _, err := variables.Read(bytes.NewReader(b.Bytes()[:n])); !errors.Is(err, variables.ErrMap) {
			t.Fatalf("cut off after %d bytes: %v", n, err)
		}
	}
	later := strings.Replace(b.String(), `"sanitizeMap":1`, `"sanitizeMap":2`, 1)
	if _, err := variables.Read(strings.NewReader(later)); !errors.Is(err, variables.ErrVersion) {
		t.Errorf("a later version: %v", err)
	}
	for was, now := range map[string]string{`"is":"bmc.mac"`: `"is":"nic1.mac"`, `"kind":"serial"`: `"kind":"rv"`,
		`"at":[3,20]`:  `"at":[3,2]`,
		`"for":"json"`: `"for":"rv"`, `"case":"upper"`: `"case":"rv"`, `"from":"bmc.mac"`: `"from":"rv"`} {
		if !strings.Contains(b.String(), was) {
			t.Fatalf("the map has no %s", was)
		}
		broken := strings.Replace(b.String(), was, now, 1)
		if _, err := variables.Read(strings.NewReader(broken)); !errors.Is(err, variables.ErrMap) {
			t.Errorf("with %s: %v", now, err)
		}
	}
}
