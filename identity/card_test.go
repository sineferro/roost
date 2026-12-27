// SPDX-License-Identifier: BSD-3-Clause

package identity_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
)

func TestCardAddress(t *testing.T) {
	by := identity.CardAddress{Maker: "025a5a", Count: 2}
	for _, c := range []struct{ digits, like, address, moved string }{ // moved is written as like is
		{"00005e002001", "00005e002001", "00005e002001", "025a5a002003"},
		{"00005effffff", "00005effffff", "00005effffff", "025a5a000001"},
		{"00005e0300002001", "00005e0300002001", "00005e002001", "025a5a0300002003"},
		{"02005e0300002001", "02005e0300002001", "02005e002001", "025a5a0300002003"},
		{"00005efffe002001", "00005efffe002001", "00005e002001", "025a5afffe002003"},
		{"02005efffe002001", "02005efffe002001", "00005e002001", "005a5afffe002003"}, // the bit is turned
		{"02005efffe002001", "00005efffe002001", "02005e002001", "025a5afffe002003"}, // by like it is not
		{"aabbccddee0000ff", "1122334455667701", "aabbccddee0000ff", "025a5a000101"},
		{"00005e0300002001", "00005efffe002001", "", ""},
		{"00005e002001", "00005e0300002001", "", ""},
		{"00005e00200g", "00005e002001", "", ""},
		{"", "", "", ""},
	} {
		a, ok := identity.CardAddressIn(c.digits, c.like)
		if ok != (c.address != "") || ok && (a.String() != c.address || a.Moved(by).As(c.like) != c.moved) {
			t.Errorf("%s as %s is %v, %v, and moved %s; want %s and %s", c.digits, c.like, a, ok, a.Moved(by).As(c.like),
				c.address, c.moved)
		}
		if to := a.Moved(by); ok && a.Moved(to.From(a.Count)) != to {
			t.Errorf("%s: the move from %v to %v is %v, which leads elsewhere", c.digits, a, to, to.From(a.Count))
		}
	}
	const uuid = "3f2a7c1e5b4d4e8a9c617d20e4b5a332"
	if a, ok := identity.CardAddressIn(uuid, uuid); !ok || a.As(uuid) != uuid || a.Maker != uuid {
		t.Errorf("a UUID is %v, %v, want all of it its maker's", a, ok)
	}
}

// aCard is a card's addresses, one after another, in several notations: each port's, and the GUIDs made from them and from the
// one before.
var aCard = append(of(identity.MAC, "00:00:5e:00:20:01", "00-00-5E-00-20-02"),
	of(identity.Serial, "00005e0300002000", "02005efffe002001", "0x0000:5E03:0000:2002")...)

// aCardAt is aCard with the first port's address at count, and so each other as far from it as in aCard.
func aCardAt(count int) []string {
	at := func(n int) string { return fmt.Sprintf("%06x", (count+n)&0xffffff) }
	return []string{colons("00005e" + at(0)), identity.WriteAs(aCard[1].Value, "00005e"+at(1)), "00005e0300" + at(-1),
		"02005efffe" + at(0), identity.WriteAs(aCard[4].Value, "00005e0300"+at(1))}
}

// movedTo fails unless got is aCard after one move, of which it gives the count of the first port.
func movedTo(t *testing.T, what string, got []string) int {
	t.Helper()
	var count int
	if _, err := fmt.Sscanf(hexDigits(got[0])[6:], "%x", &count); err != nil || !slices.Equal(got, aCardAt(count)) {
		t.Errorf("%s: the card has %q, want its addresses as far apart as they were", what, got)
	}
	return count
}

func TestKeepDistances(t *testing.T) {
	keep := identity.Options{WholeMAC: true, KeepDistances: true}
	first := drawn(t, drawKey, keep, aCard...)
	at := movedTo(t, "alone", first)
	t.Run("another key and another maker move by another distance", func(t *testing.T) {
		if movedTo(t, "another key", drawn(t, []byte("another"), keep, aCard...)) == at {
			t.Error("two keys move the card alike")
		}
		other := drawn(t, drawKey, keep, of(identity.MAC, "02:00:5e:00:20:01")...)[0]
		if !strings.HasPrefix(other, "02:00:5e:") || hexDigits(other)[6:] == hexDigits(first[0])[6:] {
			t.Errorf("another maker's address became %s beside %s", other, first[0])
		}
	})
	t.Run("an address has its own whatever stands beside it", func(t *testing.T) {
		if got := drawn(t, drawKey, keep, aCard[3])[0]; got != first[3] {
			t.Errorf("alone it became %s, want %s", got, first[3])
		}
	})
	t.Run("the count goes round, and the prefix stays", func(t *testing.T) {
		got := drawn(t, drawKey, keep, of(identity.MAC, "00005effffff", "00005e000000")...)
		a, _ := identity.CardAddressIn(got[0], got[0])
		if want := a.Moved(identity.CardAddress{Maker: "00005e", Count: 1}).String(); got[1] != want {
			t.Errorf("the last and the first became %q, want the second %s", got, want)
		}
	})
	t.Run("where one is not free all move again", func(t *testing.T) {
		for i, p := range first {
			p = strings.TrimPrefix(strings.ToLower(p), "0x")
			o := keep
			o.Taken = func(c identity.Class, q string) bool { return c == aCard[i].Class && q == hexDigits(p) }
			if movedTo(t, p+" is taken", drawn(t, drawKey, o, aCard...)) == at {
				t.Errorf("%s is taken, and drawn", p)
			}
			got := drawn(t, drawKey, keep, append(slices.Clone(aCard), of(aCard[i].Class, first[i])...)...)
			if movedTo(t, p+" is an original", got[:len(aCard)]) == at {
				t.Errorf("%s is an original, and drawn", p)
			}
		}
	})
	t.Run("an address is not free where another has a GUID made from it", func(t *testing.T) {
		o := keep
		o.Taken = func(c identity.Class, q string) bool {
			return c == identity.Serial && q == guidOf(hexDigits(first[0]), "0300", false)
		}
		if got := drawn(t, drawKey, o, aCard[0])[0]; got == first[0] {
			t.Errorf("%s is drawn, of which another has the GUID", got)
		}
	})
	t.Run("where no move leaves all free the others are drawn each by itself", func(t *testing.T) {
		o := keep
		o.Taken = func(c identity.Class, q string) bool {
			return c == identity.MAC && strings.ContainsAny(q[len(q)-1:], "13579bdf")
		}
		got := drawn(t, drawKey, o, aCard[:2]...)
		for _, p := range got {
			if d := identity.Digits(p); !strings.HasPrefix(d, "00005e") || o.Taken(identity.MAC, d) {
				t.Errorf("became %q, want two addresses that are free", got)
			}
		}
	})
	t.Run("what is no address is drawn as without the option", func(t *testing.T) {
		rest := slices.Concat(of(identity.Serial, "SN-004217", "0200500300123456", "9c63c0ab004f1a2b"),
			of(identity.UUID, "3f2a7c1e-5b4d-4e8a-9c61-7d20e4b5a332"), of(identity.IP, "10.1.2.3", "2001:db9::7"),
			of(identity.Name, "bmc-07.lab"), of(identity.MAC, "00:00:00:00:00:00"))
		got := drawn(t, drawKey, keep, append(slices.Clone(aCard), rest...)...)[len(aCard):]
		if want := drawn(t, drawKey, identity.Options{WholeMAC: true}, rest...); !slices.Equal(got, want) {
			t.Errorf("became %q, want %q", got, want)
		}
	})
}

// The pseudonyms of a sanitizer tell nothing of how far a card's addresses are apart, and never change.
func TestDistancesAreNotKept(t *testing.T) {
	values := append(of(identity.MAC, "02:00:5e:00:20:01", "02:00:5e:00:20:02"),
		of(identity.Serial, "02005e0300002000", "02005e0300002001", "0x0200:5E03:0000:2002")...)
	key := []byte("0123456789abcdef0123456789abcdef")
	for _, c := range []struct {
		o    identity.Options
		want []string
	}{
		{identity.Options{}, []string{"02:00:5e:5a:71:14", "02:00:5e:5a:d0:a2", "02005e03005a6ba0", "02005e03005a7114",
			"0x0200:5E03:005A:D0A2"}},
		{identity.Options{ReplaceOUI: true}, []string{"02:5a:5a:5a:71:14", "02:5a:5a:5a:d0:a2", "025a5a03005a6ba0",
			"025a5a03005a7114", "0x025A:5A03:005A:D0A2"}},
		{identity.Options{WholeMAC: true}, []string{"02:00:5e:71:14:c5", "02:00:5e:d0:a2:f9", "02005e03006ba084",
			"02005e03007114c5", "0x0200:5E03:00D0:A2F9"}},
	} {
		if got := drawn(t, key, c.o, values...); !slices.Equal(got, c.want) {
			t.Errorf("%+v: became %q, want %q", c.o, got, c.want)
		}
	}
}

// Two addresses of one maker stay as far apart as they were, and a GUID is made from the address that it was made from.
func FuzzKeepDistances(f *testing.F) {
	f.Add([]byte("a"), uint32(0x5e), uint32(0x2001), uint32(1))
	f.Add([]byte("b"), uint32(0x02005e), uint32(0xffffff), uint32(1))
	f.Add([]byte("c"), uint32(0x9c63c0), uint32(0), uint32(0xffffff))
	f.Add([]byte("d"), uint32(0x111111), uint32(0x111110), uint32(1))
	f.Fuzz(func(t *testing.T, key []byte, maker, count, gap uint32) {
		// An EUI-64 is read as a maker's own address, which has that bit clear.
		maker &= 0xfdffff
		at := func(n uint32) string { return fmt.Sprintf("%06x%06x", maker, n&0xffffff) }
		one, two := at(count), at(count+gap)
		if gap&0xffffff == 0 || identity.Digits(one) == "" || identity.Digits(two) == "" {
			return
		}
		guids := append(identity.GUIDsOf(one), identity.GUIDsOf(two)...)
		got := drawn(t, key, identity.Options{KeepDistances: true}, append(of(identity.MAC, one, two),
			of(identity.Serial, guids...)...)...)
		a, _ := identity.CardAddressIn(got[0], got[0])
		if want := a.Moved(identity.CardAddress{Maker: a.Maker, Count: gap}).String(); got[0] == one || got[0][:6] != one[:6] ||
			got[1] != want {
			t.Fatalf("%s and %s became %q, want the second %s", one, two, got[:2], want)
		}
		for i, g := range append(identity.GUIDsOf(got[0]), identity.GUIDsOf(got[1])...) {
			// One of digits alone may be a serial number.
			if strings.ContainsAny(guids[i], "abcdef") && got[2+i] != g {
				t.Errorf("the GUID %s became %s beside %q, want %s", guids[i], got[2+i], got[:2], g)
			}
		}
	})
}
