// SPDX-License-Identifier: BSD-3-Clause

package machinefile_test

import (
	"fmt"
	"github.com/sineferro/roost/testing/testkit"
	"slices"
	"testing"

	"github.com/sineferro/roost/format/machinefile"
)

func TestExpand(t *testing.T) {
	const body = machine + `switches: [big, small]
hostOff:
  dark: [c]
  status: 503
  form: e
  edits:
    - {path: /redfish/v1, pointer: /On, value: false}
    - {path: /redfish/v1, pointer: /Big, value: 1.5e+3, when: [big]}
failures:
  - {path: /redfish/v1/Gone, status: 404, form: e, when: ["!big"]}
resources:
  - path: /redfish/v1
    style: c
    body: {Id: r, Name: null, On: true, Real: 1.50, Big: 9007199254740993, Huge: 1e400, Text: "1e400", List: [a, {b: [1]}]}
  - {path: /redfish/v1/Small, when: [small, "!big"], style: c, text: x}
  - {path: /redfish/v1/Big, when: [big], style: c, collection: {type: Things, name: Big, members: [/redfish/v1/Small]}}
`
	m, err := machinefile.Read([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		on              []string
		paths           []string
		failures, edits int
	}{
		{nil, []string{"/redfish/v1"}, 1, 1},
		{[]string{"small"}, []string{"/redfish/v1", "/redfish/v1/Small"}, 1, 1},
		{[]string{"big", "small"}, []string{"/redfish/v1", "/redfish/v1/Big"}, 0, 2},
	} {
		x, err := m.Expand(c.on)
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, r := range x.Resources {
			paths = append(paths, r.Path)
		}
		if !slices.Equal(paths, c.paths) || len(x.Failures) != c.failures || len(x.Edits) != c.edits {
			t.Errorf("switches %v: %v, %d failures, %d edits; want %v, %d and %d", c.on, paths, len(x.Failures),
				len(x.Edits), c.paths, c.failures, c.edits)
		}
		if want := `{"Id":"r","Name":null,"On":true,"Real":1.50,"Big":9007199254740993,"Huge":1e400,` +
			`"Text":"1e400","List":["a",{"b":[1]}]}`; jsonOf(
			x.Resources[0].Body) != want {
			t.Errorf("the root's body %s, want %s", jsonOf(x.Resources[0].Body), want)
		}
	}
	if _, err := m.Expand([]string{"HUNTER2"}); !testkit.Says(fmt.Sprint(err),
		"is not a valid machine: a switch the machine does not have") {
		t.Errorf("an unknown switch: %v", err)
	}
}
