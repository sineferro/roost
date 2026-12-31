// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"encoding/hex"
	"net/netip"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/identity"
)

const (
	macBytes = 6
	// longestRaw is the bytes of a UUID and of an IPv6 address.
	longestRaw = 16
	// A smaller number is too common for an address to be told by it: 10 0 0 1 are four counts as well.
	tellingByte  = 10
	tellingBytes = 3
)

// rawValues are the addresses and UUIDs of a run as the bytes that they stand for, which IPMI and dumps give them by.
type rawValues struct {
	long  map[string]bool // MAC addresses, IPv6 addresses and UUIDs
	quads map[string]bool // IPv4 addresses
}

func (r *rawValues) add(class identity.Class, value string) {
	if r.long == nil {
		r.long, r.quads = map[string]bool{}, map[string]bool{}
	}
	take := func(b []byte) {
		if distinct := slices.Compact(slices.Sorted(slices.Values(b))); len(distinct) > 2 {
			r.long[string(b)] = true
		}
	}
	switch class {
	case identity.MAC, identity.UUID:
		b, err := hex.DecodeString(hwid.Hex(value))
		if err != nil || len(b) != macBytes && len(b) != longestRaw {
			return
		}
		take(b)
		if len(b) == longestRaw {
			// SMBIOS writes the first three fields with their last byte first, IPMI all of it.
			mixed := slices.Clone(b)
			slices.Reverse(mixed[:4])
			slices.Reverse(mixed[4:6])
			slices.Reverse(mixed[6:8])
			take(mixed)
			slices.Reverse(b)
			take(b)
		}
	case identity.IP:
		plain, _, _ := strings.Cut(value, "/")
		a, err := netip.ParseAddr(plain)
		if err != nil {
			return
		}
		if a = a.Unmap(); !a.Is4() {
			take(a.AsSlice())
			return
		}
		b, telling := a.AsSlice(), 0
		for _, c := range b {
			if c >= tellingByte {
				telling++
			}
		}
		if telling >= tellingBytes {
			r.quads[string(b)] = true
		}
	}
}

// endOf is how many bytes the address or UUID has that b ends in, or 0.
func (r *rawValues) endOf(b []byte) int {
	for _, n := range [...]int{macBytes, longestRaw} {
		if len(b) >= n && r.long[string(b[len(b)-n:])] {
			return n
		}
	}
	return 0
}

// in says whether an address or a UUID stands anywhere in b.
func (r *rawValues) in(b []byte) bool {
	for i := range b {
		if r.endOf(b[:i+1]) > 0 {
			return true
		}
	}
	return false
}

// quad says whether b is an IPv4 address alone, or after one byte, as in an answer of IPMI after its completion code. Among more
// bytes four are too few to tell one.
func (r *rawValues) quad(b []byte) bool {
	return len(b) == 4 && r.quads[string(b)] || len(b) == 5 && r.quads[string(b[1:])]
}
