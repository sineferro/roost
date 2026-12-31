// SPDX-License-Identifier: BSD-3-Clause

package identity_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/identity"
)

const guidDigits = "02005e0300a1b2c3"

// guidSpellings are the notations of the GUID of guidDigits, each in lower and in upper case.
var guidSpellings = []string{
	"02005e0300a1b2c3", "02005E0300A1B2C3", "0x02005e0300a1b2c3", "0X02005E0300A1B2C3", "0x02005E0300A1B2C3",
	"0200:5e03:00a1:b2c3", "0200:5E03:00A1:B2C3", "0200-5e03-00a1-b2c3", "0200-5E03-00A1-B2C3", "0x0200:5e03:00a1:b2c3",
	"02:00:5e:03:00:a1:b2:c3", "02:00:5E:03:00:A1:B2:C3", "02-00-5e-03-00-a1-b2-c3", "02-00-5E-03-00-A1-B2-C3",
}

var (
	drawKey  = []byte("0123456789abcdef0123456789abcdef")
	otherKey = []byte("fedcba9876543210fedcba9876543210")
)

func drawn(t *testing.T, key []byte, o identity.Options, values ...identity.Original) []string {
	t.Helper()
	got, err := identity.Pseudonyms(key, values, o)
	if err != nil {
		t.Fatalf("Pseudonyms: %v", err)
	}
	if len(got) != len(values) {
		t.Fatalf("Pseudonyms gave %d values for %d", len(got), len(values))
	}
	return got
}

// plain draws values under drawKey with no options.
func plain(t *testing.T, values ...identity.Original) []string {
	t.Helper()
	return drawn(t, drawKey, identity.Options{}, values...)
}

func of(c identity.Class, values ...string) []identity.Original {
	out := make([]identity.Original, len(values))
	for i, v := range values {
		out[i] = identity.Original{Class: c, Value: v}
	}
	return out
}

// sameShape holds when p has o's length, a letter of o's case where o has one, a digit where o has one, and
// o's byte elsewhere.
func sameShape(o, p string) bool {
	if len(o) != len(p) {
		return false
	}
	for i := range len(o) {
		a, b := o[i], p[i]
		switch {
		case a >= 'A' && a <= 'Z':
			if b < 'A' || b > 'Z' {
				return false
			}
		case a >= 'a' && a <= 'z':
			if b < 'a' || b > 'z' {
				return false
			}
		case a >= '0' && a <= '9':
			if b < '0' || b > '9' {
				return false
			}
		case a != b:
			return false
		}
	}
	return true
}

// sameHex holds when p has o's length and separators, a hex digit wherever o has one, and letters only in
// the case o's letters are written in.
func sameHex(o, p string) bool {
	if len(o) != len(p) {
		return false
	}
	isHex := func(c byte) bool { return strings.IndexByte("0123456789abcdefABCDEF", c) >= 0 }
	for i := range len(o) {
		if isHex(o[i]) != isHex(p[i]) || !isHex(o[i]) && o[i] != p[i] {
			return false
		}
	}
	lower, upper := strings.ContainsAny(o, "abcdef"), strings.ContainsAny(o, "ABCDEF")
	return (!lower || !strings.ContainsAny(p, "ABCDEF")) && (!upper || !strings.ContainsAny(p, "abcdef"))
}

// alike counts the places where a and b hold the same byte.
func alike(a, b string) int {
	n := 0
	for i := range min(len(a), len(b)) {
		if a[i] == b[i] {
			n++
		}
	}
	return n
}

// pairedWith is each of in with what stands at its place in out.
func pairedWith(in, out []string) map[string]string {
	m := map[string]string{}
	for i, v := range in {
		m[v] = out[i]
	}
	return m
}

func hexDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return r
		}
		return -1
	}, s)
}

var (
	hostForm   = regexp.MustCompile(`^host-[0-9a-f]{8}$`)
	fqdnForm   = regexp.MustCompile(`^host-[0-9a-f]{8}\.(dom-[0-9a-f]{8}\.invalid)$`)
	domainForm = regexp.MustCompile(`^dom-[0-9a-f]{8}\.invalid$`)
	userForm   = regexp.MustCompile(`^user-[0-9a-f]{8}$`)
	mailForm   = regexp.MustCompile(`^user-[0-9a-f]{8}@(dom-[0-9a-f]{8}\.invalid)$`)
)

// inPseudonymNets holds for an IPv4 address in 192.0.2.0/24 or 198.51.100.0/24.
func inPseudonymNets(a netip.Addr) bool {
	return netip.MustParsePrefix("192.0.2.0/24").Contains(a) || netip.MustParsePrefix("198.51.100.0/24").Contains(a)
}

// eui64 is the interface ID a MAC gives: the universal bit flipped and ff:fe in the middle.
func eui64(mac string) []byte {
	b, err := hex.DecodeString(hexDigits(mac))
	if err != nil || len(b) != 6 {
		return nil
	}
	return []byte{b[0] ^ 0x02, b[1], b[2], 0xff, 0xfe, b[3], b[4], b[5]}
}

func TestPseudonyms(t *testing.T) {
	t.Run("T-SAN-004", func(t *testing.T) {
		t.Run("a serial keeps its length, each character's class and case, and its other bytes", func(t *testing.T) {
			in := []string{"S-PLANTED-0001", "80000A2B03C4D5E6F7", "Ab3-x9Z_q.7", "UExBTlRFRC1MSUNFTlNFLVNJR05BVFVSRQ=="}
			for i, p := range plain(t, of(identity.Serial, in...)...) {
				if p == in[i] || !sameShape(in[i], p) {
					t.Errorf("serial %q became %q; want a different value of the same shape", in[i], p)
				}
			}
		})
		t.Run("a session identifier is rendered as a serial", func(t *testing.T) {
			p := plain(t, of(identity.Session, "PLANTEDSESSION01")...)[0]
			if p == "PLANTEDSESSION01" || !sameShape("PLANTEDSESSION01", p) {
				t.Errorf("session became %q", p)
			}
		})
		t.Run("a serial of 16 hex digits with a letter among them stays one, each letter in its case", func(t *testing.T) {
			in := of(identity.Serial, "0123456789abcdef", "ABCDEFABCDEFABC0", "00a0B0c0D0e0F001")
			for i, p := range plain(t, in...) {
				if p == in[i].Value || !sameShape(in[i].Value, p) || strings.Trim(p, "0123456789abcdefABCDEF") != "" {
					t.Errorf("%s became %q, want 16 hex digits of its shape", in[i].Value, p)
				}
			}
		})
		t.Run("one written with 0x keeps it before the pseudonym its digits have alone", func(t *testing.T) {
			for _, digits := range []string{"0123456789abcdef", "ABCDEFABCDEFABC0", "1234567890123456"} {
				bare := plain(t, of(identity.Serial, digits)...)[0]
				for _, x := range []string{"0x", "0X"} {
					if p := plain(t, of(identity.Serial, x+digits)...)[0]; p != x+bare {
						t.Errorf("%s became %q, want %q", x+digits, p, x+bare)
					}
					// A rule's prefix, with the 0x where the value has it.
					ruled := []identity.Original{{Class: identity.Serial, Value: digits, Prefix: digits[:4]},
						{Class: identity.Serial, Value: x + digits, Prefix: x + digits[:4]}}
					if p := plain(t, ruled...); !strings.HasPrefix(p[0], digits[:4]) || p[1] != x+p[0] {
						t.Errorf("under a rule's prefix, the two forms of %s became %q", digits, p)
					}
				}
			}
		})
		t.Run("one written with 0x that is drawn again keeps it too", func(t *testing.T) {
			v := of(identity.Serial, "0x0123456789abcdef")
			first := plain(t, v...)[0]
			o := identity.Options{Taken: func(_ identity.Class, p string) bool { return "0x"+p == first }}
			if p := drawn(t, drawKey, o, v...)[0]; p == first || !regexp.MustCompile(`^0x[0-9]{10}[a-f]{6}$`).MatchString(p) {
				t.Errorf("drawn again after %q, became %q, want 0x and 16 hex digits of its shape", first, p)
			}
		})
		t.Run("a GUID has one pseudonym in every spelling, that of its digits in a row and in lower case", func(t *testing.T) {
			// Drawn so before a GUID had one pseudonym: a capture sanitized then agrees with one sanitized now.
			const digits, want hwid.Digits = "02005e0400a1b2c3", "99248a3581a8a3c8"
			var spellings []string
			for _, v := range guidSpellings {
				spellings = append(spellings, digits.WriteAs(v))
			}
			for v, p := range pairedWith(spellings, plain(t, of(identity.Serial, spellings...)...)) {
				if alone := plain(t, of(identity.Serial, v)...)[0]; alone != want.WriteAs(v) || p != alone {
					t.Errorf("%s became %q, and beside the others %q, want %s in its notation", v, alone, p, want)
				}
			}
		})
		t.Run("one of digits alone is the serial number of them, as a text and as a number", func(t *testing.T) {
			got := plain(t, append(of(identity.Serial, "1234:5678:9012:3456", "1234567890123456"),
				identity.Original{Class: identity.Serial, Value: "1234567890123456", Number: true})...)
			if want := []string{"6390:1092:5101:8844", "6390109251018844", "6390109251018844"}; !slices.Equal(got, want) {
				t.Errorf("became %q, want %q", got, want)
			}
		})
		t.Run("a number with an exponent is no GUID", func(t *testing.T) {
			v := identity.Original{Class: identity.Serial, Value: "1234567890123e45", Number: true}
			if p := plain(t, v)[0]; !regexp.MustCompile(`^[0-9]{13}e45$`).MatchString(p) || p == v.Value {
				t.Errorf("%s became %q, want another number of its exponent", v.Value, p)
			}
		})
		t.Run("a GUID drawn again stays one in every spelling, and hex", func(t *testing.T) {
			var asked []string
			o := identity.Options{Reported: func(string) bool { return true },
				Taken: func(c identity.Class, p string) bool {
					if c != identity.Serial {
						return false
					}
					asked = append(asked, p)
					return len(asked) < 12
				}}
			got := drawn(t, drawKey, o, of(identity.Serial, guidSpellings...)...)
			d := hwid.Read(got[0])
			if first := plain(t, of(identity.Serial, guidDigits)...)[0]; d == "" || string(d) == first || asked[0] != first {
				t.Fatalf("became %q after %q was taken, want other digits, asked for as digits", got[0], asked)
			}
			for v, p := range pairedWith(guidSpellings, got) {
				if p != d.WriteAs(v) {
					t.Errorf("%s became %q, want %s in its notation", v, p, d)
				}
			}
		})
		t.Run("whether one is held elsewhere is asked of its digits, whatever its spelling", func(t *testing.T) {
			want := "serial " + plain(t, of(identity.Serial, guidDigits)...)[0]
			for _, v := range guidSpellings {
				var asked []string
				drawn(t, drawKey, identity.Options{Taken: func(c identity.Class, p string) bool {
					if c == identity.Serial {
						asked = append(asked, string(c)+" "+p)
					}
					return false
				}}, of(identity.Serial, v)...)
				if !slices.Equal(asked, []string{want}) {
					t.Errorf("of %s, asked %q, want its 16 digits once", v, asked)
				}
			}
		})
		t.Run("no GUID becomes another of the run, whatever the spelling of either", func(t *testing.T) {
			taken := plain(t, of(identity.Serial, "0123456789abcdef")...)[0]
			in := of(identity.Serial, "0123456789abcdef", "0x"+hwid.Digits(taken).WriteAs("0000:0000:0000:0000"))
			if p := plain(t, in...)[0]; p == taken || hwid.Read(p) == "" {
				t.Errorf("a GUID became %q, want one that is no original", p)
			}
		})
		t.Run("a prefix that a GUID lacks is drawn from as it is written", func(t *testing.T) {
			p := plain(t, identity.Original{Class: identity.Serial, Value: "02005e0400a1b2c3", Prefix: "SN-ab"})[0]
			if want := "09719e7022d5f1b0"; p != want { // as before a GUID had one pseudonym
				t.Errorf("became %q, want %q", p, want)
			}
		})
		t.Run("a rule's prefix is kept in every spelling, and only with a rule", func(t *testing.T) {
			got := plain(t, identity.Original{Class: identity.Serial, Value: guidDigits},
				identity.Original{Class: identity.Serial, Value: guidDigits, Prefix: "02005e0300a1"},
				identity.Original{Class: identity.Serial, Value: "0x0200:5E03:00A1:B2C3", Prefix: "0x0200:5E03:00A1"})
			bare, p := got[1], got[2]
			if strings.HasPrefix(got[0], "02005e0300a1") {
				t.Errorf("without a rule, became %q", got[0])
			}
			if !strings.HasPrefix(bare, "02005e0300a1") || bare == guidDigits ||
				p != hwid.Digits(bare).WriteAs("0x0200:5E03:00A1:B2C3") {
				t.Errorf("became %q and %q, want one that starts 02005e0300a1", bare, p)
			}
		})
		t.Run("no other value is drawn as one of 16 hex digits is", func(t *testing.T) {
			// Drawn before any value stayed hex: a capture sanitized then is told from one sanitized now by nothing else.
			for _, c := range []struct {
				v    identity.Original
				want string
			}{
				{identity.Original{Class: identity.Serial, Value: "1234567890123456"}, "6390109251018844"},
				{identity.Original{Class: identity.Serial, Value: "0123456789abcde"}, "0449440581hhwhd"},
				{identity.Original{Class: identity.Serial, Value: "0123456789abcdef0"}, "0995403379skctaj8"},
				{identity.Original{Class: identity.Serial, Value: "0123456789abcdeg"}, "8328352135enfdhn"},
				{identity.Original{Class: identity.Serial, Value: "0x0123456789abcde"}, "7b6963992814gjslv"},
				{identity.Original{Class: identity.Serial, Value: "0x0123456789abcdef0"}, "2k6449426891aizgyq5"},
				{identity.Original{Class: identity.Serial, Value: "0x0123456789abcdeg"}, "6u7884939626tuqgwh"},
				{identity.Original{Class: identity.Serial, Value: "1x0123456789abcdef"}, "1t6225218575wzibyr"},
				{identity.Original{Class: identity.Session, Value: "0x0123456789abcdef"}, "1s9042803019zlyqoo"},
				{identity.Original{Class: identity.Name, Value: "0x0123456789abcdef", Shaped: true}, "8a1488865955ftzosh"},
				{identity.Original{Class: identity.Session, Value: "0123456789abcdef"}, "9367753268hretfx"},
				{identity.Original{Class: identity.Name, Value: "0123456789abcdef", Shaped: true}, "6995102447itgbfu"},
			} {
				if p := plain(t, c.v)[0]; p != c.want {
					t.Errorf("the %s %s became %q, want %q", c.v.Class, c.v.Value, p, c.want)
				}
			}
		})
		t.Run("a pseudonym an earlier run gave 16 hex digits is held, and one it did not give is not", func(t *testing.T) {
			for _, c := range []struct{ value, before, never string }{
				{"0123456789abcdef", "1738121864joxdjd", "1738121864joxdjx"},
				{"0x0123456789abcdef", "6z2035911761kbkzvo", "6z2035911761kbkzvx"},
				{"naa.5000c500a1b2c3d4", "nzx.5228l862q4n6f8d1", "nzx.5228l862q4n6f8dx"},
				{"4f:01:9b:5a:02:c4:5b:6c", "o3:h7:i2:o1:uf:ma:t9:yb", "o3:h7:i2:o1:uf:ma:t9:yx"},
				// Hex, and another in each spelling, as each was before a GUID had one.
				{"02:00:5e:03:00:a1:b2:c3", "5a:5a:5a:5a:87:47:9c:53", "5a:5a:5a:5a:87:47:9c:54"},
				{"02005E0300A1B2C3", "17014F3721C9F7C5", "17014F3721C9F7C6"},
				{"0200:5e03:00a1:b2c3", "5044:7f97:04f5:d6l4", "5044:7f97:04f5:d6l5"},
			} {
				v := of(identity.Serial, c.value)
				held := func(p string) identity.Options { return identity.Options{Held: map[string]string{c.value: p}} }
				if p := drawn(t, drawKey, held(c.before), v...)[0]; p != c.before {
					t.Errorf("%s became %q, want the %q it had", c.value, p, c.before)
				}
				if p := drawn(t, drawKey, held(c.never), v...)[0]; p != plain(t, v...)[0] {
					t.Errorf("a pseudonym this key never drew was held: %q", p)
				}
			}
		})
		t.Run("a rule's prefix is not kept on a value that lacks it", func(t *testing.T) {
			p := plain(t, identity.Original{Class: identity.Serial, Value: "WXYZ-1234", Prefix: "ABCD-"})[0]
			if !sameShape("WXYZ-1234", p) || strings.HasPrefix(p, "WXYZ") || strings.HasPrefix(p, "ABCD") {
				t.Errorf("WXYZ-1234 under the prefix ABCD- became %q", p)
			}
		})
		t.Run("a long serial draws from a stream that does not repeat", func(t *testing.T) {
			in := strings.Repeat("A", 96)
			p := plain(t, of(identity.Serial, in)...)[0]
			for k := 1; k <= 48; k++ {
				if p[k:] == p[:len(p)-k] {
					t.Fatalf("a 96-letter serial became %q, which repeats every %d letters", p, k)
				}
			}
		})
		t.Run("hex digits that something stands before or between stay hex, in the original's case", func(t *testing.T) {
			for _, c := range []struct{ value, want string }{
				{"00:01:00:01:2C:3D:4E:5F:02:00:00:A1:B2:C4", `^5A:5A:5A:5A(:[0-9A-F]{2}){10}$`},
				{"00-01-00-01-2c-3d-4e-5f-02", `^5a-5a-5a-5a(-[0-9a-f]{2}){5}$`},
				{"4f:01:9b:5a:02:c4", `^5a:5a:5a:5a(:[0-9a-f]{2}){2}$`}, {"4f:9b:5c", `^[0-9a-f]{2}(:[0-9a-f]{2}){2}$`},
				{"naa.5000c500a1b2c3d4", `^naa\.5a5a5a5a[0-9a-f]{8}$`}, {"eui.0025385B71B0F1C2", `^eui\.5A5A5A5A[0-9A-F]{8}$`},
				{"naa.6000c500a1b2c3d46000c500a1b2c3d4", `^naa\.5a5a5a5a[0-9a-f]{24}$`},
				{"wwn-0x5000c500a1b2c3d4", `^wwn-0x5a5a5a5a[0-9a-f]{8}$`},
			} {
				if p := plain(t, of(identity.Serial, c.value)...)[0]; !regexp.MustCompile(c.want).MatchString(p) || p == c.value {
					t.Errorf("%s became %q, want it as %s", c.value, p, c.want)
				}
			}
		})
		t.Run("what only resembles such a form is drawn as any serial", func(t *testing.T) {
			for _, c := range []struct{ value, want string }{
				{"AB-CD-EF", "YC-JR-GK"}, {"naa.5000c500a1b2c3d", "ujs.3622d924b4q7v2q"},
				{"eui-0025385b71b0f1c2", "cge-8419977j43x4z2n9"}} {
				if p := plain(t, of(identity.Serial, c.value)...)[0]; p != c.want {
					t.Errorf("%s became %q, want %q", c.value, p, c.want)
				}
			}
		})
		t.Run("a digit-only MAC or UUID takes its pseudonym in lower case; a zero UUID is kept", func(t *testing.T) {
			in := []string{"02:00:00:11:22:33", "38947555-7742-3448-3784-823347823834", "00000000-0000-0000-0000-000000000000",
				"FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF"}
			got := plain(t, identity.Original{Class: identity.MAC, Value: in[0]},
				identity.Original{Class: identity.UUID, Value: in[1]}, identity.Original{Class: identity.UUID, Value: in[2]},
				identity.Original{Class: identity.UUID, Value: in[3]})
			for i := range 2 {
				if got[i] != strings.ToLower(got[i]) || got[i] == in[i] || !sameHex(in[i], got[i]) {
					t.Errorf("%q became %q; want a pseudonym in lower case", in[i], got[i])
				}
			}
			if got[2] != in[2] || got[3] != in[3] {
				t.Errorf("zero and all-F UUIDs became %q and %q; want them kept", got[2], got[3])
			}
		})
		t.Run("a rule's prefix is kept, and only with a rule", func(t *testing.T) {
			got := drawn(t, drawKey, identity.Options{},
				identity.Original{Class: identity.Serial, Value: "TC-99112", Prefix: "TC-"},
				identity.Original{Class: identity.Serial, Value: "TC-99113"})
			if !strings.HasPrefix(got[0], "TC-") || !sameShape("TC-99112", got[0]) || got[0] == "TC-99112" {
				t.Errorf("with the prefix TC-: %q", got[0])
			}
			if !sameShape("TC-99113", got[1]) || got[1] == "TC-99113" {
				t.Errorf("without a prefix: %q", got[1])
			}
		})
		t.Run("a UUID starts 5a5a5a5a and keeps its version, its variant, its notation and its case", func(t *testing.T) {
			in := []string{"0D4C2B1A-7E6F-4A5B-9C8D-1E2F3A4B5C6D", "9a8b7c6d5e4f4a3b8c2d1e0f9a8b7c6d",
				"5f1a6c3e-9b2d-1e7f-ca01-c2d3e4f5a6b7"}
			got := plain(t, of(identity.UUID, in...)...)
			for i, p := range got {
				o, pd := hexDigits(in[i]), hexDigits(p)
				if !sameHex(in[i], p) || len(pd) != 32 || !strings.EqualFold(pd[:8], "5a5a5a5a") {
					t.Errorf("uuid %q became %q; want its notation with 5a5a5a5a first", in[i], p)
					continue
				}
				if pd[12] != o[12] {
					t.Errorf("uuid %q became %q; the version nibble changed", in[i], p)
				}
				ov, pv := hexNibble(o[16]), hexNibble(pd[16])
				if ov&0xc != pv&0xc {
					t.Errorf("uuid %q became %q; the variant bits changed", in[i], p)
				}
				if pd == o {
					t.Errorf("uuid %q kept its value", in[i])
				}
			}
		})
		t.Run("a marked hex run keeps its length and the case of the original at each place", func(t *testing.T) {
			const mixed = "9aBc1D2e3F4a5B6c7D8e9F0a1B2c3D4e5F6a7B8c"
			lower, upper := strings.ToLower(mixed), strings.ToUpper(mixed)
			draw := func(o string) string {
				return plain(t, identity.Original{Class: identity.Serial, Value: o, Shaped: true})[0]
			}
			for _, o := range []string{mixed, lower, upper} {
				p := draw(o)
				if len(p) != len(o) || !strings.EqualFold(p[:8], "5a5a5a5a") ||
					strings.Trim(strings.ToLower(p), "0123456789abcdef") != "" {
					t.Fatalf("%q became %q; want hex of its length starting 5a5a5a5a", o, p)
				}
				for i := range o {
					c := p[i]
					switch {
					case c < 'A' || c > 'F' && c < 'a' || c > 'f':
					case o[i] >= 'A' && o[i] <= 'F' && c > 'F', o[i] >= 'a' && o[i] <= 'f' && c < 'a':
						t.Errorf("%q became %q; place %d is %q, the original's letter has the other case", o, p, i, c)
					case o[i] <= '9' && (o == upper) != (c <= 'F'):
						t.Errorf("%q became %q; place %d is %q, a digit's place takes the case the letters share", o, p, i, c)
					}
				}
			}
			if p := draw(mixed); strings.ToLower(p) == p || strings.ToUpper(p) == p {
				t.Errorf("a mixed-case original became %q; want letters of both cases", p)
			}
			if p := draw(lower); strings.ToLower(p) != p {
				t.Errorf("an all-lower original became %q; want all lower", p)
			}
		})
		t.Run("one UUID in two notations has one pseudonym", func(t *testing.T) {
			got := plain(t, of(identity.UUID, "0D4C2B1A-7E6F-4A5B-9C8D-1E2F3A4B5C6D", "0d4c2b1a7e6f4a5b9c8d1e2f3a4b5c6d")...)
			if !strings.EqualFold(hexDigits(got[0]), hexDigits(got[1])) {
				t.Errorf("one UUID gave %q and %q", got[0], got[1])
			}
		})
		t.Run("a MAC keeps its OUI, gets 5A as its fourth octet, and keeps each notation and case", func(t *testing.T) {
			in := []string{"02:00:00:A1:B2:C3", "02-00-00-a1-b2-c3", "0200.00A1.B2C3", "020000a1b2c3"}
			got := plain(t, of(identity.MAC, in...)...)
			for i, p := range got {
				d := hexDigits(p)
				if !sameHex(in[i], p) || !strings.EqualFold(d[:6], "020000") || !strings.EqualFold(d[6:8], "5a") ||
					strings.EqualFold(d, "020000a1b2c3") {
					t.Errorf("mac %q became %q", in[i], p)
				}
				if !strings.EqualFold(d, hexDigits(got[0])) {
					t.Errorf("mac %q became %q, another MAC than %q", in[i], p, got[0])
				}
			}
		})
		t.Run("with the flag, a MAC's OUI becomes 02:5A:5A", func(t *testing.T) {
			p := drawn(t, drawKey, identity.Options{ReplaceOUI: true}, of(identity.MAC, "12:44:6A:3B:04:11")...)[0]
			if !sameHex("12:44:6A:3B:04:11", p) || !strings.HasPrefix(p, "02:5A:5A:5A:") {
				t.Errorf("mac with the OUI replaced became %q", p)
			}
		})
		t.Run("IPv4 addresses of one /24 share a pseudonymous /24 in the reserved networks", func(t *testing.T) {
			in := []string{"203.0.113.17", "203.0.113.254", "10.9.8.7", "10.9.8.0", "10.9.8.255"}
			got := plain(t, of(identity.IP, in...)...)
			addrs := make([]netip.Addr, len(got))
			for i, p := range got {
				a, err := netip.ParseAddr(p)
				if err != nil || !a.Is4() || !inPseudonymNets(a) {
					t.Fatalf("ip %q became %q; want an address in 192.0.2.0/24 or 198.51.100.0/24", in[i], p)
				}
				addrs[i] = a
			}
			net := func(a netip.Addr) netip.Prefix { return netip.PrefixFrom(a, 24).Masked() }
			if net(addrs[0]) != net(addrs[1]) || net(addrs[2]) != net(addrs[3]) || net(addrs[2]) != net(addrs[4]) {
				t.Errorf("%q: addresses that shared a /24 no longer do", got)
			}
			for i, a := range addrs[:3] {
				if last := a.As4()[3]; last == 0 || last == 255 {
					t.Errorf("ip %q became %q; want a last octet from 1 to 254", in[i], got[i])
				}
			}
			if addrs[0] == addrs[1] {
				t.Errorf("two addresses became one, %q", got[0])
			}
			if addrs[3].As4()[3] != 0 || addrs[4].As4()[3] != 255 {
				t.Errorf("10.9.8.0 and 10.9.8.255 became %q and %q; want their last octets kept", got[3], got[4])
			}
		})
		t.Run("508 IPv4 addresses fit, distinct; a 509th is refused", func(t *testing.T) {
			var in []string
			for n := 1; n <= 254; n++ {
				in = append(in, fmt.Sprintf("10.0.0.%d", n), fmt.Sprintf("10.0.1.%d", n))
			}
			got := plain(t, of(identity.IP, in...)...)
			seen := map[string]bool{}
			for i, p := range got {
				a, err := netip.ParseAddr(p)
				if err != nil || !inPseudonymNets(a) || seen[p] || a.As4()[3] == 0 || a.As4()[3] == 255 {
					t.Fatalf("ip %q became %q; want a distinct address in the reserved networks, last octet 1 to 254", in[i], p)
				}
				seen[p] = true
			}
			more := of(identity.IP, append(in, "10.0.2.1")...)
			if _, err := identity.Pseudonyms(drawKey, more, identity.Options{}); err == nil {
				t.Error("509 IPv4 addresses were drawn; want a refusal")
			}
		})
		t.Run("IPv6 goes into 2001:db8::/33, keeps a shared /64 and a prefix length, in RFC 5952 form", func(t *testing.T) {
			in := []string{"2001:db8:8000::17", "2001:DB8:8000:0:0:0:0:18", "2001:db8:8000::17/64", "fe80::1ec1:deff:fe6f:1e24"}
			got := plain(t, of(identity.IP, in...)...)
			reserved := netip.MustParsePrefix("2001:db8::/33")
			var addrs []netip.Addr
			for i, p := range got {
				text, bits, cut := strings.Cut(p, "/")
				a, err := netip.ParseAddr(text)
				if err != nil || !a.Is6() || !reserved.Contains(a) || a.String() != text {
					t.Fatalf("ip %q became %q; want an RFC 5952 address in 2001:db8::/33", in[i], p)
				}
				if cut != strings.Contains(in[i], "/") || cut && bits != "64" {
					t.Errorf("ip %q became %q; want its prefix length kept", in[i], p)
				}
				addrs = append(addrs, a)
			}
			if netip.PrefixFrom(addrs[0], 64).Masked() != netip.PrefixFrom(addrs[1], 64).Masked() || addrs[0] == addrs[1] {
				t.Errorf("%q and %q: two addresses of one /64 must stay two, in one /64", got[0], got[1])
			}
			if addrs[2] != addrs[0] {
				t.Errorf("%q with a prefix length became %q, without it %q; want one pseudonym", in[2], got[2], got[0])
			}
			inside := of(identity.IP, "2001:db8:1234:5678::1")
			x, y := plain(t, inside...)[0], drawn(t, otherKey, identity.Options{}, inside...)[0]
			px, py := netip.PrefixFrom(netip.MustParseAddr(x), 64).Masked(), netip.PrefixFrom(netip.MustParseAddr(y), 64).Masked()
			if px == netip.MustParsePrefix("2001:db8:1234:5678::/64") || px == py {
				t.Errorf("2001:db8:1234:5678::1 became %q under one key and %q under another; want another /64 each", x, y)
			}
		})
		t.Run("an IPv4-mapped IPv6 address is its IPv4 address", func(t *testing.T) {
			got := plain(t, of(identity.IP, "203.0.113.17", "::ffff:203.0.113.17")...)
			if a, err := netip.ParseAddr(got[1]); err != nil || a.Unmap().String() != got[0] {
				t.Errorf("::ffff:203.0.113.17 became %q, 203.0.113.17 %q; want one pseudonym", got[1], got[0])
			}
		})
		t.Run("addresses of many /24s use both reserved networks", func(t *testing.T) {
			var in []string
			for n := range 20 {
				in = append(in, fmt.Sprintf("10.%d.0.1", n))
			}
			nets := map[string]bool{}
			for _, p := range plain(t, of(identity.IP, in...)...) {
				nets[p[:strings.LastIndex(p, ".")]] = true
			}
			if len(nets) != 2 {
				t.Errorf("20 networks drew into %v; want both reserved networks", nets)
			}
		})
		t.Run("an EUI-64 interface ID is rebuilt from its MAC's pseudonym", func(t *testing.T) {
			got := plain(t, identity.Original{Class: identity.MAC, Value: "02:00:00:A1:B2:C3"},
				identity.Original{Class: identity.IP, Value: "2001:db8:8000::ff:fea1:b2c3"})
			a, err := netip.ParseAddr(got[1])
			if err != nil {
				t.Fatalf("the address became %q", got[1])
			}
			b := a.As16()
			if want := eui64(got[0]); want == nil || string(b[8:]) != string(want) {
				t.Errorf("the address became %q, the MAC %q; want the interface ID the MAC's pseudonym gives", got[1], got[0])
			}
		})
		t.Run("an EUI-64 address of a collected MAC has one pseudonym, whichever form comes first", func(t *testing.T) {
			const bare, long = "2001:db8:8000::ff:fea1:b2c3", "2001:db8:8000::ff:fea1:b2c3/64"
			mac := identity.Original{Class: identity.MAC, Value: "02:00:00:A1:B2:C3"}
			for _, in := range [][]string{{bare, long, bare}, {long, bare, long}} {
				got := plain(t, append(of(identity.IP, in...), mac)...)
				first, _, _ := strings.Cut(got[0], "/")
				a, err := netip.ParseAddr(first)
				if err != nil {
					t.Fatalf("%q became %q", in[0], got[0])
				}
				if b := a.As16(); string(b[8:]) != string(eui64(got[3])) {
					t.Errorf("%q became %q, the MAC %q; want the interface ID the MAC's pseudonym gives", in[0], got[0], got[3])
				}
				for i, p := range got[:3] {
					if want := strings.Replace(in[i], bare, first, 1); p != want {
						t.Errorf("%q, after %q, became %q; want %q", in[i], in[:i], p, want)
					}
				}
			}
		})
		t.Run("zero, loopback, broadcast and multicast addresses and masks are kept", func(t *testing.T) {
			in := []string{"0.0.0.0", "127.0.0.1", "255.255.255.255", "224.0.0.251", "255.255.252.0", "::", "::1", "ff02::1"}
			for i, p := range plain(t, of(identity.IP, in...)...) {
				if p != in[i] {
					t.Errorf("ip %q became %q; want it kept", in[i], p)
				}
			}
		})
		t.Run("a name without a dot is a host, with dots a host under a shared .invalid domain", func(t *testing.T) {
			got := plain(t, append(of(identity.Name, "plantedhost", "bmc-planted.example",
				"other.example", "BMC-Planted.Example."), identity.Original{Class: identity.Name, Value: "example",
				Domain: true})...)
			if !hostForm.MatchString(got[0]) {
				t.Errorf("plantedhost became %q", got[0])
			}
			a, b := fqdnForm.FindStringSubmatch(got[1]), fqdnForm.FindStringSubmatch(got[2])
			if a == nil || b == nil || a[1] != b[1] || got[1] == got[2] {
				t.Errorf("bmc-planted.example and other.example became %q and %q; want two hosts of one domain",
					got[1], got[2])
			}
			if got[3] != got[1]+"." {
				t.Errorf("the same name in mixed case with a trailing dot became %q, want %q", got[3], got[1]+".")
			}
			if !domainForm.MatchString(got[4]) || a != nil && got[4] != a[1] {
				t.Errorf("the domain example became %q; want the domain its hosts share", got[4])
			}
		})
		t.Run("an e-mail address is a name: a user at its domain's pseudonym under .invalid", func(t *testing.T) {
			got := plain(t, of(identity.Name, "ops@planted-mail.example",
				"bmc.planted-mail.example", "Ops@Planted-Mail.Example")...)
			mail, host := mailForm.FindStringSubmatch(got[0]), fqdnForm.FindStringSubmatch(got[1])
			if mail == nil || host == nil || mail[1] != host[1] {
				t.Errorf("ops@planted-mail.example became %q beside the host %q; want user-<hex>@ the domain they share",
					got[0], got[1])
			}
			if !strings.EqualFold(got[2], got[0]) {
				t.Errorf("the same address in capitals became %q, want %q", got[2], got[0])
			}
		})
		t.Run("an account becomes user- and 8 hex digits; a secret is blanked with its length", func(t *testing.T) {
			got := plain(t, identity.Original{Class: identity.Account, Value: "planted-operator"},
				identity.Original{Class: identity.Secret, Value: "hunter2-planted"})
			if !userForm.MatchString(got[0]) {
				t.Errorf("account became %q", got[0])
			}
			if got[1] != "<redacted:15>" {
				t.Errorf("secret became %q, want <redacted:15>", got[1])
			}
		})
		t.Run("a certificate is regenerated: Ed25519, its subject shape pseudonymised, its validity kept", func(t *testing.T) {
			block, der := certificate(t)
			orig, err := x509.ParseCertificate(der)
			if err != nil {
				t.Fatal(err)
			}
			got := plain(t, identity.Original{Class: identity.Cert, Value: block},
				identity.Original{Class: identity.Name, Value: "bmc-planted.example"})
			p, _ := pem.Decode([]byte(got[0]))
			if p == nil || p.Type != "CERTIFICATE" {
				t.Fatalf("the certificate became %q; want one PEM certificate", got[0])
			}
			c, err := x509.ParseCertificate(p.Bytes)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := c.PublicKey.(ed25519.PublicKey); !ok || c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate,
				c.Signature) != nil || c.IsCA {
				t.Errorf("the certificate is not a self-signed Ed25519 one, or is a CA")
			}
			if c.Subject.CommonName != got[1] || c.Issuer.CommonName != got[1] ||
				len(c.Subject.Names) != len(orig.Subject.Names) {
				t.Errorf("subject %q, issuer %q; want the common name's pseudonym %q alone", c.Subject, c.Issuer, got[1])
			}
			if !c.NotBefore.Equal(orig.NotBefore) || !c.NotAfter.Equal(orig.NotAfter) {
				t.Errorf("validity %v to %v; want the original's", c.NotBefore, c.NotAfter)
			}
			if string(p.Bytes) == string(der) || c.SerialNumber.Cmp(orig.SerialNumber) == 0 {
				t.Error("the certificate or its serial was kept")
			}
			other, _ := certificateOf(t, "plantedcn", 3)
			two := plain(t, identity.Original{Class: identity.Cert, Value: block},
				identity.Original{Class: identity.Cert, Value: other})
			b0, _ := pem.Decode([]byte(two[0]))
			b1, _ := pem.Decode([]byte(two[1]))
			c0, err0 := x509.ParseCertificate(b0.Bytes)
			c1, err1 := x509.ParseCertificate(b1.Bytes)
			if err0 != nil || err1 != nil {
				t.Fatal("a regenerated certificate does not parse")
			}
			if k0, _ := c0.PublicKey.(ed25519.PublicKey); k0.Equal(c1.PublicKey) {
				t.Error("two certificates were regenerated with one key")
			}
			if !regexp.MustCompile(`^host-[0-9a-f]{8}\.invalid$`).MatchString(c1.Subject.CommonName) {
				t.Errorf("the common name plantedcn became %q; want a host under .invalid", c1.Subject.CommonName)
			}
			again := plain(t, identity.Original{Class: identity.Cert, Value: block},
				identity.Original{Class: identity.Name, Value: "bmc-planted.example"})
			if again[0] != got[0] {
				t.Error("one key regenerated the certificate twice differently")
			}
		})
		t.Run("timestamps are kept unless shifted, then shifted in their own layout", func(t *testing.T) {
			in := []string{"2026-03-14T15:09:26Z", "2026-03-14T15:09:26+01:00"}
			if got := plain(t, of(identity.Timestamp, in...)...); !slices.Equal(got, in) {
				t.Errorf("unshifted timestamps became %q", got)
			}
			in = append(in, "2026-03-14T15:09:26.123+01:00", "2026-03-14T15:09:26.5Z")
			got := drawn(t, drawKey, identity.Options{TimeShift: 90 * time.Minute}, of(identity.Timestamp, in...)...)
			want := []string{"2026-03-14T16:39:26Z", "2026-03-14T16:39:26+01:00", "2026-03-14T16:39:26.123+01:00",
				"2026-03-14T16:39:26.5Z"}
			if !slices.Equal(got, want) {
				t.Errorf("timestamps shifted 90m became %q, want %q", got, want)
			}
		})
		t.Run("a date and an epoch shift in their own form; any other form, or one shifted out of range, is kept",
			func(t *testing.T) {
				shift := identity.Options{TimeShift: 1000 * time.Hour}
				for _, c := range []struct {
					o    identity.Original
					want string
				}{
					{identity.Original{Class: identity.Timestamp, Value: "2021-03-04"}, "2021-04-14"},
					{identity.Original{Class: identity.Timestamp, Value: "1614834367", Number: true}, "1618434367"},
					{identity.Original{Class: identity.Timestamp, Value: "1614834367123", Number: true}, "1618434367123"},
					{identity.Original{Class: identity.Timestamp, Value: "1614834367.5", Number: true}, "1618434367.5"},
					{identity.Original{Class: identity.Timestamp, Value: "-5", Number: true}, "-5"},
					{identity.Original{Class: identity.Timestamp, Value: "2021-03-04T05:06:07"}, "2021-04-14T21:06:07"},
					{identity.Original{Class: identity.Timestamp, Value: "20210304"}, "20210304"},
					{identity.Original{Class: identity.Timestamp, Value: "2021-02-30"}, "2021-02-30"},
					{identity.Original{Class: identity.Timestamp, Value: "9999-12-31T23:59:59Z"}, "9999-12-31T23:59:59Z"},
					{identity.Original{Class: identity.Timestamp, Value: "9999-12-31"}, "9999-12-31"},
					{identity.Original{Class: identity.Timestamp, Value: "1970-01-01T01:00:00+01:00"},
						"1970-01-01T01:00:00+01:00"},
					{identity.Original{Class: identity.Timestamp, Value: "0001-01-01T00:00:00Z"}, "0001-01-01T00:00:00Z"},
					{identity.Original{Class: identity.Timestamp, Value: "1970-01-01T00:12:00Z"}, "1970-01-01T00:12:00Z"},
				} {
					if got := drawn(t, drawKey, shift, c.o); got[0] != c.want {
						t.Errorf("%q shifted 1000h became %q, want %q", c.o.Value, got[0], c.want)
					}
					if got := plain(t, c.o); got[0] != c.o.Value {
						t.Errorf("%q unshifted became %q", c.o.Value, got[0])
					}
				}
			})
		t.Run("one key draws one pseudonym each time; another key another", func(t *testing.T) {
			a := plain(t, of(identity.Serial, "S-PLANTED-0001")...)
			b := plain(t, of(identity.Serial, "S-PLANTED-0001")...)
			c := drawn(t, otherKey, identity.Options{}, of(identity.Serial, "S-PLANTED-0001")...)
			if a[0] != b[0] || a[0] == c[0] {
				t.Errorf("one key gave %q and %q, another %q", a[0], b[0], c[0])
			}
		})
		t.Run("no part of an original survives, near originals diverge, another key draws another", func(t *testing.T) {
			block, _ := certificate(t)
			values := []identity.Original{
				{Class: identity.Serial, Value: "S-PLANTED-0001"}, {Class: identity.Serial, Value: "S-PLANTED-0002"},
				{Class: identity.Session, Value: "PLANTEDSESSION01"},
				{Class: identity.UUID, Value: "5f1a6c3e-9b2d-4e7f-8a01-c2d3e4f5a6b7"},
				{Class: identity.MAC, Value: "02:00:00:A1:B2:C3"},
				{Class: identity.IP, Value: "2001:db8:8000::17"},
				{Class: identity.Name, Value: "plantedhost"},
				{Class: identity.Name, Value: "ops@planted-mail.example"},
				{Class: identity.Account, Value: "planted-operator"},
				{Class: identity.Cert, Value: block},
			}
			a, b := plain(t, values...), drawn(t, otherKey, identity.Options{}, values...)
			for i, v := range values {
				if a[i] == b[i] {
					t.Errorf("%s %q: two keys drew %q", v.Class, v.Value, a[i])
				}
			}
			if a[0][:13] == a[1][:13] {
				t.Errorf("S-PLANTED-0001 and -0002 became %q and %q, alike but for the last character", a[0], a[1])
			}
			if o, p := hexDigits(values[3].Value), hexDigits(a[3]); alike(o[8:], strings.ToLower(p[8:])) > 12 {
				t.Errorf("uuid %q became %q, keeping most of its digits after the first group", values[3].Value, a[3])
			}
			if strings.EqualFold(hexDigits(a[4])[8:], "b2c3") {
				t.Errorf("mac became %q, keeping its last two octets", a[4])
			}
			iid := func(a netip.Addr) [8]byte { b := a.As16(); return [8]byte(b[8:]) }
			if p, err := netip.ParseAddr(a[5]); err != nil || iid(p) == iid(netip.MustParseAddr("2001:db8:8000::17")) {
				t.Errorf("2001:db8:8000::17 became %q, keeping its interface ID", a[5])
			}
			for _, i := range []int{6, 8} {
				if own := hex.EncodeToString([]byte(values[i].Value))[:8]; strings.Contains(a[i], own) {
					t.Errorf("%q became %q, whose hex is the original's own", values[i].Value, a[i])
				}
			}
			var addrs []string
			for n := 1; n <= 20; n++ {
				addrs = append(addrs, fmt.Sprintf("203.0.113.%d", n))
			}
			x, y := plain(t, of(identity.IP, addrs...)...), drawn(t, otherKey, identity.Options{}, of(identity.IP, addrs...)...)
			kept, same := 0, 0
			for n := range addrs {
				if strings.HasSuffix(x[n], fmt.Sprintf(".%d", n+1)) {
					kept++
				}
				if x[n] == y[n] {
					same++
				}
			}
			if kept > 3 || same > 3 {
				t.Errorf("of 20 addresses, %d kept their last octet and %d drew alike under two keys", kept, same)
			}
		})
		t.Run("a draw equal to a collected original or an earlier pseudonym is drawn again", func(t *testing.T) {
			first := plain(t, of(identity.Serial, "PLNT-7731")...)[0]
			got := plain(t, of(identity.Serial, "PLNT-7731", first)...)
			if got[0] == first || got[0] == got[1] || got[1] == first {
				t.Errorf("PLNT-7731 drew %q alone; beside an original equal to that draw: %q", first, got)
			}
			// 400 values among 10^4 cannot all draw apart on the first try.
			var in []string
			for n := range 400 {
				in = append(in, fmt.Sprintf("%04d", n))
			}
			originals := map[string]bool{}
			for _, v := range in {
				originals[v] = true
			}
			seen := map[string]bool{}
			for i, p := range plain(t, of(identity.Serial, in...)...) {
				if !sameShape(in[i], p) || seen[p] || originals[p] {
					t.Fatalf("serial %q became %q; want four digits equal to no original and no other pseudonym", in[i], p)
				}
				seen[p] = true
			}
		})
		hostileDraws(t)
	})
}

func hexNibble(c byte) byte {
	b, _ := hex.DecodeString("0" + string(c))
	if len(b) != 1 {
		return 0xff
	}
	return b[0]
}

// hostileDraws holds the draws hostile values reach: addresses read one way, messages length-prefixed, letters of any script,
// redraws the scan asks for and the networks' and classes' room.
func hostileDraws(t *testing.T) {
	t.Run("an address takes a prefix length of one to three digits within its bits, nothing else", func(t *testing.T) {
		for v, want := range map[string]string{"10.1.2.3/8": "/8", "10.1.2.3/08": "/08", "fd00::1/64": "/64",
			"10.1.2.3": "", "::ffff:10.0.0.1/104": "/104"} {
			if _, suffix, _, ok := identity.ParseAddr(v); !ok || suffix != want {
				t.Errorf("%q: suffix %q, %v; want %q", v, suffix, ok, want)
			}
		}
		for _, v := range []string{"10.1.2.3/+8", "10.1.2.3/-0", "fd00::1/+64", "10.1.2.3/", "10.1.2.3/0008",
			"10.1.2.3/33", "fd00::1/129", "fe80::1%eth0", "10.1.2.3/8/8", "10.1.2.3/ 8"} {
			if _, _, _, ok := identity.ParseAddr(v); ok {
				t.Errorf("%q was read as an address", v)
			}
		}
		if a, _, mapped, ok := identity.ParseAddr("::ffff:10.0.0.1"); !ok || !mapped || a.String() != "10.0.0.1" {
			t.Errorf("an IPv4-mapped address read as %v, mapped %v", a, mapped)
		}
	})
	t.Run("each field of a draw message is length-prefixed", func(t *testing.T) {
		pairs := [][2][]string{{{"a", "bc"}, {"ab", "c"}}, {{"a\x00", "b"}, {"a", "\x00b"}}, {{"ab"}, {"a", "b"}}}
		for _, p := range pairs {
			if bytes.Equal(identity.Message(p[0]...), identity.Message(p[1]...)) {
				t.Errorf("%q and %q make one message", p[0], p[1])
			}
		}
		if got := string(identity.Message("ip", "", "2001:db8::1")); got != "2:ip0:11:2001:db8::1" {
			t.Errorf("the message is %q", got)
		}
	})
	t.Run("a serial's letters of any script become ASCII letters of their case, digits ASCII digits", func(t *testing.T) {
		got := plain(t, of(identity.Serial, "Москва-ЦОД-7", "数据中心Ab٣", "RV\xff12")...)
		for i, want := range []string{`^[A-Z][a-z]{5}-[A-Z]{3}-[0-9]$`, `^[a-z]{4}[A-Z][a-z][0-9]$`} {
			if !regexp.MustCompile(want).MatchString(got[i]) {
				t.Errorf("pseudonym %q, want %s", got[i], want)
			}
		}
		if p := got[2]; len(p) != 5 || p[2] < 'a' || p[2] > 'z' || !sameShape("RV", p[:2]) || !sameShape("12", p[3:]) {
			t.Errorf("a byte that is not UTF-8 did not become a lower-case ASCII letter: %q", p)
		}
	})
	t.Run("a serial pseudonym the scan would report is drawn again, at last in letters it never reports", func(t *testing.T) {
		digits := regexp.MustCompile(`[0-9]`)
		reported := func(s string) bool { return digits.MatchString(s) }
		v := of(identity.Serial, "1234-5678", "ab@cd.example")
		got := drawn(t, drawKey, identity.Options{Reported: reported}, v...)
		if !regexp.MustCompile(`^[g-z]{4}-[g-z]{4}$`).MatchString(got[0]) {
			t.Errorf("a serial every plain draw of which is reported became %q", got[0])
		}
		if got[1] != plain(t, v[1])[0] {
			t.Errorf("a serial whose first draw is not reported was drawn again: %q", got[1])
		}
		if plain := plain(t, v[0])[0]; !sameShape(v[0].Value, plain) {
			t.Errorf("without the scan, the serial became %q, want its shape", plain)
		}
	})
	t.Run("originals in a reserved network count toward its capacity", func(t *testing.T) {
		net := func(n int) []identity.Original {
			var out []identity.Original
			for i := 1; i <= n; i++ {
				out = append(out, identity.Original{Class: identity.IP, Value: fmt.Sprintf("192.0.2.%d", i)})
			}
			return out
		}
		full := append(net(254), identity.Original{Class: identity.IP, Value: "10.9.8.7"})
		for _, n := range []int{254, 0} {
			full = append(full, identity.Original{Class: identity.IP, Value: fmt.Sprintf("198.51.100.%d", n+1)})
		}
		if _, err := identity.Pseudonyms(drawKey, full, identity.Options{}); !errors.Is(err, identity.ErrIPv4Full) {
			t.Errorf("more addresses than the networks' room: %v, want ErrIPv4Full", err)
		}
		room := append(net(253), identity.Original{Class: identity.IP, Value: "10.9.8.7"})
		got := plain(t, room...)
		seen := map[string]bool{}
		for i, p := range got {
			if seen[p] || slices.ContainsFunc(room, func(o identity.Original) bool { return o.Value == p }) {
				t.Fatalf("%s became %s, taken or an original", room[i].Value, p)
			}
			seen[p] = true
		}
	})
	t.Run("a class left with no unused pseudonym is refused, not drawn forever", func(t *testing.T) {
		var all []identity.Original
		for a := 'a'; a <= 'z'; a++ {
			for b := 'a'; b <= 'z'; b++ {
				all = append(all, identity.Original{Class: identity.Serial, Value: string([]rune{a, b})})
			}
		}
		if _, err := identity.Pseudonyms(drawKey, all, identity.Options{}); !errors.Is(err, identity.ErrExhausted) {
			t.Errorf("every two-letter serial an original: %v, want ErrExhausted", err)
		}
		if _, err := identity.Pseudonyms(drawKey, all[:300], identity.Options{}); err != nil {
			t.Errorf("300 of them, leaving room: %v", err)
		}
	})
	t.Run("a pseudonym said to be held elsewhere is drawn again, and none other is", func(t *testing.T) {
		values := []identity.Original{{Class: identity.Serial, Value: "SN-0001-AB"}, {Class: identity.MAC,
			Value: "02:5A:3C:AA:BB:CC"}, {Class: identity.UUID, Value: "3F2A7C1E-5B4D-4E8A-9C61-7D20E4B5A332"},
			{Class: identity.IP, Value: "10.1.2.3"}, {Class: identity.Name, Value: "bmc-07"}}
		free := plain(t, values...)
		none := drawn(t, drawKey, identity.Options{Taken: func(identity.Class, string) bool { return false }}, values...)
		if !slices.Equal(free, none) {
			t.Errorf("with nothing held elsewhere the draws are %v, want %v as with no check", none, free)
		}
		held := map[[2]string]bool{}
		for i, p := range free {
			c := values[i].Class
			if c == identity.MAC || c == identity.UUID {
				p = hexDigits(p)
			}
			held[[2]string{string(c), strings.ToLower(p)}] = true
		}
		again := drawn(t, drawKey, identity.Options{Taken: func(c identity.Class, p string) bool {
			return held[[2]string{string(c), p}]
		}}, values...)
		for i := range values {
			if strings.EqualFold(hexDigits(again[i]), hexDigits(free[i])) || again[i] == free[i] {
				t.Errorf("%s: drawn %s again though it is held elsewhere", values[i].Value, again[i])
			}
		}
	})
	t.Run("a whole-MAC draw keeps the OUI and draws the other three octets, the fourth no fixed byte", func(t *testing.T) {
		var values []identity.Original
		for i := range 64 {
			values = append(values, identity.Original{Class: identity.MAC, Value: fmt.Sprintf("02:5A:3C:00:%02X:01", i)})
		}
		whole := drawn(t, drawKey, identity.Options{WholeMAC: true}, values...)
		marked := plain(t, values...)
		fourth := map[string]bool{}
		for i, p := range whole {
			if !strings.HasPrefix(p, "02:5A:3C:") || len(p) != 17 {
				t.Fatalf("%s became %s, want its OUI kept in its notation", values[i].Value, p)
			}
			fourth[p[9:11]] = true
			if marked[i][9:11] != "5A" {
				t.Errorf("without the option %s became %s, want the 5A marker", values[i].Value, marked[i])
			}
		}
		if len(fourth) < 32 {
			t.Errorf("64 whole-MAC draws took %d fourth octets, want them drawn", len(fourth))
		}
	})
}

// guidOf is the GUID made from a MAC address, both as digits in a row: with the middle, and flipped as an EUI-64 may be.
func guidOf(mac, middle string, flipped bool) string {
	if flipped {
		mac = hex.EncodeToString(eui64(mac)[:3]) + mac[6:]
	}
	return mac[:6] + middle + mac[6:]
}

// A GUID made from a MAC address is drawn as one made so from the address's pseudonym, which need not be of the run's originals.
func TestGUIDsOfMACs(t *testing.T) {
	const mac, local = "00005ea1b2c3", "02005ea1b2c3"
	options := map[string]identity.Options{"by default": {}, "without the OUI": {ReplaceOUI: true},
		"with whole addresses": {WholeMAC: true}}
	pseudonymOf := func(o identity.Options, mac string) string { return drawn(t, drawKey, o, of(identity.MAC, mac)...)[0] }
	for _, c := range []struct {
		guid        hwid.Digits
		mac, middle string
		flipped     bool
	}{
		{"00005efffea1b2c3", mac, "fffe", false}, {"02005efffea1b2c3", mac, "fffe", true},
		{"00005e0300a1b2c3", mac, "0300", false}, {"02005e0300a1b2c3", local, "0300", false},
	} {
		for name, o := range options {
			want := hwid.Digits(guidOf(pseudonymOf(o, c.mac), c.middle, c.flipped))
			for _, like := range guidSpellings {
				v := c.guid.WriteAs(like)
				if p := drawn(t, drawKey, o, of(identity.Serial, v)...)[0]; p != want.WriteAs(v) {
					t.Errorf("%s, %s became %q, want %s in its notation", name, v, p, want)
				}
			}
		}
	}
	// Case by case, as no spelling above has both.
	want := guidOf(pseudonymOf(identity.Options{}, local), "0300", false)
	if p := plain(t, of(identity.Serial, "02005E0300a1B2c3")...)[0]; !strings.EqualFold(p, want) {
		t.Errorf("in mixed case, became %q, want the digits of %s", p, want)
	}

	t.Run("a number that no address is told by is drawn as another", func(t *testing.T) {
		for v, want := range map[string]string{
			"0200500300123456": "5719351023616805", "0200:5003:0012:3456": "5719:3510:2361:6805", // which may be a serial number
			"000000fffe000000": "273328ddce172982", "020000fffe000000": "933512eacd059262", // no card's address
			"ffffff0300ffffff": "beadaa9909eebaaf",
			"02005effffa1b2c3": "08108ccbeeb8c5f8", "0200fffe5ea1b2c3": "8650ebdc8ba3d7a1",
		} {
			if p := plain(t, of(identity.Serial, v)...)[0]; p != want {
				t.Errorf("%s became %q, want %q", v, p, want)
			}
		}
	})
	t.Run("it follows an address that is drawn again, and takes no pseudonym from one that is shown", func(t *testing.T) {
		first := pseudonymOf(identity.Options{}, mac)
		o := identity.Options{Taken: func(c identity.Class, p string) bool { return c == identity.MAC && p == first }}
		if again := pseudonymOf(o, mac); again == first ||
			drawn(t, drawKey, o, of(identity.Serial, "02005efffea1b2c3")...)[0] != guidOf(again, "fffe", true) {
			t.Errorf("the address became %s after %s, and its GUID is not made from that", again, first)
		}
		one, other := sameFirst(t)
		values := []identity.Original{{Class: identity.Serial, Value: guidOf(one, "fffe", true)},
			{Class: identity.MAC, Value: other}}
		got := plain(t, values...)
		if want := pseudonymOf(identity.Options{}, other); got[1] != want || got[0] == guidOf(want, "fffe", true) {
			t.Errorf("beside a GUID the address became %s, want %s and not in the GUID, %s", got[1], want, got[0])
		}
		// The next run is given what this one drew of the GUID alone.
		held := plain(t, values[0])[0]
		if got := drawn(t, drawKey, identity.Options{Carried: 1}, values...); got[0] != held || got[1] == held[:6]+held[10:] {
			t.Errorf("carried, the GUID became %s, want %s as before, and the new address another, %s", got[0], held, got[1])
		}
		if got := drawn(t, drawKey, identity.Options{Carried: 2}, values...); got[1] != pseudonymOf(identity.Options{}, other) {
			t.Errorf("carried with the GUID, the address became %s, want what it had", got[1])
		}
	})
	t.Run("one whose pseudonym is not free is drawn as another, in every spelling", func(t *testing.T) {
		const guid = "02005e0300a1b2c3"
		made := guidOf(pseudonymOf(identity.Options{}, local), "0300", false)
		full := identity.Options{Taken: func(c identity.Class, _ string) bool { return c == identity.MAC }}
		for what, got := range map[string][]string{
			"beside an original that is it": plain(t, of(identity.Serial, guid, "0x"+guid, made)...),
			"with no address left":          drawn(t, drawKey, full, of(identity.Serial, guid, "0x"+guid)...),
		} {
			if got[0] == guid || got[0] == made || !sameShape(guid, got[0]) || got[1] != "0x"+got[0] {
				t.Errorf("%s, became %q, want another GUID than %s", what, got, made)
			}
		}
	})
	t.Run("one number has one pseudonym, a rule's prefix or none", func(t *testing.T) {
		got := plain(t, identity.Original{Class: identity.Serial, Value: "02005e0300a1b2c3", Prefix: "02005e"},
			identity.Original{Class: identity.Serial, Value: "0x02005e0300a1b2c3"},
			identity.Original{Class: identity.Serial, Value: "02005e0300a1b2c3", Prefix: "SN-ab"}) // which it lacks
		want := guidOf(pseudonymOf(identity.Options{}, local), "0300", false)
		if !slices.Equal(got, []string{want, "0x" + want, want}) {
			t.Errorf("became %q, want %s", got, want)
		}
	})
}

// sameFirst are two addresses of one maker whose pseudonyms are the same but for the second drawn.
func sameFirst(t *testing.T) (one, other string) {
	t.Helper()
	seen := map[string]string{}
	for i := range 1 << 16 {
		mac := fmt.Sprintf("00005e%06x", i)
		p := plain(t, of(identity.MAC, mac)...)[0]
		if seen[p] != "" {
			return seen[p], mac
		}
		seen[p] = mac
	}
	t.Fatal("no two addresses have one first draw")
	return "", ""
}
