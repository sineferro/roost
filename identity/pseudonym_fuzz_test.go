// SPDX-License-Identifier: BSD-3-Clause

package identity_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/identity"
)

var hexPairRun = regexp.MustCompile(`^[0-9A-Fa-f]{2}(?:[:-][0-9A-Fa-f]{2}){7,}$`)

// colonPairs is a number in hex as a certificate's is written, which a pseudonym of any digits must still be.
var colonPairs = regexp.MustCompile(`^[0-9A-Fa-f]{2}(?::[0-9A-Fa-f]{2})+$`)

// guidForm is a GUID in any of its spellings.
var guidForm = regexp.MustCompile(`^(?i:0x)?(?i:[0-9a-f]{16}|[0-9a-f]{4}(?:(?::[0-9a-f]{4}){3}|(?:-[0-9a-f]{4}){3})|` +
	`[0-9a-f]{2}(?:(?::[0-9a-f]{2}){7}|(?:-[0-9a-f]{2}){7}))$`)

// middleOfMAC is the digits of a GUID that may be made from a MAC address.
var middleOfMAC = regexp.MustCompile(`^.{6}(?:fffe|0300)`)

// saysItsKind is a disk's or a namespace's name, whose pseudonym is hex in the marked form.
var saysItsKind = regexp.MustCompile(`^(?i:naa\.|eui\.|wwn-0x)(?:[0-9A-Fa-f]{16}){1,2}$`)

func FuzzPseudonyms(f *testing.F) {
	for _, v := range []string{"S-PLANTED-0001", "PLANTEDSESSION01", "00:01:00:01:2C:3D:4E:5F:02:00:00:A1:B2:C4",
		"Ab3-x9Z_q.7", "0000", "00:00:00:00:00:00", "00:00", "plantedhost",
		"UExBTlRFRC1MSUNFTlNFLVNJR05BVFVSRQ==", strings.Repeat("A", 96), "0x0200:5e03:00A1:b2c3", "02-00-5E-03-00-A1-B2-C3",
		"00:00:00:00:00:00:00:00", "nAA.0000000000000000", "02005EFFFEA1B2C3", "000000FFfe000000"} {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, value string) {
		alnum := 0
		for _, c := range value {
			if c < 128 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				alnum++
			}
		}
		// A serial under the floor is never collected, so never drawn.
		if alnum < 4 || !utf8.ValidString(value) || len(value) > 1024 {
			return
		}
		h := sha256.Sum256([]byte(value))
		d := hex.EncodeToString(h[:])
		uuid := d[:8] + "-" + d[8:12] + "-4" + d[13:16] + "-8" + d[17:20] + "-" + d[20:32]
		mac := strings.ToUpper(colons(d[32:44]))
		v4 := netip.AddrFrom4([4]byte{h[20], h[21], h[22], h[23]})
		label := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, strings.ToLower(value))
		values := []identity.Original{{Class: identity.Serial, Value: value}, {Class: identity.UUID, Value: uuid},
			{Class: identity.MAC, Value: mac}, {Class: identity.IP, Value: v4.String()}}
		if label != "" {
			values = append(values, identity.Original{Class: identity.Name, Value: "fz" + label})
		}
		got, err := identity.Pseudonyms(drawKey, values, identity.Options{})
		if err != nil || len(got) != len(values) {
			t.Fatalf("Pseudonyms(%q): %q, %v", value, got, err)
		}
		if again, _ := identity.Pseudonyms(drawKey, values, identity.Options{}); fmt.Sprint(again) != fmt.Sprint(got) {
			t.Fatalf("two draws differ: %q and %q", got, again)
		}
		switch p := got[0]; {
		case guidForm.MatchString(value): // a placeholder too
			digits := strings.ToLower(hexDigits(value[strings.IndexAny(value, "xX")+1:]))
			alone, err := identity.Pseudonyms(drawKey, []identity.Original{{Class: identity.Serial, Value: digits}},
				identity.Options{})
			// One made from a MAC address is hex of another shape: it keeps the middle, and the first 6 digits but for a bit.
			shaped := err == nil && (serialShape(value, p) || middleOfMAC.MatchString(digits) && guidForm.MatchString(p) &&
				alone[0][2:10] == digits[2:10])
			if err != nil || !strings.EqualFold(p, hwid.Read(alone[0]).WriteAs(value)) || !shaped || p == value {
				t.Errorf("the GUID %q became %q, and its digits %q", value, p, alone)
			}
		case hexPairRun.MatchString(value):
			if len(p) != len(value) || !regexp.MustCompile(`(?i)^5a([:-])5a[:-]5a[:-]5a(?:[:-][0-9a-f]{2})+$`).MatchString(p) {
				t.Errorf("hex pairs %q became %q", value, p)
			}
		case colonPairs.MatchString(value):
			if len(p) != len(value) || !colonPairs.MatchString(p) || p == value {
				t.Errorf("hex pairs %q became %q", value, p)
			}
		case saysItsKind.MatchString(value):
			at := strings.IndexAny(value, ".xX") + 1
			if len(p) != len(value) || !saysItsKind.MatchString(p) || !strings.HasPrefix(p, value[:at]) ||
				!strings.EqualFold(p[at:at+8], "5a5a5a5a") {
				t.Errorf("%q became %q", value, p)
			}
		case !serialShape(value, p):
			t.Errorf("serial %q became %q, of another shape", value, p)
		case p == value:
			t.Errorf("serial %q was kept", value)
		}
		if d := hexDigits(got[1]); !sameHex(uuid, got[1]) || !strings.EqualFold(d[:8], "5a5a5a5a") || d[12] != '4' ||
			got[1] == uuid {
			t.Errorf("uuid %q became %q", uuid, got[1])
		}
		if !sameHex(mac, got[2]) || !strings.EqualFold(got[2][:12], mac[:9]+"5A:") || got[2] == mac {
			t.Errorf("mac %q became %q", mac, got[2])
		}
		if a, err := netip.ParseAddr(got[3]); err != nil || kept(v4) && got[3] != v4.String() ||
			!kept(v4) && !inPseudonymNets(a) {
			t.Errorf("ip %s became %q", v4, got[3])
		}
		if label != "" && !hostForm.MatchString(got[4]) {
			t.Errorf("name %q became %q", values[4].Value, got[4])
		}
	})
}

// serialShape holds when p renders o as a serial does: each letter, of any script, an ASCII letter of its case
// (lower case for one with none), each digit an ASCII digit, every other rune beyond ASCII a lower-case ASCII
// letter, every other rune kept.
func serialShape(o, p string) bool {
	q := []rune(p)
	k := 0
	for _, r := range o {
		if k == len(q) {
			return false
		}
		c := q[k]
		k++
		switch {
		case unicode.IsUpper(r):
			if c < 'A' || c > 'Z' {
				return false
			}
		case unicode.IsLetter(r) || r >= utf8.RuneSelf && !unicode.IsDigit(r):
			if c < 'a' || c > 'z' {
				return false
			}
		case unicode.IsDigit(r):
			if c < '0' || c > '9' {
				return false
			}
		case c != r:
			return false
		}
	}
	return k == len(q)
}

func colons(bare string) string {
	var pairs []string
	for i := 0; i+1 < len(bare); i += 2 {
		pairs = append(pairs, bare[i:i+2])
	}
	return strings.Join(pairs, ":")
}

// kept is an IPv4 address no one is identified by: the zero address, loopback, broadcast, multicast or a mask.
func kept(a netip.Addr) bool {
	b := a.As4()
	m := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	return a == netip.AddrFrom4([4]byte{}) || a.IsLoopback() || a.IsMulticast() || m == 0xffffffff || m != 0 && ^m&(^m+1) == 0
}
