// SPDX-License-Identifier: BSD-3-Clause

package identity_test

import (
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
)

const guidDigits = "02005e0300a1b2c3"

// guidSpellings are the forms of the GUID of guidDigits, each in lower and in upper case.
var guidSpellings = []string{
	"02005e0300a1b2c3", "02005E0300A1B2C3", "0x02005e0300a1b2c3", "0X02005E0300A1B2C3", "0x02005E0300A1B2C3",
	"0200:5e03:00a1:b2c3", "0200:5E03:00A1:B2C3", "0200-5e03-00a1-b2c3", "0200-5E03-00A1-B2C3", "0x0200:5e03:00a1:b2c3",
	"02:00:5e:03:00:a1:b2:c3", "02:00:5E:03:00:A1:B2:C3", "02-00-5e-03-00-a1-b2-c3", "02-00-5E-03-00-A1-B2-C3",
}

func TestDigits(t *testing.T) {
	const mac, uuid = "02005ea1b2c3", "2b0c7a516d3e4f829a17c45e08d1f36b"
	cases := map[string]string{
		"02:00:5e:a1:b2:c3": mac, "02-00-5E-A1-B2-C3": mac, "0200.5ea1.b2c3": mac, "02005EA1B2C3": mac,
		"2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b": uuid, "2B0C7A516D3E4F829A17C45E08D1F36B": uuid,
		"2b0c7a51_6d3e_4f82_9a17_c45e08d1f36b": uuid,
		"02005e0300A1b2c3":                     guidDigits, "1234567890123456": "1234567890123456",
	}
	for _, s := range guidSpellings {
		cases[s] = guidDigits
	}
	for _, none := range []string{
		"", "0x", "00:00:00:00:00:00", "FF-FF-FF-FF-FF-FF", "0x0000000000000000", "ffff:ffff:ffff:ffff", "1111:1111:1111:1111",
		"00000000-0000-0000-0000-000000000000", "02005e0300a1b2c", "02005e0300a1b2c3d", "0x02005e0300a1b2c",
		"02:00:5e:03:00:a1:b2",
		"0200:5e03-00a1:b2c3", "02:00:5e:03-00:a1:b2:c3", "0200.5e03.00a1.b2c3", "0200:5e03:00a1:b2cg", " 02005e0300a1b2c3",
		"0x02:00:5e:a1:b2:c3", "0x0x02005e0300a1b2c3", "{2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b}",
		"urn:uuid:2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b", "SYN-ACC-0001",
	} {
		cases[none] = ""
	}
	for text, want := range cases {
		if got := identity.Digits(text); got != want {
			t.Errorf("Digits(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestWriteAs(t *testing.T) {
	const other = "9c63c0fe014fab2b"
	for _, c := range []struct{ like, digits, want string }{
		{"0x02005E0300A1B2C3", other, "0x9C63C0FE014FAB2B"}, {"0X02005e0300a1b2c3", other, "0X9c63c0fe014fab2b"},
		{"0x0200:5e03:00a1:b2c3", other, "0x9c63:c0fe:014f:ab2b"}, {"0200-5E03-00A1-B2C3", other, "9C63-C0FE-014F-AB2B"},
		{"02:00:5e:03:00:a1:b2:c3", other, "9c:63:c0:fe:01:4f:ab:2b"}, {"0000000000000000", other, other},
		{"02-00-5E-A1-B2-C3", "9c63c0fe014f", "9C-63-C0-FE-01-4F"},
		{"2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b", other + other, "9c63c0fe-014f-ab2b-9c63-c0fe014fab2b"},
		{"02:00:5e:a1:b2:c3", other, ""}, {"0200:5e03:00a1", other, ""}, {"SYN-ACC-0001", other, ""}, {"0x", "", ""},
		{"0200:5e03:00a1:b2c3", "9C63C0FE014FAB2B", "9c63:c0fe:014f:ab2b"}, {guidDigits, "9c63c0fe014fab2g", ""},
	} {
		if got := identity.WriteAs(c.like, c.digits); got != c.want {
			t.Errorf("WriteAs(%q, %q) = %q, want %q", c.like, c.digits, got, c.want)
		}
	}
}

// What is written in the notation of a text reads as the number it was, and the text's own number gives the text again but for
// letters of both cases.
func FuzzDigits(f *testing.F) {
	for _, s := range append(guidSpellings, "02:00:5e:a1:b2:c3", "0200.5ea1.b2c3",
		"2b0c7a51-6d3e-4f82-9a17-c45e08d1f36b", "0x", "") {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		d := identity.Digits(text)
		if d == "" {
			return
		}
		if len(d) != 12 && len(d) != 16 && len(d) != 32 || strings.Trim(d, "0123456789abcdef") != "" {
			t.Fatalf("Digits(%q) = %q", text, d)
		}
		if back := identity.WriteAs(text, d); !strings.EqualFold(back, text) {
			t.Errorf("%q with its own digits became %q", text, back)
		}
		other := strings.Repeat("a", len(d)-1) + "1"
		if w := identity.WriteAs(text, other); identity.Digits(w) != other {
			t.Errorf("%q in the notation of %q became %q", other, text, w)
		}
	})
}
