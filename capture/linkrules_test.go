// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"testing"

	"github.com/sineferro/libhootl/redfish"
	"github.com/sineferro/roost/format/capdir"
)

func TestLinkPolicy(t *testing.T) {
	for rule, c := range map[capdir.Rule]struct{ withheld, kept bool }{
		"action": {true, true}, "sse": {true, true}, "attachment": {true, true}, "image": {true, true},
		"upload": {false, true}, "uri": {false, false}, "session": {false, false}, "outside": {false, false}, "": {false, false},
	} {
		if got := withheld(rule); got != c.withheld {
			t.Errorf("withheld(%q) = %v, want %v", rule, got, c.withheld)
		}
		if got := kept(rule); got != c.kept {
			t.Errorf("kept(%q) = %v, want %v", rule, got, c.kept)
		}
	}
	for name, c := range map[string]struct {
		l    redfish.Link
		want bool
	}{
		"a member's id as its key": {redfish.Link{Pointer: "/Members/0/@odata.id", Raw: "/redfish/v1/X"}, true},
		"an id of the body":        {redfish.Link{Pointer: "/@odata.id", Raw: "/redfish/v1/X"}, true},
		"a trailing slash":         {redfish.Link{Pointer: "/A/@odata.id", Raw: "/redfish/v1/X/"}, false},
		"a fragment":               {redfish.Link{Pointer: "/A/@odata.id", Raw: "/redfish/v1/X#a"}, false},
		"another service":          {redfish.Link{Pointer: "/A/@odata.id", Raw: "https://other/redfish/v1/X"}, false},
		"a key that is never id":   {redfish.Link{Pointer: "/Uri", Raw: "/redfish/v1/X"}, false},
		"a link skipped by a rule": {redfish.Link{Pointer: "/A/@odata.id", Raw: "/redfish/v1/X", Kind: "action"}, false},
	} {
		if got := unwithholds(c.l); got != c.want {
			t.Errorf("unwithholds(%s) = %v, want %v", name, got, c.want)
		}
	}
	for key, want := range map[string]bool{"/redfish/v1/Registries": true, "/redfish/v1/JsonSchemas": true,
		"/redfish/v1/Registries/": false, "/redfish/v1/registries": false, "": false} {
		if got := uncapped(key); got != want {
			t.Errorf("uncapped(%q) = %v, want %v", key, got, want)
		}
	}
	for _, c := range []struct {
		key, typ string
		want     bool
	}{
		{"/redfish/v1/Systems/1/LogServices/SEL/Entries", "", true},
		{"/redfish/v1/Systems/1/LogServices/SEL/Entries?$skip=2", "", true},
		{"/redfish/v1/Systems/1/LogServices/SEL/Entries/1", "", false},
		{"/redfish/v1/Systems/1/LogServices/Entries", "", false},
		{"/redfish/v1/Systems/1/LogServices/A/B/Entries", "", false},
		{"/redfish/v1/Anything", "#LogEntryCollection.LogEntryCollection", true},
		{"/redfish/v1/Anything", "#LogEntry.v1_0_0.LogEntry", false},
		{"", "", false},
	} {
		if got := logEntries(c.key, c.typ); got != c.want {
			t.Errorf("logEntries(%q, %q) = %v, want %v", c.key, c.typ, got, c.want)
		}
	}
	for pointer, want := range map[string]bool{"/Members@odata.nextLink": true, "/@odata.nextLink": true,
		"/Oem/@odata.nextLink": false, "/Members/0/@odata.id": false, "": false} {
		if got := page(pointer); got != want {
			t.Errorf("page(%q) = %v, want %v", pointer, got, want)
		}
	}
}
