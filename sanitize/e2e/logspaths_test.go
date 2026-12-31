// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// What a log line or a path holds shows by its form alone only where it is a MAC address or the like. A name, a serial number
// or a short token looks like any other word there. So it is replaced where a property gives it, and is told in kept where none
// does.
func TestLogsAndPaths(t *testing.T) {
	t.Parallel()
	const log = "/redfish/v1/Managers/1/LogServices/Log1/Entries"
	account := jsonAt("/redfish/v1/AccountService/Accounts/1", `{"UserName": "rvplantuser", "Password": "rv-Other.Pass8"}`)
	machine := jsonAt(sys, `{"SerialNumber": "RVB2K9Q7741", "HostName": "rvhost07"}`)
	entry := func(member, text string) served {
		return jsonAt(log, fmt.Sprintf(`{"Members": [{"Id": "1", %q: %s}]}`, member, strconv.Quote(text)))
	}
	for name, c := range map[string]struct {
		member, text, part string
		replaced           bool
	}{
		"a known name at /home/":        {"Message", "open /home/rvplantuser/.ssh/config: denied", "rvplantuser", true},
		"another":                       {"Message", "open /home/rvstranger/.ssh/config: denied", "rvstranger", false},
		"a known host at /exports/":     {"Message", "mount /exports/rvhost07/boot.iso", "rvhost07", true},
		"another host":                  {"Message", "mount /exports/rvstrange08/boot.iso", "rvstrange08", false},
		"a known serial number":         {"Message", "GET /redfish/v1/Chassis/RVB2K9Q7741/Power 200", "RVB2K9Q7741", true},
		"another serial number":         {"Message", "GET /redfish/v1/Chassis/RVB8X3T5510/Power 200", "RVB8X3T5510", false},
		"a short token in a path":       {"Message", "GET /api/v2/session/k7Qx2mP9 200", "k7Qx2mP9", false},
		"an unconfirmed password":       {"Message", "root:rv-Planted.Pass7 rejected", "rv-Planted.Pass7", false},
		"a word that may be a password": {"Message", "Admin login successful", "Admin login successful", false},
		"a card's address":              {"UefiDevicePath", "PciRoot(0x0)/MAC(111111111111,0x1)", "111111111111", true},
		"an address of no device":       {"UefiDevicePath", "PciRoot(0x0)/MAC(000000000000,0x1)", "000000000000", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, r := sanitized(t, small(t, nil, account, machine, entry(c.member, c.text)), testKey, "--keep-logs")
			got, report := stringAt(t, decoded(t, bodyFor(t, out, log)), "/Members/0/"+c.member), reportOf(t, out)
			if strings.Contains(got, c.part) == c.replaced || r.code != 0 {
				t.Errorf("exit %d, %q became %q, want %q replaced: %v", r.code, c.text, got, c.part, c.replaced)
			}
			if !c.replaced && !slices.ContainsFunc(report.Kept, func(k keptEntry) bool { return k.Text == got }) {
				t.Errorf("%q stays and is not told: %+v", got, report.Kept)
			}
		})
	}
	t.Run("a long token in the path of an API is a finding", func(t *testing.T) {
		t.Parallel()
		in := small(t, nil, entry("Message", "GET /api/v2/session/Zk93bTlQeDdRMmFzRGZHaEprTDEyMzQ1Njc4OTBxd2Vy 200"))
		out, r := sanitized(t, in, testKey, "--keep-logs")
		if f := reportOf(t, out).Findings; r.code != 1 || len(f) != 1 ||
			f[0].Matcher != "base64" || f[0].Pointer != "/Members/0/Message" {
			t.Errorf("exit %d with the findings %+v", r.code, f)
		}
	})
}
