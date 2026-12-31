// SPDX-License-Identifier: BSD-3-Clause

package rules_test

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
)

func TestWords(t *testing.T) {
	for name, want := range map[string][]string{
		"SerialNumber": {"serial", "number"}, "ChassisSN": {"chassis", "sn"}, "serial_number": {"serial", "number"},
		"BMCHostName": {"bmc", "host", "name"}, "AssociatedPortGUIDs": {"associated", "port", "guids"},
		"Nic1MAC": {"nic", "1", "mac"}, "IPv4Address": {"ip", "address"}, "x-served-by": {"x", "served", "by"},
		"GUIDsSeen": {"guids", "seen"}, "DHCPv6": {"dhc", "pv", "6"}, "HostIPv6Address": {"host", "ip", "address"}, "": nil,
	} {
		if got := rules.Words(name); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

// A name that no rule names is classed by its last words, and its value stays where it is a setting, a link or a count.
func TestNamesClassTheirValues(t *testing.T) {
	const uuid, mac = "3f2a9c1e-7b4d-4e6f-9a10-2b3c4d5e6f70", "0e:11:22:a3:44:55"
	const none = identity.Class("")
	for _, c := range []struct {
		name, value string // the value as JSON
		want        identity.Class
	}{
		{"BoardSerial", `"RVB1234"`, identity.Serial}, {"ChassisSN", `"RVB1234"`, identity.Serial},
		{"SN", `"RVB1234"`, identity.Serial}, {"SerialNo", `"RVB1234"`, identity.Serial},
		{"serial_number", `"RVB1234"`, identity.Serial}, {"serialno2", `"RVB1234"`, identity.Serial},
		{"SystemAssetTag", `"RVB1234"`, identity.Serial}, {"IscsiInitiatorName", `"iqn.2026-01.rv:n1"`, identity.Serial},
		{"BoardPPIN", `"0x2b3c4d5e6f708192"`, identity.Serial}, {"PortWWNs", `["5000c500a1b2c3d4"]`, identity.Serial},
		{"ServerFQDN", `"n1.rv.example"`, identity.Name}, {"BMCHostName", `"rvbmc1"`, identity.Name},
		{"bmchostname", `"rvbmc1"`, identity.Name}, {"NodeName", `"rvnode1"`, identity.Name},
		{"RackOwner", `"Rv Person"`, identity.Name}, {"SysLocation", `"Rvtown, hall 4"`, identity.Name},
		{"SysContact", `"Rv Person"`, identity.Name}, {"LDAPBindDN", `"cn=rv,dc=example"`, identity.Name},
		{"PeerIPv4Address", `"10.77.3.11"`, identity.IP}, {"PortGUIDsList", `["` + uuid + `"]`, identity.UUID},
		{"LastLoginUser", `"rvjoe"`, identity.Account}, {"LoginName", `"rvjoe"`, identity.Account},
		{"User", `"rvjoe"`, identity.Account}, {"User", `"bob"`, identity.Account}, {"NodeName", `"db1"`, identity.Name},
		{"NodeName", `"` + uuid + `"`, identity.UUID}, {"ChassisSerial", `"` + mac + `"`, identity.MAC},

		{"LoginName", `"10.77.3.11"`, identity.IP}, {"NodeName", `"00000000-0000-0000-0000-000000000000"`, none},
		{"UserLabel", `"Rv label"`, identity.Name}, {"UserLabel", `"` + uuid + `"`, identity.UUID},
		{"AdminPin", `"4711"`, identity.Secret}, {"Pin", `"4711"`, identity.Secret}, {"PeerMac", `"` + mac + `"`, identity.MAC},
		{"License", `"RVKE1-RVKE2-RVKE3-RVKE4-RVKE5"`, identity.Secret},
		{"License", `"RVKE1-RVKE2-RVKE3-RVKE4-RVKE5\u0000"`, identity.Secret},
		{"FeatureLicenses", `["RVK1-RVK2-RVK3-RVK4-RVK5"]`, identity.Secret},
		{"BoardSerial", `12345678`, identity.Serial}, {"AssetLocation", `"Row 4 rack 12"`, identity.Name},
		{"AssetLocation", `"B12"`, identity.Name}, {"AssetLocation", `"node 12"`, identity.Name},
		{"AssetLocation", `"GPU 1"`, none},
		{"AssetLocation", `"Slot #3 of the chassis"`, none}, {"AssetLocation", `"Rear"`, none},

		{"ServiceLabel", `"SXM1"`, none}, {"ServiceLabel", `"sxm 12"`, none}, {"ServiceLabel", `"NIC"`, none},
		{"ServiceLabel", `"PCIe Slot 3"`, none}, {"ServiceLabel", `"DIMM A1"`, none}, {"ServiceLabel", `"sxm_b12"`, none},
		{"ServiceLabel", `"PSU2"`, none}, {"ServiceLabel", `"FAN_4"`, none}, {"ServiceLabel", `"Fan-04"`, none},
		{"ServiceLabel", `"NVMe Drive Bay 0"`, none}, {"ServiceLabel", `"M.2 NVMe Drive Slot 1"`, none},
		{"ServiceLabel", `"SXM123"`, identity.Name}, {"ServiceLabel", `"NIC 471"`, identity.Name},
		{"ServiceLabel", `"SXMA1"`, identity.Name}, {"ServiceLabel", `"SXM A123"`, identity.Name},
		{"ServiceLabel", `"SXM AB1"`, identity.Name}, {"ServiceLabel", `"SXM A"`, identity.Name},
		{"ServiceLabel", `"SXM  1"`, identity.Name}, {"ServiceLabel", `"SXM-"`, identity.Name},
		{"ServiceLabel", `"SXM1 rvlab"`, identity.Name}, {"ServiceLabel", `"rvlab SXM1"`, identity.Name},
		{"ServiceLabel", `"rvSXM1"`, identity.Name}, {"ServiceLabel", `"SXM1\n"`, identity.Name},
		{"ServiceLabel", `"SXM1 PSU2"`, identity.Name},
		{"ServiceLabel", `"SXM1, PSU2"`, none}, {"ServiceLabel", `"SXM1,PSU2,NIC 3, DIMM A1"`, none},
		{"ServiceLabel", `"SXM1, PSU2, NIC 3, DIMM A1, FAN4"`, identity.Name},
		{"ServiceLabel", `"SXM1, rvlab"`, identity.Name}, {"ServiceLabel", `"rvlab, SXM1"`, identity.Name},
		{"ServiceLabel", `"SXM1, PSU471"`, identity.Name}, {"ServiceLabel", `"SXM1,"`, identity.Name},
		{"ServiceLabel", `" SXM1"`, identity.Name},
		{"ServiceLabel", `"SXM1,  PSU2"`, identity.Name}, {"ServiceLabel", `"SXM1; PSU2"`, identity.Name},
		{"AssetLocation", `"SXM1, PSU2"`, identity.Name},
		{"ServiceLabel", `"Rack 7"`, identity.Name}, {"ServiceLabel", `"Rack 7 PSU2"`, identity.Name},
		{"ServiceLabel", `"Node 7"`, identity.Name}, {"ServiceLabel", `"M12 Slot 1"`, identity.Name},
		{"ServiceLabel", `"M12"`, identity.Name},
		{"ServiceLabel", `"P1-DIMMA1"`, none}, {"ServiceLabel", `"CPU0_DIMM_B12"`, none}, {"ServiceLabel", `"DIMMC3"`, none},
		{"ServiceLabel", `"RISER 1 slot 2 (12)"`, none}, {"ServiceLabel", `"Riser 2 Slot 3"`, none},
		{"ServiceLabel", `"P12-DIMMA1"`, identity.Name}, {"ServiceLabel", `"R1-DIMMA1"`, identity.Name},
		{"ServiceLabel", `"P1-DIMMAB1"`, identity.Name}, {"ServiceLabel", `"P1-DIMMA123"`, identity.Name},
		{"ServiceLabel", `"P1-SXM1"`, identity.Name},
		{"ServiceLabel", `"rvlab P1-DIMMA1"`, identity.Name}, {"ServiceLabel", `"P1-DIMMA1-rvlab"`, identity.Name},
		{"ServiceLabel", `"RISER 1 slot 2 (471)"`, identity.Name}, {"ServiceLabel", `"RISER 1 slot 2 (rv)"`, identity.Name},
		{"ServiceLabel", `"RISER 471 slot 2"`, identity.Name}, {"ServiceLabel", `"RISER 1 slot 471"`, identity.Name},
		{"ServiceLabel", `"RISER 1 rack 2"`, identity.Name}, {"ServiceLabel", `"Rvcorp RV7 P1p1 (OSFP1)"`, identity.Name},
		{"ServiceLabel", `"RVB7K2Q9"`, identity.Name}, {"AssetLocation", `"SXM1"`, identity.Name},
		{"UserLabel", `"SXM1"`, identity.Name},

		{"ChassisId", `"RVB1234"`, none}, {"LLDPReceive", `{"ChassisId": "RVB1234"}`, identity.Serial},
		{"SerialConsole", `"RVB1234"`, none}, {"HostPowerState", `"On"`, none}, {"UserEnabled", `"maybe"`, none},
		{"LocationIndicatorActive", `"maybe"`, none}, {"NoiseFloor", `"quiet room"`, none}, {"PowerDomain", `"PD0x"`, none},
		{"Description", `"RVB1234"`, none}, {"SpinPinout", `"4711"`, none}, {"PinName", `"A14_x"`, none},
		{"ConfigPin", `"GPIO7"`, none}, {"NodeOwner", `"Enabled"`, none}, {"NodeOwner", `"true"`, none},
		{"NodeOwner", `"/redfish/v1/Systems/1"`, none}, {"BoardSerial", `12`, none}, {"HostUser", `{"Level": "RVB1234"}`, none},
		{"License", `"Enterprise"`, none}, {"License", `"Rvdata-Center-Basic-Trial-Extra"`, none},
		{"License", `"RVKE-RVKF-RVKG-RVKH-RVKI"`, none}, // no digit
		{"License", `"BSD-3-Clause"`, none}, {"License", `"` + uuid + `"`, none}, {"License", `"2026-01-02"`, none},
		{"License", `12345678`, none}, {"LicenseType", `"RVKE1-RVKE2-RVKE3-RVKE4-RVKE5"`, none},
		{"@Vendor.BoardSerial", `"RVB1234"`, none}, {"NodeOwner", `"2026-01-02T03:04:05Z"`, none},
	} {
		var got []identity.Class
		if _, err := loaded(t, false).Walk([]byte(`{"`+c.name+`": `+c.value+`}`), func(h rules.Hit) {
			if h.Kind == rules.Identify {
				got = append(got, h.Original.Class)
			}
		}); err != nil {
			t.Fatal(err)
		}
		if c.want == none && len(got) > 0 || c.want != none && !slices.Equal(got, []identity.Class{c.want}) {
			t.Errorf("%s: %s is classed %q, want %q", c.name, c.value, got, c.want)
		}
	}
}
