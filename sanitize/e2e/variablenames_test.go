// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"slices"
	"testing"
)

// The names of the variables of a capture are the same under every key, also where a resource's Id is itself replaced, and a map
// of accounts that have words for an Id is read again.
func TestVariableNames(t *testing.T) {
	t.Parallel()
	const drives, accounts = "/redfish/v1/Systems/1/Storage/1/Drives/", "/redfish/v1/AccountService/Accounts/"
	in := small(t, nil,
		jsonAt(drives+"RVDRV21799", `{"Id": "RVDRV21799", "SerialNumber": "RVDRV21799", "Identifiers":`+
			` [{"DurableName": "RVNAA500A0751"}]}`),
		jsonAt(drives+"RVDRV21642", `{"Id": "RVDRV21642", "SerialNumber": "RVDRV21642"}`),
		jsonAt(accounts+"service", `{"Id": "service", "UserName": "rvperson"}`))
	want := []string{"account.service.user", "drive1.durable-name", "drive1.serial", "drive2.serial"}
	for _, key := range [][]byte{testKey, otherKey} {
		out, r := sanitized(t, in, key)
		if r.code != 0 {
			t.Fatalf("exit %d (%s)", r.code, r.stderr)
		}
		var names []string
		for _, v := range variablesIn(t, out) {
			if v.Kind == "serial" || v.Kind == "user" {
				names = append(names, v.Name)
			}
		}
		if slices.Sort(names); !slices.Equal(names, want) {
			t.Errorf("the variables are %q, want %q", names, want)
		}
		if v := runVerify(t, "--in", out); v.code != 0 {
			t.Errorf("verify exits %d (%s)", v.code, v.stderr)
		}
	}
}
