// SPDX-License-Identifier: BSD-3-Clause

package inband

import "testing"

// Check finds what the sanitizer would have left, each rule of it alone, and shows no text.
func TestCheckFinds(t *testing.T) {
	for _, c := range []struct {
		name string
		tool Tool
		text string
		want Finding
	}{
		{"a MAC address", LSPCI, "00:01.0 Bridge: 00:00:5e:a1:b2:c3", Finding{0, 16, 17, "hex", "99:99:9a:a9:a9:a9"}},
		{"a UUID", LSPCI, "00:01.0 Bridge: 6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0",
			Finding{0, 16, 36, "hex", "9a9a9a9a-9a99-9999-9999-a9a9a9a9a9a9"}},
		{"a GUID", LSPCI, "00:01.0 Bridge: 0000:5e03:00a1:b2c3", Finding{0, 16, 19, "hex", "9999:9a99:99a9:a9a9"}},
		{"a run of digits", LSPCI, "00:01.0 Bridge: 0x5001438012345678", Finding{0, 18, 16, "hex", "9999999999999999"}},
		{"an address", LSPCI, "00:01.0 Bridge: 10.20.30.41", Finding{0, 16, 11, "ipv4", "99.99.99.99"}},
		{"an address of version 6", LSPCI, "00:01.0 Bridge: fd00:12::34:5", Finding{0, 16, 13, "ipv6", "aa99:99::99:9"}},
		{"a serial number", DMIDecode, "System Information\n\tSerial Number: ZX81-0", Finding{1, 16, 6, "field", "AA99-9"}},
		{"a VPD field", LSPCIVerbose, "00:01.0 B\n\tCapabilities: [48] Vital Product Data\n\t\t\t[SN] Serial number: Q7",
			Finding{2, 23, 2, "field", "A9"}},
		{"a device's number", LSPCI, "00:01.0 B\n\tCapabilities: [48] Device Serial Number q7", Finding{1, 41, 2, "field", "a9"}},
		{"a host's name", LSHW, `{"id": "marble"}`, Finding{0, 8, 6, "field", "aaaaaa"}},
		{"a serial of lshw's", LSHW, `{"id": "computer", "serial": "Q7"}`, Finding{0, 30, 2, "field", "A9"}},
		{"an interface", SysDevices, "/sys/devices/virtual/net/storage/mtu", Finding{0, 25, 7, "field", "aaaaaaa"}},
		{"a MAC address in halves", LSPCI, "00:01.0 Bridge: 00005e-a1b2c3", Finding{0, 16, 13, "hex", "99999a-a9a9a9"}},
		{"a WWN in halves", LSPCI, "00:01.0 Bridge: 50014380-1234567a", Finding{0, 16, 17, "hex", "99999999-9999999a"}},
		{"a MAC address of three groups", LSPCI, "00:01.0 Bridge: 0000:5ea1:b2c3", Finding{0, 16, 14, "hex", "9999:9aa9:a9a9"}},
		// What is never kept, whatever it says.
		{"a vendor's strings", DMIDecode, "OEM-specific Type\n\tStrings:\n\t\tlone 7", Finding{2, 2, 6, "field", "aaaa 9"}},
		{"a vendor's data", DMIDecode, "OEM-specific Type\n\tHeader and Data:\n\t\tDD 05", Finding{2, 2, 5, "field", "AA 99"}},
		{"a battery's date", DMIDecode, "Portable Battery\n\tSBDS Manufacture Date: 2024-08-14",
			Finding{1, 24, 10, "field", "9999-99-99"}},
		{"where a board is, for lshw", LSHW, `{"id": "computer", "children": [{"id": "core", "slot": "row 7"}]}`,
			Finding{0, 56, 5, "field", "aaa 9"}},
		{"a mount point", LSHW, `{"id": "computer", "configuration": {"lastmountpoint": "/lone"}}`,
			Finding{0, 56, 5, "field", "/aaaa"}},
		{"a path of a volume", LSHW, `{"id": "computer", "logicalname": "/dev/mapper/lone"}`,
			Finding{0, 35, 16, "field", "/aaa/aaaaaa/aaaa"}},
		{"an interface for lshw", LSHW, `{"id": "computer", "logicalname": "storage"}`, Finding{0, 35, 7, "field", "aaaaaaa"}},
		{"a node of the device tree", LSPCI, "00:01.0 B\n\tDevice tree node: /lone", Finding{1, 19, 5, "field", "/aaaa"}},
		{"a volume", SysDevices, "/sys/devices/virtual/block/lone", Finding{0, 27, 4, "field", "aaaa"}},
		{"a line of none", LSPCI, "00:01.0 B\nsecret", Finding{1, 0, 6, "unread", "aaaaaa"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Check(c.tool, []byte(c.text), listed)
			if err != nil || len(got) != 1 || got[0] != c.want {
				t.Errorf("%+v, %v; want %+v", got, err, c.want)
			}
		})
	}
	for tool, clean := range map[Tool]string{
		LSPCI: "00:01.0 B: 2001:db8:50ed:311:688d:5966:a365:2105 ::2 00:00:00:00:00:00 ffffffffffff 00-00-5e-ff-fe-5a-01-02\n" +
			"\tCapabilities: [40] Device Serial Number  serial-0a1b2c-3d4e5f \n\t\tVector table: Device Serial Number 10\n" +
			"\tCapabilities: [40] ]Device Serial Number 1",
		DMIDecode: "\tFeatures:\n" +
			"\t\tx<redacted:15>\n\tVersion: 123456789012 1.2.3.4\n" +
			"\tSerial Number: serial-0a1b2c-3d4e5f\n\tAsset Tag: N/A\n\tUUID: Not Settable",
		SysDevices: "/sys/devices/virtual/net/pci00000:00/00000:00:01.0/net/00000:00:01.0/net/ens1f0.100",
		LSHW:       `{"id":"host-0a1b2c3d","size":123456789012345678,"children":[{"id":"disk"}]}`,
	} {
		if got, err := Check(tool, []byte(clean), listed); err != nil || len(got) > 0 {
			t.Errorf("%s: %+v, %v in what is clean", tool, got, err)
		}
	}
	if got, err := Check(LSPCI, []byte("\t\t<redacted:51>!"), listed); err != nil || len(got) > 0 {
		t.Errorf("%+v, %v; nothing is left of it", got, err)
	}
	if got, err := Check(LSHW, []byte(`{"children":[{"id":"disk"}]}`), listed); err != nil || len(got) > 0 {
		t.Errorf("%+v, %v; the first id is not the root's", got, err)
	}
	// Of the files as they came, it finds every identifier that is planted in a field or has a shape.
	for tool, least := range map[Tool]int{LSPCIVerbose: 9, LSHW: 15, DMIDecode: 20, SysDevices: 9} {
		if got, err := Check(tool, fixture(t, "in", tool), listed); err != nil || len(got) < least {
			t.Errorf("%s: %d findings, %v; want %d or more", tool, len(got), err, least)
		}
	}
}
