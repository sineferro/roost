// SPDX-License-Identifier: BSD-3-Clause

package lanvalue

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/sineferro/libhootl/ipmi"
)

// wantCommunity is the data of a community string.
func wantCommunity(text string) []byte { return append([]byte(text), make([]byte, 18-len(text))...) }

func rawValues(texts []string) (out []json.RawMessage) {
	for _, t := range texts {
		out = append(out, json.RawMessage(t))
	}
	return out
}

// lanReads are values of a parameter, as JSON, with the data they are; nil for values that it cannot have.
var lanReads = []struct {
	name   string
	number uint8
	values []string
	data   []byte
}{
	{"an address", ipmi.LANAddress, []string{`"192.0.2.17"`}, []byte{192, 0, 2, 17}},
	{"no address", ipmi.LANAddress, []string{`null`}, make([]byte, 4)},
	{"an empty address", ipmi.LANGateway, []string{`""`}, make([]byte, 4)},
	{"an address of IPv6", ipmi.LANAddress, []string{`"2001:db8::1"`}, nil},
	{"one of IPv4 in IPv6", ipmi.LANAddress, []string{`"::ffff:192.0.2.1"`}, nil},
	{"a name for an address", ipmi.LANAddress, []string{`"gateway"`}, nil},
	{"a number for an address", ipmi.LANAddress, []string{`17`}, nil},
	{"a mask", ipmi.LANMask, []string{`"255.255.254.0"`}, []byte{255, 255, 254, 0}},
	{"a mask that no Set takes", ipmi.LANMask, []string{`"255.0.255.0"`}, []byte{255, 0, 255, 0}},
	{"a fixed source", ipmi.LANSource, []string{`"Static"`}, []byte{1}},
	{"a source of DHCP", ipmi.LANSource, []string{`"DHCP"`}, []byte{2}},
	{"a source of BOOTP", ipmi.LANSource, []string{`"BOOTP"`}, []byte{4}},
	{"a source of the link", ipmi.LANSource, []string{`"IPv4LinkLocal"`}, []byte{4}},
	{"no source", ipmi.LANSource, []string{`null`}, []byte{0}},
	{"a source there is not", ipmi.LANSource, []string{`"static"`}, nil},
	{"a MAC", ipmi.LANMAC, []string{`"02:00:5e:10:00:Fe"`}, []byte{2, 0, 0x5e, 0x10, 0, 0xfe}},
	{"a MAC with dashes", ipmi.LANGatewayMAC, []string{`"02-00-5E-10-00-FE"`}, []byte{2, 0, 0x5e, 0x10, 0, 0xfe}},
	{"a MAC of twelve digits", ipmi.LANMAC, []string{`"02005E1000fe"`}, []byte{2, 0, 0x5e, 0x10, 0, 0xfe}},
	{"a MAC after a word", ipmi.LANMAC, []string{`"eth0 0200.5e10.00fe"`}, []byte{2, 0, 0x5e, 0x10, 0, 0xfe}},
	{"a MAC of zeros", ipmi.LANMAC, []string{`"00:00:00:00:00:00"`}, make([]byte, 6)},
	{"no MAC", ipmi.LANMAC, []string{`"N/A"`}, nil},
	{"a longer MAC", ipmi.LANMAC, []string{`"02:00:5e:10:00:00:00:01"`}, nil},
	{"a header", ipmi.LANHeader, []string{`"404010"`}, []byte{0x40, 0x40, 0x10}},
	{"a short header", ipmi.LANHeader, []string{`"4040"`}, nil},
	{"a header with a reserved flag", ipmi.LANHeader, []string{`"405010"`}, nil},
	{"a header with a reserved bit of its service", ipmi.LANHeader, []string{`"404011"`}, nil},
	{"a header of no digits", ipmi.LANHeader, []string{`"40401g"`}, nil},
	{"ARP control", ipmi.LANARPControl, []string{`3`}, []byte{3}},
	{"ARP control past its bits", ipmi.LANARPControl, []string{`4`}, nil},
	{"an ARP interval", ipmi.LANARPInterval, []string{`255`}, []byte{255}},
	{"an ARP interval past a byte", ipmi.LANARPInterval, []string{`256`}, nil},
	{"an ARP interval below none", ipmi.LANARPInterval, []string{`-1`}, nil},
	{"a broken ARP interval", ipmi.LANARPInterval, []string{`1.5`}, nil},
	{"a community", ipmi.LANCommunity, []string{`"made up"`}, wantCommunity("made up")},
	{"the longest community", ipmi.LANCommunity, []string{`"abcdefghijklmnopqr"`}, wantCommunity("abcdefghijklmnopqr")},
	{"a longer community", ipmi.LANCommunity, []string{`"abcdefghijklmnopqrs"`}, nil},
	{"a community past ASCII", ipmi.LANCommunity, []string{`"caf\u00e9"`}, nil},
	{"a community with a control", ipmi.LANCommunity, []string{`"a\tb"`}, nil},
	{"a VLAN", ipmi.LANVLAN, []string{`1042`, `true`}, []byte{0x12, 0x84}},
	{"a VLAN turned off", ipmi.LANVLAN, []string{`1042`, `false`}, []byte{0x12, 4}},
	{"no VLAN", ipmi.LANVLAN, []string{`null`, `null`}, []byte{0, 0}},
	{"the last VLAN", ipmi.LANVLAN, []string{`4094`, `true`}, []byte{0xfe, 0x8f}},
	{"a VLAN past the last", ipmi.LANVLAN, []string{`4095`, `true`}, nil},
	{"a VLAN turned on by a text", ipmi.LANVLAN, []string{`1`, `"true"`}, nil},
	{"a VLAN by a text", ipmi.LANVLAN, []string{`"1"`, `true`}, nil},
	{"a VLAN of an id alone", ipmi.LANVLAN, []string{`1`}, nil},
	{"an address of two values", ipmi.LANAddress, []string{`null`, `null`}, nil},
	{"a priority", ipmi.LANVLANPriority, []string{`7`}, []byte{7}},
	{"a priority past its bits", ipmi.LANVLANPriority, []string{`8`}, nil},
	{"a parameter without a form", ipmi.LANSuites, []string{`null`}, nil},
}

func TestRead(t *testing.T) {
	t.Parallel()
	for _, c := range lanReads {
		got, ok := Read(c.number, rawValues(c.values)...)
		if !bytes.Equal(got, c.data) || ok != (c.data != nil) {
			t.Errorf("%s: % x, %v, want % x", c.name, got, ok, c.data)
		}
	}
}

// lanWrites are data that a Set gives of a parameter, with the values they are; nil for data that it does not take.
var lanWrites = []struct {
	name   string
	number uint8
	data   []byte
	values []string
}{
	{"an address", ipmi.LANAddress, []byte{192, 0, 2, 17}, []string{`"192.0.2.17"`}},
	{"an address of zeros", ipmi.LANGateway, make([]byte, 4), []string{`"0.0.0.0"`}},
	{"a short address", ipmi.LANAddress, []byte{192, 0, 2}, nil},
	{"a mask", ipmi.LANMask, []byte{255, 255, 254, 0}, []string{`"255.255.254.0"`}},
	{"a mask of every bit", ipmi.LANMask, []byte{255, 255, 255, 255}, []string{`"255.255.255.255"`}},
	{"a mask with a gap", ipmi.LANMask, []byte{255, 0, 255, 0}, nil},
	{"a mask of none", ipmi.LANMask, make([]byte, 4), nil},
	{"a short mask", ipmi.LANMask, []byte{255, 255, 255}, nil},
	{"a fixed source", ipmi.LANSource, []byte{1}, []string{`"Static"`}},
	{"a source of DHCP", ipmi.LANSource, []byte{2}, []string{`"DHCP"`}},
	{"an unspecified source, which is a fixed one", ipmi.LANSource, []byte{0}, []string{`"Static"`}},
	{"a source of the host's software", ipmi.LANSource, []byte{3}, nil},
	{"another source", ipmi.LANSource, []byte{4}, nil},
	{"a source with a reserved bit", ipmi.LANSource, []byte{0x11}, nil},
	{"a MAC", ipmi.LANMAC, []byte{2, 0, 0x5e, 0x10, 0, 0xfe}, []string{`"02:00:5E:10:00:FE"`}},
	{"a header", ipmi.LANHeader, []byte{0x40, 0x40, 0x10}, []string{`"404010"`}},
	{"a header with a reserved flag", ipmi.LANHeader, []byte{0x40, 0x41, 0x10}, nil},
	{"ARP control", ipmi.LANARPControl, []byte{2}, []string{`2`}},
	{"ARP control with a reserved bit", ipmi.LANARPControl, []byte{4}, nil},
	{"an ARP interval", ipmi.LANARPInterval, []byte{255}, []string{`255`}},
	{"a community", ipmi.LANCommunity, wantCommunity(`a "b" <c> \`), []string{`"a \"b\" <c> \\"`}},
	{"an empty community", ipmi.LANCommunity, make([]byte, 18), []string{`""`}},
	{"a community with a gap", ipmi.LANCommunity, append([]byte("a\x00b"), make([]byte, 15)...), nil},
	{"a community past ASCII", ipmi.LANCommunity, wantCommunity("\xe9"), nil},
	{"a VLAN", ipmi.LANVLAN, []byte{0x12, 0x84}, []string{`1042`, `true`}},
	{"a VLAN turned off", ipmi.LANVLAN, []byte{0x12, 4}, []string{`1042`, `false`}},
	{"no VLAN", ipmi.LANVLAN, []byte{0, 0}, []string{`0`, `false`}},
	{"a VLAN of no id turned on", ipmi.LANVLAN, []byte{0, 0x80}, nil},
	{"a VLAN past the last", ipmi.LANVLAN, []byte{0xff, 0x8f}, nil},
	{"a VLAN with a reserved bit", ipmi.LANVLAN, []byte{1, 0x90}, nil},
	{"a priority with a reserved bit", ipmi.LANVLANPriority, []byte{8}, nil},
	{"a parameter without a form", ipmi.LANSuites, []byte{0}, nil},
}

func TestWrite(t *testing.T) {
	t.Parallel()
	for _, c := range lanWrites {
		got, ok := Write(c.number, c.data)
		if want := rawValues(c.values); ok != (want != nil) ||
			!slices.EqualFunc(got, want, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) }) {
			t.Errorf("%s: %s, %v, want %s", c.name, got, ok, want)
		}
	}
}

func TestDefault(t *testing.T) {
	t.Parallel()
	want := map[uint8][]byte{ipmi.LANAddress: make([]byte, 4), ipmi.LANSource: {0}, ipmi.LANMAC: make([]byte, 6),
		ipmi.LANMask:   make([]byte, 4),
		ipmi.LANHeader: {0x40, 0x40, 0x10}, ipmi.LANARPControl: {2}, ipmi.LANARPInterval: {3}, ipmi.LANGateway: make([]byte, 4),
		ipmi.LANGatewayMAC: make([]byte, 6), ipmi.LANBackupGateway: make([]byte, 4), ipmi.LANBackupGatewayMAC: make([]byte, 6),
		ipmi.LANCommunity: wantCommunity("public"), ipmi.LANVLAN: {0, 0}, ipmi.LANVLANPriority: {0}}
	for n := range uint8(255) {
		if got := Default(n); !bytes.Equal(got, want[n]) {
			t.Errorf("parameter %d is % x, want % x", n, got, want[n])
		}
	}
}

// What a Set writes a Get gives back byte for byte, which a client waits for, but for the source that is fixed without saying so.
// No value has data of another size.
func FuzzValues(f *testing.F) {
	for _, c := range lanWrites {
		f.Add(c.number, c.data, "null", "null")
	}
	for _, c := range lanReads {
		f.Add(c.number, c.data, c.values[0], c.values[len(c.values)-1])
	}
	f.Fuzz(func(t *testing.T, n uint8, data []byte, first, second string) {
		if values, ok := Write(n, data); ok {
			for _, v := range values {
				if !json.Valid(v) {
					t.Fatalf("parameter %d writes %q", n, v)
				}
			}
			if n == ipmi.LANSource && data[0] == 0 {
				data = []byte{1}
			}
			if got, ok := Read(n, values...); !ok || !bytes.Equal(got, data) {
				t.Fatalf("parameter %d of % x reads % x, %v", n, data, got, ok)
			}
		}
		for _, values := range [][]string{{first}, {first, second}} {
			if got, ok := Read(n, rawValues(values)...); ok != (got != nil) || ok && len(got) != len(Default(n)) {
				t.Fatalf("parameter %d of %q reads % x, %v", n, values, got, ok)
			}
		}
	})
}
