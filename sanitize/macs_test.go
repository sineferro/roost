// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/identity"
)

// A serial's pseudonym in the form of a MAC's is drawn again, as the scan would report it, and one that says it is drawn is not.
func TestSerialDrawnAsAMAC(t *testing.T) {
	reported := (&settings{}).draw(nil).Reported
	for text, want := range map[string]bool{"0e11225a445f": true, "0e:11:22:5a:44:5f": true, "5a5a5a5a445f": false,
		"QX11225A445F": false} {
		if got := reported(text); got != want {
			t.Errorf("%s: drawn again %v, want %v", text, got, want)
		}
	}
}

// A GUID that one member tells is swept in every spelling, each with the number's one pseudonym, whichever was collected. One of
// decimal digits alone may be a serial number, so it is swept as it was collected.
func TestGUIDSpelledElsewhere(t *testing.T) {
	const digits = "02005e0300a1b2c3"
	spellings := []string{digits, "02005E0300A1B2C3", "0x" + digits, "0x02005E0300A1B2C3", "0200:5e03:00a1:b2c3",
		"0200-5E03-00A1-B2C3", "02:00:5E:03:00:A1:B2:C3", "02-00-5e-03-00-a1-b2-c3", "0X0200:5E03:00A1:B2C3",
		"0x0200-5e03-00a1-b2c3", "0x02:00:5e:03:00:a1:b2:c3", "0X02-00-5E-03-00-A1-B2-C3"}
	word := func(identity.Original) bool { return false }
	planOf := func(o identity.Options, v identity.Original) *plan {
		t.Helper()
		p, err := buildPlan(draft{key: []byte("0123456789abcdef0123456789abcdef"), opts: o, list: []identity.Original{v},
			members: names{word: word}, room: maxValueBytes})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	swept := func(what string, p *plan, spellings []string) string {
		t.Helper()
		guid := p.sw.str(digits)
		if guid == digits || !slices.Contains(p.guids, guid) {
			t.Fatalf("%s: the digits became %q, and the report lists %q", what, guid, p.guids)
		}
		for _, s := range spellings {
			if got, want := p.sw.str("port "+s+" up"), "port "+hwid.Read(guid).WriteAs(s)+" up"; got != want {
				t.Errorf("%s: %s became %q, want %q", what, s, got, want)
			}
		}
		return guid
	}
	serial := func(v, prefix string) identity.Original {
		return identity.Original{Class: identity.Serial, Value: v, Prefix: prefix}
	}
	for _, v := range spellings {
		p := planOf(identity.Options{}, serial(v, ""))
		swept(v, p, spellings)
		for _, other := range []string{"02005e0300a1b2c4", digits + "d", "0200:5e03:00a1:b2c30"} {
			if got := p.sw.str(other); got != other {
				t.Errorf("%s: %s became %q, though it is another number", v, other, got)
			}
		}
	}
	for prefix, v := range map[string]string{"0200:5e03:00a1": "0200:5e03:00a1:b2c3", "0x02005e0300a1": "0x" + digits,
		"SN-02": digits} {
		guid := swept("a prefix", planOf(identity.Options{}, serial(v, prefix)), spellings)
		if has := strings.HasPrefix(v, prefix); has != strings.HasPrefix(guid, "02005e0300a1") {
			t.Errorf("of the prefix %s, which %s has: %v, the pseudonym is %s", prefix, v, has, guid)
		}
	}

	// An earlier release drew this one from the text, and a map from then keeps it for that spelling alone.
	const collected, before = "0200:5e03:00a1:b2c3", "5044:7f97:04f5:d6l4"
	p := planOf(identity.Options{Held: map[string]string{collected: before}}, serial(collected, ""))
	if got := p.sw.str(collected); got != before {
		t.Errorf("with a map, %s became %q, want %q", collected, got, before)
	}
	swept("with a map", p, slices.DeleteFunc(slices.Clone(spellings), func(s string) bool { return s == collected }))

	// The spellings are held in memory, so they are bounded with what was collected.
	for room, want := range map[int]error{len(strings.Join(guidSpellings, "")): nil, 100: errTooMany} {
		if _, err := (draft{list: []identity.Original{serial(digits, "")}, room: room}).values(); !errors.Is(err, want) {
			t.Errorf("with room for %d bytes: %v, want %v", room, err, want)
		}
	}

	const decimal = "1234567890123456"
	p = planOf(identity.Options{}, serial(decimal, ""))
	if got := p.sw.str(decimal); got == decimal {
		t.Error("a number of decimal digits stays where it was collected")
	}
	for _, s := range []string{"1234-5678-9012-3456", "0x" + decimal} {
		if got := p.sw.str(s); got != s {
			t.Errorf("%s became %q, by a number that may be a serial", s, got)
		}
	}

	account := identity.Original{Class: identity.Account, Value: digits}
	if got := planOf(identity.Options{}, account).sw.str("0200:5e03:00a1:b2c3"); got != "0200:5e03:00a1:b2c3" {
		t.Errorf("the GUID became %q, by an account's name", got)
	}

	const mixed = "0200:5E03:00a1:b2C3"
	p = planOf(identity.Options{}, serial(mixed, ""))
	if got := p.sw.str(mixed); got != p.drawn[0] || got == strings.ToLower(got) {
		t.Errorf("%s became %q, want %q, as it was drawn", mixed, got, p.drawn[0])
	}

	word = func(identity.Original) bool { return true }
	p = planOf(identity.Options{}, serial(digits, ""))
	for _, s := range spellings {
		if got := p.sw.str(s); got != s {
			t.Errorf("%s became %q, by one that is replaced only where it was collected", s, got)
		}
	}
}

// The GUIDs that may be made from a MAC address that the capture tells are swept in every spelling, each to the pseudonym that it
// has where it is told, and the report lists those that were met alone.
func TestGUIDsOfAToldMAC(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	planOf := func(list ...identity.Original) *plan {
		t.Helper()
		p, err := buildPlan(draft{key: key, list: list, room: maxValueBytes})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	mac := func(v string) identity.Original { return identity.Original{Class: identity.MAC, Value: v} }
	guid := func(v, prefix string) identity.Original {
		return identity.Original{Class: identity.Serial, Value: v, Prefix: prefix}
	}
	own := func(v string) string {
		p, err := identity.Pseudonyms(key, []identity.Original{guid(v, "")}, identity.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return p[0]
	}
	for name, c := range map[string]struct{ mac, swept, left string }{
		"of a card": {"00:00:5E:A1:B2:C3", "00005efffea1b2c3 02005efffea1b2c3 00005e0300a1b2c3",
			"02005e0300a1b2c3 00005effffa1b2c3 00005efffea1b2c4"},
		"of one given locally": {"02005ea1b2c3", "00005efffea1b2c3 02005efffea1b2c3 02005e0300a1b2c3", "00005e0300a1b2c3"},
		"of decimal digits":    {"00-00-50-12-34-56", "000050fffe123456 0000500300123456", "0200500300123456"},
		"of a placeholder":     {"00:00:00:00:00:00", "", "000000fffe000000 020000fffe000000"},
	} {
		p := planOf(mac(c.mac))
		if got := p.written(); len(got) != 0 {
			t.Errorf("%s: the report lists %q of GUIDs that nothing has", name, got)
		}
		var listed []string
		for _, digits := range strings.Fields(c.swept) {
			want := own(digits)
			listed = append(listed, want)
			for _, s := range append(slices.Clone(guidSpellings), "0X0000:0000:0000:0000", strings.ToUpper(digits)) {
				s = cmp.Or(hwid.Digits(digits).WriteAs(s), s)
				if got, want := p.sw.str("port "+s+" up"), "port "+hwid.Digits(want).WriteAs(s)+" up"; got != want {
					t.Errorf("%s: %s became %q, want %q", name, s, got, want)
				}
				if left := p.sw.found("x"+s, nil); p.sw.str("x"+s) != "x"+s || len(left) != 1 || left[0].text != s {
					t.Errorf("%s: where a letter touches %s, found %+v, want it left and told", name, s, left)
				}
				if got := p.sw.spans("x"+s, false); len(got) == 0 || got[0] != [2]int{1, 1 + len(s)} {
					t.Errorf("%s: %s stands at %v, want 1", name, s, got)
				}
			}
		}
		slices.Sort(listed)
		if got := p.written(); !slices.Equal(got, listed) {
			t.Errorf("%s: the report lists %q, want %q", name, got, listed)
		}
		for _, digits := range strings.Fields(c.left) {
			for _, s := range []string{digits, digits[:12] + ":" + digits[12:],
				hwid.Digits(digits).WriteAs("0000:0000:0000:0000")} {
				if got := p.sw.str(s); got != s {
					t.Errorf("%s: %s became %q, though it is another's", name, s, got)
				}
			}
		}
	}

	const digits = "00005e0300a1b2c3"
	near := []string{digits + "d", digits[:15], "0000:5e03:00a1", "0000:5e03-00a1:b2c3", "00:00:5e03:00a1:b2c3",
		"0000.5e03.00a1.b2c3", "\u00e9" + digits}
	p := planOf(mac("00005ea1b2c3"))
	for _, s := range near {
		if got := p.sw.str(s); got != s {
			t.Errorf("%s became %q, though it is no spelling of the GUID", s, got)
		}
	}

	// What a member tells goes first, wherever its rule keeps more of the GUID than of the address.
	for name, list := range map[string][]identity.Original{
		"after the address":  {mac("00005ea1b2c3"), guid("0000:5e03:00a1:b2c3", "0000:5e03:00a1")},
		"before the address": {guid("0000:5e03:00a1:b2c3", "0000:5e03:00a1"), mac("00005ea1b2c3")},
	} {
		p := planOf(list...)
		for _, like := range guidSpellings {
			if got := hwid.Read(p.sw.str(hwid.Digits(digits).WriteAs(like))); !strings.HasPrefix(string(got), "00005e0300a1") ||
				got == digits {
				t.Errorf("told %s, the GUID became %s, want one that keeps the rule's prefix", name, got)
			}
		}
	}
	// Of the GUID and another original in one place the longer is replaced.
	p = planOf(mac("00005ea1b2c3"), guid("QX-"+digits+"-77", ""), guid(digits+"-QX", ""), guid("0000-5e03", ""))
	for text, want := range map[string]string{"QX-" + digits + "-77": p.drawn[1], digits + "-QX": p.drawn[2],
		"0000-5e03": p.drawn[3], "0000-5e03-00a1-b2c3": hwid.Digits(own(digits)).WriteAs("0000-0000-0000-0000")} {
		if got := p.sw.str(text); got != want {
			t.Errorf("%s became %q, want %q", text, got, want)
		}
	}
}

// The sweep reads as a GUID what package identity does, and no more.
func FuzzReadGUID(f *testing.F) {
	for _, like := range guidSpellings {
		f.Add(hwid.Digits("00005efffea1b2c3").WriteAs(like))
	}
	for _, s := range []string{"0X00005E0300A1B2C3 up", "0000:5e03-00a1:b2c3", "00-00-5e-03-00-a1-b2", "0x", "00005e0300a1b2c",
		""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		var digits [hwid.GUIDDigits]byte
		n := readGUID(text, &digits)
		whole := guidIn(text)
		if whole != "" && n != len(text) {
			t.Errorf("of the GUID %q %d bytes are read", text, n)
		}
		if got := hwid.Digits(digits[:]); n > 0 && !got.Placeholder() && guidIn(text[:n]) != got {
			t.Errorf("%q starts with a GUID of the digits %s, which %q has not", text, got, text[:n])
		}
	})
}
