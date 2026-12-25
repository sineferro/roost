// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

// lone is a value of no shape, which stands nowhere else: only the rule of its own field takes it out.
const lone = "lone word seven"

// fields are lines whose value identifies, by the rule that says so.
func fields() []struct {
	name string
	tool Tool
	text string
	set  map[string]rule
	key  string
} {
	type entry = struct {
		name string
		tool Tool
		text string
		set  map[string]rule
		key  string
	}
	var out []entry
	for _, k := range []string{"SN", "YA", "NA", "MN", "V", "Y", "Z"} {
		letters := (k + "7")[:2]
		out = append(out, entry{"vpd " + k, LSPCIVerbose, "00:01.0 Bridge: Example\n\tCapabilities: [48] Vital Product Data\n" +
			"\t\t\t[" + letters + "] Some name: " + lone + "\n", vpdFields, k})
	}
	out = append(out, entry{"tree", LSPCIVerbose, "00:01.0 Bridge: Example\n\tDevice tree node: " + lone + "\n", lspciLabels,
		"Device tree node"})
	for _, k := range []string{"Serial Number", "Asset Tag", "SBDS Serial Number", "Service Tag", "SerialNumber", "UUID",
		"Service UUID", "MAC Address", "Redfish Service Hostname", "IPv4 Address", "IPv6 Address",
		"IPv4 Redfish Service Address", "IPv6 Redfish Service Address", "IPv4 Mask", "IPv6 Mask", "IPv4 Redfish Service Mask",
		"IPv6 Redfish Service Mask", "Redfish Service Vlan", "String", "Option", "OEM Information", "Vendor Syndrome",
		"SBDS Manufacture Date", "Manufacture Date", "Base Address", "Address", "Entry Point Address",
		"Starting Address", "Ending Address", "Memory Array Address", "Device Address", "Access Address", "Change Token"} {
		label := k
		if k == "String" || k == "Option" {
			label += " 3"
		}
		out = append(out, entry{"dmi " + k, DMIDecode, "System Information\n\t" + label + ": " + lone + "\n", dmiFields, k})
	}
	out = append(out, entry{"dmi Location In Chassis", DMIDecode, "Base Board Information\n\tLocation In Chassis: " + lone + "\n",
		dmiFields, "Location In Chassis"}, entry{"lspci Physical Slot", LSPCI, "00:01.0 B\n\tPhysical Slot: " + lone + "\n",
		lspciLabels, "Physical Slot"})
	for _, k := range []string{"Header and Data", "Strings", "OEM-specific Information"} {
		out = append(out, entry{"dmi " + k, DMIDecode, "System Information\n\t" + k + ":\n\t\t" + lone + "\n", dmiFields, k})
	}
	for _, k := range []string{"uuid", "guid", "ip", "remoteip", "signature", "serial", "wwid", "nqn", "subsysnqn", "label",
		"name", "mount.options", "lastmountpoint", "range", "created", "modified", "mounted"} {
		out = append(out, entry{"lshw " + k, LSHW, `{"id":"a-host","configuration":{"` + k + `":"` + lone + `"}}`,
			lshwSettings, k})
	}
	return append(out, entry{"lshw node's serial", LSHW, `{"id":"a-host","serial":"` + lone + `"}`, lshwNode, "serial"})
}

// Each field that identifies is replaced by its own rule: without the rule, and with one that keeps the value, the outcome
// is another. A rule that is in the tables and not here is one that keeps.
func TestFields(t *testing.T) {
	leaks := func(tool Tool, text string) bool {
		out := sanitized(t, map[Tool][]byte{tool: []byte(text)})[tool]
		return strings.Contains(string(out.Data), lone)
	}
	tested := map[string]bool{}
	for _, f := range fields() {
		t.Run(f.name, func(t *testing.T) {
			rule0, ok := f.set[f.key]
			if !ok {
				t.Fatal("has no rule")
			}
			tested[f.key] = true
			if leaks(f.tool, f.text) {
				t.Error("the value is left")
			}
			defer func() { f.set[f.key] = rule0 }()
			f.set[f.key] = rule{kind: text}
			if !leaks(f.tool, f.text) {
				t.Error("the value is gone without the field's rule: the test shows nothing")
			}
		})
	}
	for _, set := range []map[string]rule{vpdFields, lspciLabels, dmiFields, lshwNode, lshwSettings} {
		for k, r := range set {
			if (r.kind == field || r.kind == unsure || r.kind == drop) != tested[k] {
				t.Errorf("%q: the rule and the test do not agree on whether it identifies", k)
			}
		}
	}
}

func TestSplitRefuses(t *testing.T) {
	for _, tool := range Tools {
		good := string(fixture(t, "in", tool))
		for name, data := range map[string]string{"of another form": "some words\nof no tool\n",
			"with a NUL": good + "\x00"} {
			t.Run(string(tool)+" "+name, func(t *testing.T) {
				if err := split(tool, []byte(data), func(part) {}); !errors.Is(err, ErrForm) {
					t.Errorf("error %v, want ErrForm", err)
				}
			})
		}
	}
	if err := split(LSHW, nil, func(part) {}); !errors.Is(err, ErrEmpty) {
		t.Errorf("an empty file: %v, want ErrEmpty", err)
	}
	if err := split(LSHW, []byte(`{"id":"a"`), func(part) {}); !errors.Is(err, ErrForm) {
		t.Errorf("JSON cut off: %v, want ErrForm", err)
	}
	if err := split("other", []byte("x"), func(part) {}); !errors.Is(err, ErrForm) {
		t.Errorf("an unknown tool: %v, want ErrForm", err)
	}
}

// Each rule that the fixtures show only together with another, alone. A # is a digit of a pseudonym's.
func TestRules(t *testing.T) {
	const pci, dev = "00:01.0 B\n", "00:01.0 B\n\tDeviceName: "
	node := func(member, v string) string { return `{"id":"computer","` + member + `":"` + v + `"}` }
	for _, c := range []struct {
		name     string
		tool     Tool
		in, want string
	}{
		{"an EUI-64", LSPCI, dev + "00-00-5e-ff-fe-a1-b2-c3", dev + "00-00-5e-ff-fe-5a-##-##"},
		{"a MAC address after groups of zeros", LSPCI, dev + "0000 0000 0000.5ea1.b2c3", dev + "0000 0000 0000.5e5a.####"},
		{"a MAC address after groups as long", LSPCI, dev + "0000 1234 0000.5ea1.b2c3", dev + "<redacted:24>"},
		{"a MAC address after a dump of bytes", LSPCI, dev + "01 02 03 04 05 00:00:5e:a1:b2:c3", dev + "<redacted:32>"},
		{"a number that is part of base64 that another overlaps", LSPCI,
			dev + "00000000A00000000A00000000A00000A0000000X00a00-00-00-00-00-00-00", dev + "<redacted:64>"},
		{"a GUID of no card's", SysDevices, "/sys/devices/0000:00ff:fe00:0000", "/sys/devices/5a5a:5a5a:####:####"},
		{"a turned GUID of no card's", SysDevices, "/sys/devices/0200:00ff:fe00:0000", "/sys/devices/5a5a:5a5a:####:####"},
		{"a serial number of digits, in a word too", DMIDecode,
			"System Information\n\tSerial Number: 4417093\n\tVersion: x4417093",
			"System Information\n\tSerial Number: serial-######-######\n\tVersion: xserial-######-######"},
		{"an address before a number", SysDevices, "/sys/devices/10.20.30.41.00005ea1b2c3",
			"/sys/devices/<redacted:11>.<redacted:12>"},
		{"a bus's place that is an address", LSHW,
			`{"id":"computer","children":[{"id":"pci","businfo":"pci@fd00:1:2:3:4:5:6:7"}]}`,
			`{"id":"computer","children":[{"id":"pci","businfo":"<redacted:22>"}]}`},
		{"a version beside a serial number", DMIDecode,
			"System Information\n\tSerial Number: QB7Y2231904\n\tVersion: 1.2.3.4 QB7Y2231904",
			"System Information\n\tSerial Number: serial-######-######\n\tVersion: 1.2.3.4 serial-######-######"},
		{"a handle that is a number", LSHW, `{"id":"computer","children":[{"id":"pci","handle":"PCI5ea1b2c35ea1b2c3"}]}`,
			`{"id":"computer","children":[{"id":"pci","handle":"<redacted:19>"}]}`},
		{"a handle", LSHW,
			`{"id":"computer","children":[{"id":"pci","handle":"PCI:0000:01:00.0"},{"handle":"SCSI:00:00:00:00"}]}`,
			`{"id":"computer","children":[{"id":"pci","handle":"PCI:0000:01:00.0"},{"handle":"SCSI:00:00:00:00"}]}`},
		{"a WWN of no card's", SysDevices, "/sys/devices/1000:0000:0000:0000", "/sys/devices/5a5a:5a5a:####:####"},
		{"a label of too many digits", DMIDecode, "System Information\n\tVersion: 1\n\tVersion 4417093: 1",
			"System Information\n\tVersion: 1\n\t<redacted:18>"},
		{"a version of too many digits", DMIDecode, "Getting SMBIOS data from sysfs.\nSMBIOS 000000000003.0 present.",
			"Getting SMBIOS data from sysfs.\n<redacted:30>"},
		{"a device's number", LSPCI, dev + "00-00-5e-ff-ff-a1-b2-c3", dev + "00-00-5e-ff-ff-5a-##-##"},
		{"a card's GUID", LSPCI, dev + "0000:5e03:00a1:b2c3", dev + "0000:5e03:005a:####"},
		{"a WWN of the first format", LSPCI, dev + "0x100000005ea1b2c3", dev + "0x100000005e5a####"},
		{"digits alone, of no known kind", LSPCI, dev + "1000235174409123", dev + "5a5a5a5a########"},
		{"an address of too many groups", LSPCI, dev + "2001:db8:50ed:311:688d:5966:a365:2105:77", dev + "<redacted:40>"},
		{"a longer number in fours", LSPCI, dev + "a0000.5ea1.b2c3", dev + "<redacted:15>"},
		{"a UUID with a number at it", LSPCI, dev + "1234567890126f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0", dev + "<redacted:48>"},
		{"a number and what follows it", LSPCI, dev + "1234567890123::2", dev + "<redacted:16>"},
		{"a long word of a capability", LSPCI, pci + "\tCapabilities: [40] Vendor 123456789",
			pci + "\tCapabilities: [40] Vendor <redacted:9>"},
		{"a long word of a register", LSPCI, pci + "\t\tDevCap: 123456789", pci + "\t\tDevCap: <redacted:9>"},
		{"a multicast address", LSPCI, pci + "\t\tMcastBAR: lone", pci + "\t\t<redacted:14>"},
		{"an address of MSI", LSPCI, pci + "\t\tMapping Address Base: lone", pci + "\t\t<redacted:26>"},
		{"the function after a VPD", LSPCI, pci + "\tCapabilities: [48] Vital Product Data\n" + pci + "\t\tDevCap: x",
			pci + "\tCapabilities: [48] Vital Product Data\n" + pci + "\t\tDevCap: x"},
		{"a label among a vendor's strings", DMIDecode, "System Information\n\tStrings:\n\t\tFamily: lone",
			"System Information\n\tStrings:\n\t\t<redacted:12>"},
		{"an item below no known label", DMIDecode, "\tFeatures:\n\t\tkept\n\tMystery:\n\t\tlone",
			"\tFeatures:\n\t\tkept\n\t<redacted:8>\n\t\t<redacted:4>"},
		{"an item below no label", DMIDecode, "\tSize: 1\n\tFeatures:\n\nSystem Information\n\t\tlone",
			"\tSize: 1\n\tFeatures:\n\nSystem Information\n\t\t<redacted:4>"},
		{"a lower interface", SysDevices, "/sys/devices/lower_lone", "/sys/devices/lower_host-########"},
		{"an interface of a team", SysDevices, "/sys/devices/slave_lone", "/sys/devices/slave_host-########"},
		{"an interface of a VLAN", SysDevices, "/sys/devices/net/lone.100",
			"/sys/devices/net/host-########.dom-########.invalid"},
		{"a host's full name", SysDevices, "/sys/devices/net/lone.x.org", "/sys/devices/net/host-########.dom-########.invalid"},
		{"a host whose domain has its name", SysDevices, "/sys/devices/net/lone.lone",
			"/sys/devices/net/host-########.dom-########.invalid"},
		{"a device's number after blanks", LSPCI, pci + "\tCapabilities: [40]  Device Serial Number\tq7",
			pci + "\tCapabilities: [40]  Device Serial Number\t<redacted:2>"},
		{"a device's number and blanks", LSPCI, pci + "\tCapabilities: [40] Device Serial Number lone word  ",
			pci + "\tCapabilities: [40] Device Serial Number <redacted:9>  "},
		{"a volume", SysDevices, "/sys/devices/block/lone", "/sys/devices/block/host-########"},
		{"an unknown word", SysDevices, "/sys/devices/quux", "/sys/devices/<redacted:4>"},
		{"a word with a long number", SysDevices, "/sys/devices/cpu12345", "/sys/devices/<redacted:8>"},
		{"an interface called net", SysDevices, "/sys/devices/net/net/lone", "/sys/devices/net/host-########/<redacted:4>"},
		{"a name of no letter", SysDevices, "/sys/devices/net/.", "/sys/devices/net/<redacted:1>"},
		{"a name that is an address", SysDevices, "/sys/devices/net/a@b", "/sys/devices/net/<redacted:3>"},
		{"a place on a bus", LSHW, node("businfo", "lone"), node("businfo", "<redacted:4>")},
		{"a handle", LSHW, node("handle", "lone"), node("handle", "<redacted:4>")},
		{"a place", LSHW, node("physid", "lone"), node("physid", "<redacted:4>")},
		{"a device's numbers", LSHW, node("dev", "lone"), node("dev", "<redacted:4>")},
		{"a class", LSHW, node("class", "lone"), node("class", "<redacted:4>")},
		{"a unit", LSHW, node("units", "lone"), node("units", "<redacted:4>")},
		{"a class and a unit", LSHW, node("class", "power"), node("class", "power")},
		{"a unit of lshw's", LSHW, node("units", "mWh"), node("units", "mWh")},
		{"the names that the system gives a disk and a light", LSHW,
			`{"id":"computer","children":[{"logicalname":["nvme1c1n1","input4::capslock"]},{"logicalname":"input4::lone"}]}`,
			`{"id":"computer","children":[{"logicalname":["nvme1c1n1","input4::capslock"]},{"logicalname":"host-########"}]}`},
		{"a controller's ports", DMIDecode, "IPMI Device Information\n\tBase Address: 0x0000000000000CA2 (I/O)",
			"IPMI Device Information\n\tBase Address: 0x0000000000000CA2 (I/O)"},
		{"a controller's memory", DMIDecode, "IPMI Device Information\n\tBase Address: 0x00000000FE001234 (Memory-mapped)",
			"IPMI Device Information\n\tBase Address: <redacted:34>"},
		{"a maker of memory by its number", DMIDecode,
			"Memory Device\n\tManufacturer: CE00000000000000\nMemory Device\n\tManufacturer: 802C0000802C",
			"Memory Device\n\tManufacturer: CE00000000000000\nMemory Device\n\tManufacturer: 802C0000802C"},
		{"a maker of memory in lshw", LSHW, node("vendor", "7F7F7F7F51000000"), node("vendor", "7F7F7F7F51000000")},
		{"a number for a maker", DMIDecode, "Memory Device\n\tManufacturer: 5001438012345678",
			"Memory Device\n\tManufacturer: 5a5a5a5a########"},
		{"a structure with a number", DMIDecode,
			"On Board Device 1 Information\n\tDescription: kept\nAdditional Information 2\n\tValue: 0x01",
			"On Board Device 1 Information\n\tDescription: kept\nAdditional Information 2\n\tValue: 0x01"},
		{"a version in a vendor's field", LSPCI,
			pci + "\tCapabilities: [48] Vital Product Data\n\t\t\t[V1] Vendor specific: 7.0.1.4",
			pci + "\tCapabilities: [48] Vital Product Data\n\t\t\t[V1] Vendor specific: <redacted:7>"},
		{"a part's number with a run of digits", LSPCI,
			pci + "\tCapabilities: [48] Vital Product Data\n\t\t\t[PN] Part number: EXM0A1B2C3D4E5F6",
			pci + "\tCapabilities: [48] Vital Product Data\n\t\t\t[PN] Part number: EXM0A1B2C3D4E5F6"},
		{"a run of digits for a part's number", LSPCI,
			pci + "\tCapabilities: [48] Vital Product Data\n\t\t\t[PN] Part number: 0A1B2C3D4E5F6",
			pci + "\tCapabilities: [48] Vital Product Data\n\t\t\t[PN] Part number: <redacted:13>"},
		{"a company's name with a dot, in the list of ids alone", LSPCI,
			"00:01.0 B: Example.com\n\tSubsystem: Example.com\n\tDeviceName: Example.com",
			"00:01.0 B: Example.com\n\tSubsystem: Example.com\n\tDeviceName: <redacted:11>"},
		{"registers of other capabilities", LSPCI, pci + "\t\tSource:\t0000\n\t\tLink Control 1: CFlE- CST-\n\t\tLonely: 1",
			pci + "\t\tSource:\t0000\n\t\tLink Control 1: CFlE- CST-\n\t\t<redacted:9>"},
		{"names of the kernel's", SysDevices,
			"/sys/devices/gid_attrs/scsi_disk/virtio1/LNXCPU:01/device:1f/input1::capslock/vda1",
			"/sys/devices/gid_attrs/scsi_disk/virtio1/LNXCPU:01/device:1f/input1::capslock/vda1"},
		{"a size", LSHW, node("size", "lone"), node("size", "<redacted:4>")},
		{"a node's name", LSHW, `{"id":"computer","children":[{"id":"Lone"}]}`,
			`{"id":"computer","children":[{"id":"<redacted:4>"}]}`},
		{"a capability", LSHW, `{"id":"computer","capabilities":{"Lone Word":true}}`,
			`{"id":"computer","capabilities":{"<redacted:9>":true}}`},
		{"a short serial number", DMIDecode, "\tSerial Number: QB7Y2\n\tFamily: QB7Y2 xQB7Y2",
			"\tSerial Number: serial-######-######\n\tFamily: serial-######-###### xQB7Y2"},
		{"a serial number of a few digits", DMIDecode, "\tSerial Number: 1234\n\tFamily: 1234",
			"\tSerial Number: serial-######-######\n\tFamily: 1234"},
	} {
		t.Run(c.name, func(t *testing.T) {
			want := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(c.want), "#", "[0-9a-f]") + "$")
			if got := string(sanitized(t, map[Tool][]byte{c.tool: []byte(c.in)})[c.tool].Data); !want.MatchString(got) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
	t.Run("what is written makes no run of base64 with what is left", func(t *testing.T) {
		out := sanitized(t,
			map[Tool][]byte{LSPCI: []byte(pci + "\tStatus:00000X0000000000000001X0000000X0000000000000")})[LSPCI].Data
		if found, err := Check(LSPCI, out, listed); err != nil || len(found) > 0 {
			t.Errorf("%v, %v in %q", found, err, out)
		}
	})
	t.Run("a text of lshw's that is no UTF-8 is read", func(t *testing.T) {
		if err := (&Collector{}).Add(LSHW, []byte("{\"id\":\"a\",\"product\":\"\xff\"}")); err != nil {
			t.Error(err)
		}
	})
}
