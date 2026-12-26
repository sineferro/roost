// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"errors"
	"slices"
	"strings"
	"testing"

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
		guid := identity.Digits(p.sw.str(digits))
		if guid == digits || !slices.Contains(p.guids, guid) {
			t.Fatalf("%s: the digits became %q, and the report lists %q", what, guid, p.guids)
		}
		for _, s := range spellings {
			if got, want := p.sw.str("port "+s+" up"), "port "+identity.WriteAs(s, guid)+" up"; got != want {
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
