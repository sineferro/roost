// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
)

// A member that a keep rule names holds a product's text, and some controllers write a card's GUID or address there as a version.
// That is replaced as elsewhere, and what a version, a part or a digest is written as stays.
func TestUnitsUnderKeptMembers(t *testing.T) {
	t.Parallel()
	const (
		item   = "/redfish/v1/UpdateService/FirmwareInventory/Nic1_NODE"
		groups = "0200:5e03:0000:2002"
		pairs  = "02:00:5e:03:00:00:20:02"
		mac    = "02:00:5e:00:20:02"
	)
	body := func(member, v string) string {
		return `{"@odata.type": "#SoftwareInventory.v1_4_0.SoftwareInventory", "` + member + `": "` + v + `"}`
	}
	for name, c := range map[string]struct {
		member, v string
		goes      bool
	}{
		"a GUID in groups as a version":      {"Version", groups, true},
		"that starts as a PCI vendor does":   {"Version", "1000:5e03:0000:2002", true},
		"by the other way from an address":   {"Version", "1000:5eff:fe00:2002", true},
		"in groups after a label's colon":    {"Version", "GUID:" + groups, true},
		"in pairs":                           {"Version", pairs, true},
		"a MAC address as a version":         {"LowestSupportedVersion", mac, true},
		"in a longer version":                {"FirmwareVersion", "22.1 (" + mac + ")", true},
		"in a menu's path":                   {"MenuPath", "./Nic " + mac, true},
		"in a path from the root":            {"MenuPath", "/Nic/" + mac, true},
		"a GUID in pairs as a model":         {"Model", pairs, true},
		"a version written as an address":    {"Version", "10.4.2.17", false},
		"a commit of twelve digits":          {"Version", "02005e0020ab", false},
		"a digest as a version":              {"Version", pairs + ":aa:bb", false},
		"groups by dashes":                   {"Version", "0200-5e03-0000-2002", false},
		"a PCI device's IDs as software's":   {"SoftwareId", "1234:5678:9abc:0001", false},
		"a common vendor's, as a version":    {"Version", "8086:5678:8086:0001", false},
		"a thumbprint cut to an address's":   {"Thumbprint", mac, false},
		"a digest cut to a GUID's length":    {"Digest", pairs, false},
		"no address, as every digit is zero": {"Version", "00:00:00:00:00:00", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := small(t, nil, jsonAt(item, body(c.member, c.v)))
			if r := runVerify(t, "--in", in); r.code != 0 != c.goes {
				t.Errorf("verify of the original exits %d; want a finding: %v", r.code, c.goes)
			}
			out, r := sanitized(t, in, testKey)
			if got := stringAt(t, bodyFor0(t, out, item), "/"+c.member); r.code != 0 || got != c.v != c.goes {
				t.Errorf("sanitize exits %d and writes %q; want it replaced: %v", r.code, got, c.goes)
			}
			if r := runVerify(t, "--in", out); r.code != 0 {
				t.Errorf("verify of the output exits %d (%s); want 0", r.code, r.stderr)
			}
			if !c.goes {
				return
			}
			r, traced, tr := handled(t, []handLine{get(item, 200, jsonType, body(c.member, c.v))})
			if got := stringAt(t, jsonOf(t, sideOf(t, traced, tr.Lines[0].RespBody)), "/"+c.member); r.code != 0 || got == c.v {
				t.Errorf("of a trace, sanitize exits %d and writes %q; want it replaced", r.code, got)
			}
		})
	}

	// Without colons nothing but the card's own member tells that the text is a GUID, and in a text nothing at all.
	for name, c := range map[string]struct{ version, own string }{
		"in the spelling of the card's own GUID": {groups, groups},
		"with colons, and that in a row":         {groups, "02005E0300002002"},
		"by dashes, and that in pairs":           {"0200-5e03-0000-2002", pairs},
		"in a row, and that in groups":           {"02005e0300002002", groups},
	} {
		t.Run("one number "+name, func(t *testing.T) {
			t.Parallel()
			const card, text = "/redfish/v1/Chassis/1/NetworkAdapters/Nic1", "0x02005e0300002002"
			in := small(t, nil, jsonAt(item, body("Version", c.version)),
				jsonAt(card, `{"NodeGUID": "`+c.own+`", "Description": "port `+text+` up"}`))
			out, r := sanitized(t, in, testKey)
			shown := decoded(t, bodyFor(t, out, card))
			own := identity.Digits(stringAt(t, shown, "/NodeGUID"))
			version, described := stringAt(t, bodyFor0(t, out, item), "/Version"), stringAt(t, shown, "/Description")
			if r.code != 0 || own == identity.Digits(groups) || version != identity.WriteAs(c.version, own) ||
				described != "port 0x"+own+" up" {
				t.Errorf("exit %d, version %q, text %q, card's %s; want one number", r.code, version, described, own)
			}
			if v := runVerify(t, "--in", out); v.code != 0 {
				t.Errorf("verify exits %d (%s); want 0", v.code, v.stderr)
			}
		})
	}

	t.Run("an original put back among the pseudonyms is found", func(t *testing.T) {
		t.Parallel()
		original := body("Version", groups)
		out, _ := sanitized(t, small(t, nil, jsonWith(item, original, "Content-Length", strconv.Itoa(len(original)))), testKey)
		written := stringAt(t, bodyFor0(t, out, item), "/Version")
		editBody(t, out, lineOf(t, openCapture(t, out), item), func(b []byte) []byte {
			return []byte(replaceOnce(t, string(b), written, groups))
		})
		if v := runVerify(t, "--in", out); v.code != 1 || strings.Count(v.stderr, "finding in") != 1 {
			t.Errorf("verify exits %d (%s); want 1 and one finding", v.code, v.stderr)
		}
	})
}
