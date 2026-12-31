// SPDX-License-Identifier: BSD-3-Clause

// Package lanvalue is how the parameters of IPMI's LAN configuration are written as JSON, in a controller set and in the Redfish
// resources that show them: an address and a mask as Redfish writes them, where the address is from in DMTF's words, a number, a
// text, or a VLAN's id and whether it is on. The numbers of the parameters, and what their bytes are, is in libhootl's ipmi.
package lanvalue

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/libhootl/ipmi"
)

// form is how the data of a parameter is written as JSON: as one value, or a VLAN's id and whether it is on.
type form struct {
	otherwise []byte // the data where nothing states any
	read      func(values []json.RawMessage) ([]byte, bool)
	write     func(data []byte) []string
}

const communitySize = 18

var forms = map[uint8]form{
	ipmi.LANAddress:          addressForm,
	ipmi.LANSource:           textForm([]byte{0}, sourceOf, sourceWord),
	ipmi.LANMAC:              macForm,
	ipmi.LANMask:             maskForm,
	ipmi.LANHeader:           textForm([]byte{0x40, 0x40, 0x10}, headerOf, headerText),
	ipmi.LANARPControl:       numberForm(2, 3),
	ipmi.LANARPInterval:      numberForm(3, 255),
	ipmi.LANGateway:          addressForm,
	ipmi.LANGatewayMAC:       macForm,
	ipmi.LANBackupGateway:    addressForm,
	ipmi.LANBackupGatewayMAC: macForm,
	ipmi.LANCommunity:        textForm(append([]byte("public"), make([]byte, communitySize-6)...), communityOf, communityText),
	ipmi.LANVLAN:             {[]byte{0, 0}, readVLAN, writeVLAN},
	ipmi.LANVLANPriority:     numberForm(0, 7),
}

var (
	addressForm = textForm(make([]byte, 4), ipv4Of, func(data []byte) (string, bool) {
		return netip.AddrFrom4([4]byte(data)).String(), true
	})
	maskForm = textForm(make([]byte, 4), ipv4Of, func(data []byte) (string, bool) {
		ones, _ := net.IPMask(data).Size() // none too for one with a gap
		return net.IP(data).String(), ones > 0
	})
	macForm = textForm(make([]byte, 6), hardwareOf, func(data []byte) (string, bool) {
		return strings.ToUpper(net.HardwareAddr(data).String()), true
	})
)

// Default is the data of a parameter where nothing states any, nil for one that has no JSON form.
func Default(number uint8) []byte { return slices.Clone(forms[number].otherwise) }

// Read is the data of a parameter whose JSON values are given: a VLAN's id and whether it is on, and one value of any other.
// A null or an empty text is data of zeros.
func Read(number uint8, values ...json.RawMessage) ([]byte, bool) {
	f, ok := forms[number]
	if want := map[bool]int{false: 1, true: 2}[number == ipmi.LANVLAN]; !ok || len(values) != want {
		return nil, false
	}
	return f.read(values)
}

// Write is the JSON values that Read reads as the data, if a Set may give the parameter that. A source that is not told is
// the fixed one, as which it reads, and a mask of no bits or with a gap is none.
func Write(number uint8, data []byte) ([]json.RawMessage, bool) {
	f, ok := forms[number]
	if !ok || len(data) != len(f.otherwise) {
		return nil, false
	}
	var out []json.RawMessage
	for _, text := range f.write(data) {
		out = append(out, json.RawMessage(text))
	}
	return out, out != nil
}

// textForm is of a JSON string.
func textForm(otherwise []byte, read func(string) []byte, write func([]byte) (string, bool)) form {
	return form{otherwise, func(values []json.RawMessage) ([]byte, bool) {
		var text string
		if json.Unmarshal(values[0], &text) != nil {
			return nil, false
		}
		if text == "" {
			return make([]byte, len(otherwise)), true
		}
		data := read(text)
		return data, data != nil
	}, func(data []byte) []string {
		text, ok := write(data)
		if !ok {
			return nil
		}
		return []string{strconv.Quote(text)}
	}}
}

// numberForm is of a whole number from 0 to most.
func numberForm(otherwise, most uint8) form {
	return form{[]byte{otherwise}, func(values []json.RawMessage) ([]byte, bool) {
		var n uint8
		if json.Unmarshal(values[0], &n) != nil || n > most {
			return nil, false
		}
		return []byte{n}, true
	}, func(data []byte) []string {
		if data[0] > most {
			return nil
		}
		return []string{strconv.Itoa(int(data[0]))}
	}}
}

func ipv4Of(text string) []byte {
	a, err := netip.ParseAddr(text)
	if err != nil || !a.Is4() {
		return nil
	}
	return a.AsSlice()
}

func hardwareOf(text string) []byte {
	if _, number, _ := hwid.In(text, hwid.MACDigits); number != "" {
		text = number
	}
	digits := hwid.ReadAny(text)
	if len(digits) != hwid.MACDigits {
		return nil
	}
	a, _ := hex.DecodeString(string(digits))
	return a
}

// sources are DMTF's words for where an address comes from, the first of each number the one that a Set writes. No word is for
// ipmi.LANSourceHost, and which one ipmi.LANSourceOther is a Set does not say.
var sources = []struct {
	number byte
	word   string
}{{ipmi.LANSourceStatic, "Static"}, {ipmi.LANSourceDHCP, "DHCP"}, {ipmi.LANSourceOther, "BOOTP"},
	{ipmi.LANSourceOther, "IPv4LinkLocal"}}

func sourceOf(text string) []byte {
	for _, s := range sources {
		if s.word == text {
			return []byte{s.number}
		}
	}
	return nil
}

func sourceWord(data []byte) (string, bool) {
	if data[0] > ipmi.LANSourceDHCP {
		return "", false
	}
	return sources[max(data[0], 1)-1].word, true
}

// reservedHeader are the reserved bits of the IPv4 header's parameters.
func reservedHeader(data []byte) bool { return data[1]&0x1f != 0 || data[2]&1 != 0 }

func headerOf(text string) []byte {
	data, err := hex.DecodeString(text)
	if err != nil || len(data) != 3 || reservedHeader(data) {
		return nil
	}
	return data
}

func headerText(data []byte) (string, bool) { return hex.EncodeToString(data), !reservedHeader(data) }

// printable says whether text is of ASCII that shows.
func printable(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r > '~' })
}

func communityOf(text string) []byte {
	if len(text) > communitySize || !printable(text) {
		return nil
	}
	return append([]byte(text), make([]byte, communitySize-len(text))...)
}

func communityText(data []byte) (string, bool) {
	text := string(bytes.TrimRight(data, "\x00"))
	return text, printable(text)
}

func readVLAN(values []json.RawMessage) ([]byte, bool) {
	var v ipmi.VLAN
	if json.Unmarshal(values[0], &v.ID) != nil || json.Unmarshal(values[1], &v.On) != nil {
		return nil, false
	}
	data, err := v.MarshalBinary()
	return data, err == nil
}

func writeVLAN(data []byte) []string {
	v, err := ipmi.ParseVLAN(data)
	if err != nil {
		return nil
	}
	return []string{strconv.Itoa(int(v.ID)), strconv.FormatBool(v.On)}
}
