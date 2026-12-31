// SPDX-License-Identifier: BSD-3-Clause

// Package statekeytest has what a number of a part may be as cases, to which a simulator, and whoever tells one of numbers, is
// held as statekey is.
package statekeytest

import (
	"strings"

	"github.com/sineferro/roost/platform/statekey"
)

// Number is a text for a number of a kind.
type Number struct {
	Name string
	Kind statekey.NumberKind
	Was  string // what is there, "" where that has nothing around its number
	Text string
	Err  error // that Fits gives
}

const (
	uuid   = "2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b"
	mac    = "02:00:5E:00:71:01"
	guid   = "02005e0300007201"
	ofNone = "8c3f2a7710b4d5e6" // made from no address
)

// Numbers are the cases. No two have one number that fits.
var Numbers = []Number{
	{"an address", statekey.MACKind, "", mac, nil},
	{"an address with hyphens", statekey.MACKind, "", "02-00-5e-00-71-02", nil},
	{"an address with dots", statekey.MACKind, "", "0200.5e00.7103", nil},
	{"an address of digits alone", statekey.MACKind, "", "02005e007104", nil},
	{"an address with what is around the last", statekey.MACKind, "eth0 02:00:5E:00:71:09 up", "eth0 02:00:5E:00:71:05 up", nil},
	{"an address without what is around the last", statekey.MACKind, "eth0 02:00:5E:00:71:09 up", "02:00:5E:00:71:06", nil},
	{"an address with something around it", statekey.MACKind, "", "eth0 " + mac, statekey.ErrNumber},
	{"an address with a word behind it", statekey.MACKind, "", mac + " up", statekey.ErrNumber},
	{"an address with something else around it", statekey.MACKind, "eth0 02:00:5E:00:71:09", "eth1 " + mac, statekey.ErrNumber},
	{"two addresses", statekey.MACKind, "", mac + " 02:00:5E:00:71:08", statekey.ErrNumber},
	{"the address of a group", statekey.MACKind, "", "03:00:5E:00:71:01", statekey.ErrGroup},
	{"the address of a group, by a letter", statekey.MACKind, "", "0B:00:5E:00:71:01", statekey.ErrGroup},
	{"the address of all", statekey.MACKind, "", "FF:FF:FF:FF:FF:FF", statekey.ErrNumber},
	{"an address of zeros", statekey.MACKind, "", "00:00:00:00:00:00", statekey.ErrNumber},
	{"no address", statekey.MACKind, "", "N/A", statekey.ErrNumber},
	{"nothing for an address", statekey.MACKind, "", "", statekey.ErrNumber},
	{"a GUID for an address", statekey.MACKind, "", guid, statekey.ErrNumber},

	{"a GUID", statekey.PortGUIDKind, "", guid, nil},
	{"a GUID with 0x", statekey.PortGUIDKind, "", "0x02005E0300007202", nil},
	{"a GUID in groups", statekey.PortGUIDKind, "", "0200:5eff:fe00:7203", nil},
	{"a GUID that is made from no address", statekey.PortGUIDKind, "", ofNone, nil},
	{"a GUID whose first octet is as a group's address has it", statekey.PortGUIDKind, "", "8d3f2a7710b4d5e6", nil},
	{"a GUID made from the address of a group", statekey.PortGUIDKind, "", "03005e0300007201", statekey.ErrGroup},
	{"an EUI-64 made from the address of a group", statekey.PortGUIDKind, "", "0100:5eff:fe00:7201", statekey.ErrGroup},
	{"a GUID with something around it", statekey.PortGUIDKind, "", "port " + guid, statekey.ErrNumber},
	{"a GUID of zeros", statekey.PortGUIDKind, "", "0x0000000000000000", statekey.ErrNumber},
	{"an address for a GUID", statekey.PortGUIDKind, "", mac, statekey.ErrNumber},
	{"a text with a digit for a GUID", statekey.PortGUIDKind, "", "port 1", statekey.ErrNumber},
	{"a card's GUID", statekey.NodeGUIDKind, "", guid, nil},
	{"a card's GUID made from the address of a group", statekey.NodeGUIDKind, "", "03005e0300007201", statekey.ErrGroup},

	{"a UUID", statekey.UUIDKind, "", uuid, nil},
	{"a UUID in braces, as the last", statekey.UUIDKind, "{3f2a7c1e-5b4d-4e8a-9c61-7d20e4b5a332}", "{" + uuid + "}", nil},
	{"a UUID in braces", statekey.UUIDKind, "", "{" + uuid + "}", statekey.ErrNumber},
	{"a GUID for a UUID", statekey.UUIDKind, "", guid, statekey.ErrNumber},

	{"a serial number", statekey.SerialKind, "", " SN-71 (a) ", nil},
	{"a serial number that is an address", statekey.SerialKind, "", "03:00:5E:00:71:01", nil},
	{"a blank serial number", statekey.SerialKind, "", "  ", statekey.ErrNumber},
	{"a serial number of a space that breaks no line", statekey.SerialKind, "", "\u00a0", statekey.ErrNumber},
	{"a serial number of a tab", statekey.SerialKind, "", "\t", statekey.ErrControl},
	{"a serial number with a space that breaks no line", statekey.SerialKind, "", "SN\u00a071", nil},
	{"a serial number with a line break", statekey.SerialKind, "", "SN\n71", statekey.ErrControl},
	{"a serial number that is no text", statekey.SerialKind, "", "SN\xff", statekey.ErrNumber},
	{"a serial number as long as there are", statekey.SerialKind, "", strings.Repeat("x", statekey.MaxText), nil},
	{"a serial number that is too long", statekey.SerialKind, "", strings.Repeat("x", statekey.MaxText+1), statekey.ErrLong},
	{"a part number", statekey.PartNumberKind, "", "M-71", nil},
	{"a blank part number", statekey.PartNumberKind, "", " ", statekey.ErrNumber},
	{"a part number with a tab", statekey.PartNumberKind, "", "M\t71", statekey.ErrControl},
}
