// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"slices"
	"strings"
	"testing"
)

// What a registry says that an attribute is set to is read as the attribute's value in the Bios resource is, whichever of its
// name and its value comes first, in a capture and in a trace.
func TestRegistryValuesAreRead(t *testing.T) {
	t.Parallel()
	bodies := func(values map[string]string) (registry, bios reply) {
		var held, given []string
		for name, v := range values {
			held = append(held, `"`+name+`":"`+v+`"`)
			given = append(given, `{"CurrentValue":"`+v+`","AttributeName":"`+name+`","Type":"String","DisplayName":"Rv text"}`,
				`{"AttributeName":"`+name+`","Type":"Enumeration","DefaultValue":"`+v+`","Value":[{"ValueName":"RvListed1"}]}`)
		}
		return okJSON(rvRegistryURL, `{"@odata.type":"#AttributeRegistry.v1_3_8.AttributeRegistry","Id":"RvBios.v1_0_0",`+
				`"RegistryEntries":{"Attributes":[`+strings.Join(given, ",")+`]}}`),
			rvResource(rvBiosURL, "Bios", `"AttributeRegistry":"RvBios.v1_0_0","Attributes":{`+strings.Join(held, ",")+`}`)
	}
	replaced := map[string]string{"BoardSerial": "RVB7K2Q9M4", "BmcHostname": "rvhost19", "RackLocation": "Rvtown hall 4",
		"SetupNote": "at 10.77.3.11"}
	all := map[string]string{"BootNote": "ask Rvperson", "Quiet": "RvListed1"}
	for name, v := range replaced {
		all[name] = v
	}
	registry, bios := bodies(all)
	check := func(t *testing.T, reg, set any, kept []keptEntry) {
		t.Helper()
		entries, _ := valueAt(reg, "/RegistryEntries/Attributes")
		for _, e := range entries.([]any) {
			name := stringAt(t, e, "/AttributeName")
			want := stringAt(t, set, "/Attributes/"+name)
			for _, member := range []string{"CurrentValue", "DefaultValue"} {
				if v, ok := valueAt(e, "/"+member); ok && v != want {
					t.Errorf("%s of %s reads %q, and %q in the Bios", member, name, v, want)
				}
			}
			if (want == all[name]) == (replaced[name] != "") {
				t.Errorf("%s became %q", name, want)
			}
		}
		for text, want := range map[string]bool{"ask Rvperson": true, "RvListed1": false} {
			if got := slices.ContainsFunc(kept, func(k keptEntry) bool {
				return k.Text == text && k.Field == "BootNote"
			}); got != want {
				t.Errorf("%q is told %t, want %t", text, got, want)
			}
		}
	}
	t.Run("a capture's", func(t *testing.T) {
		out, r := sanitized(t, handmade(t, []reply{registry, bios}), testKey)
		if v := runCommand(t, "verify", "--in", out); r.code != 0 || v.code != 0 {
			t.Fatalf("exits %d and %d: %s%s", r.code, v.code, r.stderr, v.stderr)
		}
		check(t, decoded(t, bodyFor(t, out, rvRegistryURL)), decoded(t, bodyFor(t, out, rvBiosURL)), reportOf(t, out).Kept)
	})
	t.Run("a trace's, with no Bios beside it", func(t *testing.T) {
		r, out, _ := handled(t, []handLine{get(rvRegistryURL, 200, jsonType, registry.body)})
		if r.code != 0 {
			t.Fatalf("exit %d: %s", r.code, r.stderr)
		}
		for _, v := range replaced {
			nowhere(t, out, []string{v})
		}
		if kept := reportAt(t, out).Kept; !slices.ContainsFunc(kept, func(k keptEntry) bool { return k.Text == "ask Rvperson" }) {
			t.Errorf("the report's kept %+v lacks the note", kept)
		}
	})
	t.Run("a password by its name alone is a finding wherever it stands", func(t *testing.T) {
		registry, bios := bodies(map[string]string{"AdminPwd": "rvPlanted31Qz"})
		out, r := sanitized(t, handmade(t, []reply{registry, bios}), testKey)
		want := []string{"/Attributes/<match>", "/RegistryEntries/Attributes/0/CurrentValue",
			"/RegistryEntries/Attributes/1/DefaultValue"}
		if at := credentialsAt(reportOf(t, out)); r.code != 1 || !slices.Equal(at, want) {
			t.Errorf("exit %d, credential findings at %q, want %q", r.code, at, want)
		}
	})
}
