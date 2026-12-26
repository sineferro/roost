// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize/quantity"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/testing/testkit"
)

// A serial number that one body pads with blanks to a width, and another does not, has the pseudonym that it has without them.
// The blanks stay, a number in a text is replaced too, and the places are of one part in the sanitized capture still.
func TestPaddedSerials(t *testing.T) {
	t.Parallel()
	const chassis, drive = "/redfish/v1/Chassis/1", "/redfish/v1/Chassis/1/Drives/1"
	drawn := func(v string) string {
		p, err := identity.Pseudonyms(testKey, []identity.Original{{Class: identity.Serial, Value: v}}, identity.Options{})
		testkit.Must(t, err)
		return p[0]
	}
	for name, c := range map[string]struct{ number, want, text string }{
		"a serial number":                {"QX88RT0456", drawn("QX88RT0456"), drawn("QX88RT0456")},
		"a word that a member's name is": {"Processor", drawn("Processor"), "Processor"},
		"a GUID in groups":               {"0200:5e03:00a1:b2c3", drawn("0200:5e03:00a1:b2c3"), drawn("0200:5e03:00a1:b2c3")},
		"a placeholder":                  {"None", "None", "None"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := small(t, nil,
				jsonAt(sys, `{"@odata.type": "#ComputerSystem.v1_20_0.ComputerSystem", "SerialNumber": "`+c.number+`      "}`),
				jsonAt(chassis, `{"@odata.type": "#Chassis.v1_20_0.Chassis", "SerialNumber": "  `+c.number+` ", "Description": "`+
					c.number+` is up"}`),
				jsonAt(drive, `{"@odata.type": "#Drive.v1_15_0.Drive", "SerialNumber": "`+c.number+`"}`))
			out, r := sanitized(t, in, testKey)
			if v := runVerify(t, "--in", out); r.code != 0 || v.code != 0 || v.stderr != "" {
				t.Fatalf("sanitize exited %d (%s), verify %d (%s); want both clean", r.code, r.stderr, v.code, v.stderr)
			}
			var rs []quantity.Resource
			for at, want := range map[string]string{sys: c.want + "      ", chassis: "  " + c.want + " ", drive: c.want} {
				body := bodyFor(t, out, at)
				if got := stringAt(t, decoded(t, body), "/SerialNumber"); got != want {
					t.Errorf("at %s it became %q, want %q", at, got, want)
				}
				rs = append(rs, quantity.Resource{Path: at, Body: body, Controller: "bmc"})
			}
			if got := stringAt(t, decoded(t, bodyFor(t, out, chassis)), "/Description"); got != c.text+" is up" {
				t.Errorf("in a text it became %q, want %q", got, c.text+" is up")
			}
			joined := slices.ContainsFunc(quantity.Aliases(rs, profile.Aliases{}).Quantities, func(q quantity.Quantity) bool {
				return q.Places[0].Rule == quantity.IdentityRule && len(q.Places) == 3
			})
			if want := strings.ContainsAny(c.want, "0123456789"); joined != want {
				t.Errorf("the three places are of one part: %v, want %v", joined, want)
			}
		})
	}
}

// A part number that a rule keeps stays, padded or not, where only the words of another member's name take the same text for a
// unit's. That member's is replaced, and keeps its blanks.
func TestPaddedPartNumberKept(t *testing.T) {
	t.Parallel()
	const part = "QX88-RT0456"
	for name, c := range map[string][3]string{"both padded": {"   ", "   ", "BoardSerial"},
		"the part number alone": {"   ", "", "BoardSerial"}, "the other alone": {"", "   ", "BoardSerial"},
		"a name": {"   ", "   ", "RackName"}} {
		out, r := sanitized(t, small(t, nil, jsonAt(sys, `{"PartNumber": "`+part+c[0]+`", "Oem": {"Rv": {"`+c[2]+`": "`+
			part+c[1]+`"}}}`)), testKey)
		body := decoded(t, bodyFor(t, out, sys))
		if got := stringAt(t, body, "/PartNumber"); r.code != 0 || got != part+c[0] {
			t.Errorf("%s: exit %d (%s), and the part number became %q", name, r.code, r.stderr, got)
		}
		if got := stringAt(t, body, "/Oem/Rv/"+c[2]); strings.HasPrefix(got, part) ||
			c[2] == "BoardSerial" && (len(got) != len(part+c[1]) || !strings.HasSuffix(got, c[1])) {
			t.Errorf("%s: the other member became %q", name, got)
		}
	}
}

// A map from before keeps the pseudonym that it gave a padded number, for that spelling alone.
func TestPaddedSerialOfAMap(t *testing.T) {
	t.Parallel()
	const padded = "QX88RT0456      "
	in := small(t, nil, jsonAt(sys, `{"SerialNumber": "`+padded+`", "Description": "QX88RT0456 is up"}`))
	mapped := filepath.Join(t.TempDir(), "map")
	first, _ := sanitized(t, in, testKey, "--emit-map", mapped)
	old, err := identity.Pseudonyms(testKey, []identity.Original{{Class: identity.Serial, Value: padded}}, identity.Options{})
	testkit.Must(t, err)
	line, err := json.Marshal(map[string]string{"class": "serial", "original": padded, "pseudonym": old[0]})
	testkit.Must(t, err)
	file := filepath.Join(mapped, "identity-map.jsonl")
	head, _, _ := strings.Cut(string(readFile(t, file)), "\n")
	writtenFile(t, file, []byte(head+"\n"+string(line)+"\n"))
	out, r := sanitized(t, in, testKey, "--map-in", mapped)
	if r.code != 0 {
		t.Fatalf("exit %d (%s), want 0", r.code, r.stderr)
	}
	body, now := decoded(t, bodyFor(t, out, sys)), decoded(t, bodyFor(t, first, sys))
	if got := stringAt(t, body, "/SerialNumber"); got != old[0] || got == stringAt(t, now, "/SerialNumber") {
		t.Errorf("the padded number became %q, want %q, as in the map", got, old[0])
	}
	if got, want := stringAt(t, body, "/Description"), stringAt(t, now, "/Description"); got != want {
		t.Errorf("the number in a text became %q, want %q, as without a map", got, want)
	}
}
