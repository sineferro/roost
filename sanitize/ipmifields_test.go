// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"os"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
)

func TestIPMIField(t *testing.T) {
	for line, want := range map[string][3]string{
		" Chassis Serial        : SN1":           {"Chassis Serial", "SN1", "ok"},
		"Board Serial:ZZ00Z0Z00000":              {"Board Serial", "ZZ00Z0Z00000", "ok"},
		"Auth Type Enable : Callback : MD5":      {"Auth Type Enable", "Callback : MD5", "ok"},
		"                        :     X=Unused": {"", "", ""},
		"no colon here":                          {"", "", ""},
		"Note public <redacted:11> here":         {"", "", ""},
		"Set <redacted:4>: x <redacted:2>":       {"Set <redacted:4>", "x <redacted:2>", "ok"},
		"Odd <redacted:x> : y":                   {"Odd <redacted", "x> : y", "ok"},
	} {
		name, value, ok := ipmiField(line)
		if name != want[0] || value != want[1] || ok != (want[2] == "ok") {
			t.Errorf("ipmiField(%q) = %q, %q, %v; want %q", line, name, value, ok, want)
		}
	}
}

func TestIPMIClass(t *testing.T) {
	for name, want := range map[string]struct {
		class identity.Class
		known bool
	}{
		"SNMP Community String": {identity.Secret, true}, "Chassis Extra": {identity.Serial, true},
		"Product Extra": {identity.Serial, true}, "Board Serial": {identity.Serial, true},
		"Product Asset Tag": {identity.Serial, true}, "MAC Address": {identity.MAC, true},
		"Default Gateway MAC": {identity.MAC, true}, "IP Address": {identity.IP, true},
		"Backup Gateway IP": {identity.IP, true}, "System GUID": {identity.UUID, true},
		"Subnet Mask": {"", true}, "Product Name": {"", true}, "IPv6 Static Address 0": {"", false},
		"Board Custom Data": {"", false}, "": {"", false},
	} {
		if class, known := ipmiClass(name); class != want.class || known != want.known {
			t.Errorf("ipmiClass(%q) = %q, %v; want %q, %v", name, class, known, want.class, want.known)
		}
	}
}

// The file is a whole lan print as ipmitool writes it, each field at its width.
func TestIPMIFieldsOfLANPrint(t *testing.T) {
	text, err := os.ReadFile("e2e/testdata/lan-print")
	if err != nil {
		t.Fatal(err)
	}
	fields := 0
	for line := range strings.Lines(string(text)) {
		name, _, ok := ipmiField(line)
		if !ok {
			continue
		}
		fields++
		if _, known := ipmiClass(name); !known {
			t.Errorf("the field %q is not known", name)
		}
	}
	if fields != 23 {
		t.Errorf("the dump has %d fields, want 23", fields)
	}
}

func FuzzIPMIField(f *testing.F) {
	for _, s := range []string{" Chassis Serial : SN1", "Board Serial:X", "  : X=Unused", "no colon", ":", " a :: b "} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		name, value, ok := ipmiField(line)
		if !ok {
			if name != "" || value != "" {
				t.Fatalf("ipmiField(%q) is no field but gave %q, %q", line, name, value)
			}
			return
		}
		if name == "" || strings.Contains(name, ":") || name != strings.TrimSpace(name) || value != strings.TrimSpace(value) {
			t.Fatalf("ipmiField(%q) = %q, %q", line, name, value)
		}
		ipmiClass(name)
	})
}
