// SPDX-License-Identifier: BSD-3-Clause

package identity

import (
	"encoding/hex"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// reservedNet is the reserved network an IPv4 address is in, or -1.
func reservedNet(a netip.Addr) int {
	b := a.As4()
	for i, n := range reserved4 {
		if b[0] == n[0] && b[1] == n[1] && b[2] == n[2] {
			return i
		}
	}
	return -1
}

// ParseAddr reads an address with no zone and an optional prefix length: a slash and one to three ASCII digits,
// at most the address's bits. It returns the address with an IPv4-mapped one unmapped, the suffix as written,
// and whether it was mapped. Every reader of addresses takes this one, so none can accept what another refuses.
func ParseAddr(v string) (a netip.Addr, suffix string, mapped, ok bool) {
	text := v
	if i := strings.LastIndexByte(v, '/'); i >= 0 {
		text, suffix = v[:i], v[i:]
		digits := suffix[1:]
		if digits == "" || len(digits) > 3 || strings.Trim(digits, "0123456789") != "" {
			return netip.Addr{}, "", false, false
		}
	}
	a, err := netip.ParseAddr(text)
	if err != nil || a.Zone() != "" {
		return netip.Addr{}, "", false, false
	}
	if suffix != "" {
		if bits, _ := strconv.Atoi(suffix[1:]); bits > a.BitLen() {
			return netip.Addr{}, "", false, false
		}
	}
	return a.Unmap(), suffix, a.Is4In6(), true
}

// Kept says whether an address is none anyone is identified by: the unspecified, loopback, broadcast and multicast
// addresses, and a mask.
func Kept(a netip.Addr) bool {
	if a.IsUnspecified() || a.IsLoopback() || a.IsMulticast() {
		return true
	}
	if a.Is4() {
		b := a.As4()
		m := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
		return m == 0xffffffff || ^m&(^m+1) == 0
	}
	return false
}

var reserved4 = [2][3]byte{{192, 0, 2}, {198, 51, 100}}

func (d *drawer) ip(v Original) (string, error) {
	orig, suffix, mapped, ok := ParseAddr(v.Value)
	if !ok {
		return "", errNotOfClass
	}
	if Kept(orig) {
		return v.Value, nil
	}
	var p netip.Addr
	var err error
	if orig.Is4() {
		p, err = d.ip4(orig)
	} else {
		p, err = d.ip6(orig)
	}
	if err != nil {
		return "", err
	}
	if mapped {
		return netip.AddrFrom16(p.As16()).String() + suffix, nil
	}
	return p.String() + suffix, nil
}

func (d *drawer) ip4(a netip.Addr) (netip.Addr, error) {
	k := ck{IP, a.String(), false}
	if s, ok := d.memo[k]; ok {
		return netip.MustParseAddr(s), nil
	}
	b := a.As4()
	net := int(newStream(d.key, 0, "ipnet", fmt.Sprintf("%d.%d.%d", b[0], b[1], b[2])).intn(2))
	build := func(net int, last byte) netip.Addr {
		return netip.AddrFrom4([4]byte{reserved4[net][0], reserved4[net][1], reserved4[net][2], last})
	}
	if b[3] == 0 || b[3] == 255 {
		d.memo[k] = build(net, b[3]).String()
		return build(net, b[3]), nil
	}
	if d.used4[net] >= d.cap4[net] {
		net = 1 - net
	}
	if d.used4[net] >= d.cap4[net] {
		return netip.Addr{}, ErrIPv4Full
	}
	p, err := d.unique(IP, k, func(n int) string {
		return build(net, 1+newStream(d.key, n, string(IP), a.String()).intn(254)).String()
	})
	if err != nil {
		return netip.Addr{}, err
	}
	d.used4[net]++
	return netip.MustParseAddr(p), nil
}

func (d *drawer) ip6(a netip.Addr) (netip.Addr, error) {
	k := ck{IP, a.String(), false}
	if s, ok := d.memo[k]; ok {
		return netip.MustParseAddr(s), nil
	}
	b := a.As16()
	var net [8]byte
	copy(net[:], b[:8])
	pre, ok := d.net6[net]
	if !ok {
		s := newStream(d.key, 0, "ipnet6", string(net[:]))
		bits := s.bytes(4)
		pre = [8]byte{0x20, 0x01, 0x0d, 0xb8, bits[0] & 0x7f, bits[1], bits[2], bits[3]}
		d.net6[net] = pre
	}
	eui := b[11] == 0xff && b[12] == 0xfe
	var mac string
	if eui {
		m := []byte{b[8] ^ 0x02, b[9], b[10], b[13], b[14], b[15]}
		mac = hex.EncodeToString(m)
		eui = d.macs[mac]
	}
	p, err := d.unique(IP, k, func(n int) string {
		var out [16]byte
		copy(out[:], pre[:])
		copy(out[8:], newStream(d.key, n, string(IP), a.String()).bytes(8))
		return netip.AddrFrom16(out).String()
	})
	if err != nil {
		return netip.Addr{}, err
	}
	if !eui {
		return netip.MustParseAddr(p), nil
	}
	core, err := d.hexCore(MAC, mac)
	if err != nil {
		return netip.Addr{}, err
	}
	m, _ := hex.DecodeString(core) // always hex
	out := netip.MustParseAddr(p).As16()
	copy(out[8:], []byte{m[0] ^ 0x02, m[1], m[2], 0xff, 0xfe, m[3], m[4], m[5]})
	built := netip.AddrFrom16(out)
	d.memo[k] = built.String()
	return built, nil
}
