// SPDX-License-Identifier: BSD-3-Clause

package machinefile_test

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/format/machinefile"
)

// An edit is idle where no variant that it is made in has a resource that it could change.
func TestIdleEdits(t *testing.T) {
	const resources = "  - {path: /redfish/v1/on, style: c, when: [s], body: {}}\n" +
		"  - {path: /redfish/v1/list, style: c, collection: {type: Thing, name: List, members: []}}\n" +
		"  - {path: /redfish/v1/text, style: c, text: x}\n" +
		"  - {path: /redfish/v1/dark, style: d, body: {}}\n"
	m, err := machinefile.Read([]byte(off(resources, `
  {path: /redfish/v1, pointer: /a, value: 1},
  {path: /redfish/v1, value: {b: 1}},
  {path: /redfish/v1, pointer: "/a/~0~1/", value: 1},
  {path: /redfish/v1/on, pointer: /a, value: 1},
  {path: /redfish/v1/on, when: [s], pointer: /a, value: 1},
  {path: /redfish/v1/list, pointer: /Name, value: x},
  {path: /redfish/v1/gone, pointer: /a, value: 1},
  {path: /redfish/v1/on, when: ["!s"], pointer: /a, value: 1},
  {path: /redfish/v1/text, pointer: /a, value: 1},
  {path: /redfish/v1/dark, pointer: /a, value: 1}`)))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := m.IdleEdits(), []int{6, 7, 8, 9}; !slices.Equal(got, want) {
		t.Errorf("IdleEdits = %v, want %v", got, want)
	}
}
