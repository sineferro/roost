// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"regexp"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
)

// What stands in a text that is kept, and what the text becomes. A # is a digit of a pseudonym's, and nil is no change. Check
// finds what is changed, and nothing in what it became.
var looseCases = []struct{ in, want string }{
	{"1.10 SN:EX00CS000000", "1.10 SN:serial-######-######"},
	{"Example S/N ABC", "Example S/N <redacted:3>"},
	{"Example ASN: EXA00", "Example ASN: <redacted:5>"},
	{"Example SNEX00000000", "Example SNserial-######-######"},
	{"Example SN-EX000", "Example SN-<redacted:5>"},
	{"Example serial-ABC00", "Example serial-<redacted:5>"},
	{"Serial No. ACME-X", "Serial No. <redacted:6>"},
	{"serial = lone", "serial = <redacted:4>"},
	{"Serial # 'lone'", "Serial # '<redacted:4>'"},
	{"Serial Number lone, new", "Serial Number <redacted:4>, new"},
	{"SVCTAG 0ABC0D0", "SVCTAG serial-######-######"},
	{"Service Tag: lone", "Service Tag: <redacted:4>"},
	{"ASSET TAG lone", "ASSET TAG <redacted:4>"},
	{"Asset ACME-0 bay", "Asset serial-######-###### bay"},
	{"asset no. 000412", "asset no. serial-######-######"},
	{"Host acme0", "Host <redacted:5>"},
	{"hostname=acme", "hostname=<redacted:4>"},
	{"built for user jdoe", "built for user <redacted:4>"},
	{"Owner: Lone Doe, lab", "Owner: <redacted:8>, lab"},
	{"see https://bmc.example/x?y now", "see <redacted:23> now"},
	{"mail jdoe@localnet now", "mail <redacted:13> now"},
	{"at node1.example.com:443/x now", "at <redacted:23> now"},
	{"at rack.lan", "at <redacted:8>"},
	{"SN one.lan/x", "SN <redacted:9>"},
	{"SN lone lone", "SN <redacted:4> lone"},
	{"S/N A SN B", "S/N <redacted:1> SN <redacted:1>"},
	{"SN 4488-1207-3391", "SN serial-######-######"},
	{"SN: EX0A0B0, EX0A0B1 and EX0A0B2, R750", "SN: serial-######-######, serial-######-######" +
		" and serial-######-######, R750"},
	{"SN0EX0A00", "SNserial-######-######"},
	{"SVCTAGEX0ABCD", "SVCTAGserial-######-######"},
	{"ServiceTagEX0ABCD", "ServiceTagserial-######-######"},
	{"ASSET0000412", "ASSETserial-######-######"}, {"ASSET4ab01c2", "ASSETserial-######-######"},
	{"Serial number is: EX0A0B0", "Serial number is: serial-######-######"},
	{"SN is EX0A0B0", "SN is serial-######-######"},
	{"SN no EX0A0B0", "SN no serial-######-######"},
	{"ChassisSN EX0A0B0", "ChassisSN serial-######-######"},
	{"SystemSerialNumber: lone", "SystemSerialNumber: <redacted:4>"},
	{"Tag: 0000412", "Tag: serial-######-######"},
	{"pw: hunter", "pw: <redacted:6>"},
	{"password=lone!0", "password=<redacted:6>"},
	{"LAN SN 00:00:5e:a1:b2:c3", "LAN SN 00:00:5e:5a:##:##"},
	{"Serial 6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0", "Serial 5a5a5a5a-####-####-####-############"},
	// These are none.
	{"SN: N/A, EX750", ""}, {"SN7400XL", ""}, {"SN640 SN: N/A", ""}, {"Serial8250 UART", ""}, {"assets2023", ""},
	{"Tag: 100", ""},
	{"tag EX0A0B0", ""}, {"Serial is enabled", ""}, {"Password: disabled", ""}, {"pwm 5000", ""}, {"SERIAL A", ""},
	{"Host or Secondary Interface", ""}, {"Serial adaptor", ""}, {"5AXYZ.ABCD-K01", ""},
	{"Example host [0abc:0def] (rev 01)", ""}, {"Example Serial [0700]", ""}, {"Example SN560/SN740/SN770", ""},
	{"Amazon.com, Inc.", ""}, {"CXL.io CXL.mem", ""},
	{"Host bridge", ""}, {"USB Host Controller", ""}, {"Serial Attached SCSI controller", ""}, {"Serial bus controller", ""},
	{"Host-Bridge/DRAM", ""}, {"Serial-ATA 3", ""}, {"PSN (Processor serial number present and enabled)", ""},
	{"Serial 1", ""}, {"S/N: N/A", ""}, {"S/N", ""}, {"SN750", ""}, {"Host Interface Type", ""}, {"1.10.3 1.2.rc", ""},
	{"ex7.ko.xz ex7.ko", ""}, {"Example Inc. Corp.", ""}, {"mkfs.fat", ""}, {"Access.bus (USB)", ""}, {"cpu@0", ""},
	{"xxsn lone", ""}, {"SN <redacted:7>", ""}, {"S/N serial-0a1b2c-3d4e5f", ""}, {"host-0a1b2c3d.dom-0a1b2c3d.invalid", ""},
}

func TestLoose(t *testing.T) {
	for _, c := range looseCases {
		t.Run(c.in, func(t *testing.T) {
			want := c.want
			if want == "" {
				want = c.in
			}
			for tool, line := range map[Tool][2]string{DMIDecode: {"System Information\n\tVersion: ", "\n"},
				LSPCI: {"00:01.0 B\n\tDeviceName: ", "\n"}, LSHW: {`{"id":"computer","product":"`, `"}`}} {
				in := line[0] + c.in + line[1]
				out := string(sanitized(t, map[Tool][]byte{tool: []byte(in)})[tool].Data)
				form := regexp.QuoteMeta(line[0]) + strings.ReplaceAll(regexp.QuoteMeta(want), "#", "[0-9a-f]")
				if strings.Contains(c.in, "#") {
					form = regexp.QuoteMeta(line[0] + want)
				}
				if !regexp.MustCompile("^" + form).MatchString(out) {
					t.Errorf("%s: %q, want %q", tool, out, want)
				}
				if found, err := Check(tool, []byte(out), listed); err != nil || len(found) > 0 {
					t.Errorf("%s: Check of the output %q: %+v, %v", tool, out, found, err)
				}
				if found, err := Check(tool, []byte(in), listed); err != nil || (len(found) > 0) != (c.want != "") {
					t.Errorf("%s: Check of the input: %+v, %v", tool, found, err)
				}
			}
		})
	}
}

// A short name of a host, and a serial number of letters alone, are taken out as words of their own, and not where they are words
// that the tools print of any machine.
func TestShortNames(t *testing.T) {
	for _, c := range []struct{ host, tag, in, want string }{
		{"n7", "lonely", "N7 n7-x n77 LONELY xlonely", "H H-x n77 S xlonely"},
		{"n07", "None", "x-n07 None", "x-H None"},
		{"a1", "Disk", "rev a1 disk", "rev a1 disk"},
		{"cpu", "acme-lab", "cpu ACME-LAB", "cpu S"},
		{"77", "Rack Mount", "77 Rack Mount", "77 Rack Mount"},
	} {
		out := string(sanitized(t, map[Tool][]byte{LSHW: []byte(`{"id":"` + c.host + `","children":[{"id":"disk"}]}`),
			DMIDecode: []byte("Chassis Information\n\tAsset Tag: " + c.tag + "\n\tFamily: " + c.in + "\n")})[DMIDecode].Data)
		_, got, _ := strings.Cut(strings.TrimSpace(out), "Family: ")
		got = regexp.MustCompile(`host-[0-9a-f]{8}`).ReplaceAllString(got, "H")
		if got = regexp.MustCompile(`serial-[0-9a-f-]{13}`).ReplaceAllString(got, "S"); got != c.want {
			t.Errorf("%s and %s: %q, want %q", c.host, c.tag, got, c.want)
		}
	}
}

// One serial number written in two cases, or with 0x before it, has one pseudonym, and one such pair is no clash.
func TestOneSerial(t *testing.T) {
	out := string(sanitized(t, map[Tool][]byte{DMIDecode: []byte("System Information\n\tSerial Number: AB12\n" +
		"\tAsset Tag: ab12\n\tService Tag: 0xAb12\n")})[DMIDecode].Data)
	all := regexp.MustCompile(`serial-[0-9a-f]{6}-[0-9a-f]{6}`).FindAllString(out, -1)
	if len(all) != 3 || all[0] != all[1] || all[0] != all[2] {
		t.Errorf("%q", out)
	}
	list := []identity.Original{{Class: identity.Serial, Value: "AB12"}, {Class: identity.Serial, Value: "0xab12"}}
	drawn := make([]string, 2)
	if Mark(testKey, list, drawn); drawn[0] != drawn[1] {
		t.Errorf("Mark: %q", drawn)
	}
}

// The names of InfiniBand devices that a driver gives stay, and any other is a site's.
func TestFabricNames(t *testing.T) {
	const dir = "/sys/devices/infiniband/"
	for _, name := range []string{"mlx5_0", "mlx5_bond_0", "irdma1", "bnxt_re0", "hfi1_1", "rxe0", "ibp1s0f0", "acme_1",
		"acme5_0"} {
		in := []byte(dir + name + "\n")
		out := sanitized(t, map[Tool][]byte{SysDevices: in})[SysDevices].Data
		kept := !strings.HasPrefix(name, "acme")
		if (string(out) == string(in)) != kept {
			t.Errorf("%s became %q", name, out)
		}
		if found, err := Check(SysDevices, in, listed); err != nil || (len(found) == 0) != kept {
			t.Errorf("Check of %s: %+v, %v", name, found, err)
		}
		if found, err := Check(SysDevices, out, listed); err != nil || len(found) > 0 {
			t.Errorf("Check of %q: %+v, %v", out, found, err)
		}
	}
}

// A serial number that a label inside a text gives is taken out of the other texts too.
func TestLooseIsSwept(t *testing.T) {
	out := string(sanitized(t, map[Tool][]byte{
		DMIDecode: []byte("System Information\n\tVersion: SN: EX000077\n\tFamily: board EX000077\n")})[DMIDecode].Data)
	if strings.Contains(out, "EX000077") {
		t.Errorf("%q", out)
	}
}

// Fields that a site fills in as it likes, in the structures and nodes where it does.
func TestPlaces(t *testing.T) {
	for _, c := range []struct {
		name     string
		tool     Tool
		in, want string
	}{
		{"where a board is", DMIDecode, "Base Board Information\n\tLocation In Chassis: row lone",
			"Base Board Information\n\tLocation In Chassis: <redacted:8>"},
		{"where a power supply is", DMIDecode, "System Power Supply\n\tLocation: row lone",
			"System Power Supply\n\tLocation: <redacted:8>"},
		{"where a probe is, which is one of a list", DMIDecode, "Voltage Probe\n\tLocation: Processor",
			"Voltage Probe\n\tLocation: Processor"},
		{"where a board, a power supply and a battery are, for lshw", LSHW,
			`{"id":"computer","children":[{"id":"core","slot":"row lone"},{"id":"cpu","slot":"C1"},` +
				`{"id":"power:1","slot":"row lone"},{"id":"battery","slot":"row lone"}]}`,
			`{"id":"computer","children":[{"id":"core","slot":"<redacted:8>"},{"id":"cpu","slot":"C1"},` +
				`{"id":"power:1","slot":"<redacted:8>"},{"id":"battery","slot":"<redacted:8>"}]}`},
		{"an address after a label", LSPCI, "00:01.0 B\n\tDeviceName: host 10.20.30.41",
			"00:01.0 B\n\tDeviceName: host 192.0.2.###"},
		{"a slot", LSPCI, "00:01.0 B\n\tPhysical Slot: PCIe Slot 7-1", "00:01.0 B\n\tPhysical Slot: PCIe Slot 7-1"},
		{"a slot that a site named", LSPCI, "00:01.0 B\n\tPhysical Slot: 7 lone-b", "00:01.0 B\n\tPhysical Slot: 7 <redacted:6>"},
		{"a slot with a long number", LSPCI, "00:01.0 B\n\tPhysical Slot: 0000000077",
			"00:01.0 B\n\tPhysical Slot: <redacted:10>"},
		{"a slot with a card's serial number", LSPCI, "00:01.0 B\n\tPhysical Slot: 0000000077\n\tDeviceName: SN 0000000077",
			"00:01.0 B\n\tPhysical Slot: serial-######-######\n\tDeviceName: SN serial-######-######"},
		{"a structure of no known name", DMIDecode, "Mystery\n\tName: lone\n\tFeatures:\n\t\tlone\n\tSerial Number: EX77",
			"<redacted:7>\n\tName: <redacted:4>\n\tFeatures:\n\t\t<redacted:4>\n\tSerial Number: serial-######-######"},
		{"the structure after it", DMIDecode, "Mystery\nSystem Information\n\tFamily: kept",
			"<redacted:7>\nSystem Information\n\tFamily: kept"},
	} {
		t.Run(c.name, func(t *testing.T) {
			want := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(c.want), "#", "[0-9a-f]") + "$")
			out := sanitized(t, map[Tool][]byte{c.tool: []byte(c.in)})[c.tool].Data
			if !want.Match(out) {
				t.Errorf("%q, want %q", out, c.want)
			}
			if found, err := Check(c.tool, out, listed); err != nil || len(found) > 0 {
				t.Errorf("Check of %q: %+v, %v", out, found, err)
			}
		})
	}
	for tool, in := range map[Tool]string{DMIDecode: "System Power Supply\n\tLocation: row lone",
		LSPCI: "00:01.0 B\n\tPhysical Slot: 7 lone"} {
		if found, err := Check(tool, []byte(in), listed); err != nil || len(found) != 1 {
			t.Errorf("Check of %q: %+v, %v", in, found, err)
		}
	}
}

// Each label, in either case and with a letter that folds to one of its own, is found where the expression finds it.
func TestLabelFrom(t *testing.T) {
	for _, l := range []string{"sn", "s/n", "xsn", "svc tag", "service-tag", "serial", "asset", "tag", "host", "user", "owner",
		"password", "pwd", "pw", "secret", "a\u017fset", "u\u017fer", "\u017fecret"} {
		for _, v := range []string{l, strings.ToUpper(l), "lonely " + l, "lonely " + l + " x"} {
			m := looseLabel.FindStringIndex(v)
			if m == nil {
				t.Fatalf("%q holds no label", v)
			}
			k := labelFrom(v)
			if k < 0 || k > m[0] {
				t.Errorf("%q is read from %d, and its label starts at %d", v, k, m[0])
			}
		}
	}
	if k := labelFrom("lonely machine, 4 of them"); k != -1 {
		t.Errorf("a text with no label is read from %d", k)
	}
}
