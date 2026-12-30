// SPDX-License-Identifier: BSD-3-Clause

package crawl_test

import (
	"strings"
	"testing"

	"github.com/sineferro/libhootl/redfish"
	"github.com/sineferro/roost/crawl"
)

func TestSkip(t *testing.T) {
	const coll = "/redfish/v1/SessionService/Sessions"
	for _, c := range []struct {
		raw, keyRule, action, rule string
	}{
		{"https://pdu.example/redfish/v1/x", "", "external", ""},
		{"//pdu.example/redfish/v1/x", "", "external", ""},
		{"https://images.example/x.iso", "image", "external", ""},
		{"https://pdu.example/redfish/v1/Actions/x", "", "external", ""},
		{"/redfish/v1/Chassis/1", "", "", ""},
		{"/redfish", "", "", ""},
		{"/redfish/", "", "", ""},
		{"/redfish/v1/Chassis/1#/Fans/0", "", "", ""},
		{"/redfish/v1/Chassis?$skip=2", "", "", ""},
		{"/FWUpdate", "upload", "skipped", "upload"},
		{"/redfish/v1/Chassis/1/Actions/x", "uri", "skipped", "uri"},
		{coll + "/1", "sse", "skipped", "sse"},
		{coll + "/1", "", "skipped", "session"},
		{coll + "/7?$select=Id", "", "skipped", "session"},
		{coll + "/7?$filter=Path eq '/a/b'", "", "skipped", "session"},
		{coll + "/%37", "", "skipped", "session"},
		{coll + "/%37/x", "", "", ""},
		{coll + "/Actions", "", "skipped", "session"},
		{coll + "/%41ctions", "", "skipped", "session"},
		{coll + "/..", "", "skipped", "outside"},
		{coll + "/.", "", "skipped", "outside"},
		{coll + "/%2E%2e", "", "skipped", "outside"},
		{coll + "/...", "", "skipped", "session"},
		{coll + "/7/x?$select=Id", "", "", ""},
		{coll + "?$top=1", "", "", ""},
		{"/redfish/v1/Systems/1/%41ctions/Reset", "", "skipped", "action"},
		{"/redfish/v1/Systems/1/%61ctions/Reset", "", "", ""},
		{"/notredfish/Actions/x", "", "skipped", "action"},
		{"/redfish/v1/x?next=/Actions/x", "", "", ""},
		{"/redfish/v1/x?p=/../x", "", "", ""},
		{"/redfish/v1/a~b", "", "", ""},
		{"/redfish/v1/a!b", "", "", ""},
		{coll + "/1/", "", "skipped", "session"},
		{coll + "/1#/Oem", "", "skipped", "session"},
		{coll, "", "", ""},
		{coll + "/", "", "", ""},
		{coll + "/1/Oem", "", "", ""},
		{"/redfish/v1/SessionService/SessionsX/1", "", "", ""},
		{"/redfish/v1/SessionService/Session/1", "", "", ""},
		{"/redfish/v1/Systems/1/Actions/ComputerSystem.Reset", "", "skipped", "action"},
		{"/redfish/v1/Systems/1/Actions", "", "skipped", "action"},
		{"/redfish/v1/Systems/1/Actions/x#/y", "", "skipped", "action"},
		{"/redfish/v1/Systems/1/ActionsLog", "", "", ""},
		{"/redfish/v1/Systems/1/actions", "", "", ""},
		{"/notredfish/x", "", "skipped", "outside"},
		{"/notredfish/x#/y", "", "skipped", "outside"},
		{"/redfishx/y", "", "skipped", "outside"},
		{"redfish/v1/Chassis", "", "skipped", "outside"},
		{"", "", "skipped", "outside"},
		{"/redfish/v1/./x", "", "skipped", "outside"},
		{"/redfish/v1/../x", "", "skipped", "outside"},
		{"/redfish/v1/x/..", "", "skipped", "outside"},
		{"/redfish/v1/%2e/x", "", "skipped", "outside"},
		{"/redfish/v1/.%2E/x", "", "skipped", "outside"},
		{"/redfish/v1/...", "", "", ""},
		{"/redfish/v1/.hidden", "", "", ""},
		{"/redfish/v1/%2e%2e%2e", "", "", ""},
		{"/redfish/v1/a b", "", "skipped", "outside"},
		{"/redfish/v1/caf\u00e9", "", "skipped", "outside"},
		{"/redfish/v1/del\x7f", "", "skipped", "outside"},
		{"/redfish/v1/A%20B", "", "", ""},
		{"/redfish/v1/a\\b", "", "skipped", "outside"},
		{"/redfish/v1/a%5Cb", "", "skipped", "outside"},
		{"/redfish/v1/a%2fb", "", "skipped", "outside"},
		{"/redfish/v1/a%2Eb", "", "", ""},
		{"/redfish/v1/a%252Fb", "", "", ""},
		{"/redfish/v1/Logs?$filter=a%2Fb%5Cc", "", "", ""},
		{"/redfish/v1/Chassis/1#/a%2Fb", "", "", ""},
		{"/redfish/v1//x", "", "skipped", "outside"},
		{"/redfish//v1", "", "skipped", "outside"},
		{"/redfish/v1/x//", "", "", ""},
		{"/redfish/v1/x?a//b", "", "", ""},
		{"/redfish/v1/" + strings.Repeat("x", 2048-len("/redfish/v1/")), "", "", ""},
		{"/redfish/v1/" + strings.Repeat("x", 2049-len("/redfish/v1/")), "", "skipped", "outside"},
		{"/redfish/v1/x#" + strings.Repeat("x", 2049-len("/redfish/v1/x#")), "", "skipped", "outside"},
		{"/redfish/v1/x?" + strings.Repeat("x", 2049-len("/redfish/v1/x?")), "", "skipped", "outside"},
		{"https://pdu.example/" + strings.Repeat("x", 2049), "", "external", ""},
		{"/redfish/v1/Actions/" + strings.Repeat("x", 2049), "", "skipped", "action"},
		{coll + "/" + strings.Repeat("x", 2049), "", "skipped", "session"},
		{"/redfish/v1/sessionservice/sessions/abc", "", "skipped", "session"},
		{"/redfish/v1/SessionService/%73ESSIONS/abc", "", "skipped", "session"},
		{"/Redfish/V1/SessionService/Sessions/abc?x=1", "", "skipped", "session"},
		{coll + "/abc%2Fsub", "", "skipped", "session"},
		{coll + "//abc", "", "skipped", "outside"},
		{"/redfish/v1/SessionService//Sessions/abc", "", "skipped", "outside"},
		{"/redfish/v1/sessionservice/sessions/abc/x", "", "", ""},
		{"/redfish/v1/sessionservice/sessionsx/abc", "", "", ""},
		{"/redfish/v1/SessionService/%53essions", "", "", ""},
		{"/redfish/v1/Logs?$filter=a b", "", "skipped", "outside"},
		{"/redfish/v1/Logs?$filter=a%20b", "", "", ""},
		{"/redfish/v1/Chassis/1#/a b", "", "", ""},
	} {
		l := redfish.Link{Pointer: "/x", Raw: c.raw, Kind: redfish.Kind(c.keyRule)}
		if action, rule := crawl.Skip(l, coll); action != c.action || rule != c.rule {
			t.Errorf("Skip(%q with key rule %q) = %q, %q; want %q, %q", c.raw, c.keyRule, action, rule, c.action, c.rule)
		}
	}
	if action, rule := crawl.Skip(redfish.Link{Raw: "/"}, "/"); action != "skipped" || rule != "outside" {
		t.Errorf("Skip(/) beside the session collection / = %q, %q; want it outside, no child of it", action, rule)
	}
	l := redfish.Link{Pointer: "/x", Raw: coll + "/1"}
	if action, rule := crawl.Skip(l, "/redfish/v1/AccountService/Logins"); action != "" || rule != "" {
		t.Errorf("Skip(%s) beside another session collection = %q, %q; want it followed", l.Raw, action, rule)
	}
	for _, sessions := range []string{"/redfish/v1/AccountService/Logins", "/redfish/v1/AccountService/Logins/"} {
		for raw, want := range map[string]string{"/redfish/v1/AccountService/Logins/1": "session",
			"/redfish/v1/AccountService/Logins/1/": "session", "/redfish/v1/AccountService/Logins": "",
			"/redfish/v1/AccountService/Logins/1/x": "", "/redfish/v1/ACCOUNTSERVICE/%4Cogins/1": "session"} {
			l.Raw = raw
			if _, rule := crawl.Skip(l, sessions); rule != want {
				t.Errorf("Skip(%s) with the session collection %s gives rule %q, want %q", raw, sessions, rule, want)
			}
		}
	}
}
