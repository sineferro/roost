// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"strings"
	"testing"
)

func TestRootCollections(t *testing.T) {
	for _, c := range []struct {
		name, body, systems, chassis string
	}{
		{"both named", `{"Systems":{"@odata.id":"/s"},"Chassis":{"@odata.id":"/c"}}`, "/s", "/c"},
		{"one named", `{"Systems":{"@odata.id":"/s"}}`, "/s", ""},
		{"a name of another case", `{"systems":{"@odata.id":"/s"},"Chassis":{"@odata.id":"/c"}}`, "", "/c"},
		{"the id in another case", `{"Systems":{"@ODATA.id":"/s"}}`, "", ""},
		{"a member given twice", `{"Systems":{"@odata.id":"/a"},"Systems":{"@odata.id":"/b"},"Chassis":{"@odata.id":"/c"}}`,
			"", ""},
		{"an id given twice", `{"Systems":{"@odata.id":"/a","@odata.id":"/b"},"Chassis":{"@odata.id":"/c"}}`, "", ""},
		{"a name twice elsewhere", `{"Oem":{"X":1,"X":2},"Systems":{"@odata.id":"/s"}}`, "", ""},
		{"a byte that is not UTF-8 elsewhere", "{\"Name\":\"\xff\",\"Systems\":{\"@odata.id\":\"/s\"}}", "", ""},
		{"a link that is no object", `{"Systems":"/s","Chassis":{"@odata.id":"/c"}}`, "", "/c"},
		{"an id that is no text", `{"Systems":{"@odata.id":5},"Chassis":{"@odata.id":"/c"}}`, "", "/c"},
		{"no JSON", `<html>`, "", ""},
		{"an array", `[]`, "", ""},
	} {
		if s, ch := rootCollections([]byte(c.body)); s != c.systems || ch != c.chassis {
			t.Errorf("%s: rootCollections = %q, %q; want %q, %q", c.name, s, ch, c.systems, c.chassis)
		}
	}
}

func TestStrictRootReads(t *testing.T) {
	t.Run("a root's checks build no tree of its values", func(t *testing.T) {
		allocs := func(n int) float64 {
			root := []byte("[" + strings.Repeat("{},", n) + "{}]")
			return testing.AllocsPerRun(3, func() {
				if _, _, err := rootLinks(root); err != nil {
					t.Fatal(err)
				}
			})
		}
		// A tree costs an allocation a member; the race detector's few of its own are no growth.
		if small, large := allocs(1<<10), allocs(1<<16); large > small+1<<8 {
			t.Errorf("a root of %d members took %v allocations, one of %d took %v", 1<<16, large, 1<<10, small)
		}
	})
	for _, c := range []struct {
		name, root, collection, systems string
		refused                         bool
	}{
		{"named", `{"Systems":{"@odata.id":"/redfish/v1/S"},"Links":{"Sessions":{"@odata.id":"/redfish/v1/Ses"}}}`,
			"/redfish/v1/Ses", "/redfish/v1/S", false},
		{"a name given twice", `{"Systems":{"@odata.id":"/redfish/v1/S"},"Systems":{"@odata.id":"/redfish/v1/T"}}`, "", "", true},
		{"an unrelated name given twice below", `{"Oem":{"X":1,"X":2},"Systems":{"@odata.id":"/redfish/v1/S"}}`, "", "", true},
		{"a byte that is not UTF-8", "{\"Name\":\"\xff\",\"Systems\":{\"@odata.id\":\"/redfish/v1/S\"}}", "", "", true},
		{"a name of another case", `{"systems":{"@odata.id":"/redfish/v1/S"}}`, defaultCollection, defaultSystems, false},
		{"no JSON", `x`, defaultCollection, defaultSystems, false},
		{"no body", ``, defaultCollection, defaultSystems, false},
		{"a number past any float", `{"Big":1e400,"Systems":{"@odata.id":"/redfish/v1/S"}}`, defaultCollection,
			"/redfish/v1/S", false},
		{"a lone surrogate", `{"Name":"\ud800","Systems":{"@odata.id":"/redfish/v1/S"}}`, "", "", true},
	} {
		col, sys, err := rootLinks([]byte(c.root))
		if (err != nil) != c.refused || col != c.collection || sys != c.systems {
			t.Errorf("%s: rootLinks = %q, %q, %v; want %q, %q, refused %v", c.name, col, sys, err, c.collection,
				c.systems, c.refused)
		}
	}
	for _, c := range []struct{ name, body, want string }{
		{"named", `{"Name":"Relay 0"}`, "Relay 0"},
		{"given twice", `{"Name":"a","Name":"b"}`, ""},
		{"given twice below", `{"Name":"a","Oem":{"X":1,"X":2}}`, ""},
		{"another case", `{"name":"a"}`, ""},
		{"no text", `{"Name":5}`, ""},
		{"no JSON", `Name`, ""},
	} {
		if got := nameOf([]byte(c.body)); got != c.want {
			t.Errorf("%s: nameOf = %q, want %q", c.name, got, c.want)
		}
	}
}
